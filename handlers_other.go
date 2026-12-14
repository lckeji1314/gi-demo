package main

import (
	"crypto/md5"
	"database/sql"
	"fmt"
	json "github.com/json-iterator/go"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// ================================

// dictDataCache 字典数据缓存（永久缓存，更新配置时主动失效）
var dictDataCache = NewRedisJSONCache[string, map[string][]DictOption](RedisDBConfigTpl, "dict", CacheNoTTL)

// ================================

// getUserSecuritySettings 从数据库读取用户的 2fayz 安全设置
func getUserSecuritySettings(uid int64) (changePwdVerify, changeApiKeyVerify, changeIpVerify bool) {
	var fayz *string
	_ = db.Get(&fayz, "SELECT 2fayz FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	val := SafeStr(fayz)
	parts := strings.Split(val, "|")
	if len(parts) >= 4 {
		changePwdVerify = parts[1] == "1"
		changeApiKeyVerify = parts[2] == "1"
		changeIpVerify = parts[3] == "1"
	}
	return
}

// 路由处理器
// ================================

// EpayConfig 易支付配置
type EpayConfig struct {
	API string
	PID string
	Key string
}

// getEpayConfig 从配置表读取易支付相关配置
func getEpayConfig() (*EpayConfig, error) {
	return getPaymentGatewayConfig("epay_api", "epay_pid", "epay_key", "易支付")
}

func getPaymentGatewayConfig(apiKey, pidKey, secretKey, gatewayName string) (*EpayConfig, error) {
	type configRow struct {
		ConfigKey   string `db:"config_key"`
		ConfigValue string `db:"config_value"`
	}
	var configs []configRow
	if pidKey == "" {
		if err := db.Select(&configs, "SELECT config_key, config_value FROM lc_study_config WHERE config_key IN (?, ?)", apiKey, secretKey); err != nil {
			return nil, fmt.Errorf("查询%s配置失败: %w", gatewayName, err)
		}
	} else {
		if err := db.Select(&configs, "SELECT config_key, config_value FROM lc_study_config WHERE config_key IN (?, ?, ?)", apiKey, pidKey, secretKey); err != nil {
			return nil, fmt.Errorf("查询%s配置失败: %w", gatewayName, err)
		}
	}

	cfg := &EpayConfig{}
	for _, c := range configs {
		switch strings.TrimSpace(c.ConfigKey) {
		case apiKey:
			cfg.API = strings.TrimRight(strings.TrimSpace(c.ConfigValue), "/")
		case pidKey:
			cfg.PID = strings.TrimSpace(c.ConfigValue)
		case secretKey:
			cfg.Key = strings.TrimSpace(c.ConfigValue)
		}
	}

	if cfg.API == "" || cfg.Key == "" || (pidKey != "" && cfg.PID == "") {
		return nil, fmt.Errorf("%s配置不完整", gatewayName)
	}

	return cfg, nil
}

// getPayMin 获取最小充值金额配置（pay_min），不存在则视为 0
func getPayMin() (float64, error) {
	var raw *string
	if err := db.Get(&raw, "SELECT config_value FROM lc_study_config WHERE config_key = 'pay_min' LIMIT 1"); err != nil {
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	if raw == nil || *raw == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(*raw), 64)
	if err != nil || v < 0 {
		return 0, nil
	}
	return v, nil
}

// md5Sign 生成 md5 签名
func md5Sign(src, key string) string {
	h := md5.New()
	_, _ = io.WriteString(h, src+key)
	return fmt.Sprintf("%x", h.Sum(nil))
}

// buildEpaySignString 生成易支付签名字符串（按 key 升序，排除 sign/sign_type）
func buildEpaySignString(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || k == "sign_type" || k == "signature" {
			continue
		}
		if strings.TrimSpace(v) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	return b.String()
}

// getUserRoutesHandler 获取用户路由信息
func getUserRoutesHandler(w http.ResponseWriter, r *http.Request) {
	// 直接断言，中间件保证了安全性
	uid := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(uid)

	userRoles := parseList(userInfo["roles"])
	userPerms := parseList(userInfo["permissions"])

	menusPtr, err := getMenusCached()
	if err != nil {
		sendError(w, "加载菜单失败", 500)
		return
	}
	filteredMenu := filterMenuByRoles(menusPtr, userRoles, userPerms)

	sendSuccess(w, filteredMenu, "获取路由信息成功")
}

// ================================
// 字典处理器
// ================================

func getDictDataHandler(w http.ResponseWriter, r *http.Request) {
	// 从数据库查询字典数据
	dictMap, err := queryDictDataFromDB()
	if err != nil {
		sendError(w, "获取字典数据失败", 500)
		return
	}

	sendSuccess(w, dictMap, "请求成功")
}

// queryDictDataFromDB 从数据库查询字典数据（带 Redis 永久缓存，更新配置时主动失效）
func queryDictDataFromDB() (map[string][]DictOption, error) {
	// 缓存命中则直接返回
	if hit := dictDataCache.Get("dict_data"); hit != nil {
		return hit.Value(), nil
	}

	// 未命中则查库
	data, err := queryDictDataFromDBRaw()
	if err != nil {
		return nil, err
	}

	// 写入永久缓存
	dictDataCache.Set("dict_data", data, CacheNoTTL)
	return data, nil
}

// queryDictDataFromDBRaw 从数据库查询字典数据（原始逻辑，供缓存未命中时调用）
func queryDictDataFromDBRaw() (map[string][]DictOption, error) {
	// 使用 sqlx 结构体映射查询配置
	type configRow struct {
		ConfigKey   string `db:"config_key"`
		ConfigValue string `db:"config_value"`
	}
	var configs []configRow
	if err := db.Select(&configs, "SELECT config_key, config_value FROM lc_study_config"); err != nil {
		return nil, fmt.Errorf("failed to query database: %v", err)
	}

	// 仅允许的字典 key 列表（严格限制）
	allowedKeys := map[string]bool{
		"hb_name":        true,
		"jg_price_scale": true,
		// 支付相关
		"online_recharge_switch": true, // 在线充值开关
		"is_alipay":              true, // 支付宝支付
		"is_wxpay":               true, // 微信支付
		"is_qqpay":               true, // QQ支付
		"is_usdtpay":             true, // USDT支付
		// 查课缓存
		"cache_course_switch": true, // 查课缓存设置开关
		// 基础设置
		"sitename":         true, // 网站昵称
		"agent_invite_reg": true, // 邀请码注册开关
		"agent_price":      true, // 代理开通手续费
		"keywords":         true, // 网站关键字
		"logo":             true, // 系统Logo
		"sykg":             true, // 启用水印
		"captcha_type":     true, // 验证码交互类型
	}

	dictMap := make(map[string][]DictOption)
	// 预先初始化，确保只返回这三个 key
	for k := range allowedKeys {
		dictMap[k] = []DictOption{}
	}

	// 用于去重： map[key]map[value]bool
	seen := make(map[string]map[string]bool)
	for k := range allowedKeys {
		seen[k] = make(map[string]bool)
	}

	for _, row := range configs {
		key := strings.TrimSpace(row.ConfigKey)
		valRaw := strings.TrimSpace(row.ConfigValue)
		// 只处理允许的 key，忽略其他所有配置，避免泄露信息
		if key == "" || valRaw == "" || !allowedKeys[key] {
			continue
		}

		// 尝试解析为 JSON 数组（优先支持对象数组 [{value,label}, ...]）
		var objArr []map[string]interface{}
		if err := json.Unmarshal([]byte(valRaw), &objArr); err == nil {
			for _, it := range objArr {
				// derive label/value
				var label interface{} = nil
				var value interface{} = nil
				if v, ok := it["label"]; ok {
					label = v
				}
				if v, ok := it["value"]; ok {
					value = v
				}
				if label == nil && value != nil {
					label = value
				}
				if value == nil && label != nil {
					value = label
				}
				ls := strings.TrimSpace(fmt.Sprintf("%v", label))
				vs := strings.TrimSpace(fmt.Sprintf("%v", value))
				if ls == "" || seen[key][vs] {
					continue
				}
				dictMap[key] = append(dictMap[key], DictOption{Label: ls, Value: vs})
				seen[key][vs] = true
			}
			continue
		}

		// 尝试解析为 JSON 字符串数组 ["a","b"]
		var arr []string
		if err := json.Unmarshal([]byte(valRaw), &arr); err == nil {
			for _, v := range arr {
				v = strings.TrimSpace(v)
				if v == "" || seen[key][v] {
					continue
				}
				dictMap[key] = append(dictMap[key], DictOption{Label: v, Value: v})
				seen[key][v] = true
			}
			continue
		}

		// 如果包含逗号，按逗号拆分
		if strings.Contains(valRaw, ",") {
			parts := strings.Split(valRaw, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" || seen[key][p] {
					continue
				}
				dictMap[key] = append(dictMap[key], DictOption{Label: p, Value: p})
				seen[key][p] = true
			}
			continue
		}

		// 否则按整字符串作为一个选项
		if !seen[key][valRaw] {
			dictMap[key] = append(dictMap[key], DictOption{Label: valRaw, Value: valRaw})
			seen[key][valRaw] = true
		}
	}

	// 最终只返回 allowedKeys 中预定义的三项（即使为空也返回空数组）
	result := make(map[string][]DictOption)
	for k := range allowedKeys {
		result[k] = dictMap[k]
	}

	return result, nil
}

// getPriceUnit 从配置中解析价格单位
func getPriceUnit() string {
	var configRow ConfigRowDB
	if err := db.Get(&configRow, "SELECT config_value FROM lc_study_config WHERE config_key = 'hb_name' LIMIT 1"); err == nil && configRow.ConfigValue != "" {
		s := strings.TrimSpace(configRow.ConfigValue)
		if s != "" {
			return s
		}
	}
	return "元"
}

// ================================
// 密钥管理处理器
// ================================

func toggleKeyHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		Action string `json:"action" validate:"required,oneof=enable disable regenerate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，无效的操作类型", 400)
		return
	}

	// 查询当前密钥状态
	type DockKeyRow struct {
		DockKey *string `db:"dock_key"`
		DockUID *string `db:"dock_uid"`
	}
	var dockKeyRow DockKeyRow
	db.Get(&dockKeyRow, "SELECT dock_key, dock_uid FROM lc_study_user WHERE uid = ?", uid)
	isEnabled := dockKeyRow.DockKey != nil && *dockKeyRow.DockKey != "" && *dockKeyRow.DockKey != "0"

	// 读取安全设置：是否需要2FA验证（后端强制校验，防止前端绕过）
	_, changeApiKeyVerify, _ := getUserSecuritySettings(uid)
	type google2faRow struct {
		Google2FaSecret *string `db:"google2fa_secret"`
	}
	var gRow google2faRow
	_ = db.Get(&gRow, "SELECT google2fa_secret FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	has2FA := SafeStr(gRow.Google2FaSecret) != ""
	requires2FA := has2FA && changeApiKeyVerify

	switch req.Action {
	case "enable":
		if isEnabled {
			sendError(w, "密钥服务已开通", 400)
			return
		}
		newKey := generateDockKey()
		newUid := generateDockUid()
		if requires2FA {
			cacheKey := fmt.Sprintf("%d|changeApiKey", uid)
			action := PendingAction{Action: "changeApiKey", NewValue: "enable", OldValue: "disabled"}
			data, _ := json.Marshal(action)
			pendingVerify2FACache.Set(cacheKey, string(data), CacheDefaultTTL)
			sendSuccess(w, map[string]interface{}{"requireVerify2FA": true}, "请完成双重验证以继续")
			return
		}
		// 哈希后存库，明文仅返回前端一次
		hashedKey := hashSHA256(newKey)
		hashedUid := hashSHA256(newUid)
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = ?, dock_uid = ? WHERE uid = ?", hashedKey, hashedUid, uid)
		if err != nil {
			sendError(w, "开通失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"dockUid": newUid, "dockKey": newKey, "keyStatus": true}, "密钥服务开通成功")

	case "disable":
		if !isEnabled {
			sendError(w, "密钥服务未开通", 400)
			return
		}
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = '0', dock_uid = '' WHERE uid = ?", uid)
		if err != nil {
			sendError(w, "关闭失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"keyStatus": false}, "密钥服务已关闭")

	case "regenerate":
		if !isEnabled {
			sendError(w, "密钥服务未开通，无法更换", 400)
			return
		}
		if requires2FA {
			cacheKey := fmt.Sprintf("%d|regenerateKey", uid)
			action := PendingAction{Action: "regenerateKey", NewValue: "regenerate", OldValue: "old"}
			data, _ := json.Marshal(action)
			pendingVerify2FACache.Set(cacheKey, string(data), CacheDefaultTTL)
			sendSuccess(w, map[string]interface{}{"requireVerify2FA": true}, "请完成双重验证以继续")
			return
		}
		newKey := generateDockKey()
		newUid := generateDockUid()
		// 哈希后存库，明文仅返回前端一次
		hashedKey := hashSHA256(newKey)
		hashedUid := hashSHA256(newUid)
		_, err := db.Exec("UPDATE lc_study_user SET dock_key = ?, dock_uid = ? WHERE uid = ?", hashedKey, hashedUid, uid)
		if err != nil {
			sendError(w, "更换失败", 500)
			return
		}
		invalidateUserCache(uid)
		invalidateDockAuthCache(uid)
		sendSuccess(w, map[string]interface{}{"dockUid": newUid, "dockKey": newKey, "keyStatus": true}, "密钥更换成功")
	}
}

// ================================
// IP白名单管理处理器
// ================================

func updateIpWhitelistHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		IpAddress string `json:"ipAddress"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	// 允许为空：用户不再对接时可清空白名单（清空后对接鉴权会因未配置IP被拒绝）
	req.IpAddress = strings.TrimSpace(req.IpAddress)

	// 查询当前IP白名单
	var oldIpAddress *string
	_ = db.Get(&oldIpAddress, "SELECT ip_address FROM lc_study_user WHERE uid = ?", uid)
	oldIp := SafeStr(oldIpAddress)
	if req.IpAddress == oldIp {
		sendError(w, "IP白名单未变更", 400)
		return
	}

	// 读取安全设置：是否需要2FA验证（后端强制校验，防止前端绕过）
	_, _, changeIpVerify := getUserSecuritySettings(uid)
	type google2faRow struct {
		Google2FaSecret *string `db:"google2fa_secret"`
	}
	var gRow google2faRow
	_ = db.Get(&gRow, "SELECT google2fa_secret FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	has2FA := SafeStr(gRow.Google2FaSecret) != ""
	requires2FA := has2FA && changeIpVerify

	if requires2FA {
		cacheKey := fmt.Sprintf("%d|changeIp", uid)
		action := PendingAction{Action: "changeIp", NewValue: req.IpAddress, OldValue: oldIp}
		data, _ := json.Marshal(action)
		pendingVerify2FACache.Set(cacheKey, string(data), CacheDefaultTTL)
		sendSuccess(w, map[string]interface{}{"requireVerify2FA": true}, "请完成双重验证以继续")
		return
	}

	// 无需2FA，直接保存
	_, err := db.Exec("UPDATE lc_study_user SET ip_address = ? WHERE uid = ?", CleanStr(req.IpAddress), uid)
	if err != nil {
		sendError(w, "保存失败", 500)
		return
	}
	invalidateUserCache(uid)
	invalidateDockAuthCache(uid)
	enqueueCfIPSync(uid, oldIp, req.IpAddress)
	sendSuccess(w, nil, "IP白名单保存成功")
}

// ================================
// 辅助函数
// ================================

// convertOidsToInterface 将字符串切片转换为 interface{} 切片
func convertOidsToInterface(oids []string) []interface{} {
	result := make([]interface{}, len(oids))
	for i, oid := range oids {
		result[i] = oid
	}
	return result
}

// formatLogItem 严格根据模板配置处理日志时间与内容，不作任何额外猜测和降级
func formatLogItem(log map[string]interface{}, cfg *RespMapConfig) map[string]interface{} {
	formatted := make(map[string]interface{})
	formatted["time"] = ""
	formatted["content"] = ""

	if cfg == nil {
		return formatted
	}

	// 1. 严格解析时间字段
	if cfg.TimeField != "" {
		timeFields := strings.Split(cfg.TimeField, ",")
		for _, field := range timeFields {
			field = strings.TrimSpace(field)
			if v, exists := log[field]; exists && v != nil {
				formatted["time"] = fmt.Sprintf("%v", v)
				break
			}
		}
	}

	// 2. 严格解析内容字段
	if cfg.ContentField != "" {
		contentFields := strings.Split(cfg.ContentField, ",")
		for _, field := range contentFields {
			field = strings.TrimSpace(field)
			if v, exists := log[field]; exists && v != nil {
				formatted["content"] = fmt.Sprintf("%v", v)
				break
			}
		}
	}

	return formatted
}

// ================================
// 系统日志处理器
// ================================

// getSystemLogsHandler 获取系统日志列表
func getSystemLogsHandler(w http.ResponseWriter, r *http.Request) {
	// 【移除】r.Method 检查

	// 获取登录用户信息用于权限判断
	requestUID := mustGetUID(r)

	// 查询用户角色
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	roles := userInfo["roles"]
	// 判断是否为管理员
	isAdmin := hasRole(roles, "role_admin")

	// 解析查询参数
	page, pageSize, offset := getPageParams(r)
	// 此接口默认 pageSize 为 10
	if pageSize > 100 {
		pageSize = 100
	}
	title := r.URL.Query().Get("title")
	content := r.URL.Query().Get("content")
	uidStr := r.URL.Query().Get("uid")
	operationTime := r.URL.Query().Get("operationTime")

	// 构建查询条件
	whereClause := "1=1"
	args := []interface{}{}

	// 非管理员只能看自己的日志
	if !isAdmin {
		whereClause += " AND uid = ?"
		args = append(args, requestUID)
	}

	// 管理员可以通过 uid 参数搜索指定用户的日志
	if isAdmin && uidStr != "" {
		uid, err := strconv.ParseInt(uidStr, 10, 64)
		if err == nil && uid > 0 {
			whereClause += " AND uid = ?"
			args = append(args, uid)
		}
	}

	if title != "" {
		// 标题来自前端枚举，精确匹配以区分本站日志和 API 对接日志。
		whereClause += " AND title = ?"
		args = append(args, title)
	}

	if content != "" {
		whereClause += " AND content LIKE ?"
		args = append(args, "%"+content+"%")
	}

	// 日期时间查询，适配精确时间 YYYY-MM-DD HH:mm:ss 或日期 YYYY-MM-DD 格式
	if operationTime != "" {
		// 判断是否为完整时间格式（包含时间部分）
		if len(operationTime) > 10 {
			// 精确时间查询，直接匹配
			whereClause += " AND DATE_FORMAT(operation_time, '%Y-%m-%d %H:%i:%s') = ?"
			args = append(args, operationTime)
		} else {
			// 日期查询，匹配当天所有记录
			whereClause += " AND DATE(operation_time) = ?"
			args = append(args, operationTime)
		}
	}

	// 查询总数
	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM lc_study_logs WHERE %s", whereClause)
	if err := db.Get(&total, countQuery, args...); err != nil {
		sendError(w, "查询日志总数失败", 500)
		return
	}

	// 查询日志列表（使用 sqlx 结构体映射）
	type LogRecord struct {
		ID              int64  `db:"id"`
		Title           string `db:"title"`
		Content         string `db:"content"`
		OperationTime   string `db:"operation_time"`
		ConsumeAmount   string `db:"consume_amount"`
		RemainingAmount string `db:"remaining_amount"`
		UID             int64  `db:"uid"`
	}
	var logRecords []LogRecord
	query := fmt.Sprintf(`
		SELECT id, title, content, DATE_FORMAT(operation_time, '%%Y-%%m-%%d %%H:%%i:%%s') as operation_time, consume_amount, remaining_amount, uid
		FROM lc_study_logs
		WHERE %s
		ORDER BY operation_time DESC
		LIMIT ? OFFSET ?
	`, whereClause)
	args = append(args, pageSize, offset)
	err = db.Select(&logRecords, query, args...)
	if err != nil {
		sendError(w, "查询日志列表失败", 500)
		return
	}

	logs := []map[string]interface{}{}
	for _, log := range logRecords {
		logMap := map[string]interface{}{
			"id":               log.ID,
			"title":            log.Title,
			"content":          log.Content,
			"operation_time":   log.OperationTime,
			"consume_amount":   log.ConsumeAmount,
			"remaining_amount": log.RemainingAmount,
			"uid":              log.UID,
		}
		logs = append(logs, logMap)
	}

	sendSuccess(w, map[string]interface{}{
		"records":  logs,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	}, "查询成功")
}

// getRecentUpdatesHandler 项目动态列表：读商品动态表(lc_study_product_dynamics)，
// 返回 上新/涨价/降价/改名/说明更新/下架 事件，价格类事件带当前用户价。不返回任何敏感信息。
func getRecentUpdatesHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	page, pageSize, offset := getPageParams(r)
	changeType := strings.TrimSpace(r.URL.Query().Get("type"))

	// 允许的类型白名单，避免 SQL 注入 & 非法值
	validType := map[string]bool{
		"new": true, "price_up": true, "price_down": true,
		"rename": true, "content": true, "offline": true,
	}

	where := ""
	args := []interface{}{}
	if changeType != "" && validType[changeType] {
		where = "WHERE change_type = ?"
		args = append(args, changeType)
	}

	// 总数
	var total int
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM lc_study_product_dynamics "+where, args...).Scan(&total)

	type dynRow struct {
		Cid         int64   `db:"cid"`
		ProductName string  `db:"product_name"`
		ChangeType  string  `db:"change_type"`
		OldValue    *string `db:"old_value"`
		NewValue    *string `db:"new_value"`
		Fenlei      int64   `db:"fenlei"`
		CreatedAt   string  `db:"created_at"`
	}

	listArgs := append(append([]interface{}{}, args...), pageSize, offset)
	var rows []dynRow
	query := "SELECT cid, product_name, change_type, old_value, new_value, fenlei, created_at " +
		"FROM lc_study_product_dynamics " + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	if err := db.SelectContext(ctx, &rows, query, listArgs...); err != nil {
		sendError(w, "查询动态失败，请稍后重试", 500)
		return
	}

	pledgePrices := GetUserPledgePricesCached(ctx, uid)

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		item := map[string]interface{}{
			"cid":         row.Cid,
			"name":        row.ProductName,
			"change_type": row.ChangeType,
			"category_id": row.Fenlei,
			"created_at":  row.CreatedAt,
		}
		if row.OldValue != nil {
			item["old_value"] = *row.OldValue
		}
		if row.NewValue != nil {
			item["new_value"] = *row.NewValue
		}

		// 价格类事件：算当前用户价（含密价/等级）
		if row.ChangeType == "new" || row.ChangeType == "price_up" || row.ChangeType == "price_down" {
			if unitPrice, err := GetFinalProductPrice(ctx, uid, row.Cid); err == nil {
				item["user_price"] = DecimalToFloat64(unitPrice)
			}
			_, isPledge := pledgePrices[row.Cid]
			item["is_pledge"] = isPledge
		}

		records = append(records, item)
	}

	sendSuccess(w, map[string]interface{}{
		"records":  records,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	}, "查询成功")
}

// getPriceDescriptionHandler 获取价格说明列表
func getPriceDescriptionHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	pledgePrices := GetUserPledgePricesCached(ctx, uid)

	// 解析分页参数
	page, pageSize, offset := getPageParams(r)

	// 解析搜索参数（支持 name、content、cid 模糊搜索，category_id 精确过滤）
	keyword := r.URL.Query().Get("keyword")
	categoryIDStr := r.URL.Query().Get("category_id")

	var cidFilter int64 = 0
	var nameFilter string = ""
	var contentFilter string = ""
	var fenleiFilter string = ""

	// keyword 同时匹配 cid、name、content
	if keyword != "" {
		if cid, err := strconv.ParseInt(keyword, 10, 64); err == nil && cid > 0 {
			cidFilter = cid
		} else {
			nameFilter = keyword
			contentFilter = keyword
		}
	}

	if categoryIDStr != "" {
		fenleiFilter = categoryIDStr
	}

	// 使用缓存查询（status=1，keyword 模糊，category_id 精确）
	allClasses := QueryClassesFromCache(cidFilter, nameFilter, 1, fenleiFilter, "", contentFilter)
	// ===================== 新增：按 cid 从小到大排序 =====================
	sort.Slice(allClasses, func(i, j int) bool {
		return allClasses[i].Cid < allClasses[j].Cid
	})
	// ==================================================================
	total := len(allClasses)

	// 分页
	var records []map[string]interface{}
	if offset >= total {
		records = []map[string]interface{}{}
	} else {
		end := offset + pageSize
		if end > total {
			end = total
		}
		for _, c := range allClasses[offset:end] {
			_, isPledge := pledgePrices[c.Cid]

			unitPrice, err := GetFinalProductPrice(ctx, uid, c.Cid)
			var priceVal float64
			if err == nil {
				priceVal = DecimalToFloat64(unitPrice)
			} else {
				priceVal, _ = strconv.ParseFloat(c.Price, 64)
			}
			fenleiVal := int64(0)
			if c.Fenlei != "" {
				if f, err := strconv.ParseInt(c.Fenlei, 10, 64); err == nil {
					fenleiVal = f
				}
			}
			records = append(records, map[string]interface{}{
				"id":          c.Cid,
				"category_id": fenleiVal,
				"name":        c.Name,
				"is_pledge":   isPledge,
				"content":     c.Content,
				"price":       priceVal,
			})
		}
	}

	sendSuccess(w, map[string]interface{}{
		"records":  records,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	}, "查询成功")
}

// ================================
// 工单相关接口
// ================================

// TicketItem 工单项
type TicketItem struct {
	ID              string `json:"id" db:"id"`
	UID             string `json:"uid,omitempty" db:"uid"`
	OrderID         string `json:"order_id" db:"order_id"`
	SuperOrderID    string `json:"super_order_id,omitempty" db:"super_order_id"`
	Account         string `json:"account" db:"account"`
	Password        string `json:"password" db:"password"`
	CourseName      string `json:"course_name" db:"course_name"`
	OrderStatus     string `json:"order_status" db:"order_status"`
	OrderDockStatus string `json:"order_dockstatus,omitempty" db:"order_dockstatus"`
	Remarks         string `json:"remarks" db:"remarks"`
	OrderExists     bool   `json:"order_exists" db:"order_exists"`
	Title           string `json:"title" db:"title"`
	Content         string `json:"content" db:"content"`
	Answer          string `json:"answer" db:"answer"`
	Status          int    `json:"status" db:"status"` // 0-待回复 1-已回复
	CreatedAt       string `json:"created_at" db:"created_at"`
}

// TicketListRequest 工单列表请求参数
type TicketListRequest struct {
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Status   string `json:"status"`  // ""-全部 "0"-待回复 "1"-已回复
	Keyword  string `json:"keyword"` // 搜索标题/订单号/内容
}

// getTicketListHandler 获取工单列表
func getTicketListHandler(w http.ResponseWriter, r *http.Request) {
	// 【移除】r.Method 检查

	// 获取登录用户信息用于权限判断
	requestUID := mustGetUID(r)

	// 查询用户角色
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	roles := userInfo["roles"]
	// 判断是否为管理员
	isAdmin := hasRole(roles, "role_admin")

	// 解析查询参数
	page, pageSize, offset := getPageParams(r)
	// 移除 pageSize 最大 100 限制，允许正常分页
	status := r.URL.Query().Get("status")
	keyword := r.URL.Query().Get("keyword")

	// 构建查询条件
	whereClause := "1=1"
	args := []interface{}{}
	// 网课工单记录正整数货源 ID；空值、0 或货源不匹配的记录不能跨订单域碰撞关联。
	orderJoin := "o.oid = t.order_id AND t.platform > 0 AND o.hid = t.platform"

	// 非管理员只能看自己的工单
	if !isAdmin {
		whereClause += " AND t.uid = ?"
		args = append(args, requestUID)
		// 工单中的订单号不能代替订单归属校验，避免异常关联泄露他人的账号密码。
		orderJoin += " AND o.uid = t.uid"
	}

	if status == "0" || status == "1" {
		whereClause += " AND t.status = ?"
		args = append(args, status)
	}

	if keyword != "" {
		whereClause += " AND (t.title LIKE ? OR t.order_id LIKE ? OR t.super_order_id LIKE ? OR t.content LIKE ?)"
		args = append(args, "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}

	// 查询总数
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM lc_study_tickets t WHERE %s", whereClause)
	var total int64
	if err := db.Get(&total, countQuery, args...); err != nil {
		sendError(w, "查询总数失败，请稍后重试", 500)
		return
	}

	// 左连接保留已删除订单、缺少来源或无权关联订单的工单，订单字段统一返回空字符串。
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, pageSize, offset)

	query := fmt.Sprintf(`
		SELECT t.id, t.uid, t.order_id, t.super_order_id,
			COALESCE(o.user, '') AS account,
			COALESCE(o.pass, '') AS password, COALESCE(o.kcname, '') AS course_name,
			COALESCE(o.status, '') AS order_status, COALESCE(o.remarks, '') AS remarks,
			o.oid IS NOT NULL AS order_exists,
			CASE WHEN o.uid = t.uid THEN COALESCE(o.dockstatus, '') ELSE '' END AS order_dockstatus,
			t.title, t.content, t.answer, t.status, DATE_FORMAT(t.created_at, '%%Y-%%m-%%d %%H:%%i:%%s') AS created_at
		FROM lc_study_tickets t
		LEFT JOIN lc_study_order o ON %s
		WHERE %s
		ORDER BY t.created_at DESC
		LIMIT ? OFFSET ?
	`, orderJoin, whereClause)

	var records []TicketItem
	if err := db.Select(&records, query, queryArgs...); err != nil {
		sendError(w, "查询列表失败，请稍后重试", 500)
		return
	}
	// 非管理员不返回用户 UID 和源台订单 ID，空值通过 omitempty 从 JSON 中省略。
	if !isAdmin {
		for i := range records {
			records[i].UID = ""
			records[i].SuperOrderID = ""
			records[i].OrderDockStatus = ""
		}
	}

	sendSuccess(w, map[string]interface{}{
		"records":  records,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
	}, "查询成功")
}

// replyTicketHandler 回复工单
func replyTicketHandler(w http.ResponseWriter, r *http.Request) {
	// 【移除】r.Method 检查

	var req struct {
		ID     string `json:"id" validate:"required"`
		Answer string `json:"reply" validate:"required"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，id和回复内容不能为空", 400)
		return
	}

	// 更新工单回复状态
	query := `UPDATE lc_study_tickets SET answer = ?, status = 1 WHERE id = ?`
	result, err := db.Exec(query, CleanStr(req.Answer), req.ID)
	if err != nil {
		sendError(w, "回复失败", 500)
		return
	}

	affected, _ := result.RowsAffected()
	if affected == 0 {
		sendError(w, "工单不存在", 404)
		return
	}

	sendSuccess(w, nil, "回复成功")
}

// deleteTicketHandler 删除工单（支持批量删除）
func deleteTicketHandler(w http.ResponseWriter, r *http.Request) {
	// 【移除】r.Method 检查

	var req struct {
		IDs []string `json:"ids" validate:"required,min=1"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，ids不能为空", 400)
		return
	}

	// 批量删除工单
	placeholders := make([]string, len(req.IDs))
	args := make([]interface{}, len(req.IDs))
	for i, id := range req.IDs {
		placeholders[i] = "?"
		args[i] = id
	}

	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	query := fmt.Sprintf(`DELETE FROM lc_study_tickets WHERE id IN (%s)`, strings.Join(placeholders, ","))
	if !isAdmin {
		query += " AND uid = ?"
		args = append(args, requestUID)
	}
	result, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "删除失败", 500)
		return
	}

	affected, _ := result.RowsAffected()
	if affected == 0 {
		sendError(w, "工单不存在", 404)
		return
	}

	sendSuccess(w, map[string]interface{}{"deleted": affected}, "删除成功")
}

// calculateSimilarity 计算两个字符串的相似度（基于编辑距离）
// 返回 0-100 的整数
func calculateSimilarity(s1, s2 string) int {
	if s1 == s2 {
		return 100
	}
	if len(s1) == 0 || len(s2) == 0 {
		return 0
	}

	// 使用简单的包含匹配作为快速路径
	if strings.Contains(s1, s2) || strings.Contains(s2, s1) {
		// 计算包含程度，根据长度比例动态调整相似度
		minLen := len(s1)
		maxLen := len(s2)
		if len(s2) < minLen {
			minLen = len(s2)
			maxLen = len(s1)
		}
		if maxLen == 0 {
			return 0
		}
		// 长度比例越接近1，相似度越高（80-95分区间）
		ratio := float64(minLen) / float64(maxLen)
		similarity := int(80 + ratio*15)
		return similarity
	}

	// 计算编辑距离
	dist := levenshteinDistance(s1, s2)
	maxLen := len(s1)
	if len(s2) > maxLen {
		maxLen = len(s2)
	}
	if maxLen == 0 {
		return 0
	}

	sim := (1.0 - float64(dist)/float64(maxLen)) * 100
	return int(sim + 0.5)
}

// levenshteinDistance 计算编辑距离
func levenshteinDistance(s1, s2 string) int {
	if len(s1) == 0 {
		return len(s2)
	}
	if len(s2) == 0 {
		return len(s1)
	}

	// 使用优化的空间复杂度版本
	row := make([]int, len(s2)+1)
	for i := 0; i <= len(s2); i++ {
		row[i] = i
	}

	for i := 1; i <= len(s1); i++ {
		prev := row[0]
		row[0] = i
		for j := 1; j <= len(s2); j++ {
			old := row[j]
			if s1[i-1] == s2[j-1] {
				row[j] = prev
			} else {
				min := prev
				if row[j] < min {
					min = row[j]
				}
				if row[j-1] < min {
					min = row[j-1]
				}
				row[j] = min + 1
			}
			prev = old
		}
	}

	return row[len(s2)]
}

// InvalidateDictDataCache 使字典数据缓存失效（后台配置更新时调用）
func InvalidateDictDataCache() {
	dictDataCache.Delete("dict_data")
}
