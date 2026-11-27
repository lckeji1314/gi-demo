package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

const killerMaxResponseBytes int64 = 2 << 20

type killerRequestError struct {
	Message       string
	Uncertain     bool
	Raw           string
	Diagnostic    string
	PublicMessage string
}

func (e *killerRequestError) Error() string {
	if e == nil || strings.TrimSpace(e.Message) == "" {
		return "杀手运动上游请求失败"
	}
	return e.Message
}

func (e *killerRequestError) UpstreamMessage() string {
	if e == nil {
		return ""
	}
	return killerMessageFromRaw(e.Raw, e.PublicMessage)
}
func (e *killerRequestError) UpstreamDiagnostic() string {
	if e == nil {
		return ""
	}
	if e.Diagnostic != "" {
		return e.Diagnostic
	}
	return e.Error()
}

// Preserve the error text and matching behavior of plain response-validation errors.
type killerResponseMessageError struct{ message, raw string }

func (e *killerResponseMessageError) Error() string { return e.message }
func (e *killerResponseMessageError) UpstreamMessage() string {
	return killerMessageFromRaw(e.raw, upstreamInvalidMessage)
}
func (e *killerResponseMessageError) UpstreamDiagnostic() string { return e.message }
func killerDataError(ctx context.Context, operation, raw string, err error) error {
	wrapped := &killerResponseMessageError{message: err.Error(), raw: raw}
	logUpstreamError(ctx, "upstream", wrapped, raw)
	return wrapped
}

type killerAPIClient struct {
	baseURL    string
	uid        string
	key        string
	httpClient *http.Client
}

func newKillerAPIClient(ctx context.Context) (*killerAPIClient, error) {
	cfg, err := upstreamPlatformConfig(ctx, "杀手", "未找到杀手运动货源配置")
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	parsed, parseErr := url.Parse(base)
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, &killerRequestError{Message: "杀手运动对接地址无效"}
	}
	if strings.TrimSpace(SafeStr(cfg.User)) == "" || strings.TrimSpace(SafeStr(cfg.Pass)) == "" {
		return nil, &killerRequestError{Message: "杀手运动对接账号或密钥未配置"}
	}
	return &killerAPIClient{
		baseURL:    base,
		uid:        strings.TrimSpace(SafeStr(cfg.User)),
		key:        SafeStr(cfg.Pass),
		httpClient: &http.Client{Transport: globalHttpClient.Transport, Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (c *killerAPIClient) Call(ctx context.Context, action string, form url.Values) (response gjson.Result, resultErr error) {
	var responseRaw string
	operation := "upstream"
	defer func() {
		if resultErr != nil {
			logUpstreamError(ctx, operation, resultErr, responseRaw)
		}
	}()
	if c == nil || strings.TrimSpace(c.baseURL) == "" {
		return gjson.Result{}, &killerRequestError{Message: "杀手运动对接客户端未初始化"}
	}
	action = strings.TrimSpace(action)
	switch action {
	case "get_school", "orders", "order_status", "add", "edit", "sync_order", "check_order", "refund":
	default:
		return gjson.Result{}, &killerRequestError{Message: "杀手运动接口操作无效"}
	}
	if form == nil {
		form = url.Values{}
	} else {
		form = killerCloneForm(form)
	}
	form.Set("login_uid", c.uid)
	form.Set("login_key", c.key)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, killerAPIURL(c.baseURL, action), strings.NewReader(form.Encode()))
	if err != nil {
		return gjson.Result{}, &killerRequestError{Message: "创建杀手运动请求失败", Diagnostic: err.Error(), PublicMessage: upstreamInvalidMessage}
	}
	operation = upstreamOperation(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := c.httpClient
	if client == nil {
		client = &http.Client{Transport: globalHttpClient.Transport, Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return gjson.Result{}, &killerRequestError{Message: "杀手运动请求未确认，请稍后查看订单", Uncertain: killerIsWriteAction(action), Diagnostic: err.Error(), PublicMessage: upstreamNetworkMessage(err, err.Error())}
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, killerMaxResponseBytes+1))
	responseRaw = string(body)
	if readErr != nil || int64(len(body)) > killerMaxResponseBytes {
		detail := "杀手运动响应超过大小限制"
		message := upstreamInvalidMessage
		if readErr != nil {
			detail = readErr.Error()
			message = upstreamReadMessage
		}
		return gjson.Result{}, &killerRequestError{Message: "杀手运动响应未确认", Uncertain: killerIsWriteAction(action), Diagnostic: detail, PublicMessage: message}
	}
	raw := strings.TrimSpace(string(body))
	observeUpstreamResponse(ctx, operation, resp.StatusCode, raw)
	if !gjson.Valid(raw) || raw == "" {
		return gjson.Result{}, &killerRequestError{Message: "杀手运动返回非有效JSON", Uncertain: killerIsWriteAction(action), Raw: raw, PublicMessage: upstreamInvalidMessage}
	}
	result := gjson.Parse(raw)
	code, ok := killerJSONCode(result.Get("code"))
	if !result.IsObject() || !ok {
		return gjson.Result{}, &killerRequestError{Message: "杀手运动响应缺少有效code", Uncertain: killerIsWriteAction(action), Raw: raw, PublicMessage: upstreamInvalidMessage}
	}
	if (code != 1 && code != 200) || (result.Get("success").Exists() && !result.Get("success").Bool()) {
		uncertain := false
		if u := result.Get("uncertain"); u.Exists() {
			uncertain = u.Bool()
		}
		msg := killerResultMessage(result)
		return result, &killerRequestError{Message: msg, Uncertain: uncertain, Raw: raw}
	}
	if resp.StatusCode != http.StatusOK {
		return result, &killerRequestError{Message: fmt.Sprintf("杀手运动HTTP响应异常: %d", resp.StatusCode), Uncertain: killerIsWriteAction(action), Raw: raw, PublicMessage: upstreamInvalidMessage}
	}
	if action == "add" {
		if _, err := killerResponseID(result); err != nil {
			return result, err
		}
	}
	return result, nil
}

func killerCloneForm(src url.Values) url.Values {
	dst := make(url.Values, len(src))
	for key, values := range src {
		dst[key] = append([]string(nil), values...)
	}
	return dst
}

func killerIsWriteAction(action string) bool {
	switch action {
	case "add", "edit", "sync_order", "refund":
		return true
	default:
		return false
	}
}

func killerJSONCode(r gjson.Result) (int64, bool) {
	if !r.Exists() || r.Type == gjson.Null {
		return 0, false
	}
	switch r.Type {
	case gjson.Number:
		n, err := strconv.ParseInt(r.Raw, 10, 64)
		return n, err == nil
	case gjson.String:
		n, err := strconv.ParseInt(strings.TrimSpace(r.String()), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func killerMessageFromRaw(raw, fallback string) string {
	if !gjson.Valid(raw) {
		return fallback
	}
	return killerResultMessageOr(gjson.Parse(raw), fallback)
}

func killerResultMessage(r gjson.Result) string {
	return killerResultMessageOr(r, "杀手运动上游操作失败")
}

func killerResultMessageOr(r gjson.Result, fallback string) string {
	for _, path := range []string{"message", "msg", "error", "data.message", "data.msg", "error_msg", "detail", "data.error", "error.message", "error.msg"} {
		if value := r.Get(path); value.Type == gjson.String && strings.TrimSpace(value.String()) != "" {
			message := strings.TrimSpace(value.String())
			if killerSensitiveMessage.MatchString(message) {
				return "杀手运动对接暂不可用，请稍后重试"
			}
			runes := []rune(message)
			if len(runes) > 160 {
				runes = runes[:160]
			}
			return string(runes)
		}
	}
	return fallback
}

type killerSchool struct {
	SchoolName string          `json:"school_name"`
	Price1     decimal.Decimal `json:"price1"`
	Price2     decimal.Decimal `json:"price2"`
	Price3     decimal.Decimal `json:"price3"`
	Price4     decimal.Decimal `json:"price4"`
}

func (c *killerAPIClient) Schools(ctx context.Context) ([]killerSchool, error) {
	rows, _, err := c.schoolsWithMessage(ctx)
	return rows, err
}

func (c *killerAPIClient) schoolsWithMessage(ctx context.Context) ([]killerSchool, string, error) {
	r, err := c.Call(ctx, "get_school", nil)
	if err != nil {
		return nil, "", err
	}
	rows := r.Get("data.ydsj")
	if !rows.Exists() || !rows.IsArray() {
		return nil, "", killerDataError(ctx, "killer/get_school", r.Raw, errors.New("杀手运动学校列表格式无效"))
	}
	result := make([]killerSchool, 0, len(rows.Array()))
	seen := map[string]struct{}{}
	for _, row := range rows.Array() {
		if !row.IsObject() || row.Get("school_name").Type != gjson.String {
			return nil, "", killerDataError(ctx, "killer/get_school", r.Raw, errors.New("杀手运动学校数据格式无效"))
		}
		name := strings.TrimSpace(row.Get("school_name").String())
		if name == "" {
			return nil, "", killerDataError(ctx, "killer/get_school", r.Raw, errors.New("杀手运动学校名称无效"))
		}
		if _, ok := seen[name]; ok {
			return nil, "", killerDataError(ctx, "killer/get_school", r.Raw, errors.New("杀手运动学校名称重复"))
		}
		seen[name] = struct{}{}
		prices := [4]decimal.Decimal{}
		for i, field := range []string{"price1", "price2", "price3", "price4"} {
			d, ok := killerDecimal(row.Get(field))
			if !ok || !d.GreaterThan(decimal.Zero) {
				return nil, "", killerDataError(ctx, "killer/get_school", r.Raw, fmt.Errorf("杀手运动学校%s价格无效", name))
			}
			prices[i] = d
		}
		result = append(result, killerSchool{SchoolName: name, Price1: prices[0], Price2: prices[1], Price3: prices[2], Price4: prices[3]})
	}
	return result, killerMessageFromRaw(r.Raw, "获取成功"), nil
}

type killerRemoteOrder struct {
	Message                              string
	ID                                   string
	Yid                                  string
	User                                 string
	School                               string
	RunType                              int
	Status                               int
	Fees                                 decimal.Decimal
	RealFees                             *decimal.Decimal
	RefundMoney                          *decimal.Decimal
	IsRun                                int
	RunWeek                              []int
	Info, TmpInfo, Remarks, RemoteStatus string
}

func (c *killerAPIClient) Order(ctx context.Context, id, user string, runType int) (*killerRemoteOrder, error) {
	if !killerCanonicalID.MatchString(strings.TrimSpace(id)) || runType < 0 || runType > 3 {
		return nil, errors.New("杀手运动订单查询参数无效")
	}
	form := url.Values{"page": {"1"}, "limit": {"1"}, "type": {"1"}, "keywords": {id}, "sync": {"0"}}
	r, err := c.Call(ctx, "orders", form)
	if err != nil {
		return nil, err
	}
	rows := r.Get("data")
	if !rows.Exists() || !rows.IsArray() || len(rows.Array()) != 1 {
		return nil, killerDataError(ctx, "killer/orders", r.Raw, errors.New("杀手运动订单未找到"))
	}
	row := rows.Array()[0]
	remoteID := strings.TrimSpace(row.Get("id").String())
	status, validStatus := killerJSONCode(row.Get("status"))
	remoteType, validType := killerJSONCode(row.Get("run_type"))
	if !row.IsObject() || !validStatus || !validType || !killerCanonicalID.MatchString(remoteID) || remoteID != id || row.Get("user").String() != user || int(remoteType) != runType || status < 0 || status > 5 {
		return nil, killerDataError(ctx, "killer/orders", r.Raw, errors.New("杀手运动订单校验失败"))
	}
	fees, ok := killerDecimal(row.Get("fees"))
	if !ok || fees.IsNegative() {
		return nil, killerDataError(ctx, "killer/orders", r.Raw, errors.New("杀手运动订单费用无效"))
	}
	o := &killerRemoteOrder{Message: killerMessageFromRaw(r.Raw, "获取成功"), ID: remoteID, Yid: row.Get("yid").String(), User: row.Get("user").String(), School: row.Get("school").String(), RunType: int(row.Get("run_type").Int()), Status: int(status), Fees: fees, IsRun: int(row.Get("is_run").Int()), Info: row.Get("info").String(), TmpInfo: row.Get("tmp_info").String(), Remarks: row.Get("remarks").String(), RemoteStatus: row.Get("remote_status").String()}
	if d, present, valid := killerNullableDecimal(row.Get("real_fees")); present {
		if !valid {
			return nil, killerDataError(ctx, "killer/orders", r.Raw, errors.New("杀手运动实际费用无效"))
		}
		o.RealFees = &d
	}
	if d, present, valid := killerNullableDecimal(row.Get("refund_money")); present {
		if !valid {
			return nil, killerDataError(ctx, "killer/orders", r.Raw, errors.New("杀手运动退款金额无效"))
		}
		o.RefundMoney = &d
	}
	if w, e := killerParseRemoteWeek(row.Get("run_week")); e != nil {
		return nil, killerDataError(ctx, "killer/orders", r.Raw, e)
	} else {
		o.RunWeek = w
	}
	return o, nil
}

func (c *killerAPIClient) Detail(ctx context.Context, id string) (gjson.Result, error) {
	if !killerCanonicalID.MatchString(strings.TrimSpace(id)) {
		return gjson.Result{}, errors.New("杀手运动订单ID无效")
	}
	r, err := c.Call(ctx, "check_order", url.Values{"id": {id}})
	if err != nil {
		return gjson.Result{}, err
	}
	if !r.Get("data").IsObject() {
		return gjson.Result{}, killerDataError(ctx, "killer/check_order", r.Raw, errors.New("杀手运动订单详情格式无效"))
	}
	return r, nil
}

var killerCanonicalID = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
var killerAmountPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
var killerSensitiveMessage = regexp.MustCompile(`(?i)SQLSTATE|SQL syntax|Error (1045|1049|1054|1064|1146)|PDOException|mysqli|/www/|dial tcp|connection refused|runtime error|goroutine [0-9]+`)

func killerAPIURL(base, action string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(base, "/ydsj/api.php") {
		return base + "?act=" + url.QueryEscape(action)
	}
	return base + "/ydsj/api.php?act=" + url.QueryEscape(action)
}

func killerUpstreamSucceeded(raw string) bool {
	result := gjson.Parse(raw)
	code, ok := killerJSONCode(result.Get("code"))
	return result.IsObject() && ok && (code == 1 || code == 200) && (!result.Get("success").Exists() || result.Get("success").Bool())
}

func killerUpstreamOrderMatches(yid string, item gjson.Result) bool {
	if strings.HasPrefix(yid, "S2:") {
		return item.Get("id").String() == strings.TrimPrefix(yid, "S2:")
	}
	return item.Get("yid").String() == yid || (item.Get("yid").String() == "" && item.Get("id").String() == yid)
}

func killerOrderQuery(yid, user string, runType int) url.Values {
	form := url.Values{"type": {"2"}, "keywords": {user}, "run_type": {strconv.Itoa(runType)}}
	if strings.HasPrefix(yid, "S2:") {
		form.Set("type", "1")
		form.Set("keywords", strings.TrimPrefix(yid, "S2:"))
		form.Set("page", "1")
		form.Set("limit", "1")
	}
	return form
}

func killerConfirmedRefund(result gjson.Result) (decimal.Decimal, bool) {
	status, validStatus := killerJSONCode(result.Get("status"))
	amount, present, validAmount := killerNullableDecimal(result.Get("refund_money"))
	return amount, validStatus && status == 4 && present && validAmount
}

func killerResponseID(r gjson.Result) (string, error) {
	id := r.Get("data.id").String()
	if !killerCanonicalID.MatchString(id) {
		return "", &killerRequestError{Message: "提交结果待确认，请勿重复下单", Uncertain: true, Raw: r.Raw}
	}
	fees, ok := killerDecimal(r.Get("data.fees"))
	if !ok || !fees.GreaterThan(decimal.Zero) {
		return "", &killerRequestError{Message: "提交费用待确认，请勿重复下单", Uncertain: true, Raw: r.Raw}
	}
	return id, nil
}

func killerDecimal(r gjson.Result) (decimal.Decimal, bool) {
	if r.Type != gjson.String && r.Type != gjson.Number {
		return decimal.Zero, false
	}
	s := strings.TrimSpace(r.String())
	if len(s) > 40 || !killerAmountPattern.MatchString(s) {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil && d.LessThanOrEqual(decimal.NewFromInt(1000000))
}
func killerNullableDecimal(r gjson.Result) (decimal.Decimal, bool, bool) {
	if !r.Exists() || r.Type == gjson.Null || (r.Type == gjson.String && strings.TrimSpace(r.String()) == "") {
		return decimal.Zero, false, true
	}
	d, ok := killerDecimal(r)
	return d, true, ok && !d.IsNegative()
}

func killerParseRemoteWeek(r gjson.Result) ([]int, error) {
	if !r.Exists() || r.Type == gjson.Null {
		return nil, nil
	}
	var vals []interface{}
	if r.IsArray() {
		vals = r.Value().([]interface{})
	} else if r.Type == gjson.String {
		s := strings.TrimSpace(r.String())
		if s == "" {
			return nil, nil
		}
		if strings.HasPrefix(s, "[") {
			if err := json.Unmarshal([]byte(s), &vals); err != nil {
				return nil, errors.New("杀手运动周天格式无效")
			}
		} else if strings.Contains(s, ",") {
			for _, part := range strings.Split(s, ",") {
				vals = append(vals, strings.TrimSpace(part))
			}
		} else {
			for _, ch := range s {
				vals = append(vals, string(ch))
			}
		}
	} else {
		return nil, errors.New("杀手运动周天格式无效")
	}
	seen := map[int]struct{}{}
	out := make([]int, 0, len(vals))
	for _, v := range vals {
		var n int
		switch x := v.(type) {
		case float64:
			n = int(x)
			if float64(n) != x {
				return nil, errors.New("杀手运动周天必须为整数")
			}
		case string:
			i, e := strconv.Atoi(strings.TrimSpace(x))
			if e != nil {
				return nil, errors.New("杀手运动周天格式无效")
			}
			n = i
		case int:
			n = x
		default:
			return nil, errors.New("杀手运动周天格式无效")
		}
		if n < 1 || n > 7 {
			return nil, errors.New("杀手运动周天超出范围")
		}
		if _, ok := seen[n]; ok {
			return nil, errors.New("杀手运动周天重复")
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	return out, nil
}

type killerMessageResult struct {
	Data    interface{}
	Message string
}

func killerSuccessMessage(message, fallback string) string {
	if strings.TrimSpace(message) != "" {
		return message
	}
	return fallback
}
