package main

import (
	"errors"
	"net/http"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

func validateYouyouConfig(config json.RawMessage) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(config, &raw); err != nil || raw == nil {
		return errors.New("优优价格配置必须为对象")
	}
	_, _, err := parseYouyouGraduationProjectPrice(raw["graduation_project"])
	return err
}

// getYouyouConfigHandler 读优优价格配置(返回 JSON 字符串,前端解析) [GET] /system/config/youyou
func getYouyouConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var cv string
	err := db.QueryRowContext(ctx, "SELECT config_value FROM lc_study_config WHERE config_key = 'youyou_config'").Scan(&cv)
	if err != nil {
		sendSuccess(w, map[string]interface{}{}, "获取成功")
		return
	}
	sendSuccess(w, cv, "获取成功")
}

// saveYouyouConfigHandler 保存优优价格配置 [POST] /system/config/youyou/save
func saveYouyouConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req struct {
		Code   string          `json:"code"`
		Config json.RawMessage `json:"config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if len(req.Config) == 0 || string(req.Config) == "null" {
		sendError(w, "配置内容不能为空", 400)
		return
	}
	if err := validateYouyouConfig(req.Config); err != nil {
		sendError(w, err.Error(), http.StatusBadRequest)
		return
	}
	_, err := db.ExecContext(ctx,
		"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)",
		"youyou_config", string(req.Config))
	if err != nil {
		sendError(w, "保存配置失败,请稍后重试", 500)
		return
	}
	deleteCachedConfig("youyou_config")
	InvalidateDictDataCache()
	sendSuccess(w, nil, "保存成功")
}

// getYouyouRuntimeConfigHandler 前端展示用:返回已配置的「真实单价」(配置基础价 × 用户费率 addprice)。
// 不返回 addprice / 余额——前端只按数量乘以这里的单价即得真实价格。[GET] /youyou/config
func getYouyouRuntimeConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)
	cfgStr, _ := GetConfigFromDB("youyou_config")
	rate := getYouyouUserRate(ctx, uid)
	scale := GetPriceScale(ctx)

	prices := computeYouyouRuntimePrices(cfgStr, rate, scale)
	sendSuccess(w, map[string]interface{}{
		"prices": prices,
		"scale":  scale,
	}, "成功")
}

func computeYouyouRuntimePrices(cfgStr string, rate decimal.Decimal, scale int) map[string]float64 {
	prices := map[string]float64{}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(cfgStr), &raw); err != nil {
		return prices
	}
	for key, value := range raw {
		var price decimal.Decimal
		if key == "graduation_project" {
			amount, configured, err := parseYouyouGraduationProjectPrice(value)
			if err != nil || !configured {
				continue
			}
			price = amount
		} else {
			var amount *float64
			if err := json.Unmarshal(value, &amount); err != nil || amount == nil {
				continue
			}
			price = decimal.NewFromFloat(*amount)
		}
		prices[key] = price.Mul(rate).Round(int32(scale)).InexactFloat64()
	}
	return prices
}
