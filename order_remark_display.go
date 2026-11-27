package main

import (
	"sort"
	"strings"

	json "github.com/json-iterator/go"
)

// orderRemarkItem 订单备注的渲染结构：label 取商品备注配置里的中文名，
// value 为已还原成文字的取值，前端直接遍历展示即可。
type orderRemarkItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// remarkOptionItem 商品备注配置中 option_items 的单个选项。
// 下单时存进 ddremark 的是 flag_id，展示时需要换回 label。
type remarkOptionItem struct {
	Label  string      `json:"label"`
	FlagID interface{} `json:"flag_id"`
}

// remarkSchemaField 商品 remarks 配置中的单项，字段名与下单页动态表单保持一致。
type remarkSchemaField struct {
	Type        string             `json:"type"`
	Value       string             `json:"value"`
	Label       string             `json:"label"`
	Multiple    bool               `json:"multiple"`
	Options     []string           `json:"options"`
	OptionItems []remarkOptionItem `json:"option_items"`
}

// buildOrderRemarkItems 把订单的 ddremark JSON 按商品备注配置翻译成可渲染的列表。
// schemaJSON 为商品 remarks 配置，ddremarkJSON 为该订单已存的备注取值。
// 输出顺序与下单页表单一致；配置里未声明的键（历史数据或 API 直传 config）
// 按键名排序追加在后面，避免备注静默丢失。ddremark 为空时返回 nil。
func buildOrderRemarkItems(schemaJSON, ddremarkJSON string) []orderRemarkItem {
	if strings.TrimSpace(ddremarkJSON) == "" {
		return nil
	}

	var values map[string]interface{}
	if err := json.Unmarshal([]byte(ddremarkJSON), &values); err != nil || len(values) == 0 {
		return nil
	}

	var fields []remarkSchemaField
	if strings.TrimSpace(schemaJSON) != "" {
		// 配置损坏时按无配置处理：仍以键名兜底展示，不影响订单列表返回。
		_ = json.Unmarshal([]byte(schemaJSON), &fields)
	}

	items := make([]orderRemarkItem, 0, len(values))
	handled := make(map[string]struct{}, len(values))

	for _, field := range fields {
		key := strings.TrimSpace(field.Value)
		if key == "" {
			continue
		}
		if _, done := handled[key]; done {
			continue
		}
		handled[key] = struct{}{}

		raw, exists := values[key]
		if !exists || isEmptyDynamicRemarkValue(raw) {
			continue
		}

		text := formatRemarkFieldValue(field, raw)
		if text == "" {
			continue
		}

		label := strings.TrimSpace(field.Label)
		if label == "" {
			label = key
		}
		items = append(items, orderRemarkItem{Label: label, Value: text})
	}

	extraKeys := make([]string, 0, len(values))
	for key := range values {
		if _, done := handled[key]; done {
			continue
		}
		extraKeys = append(extraKeys, key)
	}
	sort.Strings(extraKeys)

	for _, key := range extraKeys {
		raw := values[key]
		if isEmptyDynamicRemarkValue(raw) {
			continue
		}
		text := strings.Join(nonEmptyRemarkItems(raw, nil), "、")
		if text == "" {
			continue
		}
		items = append(items, orderRemarkItem{Label: key, Value: text})
	}

	if len(items) == 0 {
		return nil
	}
	return items
}

// formatRemarkFieldValue 按配置声明的类型把单项取值格式化成展示文字。
func formatRemarkFieldValue(field remarkSchemaField, raw interface{}) string {
	if field.Type == "boolean" {
		if isTruthyDynamicRemark(raw) {
			return "是"
		}
		return "否"
	}

	labelByFlag := make(map[string]string, len(field.OptionItems))
	for _, opt := range field.OptionItems {
		flag := formatDynamicRemarkValue(opt.FlagID)
		label := strings.TrimSpace(opt.Label)
		if flag == "" || label == "" {
			continue
		}
		labelByFlag[flag] = label
	}

	return strings.Join(nonEmptyRemarkItems(raw, labelByFlag), "、")
}

// nonEmptyRemarkItems 展开取值并去掉空项，labelByFlag 非空时把 flag_id 换成选项文字。
func nonEmptyRemarkItems(raw interface{}, labelByFlag map[string]string) []string {
	parts := make([]string, 0, 4)
	for _, item := range dynamicRemarkItems(raw) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if label, ok := labelByFlag[item]; ok {
			item = label
		}
		parts = append(parts, item)
	}
	return parts
}
