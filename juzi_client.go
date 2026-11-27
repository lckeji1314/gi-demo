package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

const (
	jzHuoyuanCacheKey = "name:橘子"
	jzResponseLimit   = 4 * 1024 * 1024
)

type jzClient struct {
	base, uid, key, sourceID string
	http                     *http.Client
}

var jzHTTPClient = &http.Client{
	Transport: globalHTTPTransport,
	Timeout:   45 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func jzNewClient(ctx context.Context) (*jzClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var row *HuoyuanRow
	if cached := HuoyuanCache.Get(jzHuoyuanCacheKey); cached != nil {
		row = cached.Value()
	}
	if row == nil {
		var rows []HuoyuanRow
		if err := db.SelectContext(ctx, &rows, "SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2", "橘子"); err != nil {
			return nil, fmt.Errorf("读取橘子货源失败")
		}
		if len(rows) != 1 {
			return nil, fmt.Errorf("请在货源管理保留一个已启用且名称为橘子的货源")
		}
		row = &rows[0]
		if err := DecryptHuoyuanFields(row); err != nil {
			return nil, fmt.Errorf("橘子货源凭据读取失败")
		}
		HuoyuanCache.Set(jzHuoyuanCacheKey, row, CacheDefaultTTL)
	}
	if row.Name != "橘子" || row.Status != 1 {
		return nil, fmt.Errorf("请启用名称为橘子的货源")
	}
	return jzNewHTTPClient(row.URL, row.User, row.Pass, nil)
}

func jzNewHTTPClient(base, uid, key string, httpClient *http.Client) (*jzClient, error) {
	endpoint, err := jzAPIURL(base)
	if err != nil {
		return nil, err
	}
	uid = strings.TrimSpace(uid)
	if !jzValidateText(uid, 256) || !jzValidateText(key, 2048) {
		return nil, fmt.Errorf("请在橘子货源填写UID和KEY")
	}
	if httpClient == nil {
		httpClient = jzHTTPClient
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if client.Timeout <= 0 || client.Timeout > 45*time.Second {
		client.Timeout = 45 * time.Second
	}
	return &jzClient{base: endpoint, uid: uid, key: key, sourceID: jzDigest([]string{endpoint, uid}), http: &client}, nil
}

// Accept a site root, the juzi_sport directory, or its complete API endpoint.
func jzAPIURL(raw string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	invalid := func() (string, error) {
		return "", fmt.Errorf("橘子货源地址无效，请填写完整的HTTP或HTTPS地址")
	}
	if base == "" || len(base) > 2048 || strings.Contains(base, "\\") {
		return invalid()
	}
	for _, r := range base {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return invalid()
		}
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return invalid()
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return invalid()
		}
	}
	for _, r := range u.Path {
		if unicode.IsControl(r) || r == '\\' {
			return invalid()
		}
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return invalid()
		}
	}
	path := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(path, "/juzi_sport/api.php"):
	case strings.HasSuffix(path, "/juzi_sport"):
		path += "/api.php"
	case strings.HasSuffix(strings.ToLower(path), ".php"):
		return invalid()
	default:
		path += "/juzi_sport/api.php"
	}
	u.Path, u.RawPath = path, ""
	return u.String(), nil
}

func (c *jzClient) call(ctx context.Context, service, act string, payload map[string]any) (gjson.Result, error) {
	if jzServiceName(service) == "" {
		return gjson.Result{}, fmt.Errorf("不支持的橘子运动项目")
	}
	switch act {
	case "info", "schools", "drill", "quote", "order", "renew", "refund", "refund_receipt", "recover", "operation", "sync", "sync_many", "pass", "status", "facerecord":
	default:
		return gjson.Result{}, fmt.Errorf("不支持的橘子运动操作")
	}
	values := make(map[string]any, len(payload)+1)
	for key, value := range payload {
		values[key] = value
	}
	if value, ok := values["service"]; ok && value != service {
		return gjson.Result{}, fmt.Errorf("橘子运动项目不匹配")
	}
	values["service"] = service
	raw, err := json.Marshal(values)
	if err != nil || len(raw) > 12000 {
		return gjson.Result{}, fmt.Errorf("橘子请求参数无效或超出范围")
	}
	form := url.Values{"login_uid": {c.uid}, "login_key": {c.key}, "act": {act}, "payload": {string(raw)}}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base, strings.NewReader(form.Encode()))
	if err != nil {
		return gjson.Result{}, fmt.Errorf("橘子请求创建失败")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return gjson.Result{}, fmt.Errorf("橘子请求结果尚未确认，请稍后核对原请求")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, jzResponseLimit+1))
	if err != nil || len(body) > jzResponseLimit || resp.StatusCode != http.StatusOK || !gjson.ValidBytes(body) {
		return gjson.Result{}, fmt.Errorf("橘子响应未确认，请稍后核对原请求")
	}
	result := gjson.ParseBytes(body)
	if !result.IsObject() || !result.Get("code").Exists() {
		return gjson.Result{}, fmt.Errorf("橘子响应格式异常，请稍后核对原请求")
	}
	return jzNormalizeResponse(result)
}

// Adapt only the transport envelope; the order service still validates every
// request identity and receipt before releasing or settling a payment.
func jzNormalizeResponse(result gjson.Result) (gjson.Result, error) {
	if !result.Get("success").Exists() {
		return result, nil
	}
	success := result.Get("success")
	if success.Type != gjson.True && success.Type != gjson.False {
		return gjson.Result{}, fmt.Errorf("橘子响应状态异常，请核对原请求")
	}
	if success.Bool() != (result.Get("code").String() == "200") {
		return gjson.Result{}, fmt.Errorf("橘子响应状态不一致，请核对原请求")
	}
	data := result.Get("data")
	if data.Exists() && data.Type != gjson.Null && !data.IsObject() {
		return gjson.Result{}, fmt.Errorf("橘子响应资料异常，请核对原请求")
	}
	payload := make(map[string]any)
	if data.IsObject() && json.Unmarshal([]byte(data.Raw), &payload) != nil {
		return gjson.Result{}, fmt.Errorf("橘子响应资料解析失败")
	}
	// Outer status is authoritative; nested fields cannot forge a receipt.
	payload["code"] = -1
	if success.Bool() {
		payload["code"] = 1
	}
	payload["msg"] = firstNonEmpty(strings.TrimSpace(result.Get("message").String()), strings.TrimSpace(result.Get("msg").String()), "操作失败")
	raw, err := json.Marshal(payload)
	if err != nil {
		return gjson.Result{}, fmt.Errorf("橘子响应资料解析失败")
	}
	return gjson.ParseBytes(raw), nil
}

var jzUnsafeMessagePattern = regexp.MustCompile(`(?i)https?://|file://|[a-z]:[\\/]|/(?:www|var|home|etc|root|tmp|api)/|\b(?:token|secret|authorization|cookie|bearer|passwd|sqlstate|traceback|mysqli)\b|(?:key|pass|password|pwd|密码|密钥)\s*[=:：]|(?:[0-9]{1,3}\.){3}[0-9]{1,3}`)
var jzMessageHTMLPattern = regexp.MustCompile(`<[^>]*>`)

func (c *jzClient) safeMessage(value gjson.Result, fallback string) string {
	if value.Type != gjson.String && value.Type != gjson.Number {
		return fallback
	}
	msg := value.String()
	if len(msg) > 2048 || !utf8.ValidString(msg) || jzUnsafeMessagePattern.MatchString(msg) {
		return fallback
	}
	for _, r := range msg {
		if unicode.IsControl(r) {
			return fallback
		}
	}
	for _, secret := range []string{c.key, c.uid} {
		if len(secret) > 3 && strings.Contains(msg, secret) {
			return fallback
		}
	}
	msg = strings.Join(strings.Fields(jzMessageHTMLPattern.ReplaceAllString(msg, "")), " ")
	if msg == "" {
		return fallback
	}
	return msg
}
