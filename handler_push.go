package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// ================================
// ShowDoc 推送通知模块
// ================================
// tuisongtoken — ShowDoc 推送地址（直接是完整 URL）
// tongzhi      — 通知开关 JSON
// 数据库配置表：
//   msg_login_success   msg_login_fail
//   msg_refund_arrival  msg_workorder_progress
// ================================

const (
	NoticeKeyLoginSuccess   = "loginSuccess"
	NoticeKeyLoginWarning   = "loginWarning"
	NoticeKeyPasswordChange = "passwordChange"
	NoticeKeyRefund         = "refund"
	NoticeKeyWorkOrder      = "workOrder"
)

const (
	ipLocationConfigPrefix          = "ip_location_api_"
	ipLocationAPIURLConfigKey       = ipLocationConfigPrefix + "url"
	ipLocationAPIMethodConfigKey    = ipLocationConfigPrefix + "method"
	ipLocationAPIEncodeConfigKey    = ipLocationConfigPrefix + "encode"
	ipLocationAPIParamsConfigKey    = ipLocationConfigPrefix + "params"
	ipLocationAPIHeadersConfigKey   = ipLocationConfigPrefix + "headers"
	ipLocationResponsePathConfigKey = ipLocationConfigPrefix + "response_path"
)

var ipLocationCache = NewRedisJSONCache[string, string](RedisDBUserRuntime, "ip:location", 24*time.Hour)

type UserNoticeSettings struct {
	LoginSuccess   bool `json:"loginSuccess"`
	LoginWarning   bool `json:"loginWarning"`
	PasswordChange bool `json:"passwordChange"`
	Refund         bool `json:"refund"`
	WorkOrder      bool `json:"workOrder"`
}

type PushTask struct {
	UID          int64
	Title        string
	Content      string
	SceneKey     string
	Username     string
	Nickname     string
	IP           string
	Location     string
	Reason       string
	OrderNo      string
	Amount       string
	RefundMethod string
	Status       string
	TicketID     string
	TicketTitle  string
	ReplyContent string
}

type ipLocationAPIConfig struct {
	URL          string
	Method       string
	Encode       string
	Params       map[string]string
	Headers      map[string]string
	ResponsePath string
}

type configValueGetter func(string) (string, error)

const pushWorkerCount = 5

var (
	pushChan   = make(chan PushTask, 200)
	pushStopCh chan struct{}
	pushWg     sync.WaitGroup
)

func StartPushWorker() {
	pushStopCh = make(chan struct{})
	for i := 0; i < pushWorkerCount; i++ {
		pushWg.Add(1)
		go pushWorker(i)
	}
}

func StopPushWorker() {
	if pushStopCh == nil {
		return
	}
	select {
	case <-pushStopCh:
		return
	default:
		close(pushStopCh)
	}
	pushWg.Wait()
}

func pushWorker(id int) {
	defer pushWg.Done()
	for {
		select {
		case <-pushStopCh:
			return
		case task, ok := <-pushChan:
			if !ok {
				return
			}
			doPush(task)
		}
	}
}

func doPush(task PushTask) {
	if task.Location == "" {
		task.Location = getIPLocation(task.IP)
	}
	token, settings, err := getUserPushConfig(task.UID)
	if err != nil {
		return
	}
	if strings.TrimSpace(token) == "" {
		return
	}
	if !isNoticeEnabled(settings, task.SceneKey) {
		return
	}

	var content string
	// task.Content 已预渲染（如全量广播场景），直接使用
	if task.Content != "" {
		content = task.Content
	} else {
		template, err := getMsgTemplate(task.SceneKey)
		if err != nil || template == "" {
			return
		}
		content = renderTemplate(template, task)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()
	err = callShowdoc(ctx, token, task.Title, content)
	if err != nil {
		logUpstreamFailure(ctx, "showdoc.push", err, "")
	}
}

func getUserPushConfig(uid int64) (token string, settings UserNoticeSettings, err error) {
	type row struct {
		Tuisongtoken *string `db:"tuisongtoken"`
		Tongzhi      *string `db:"tongzhi"`
	}
	var r row
	err = db.Get(&r, "SELECT tuisongtoken, tongzhi FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	if err != nil {
		return "", settings, err
	}
	token = SafeStr(r.Tuisongtoken)
	tongzhiStr := SafeStr(r.Tongzhi)
	if tongzhiStr != "" {
		if err := json.Unmarshal([]byte(tongzhiStr), &settings); err != nil {
			settings = UserNoticeSettings{}
		}
	} else {
		settings = UserNoticeSettings{}
	}
	return token, settings, nil
}

func isNoticeEnabled(s UserNoticeSettings, key string) bool {
	switch key {
	case NoticeKeyLoginSuccess:
		return s.LoginSuccess
	case NoticeKeyLoginWarning:
		return s.LoginWarning
	case NoticeKeyPasswordChange:
		return s.PasswordChange
	case NoticeKeyRefund:
		return s.Refund
	case NoticeKeyWorkOrder:
		return s.WorkOrder
	default:
		return false
	}
}

func isIPLocationConfigKey(key string) bool {
	return strings.HasPrefix(key, ipLocationConfigPrefix)
}

func validateIPLocationConfigValue(key, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	switch key {
	case ipLocationAPIURLConfigKey:
		u, err := url.ParseRequestURI(renderIPLocationValue(value, "127.0.0.1"))
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("IP归属地 API 地址必须是有效的 http/https URL")
		}
	case ipLocationAPIMethodConfigKey:
		method := strings.ToUpper(value)
		if method != http.MethodGet && method != http.MethodPost {
			return fmt.Errorf("IP归属地请求方式仅支持 GET、POST")
		}
	case ipLocationAPIEncodeConfigKey:
		encode := strings.ToLower(value)
		if encode != "form" && encode != "json" {
			return fmt.Errorf("IP归属地 POST 参数格式仅支持 form、json")
		}
	case ipLocationAPIParamsConfigKey:
		if _, err := parseIPLocationStringMap(value, "请求参数"); err != nil {
			return err
		}
	case ipLocationAPIHeadersConfigKey:
		if _, err := parseIPLocationStringMap(value, "请求头"); err != nil {
			return err
		}
	}
	return nil
}

func parseIPLocationStringMap(raw, fieldName string) (map[string]string, error) {
	values := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return values, nil
	}
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("IP归属地%s必须是字符串键值 JSON 对象: %w", fieldName, err)
	}
	return values, nil
}

func loadIPLocationAPIConfig(getValue configValueGetter) (ipLocationAPIConfig, error) {
	keys := []string{
		ipLocationAPIURLConfigKey,
		ipLocationAPIMethodConfigKey,
		ipLocationAPIEncodeConfigKey,
		ipLocationAPIParamsConfigKey,
		ipLocationAPIHeadersConfigKey,
		ipLocationResponsePathConfigKey,
	}
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		value, err := getValue(key)
		if err != nil {
			return ipLocationAPIConfig{}, fmt.Errorf("读取 IP归属地配置[%s]失败: %w", key, err)
		}
		values[key] = strings.TrimSpace(value)
	}

	if values[ipLocationAPIURLConfigKey] == "" {
		return ipLocationAPIConfig{}, fmt.Errorf("IP归属地 API 地址未配置")
	}
	if err := validateIPLocationConfigValue(ipLocationAPIURLConfigKey, values[ipLocationAPIURLConfigKey]); err != nil {
		return ipLocationAPIConfig{}, err
	}

	method := strings.ToUpper(values[ipLocationAPIMethodConfigKey])
	if method == "" {
		return ipLocationAPIConfig{}, fmt.Errorf("IP归属地请求方式未配置")
	}
	if err := validateIPLocationConfigValue(ipLocationAPIMethodConfigKey, method); err != nil {
		return ipLocationAPIConfig{}, err
	}

	encode := strings.ToLower(values[ipLocationAPIEncodeConfigKey])
	if method == http.MethodPost {
		if encode == "" {
			return ipLocationAPIConfig{}, fmt.Errorf("IP归属地 POST 参数格式未配置")
		}
		if err := validateIPLocationConfigValue(ipLocationAPIEncodeConfigKey, encode); err != nil {
			return ipLocationAPIConfig{}, err
		}
	}

	params, err := parseIPLocationStringMap(values[ipLocationAPIParamsConfigKey], "请求参数")
	if err != nil {
		return ipLocationAPIConfig{}, err
	}
	headers, err := parseIPLocationStringMap(values[ipLocationAPIHeadersConfigKey], "请求头")
	if err != nil {
		return ipLocationAPIConfig{}, err
	}
	responsePath := values[ipLocationResponsePathConfigKey]
	if responsePath == "" {
		return ipLocationAPIConfig{}, fmt.Errorf("IP归属地响应字段路径未配置")
	}

	if !containsIPLocationPlaceholder(values[ipLocationAPIURLConfigKey], params, headers) {
		return ipLocationAPIConfig{}, fmt.Errorf("IP归属地配置未包含 {ip} 或 {{ip}} 变量")
	}

	return ipLocationAPIConfig{
		URL:          values[ipLocationAPIURLConfigKey],
		Method:       method,
		Encode:       encode,
		Params:       params,
		Headers:      headers,
		ResponsePath: responsePath,
	}, nil
}

func containsIPLocationPlaceholder(requestURL string, maps ...map[string]string) bool {
	if strings.Contains(requestURL, "{ip}") {
		return true
	}
	for _, values := range maps {
		for _, value := range values {
			if strings.Contains(value, "{ip}") {
				return true
			}
		}
	}
	return false
}

func renderIPLocationValue(value, ip string) string {
	return strings.NewReplacer("{{ip}}", ip, "{ip}", ip).Replace(value)
}

func renderIPLocationMap(values map[string]string, ip string) map[string]string {
	rendered := make(map[string]string, len(values))
	for key, value := range values {
		rendered[key] = renderIPLocationValue(value, ip)
	}
	return rendered
}

func queryIPLocation(ctx context.Context, cfg ipLocationAPIConfig, ip string) (string, error) {
	requestURL := renderIPLocationValue(cfg.URL, url.QueryEscape(ip))
	body, statusCode, err := HttpDo(
		ctx,
		cfg.Method,
		requestURL,
		renderIPLocationMap(cfg.Params, ip),
		renderIPLocationMap(cfg.Headers, ip),
		cfg.Encode,
		5000,
	)
	if err != nil {
		return "", err
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%s", upstreamMessageFromRaw(string(body), fmt.Sprintf("IP归属地 API 返回状态码 %d", statusCode)))
	}

	location := strings.TrimSpace(gjson.GetBytes(body, cfg.ResponsePath).String())
	if location == "" {
		return "", fmt.Errorf("IP归属地 API 响应字段[%s]为空", cfg.ResponsePath)
	}
	return location, nil
}

// getIPLocation 查询 IP 归属地（Redis缓存，TTL 24小时），请求配置来自系统配置。
func getIPLocation(ip string) string {
	if ip == "" {
		return ""
	}
	// 命中 Redis 缓存
	if item := ipLocationCache.Get(ip); item != nil {
		return item.Value()
	}
	// 内部 IP / 保留地址直接返回
	if strings.HasPrefix(ip, "192.168.") || strings.HasPrefix(ip, "10.") ||
		strings.HasPrefix(ip, "172.16.") || strings.HasPrefix(ip, "127.") ||
		ip == "localhost" {
		return "内网"
	}
	cfg, err := loadIPLocationAPIConfig(GetConfigFromDB)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)
	defer finishDiagnostics()
	location, err := queryIPLocation(ctx, cfg, ip)
	if err != nil {
		logUpstreamFailure(ctx, "ip-location", err, "")
		return ""
	}
	ipLocationCache.Set(ip, location, CacheDefaultTTL)
	return location
}

func getMsgTemplate(sceneKey string) (string, error) {
	keyMap := map[string]string{
		NoticeKeyLoginSuccess:   "msg_login_success",
		NoticeKeyLoginWarning:   "msg_login_fail",
		NoticeKeyPasswordChange: "msg_password_change",
		NoticeKeyRefund:         "msg_refund_arrival",
		NoticeKeyWorkOrder:      "msg_workorder_progress",
	}
	configKey, ok := keyMap[sceneKey]
	if !ok {
		return "", fmt.Errorf("unknown scene key")
	}
	val, err := GetConfigFromDB(configKey)
	if err != nil || val == "" {
		return "", err
	}
	return val, nil
}

func renderTemplate(template string, task PushTask) string {
	now := time.Now().Format("2006-01-02 15:04:05")
	replacer := strings.NewReplacer(
		"{{uid}}", fmt.Sprintf("%d", task.UID),
		"{uid}", fmt.Sprintf("%d", task.UID),
		"{{user}}", task.Username,
		"{user}", task.Username,
		"{{username}}", task.Username,
		"{username}", task.Username,
		"{{nickname}}", task.Nickname,
		"{nickname}", task.Nickname,
		"{{time}}", now,
		"{time}", now,
		"{{ip}}", task.IP,
		"{ip}", task.IP,
		"{{location}}", task.Location,
		"{location}", task.Location,
		"{{content}}", task.Content,
		"{content}", task.Content,
		"{{reason}}", task.Reason,
		"{reason}", task.Reason,
		"{{extra}}", "",
		"{extra}", "",
		"{{order_no}}", task.OrderNo,
		"{order_no}", task.OrderNo,
		"{{amount}}", task.Amount,
		"{amount}", task.Amount,
		"{{status}}", task.Status,
		"{status}", task.Status,
		"{{ticket_id}}", task.TicketID,
		"{ticket_id}", task.TicketID,
		"{{title}}", task.TicketTitle,
		"{title}", task.TicketTitle,
		"{{reply_content}}", task.ReplyContent,
		"{reply_content}", task.ReplyContent,
	)
	return replacer.Replace(template)
}

// tuisongtoken 直接就是完整 URL，直接 POST 到该地址
func callShowdoc(ctx context.Context, pushUrl string, title string, content string) error {
	if pushUrl == "" {
		return fmt.Errorf("url is empty")
	}

	// ⭐️ 使用 Go 标准库自动处理表单 URL 编码，彻底解决乱码问题
	data := url.Values{}
	data.Set("title", title)
	data.Set("content", content)
	bodyStr := data.Encode()

	// 使用 strings.NewReader 替换 bytes.NewBufferString，性能更好
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pushUrl, strings.NewReader(bodyStr))
	if err != nil {
		return fmt.Errorf("构建请求失败: %w", err)
	}

	// 设置正确的 Content-Type
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("%s", upstreamMessageFromRaw(string(b), fmt.Sprintf("ShowDoc 返回 %d", resp.StatusCode)))
	}
	return nil
}

func urlFormEncode(s string) string {
	var sb strings.Builder
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			sb.WriteRune(c)
		case c == '-' || c == '_' || c == '.' || c == '~':
			sb.WriteRune(c)
		case c == ' ':
			sb.WriteByte('+')
		case c == '\r':
			sb.WriteString("%0D")
		case c == '\n':
			sb.WriteString("%0A")
		default:
			fmt.Fprintf(&sb, "%%%02X", c)
		}
	}
	return sb.String()
}

// PushNotification 异步入口（Channel，非阻塞）
func PushNotification(task PushTask) {
	select {
	case pushChan <- task:
	default:
		log.Printf("[Push] channel full, drop uid=%d scene=%s", task.UID, task.SceneKey)
	}
}

// 便捷封装（每个调用处直接调用即可，无需 go 包装）
func PushLoginSuccess(uid int64, username string, ip string, location string) {
	PushNotification(PushTask{UID: uid, SceneKey: NoticeKeyLoginSuccess, Title: "登录成功提醒", Username: username, IP: ip, Location: location})
}
func PushLoginFail(uid int64, username string, reason string, ip string, location string) {
	PushNotification(PushTask{UID: uid, SceneKey: NoticeKeyLoginWarning, Title: "登录失败报警", Username: username, IP: ip, Location: location, Reason: reason})
}
func PushPasswordChange(uid int64, username string, ip string, location string) {
	PushNotification(PushTask{UID: uid, SceneKey: NoticeKeyPasswordChange, Title: "密码修改提醒", Username: username, IP: ip, Location: location})
}

func PushRefundFull(uid int64, orderNo string, amount string, refundMethod string) {
	task := PushTask{
		UID:          uid,
		SceneKey:     NoticeKeyRefund,
		Title:        "订单退款处理通知",
		OrderNo:      orderNo,
		Amount:       amount,
		RefundMethod: refundMethod,
	}
	PushNotification(task)
}

func PushWorkOrderReplyFull(uid int64, ticketID string, ticketTitle string, status string, replyContent string) {
	task := PushTask{
		UID:          uid,
		SceneKey:     NoticeKeyWorkOrder,
		Title:        "工单进度更新提醒",
		TicketID:     ticketID,
		TicketTitle:  ticketTitle,
		Status:       status,
		ReplyContent: replyContent,
	}
	PushNotification(task)
}
