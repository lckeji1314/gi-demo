package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

type xtClient struct {
	base, uid, key, sourceID string
	http                     *http.Client
}
type xtUpstreamError struct {
	message string
	certain bool
}

var xtMutationUncertainPattern = regexp.MustCompile(`核对|核验|确认中|确认上游|暂未返回|结果尚未|已受理|勿重复|正在同步`)

func (e *xtUpstreamError) Error() string { return e.message }

// 复用连接池；凭据请求禁止跳转，写入操作绝不自动重试。
var xtHTTPClient = &http.Client{Transport: globalHttpClient.Transport, Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func xtNewClient(ctx context.Context) (*xtClient, error) {
	const cacheKey = "name:星途"
	var row *HuoyuanRow
	if cached := HuoyuanCache.Get(cacheKey); cached != nil {
		row = cached.Value()
	}
	if row == nil {
		var rows []HuoyuanRow
		if err := db.SelectContext(ctx, &rows, "SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2", "星途"); err != nil {
			return nil, fmt.Errorf("读取星途货源失败")
		}
		if len(rows) != 1 {
			return nil, fmt.Errorf("请在货源管理保留一个已启用且名称为星途的货源")
		}
		row = &rows[0]
		if err := DecryptHuoyuanFields(row); err != nil {
			return nil, fmt.Errorf("星途货源凭据读取失败")
		}
		HuoyuanCache.Set(cacheKey, row, CacheDefaultTTL)
	}
	if _, err := xtAPIURL(row.URL, "projects"); err != nil {
		return nil, err
	}
	uid, key := strings.TrimSpace(SafeStr(row.User)), SafeStr(row.Pass)
	if uid == "" || key == "" {
		return nil, fmt.Errorf("请在星途货源填写UID和KEY")
	}
	return &xtClient{base: row.URL, uid: uid, key: key, sourceID: xtDigest([]string{row.Hid, strings.TrimRight(row.URL, "/"), uid}), http: xtHTTPClient}, nil
}

func xtAPIURL(base, action string) (string, error) {
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(base), "/"))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("星途货源地址无效")
	}
	if !strings.HasSuffix(parsed.Path, "/xt/api.php") {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + "/xt/api.php"
	}
	parsed.RawQuery = url.Values{"act": {action}}.Encode()
	return parsed.String(), nil
}

func (c *xtClient) call(ctx context.Context, action string, form url.Values) (gjson.Result, error) {
	endpoint, err := xtAPIURL(c.base, action)
	if err != nil {
		return gjson.Result{}, err
	}
	values := url.Values{}
	for k, v := range form {
		values[k] = append([]string{}, v...)
	}
	values.Set("login_uid", c.uid)
	values.Set("login_key", c.key)
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return gjson.Result{}, fmt.Errorf("星途请求创建失败")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return gjson.Result{}, &xtUpstreamError{message: "星途请求结果尚未确认，请稍后核对"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024+1))
	if err != nil || len(body) > 4*1024*1024 || resp.StatusCode != 200 || !gjson.ValidBytes(body) {
		return gjson.Result{}, &xtUpstreamError{message: "星途响应未确认，请稍后核对"}
	}
	result := gjson.ParseBytes(body)
	code := result.Get("code")
	ok := (code.String() == "0" || code.String() == "200") && result.Get("success").Type != gjson.False
	if !ok || xtFlag(result.Get("data.pending")) == 1 {
		message := upstreamMessageFromRaw(result.Raw, "星途操作失败")
		certain := xtFlag(result.Get("data.pending")) != 1 && (result.Get("order_submitted").Type == gjson.False || result.Get("activation_submitted").Type == gjson.False)
		if (action == "edit" || action == "ticket_reply") && xtFlag(result.Get("data.pending")) != 1 {
			state := firstNonEmpty(result.Get("operation_state").String(), result.Get("submission_state").String())
			_, codeErr := strconv.Atoi(code.String())
			certain = certain || result.Get("edit_submitted").Type == gjson.False || state == "rejected" || codeErr == nil && code.String() != "0" && code.String() != "200" && !xtMutationUncertainPattern.MatchString(message) && state != "pending" && state != "accepted"
		}
		return result.Get("data"), &xtUpstreamError{message: message, certain: certain}
	}
	return result.Get("data"), nil
}

func xtDigest(value any) string {
	body, _ := json.Marshal(value)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
func (c *xtClient) quote(uid int64, kind string, form xtForm, amount string) string {
	expires := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
	return expires + "." + c.signature(uid, kind, form, amount, expires)
}
func (c *xtClient) signature(uid int64, kind string, form xtForm, amount, expires string) string {
	body, _ := json.Marshal([]any{c.base, c.uid, uid, kind, form, amount, expires})
	mac := hmac.New(sha256.New, []byte(c.key))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
func (c *xtClient) checkQuote(uid int64, kind string, form xtForm, amount, token string) error {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return fmt.Errorf("请重新确认费用")
	}
	expires, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || expires < time.Now().Unix() || !hmac.Equal([]byte(parts[1]), []byte(c.signature(uid, kind, form, amount, parts[0]))) {
		return fmt.Errorf("报价已变化或过期，请返回重新确认费用")
	}
	return nil
}

func (c *xtClient) upperRequestID(uid int64, action, requestID string) string {
	mac := hmac.New(sha256.New, huoyuanAesKey)
	body, _ := json.Marshal([]any{c.sourceID, uid, action, requestID})
	_, _ = mac.Write(body)
	h := hex.EncodeToString(mac.Sum(nil))
	return h[:8] + "-" + h[8:12] + "-4" + h[13:16] + "-8" + h[17:20] + "-" + h[20:32]
}
