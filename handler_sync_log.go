package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	json "github.com/goccy/go-json"
	"github.com/redis/go-redis/v9"
)

// ================================
// 日志流 SSE：Redis Stream 持久日志流
// ================================

var (
	logTimeRegex     = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}:\d{2}(?:\.\d+)?)`)
	logTaskRegex     = regexp.MustCompile(`\[([a-z][a-z0-9_]*)[^]]*\]`)
	logTaskJsonRegex = regexp.MustCompile(`"task_type"\s*:\s*"([^"]+)"`)
	logLevelRegex    = regexp.MustCompile(`\[(INFO|WARN|ERROR|DEBUG|warning|error|info|warn)\]|\b(error|warn|info|debug)\b`)
)

const (
	logPollInterval = 500 * time.Millisecond
	ssePingInterval = 15 * time.Second

	syncLogStreamKey     = "sync_log:stream"
	syncLogOffsetHashKey = "sync_log:file_offsets"

	syncLogIndexMaxBytesPerTick = 4 * 1024 * 1024
	logSearchDefaultLimit       = 1000
	logSearchMaxLimit           = 5000
	logSearchMaxScanBytes       = 32 * 1024 * 1024

	// 同步日志 Redis Stream 最大近似保留条数。
	// 历史仍然从文件补齐，Redis 只保留近期实时流，避免无限增长。
	syncLogStreamMaxLen int64 = 200000
)

// SyncLogEntry 单条日志条目
type SyncLogEntry struct {
	ID        string `json:"id"`
	Time      string `json:"time"`
	Level     string `json:"level"`
	TaskType  string `json:"task_type"`
	Message   string `json:"message"`
	Source    string `json:"source"`
	FileIndex int    `json:"file_index"`
}

// logHub 只保存日志目录和 watcher 启动状态；历史与增量日志全部进入 Redis Stream。
type logHub struct {
	logDir string
}

var (
	globalHub   *logHub
	hubInitOnce sync.Once
)

func getHub() *logHub {
	hubInitOnce.Do(func() {
		exePath, _ := os.Executable()
		if exePath == "" {
			exePath = os.Args[0]
		}
		logDir := filepath.Join(filepath.Dir(exePath), "logs")
		if err := os.MkdirAll(logDir, 0755); err != nil {
			logDir = os.TempDir()
		}
		globalHub = &logHub{logDir: logDir}

		// 启动后从 Redis 记录的文件 offset 继续补写 Stream。Redis 没有 offset 的大文件只记录当前位置，
		// 避免服务启动/打开日志页时把历史大文件整段导入内存；全量历史由搜索接口分页扫描文件。
		globalHub.indexNewLogs(context.Background())
		go globalHub.watchLoop()
	})
	return globalHub
}

func (h *logHub) watchLoop() {
	ticker := time.NewTicker(logPollInterval)
	defer ticker.Stop()
	for range ticker.C {
		h.indexNewLogs(context.Background())
	}
}

func (h *logHub) indexNewLogs(parent context.Context) {
	client, err := GetRedisClient(RedisDBLogStream)
	if err != nil {
		return
	}

	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	files := h.getLogFiles("") // 实时索引读全部类型，SSE 再按 type 过滤
	for _, file := range files {
		currentSize := getFileSize(file)
		if currentSize <= 0 {
			continue
		}

		offset := int64(0)
		hasSavedOffset := false
		if raw, err := client.HGet(ctx, syncLogOffsetHashKey, file).Result(); err == nil && raw != "" {
			hasSavedOffset = true
			if n, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && n > 0 {
				offset = n
			}
		} else if err != nil && !errors.Is(err, redis.Nil) {
			continue
		}

		if currentSize < offset {
			offset = 0
		}
		if !hasSavedOffset || (offset == 0 && currentSize > syncLogIndexMaxBytesPerTick) {
			_ = client.HSet(ctx, syncLogOffsetHashKey, file, currentSize).Err()
			continue
		}
		if currentSize <= offset {
			continue
		}

		source := "backup"
		fileIndex := 1
		if strings.HasSuffix(file, "sync.log") {
			source = "main"
			fileIndex = 0
		}

		nextOffset := h.indexLogFileRange(ctx, client, file, offset, source, fileIndex, syncLogIndexMaxBytesPerTick)
		_ = client.HSet(ctx, syncLogOffsetHashKey, file, nextOffset).Err()
	}
}

func (h *logHub) indexLogFileRange(ctx context.Context, client *redis.Client, filename string, startPos int64, source string, fileIndex int, maxBytes int64) int64 {
	file, err := os.Open(filename)
	if err != nil {
		return startPos
	}
	defer file.Close()

	info, _ := file.Stat()
	if info == nil || info.Size() <= startPos {
		return startPos
	}
	if _, err = file.Seek(startPos, io.SeekStart); err != nil {
		return startPos
	}

	offset := startPos
	readBytes := int64(0)
	reader := bufio.NewReaderSize(file, 256*1024)
	for {
		select {
		case <-ctx.Done():
			return offset
		default:
		}

		lineBytes, readErr := reader.ReadBytes('\n')
		if len(lineBytes) > 0 {
			completeLine := lineBytes[len(lineBytes)-1] == '\n'
			if readErr == io.EOF && !completeLine {
				return offset
			}

			offset += int64(len(lineBytes))
			readBytes += int64(len(lineBytes))
			line := strings.TrimRight(string(lineBytes), "\r\n")
			if entry := parseLogLine(line); entry != nil {
				entry.Source = source
				entry.FileIndex = fileIndex
				raw, marshalErr := json.Marshal(entry)
				if marshalErr == nil {
					_ = client.XAdd(ctx, &redis.XAddArgs{
						Stream: syncLogStreamKey,
						MaxLen: syncLogStreamMaxLen,
						Approx: true,
						Values: map[string]interface{}{"data": string(raw)},
					}).Err()
				}
			}
		}
		if readErr != nil {
			return offset
		}
		if maxBytes > 0 && readBytes >= maxBytes {
			return offset
		}
	}
}

// getLogFiles 返回要读取的日志文件列表（按修改时间升序）。
//   - taskType 为空：扫描 logs 下所有子目录的 *.log（供实时索引读全部类型），并兜底根 sync.log/sync-*.log。
//   - taskType 非空：只读该 task_type 对应目录 logs/<dir>/<dir>.log(+ -*.log 切割备份)，单任务查日志更快更纯。
func (h *logHub) getLogFiles(taskType string) []string {
	var patterns []string
	if strings.TrimSpace(taskType) != "" {
		dir := taskTypeToDir[taskType]
		if dir == "" {
			dir = syncLogFallbackDir
		}
		patterns = append(patterns,
			filepath.Join(h.logDir, dir, dir+".log"),
			filepath.Join(h.logDir, dir, dir+"-*.log"),
		)
	} else {
		// 全部子目录 + 兜底根文件（旧数据兼容）
		patterns = append(patterns,
			filepath.Join(h.logDir, "*", "*.log"),
			filepath.Join(h.logDir, "sync.log"),
			filepath.Join(h.logDir, "sync-*.log"),
		)
	}

	seen := make(map[string]struct{})
	var files []string
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		for _, f := range matches {
			if _, ok := seen[f]; ok {
				continue
			}
			if info, err := os.Stat(f); err == nil && !info.IsDir() {
				seen[f] = struct{}{}
				files = append(files, f)
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		infoI, errI := os.Stat(files[i])
		infoJ, errJ := os.Stat(files[j])
		if errI != nil || errJ != nil {
			return false
		}
		return infoI.ModTime().Before(infoJ.ModTime())
	})
	return files
}

func parseLogLine(line string) *SyncLogEntry {
	if line = strings.TrimSpace(line); line == "" {
		return nil
	}
	entry := &SyncLogEntry{}

	if m := logTimeRegex.FindStringSubmatch(line); len(m) > 1 {
		entry.Time = m[1]
		line = line[len(m[0]):]
	}
	if m := logTaskRegex.FindStringSubmatch(line); len(m) > 1 {
		entry.TaskType = m[1]
		line = logTaskRegex.ReplaceAllString(line, "")
	} else if m := logTaskJsonRegex.FindStringSubmatch(line); len(m) > 1 {
		entry.TaskType = m[1]
		line = logTaskJsonRegex.ReplaceAllString(line, "")
	} else {
		entry.TaskType = "system"
	}
	if m := logLevelRegex.FindStringSubmatch(line); len(m) > 1 {
		if m[1] != "" {
			entry.Level = strings.ToLower(m[1])
		} else {
			entry.Level = strings.ToLower(m[2])
		}
		line = logLevelRegex.ReplaceAllString(line, "")
	} else {
		entry.Level = "info"
	}
	entry.Message = strings.TrimSpace(line)
	return entry
}

func readLogFileFromOffset(filename string, startPos int64, source string, fileIndex int) ([]SyncLogEntry, int64) {
	var entries []SyncLogEntry
	file, err := os.Open(filename)
	if err != nil {
		return entries, startPos
	}
	defer file.Close()

	info, _ := file.Stat()
	if info.Size() <= startPos {
		return entries, startPos
	}
	if _, err = file.Seek(startPos, io.SeekStart); err != nil {
		return entries, startPos
	}

	offset := startPos
	reader := bufio.NewReaderSize(file, 256*1024)
	for {
		lineBytes, readErr := reader.ReadBytes('\n')
		if len(lineBytes) > 0 {
			completeLine := lineBytes[len(lineBytes)-1] == '\n'
			if readErr == io.EOF && !completeLine {
				// 文件正在写入最后一行时，先不推进 offset；等下一轮补全换行后再推送，避免半行日志被截断后遗漏。
			} else {
				offset += int64(len(lineBytes))
				line := strings.TrimRight(string(lineBytes), "\r\n")
				if entry := parseLogLine(line); entry != nil {
					entry.Source = source
					entry.FileIndex = fileIndex
					entries = append(entries, *entry)
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	return entries, offset
}

// readLogFile 保留原函数名，供可能的旧调用使用；内部不做缓存。
func readLogFile(filename string, startPos int64, source string, fileIndex int) []SyncLogEntry {
	entries, _ := readLogFileFromOffset(filename, startPos, source, fileIndex)
	return entries
}

func getFileSize(filename string) int64 {
	info, err := os.Stat(filename)
	if err != nil {
		return 0
	}
	return info.Size()
}

func readSyncLogStream(ctx context.Context, lastID string, count int64, block time.Duration) ([]SyncLogEntry, string, error) {
	client, err := GetRedisClient(RedisDBLogStream)
	if err != nil {
		return nil, lastID, err
	}
	if strings.TrimSpace(lastID) == "" {
		lastID = "0-0"
	}
	streams, err := client.XRead(ctx, &redis.XReadArgs{
		Streams: []string{syncLogStreamKey, lastID},
		Count:   count,
		Block:   block,
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, lastID, nil
	}
	if err != nil {
		return nil, lastID, err
	}

	var entries []SyncLogEntry
	newLastID := lastID
	for _, stream := range streams {
		for _, msg := range stream.Messages {
			newLastID = msg.ID
			raw, _ := msg.Values["data"].(string)
			if raw == "" {
				continue
			}
			var entry SyncLogEntry
			if err := json.Unmarshal([]byte(raw), &entry); err != nil {
				continue
			}
			entry.ID = msg.ID
			entries = append(entries, entry)
		}
	}
	return entries, newLastID, nil
}

func sseLogStreamHandler(w http.ResponseWriter, r *http.Request) {
	sw, err := NewSSEWriter(w)
	if err != nil {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	hub := getHub()
	// type 非空时只推该 task_type 的日志（定时任务页单任务实时监听）；空则推全量。
	taskTypeFilter := strings.TrimSpace(r.URL.Query().Get("type"))
	lastID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if qid := strings.TrimSpace(r.URL.Query().Get("last_id")); qid != "" {
		lastID = qid
	}
	if lastID == "" {
		lastID = "$"
	}

	sw.Event("connected", map[string]interface{}{
		"message": "已连接至日志服务器，正在从 Redis Stream 按顺序推送日志...",
		"logDir":  hub.logDir,
		"stream":  syncLogStreamKey,
		"last_id": lastID,
	})

	pingTicker := time.NewTicker(ssePingInterval)
	defer pingTicker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		entries, newLastID, err := readSyncLogStream(readCtx, lastID, 500, 2*time.Second)
		cancel()
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			sw.Error(err.Error())
			time.Sleep(time.Second)
		}
		if len(entries) > 0 {
			lastID = newLastID
			// 按 task_type 精确过滤（lastID 仍推进，保证游标不回退/不漏读）
			if taskTypeFilter != "" {
				filtered := entries[:0]
				for _, e := range entries {
					if e.TaskType == taskTypeFilter {
						filtered = append(filtered, e)
					}
				}
				entries = filtered
			}
			if len(entries) > 0 {
				sw.EventWithID(lastID, "log", map[string]interface{}{
					"entries": entries,
					"count":   len(entries),
					"last_id": lastID,
				})
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-pingTicker.C:
			sw.KeepAlive()
		default:
		}
	}
}

// ================================
// 全量日志搜索接口：扫描全量文件，但按 cursor 分页返回，避免一次性读爆内存。
// ================================

func parseLogSearchLimit(raw string) int {
	limit := logSearchDefaultLimit
	if raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > logSearchMaxLimit {
		return logSearchMaxLimit
	}
	return limit
}

func parseLogSearchCursor(raw string, fileCount int) (int, int64, bool) {
	if raw == "" {
		return fileCount - 1, 0, false
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 {
		return fileCount - 1, 0, false
	}
	fileIndex, err := strconv.Atoi(parts[0])
	if err != nil || fileIndex < 0 {
		fileIndex = 0
	}
	if fileIndex >= fileCount {
		return fileCount - 1, 0, false
	}
	offset, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || offset < 0 {
		offset = 0
	}
	return fileIndex, offset, true
}

func buildLogSearchCursor(fileIndex int, offset int64, fileCount int) string {
	if fileIndex < 0 || fileIndex >= fileCount || offset <= 0 {
		return ""
	}
	return strconv.Itoa(fileIndex) + ":" + strconv.FormatInt(offset, 10)
}

func reverseSyncLogEntries(entries []SyncLogEntry) {
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
}

// logLineMatchesSearch 做基于原始行的廉价预过滤（关键词/级别/时间）。
// task_type 不在此处按 Contains 模糊匹配——改为解析后按 entry.TaskType 精确比对（见调用处），
// 避免 "killer" 命中三种 killer 子类型、"order" 命中 order_submit/order_sync。
func logLineMatchesSearch(line, kw, level, startTime, endTime string) bool {
	if kw != "" && !strings.Contains(strings.ToLower(line), kw) {
		return false
	}
	if level != "" && !strings.Contains(strings.ToLower(line), level) {
		return false
	}
	if startTime != "" || endTime != "" {
		if len(line) < 19 {
			return false
		}
		lineTime := line[:19]
		if startTime != "" && lineTime < startTime {
			return false
		}
		if endTime != "" && lineTime > endTime {
			return false
		}
	}
	return true
}

func searchLogFileBackward(filename string, fileIndex int, endOffset int64, limit int, scanBudget int64, kw, level, taskType, startTime, endTime string) ([]SyncLogEntry, int64, int64, bool, error) {
	if limit <= 0 || scanBudget <= 0 || endOffset <= 0 {
		return nil, endOffset, 0, scanBudget <= 0, nil
	}

	f, err := os.Open(filename)
	if err != nil {
		return nil, endOffset, 0, false, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil, endOffset, 0, false, err
	}
	if endOffset > info.Size() {
		endOffset = info.Size()
	}
	if endOffset <= 0 {
		return nil, 0, 0, false, nil
	}

	const chunkSize int64 = 64 * 1024
	offset := endOffset
	scannedBytes := int64(0)
	carry := make([]byte, 0, 4096)
	results := make([]SyncLogEntry, 0, limit)

	for offset > 0 {
		readSize := chunkSize
		if readSize > offset {
			readSize = offset
		}
		if readSize > scanBudget-scannedBytes {
			readSize = scanBudget - scannedBytes
		}
		if readSize <= 0 {
			return results, offset + int64(len(carry)), scannedBytes, true, nil
		}

		offset -= readSize
		buf := make([]byte, readSize)
		if _, err := f.ReadAt(buf, offset); err != nil && !errors.Is(err, io.EOF) {
			return results, offset, scannedBytes, true, err
		}
		scannedBytes += readSize

		combined := make([]byte, 0, len(buf)+len(carry))
		combined = append(combined, buf...)
		combined = append(combined, carry...)

		lineEnd := len(combined)
		for i := len(combined) - 1; i >= 0; i-- {
			if combined[i] != '\n' {
				continue
			}

			lineStart := i + 1
			if lineStart < lineEnd {
				lineBytes := combined[lineStart:lineEnd]
				line := strings.TrimRight(string(lineBytes), "\r")
				if logLineMatchesSearch(line, kw, level, startTime, endTime) {
					if entry := parseLogLine(line); entry != nil && (taskType == "" || entry.TaskType == taskType) {
						entry.Source = filepath.Base(filename)
						entry.FileIndex = fileIndex
						results = append(results, *entry)
						if len(results) >= limit {
							return results, offset + int64(lineStart), scannedBytes, true, nil
						}
					}
				}
			}
			lineEnd = i
		}

		carry = append(carry[:0], combined[:lineEnd]...)
		if scannedBytes >= scanBudget {
			return results, offset + int64(len(carry)), scannedBytes, true, nil
		}
	}

	if len(carry) > 0 {
		line := strings.TrimRight(string(carry), "\r")
		if logLineMatchesSearch(line, kw, level, startTime, endTime) {
			if entry := parseLogLine(line); entry != nil && (taskType == "" || entry.TaskType == taskType) {
				entry.Source = filepath.Base(filename)
				entry.FileIndex = fileIndex
				results = append(results, *entry)
			}
		}
	}

	return results, 0, scannedBytes, false, nil
}

func logSearchHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	kw := strings.ToLower(query.Get("keyword"))
	level := strings.ToLower(query.Get("level"))
	taskType := query.Get("type")
	startTime := query.Get("start")
	endTime := query.Get("end")
	limit := parseLogSearchLimit(strings.TrimSpace(query.Get("limit")))

	hub := getHub()
	files := hub.getLogFiles(taskType)
	startFileIndex, startOffset, hasCursor := parseLogSearchCursor(strings.TrimSpace(query.Get("cursor")), len(files))

	var results []SyncLogEntry
	nextCursor := ""
	scannedBytes := int64(0)
	for i := startFileIndex; i >= 0 && i < len(files); i-- {
		file := files[i]
		info, statErr := os.Stat(file)
		if statErr != nil || info.IsDir() {
			continue
		}

		endOffset := info.Size()
		if i == startFileIndex && hasCursor {
			endOffset = startOffset
		}
		if endOffset <= 0 {
			continue
		}

		if scannedBytes >= logSearchMaxScanBytes {
			nextCursor = buildLogSearchCursor(i, endOffset, len(files))
			break
		}

		remainingLimit := limit - len(results)
		remainingScan := logSearchMaxScanBytes - scannedBytes
		page, olderOffset, scanned, hasMoreInFile, err := searchLogFileBackward(file, i, endOffset, remainingLimit, remainingScan, kw, level, taskType, startTime, endTime)
		if err != nil {
			continue
		}
		scannedBytes += scanned
		results = append(results, page...)

		if len(results) >= limit || hasMoreInFile {
			nextCursor = buildLogSearchCursor(i, olderOffset, len(files))
			if nextCursor == "" && olderOffset <= 0 && i > 0 {
				if prevInfo, statErr := os.Stat(files[i-1]); statErr == nil && !prevInfo.IsDir() {
					nextCursor = buildLogSearchCursor(i-1, prevInfo.Size(), len(files))
				}
			}
			break
		}
	}
	reverseSyncLogEntries(results)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"code":          0,
		"msg":           "success",
		"data":          results,
		"count":         len(results),
		"limit":         limit,
		"next_cursor":   nextCursor,
		"has_more":      nextCursor != "",
		"scanned_bytes": scannedBytes,
	})
}
