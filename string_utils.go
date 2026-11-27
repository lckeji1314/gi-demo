package main

import (
	"fmt"
	json "github.com/json-iterator/go"
	"strconv"
	"strings"
)

// mergeSpaces 合并多个连续空格为一个（使用全局预编译正则，避免每次调用重新编译）
func mergeSpaces(s string) string {
	return spaceRe.ReplaceAllString(s, " ")
}
func sanitizeMessage(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	// 尝试解析为 JSON 对象
	var obj map[string]interface{}
	if err := json.Unmarshal([]byte(s), &obj); err == nil {
		if v, ok := obj["msg"]; ok {
			return fmt.Sprintf("%v", v)
		}
		if v, ok := obj["message"]; ok {
			return fmt.Sprintf("%v", v)
		}
	}
	// 尝试对转义序列进行反引用，例如将 "\u5b66" 转为中文
	quoted := `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	if unq, err := strconv.Unquote(quoted); err == nil {
		return unq
	}
	return s
}

// CleanStr 终极字符串清洗器，过滤各种乱七八糟的空值变体。
// 防止 null、"null"、'null'、<nil>、undefined 等脏数据入库。
// 【优化】使用类型断言替代 fmt.Sprintf 反射，性能提升 10~50 倍。
func CleanStr(val interface{}) string {
	if val == nil {
		return ""
	}

	var str string
	switch v := val.(type) {
	case string:
		str = v
	case []byte:
		str = string(v)
	case int, int64, float64, bool:
		str = GetStringSafe(v) // 复用已有高效转换
	default:
		str = fmt.Sprintf("%v", v) // 仅作为最后兜底
	}

	str = strings.TrimSpace(str)
	lowerStr := strings.ToLower(str)

	switch lowerStr {
	case "null", "'null'", `"null"`, "<nil>", "undefined", "nil":
		return ""
	}

	return str
}

// isEmptyData 判断 data 是否为空
func isEmptyData(data interface{}) bool {
	if data == nil {
		return true
	}
	switch v := data.(type) {
	case string:
		return strings.TrimSpace(v) == ""
	case []interface{}:
		return len(v) == 0
	case map[string]interface{}:
		return len(v) == 0
	default:
		return false
	}
}
