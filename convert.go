package main

import (
	"context"
	"fmt"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"strconv"
	"strings"
)

// SafeFloat 安全获取指针 float64 值
// 处理 NULL 值情况，防止 panic
func SafeFloat(ptr *float64) float64 {
	if ptr == nil {
		return 0
	}
	return *ptr
}

// SafeStringToFloat 安全将 *string 转换为 float64
func SafeStringToFloat(ptr *string) float64 {
	if ptr == nil || *ptr == "" {
		return 0
	}
	val, _ := strconv.ParseFloat(*ptr, 64)
	return val
}

// GetPriceScale 获取价格精度配置（缓存）
func GetPriceScale(ctx context.Context) int {
	priceScaleStr, err := GetConfigFromDB("jg_price_scale")
	if err != nil || priceScaleStr == "" {
		return 2
	}
	scale, parseErr := strconv.Atoi(priceScaleStr)
	if parseErr != nil || scale < 0 || scale > 6 {
		return 2
	}
	return scale
}

// GetCurrencyName 获取货币名称配置（缓存）
func GetCurrencyName(ctx context.Context) string {
	currencyName, err := GetConfigFromDB("hb_name")
	if err != nil || currencyName == "" {
		return "元"
	}
	return currencyName
}

// FormatPrice 根据配置精度格式化价格
func FormatPrice(amount decimal.Decimal, ctx context.Context) string {
	scale := GetPriceScale(ctx)
	return amount.StringFixed(int32(scale))
}

// SafeStr 安全获取字符串值（支持直接 string 或 *string）
func SafeStr[T ~string | *string](v T) string {
	switch val := any(v).(type) {
	case string:
		return val
	case *string:
		if val == nil {
			return ""
		}
		return *val
	}
	return ""
}

// SafeInt64 安全获取指针 int64 值
func SafeInt64(ptr *int64) int64 {
	if ptr == nil {
		return 0
	}
	return *ptr
}

// SafeInt 安全获取指针 int 值
func SafeInt(ptr *int) int {
	if ptr == nil {
		return 0
	}
	return *ptr
}

// ================================

// GetStringSafe 安全获取字符串类型值（避免 panic）
// 支持 string、int、float64、bool 类型自动转换
func GetStringSafe(val interface{}) string {
	if val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return fmt.Sprintf("%v", val)
	}
}

// GetInt64Safe 安全获取 int64 类型值
func GetInt64Safe(val interface{}) int64 {
	if val == nil {
		return 0
	}
	switch v := val.(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case float64:
		return int64(v)
	case string:
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
		return 0
	default:
		return 0
	}
}

// GetFloat64Safe 安全获取 float64 类型值
func GetFloat64Safe(val interface{}) float64 {
	if val == nil {
		return 0.0
	}
	switch v := val.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
		return 0.0
	default:
		return 0.0
	}
}

// GetBoolSafe 安全获取 bool 类型值
func GetBoolSafe(val interface{}) bool {
	if val == nil {
		return false
	}
	switch v := val.(type) {
	case bool:
		return v
	case string:
		return strings.ToLower(v) == "true" || v == "1"
	case int:
		return v != 0
	case int64:
		return v != 0
	case float64:
		return v != 0
	default:
		return false
	}
}

// GjsonGetString 使用 gjson 安全提取字符串
// body: JSON 响应体字符串
// path: gjson 路径表达式
// 返回: 提取的字符串值
func GjsonGetString(body string, path string) string {
	if !gjson.Valid(body) {
		return ""
	}
	result := gjson.Get(body, path)
	if !result.Exists() {
		return ""
	}
	return result.String()
}

// GjsonGetInt 使用 gjson 安全提取 int64
func GjsonGetInt(body string, path string) int64 {
	if !gjson.Valid(body) {
		return 0
	}
	result := gjson.Get(body, path)
	if !result.Exists() {
		return 0
	}
	return result.Int()
}

// GjsonGetFloat 使用 gjson 安全提取 float64
func GjsonGetFloat(body string, path string) float64 {
	if !gjson.Valid(body) {
		return 0.0
	}
	result := gjson.Get(body, path)
	if !result.Exists() {
		return 0.0
	}
	return result.Float()
}

// GjsonGetBool 使用 gjson 安全提取 bool
func GjsonGetBool(body string, path string) bool {
	if !gjson.Valid(body) {
		return false
	}
	result := gjson.Get(body, path)
	if !result.Exists() {
		return false
	}
	return result.Bool()
}

// ================================
// 高精度金额计算工具（decimal）
// ================================

// DecimalFromString 从字符串创建高精度 decimal
func DecimalFromString(s string) (decimal.Decimal, error) {
	return decimal.NewFromString(s)
}

// DecimalToFloat64 转换为 float64（仅用于展示，不建议用于计算）
func DecimalToFloat64(d decimal.Decimal) float64 {
	f, _ := d.Float64()
	return f
}

// DecimalToString 转换为字符串
func DecimalToString(d decimal.Decimal) string {
	return d.String()
}

// FormatMoney 格式化金额为字符串（保留2位小数）
func FormatMoney(d decimal.Decimal) string {
	return d.Round(2).String()
}
