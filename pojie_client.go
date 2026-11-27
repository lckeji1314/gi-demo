package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

const pjResponseLimit = 2 * 1024 * 1024

type pjClient struct {
	base, uid, key, sourceID string
	isPack                   bool
	http                     *http.Client
}

// certain is true only for a complete, explicit rejection. A lost or malformed
// response must not cause the caller to repeat a purchase or release its debit.
type pjUpstreamError struct {
	message string
	certain bool
}

func (e *pjUpstreamError) Error() string { return e.message }

var pjHTTPClient = &http.Client{
	Timeout:       40 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var pjActionPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
var pjCodePattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)
var pjUncertainPattern = regexp.MustCompile(`核对|核验|确认中|尚未|未确认|暂未返回|已受理|勿重复|正在同步|pending|uncertain`)
var pjUnsafeMessagePattern = regexp.MustCompile(`(?i)https?://|file://|[a-z]:[\\/]|/(?:www|var|home|etc|root|tmp|api)/|\b(?:token|secret|authorization|cookie|bearer|passwd|sqlstate|traceback|mysqli)\b|(?:key|pass|password|pwd|密码|密钥)\s*[=:：]|(?:[0-9]{1,3}\.){3}[0-9]{1,3}`)
var pjMessageHTMLPattern = regexp.MustCompile(`<[^>]*>`)
var pjSensitiveFieldPattern = regexp.MustCompile(`(?i)pass|password|pwd|token|cookie|secret|authorization|api.?key|station.?key|source.?cost|cost.?price|^key$|^auth$|^headers$`)
var pjDomainPattern = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func pjNewHTTPClient(base, uid, key string, httpClient *http.Client) (*pjClient, error) {
	base, isPack, err := pjNormalizeURL(base)
	if err != nil {
		return nil, err
	}
	uid = strings.TrimSpace(uid)
	if uid == "" || key == "" {
		return nil, fmt.Errorf("请在破界货源填写UID和KEY")
	}
	if httpClient == nil {
		httpClient = pjHTTPClient
	}
	// Copy an injected client so redirect protection never mutates another caller.
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if client.Timeout <= 0 || client.Timeout > 40*time.Second {
		client.Timeout = 40 * time.Second
	}
	return &pjClient{base: base, uid: uid, key: key, sourceID: pjDigest([]string{base, uid}), isPack: isPack, http: &client}, nil
}

func pjNormalizeURL(raw string) (string, bool, error) {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	invalid := func() (string, bool, error) {
		return "", false, fmt.Errorf("破界货源接口地址无效，请填写完整的 HTTP 或 HTTPS 地址")
	}
	if len(base) == 0 || len(base) > 2048 || strings.Contains(base, "\\") {
		return invalid()
	}
	for _, r := range base {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return invalid()
		}
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return invalid()
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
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
	isPack := strings.HasSuffix(u.Path, "/upstream.php") || strings.HasSuffix(u.Path, "/pojie/api.php")
	if strings.HasSuffix(u.Path, "/api/v1") {
		u.Path += "/pojie/api.php"
		u.RawPath = ""
		isPack = true
	}
	if !isPack && strings.HasSuffix(u.Path, "/api.php") {
		u.Path = strings.TrimSuffix(u.Path, "/api.php")
		u.RawPath = ""
	}
	return strings.TrimRight(u.String(), "/"), isPack, nil
}

func pjDigest(value any) string {
	body, _ := json.Marshal(value)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// call accepts the source API's actions and translates them for PHP or Go
// gateways. Credentials stay in POST bodies in both protocols.
func (c *pjClient) call(ctx context.Context, action string, body map[string]any) (gjson.Result, error) {
	if !pjActionPattern.MatchString(action) {
		return gjson.Result{}, fmt.Errorf("不支持的破界运动操作")
	}
	payload := pjClientCopy(body)
	if c.isPack {
		switch action {
		case "get":
			action = "query"
		case "add":
			action = "order"
			if ref := pjClientText(payload["station_ref"]); ref != "" {
				payload["request_id"] = ref
			}
			delete(payload, "station_ref")
		case "jdtb":
			if pjClientText(payload["id"]) != "" || pjClientText(payload["yid"]) != "" {
				action = "sync"
			} else {
				action = "list"
				if _, ok := payload["limit"]; !ok {
					payload["limit"] = 50
				}
				if ref := pjClientText(payload["station_ref"]); ref != "" {
					payload["keyword"] = ref
				}
				delete(payload, "station_ref")
			}
		case "tk":
			action = "refund"
		case "orderlog":
			action = "logs"
		}
		if action == "sync" || action == "refund" || action == "logs" || action == "detail" || action == "faceLink" {
			if id := pjClientText(payload["id"]); id != "" {
				payload["yid"] = id
			}
			delete(payload, "id")
		}
		payload["act"], payload["uid"], payload["key"] = action, c.uid, c.key
		raw, err := json.Marshal(payload)
		if err != nil {
			return gjson.Result{}, fmt.Errorf("破界请求参数无效")
		}
		return c.request(ctx, http.MethodPost, c.base, "application/json; charset=UTF-8", raw, action)
	}
	payload["uid"], payload["key"] = c.uid, c.key
	values, err := pjClientForm(payload)
	if err != nil {
		return gjson.Result{}, err
	}
	endpoint := c.base + "/api.php?" + url.Values{"act": {action}}.Encode()
	return c.request(ctx, http.MethodPost, endpoint, "application/x-www-form-urlencoded; charset=UTF-8", []byte(values.Encode()), action)
}

func (c *pjClient) request(ctx context.Context, method, endpoint, contentType string, body []byte, action string) (gjson.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return gjson.Result{}, fmt.Errorf("破界请求参数无效")
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return gjson.Result{}, &pjUpstreamError{message: "破界请求结果尚未确认，请稍后核对原订单"}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, pjResponseLimit+1))
	if err != nil || len(raw) > pjResponseLimit || resp.StatusCode < 200 || (resp.StatusCode >= 300 && resp.StatusCode < 400) || resp.StatusCode >= 500 || !gjson.ValidBytes(raw) {
		return gjson.Result{}, &pjUpstreamError{message: "破界响应未确认，请稍后核对原订单"}
	}
	result := gjson.ParseBytes(raw)
	if !result.IsObject() {
		return result, &pjUpstreamError{message: "破界响应格式异常，请稍后核对原订单"}
	}
	code := result.Get("code")
	codeText := code.String()
	if code.Type == gjson.Number {
		codeText = code.Raw
	}
	validCode := (code.Type == gjson.Number || code.Type == gjson.String) && pjCodePattern.MatchString(codeText)
	pending := false
	for _, field := range []string{"pending", "_uncertain", "uncertain", "data.pending", "data._uncertain", "data.uncertain"} {
		pending = pending || pjClientPending(result.Get(field))
	}
	message := result.Get("message")
	if message.Type != gjson.String || strings.TrimSpace(message.String()) == "" {
		message = result.Get("msg")
	}
	success := false
	explicitFailure := false
	if flag := result.Get("success"); flag.Exists() {
		// A contradictory or loosely typed envelope never confirms a debit or
		// proves that a supplier rejected it. Server failures stay uncertain.
		standardCode := validCode && len(codeText) == 3
		success = standardCode && flag.Type == gjson.True && codeText == "200"
		explicitFailure = standardCode && flag.Type == gjson.False && codeText >= "400" && codeText < "500"
	} else if resp.StatusCode < 300 {
		success = validCode && (codeText == "1" || (!c.isPack && (action == "add" || action == "tk") && codeText == "0"))
		// HTTP-style business codes without the boolean flag are incomplete
		// standard envelopes, not evidence that a purchase was rejected.
		explicitFailure = validCode && !success && !(len(codeText) == 3 && codeText >= "100" && codeText <= "599")
	}
	if pending || !success || resp.StatusCode >= 300 {
		msg := c.safeMessage(message, "破界操作未完成，请稍后核对")
		certain := explicitFailure && !pending && message.Type == gjson.String && strings.TrimSpace(message.String()) != "" && !pjUncertainPattern.MatchString(message.String())
		return result, &pjUpstreamError{message: msg, certain: certain}
	}
	return result, nil
}

func (c *pjClient) safeMessage(value gjson.Result, fallback string) string {
	if value.Type != gjson.String && value.Type != gjson.Number {
		return fallback
	}
	msg := value.String()
	if len(msg) > 2048 || !utf8.ValidString(msg) || pjUnsafeMessagePattern.MatchString(msg) {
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
	msg = strings.Join(strings.Fields(pjMessageHTMLPattern.ReplaceAllString(msg, "")), " ")
	if msg == "" {
		return fallback
	}
	runes := []rune(msg)
	if len(runes) > 180 {
		msg = string(runes[:180])
	}
	return msg
}

func pjClientFlag(value gjson.Result) bool {
	return value.Type == gjson.True || value.String() == "1" || strings.EqualFold(value.String(), "true")
}

func pjClientPending(value gjson.Result) bool {
	if !value.Exists() || value.Type == gjson.Null || value.Type == gjson.False {
		return false
	}
	// Match the supplier's !empty semantics; unknown non-empty values are never
	// evidence that a charge or refund has completed.
	return value.String() != "" && value.String() != "0"
}

func pjClientCopy(body map[string]any) map[string]any {
	result := make(map[string]any, len(body)+3)
	for k, v := range body {
		result[k] = v
	}
	return result
}

func pjClientText(value any) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(v)
	}
}

func pjClientForm(body map[string]any) (url.Values, error) {
	form := url.Values{}
	for k, v := range body {
		switch v.(type) {
		case nil, string, json.Number, bool, float64, float32, int, int64, int32, uint, uint64, uint32:
			form.Set(k, pjClientText(v))
		default:
			return nil, fmt.Errorf("破界请求参数格式无效")
		}
	}
	return form, nil
}

func (c *pjClient) schools(ctx context.Context, query string) (gjson.Result, error) {
	var result gjson.Result
	var err error
	if c.isPack {
		result, err = c.call(ctx, "schools", map[string]any{"platform": "yzyun", "q": query})
	} else {
		endpoint := c.base + "/api/yzyun/schools"
		if query != "" {
			endpoint += "?" + url.Values{"q": {query}}.Encode()
		}
		result, err = c.request(ctx, http.MethodGet, endpoint, "", nil, "schools")
	}
	if err != nil {
		return result, err
	}
	if !result.Get("data").IsArray() {
		return gjson.Result{}, &pjUpstreamError{message: "破界学校列表响应格式异常"}
	}
	rows := make([]map[string]string, 0)
	for _, row := range result.Get("data").Array() {
		id, name := pjClientFirst(row.Get("id")), pjClientFirst(row.Get("name"))
		if id != "" && name != "" && len(id) <= 64 && len([]rune(name)) <= 128 {
			rows = append(rows, map[string]string{"id": id, "name": name})
		}
	}
	return pjClientReplaceData(result, rows)
}

func (c *pjClient) query(ctx context.Context, body map[string]any) (gjson.Result, error) {
	payload := pjClientCopy(body)
	platform := pjClientText(payload["platform"])
	if platform == "hqt" {
		payload["studentno"], payload["password"] = payload["user"], payload["pass"]
		if pjClientText(payload["schoolno"]) == "" {
			payload["schoolno"] = payload["campus_id"]
			if pjClientText(payload["schoolno"]) == "" {
				payload["schoolno"] = payload["school"]
			}
		}
	}
	var result gjson.Result
	var err error
	if platform == "yzyun" && !c.isPack {
		schoolID := pjClientText(payload["school_id"])
		if schoolID == "" {
			schoolID = pjClientText(payload["school"])
		}
		var sid any = schoolID
		if n, convErr := strconv.ParseInt(schoolID, 10, 64); convErr == nil {
			sid = n
		}
		password := payload["pass"]
		if pjClientText(password) == "" {
			password = payload["password"]
		}
		raw, marshalErr := json.Marshal(map[string]any{"school_id": sid, "user": payload["user"], "password": password})
		if marshalErr != nil {
			return gjson.Result{}, fmt.Errorf("查询参数格式无效")
		}
		result, err = c.request(ctx, http.MethodPost, c.base+"/api/yzyun/query", "application/json", raw, "query")
	} else {
		result, err = c.call(ctx, "get", payload)
	}
	if err != nil {
		return result, err
	}
	if !result.Get("data").IsObject() {
		return gjson.Result{}, &pjUpstreamError{message: "破界账号查询响应不完整，请重新查询"}
	}
	data := result.Get("data").Value()
	if platform == "joyrunworld" {
		data = pjNormalizeJoyrun(result.Get("data"))
	} else if platform == "yzyun" && !c.isPack {
		data = pjFlattenYzyun(result.Get("data"))
	}
	return pjClientReplaceData(result, pjPublicQueryData(data))
}

func pjPublicQueryData(value any) map[string]any {
	data, _ := value.(map[string]any)
	out := map[string]any{}
	// This is the account summary consumed by the official PHP UI. Unknown
	// top-level fields may contain raw supplier sessions and are never published.
	for _, field := range []string{"name", "school", "campus_id", "school_id", "schoolno", "ra_id", "min_distance", "rule_time", "week_num", "week_distance", "class_name", "face_registered", "faceRegistered", "plans", "plan_list", "fences", "fence", "rule", "tasks"} {
		if child, ok := data[field]; ok {
			out[field] = pjCleanQueryData(child, 0)
		}
	}
	return out
}

func pjCleanQueryData(value any, depth int) any {
	if depth > 32 {
		return nil
	}
	switch data := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(data))
		for key, child := range data {
			if !pjSensitiveFieldPattern.MatchString(key) {
				out[key] = pjCleanQueryData(child, depth+1)
			}
		}
		return out
	case []any:
		out := make([]any, len(data))
		for i, child := range data {
			out[i] = pjCleanQueryData(child, depth+1)
		}
		return out
	default:
		return value
	}
}

func pjClientReplaceData(result gjson.Result, data any) (gjson.Result, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(result.Raw), &envelope); err != nil {
		return gjson.Result{}, &pjUpstreamError{message: "破界查询响应格式异常"}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return gjson.Result{}, &pjUpstreamError{message: "破界查询响应格式异常"}
	}
	envelope["data"] = raw
	raw, err = json.Marshal(envelope)
	if err != nil {
		return gjson.Result{}, &pjUpstreamError{message: "破界查询响应格式异常"}
	}
	return gjson.ParseBytes(raw), nil
}

func pjClientFirst(values ...gjson.Result) string {
	for _, value := range values {
		if (value.Type == gjson.String || value.Type == gjson.Number) && strings.TrimSpace(value.String()) != "" {
			return value.String()
		}
	}
	return ""
}

func pjNormalizeJoyrun(data gjson.Result) map[string]any {
	out, ok := data.Value().(map[string]any)
	if !ok {
		out = map[string]any{}
	}
	plans := make([]map[string]string, 0)
	rawPlans := data.Get("plans")
	if !rawPlans.IsArray() || len(rawPlans.Array()) == 0 {
		rawPlans = data.Get("plan_list")
	}
	for _, p := range rawPlans.Array() {
		code := pjClientFirst(p.Get("code"), p.Get("plan_code"), p.Get("id"))
		if code == "" {
			continue
		}
		name := pjClientFirst(p.Get("name"), p.Get("planName"), p.Get("title"))
		if name == "" {
			name = code
		}
		plans = append(plans, map[string]string{"code": code, "name": name,
			"start_time": pjClientFirst(p.Get("timeFragment.0.startTime"), p.Get("start_time"), p.Get("startTime")),
			"end_time":   pjClientFirst(p.Get("timeFragment.0.endTime"), p.Get("end_time"), p.Get("endTime"))})
	}
	fences := make([]map[string]string, 0)
	for _, f := range data.Get("fences").Array() {
		name := pjClientFirst(f, f.Get("fenceName"), f.Get("name"), f.Get("fence"), f.Get("label"), f.Get("fenceCode"), f.Get("fence_code"))
		if name == "" {
			continue
		}
		fences = append(fences, map[string]string{"name": name,
			"fence_code": pjClientFirst(f.Get("fenceCode"), f.Get("fence_code")),
			"lat":        pjClientFirst(f.Get("suggest_origin.lat"), f.Get("origin.lat"), f.Get("lat")),
			"lng":        pjClientFirst(f.Get("suggest_origin.lng"), f.Get("origin.lng"), f.Get("lng"))})
	}
	face := 0
	if pjClientFlag(data.Get("face_registered")) || (!data.Get("face_registered").Exists() && (pjClientFlag(data.Get("faceRegistered")) || pjClientFlag(data.Get("has_face")))) {
		face = 1
	}
	out["plans"], out["fences"], out["face_registered"] = plans, fences, face
	return out
}

func pjFlattenYzyun(data gjson.Result) map[string]any {
	snapshot := data.Get("snapshot")
	if !snapshot.IsObject() {
		snapshot = data
	}
	start, end := snapshot.Get("tasks.0.dayStart").String(), snapshot.Get("tasks.0.dayEnd").String()
	window := ""
	if start != "" && end != "" {
		window = start + "-" + end
	}
	face := 1
	if pjClientFlag(snapshot.Get("face.need_photo")) {
		face = 0
	}
	tasks := snapshot.Get("tasks").Value()
	if !snapshot.Get("tasks").IsArray() {
		tasks = []any{}
	}
	return map[string]any{"name": snapshot.Get("student.realName").String(), "school": snapshot.Get("school.name").String(),
		"school_id": snapshot.Get("school.id").String(), "ra_id": snapshot.Get("tasks.0.raId").String(),
		"min_distance": snapshot.Get("tasks.0.mileMin").Float(), "rule_time": window,
		"week_num": snapshot.Get("progress.sumNumber").String(), "week_distance": snapshot.Get("progress.sumKm").String(),
		"class_name": snapshot.Get("student.className").String(), "face_registered": face, "tasks": tasks}
}

// The gateway uses an upstream order id; the direct API uses the student's phone.
func (c *pjClient) faceLink(ctx context.Context, phoneOrYid string) (gjson.Result, error) {
	var result gjson.Result
	var err error
	if c.isPack {
		result, err = c.call(ctx, "faceLink", map[string]any{"yid": phoneOrYid})
	} else {
		form := url.Values{"uid": {c.uid}, "key": {c.key}, "phone": {phoneOrYid}}
		result, err = c.request(ctx, http.MethodPost, c.base+"/api/my/face/link", "application/x-www-form-urlencoded", []byte(form.Encode()), "faceLink")
	}
	if err != nil {
		return result, err
	}
	link := result.Get("data.url")
	if link.Type != gjson.String || !pjValidFaceURL(ctx, link.String()) {
		return gjson.Result{}, &pjUpstreamError{message: "破界人脸链接无效，请稍后重新获取"}
	}
	return result, nil
}

func pjValidFaceURL(ctx context.Context, raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 || strings.Contains(raw, "\\") {
		return false
	}
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	host := strings.ToLower(u.Hostname())
	if address, err := netip.ParseAddr(host); err == nil {
		return pjPublicIP(address)
	}
	if !pjDomainPattern.MatchString(host) || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".test") {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 {
		return false
	}
	for _, address := range addresses {
		if !pjPublicIP(address) {
			return false
		}
	}
	return true
}

func pjPublicIP(address netip.Addr) bool {
	if !address.IsValid() || address.Is4In6() || !address.IsGlobalUnicast() || address.IsPrivate() {
		return false
	}
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(block).Contains(address) {
			return false
		}
	}
	return true
}

func (c *pjClient) ticketCreate(ctx context.Context, orderID, title, content string) (gjson.Result, error) {
	if c.isPack {
		return c.call(ctx, "ticket_submit", map[string]any{"yid": orderID, "title": title, "question": content})
	}
	raw, err := json.Marshal(map[string]any{"uid": c.uid, "key": c.key, "title": title, "content": "订单 " + orderID + "\n" + content})
	if err != nil {
		return gjson.Result{}, fmt.Errorf("反馈内容格式无效")
	}
	return c.request(ctx, http.MethodPost, c.base+"/api/my/ticket/create", "application/json", raw, "ticket_create")
}

func (c *pjClient) ticketList(ctx context.Context, page, limit int) (gjson.Result, error) {
	if !c.isPack {
		return gjson.Result{}, fmt.Errorf("当前破界直连接口未提供反馈列表，请在上游查看")
	}
	return c.call(ctx, "ticket_list", map[string]any{"page": page, "limit": limit})
}

func (c *pjClient) ticketDetail(ctx context.Context, gid string) (gjson.Result, error) {
	if !c.isPack {
		return gjson.Result{}, fmt.Errorf("当前破界直连接口未提供反馈详情，请在上游查看")
	}
	return c.call(ctx, "ticket_detail", map[string]any{"gid": gid})
}

func (c *pjClient) ticketReply(ctx context.Context, gid, content string) (gjson.Result, error) {
	if !c.isPack {
		return gjson.Result{}, fmt.Errorf("当前破界直连接口未提供追加回复，请在上游查看")
	}
	return c.call(ctx, "ticket_reply", map[string]any{"gid": gid, "content": content, "to_upstream": 1})
}
