package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ================================
// 聊天图片过期清理
// ================================
//
// uploads/chat 此前只增不减：每张图片永久留存，磁盘单调增长且没有任何回收路径。
// 这里按修改时间做保留期清理，同时清掉对应的缩略图缓存。
//
// 【取舍】按时间而非按引用。消息行永不删除，因此"未被任何消息引用"的文件几乎只有
// 上传后未发送的孤儿文件，单靠引用判定回收不了任何真实占用。代价是超过保留期的
// 历史消息图片会失效（消息文本仍在，图片位置显示加载失败），与主流 IM 的过期策略一致。
// 需要永久留存时把 CHAT_IMAGE_RETENTION_DAYS 设为 0 关闭清理。

const (
	chatImageRetentionDefaultDays = 90               // 默认保留天数
	chatImageCleanupInterval      = 6 * time.Hour    // 巡检间隔
	chatImageCleanupStartDelay    = 10 * time.Minute // 启动后首次执行的延迟，避开启动期 IO 争抢
	chatImageCleanupMaxDeletes    = 5000             // 单轮最多删除数，避免一次巡检长时间占用磁盘 IO
	chatFileRetentionDefaultDays  = 90               // 普通附件默认保留天数

	// chatFileOrphanGrace 孤儿附件宽限期：上传成功但未被任何消息引用的文件，
	// 超过该时长后即可回收。取 6 小时 —— 远大于"上传后点发送"的正常间隔
	// （含用户中途去做别的事再回来发送），又远小于 90 天保留期。
	chatFileOrphanGrace = 6 * time.Hour

	// chatFileOrphanCheckMaxAge 孤儿判定的年龄上限。超过此年龄不再查引用：
	// 文件若会被引用，必定在上传后很短时间内完成（上传与发送属同一次交互）。
	// 不设上限会让每个已引用文件在 90 天保留期内被反复查询数百次（每轮巡检一次）。
	chatFileOrphanCheckMaxAge = 7 * 24 * time.Hour
)

// chatImageRetentionDays 解析保留天数配置。
// 返回 enabled=false 表示显式设为 0（永久保留，关闭清理）。
func chatImageRetentionDays() (int, bool) {
	raw := strings.TrimSpace(getEnv("CHAT_IMAGE_RETENTION_DAYS", ""))
	if raw == "" {
		return chatImageRetentionDefaultDays, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		log.Printf("[chat] CHAT_IMAGE_RETENTION_DAYS 取值非法 %q，回退默认 %d 天", raw, chatImageRetentionDefaultDays)
		return chatImageRetentionDefaultDays, true
	}
	if v == 0 {
		return 0, false
	}
	return v, true
}

// StartChatImageCleanup 启动聊天图片清理巡检（随进程生命周期，ctx 取消即退出）。
//
// 不使用 DBTaskScheduler：那套调度依赖 lc_study_sync_task 中存在对应 task_key 行，
// 缺行时只打一条 warn 并永不执行 —— 对一个必须自动生效的磁盘回收任务来说
// 等同于死代码。这里用自带 ticker，无需任何 DB 配置即可运行。
func StartChatImageCleanup(ctx context.Context) {
	if _, enabled := chatImageRetentionDays(); !enabled {
		log.Println("[chat] 聊天图片清理已关闭（CHAT_IMAGE_RETENTION_DAYS=0）")
		return
	}
	go func() {
		timer := time.NewTimer(chatImageCleanupStartDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		ticker := time.NewTicker(chatImageCleanupInterval)
		defer ticker.Stop()
		for {
			runChatImageCleanup()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Println("聊天图片清理巡检已启动")
}

// chatFileRetentionDays 解析普通附件保留期；设为 0 可关闭清理。
func chatFileRetentionDays() (int, bool) {
	raw := strings.TrimSpace(getEnv("CHAT_FILE_RETENTION_DAYS", ""))
	if raw == "" {
		return chatFileRetentionDefaultDays, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		log.Printf("[chat] CHAT_FILE_RETENTION_DAYS 取值非法 %q，回退默认 %d 天", raw, chatFileRetentionDefaultDays)
		return chatFileRetentionDefaultDays, true
	}
	return v, v > 0
}

// StartChatFileCleanup 启动普通附件清理巡检，回收历史过期文件和未发送的上传孤儿。
func StartChatFileCleanup(ctx context.Context) {
	if _, enabled := chatFileRetentionDays(); !enabled {
		log.Println("[chat] 聊天文件清理已关闭（CHAT_FILE_RETENTION_DAYS=0）")
		return
	}
	go func() {
		timer := time.NewTimer(chatImageCleanupStartDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		ticker := time.NewTicker(chatImageCleanupInterval)
		defer ticker.Stop()
		for {
			runChatFileCleanup()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Println("聊天文件清理巡检已启动")
}

// runChatImageCleanup 执行一轮清理：删除 uploads/chat 下修改时间早于保留期的文件。
func runChatImageCleanup() {
	defer func() {
		// 磁盘清理绝不应该拖垮进程
		if r := recover(); r != nil {
			log.Printf("[chat] 图片清理 panic 已恢复: %v", r)
		}
	}()

	days, enabled := chatImageRetentionDays()
	if !enabled {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -days)

	// 启用存储桶后本机不再保留聊天图片，改为按对象最后修改时间回收。
	if storageEnabled() {
		cleanupS3Objects(s3ObjectKey(currentS3Config(), "chat")+"/", cutoff, nil)
		return
	}

	root := filepath.Clean(chatImageUploadDir)

	// 目录内是扁平结构（processImageTask 直接落在 uploads/chat 下），一次 ReadDir 即可
	entries, err := os.ReadDir(root)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[chat] 读取聊天图片目录失败: %v", err)
		}
		return
	}

	deleted, failed := 0, 0
	var freed int64
	for _, entry := range entries {
		if deleted >= chatImageCleanupMaxDeletes {
			log.Printf("[chat] 单轮清理达到上限 %d，剩余文件留待下轮", chatImageCleanupMaxDeletes)
			break
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		// 防御性：ReadDir 返回的名字不含路径分隔符，仍显式拒绝以杜绝越界删除
		if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}

		if err := os.Remove(filepath.Join(root, name)); err != nil {
			failed++
			continue
		}
		deleted++
		freed += info.Size()
		removeChatImageThumbs(name)
	}

	if deleted > 0 || failed > 0 {
		log.Printf("[chat] 清理过期聊天图片：删除 %d 个（释放 %.1f MB），失败 %d 个，保留期 %d 天",
			deleted, float64(freed)/(1<<20), failed, days)
	}
}

// runChatFileCleanup 清理私有附件目录下超出保留期的普通附件。
func runChatFileCleanup() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[chat] 文件清理 panic 已恢复: %v", r)
		}
	}()
	days, enabled := chatFileRetentionDays()
	if !enabled {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -days)

	// 启用存储桶后改为按对象时间回收，孤儿判定仍查附件索引表。
	if storageEnabled() {
		isOrphan := func(name string, modified time.Time) bool {
			expired := modified.Before(cutoff)
			age := time.Since(modified)
			if !expired && age >= chatFileOrphanGrace && age <= chatFileOrphanCheckMaxAge {
				return !chatAttachmentReferenced(name)
			}
			return false
		}
		cleanupS3Objects(s3ObjectKey(currentS3Config(), "chatfile")+"/", cutoff, isOrphan)
		return
	}

	entries, err := os.ReadDir(filepath.Clean(chatFileUploadDir))
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[chat] 读取聊天文件目录失败: %v", err)
		}
		return
	}
	// 孤儿回收：上传成功但从未被任何消息引用的文件（用户上传后没点发送）。
	//
	// 【为什么不能等保留期】上传配额是 50 个/天 × 20MB，一个账号每天可停放约 1GB
	// 永远不会被引用的数据，等满 90 天首字节才释放，累积可达约 90GB。
	// 按引用回收把这个窗口从 3 个月压到几小时。判定窗口见循环内注释。
	deleted, orphans, failed := 0, 0, 0
	var freed int64
	for _, entry := range entries {
		if deleted >= chatImageCleanupMaxDeletes {
			log.Printf("[chat] 文件单轮清理达到上限 %d，剩余文件留待下轮", chatImageCleanupMaxDeletes)
			break
		}
		name := entry.Name()
		if entry.IsDir() || name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}

		expired := info.ModTime().Before(cutoff)
		// 孤儿判定放在过期判定之后短路：DB 查询比 mtime 比较贵得多，
		// 已过期的文件无需再查引用。chatAttachmentReferenced 在查询出错时
		// 返回 true（保守视为已引用），因此一次 DB 抖动不会误删用户文件。
		// 只在 [orphanGrace, orphanCheckMaxAge] 这个窗口内查引用。
		// 超过窗口上限的文件不再查：一个文件若会被引用，必定在上传后很短时间内完成
		// （上传与发送是同一次交互）。不设上限会让每个已引用文件在 90 天里被
		// 反复查询数百次（每轮巡检一次），纯属浪费。
		age := time.Since(info.ModTime())
		isOrphan := false
		if !expired && age >= chatFileOrphanGrace && age <= chatFileOrphanCheckMaxAge {
			isOrphan = !chatAttachmentReferenced(name)
		}
		if !expired && !isOrphan {
			continue
		}

		if err := os.Remove(filepath.Join(chatFileUploadDir, name)); err != nil {
			failed++
			continue
		}
		deleted++
		if isOrphan {
			orphans++
		}
		freed += info.Size()
	}
	if deleted > 0 || failed > 0 {
		log.Printf("[chat] 清理聊天文件：删除 %d 个（其中孤儿 %d 个，释放 %.1f MB），失败 %d 个，保留期 %d 天",
			deleted, orphans, float64(freed)/(1<<20), failed, days)
	}
}

// removeChatImageThumbs 删除某张聊天图片对应的全部尺寸缩略图缓存。
//
// 缓存布局见 ResolveThumbnail：uploads/.thumbs/<size>/chat/<原文件名><.jpg|.png|.orig>。
// 缩略图本身早于原图时会自动重新生成，因此漏删只是浪费磁盘、不会串图；
// 这里一并清理是为了避免原图删除后缩略图永久残留。
func removeChatImageThumbs(filename string) {
	for size := range allowedThumbSizes {
		base := filepath.Join(thumbCacheDir, size, "chat", filename)
		for _, ext := range []string{".jpg", ".png", ".orig"} {
			os.Remove(base + ext)
		}
	}
}

// cleanupS3Objects 删除前缀下超过 cutoff 的对象。
// isOrphan 非空时，未过期但被判为孤儿的对象同样删除（聊天附件专用）。
func cleanupS3Objects(prefix string, cutoff time.Time, isOrphan func(name string, modified time.Time) bool) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[chat] 存储桶清理 panic 已恢复: %v", r)
		}
	}()

	objects, err := s3ListPrefix(prefix)
	if err != nil {
		logS3Error("列出待清理对象", prefix, err)
		return
	}

	deleted, orphans, failed := 0, 0, 0
	var freed int64
	for _, obj := range objects {
		if deleted >= chatImageCleanupMaxDeletes {
			log.Printf("[chat] 存储桶单轮清理达到上限 %d，剩余对象留待下轮", chatImageCleanupMaxDeletes)
			break
		}
		name := obj.Name
		if !safeStoredName(name) {
			continue
		}
		expired := obj.LastModified.Before(cutoff)
		orphan := isOrphan != nil && isOrphan(name, obj.LastModified)
		if !expired && !orphan {
			continue
		}
		if err := s3DeleteObject(obj.Key); err != nil {
			failed++
			continue
		}
		deleted++
		if orphan {
			orphans++
		}
		freed += obj.Size
	}

	if deleted > 0 || failed > 0 {
		log.Printf("[chat] 清理存储桶对象：删除 %d 个（其中孤儿 %d 个，释放 %.1f MB），失败 %d 个",
			deleted, orphans, float64(freed)/(1<<20), failed)
	}
}
