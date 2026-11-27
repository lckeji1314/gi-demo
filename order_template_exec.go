package main

import (
	"fmt"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
	"strings"
)

func parseRespMapConfig(respMapJSON *string) *RespMapConfig {
	if respMapJSON == nil || *respMapJSON == "" {
		return nil
	}
	var cfg RespMapConfig
	if err := json.Unmarshal([]byte(*respMapJSON), &cfg); err != nil {
		return nil
	}
	return &cfg
}

// ParseAPIResponse 统一解析 API 响应（四合一全能版）
// 参数:
//
//	respStr: 上游 API 返回的原始 JSON 字符串
//	cfg: 数据库里配置的映射规则对象
//
// 返回:
//
//	isSuccess: 是否判断为成功
//	msg: 提取出的提示信息
//	mappedData: 根据 map 配置提取出的所有字段字典
//
// ParseAPIResponse 统一解析 API 响应（四合一全能版 - 增加智能优先级匹配）
// 参数:
//
//	respStr: 上游 API 返回的原始 JSON 字符串
//	cfg: 数据库里配置的映射规则对象
//
// 返回:
//
//	isSuccess: 是否判断为成功
//	msg: 提取出的提示信息
//	mappedData: 根据 map 配置提取出的所有字段字典

func ParseAPIResponse(respStr string, cfg *RespMapConfig, cb *ContextBundle) (bool, string, map[string]string) {
	isSuccess := false
	msg := ""
	mappedData := make(map[string]string)

	if cfg == nil || respStr == "" {
		return isSuccess, upstreamMessageFromRawOptional(respStr), mappedData
	}

	// 1. 构建动态路径替换器
	var replacer *strings.Replacer
	if cb != nil {
		var args []string
		if cb.Order != nil {
			for k, v := range cb.Order {
				args = append(args, "@Order."+k, fmt.Sprintf("%v", v))
			}
		}
		if cb.Input != nil {
			for k, v := range cb.Input {
				args = append(args, "@Input."+k, fmt.Sprintf("%v", v))
			}
		}
		if cb.Huoyuan != nil {
			for k, v := range cb.Huoyuan {
				args = append(args, "@Huoyuan."+k, fmt.Sprintf("%v", v))
			}
		}
		if len(args) > 0 {
			replacer = strings.NewReplacer(args...)
		}
	}

	// 2. 验证是否整体成功
	if cfg.SuccessPath != "" && cfg.SuccessValue != nil {
		path := cfg.SuccessPath
		if replacer != nil {
			path = replacer.Replace(path)
		}
		successValStr := strings.TrimSpace(fmt.Sprintf("%v", cfg.SuccessValue))
		actualVal := strings.TrimSpace(GjsonGetString(respStr, path))
		isSuccess = (actualVal == successValStr)
	}

	// ================= 【核心新增区：多条件智能优先级匹配】 =================
	if cfg.ArrayPath != "" && len(cfg.Match) > 0 {

		// --- 智能动态匹配策略 ---
		orderYid := ""
		if cb != nil && cb.Order != nil && cb.Order["yid"] != nil {
			orderYid = strings.TrimSpace(fmt.Sprintf("%v", cb.Order["yid"]))
		}

		// activeMatches 用来存放“本次真正要执行的匹配条件”
		activeMatches := make(map[string]string)
		yidMatchKey := ""

		// 找出配置中用于匹配 Yid 的字段名（例如 "oid" 或 "id"）
		for k, v := range cfg.Match {
			if strings.Contains(v, "@Order.yid") {
				yidMatchKey = k
				break
			}
		}

		if orderYid != "" && yidMatchKey != "" {
			// 【策略 A】：数据库中 yid 不为空，且配置了 yid 映射规则 -> “仅”使用 yid 精准匹配！
			activeMatches[yidMatchKey] = cfg.Match[yidMatchKey]
		} else {
			// 【策略 B】：数据库中 yid 为空 -> 忽略带有 @Order.yid 的条件，使用其余所有条件进行兜底匹配！
			for k, v := range cfg.Match {
				if !strings.Contains(v, "@Order.yid") {
					activeMatches[k] = v
				}
			}
		}
		// ------------------------

		// 1. 先把整个数组取出来
		arrayRes := gjson.Get(respStr, cfg.ArrayPath)
		if arrayRes.IsArray() {
			// 2. 遍历数组里的每一个对象 (每一行订单)
			for _, item := range arrayRes.Array() {
				matchAll := true

				// 3. 使用动态决定好的 activeMatches 条件进行校验
				for matchKey, matchValTpl := range activeMatches {
					expectedVal := matchValTpl
					if replacer != nil {
						expectedVal = replacer.Replace(expectedVal) // 替换成数据库里的真实值
					}
					actualVal := item.Get(matchKey).String()
					if actualVal != expectedVal {
						matchAll = false
						break // 只要有一个条件不满足，直接跳过这一行
					}
				}

				// 4. 如果所有条件都满足了，这就是我们要找的那一行！
				if matchAll {
					for key, path := range cfg.Map {
						// 从匹配到的当前行中提取数据
						val := strings.TrimSpace(item.Get(path).String())
						mappedData[key] = val
						if key == "msg" {
							msg = val
						}
					}
					break // 找到了就结束遍历，后面的数据直接抛弃
				}
			}
		}
	} else if cfg.Map != nil {
		// ================= 【保留原有的单条件或无条件解析逻辑】 =================
		for key, path := range cfg.Map {
			if replacer != nil {
				path = replacer.Replace(path)
			}
			val := strings.TrimSpace(GjsonGetString(respStr, path))
			mappedData[key] = val
			if key == "msg" {
				msg = val
			}
		}
	}

	if msg == "" {
		msg = upstreamMessageFromRawOptional(respStr)
	}
	return isSuccess, msg, mappedData
}

// =======================================================================

func gjsonGet(body string, path string) interface{} {
	if !gjson.Valid(body) {
		return nil
	}
	result := gjson.Get(body, path)
	if !result.Exists() {
		return nil
	}
	return result.Value()
}

// resetCycleHandler 重设周期
