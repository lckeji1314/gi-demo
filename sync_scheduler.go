package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/robfig/cron/v3"
	"github.com/tidwall/gjson"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// ================================
// 全局日志系统 (Zap + Lumberjack)
// ================================
var SyncLog *zap.SugaredLogger

// taskTypeToDir 将 task_type 映射到 logs 下的子目录（每个平台单独目录）。
// 未命中或无 task_type 的日志兜底进 system。
var taskTypeToDir = map[string]string{
	"lightning_sync":       "lightning",
	"thunder_sync":         "thunder",
	"whale_sync":           "whale",
	"killer_ydsj_sync":     "killer",
	"killer_status_sync":   "killer",
	"killer_refund_sync":   "killer",
	"order_sync":           "order",
	"order_submit":         "order",
	"pledge_price_sync":    "pledge",
	"pledge_expiry_check":  "pledge",
	"cop_sync":             "cop",
	"product_sync":         "product",
	"auto_refund":          "system",
	"clear_zero_agent":     "system",
	"workorder_sync":       "system",
	"batch_import_refresh": "system",
	"batch_refresh":        "system",
	"batch_sync":           "system",
	"tg_polling":           "system",
}

const syncLogFallbackDir = "system"

// routingCore 是一个自定义 zapcore.Core：按每条日志的 task_type 字段路由到不同目录的文件。
type routingCore struct {
	zapcore.LevelEnabler
	enc     zapcore.Encoder
	baseDir string
	with    []zapcore.Field // With() 累积的字段（task_type 通过它附加）

	mu      *sync.Mutex
	writers map[string]zapcore.WriteSyncer // 目录名 -> 懒创建的 lumberjack 写入器
}

// writerForDir 懒创建并返回某个子目录的 WriteSyncer（<baseDir>/<dir>/<dir>.log）。
func (c *routingCore) writerForDir(dir string) zapcore.WriteSyncer {
	c.mu.Lock()
	defer c.mu.Unlock()
	if w, ok := c.writers[dir]; ok {
		return w
	}
	subDir := filepath.Join(c.baseDir, dir)
	_ = os.MkdirAll(subDir, 0755)
	w := zapcore.AddSync(&lumberjack.Logger{
		Filename:   filepath.Join(subDir, dir+".log"),
		MaxSize:    20, // MB
		MaxBackups: 30,
		MaxAge:     30,
		Compress:   false,
	})
	c.writers[dir] = w
	return w
}

// dirForFields 从 With 累积字段 + 本次 fields 里找 task_type，映射到目录，找不到则兜底。
func (c *routingCore) dirForFields(fields []zapcore.Field) string {
	find := func(fs []zapcore.Field) (string, bool) {
		for _, f := range fs {
			if f.Key == "task_type" && f.Type == zapcore.StringType {
				return f.String, true
			}
		}
		return "", false
	}
	if v, ok := find(fields); ok {
		if dir, ok2 := taskTypeToDir[v]; ok2 {
			return dir
		}
		return syncLogFallbackDir
	}
	if v, ok := find(c.with); ok {
		if dir, ok2 := taskTypeToDir[v]; ok2 {
			return dir
		}
		return syncLogFallbackDir
	}
	return syncLogFallbackDir
}

func (c *routingCore) With(fields []zapcore.Field) zapcore.Core {
	clone := &routingCore{
		LevelEnabler: c.LevelEnabler,
		enc:          c.enc.Clone(),
		baseDir:      c.baseDir,
		with:         append(append([]zapcore.Field{}, c.with...), fields...),
		mu:           c.mu,
		writers:      c.writers,
	}
	// 把累积字段写进克隆 encoder（保持字段在输出中可见，与标准 ioCore 行为一致）
	for _, f := range fields {
		f.AddTo(clone.enc)
	}
	return clone
}

func (c *routingCore) Check(ent zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(ent.Level) {
		return ce.AddCore(ent, c)
	}
	return ce
}

func (c *routingCore) Write(ent zapcore.Entry, fields []zapcore.Field) error {
	buf, err := c.enc.EncodeEntry(ent, fields)
	if err != nil {
		return err
	}
	dir := c.dirForFields(fields)
	_, err = c.writerForDir(dir).Write(buf.Bytes())
	buf.Free()
	return err
}

func (c *routingCore) Sync() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var firstErr error
	for _, w := range c.writers {
		if err := w.Sync(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func init() {
	// 获取当前可执行文件所在目录
	exeDir, err := os.Executable()
	if err != nil {
		exeDir = os.Args[0]
	}
	logDir := filepath.Join(filepath.Dir(exeDir), "logs")

	// 如果日志目录不存在，则创建
	if err := os.MkdirAll(logDir, 0755); err != nil {
		fmt.Printf("[WARNING] 创建日志目录失败: %v，使用系统临时目录\n", err)
		logDir = os.TempDir()
	}

	// 创建 ConsoleEncoder 配置
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.EncodeTime = func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString(t.Format("2006-01-02 15:04:05"))
	}

	// 按 task_type 路由的自定义 core：不同类型写到 logs 下不同子目录
	core := &routingCore{
		LevelEnabler: zapcore.InfoLevel,
		enc:          zapcore.NewConsoleEncoder(encoderConfig),
		baseDir:      logDir,
		mu:           &sync.Mutex{},
		writers:      make(map[string]zapcore.WriteSyncer),
	}

	logger := zap.New(core)
	SyncLog = logger.Sugar()
}

// ================================
// 定时同步任务脚本
// ================================

// SyncConfigData 同步配置解析后的结构
type SyncConfigData struct {
	Sync struct {
		AutoAddNew            bool   `json:"autoAddNew"`
		AutoAddNewCategoryIds string `json:"autoAddNewCategoryIds"`
		Price                 bool   `json:"price"`
		Name                  bool   `json:"name"`
		Content               bool   `json:"content"`
		Status                bool   `json:"status"`
		NewNameRule           struct {
			Type         string `json:"type"`
			FixedName    string `json:"fixedName"`
			ReplaceRules []struct {
				From string `json:"from"`
				To   string `json:"to"`
			} `json:"replaceRules"`
		} `json:"newNameRule"`
	} `json:"sync"`
	PriceFormula string `json:"priceFormula"`
	Excludes     struct {
		UpdateCids string `json:"updateCids"`
		AddCids    string `json:"addCids"`
		StatusCids string `json:"statusCids"`
	} `json:"excludes"`
	CategoryMappings []struct {
		SourceType     string `json:"sourceType"`
		APICategoryID  string `json:"apiCategoryId"`
		NameKeyword    string `json:"nameKeyword"`
		TargetCategory string `json:"targetCategory"`
	} `json:"categoryMappings"`
}

// SyncTaskItem 数据库中的任务配置
type SyncTaskItem struct {
	ID             int64   `db:"id"`
	InterfaceID    int64   `db:"interface_id"`
	ConfigJSON     string  `db:"config_json"`
	IsEnabled      bool    `db:"is_enabled"`
	CronExpression string  `db:"cron_expression"`
	LastRunTime    *string `db:"last_run_time"`
}

// ApiTemplateInfo 模板信息
type ApiTemplateInfo struct {
	ID          int64   `db:"id"`
	Pt          *string `db:"pt"`
	Action      *string `db:"action"`
	Method      *string `db:"method"`
	Path        *string `db:"path"`
	Encode      *string `db:"encode"`
	ParamsJson  *string `db:"params_json"`
	HeadersJson *string `db:"headers_json"`
	RespMapJson *string `db:"resp_map_json"`
	Remark      *string `db:"remark"`
	Enabled     *bool   `db:"enabled"`
}

// ProductInfo 商品信息（本地数据库）
type ProductInfo struct {
	Cid     int64   `db:"cid"`
	Name    string  `db:"name"`
	Price   float64 `db:"price"`
	Content string  `db:"content"`
	Status  int     `db:"status"`
	Docking int64   `db:"docking"`
	Fenlei  int64   `db:"fenlei"`
	Noun    string  `db:"noun"`
	Remarks *string `db:"remarks"`
}

// StartSyncScheduler 启动定时同步调度器
func StartSyncScheduler() {
	// 不使用 cron.WithSeconds()，让内部定时轮询兼容5位和6位cron表达式
	c := cron.New()

	// 每分钟执行一次，检查是否有需要执行的任务
	_, err := c.AddFunc("* * * * *", func() {
		checkAndRunSyncTasks()
	})
	if err != nil {
		SyncLog.Errorf("添加定时任务失败: %v", err)
		return
	}

	// 每小时执行一次缓存预热刷新（防止长时间运行后缓存命中率下降）
	_, err = c.AddFunc("0 * * * *", func() {
		ScheduleCacheRefresh()
	})
	if err != nil {
		SyncLog.Errorf("添加缓存刷新定时任务失败: %v", err)
	}

	c.Start()
}

// checkAndRunSyncTasks 检查并执行同步任务（并发执行 + 任务级别防重入 + Panic兜底）
func checkAndRunSyncTasks() {
	// Panic 兜底
	defer func() {
		if err := recover(); err != nil {
			SyncLog.Errorf("同步任务发生崩溃 (Panic): %v", err)
		}
	}()

	// 1. 查询所有开启的商品同步任务（interface_id > 0 且 task_key 为空，表示非手动触发的定时任务）
	query := `
		SELECT t.id, t.interface_id, t.config_json, t.is_enabled, t.cron_expression, t.last_run_time
		FROM lc_study_sync_task t
		WHERE t.is_enabled = 1 AND t.interface_id > 0 AND (t.task_key IS NULL OR t.task_key = '')
	`
	var tasks []SyncTaskItem
	if err := db.Select(&tasks, query); err != nil {
		SyncLog.Errorf("[SyncScheduler] 查询任务失败: %v", err)
		return
	}

	if len(tasks) == 0 {
		return
	}

	var wg sync.WaitGroup
	for _, taskItem := range tasks {
		lockKey := fmt.Sprintf("sync_scheduler:task_lock:%d", taskItem.InterfaceID)
		releaseLock, locked := acquireRedisLock(context.Background(), lockKey, 2*time.Hour)
		if !locked {
			SyncLog.Warnf("[SyncScheduler] 任务ID=%d 仍在执行中，跳过本次调度", taskItem.InterfaceID)
			continue
		}

		wg.Add(1)
		// 开启 Goroutine 并发执行每个任务
		go func(task SyncTaskItem, release func()) {
			defer wg.Done()
			defer release()
			// 任务级 Panic 兜底：goroutine 内的 panic 不会被 checkAndRunSyncTasks 的
			// 外层 recover 捕获，若不在此处兜底，单个任务 panic 会直接打死整个进程。
			defer func() {
				if r := recover(); r != nil {
					SyncLog.Errorf("[SyncScheduler] 任务ID=%d 执行 panic 已恢复: %v", task.InterfaceID, r)
				}
			}()

			// 解析配置
			var config SyncConfigData
			if err := json.Unmarshal([]byte(task.ConfigJSON), &config); err != nil {
				SyncLog.Errorf("[SyncScheduler] 任务ID=%d 解析配置失败: %v", task.InterfaceID, err)
				return
			}

			// 检查是否应该执行
			if !shouldRunSyncTask(task.CronExpression, task.LastRunTime) {
				return
			}

			// 执行同步
			if err := runSyncTask(task.InterfaceID, config); err != nil {
				SyncLog.Errorf("[SyncScheduler] 任务ID=%d 执行失败: %v", task.InterfaceID, err)
				return
			}

			// 更新上次执行时间
			updateLastRunTime(task.ID, task.InterfaceID)
		}(taskItem, releaseLock)
	}

	// 等待所有并发任务执行完毕
	wg.Wait()
}

// shouldRunSyncTask 判断商品同步任务是否应该执行
// 完全基于 cron_expression 字段 + last_run_time 判断
func shouldRunSyncTask(cronExpr string, lastRunTime *string) bool {
	if cronExpr == "" {
		return false
	}

	now := time.Now()

	// 数据库可能存储5位或6位cron表达式，智能选择解析器
	schedule, err := parseCronExpr(cronExpr)
	if err != nil {
		SyncLog.Warnf("[SyncScheduler] 无效的 cron_expression: %s, err: %v", cronExpr, err)
		return false
	}

	// 获取上一次应该执行的时间（当前时间之前最近的一个触发点）
	prevRun := schedule.Next(now.Add(-1 * time.Second))
	prevRun = prevRun.Add(-1 * time.Second)

	// 如果数据库中没有记录过执行时间，直接判断上一个触发点是否在当前时间之前
	if lastRunTime == nil || *lastRunTime == "" {
		return now.After(prevRun) || now.Equal(prevRun)
	}

	// 解析数据库中的上次执行时间
	lastRun, parseErr := time.ParseInLocation("2006-01-02 15:04:05", *lastRunTime, time.Local)
	if parseErr != nil {
		// 解析失败时退化为基于 schedule 的判断
		return now.After(prevRun) || now.Equal(prevRun)
	}

	// 判断：如果上一个触发点晚于数据库记录的上次执行时间，说明需要再次执行
	return prevRun.After(lastRun) || prevRun.Equal(lastRun)
}

// runSyncTask 执行单个同步任务
func runSyncTask(interfaceID int64, config SyncConfigData) error {
	ctx := context.Background()
	// 1. 获取模板信息（interface_id 就是 lc_study_wk_api_tpl 表的 id，走缓存）
	tpl, err := GetTemplateByIDCached(ctx, interfaceID)
	if err != nil {
		return fmt.Errorf("查询模板失败: %v", err)
	}
	if tpl == nil {
		return fmt.Errorf("模板不存在或已禁用: %d", interfaceID)
	}
	// 2. 通过缓存获取货源信息（已解密明文）
	pt := ""
	if tpl.Pt != nil {
		pt = *tpl.Pt
	}
	if pt == "" {
		return fmt.Errorf("模板未配置货源平台")
	}
	huoyuanRow, err := GetHuoyuanCached(ctx, pt)
	if err != nil {
		return fmt.Errorf("获取货源配置失败: %v", err)
	}

	// 3. 调用接口获取数据（带2分钟超时）
	apiData, err := callTemplateAPI(tpl, huoyuanRow)
	if err != nil {
		return fmt.Errorf("调用接口失败: %v", err)
	}

	// 4. 处理数据
	isLongLong := tpl.Remark != nil && *tpl.Remark == "longlong"
	var proxyIPCities []string
	if isLongLong {
		proxyIPCities, err = fetchLonglongCities(ctx, huoyuanRow)
		if err != nil {
			SyncLog.With("task_type", "product_sync").Errorf("[SyncScheduler] interfaceID=%d failed to fetch longlong cities; sync aborted: %v", interfaceID, err)
			return fmt.Errorf("failed to fetch longlong cities: %v", err)
		}
	}
	_processplat, _ := strconv.ParseInt(huoyuanRow.Hid, 10, 64)
	processSyncData(interfaceID, config, apiData, _processplat, isLongLong, proxyIPCities)

	return nil
}

// callTemplateAPI 调用模板接口获取数据（带2分钟超时）
func callTemplateAPI(tpl *ApiTemplate, huoyuan *HuoyuanRow) ([]map[string]interface{}, error) {

	// 构建基础URL（huoyuan 已是解密后的明文）
	baseURL := huoyuan.URL
	// 构建货源信息（huoyuan 已是解密后的明文）
	huoyuanMap := map[string]interface{}{
		"pt":   huoyuan.Pt,
		"name": huoyuan.Name,
		"user": huoyuan.User,
		"pass": huoyuan.Pass,
		"hid":  huoyuan.Hid,
		"url":  huoyuan.URL,
	}

	// 构建 ContextBundle
	cb := &ContextBundle{
		Huoyuan: huoyuanMap,
		Order:   map[string]interface{}{},
		Input:   map[string]interface{}{},
	}

	// 执行模板（带2分钟超时）
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()

	result, err := ExecTemplate(ctx, tpl, baseURL, cb)
	if err != nil {
		return nil, fmt.Errorf("执行模板失败: %v", err)
	}

	// 根据 remark 判断是否为 longlong 类型
	isLongLong := tpl.Remark != nil && *tpl.Remark == "longlong"

	// getclass（商品同步）模板映射：非 longlong 且配置了字段映射时，按模板 array_path + map 规整每行
	if !isLongLong {
		cfg := parseRespMapConfig(tpl.RespMapJSON)
		if cfg != nil && len(cfg.Map) > 0 && cfg.Map["cid"] != "" {
			if rawStr, ok := result["raw"].(string); ok && strings.TrimSpace(rawStr) != "" {
				return mapGetclassRows(rawStr, cfg), nil
			}
		}
	}

	// 解析返回数据 —— 优先尝试从 raw 直接解析（兼容接口直接返回数组/resp_map_json为空map的情况）
	rawData := result["data"]

	// 如果 data 是空 map 且 raw 存在，尝试直接从 raw 解析
	if dataMap, ok := rawData.(map[string]interface{}); ok && len(dataMap) == 0 {
		if rawStr, ok := result["raw"].(string); ok && strings.TrimSpace(rawStr) != "" {
			var rawArray []interface{}
			if err := json.Unmarshal([]byte(rawStr), &rawArray); err == nil && len(rawArray) > 0 {
				rawData = rawArray
			} else {
				var rawMap map[string]interface{}
				if err := json.Unmarshal([]byte(rawStr), &rawMap); err == nil {
					rawData = rawMap
				}
			}
		}
	}

	if rawData == nil {
		return nil, fmt.Errorf("API响应异常：未包含data字段，原始响应: %v", result)
	}

	// 提取数据数组
	var dataList []interface{}
	switch d := rawData.(type) {
	case []interface{}:
		dataList = d
	case map[string]interface{}:
		// 尝试从 map 中获取 data 字段
		if data, ok := d["data"].([]interface{}); ok {
			dataList = data
		} else {
			dataList = []interface{}{d}
		}
	default:
		return []map[string]interface{}{}, nil
	}

	// 转换为 []map[string]interface{}
	results := make([]map[string]interface{}, 0, len(dataList))
	for _, item := range dataList {
		if itemMap, ok := item.(map[string]interface{}); ok {
			results = append(results, itemMap)
		}
	}

	// 如果是 longlong 类型，需要特殊处理
	if isLongLong && len(results) > 0 {
		for i := range results {
			item := results[i]
			// 1.1 获取 plat 值
			platVal := ""
			if p, ok := item["plat"]; ok && p != nil {
				platVal = fmt.Sprintf("%v", p)
			}

			// 1.2 构建 content 字段片段（已按你的要求修改）
			var contentParts []string
			// description 始终保留
			if desc, ok := item["description"].(string); ok && desc != "" {
				contentParts = append(contentParts, desc)
			}
			// 处理 tip：只有不是「纯备注且无占位符」的情况，才保留tip
			if tip, ok := item["tip"].(string); ok && tip != "" {
				hasPlaceholder := strings.Contains(tip, "{sms}") || strings.Contains(tip, "{face}")
				hasRemarkTag := strings.Contains(tip, "备注:")
				// 仅跳过「纯备注+无占位符」的情况
				if !(hasRemarkTag && !hasPlaceholder) {
					contentParts = append(contentParts, tip)
				}
			}

			// 1.3 模板替换核心逻辑
			originalContent := strings.Join(contentParts, "<br>")
			finalContent := originalContent

			replacements := map[string]string{
				"{face}": "涉及到人脸比对的考试请上传人脸，默认照片或底照有空白情况需及时更正个人信息<br>支持自助传人脸视频,地址: " + buildLonglongServiceURL(baseURL, "/api/face.html", platVal),
				"{sms}":  "支持验证码登录,地址: " + buildLonglongServiceURL(baseURL, "/api/code.html", platVal),
			}

			for placeholder, replacement := range replacements {
				if strings.Contains(finalContent, placeholder) {
					finalContent = strings.ReplaceAll(finalContent, placeholder, replacement)
				}
			}

			// 1.4 构建扩展配置字段（合并 config 和 remark）
			extConfig := make([]interface{}, 0)
			if remarks, ok := item["remarks"].([]interface{}); ok && len(remarks) > 0 {
				extConfig = append(extConfig, map[string]interface{}{
					"type":     "select",
					"label":    "备注选项",
					"value":    "remark",
					"options":  remarks,
					"multiple": true,
					"required": false,
				})
			}
			if configs, ok := item["config"].([]interface{}); ok {
				for _, cfgInterface := range configs {
					cfg, ok := cfgInterface.(map[string]interface{})
					if !ok {
						continue
					}

					configItem := map[string]interface{}{
						"type":     "input",
						"label":    "",
						"value":    "",
						"required": false,
					}
					if t, ok := cfg["type"]; ok {
						configItem["type"] = t
					}
					if l, ok := cfg["label"]; ok {
						configItem["label"] = l
					}
					if v, ok := cfg["value"]; ok {
						configItem["value"] = v
					}
					if dv, ok := cfg["defaultValue"]; ok {
						configItem["defaultValue"] = dv
					}
					if min, ok := cfg["min"]; ok {
						configItem["min"] = min
					}
					if max, ok := cfg["max"]; ok {
						configItem["max"] = max
					}

					extConfig = append(extConfig, configItem)
				}
			}

			// 1.5 组装最终对象
			results[i] = map[string]interface{}{
				"cid":        platVal,
				"name":       item["name"],
				"price":      item["price"],
				"content":    finalContent,
				"ext_config": extConfig,
			}
		}
		return results, nil
	}

	return results, nil
}

// mapGetclassRows 按 getclass 模板配置（array_path + 字段映射）将上游响应规整为标准行。
// 输出每行包含标准键：cid、fenlei、sort、name、price(取自 cost 字段，喂价格公式)、content、remarks_mapped。
func mapGetclassRows(rawStr string, cfg *RespMapConfig) []map[string]interface{} {
	// 1. 定位数组：优先 array_path，留空则尝试整体当数组、或常见 data 字段
	var arr gjson.Result
	if p := strings.TrimSpace(cfg.ArrayPath); p != "" {
		arr = gjson.Get(rawStr, p)
	} else {
		root := gjson.Parse(rawStr)
		if root.IsArray() {
			arr = root
		} else {
			arr = root.Get("data")
		}
	}
	if !arr.IsArray() {
		return []map[string]interface{}{}
	}

	rows := arr.Array()
	results := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		rowStr := row.Raw
		norm := map[string]interface{}{}
		cid := getMappedField(rowStr, cfg.Map["cid"])
		if strings.TrimSpace(cid) == "" {
			continue
		}
		norm["cid"] = cid
		categoryField := strings.TrimSpace(cfg.Map["fenlei"])
		if categoryField == "" {
			categoryField = "fenlei"
		}
		norm["fenlei"] = getMappedField(rowStr, categoryField)
		norm["name"] = getMappedField(rowStr, cfg.Map["name"])
		norm["content"] = getMappedField(rowStr, cfg.Map["content"])
		norm["sort"] = getMappedField(rowStr, cfg.Map["sort"])
		// cost 字段就是上游商品价格，作为价格公式的基数（getclass 同步不再单独落库成本）
		norm["price"] = getMappedField(rowStr, cfg.Map["cost"])
		norm["remarks_mapped"] = getMappedField(rowStr, cfg.Map["remarks"])
		results = append(results, norm)
	}
	return results
}

// getMappedField 按字段名从单行 JSON 取值，返回字符串。field 留空返回空串；支持 gjson 嵌套路径。
func getMappedField(rowStr, field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return ""
	}
	return gjson.Get(rowStr, field).String()
}

const (
	classSortMinValue   = -99999999.9999
	classSortMaxValue   = 99999999.9999
	classSortMaxIntSent = 2147483647
)

// getclassSort 从规整后的行取排序，并校验 lc_study_class.sort DECIMAL(12,4) 的范围。
func getclassSort(item map[string]interface{}) (value float64, valid bool, raw string) {
	v, ok := item["sort"].(string)
	if !ok {
		return 0, false, ""
	}
	raw = strings.TrimSpace(v)
	if raw == "" {
		return 0, false, ""
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || f == classSortMaxIntSent || f > classSortMaxValue || f < classSortMinValue {
		return 0, false, raw
	}
	return f, true, raw
}

// processSyncData 处理同步数据（批量事务 + 内存对撞比对）
func processSyncData(interfaceID int64, config SyncConfigData, apiData []map[string]interface{}, queryplat int64, isLongLong bool, proxyIPCities []string) {
	// 【新增安全机制】：空数据防误删熔断
	if len(apiData) == 0 {
		SyncLog.With("task_type", "product_sync").Warnf("[SyncScheduler] 【同步拦截】接口ID=%d 获取到上游商品数为0，疑似上游接口异常，为防止本地商品被全部误下架，跳过本次同步！", interfaceID)
		return
	}
	// 1. 解析排除配置
	updateCids := parseCommaIDs(config.Excludes.UpdateCids)
	addCids := parseCommaIDs(config.Excludes.AddCids)
	statusCids := parseCommaIDs(config.Excludes.StatusCids)

	// 2. 解析自动上新分类ID
	autoAddNewCids := parseCommaIDs(config.Sync.AutoAddNewCategoryIds)

	// 3. 获取数据库中已有数据（使用queryplat即货源的hid来查询）
	var existingProducts []ProductInfo
	query := "SELECT cid, name, price, content, status, docking, fenlei, noun, remarks FROM lc_study_class WHERE docking = ?"
	if err := db.Select(&existingProducts, query, queryplat); err != nil {
		SyncLog.With("task_type", "product_sync").Errorf("[SyncScheduler] 接口ID=%d 查询本地数据失败: %v", interfaceID, err)
		return
	}

	// 创建 noun 到产品的映射（API返回的cid存放在noun字段）
	existingMap := make(map[string]*ProductInfo)
	for i := range existingProducts {
		if existingProducts[i].Noun != "" {
			existingMap[existingProducts[i].Noun] = &existingProducts[i]
		}
	}

	// API 返回的 cid 集合
	apiCids := make(map[string]map[string]interface{})

	for _, item := range apiData {
		// 获取 cid，支持 string 或 number 类型；若无 cid 字段则 fallback 到 plat（兼容 longlong 等接口格式）
		var cid string
		if c, ok := item["cid"].(string); ok {
			cid = c
		} else if c, ok := item["cid"].(float64); ok {
			cid = strconv.FormatFloat(c, 'f', -1, 64)
		}
		if cid == "" {
			if p, ok := item["plat"].(string); ok {
				cid = p
			} else if p, ok := item["plat"].(float64); ok {
				cid = strconv.FormatFloat(p, 'f', -1, 64)
			}
		}
		if cid == "" {
			continue
		}
		apiCids[cid] = item
	}

	// 初始化切片：insertList, updateList, offlineList
	type pendingProduct struct {
		cid       int64
		name      string
		price     float64
		content   string
		status    int
		fenlei    int64
		noun      string
		remarks   string
		sort      float64 // 无效排序在新增时按 0 写入
		sortValid bool    // 更新时仅写入合法排序，避免覆盖旧值
		mapped    bool    // 是否为 getclass 模板映射渠道
	}

	// isGetclassRow 判断是否为 mapGetclassRows 规整出的行（含标准 remarks_mapped 键）。
	isGetclassRow := func(item map[string]interface{}) bool {
		_, ok := item["remarks_mapped"]
		return ok
	}
	type classSortValue struct {
		value float64
		valid bool
	}
	sortValues := make(map[string]classSortValue, len(apiCids))
	for cid, item := range apiCids {
		value, valid, raw := getclassSort(item)
		sortValues[cid] = classSortValue{value: value, valid: valid}
		if raw == "" || valid {
			continue
		}
		action := "新增商品按 0 写入"
		if _, exists := existingMap[cid]; exists {
			action = "更新商品保留原 sort"
		}
		SyncLog.With("task_type", "product_sync").Warnf(
			"[SyncScheduler] 接口ID=%d CID=%s sort=%q 无效或超出 DECIMAL(12,4) 范围，%s",
			interfaceID, cid, raw, action,
		)
	}

	var insertList []pendingProduct
	var updateList []pendingProduct
	var offlineList []pendingProduct

	// 4. 处理自动上新
	if config.Sync.AutoAddNew {
		for cid, apiItem := range apiCids {
			existing, exists := existingMap[cid]
			if exists {
				// CID 已由上游返回，不能再因新商品分类规则未匹配而被误判为下架。
				delete(existingMap, cid)
			}

			// 排除上架排除的分类
			if !exists && isInList(cid, addCids) {
				continue
			}

			// 分类限制与分类映射只控制新商品上架，不影响已存在商品的匹配和更新。
			if !exists && len(autoAddNewCids) > 0 {
				var fenlei string
				if f, ok := apiItem["fenlei"].(string); ok {
					fenlei = f
				} else if f, ok := apiItem["fenlei"].(float64); ok {
					fenlei = strconv.FormatFloat(f, 'f', -1, 64)
				}
				if !isInList(fenlei, autoAddNewCids) {
					continue
				}
			}

			targetCategoryID := ""
			if !exists {
				targetCategoryID = findTargetCategory(apiItem, config.CategoryMappings)
				if targetCategoryID == "" {
					continue
				}
			}

			// 处理名称和价格
			productName := processProductName(apiItem, config.Sync.NewNameRule)
			productPrice := processProductPrice(apiItem, config.PriceFormula)
			productContent := ""
			if config.Sync.Content {
				if c, ok := apiItem["content"].(string); ok {
					productContent = c
				}
			}

			if exists {
				updateFields := make(map[string]interface{})

				// 如果商品status=0且不在排除列表中，恢复上架status=1
				if config.Sync.Status && existing.Status == 0 && !isInList(cid, statusCids) {
					updateFields["status"] = 1
				}

				// 如果在更新排除列表中，只更新status然后跳过
				if isInList(cid, updateCids) {
					if len(updateFields) > 0 {
						updateList = append(updateList, pendingProduct{
							cid:    existing.Cid,
							status: updateFields["status"].(int),
						})
					}
					continue
				}

				// 更新现有数据
				if config.Sync.Price && config.PriceFormula != "" {
					updateFields["price"] = productPrice
				}
				if config.Sync.Name {
					updateFields["name"] = productName
				}
				if config.Sync.Content {
					updateFields["content"] = productContent
				}

				// 核心修改 1：统一处理 remarks 映射
				if isLongLong {
					apiRemarksStr := "[]"
					if extCfg, ok := apiItem["ext_config"]; ok && extCfg != nil {
						if b, err := json.Marshal(extCfg); err == nil {
							apiRemarksStr = string(b)
						}
					}
					updateFields["remarks"] = mergeRemarksWithProxyIp(apiRemarksStr, proxyIPCities)
				} else if rm, ok := apiItem["remarks_mapped"].(string); ok {
					// getclass 模板映射渠道：remarks 来自映射字段
					updateFields["remarks"] = rm
				} else {
					// 非 longlong 类型：将 ext_fields 直接写入 remarks，完全不加代理 IP
					newRemarks := ""
					if extFields, ok := apiItem["ext_fields"].([]interface{}); ok && len(extFields) > 0 {
						if b, err := json.Marshal(extFields); err == nil {
							newRemarks = string(b)
						}
					}
					updateFields["remarks"] = newRemarks
				}

				// 极简比对：只有发生真实变化时才加入 updateList
				hasChanges := false
				if existing.Status == 0 && updateFields["status"] == 1 {
					hasChanges = true
				}

				// ===== 新增：记录价格变动明细日志 =====
				if config.Sync.Price && config.PriceFormula != "" && existing.Price != productPrice {
					hasChanges = true
					if productPrice > existing.Price {
						SyncLog.With("task_type", "product_sync").Infof("【价格变动】接口ID:%d | 商品:[%s] (CID:%d) 涨价 📈 | 原价: %.2f -> 新价: %.2f (涨幅: %.2f)",
							interfaceID, existing.Name, existing.Cid, existing.Price, productPrice, productPrice-existing.Price)
						insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "price_up", OldVal: fmt.Sprintf("%.2f", existing.Price), NewVal: fmt.Sprintf("%.2f", productPrice), Fenlei: existing.Fenlei})
					} else {
						SyncLog.With("task_type", "product_sync").Infof("【价格变动】接口ID:%d | 商品:[%s] (CID:%d) 降价 📉 | 原价: %.2f -> 新价: %.2f (降幅: %.2f)",
							interfaceID, existing.Name, existing.Cid, existing.Price, productPrice, existing.Price-productPrice)
						insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "price_down", OldVal: fmt.Sprintf("%.2f", existing.Price), NewVal: fmt.Sprintf("%.2f", productPrice), Fenlei: existing.Fenlei})
					}
				}
				// =====================================

				if config.Sync.Name && existing.Name != productName {
					hasChanges = true
					SyncLog.With("task_type", "product_sync").Infof("【改名】接口ID:%d | CID:%d %s -> %s", interfaceID, existing.Cid, existing.Name, productName)
					insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: productName, ChangeType: "rename", OldVal: existing.Name, NewVal: productName, Fenlei: existing.Fenlei})
				}
				if config.Sync.Content && existing.Content != productContent {
					hasChanges = true
					SyncLog.With("task_type", "product_sync").Infof("【说明变化】接口ID:%d | 商品:[%s] (CID:%d) 说明已更新", interfaceID, existing.Name, existing.Cid)
					insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "content", Fenlei: existing.Fenlei})
				}

				// 统一比对 remarks
				existingRemarks := ""
				if existing.Remarks != nil {
					existingRemarks = *existing.Remarks
				}
				if r, ok := updateFields["remarks"].(string); ok && existingRemarks != r {
					hasChanges = true
				}

				if hasChanges {
					sortValue := sortValues[cid]
					statusToUpdate := existing.Status
					if s, ok := updateFields["status"].(int); ok {
						statusToUpdate = s
					}
					remarksToUpdate := ""
					if existing.Remarks != nil {
						remarksToUpdate = *existing.Remarks
					}
					if r, ok := updateFields["remarks"].(string); ok {
						remarksToUpdate = r
					}

					updateList = append(updateList, pendingProduct{
						cid:       existing.Cid,
						name:      productName,
						price:     productPrice,
						content:   productContent,
						status:    statusToUpdate,
						remarks:   remarksToUpdate,
						sort:      sortValue.value,
						sortValid: sortValue.valid,
						mapped:    isGetclassRow(apiItem),
					})
				}
			} else {
				// 新增商品
				productRemarks := ""

				// 核心修改 2：新增商品时的映射逻辑
				if isLongLong {
					apiRemarksStr := "[]"
					if extCfg, ok := apiItem["ext_config"]; ok && extCfg != nil {
						if b, err := json.Marshal(extCfg); err == nil {
							apiRemarksStr = string(b)
						}
					}
					productRemarks = mergeRemarksWithProxyIp(apiRemarksStr, proxyIPCities)
				} else if rm, ok := apiItem["remarks_mapped"].(string); ok {
					// getclass 模板映射渠道：remarks 来自映射字段
					productRemarks = rm
				} else {
					// 非 longlong 类型：ext_fields 直接写入 remarks，不加代理IP
					if extFields, ok := apiItem["ext_fields"].([]interface{}); ok && len(extFields) > 0 {
						if b, err := json.Marshal(extFields); err == nil {
							productRemarks = string(b)
						}
					}
				}

				fenleiID, _ := strconv.ParseInt(targetCategoryID, 10, 64)
				sortValue := sortValues[cid]
				insertList = append(insertList, pendingProduct{
					name:      productName,
					price:     productPrice,
					content:   productContent,
					status:    1,
					fenlei:    fenleiID,
					noun:      cid,
					remarks:   productRemarks,
					sort:      sortValue.value,
					sortValid: sortValue.valid,
					mapped:    isGetclassRow(apiItem),
				})
			}
		}
	} else {
		// 不自动上新，只处理已有数据的更新
		for cid, apiItem := range apiCids {
			if existing, exists := existingMap[cid]; exists {
				// 从本地 Map 中剔除
				delete(existingMap, cid)

				updateFields := make(map[string]interface{})

				// 如果商品status=0且不在排除列表中，恢复上架status=1
				if config.Sync.Status && existing.Status == 0 && !isInList(cid, statusCids) {
					updateFields["status"] = 1
				}

				// 检查是否在更新排除列表
				if isInList(cid, updateCids) {
					if len(updateFields) > 0 {
						updateList = append(updateList, pendingProduct{
							cid:    existing.Cid,
							status: updateFields["status"].(int),
						})
					}
					continue
				}

				// 更新现有数据
				if config.Sync.Price && config.PriceFormula != "" {
					updateFields["price"] = processProductPrice(apiItem, config.PriceFormula)
				}
				if config.Sync.Name {
					updateFields["name"] = processProductName(apiItem, config.Sync.NewNameRule)
				}
				if config.Sync.Content {
					if c, ok := apiItem["content"].(string); ok {
						updateFields["content"] = c
					}
				}

				// 核心修改 3：非自动上新场景的 remarks 处理
				if isLongLong {
					apiRemarksStr := "[]"
					if extCfg, ok := apiItem["ext_config"]; ok && extCfg != nil {
						if b, err := json.Marshal(extCfg); err == nil {
							apiRemarksStr = string(b)
						}
					}
					updateFields["remarks"] = mergeRemarksWithProxyIp(apiRemarksStr, proxyIPCities)
				} else if rm, ok := apiItem["remarks_mapped"].(string); ok {
					// getclass 模板映射渠道：remarks 来自映射字段
					updateFields["remarks"] = rm
				} else {
					newRemarks := ""
					if extFields, ok := apiItem["ext_fields"].([]interface{}); ok && len(extFields) > 0 {
						if b, err := json.Marshal(extFields); err == nil {
							newRemarks = string(b)
						}
					}
					updateFields["remarks"] = newRemarks
				}

				// 极简比对：只有发生真实变化时才加入 updateList
				hasChanges := false
				if existing.Status == 0 && updateFields["status"] == 1 {
					hasChanges = true
				}

				// ===== 新增：记录价格变动明细日志 =====
				if config.Sync.Price && config.PriceFormula != "" {
					newPrice := processProductPrice(apiItem, config.PriceFormula)
					if existing.Price != newPrice {
						hasChanges = true
						if newPrice > existing.Price {
							SyncLog.With("task_type", "product_sync").Infof("【价格变动】接口ID:%d | 商品:[%s] (CID:%d) 涨价 📈 | 原价: %.2f -> 新价: %.2f (涨幅: %.2f)",
								interfaceID, existing.Name, existing.Cid, existing.Price, newPrice, newPrice-existing.Price)
							insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "price_up", OldVal: fmt.Sprintf("%.2f", existing.Price), NewVal: fmt.Sprintf("%.2f", newPrice), Fenlei: existing.Fenlei})
						} else {
							SyncLog.With("task_type", "product_sync").Infof("【价格变动】接口ID:%d | 商品:[%s] (CID:%d) 降价 📉 | 原价: %.2f -> 新价: %.2f (降幅: %.2f)",
								interfaceID, existing.Name, existing.Cid, existing.Price, newPrice, existing.Price-newPrice)
							insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "price_down", OldVal: fmt.Sprintf("%.2f", existing.Price), NewVal: fmt.Sprintf("%.2f", newPrice), Fenlei: existing.Fenlei})
						}
					}
				}
				// =====================================

				if config.Sync.Name {
					newName := processProductName(apiItem, config.Sync.NewNameRule)
					if existing.Name != newName {
						hasChanges = true
						SyncLog.With("task_type", "product_sync").Infof("【改名】接口ID:%d | CID:%d %s -> %s", interfaceID, existing.Cid, existing.Name, newName)
						insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: newName, ChangeType: "rename", OldVal: existing.Name, NewVal: newName, Fenlei: existing.Fenlei})
					}
				}
				if config.Sync.Content {
					if c, ok := apiItem["content"].(string); ok {
						if existing.Content != c {
							hasChanges = true
							SyncLog.With("task_type", "product_sync").Infof("【说明变化】接口ID:%d | 商品:[%s] (CID:%d) 说明已更新", interfaceID, existing.Name, existing.Cid)
							insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "content", Fenlei: existing.Fenlei})
						}
					}
				}

				// 统一比对 remarks
				existingRemarks := ""
				if existing.Remarks != nil {
					existingRemarks = *existing.Remarks
				}
				if r, ok := updateFields["remarks"].(string); ok && existingRemarks != r {
					hasChanges = true
				}

				if hasChanges {
					sortValue := sortValues[cid]
					newPrice := existing.Price
					if config.Sync.Price && config.PriceFormula != "" {
						newPrice = processProductPrice(apiItem, config.PriceFormula)
					}
					newName := existing.Name
					if config.Sync.Name {
						newName = processProductName(apiItem, config.Sync.NewNameRule)
					}
					newContent := existing.Content
					if config.Sync.Content {
						if c, ok := apiItem["content"].(string); ok {
							newContent = c
						}
					}

					newRemarks := ""
					if existing.Remarks != nil {
						newRemarks = *existing.Remarks
					}
					if r, ok := updateFields["remarks"].(string); ok {
						newRemarks = r
					}

					newStatus := existing.Status
					if s, ok := updateFields["status"].(int); ok {
						newStatus = s
					}

					updateList = append(updateList, pendingProduct{
						cid:       existing.Cid,
						name:      newName,
						price:     newPrice,
						content:   newContent,
						status:    newStatus,
						remarks:   newRemarks,
						sort:      sortValue.value,
						sortValid: sortValue.valid,
						mapped:    isGetclassRow(apiItem),
					})
				}
			}
		}
	}

	// 5. 处理下架
	// 仅开启“同步状态”时，下架本次上游确实未返回的商品。
	if config.Sync.Status {
		for cid, existing := range existingMap {
			if !isInList(cid, statusCids) && !isInList(cid, updateCids) && existing.Status != 0 {
				offlineList = append(offlineList, pendingProduct{
					cid:    existing.Cid,
					status: 0,
				})
				SyncLog.With("task_type", "product_sync").Infof("【下架】接口ID:%d | 商品:[%s] (CID:%d)", interfaceID, existing.Name, existing.Cid)
				insertProductDynamic(ProductDynamicEntry{CID: existing.Cid, Name: existing.Name, ChangeType: "offline", Fenlei: existing.Fenlei})
			}
		}
	}

	// 6. 批量事务落地
	if len(insertList) > 0 || len(updateList) > 0 || len(offlineList) > 0 {
		// 开启强事务
		var newDynamics []ProductDynamicEntry // 上新动态，事务成功后再入队（带 DB 生成的本地 cid）
		err := RunInTransactionCtx(context.Background(), func(tx *sqlx.Tx) error {
			// 批量插入
			if len(insertList) > 0 {
				if len(insertList) == 1 {
					p := insertList[0]
					res, err := tx.Exec(
						"INSERT INTO lc_study_class (name, price, sort, content, docking, fenlei, status, getnoun, noun, queryplat, yunsuan, remarks, addtime) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, '*', ?, NOW())",
						p.name, p.price, p.sort, p.content, queryplat, p.fenlei, p.noun, p.noun, queryplat, p.remarks,
					)
					if err != nil {
						return err
					}
					newCid, _ := res.LastInsertId()
					newDynamics = append(newDynamics, ProductDynamicEntry{CID: newCid, Name: p.name, ChangeType: "new", NewVal: fmt.Sprintf("%.2f", p.price), Fenlei: p.fenlei})
				} else {
					valueStrings := make([]string, 0, len(insertList))
					valueArgs := make([]interface{}, 0, len(insertList)*12)
					for _, p := range insertList {
						valueStrings = append(valueStrings, "(?, ?, ?, ?, ?, ?, 1, ?, ?, ?, '*', ?, NOW())")
						valueArgs = append(valueArgs, p.name, p.price, p.sort, p.content, queryplat, p.fenlei, p.noun, p.noun, queryplat, p.remarks)
					}
					stmt := "INSERT INTO lc_study_class (name, price, sort, content, docking, fenlei, status, getnoun, noun, queryplat, yunsuan, remarks, addtime) VALUES " + strings.Join(valueStrings, ", ")
					res, err := tx.Exec(stmt, valueArgs...)
					if err != nil {
						return err
					}
					// 单条多行 INSERT：MySQL 保证自增 id 连续，firstID+i 即各行本地 cid
					firstID, _ := res.LastInsertId()
					for i, p := range insertList {
						newDynamics = append(newDynamics, ProductDynamicEntry{CID: firstID + int64(i), Name: p.name, ChangeType: "new", NewVal: fmt.Sprintf("%.2f", p.price), Fenlei: p.fenlei})
					}
				}
			}

			// 批量更新
			for _, p := range updateList {
				// 仅 getclass 映射渠道且排序合法时更新 sort，异常值保留数据库旧值。
				setClause := "name = ?, price = ?, content = ?, status = ?, remarks = ?"
				args := []interface{}{p.name, p.price, p.content, p.status, p.remarks}
				if p.mapped && p.sortValid {
					setClause += ", sort = ?"
					args = append(args, p.sort)
				}
				args = append(args, p.cid)
				_, err := tx.Exec("UPDATE lc_study_class SET "+setClause+" WHERE cid = ?", args...)
				if err != nil {
					return err
				}
			}

			// 批量下架
			if len(offlineList) > 0 {
				for _, p := range offlineList {
					_, err := tx.Exec(
						"UPDATE lc_study_class SET status = ? WHERE cid = ?",
						p.status, p.cid,
					)
					if err != nil {
						return err
					}
				}
			}

			// 分类级功能开关继承：本次自动新增/更新的商品，按其所属分类(fenlei)
			// 从 lc_study_category 同步 6 项功能开关（改密/日志/暂停/周期/分数/时长）。
			// 分类配置为准，单向覆盖商品旧值；未配置这些列的旧库由 ensureCategoryConfigSchema
			// 补默认 0。仅对齐本轮实际写入的 cid，未被本次同步触达的商品不动。
			alignCids := make([]interface{}, 0, len(newDynamics)+len(updateList))
			for _, d := range newDynamics {
				alignCids = append(alignCids, d.CID)
			}
			for _, p := range updateList {
				alignCids = append(alignCids, p.cid)
			}
			if len(alignCids) > 0 {
				alignSQL := "UPDATE lc_study_class c JOIN lc_study_category cat ON CAST(c.fenlei AS UNSIGNED) = cat.id " +
					"SET c.can_modify_pwd = cat.can_modify_pwd, c.can_view_log = cat.can_view_log, c.can_pause_order = cat.can_pause_order, " +
					"c.set_cycle = cat.set_cycle, c.set_score = cat.set_score, c.set_duration = cat.set_duration " +
					"WHERE c.cid IN (" + SQLPlaceholders(len(alignCids)) + ")"
				if _, err := tx.Exec(alignSQL, alignCids...); err != nil {
					return err
				}
			}

			return nil
		})

		if err != nil {
			SyncLog.With("task_type", "product_sync").Errorf("[SyncScheduler] 接口ID=%d 批量事务执行失败: %v", interfaceID, err)
		} else {
			// 事务成功后再发上新动态（带 DB 生成的本地 cid，供用户端算价）
			for _, d := range newDynamics {
				insertProductDynamic(d)
			}
		}
	}

	SyncLog.With("task_type", "product_sync").Infof("【接口ID:%d】更新%d条商品，上架%d条商品，下架%d条商品",
		interfaceID, len(updateList), len(insertList), len(offlineList))

	// 同步完成后刷新 Class 缓存
	if len(insertList) > 0 || len(updateList) > 0 || len(offlineList) > 0 {
		_ = InvalidateClassCache()
	}
}

// parseCommaIDs 解析逗号分隔的ID列表
func parseCommaIDs(s string) []string {
	if s == "" {
		return []string{}
	}
	var result []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

// getMapKeys 获取 map 的所有 key
func getMapKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// isInList 检查值是否在列表中
func isInList(val string, list []string) bool {
	for _, item := range list {
		if val == item {
			return true
		}
	}
	return false
}

// findTargetCategory 根据配置查找目标分类
func findTargetCategory(item map[string]interface{}, mappings []struct {
	SourceType     string `json:"sourceType"`
	APICategoryID  string `json:"apiCategoryId"`
	NameKeyword    string `json:"nameKeyword"`
	TargetCategory string `json:"targetCategory"`
}) string {
	for _, mapping := range mappings {
		if mapping.SourceType == "apiCategory" {
			// 获取 fenlei，支持 string 或 number 类型
			var fenlei string
			if f, ok := item["fenlei"].(string); ok {
				fenlei = f
			} else if f, ok := item["fenlei"].(float64); ok {
				fenlei = strconv.FormatFloat(f, 'f', -1, 64)
			}
			if fenlei == mapping.APICategoryID {
				return mapping.TargetCategory
			}
		} else if mapping.SourceType == "nameKeyword" {
			name, _ := item["name"].(string)
			if strings.Contains(name, mapping.NameKeyword) {
				return mapping.TargetCategory
			}
		}
	}
	return ""
}

// processProductName 处理商品名称
func processProductName(item map[string]interface{}, nameRule struct {
	Type         string `json:"type"`
	FixedName    string `json:"fixedName"`
	ReplaceRules []struct {
		From string `json:"from"`
		To   string `json:"to"`
	} `json:"replaceRules"`
}) string {
	if nameRule.Type == "fixed" && nameRule.FixedName != "" {
		return nameRule.FixedName
	}

	name, _ := item["name"].(string)
	if name == "" {
		return ""
	}

	// 关键字替换
	for _, rule := range nameRule.ReplaceRules {
		if rule.From == "" && rule.To != "" {
			// from 为空，to 不为空时，把 to 加到原名称前面
			name = rule.To + name
		} else if rule.From != "" {
			name = strings.ReplaceAll(name, rule.From, rule.To)
		}
	}

	return name
}

// processProductPrice 处理商品价格
func processProductPrice(item map[string]interface{}, formula string) float64 {
	if formula == "" {
		price, _ := item["price"].(float64)
		return price
	}

	// 获取原始价格
	originalPrice := 0.0
	if p, ok := item["price"].(float64); ok {
		originalPrice = p
	} else if p, ok := item["price"].(string); ok {
		if parsed, err := strconv.ParseFloat(p, 64); err == nil {
			originalPrice = parsed
		}
	}

	// 计算价格
	return calculatePrice(originalPrice, formula)
}

// calculatePrice 根据公式计算价格（保留原业务逻辑）
func calculatePrice(price float64, formula string) float64 {
	// 替换变量
	formula = strings.ReplaceAll(formula, "price", strconv.FormatFloat(price, 'f', -1, 64))

	// 安全评估：只允许数学运算
	allowedChars := regexp.MustCompile(`^[0-9+\-*/().\s]+$`)
	if !allowedChars.MatchString(formula) {
		SyncLog.With("task_type", "product_sync").Errorf("价格公式包含非法字符: %s", formula)
		return price
	}

	// 执行计算
	result, err := evalFormula(formula)
	if err != nil {
		SyncLog.With("task_type", "product_sync").Errorf("价格计算失败: %v", err)
		return price
	}

	return result
}

// evalFormula 公式求值 - 支持基本数学运算
func evalFormula(formula string) (float64, error) {
	// 移除所有空格
	formula = strings.ReplaceAll(formula, " ", "")

	// 使用递归下降解析器
	expr := &exprParser{formula: formula}
	result, err := expr.parseExpression()
	if err != nil {
		return 0, err
	}
	return result, nil
}

type exprParser struct {
	formula string
	pos     int
}

func (p *exprParser) parseExpression() (float64, error) {
	return p.parseAddSub()
}

func (p *exprParser) parseAddSub() (float64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}

	for p.pos < len(p.formula) {
		op := p.formula[p.pos]
		if op != '+' && op != '-' {
			break
		}
		p.pos++
		right, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left = left + right
		} else {
			left = left - right
		}
	}
	return left, nil
}

func (p *exprParser) parseMulDiv() (float64, error) {
	left, err := p.parsePrimary()
	if err != nil {
		return 0, err
	}

	for p.pos < len(p.formula) {
		op := p.formula[p.pos]
		if op != '*' && op != '/' {
			break
		}
		p.pos++
		right, err := p.parsePrimary()
		if err != nil {
			return 0, err
		}
		if op == '*' {
			left = left * right
		} else {
			if right == 0 {
				return 0, fmt.Errorf("除数为零")
			}
			left = left / right
		}
	}
	return left, nil
}

func (p *exprParser) parsePrimary() (float64, error) {
	// 跳过空白
	for p.pos < len(p.formula) && p.formula[p.pos] == ' ' {
		p.pos++
	}

	if p.pos >= len(p.formula) {
		return 0, fmt.Errorf("意外的结束")
	}

	// 处理负数
	negative := false
	if p.formula[p.pos] == '-' {
		negative = true
		p.pos++
	}

	// 处理括号
	if p.formula[p.pos] == '(' {
		p.pos++
		result, err := p.parseExpression()
		if err != nil {
			return 0, err
		}
		if p.pos >= len(p.formula) || p.formula[p.pos] != ')' {
			return 0, fmt.Errorf("缺少右括号")
		}
		p.pos++
		if negative {
			return -result, nil
		}
		return result, nil
	}

	// 解析数字
	start := p.pos
	for p.pos < len(p.formula) {
		c := p.formula[p.pos]
		if (c >= '0' && c <= '9') || c == '.' {
			p.pos++
		} else {
			break
		}
	}

	if start == p.pos {
		return 0, fmt.Errorf("意外的字符: %c", p.formula[p.pos])
	}

	numStr := p.formula[start:p.pos]
	result, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, fmt.Errorf("无效数字: %s", numStr)
	}

	if negative {
		return -result, nil
	}
	return result, nil
}

// updateLastRunTime 更新任务上次执行时间
func updateLastRunTime(taskID int64, interfaceID int64) {
	query := "UPDATE lc_study_sync_task SET last_run_time = NOW() WHERE id = ?"
	if _, err := db.Exec(query, taskID); err != nil {
		SyncLog.With("task_type", "product_sync").Errorf("[SyncScheduler] 任务ID=%d 接口ID=%d 更新执行时间失败: %v", taskID, interfaceID, err)
	}
}

// proxyIPConfigItem describes the proxy IP select field stored in remarks.
type proxyIPConfigItem struct {
	Label    string   `json:"label"`
	Multiple bool     `json:"multiple"`
	Options  []string `json:"options"`
	Required bool     `json:"required"`
	Type     string   `json:"type"`
	Value    string   `json:"value"`
}

func newProxyIPConfigItem(cities []string) proxyIPConfigItem {
	return proxyIPConfigItem{
		Label:    "代理IP",
		Multiple: false,
		Options:  normalizeLonglongCities(cities),
		Required: false,
		Type:     "select",
		Value:    "proxyIp",
	}
}

func fetchLonglongCities(ctx context.Context, huoyuan *HuoyuanRow) ([]string, error) {
	if huoyuan == nil {
		return nil, fmt.Errorf("huoyuan config is nil")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(huoyuan.URL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("huoyuan URL is empty")
	}

	requestCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := CallExternalAPIRaw(requestCtx, http.MethodGet, baseURL+"/api/citys", map[string]string{
		"X-Uid":     huoyuan.User,
		"X-Api-Key": huoyuan.Pass,
	}, nil)
	if err != nil {
		return nil, err
	}

	var cities []string
	if err := json.Unmarshal(body, &cities); err != nil {
		return nil, &upstreamMessageError{cause: fmt.Errorf("invalid city list response: %w", err), raw: string(body)}
	}
	return normalizeLonglongCities(cities), nil
}

func buildLonglongServiceURL(baseURL, path, plat string) string {
	return strings.TrimRight(strings.TrimSpace(baseURL), "/") + path + "?plat=" + url.QueryEscape(plat)
}

func normalizeLonglongCities(cities []string) []string {
	result := make([]string, 0, len(cities))
	for _, city := range cities {
		city = strings.TrimSpace(city)
		if city != "" {
			result = append(result, city)
		}
	}
	return result
}

// buildProxyIpConfig builds a proxy IP config using the cities returned by the upstream.
func buildProxyIpConfig(cities ...[]string) string {
	var options []string
	if len(cities) > 0 {
		options = cities[0]
	}
	proxyIpConfig := []proxyIPConfigItem{newProxyIPConfigItem(options)}
	if jsonBytes, err := json.Marshal(proxyIpConfig); err == nil {
		return string(jsonBytes)
	}
	return "[]"
}

// mergeRemarksWithProxyIp 合并 remarks 与代理IP配置（零 JSON 反射优化版）
func mergeRemarksWithProxyIp(existing string, cities []string) string {
	proxyIPItem := newProxyIPConfigItem(cities)
	existing = strings.TrimSpace(existing)
	if existing == "" || existing == "[]" {
		return buildProxyIpConfig(cities)
	}

	var remarks []interface{}
	if err := json.Unmarshal([]byte(existing), &remarks); err == nil {
		found := false
		for _, rawItem := range remarks {
			item, ok := rawItem.(map[string]interface{})
			if !ok {
				continue
			}
			if value, ok := item["value"].(string); ok && value == "proxyIp" {
				item["options"] = proxyIPItem.Options
				found = true
			}
		}
		if !found {
			remarks = append(remarks, proxyIPItem)
		}
		if jsonBytes, err := json.Marshal(remarks); err == nil {
			return string(jsonBytes)
		}
	}

	proxyIPJSON, err := json.Marshal(proxyIPItem)
	if err != nil {
		return existing
	}
	if strings.HasSuffix(existing, "]") {
		return existing[:len(existing)-1] + "," + string(proxyIPJSON) + "]"
	}
	return existing
}
