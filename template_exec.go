package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// ExecTemplate 运行模板并返回标准化结果
func ExecTemplate(ctx context.Context, tpl *ApiTemplate, baseURL string, cb *ContextBundle) (map[string]interface{}, error) {
	// 1. render params and headers using the same placeholder rules.  Both
	// template fields are JSON objects whose values may reference one of the
	// ContextBundle roots (for example, @Huoyuan.pass).
	params, err := renderTemplateStringMap([]byte(tpl.GetParamsJSON()), cb, "params_json")
	if err != nil {
		return nil, err
	}

	// 3. build URL
	fullURL := *tpl.Path
	if !strings.HasPrefix(fullURL, "http://") && !strings.HasPrefix(fullURL, "https://") {
		base := strings.TrimRight(baseURL, "/")
		p := strings.TrimLeft(*tpl.Path, "/")
		// normalize base: allow domain-only entries (example.com) by assuming https:// when missing scheme
		if base != "" && !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
			base = "https://" + base
		}
		fullURL = base + "/" + p
	}

	// 4. headers
	headers, err := renderTemplateStringMap([]byte(tpl.GetHeadersJSON()), cb, "headers_json")
	if err != nil {
		return nil, err
	}

	// 5. send request
	timeout := 10000
	if tpl.TimeoutMs != nil {
		timeout = *tpl.TimeoutMs
	}
	var body []byte
	var status int
	// send request using template's encode setting
	body, status, err = HttpDo(ctx, *tpl.Method, fullURL, params, headers, *tpl.Encode, timeout)
	if err != nil {
		logUpstreamFailure(ctx, "template:"+fullURL, err, "")
		return nil, err
	}

	// 6. parse resp_map_json
	var respMapTpl struct {
		SuccessPath  string            `json:"success_path"`
		SuccessValue interface{}       `json:"success_value"`
		Map          map[string]string `json:"map"`
	}
	respMapJSON := tpl.GetRespMapJSON()
	if len(respMapJSON) > 0 {
		_ = json.Unmarshal(respMapJSON, &respMapTpl)
	}

	raw := string(body)
	parsed := map[string]interface{}{}
	_ = json.Unmarshal(body, &parsed) // ignore error; parsed may be nil

	// 7. mapping
	data := map[string]interface{}{}
	for outKey, path := range respMapTpl.Map {
		// use mapping key as-is (do not trim); DB is expected to store exact output keys
		key := outKey
		// treat explicit "raw" or empty path as raw payload (use path as provided)
		if path == "raw" || path == "" {
			data[key] = raw
			continue
		}
		if v, ok := extractJSONPath(parsed, path); ok {
			data[key] = v
		} else {
			data[key] = nil
		}
	}

	// 8. success check: prefer SuccessPath/value
	success := false
	if respMapTpl.SuccessPath != "" {
		if v, ok := extractJSONPath(parsed, respMapTpl.SuccessPath); ok {
			// compare against SuccessValue (which may be number/string/array)
			success = matchSuccess(v, respMapTpl.SuccessValue)
		}
	}
	if tpl.Action != nil && *tpl.Action == pullOrderSyncTplAction {
		success = status >= 200 && status < 300 && gjson.Valid(raw)
		if success && strings.TrimSpace(respMapTpl.SuccessPath) != "" {
			value := gjson.Get(raw, respMapTpl.SuccessPath)
			success = value.Exists() && matchSuccess(value.Value(), respMapTpl.SuccessValue)
		}
	}

	// 9. return normalized
	if !success {
		logUpstreamFailure(ctx, "template:"+fullURL, fmt.Errorf("%s", upstreamMessageFromRaw(raw, "模板接口返回未匹配成功条件")), raw)
	}
	res := map[string]interface{}{
		"status_code": status,
		"success":     success,
		"data":        data,
		"raw":         raw,
	}
	return res, nil
}

// renderTemplateStringMap parses a JSON object and resolves each value against
// the supplied template context.  It is shared by params_json and
// headers_json so both fields have identical placeholder semantics.
//
// Values are always returned as strings because that is the representation
// accepted by HttpDo and net/http headers.  JSON null is treated as an empty
// value; ordinary constants (including an explicit empty string) are kept as
// provided.
func renderTemplateStringMap(raw []byte, cb *ContextBundle, fieldName string) (map[string]string, error) {
	rendered := make(map[string]string)
	if len(raw) == 0 {
		return rendered, nil
	}

	var values map[string]interface{}
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", fieldName, err)
	}
	if values == nil {
		return rendered, nil
	}
	for key, value := range values {
		rendered[key] = renderTemplateValue(value, cb)
	}
	return rendered, nil
}

func renderTemplateValue(value interface{}, cb *ContextBundle) string {
	if value == nil {
		return ""
	}
	if valueString, ok := value.(string); ok {
		return resolveTemplateString(valueString, cb)
	}
	// Keep the historical params_json behaviour for scalar/non-string values.
	return fmt.Sprintf("%v", value)
}

// resolveTemplateString resolves placeholders in a complete string.  A value
// may be a placeholder by itself ("@Huoyuan.pass") or contain placeholders
// embedded in a larger value ("Bearer @Huoyuan.pass").  Unknown expressions
// are intentionally left unchanged so a literal value is never silently
// destroyed when its context is absent.
func resolveTemplateString(input string, cb *ContextBundle) string {
	if input == "" {
		return input
	}
	if value, ok := simpleResolvePath(input, cb); ok {
		return value
	}

	// Keep the token grammar deliberately narrow: it covers the context roots
	// exposed by the template editor and field names used by existing templates,
	// including @Ddremark.json.city,remark.  Punctuation surrounding a token is
	// not consumed, so values such as "Bearer @Huoyuan.pass" work as expected.
	var out strings.Builder
	for i := 0; i < len(input); {
		at := strings.IndexByte(input[i:], '@')
		if at < 0 {
			out.WriteString(input[i:])
			break
		}
		at += i
		out.WriteString(input[i:at])
		end := templatePlaceholderEnd(input, at)
		if end <= at {
			out.WriteByte(input[at])
			i = at + 1
			continue
		}
		token := input[at:end]
		if value, ok := simpleResolvePath(token, cb); ok {
			out.WriteString(value)
		} else {
			out.WriteString(token)
		}
		i = end
	}
	return out.String()
}

// templatePlaceholderEnd returns the end offset of a supported placeholder
// beginning at start, or start when the @ does not introduce one.  Field names
// may contain letters, digits and '_'; Ddremark's JSON exclusion syntax
// additionally uses commas.  A hyphen is treated as surrounding punctuation
// so values such as "@Huoyuan.pass-v2" interpolate naturally.
func templatePlaceholderEnd(input string, start int) int {
	if start < 0 || start >= len(input) || input[start] != '@' {
		return start
	}
	rootEnd := start + 1
	for rootEnd < len(input) && isTemplateNameChar(input[rootEnd]) {
		rootEnd++
	}
	root := input[start+1 : rootEnd]
	switch root {
	case "Huoyuan", "Order", "Orderform", "Input", "Ddremark":
	default:
		return start
	}
	end := rootEnd
	for end < len(input) {
		ch := input[end]
		if ch == '.' || ch == ',' || isTemplateNameChar(ch) {
			end++
			continue
		}
		break
	}
	// Do not include a trailing dot/comma without a field name.  This keeps
	// ordinary punctuation (for example "@Order.yid,") outside the token.
	for end > rootEnd && (input[end-1] == '.' || input[end-1] == ',') {
		end--
	}
	if end == rootEnd {
		return end // bare root, e.g. @Ddremark
	}
	return end
}

func isTemplateNameChar(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_'
}

// simpleResolvePath resolves expressions like "@Huoyuan.pass" to string.
func simpleResolvePath(expr string, cb *ContextBundle) (string, bool) {
	if cb == nil {
		return "", false
	}
	// Remove leading @ if present
	if strings.HasPrefix(expr, "@") {
		expr = expr[1:]
	}

	parts := strings.Split(expr, ".")
	root := parts[0]
	var src map[string]interface{}
	switch root {
	case "Huoyuan":
		src = cb.Huoyuan
	case "Order":
		src = cb.Order
	case "Orderform":
		src = cb.Orderform
	case "Input":
		src = cb.Input
	case "Ddremark":
		src = cb.Ddremark
	default:
		return "", false
	}
	if src == nil {
		// An absent remark object is equivalent to an empty object for the
		// special JSON forms (@Ddremark and @Ddremark.json).  Other roots remain
		// unresolved so a missing context never turns a credential placeholder
		// into an accidental empty header.
		if root != "Ddremark" {
			return "", false
		}
		src = map[string]interface{}{}
	}
	if len(parts) == 1 {
		b, err := json.Marshal(src)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
	keyPath := parts[1:]
	// 处理 @Ddremark.json 或 @Ddremark.json.city,remark
	if root == "Ddremark" && len(keyPath) >= 1 && keyPath[0] == "json" {
		excludes := []string{}
		if len(keyPath) >= 2 {
			// 解析点号分隔的排除字段，如 json.city,remark → keyPath=["json","city,remark"]
			inside := strings.Join(keyPath[1:], ".")
			for _, f := range strings.Split(inside, ",") {
				f = strings.TrimSpace(f)
				if f != "" {
					excludes = append(excludes, f)
				}
			}
		}
		// 复制 map 并剔除排除字段
		filtered := make(map[string]interface{})
		for k, v := range src {
			skip := false
			for _, ex := range excludes {
				if k == ex {
					skip = true
					break
				}
			}
			if !skip {
				filtered[k] = v
			}
		}
		b, err := json.Marshal(filtered)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
	// 处理 @Ddremark.city 或 @Ddremark.remark 等提取单个字段
	val, ok := traverseToString(src, keyPath)
	return val, ok
}

// traverseToString traverses nested map using keys and returns string if found.
func traverseToString(src map[string]interface{}, keys []string) (string, bool) {
	var cur interface{} = src
	for _, k := range keys {
		switch m := cur.(type) {
		case map[string]interface{}:
			cur = m[k]
		default:
			return "", false
		}
	}
	if cur == nil {
		return "", false
	}
	switch v := cur.(type) {
	case string:
		return v, true
	case float64:
		return fmt.Sprintf("%f", v), true
	case int:
		return fmt.Sprintf("%d", v), true
	case bool:
		return fmt.Sprintf("%t", v), true
	default:
		return fmt.Sprintf("%v", v), true
	}
}

// matchSuccess 匹配成功条件
func matchSuccess(v interface{}, successTpl interface{}) bool {
	if successTpl == nil {
		// loosely treat non-empty truthy as success
		return v != nil
	}
	// direct equality checks for basic types and arrays of allowed values
	switch sv := successTpl.(type) {
	case []interface{}:
		for _, elem := range sv {
			if fmt.Sprintf("%v", elem) == fmt.Sprintf("%v", v) {
				return true
			}
		}
	default:
		if fmt.Sprintf("%v", sv) == fmt.Sprintf("%v", v) {
			return true
		}
	}
	return false
}

// extractJSONPath: supports simple dot + numeric index like data.0.id or "msg" (no dot)
func extractJSONPath(root map[string]interface{}, path string) (interface{}, bool) {
	if path == "" {
		return nil, false
	}

	// 如果没有点号，直接取值
	if !strings.Contains(path, ".") {
		val, ok := root[path]
		return val, ok
	}

	parts := strings.Split(path, ".")
	var cur interface{} = root
	for _, p := range parts {
		if cur == nil {
			return nil, false
		}
		// numeric index?
		if idx, err := strconv.Atoi(p); err == nil {
			switch arr := cur.(type) {
			case []interface{}:
				if idx < 0 || idx >= len(arr) {
					return nil, false
				}
				cur = arr[idx]
			default:
				return nil, false
			}
			continue
		}
		switch m := cur.(type) {
		case map[string]interface{}:
			cur = m[p]
		default:
			return nil, false
		}
	}
	return cur, true
}
