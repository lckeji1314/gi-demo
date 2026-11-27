package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// RechargeSubmitReq 充值下单请求体
type RechargeSubmitReq struct {
	PaymentMethod string          `json:"paymentMethod" validate:"required"`
	Amount        decimal.Decimal `json:"amount"` // ✅ 删掉 validate 标签，放过它
}

// ManualRechargeReq 手动回调请求体
type ManualRechargeReq struct {
	OutTradeNo string `json:"out_trade_no" validate:"required,max=100"`
}

type RechargePaymentMethods struct {
	Wechat bool
	Alipay bool
	QQ     bool
	USDT   bool
}

type EffectiveRechargeConfig struct {
	GlobalEnabled      bool
	Enabled            bool
	Source             string
	OwnerUID           int64
	PayMin             decimal.Decimal
	PaymentMethods     RechargePaymentMethods
	EpayAPI            string
	EpayPID            string
	EpayKey            string
	BonusWeekdaySwitch bool
	BonusWeekdays      []string
	BonusWeekdayRules  []BonusRule
	BonusDateSwitch    bool
	BonusDateRules     []BonusRule
	BonusNormalRules   []BonusRule
	// USDT 独立赠送规则。仅系统配置读取，缺省时不赠送且不回退易支付规则。
	USDTBonusWeekdaySwitch bool
	USDTBonusWeekdays      []string
	USDTBonusWeekdayRules  []BonusRule
	USDTBonusDateSwitch    bool
	USDTBonusDateRules     []BonusRule
	USDTBonusNormalRules   []BonusRule
}

var (
	errAgentRechargeParentBalanceInsufficient = errors.New("agent recharge parent balance insufficient")
	errAgentRechargeInternal                  = errors.New("agent recharge internal error")
	errBuiltinUSDTAmountExhausted             = errors.New("builtin usdt amount exhausted")
)

// USDT settlement is intentionally serialized for this single-instance deployment.
// The lock is held only around the final idempotency check and balance update.
var builtinUSDTSettlementMu sync.Mutex

func loadEffectiveRechargeConfig(ctx context.Context, uid int64) (*EffectiveRechargeConfig, error) {
	onlineRechargeSwitch, err := GetConfigFromDB("online_recharge_switch")
	if err != nil {
		return nil, err
	}
	globalEnabled := rechargeBoolValue(onlineRechargeSwitch)

	var currentUser struct {
		UUID sql.NullInt64 `db:"uuid"`
	}
	if err := db.GetContext(ctx, &currentUser, "SELECT uuid FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		return nil, err
	}

	if uid == 1 || (currentUser.UUID.Valid && currentUser.UUID.Int64 == 1) {
		return loadSystemRechargeConfig(globalEnabled)
	}
	if !currentUser.UUID.Valid || currentUser.UUID.Int64 <= 0 {
		return &EffectiveRechargeConfig{
			GlobalEnabled: globalEnabled,
			Enabled:       false,
			Source:        "agent",
			PayMin:        decimal.Zero,
		}, nil
	}

	return loadParentRechargeConfig(ctx, globalEnabled, currentUser.UUID.Int64)
}

func loadSystemRechargeConfig(globalEnabled bool) (*EffectiveRechargeConfig, error) {
	cfg := &EffectiveRechargeConfig{
		GlobalEnabled: globalEnabled,
		Enabled:       true,
		Source:        "system",
		OwnerUID:      1,
		PayMin:        decimal.Zero,
	}

	if raw, err := GetConfigFromDB("pay_min"); err == nil {
		cfg.PayMin = rechargeDecimalFromString(raw)
	} else {
		return nil, err
	}

	if raw, err := GetConfigFromDB("is_wxpay"); err == nil {
		cfg.PaymentMethods.Wechat = rechargeBoolValue(raw)
	} else {
		return nil, err
	}
	if raw, err := GetConfigFromDB("is_alipay"); err == nil {
		cfg.PaymentMethods.Alipay = rechargeBoolValue(raw)
	} else {
		return nil, err
	}
	if raw, err := GetConfigFromDB("is_qqpay"); err == nil {
		cfg.PaymentMethods.QQ = rechargeBoolValue(raw)
	} else {
		return nil, err
	}
	if raw, err := GetConfigFromDB("is_usdtpay"); err == nil {
		cfg.PaymentMethods.USDT = rechargeBoolValue(raw)
	} else {
		return nil, err
	}

	cfg.EpayAPI, _ = GetConfigFromDB("epay_api")
	cfg.EpayPID, _ = GetConfigFromDB("epay_pid")
	cfg.EpayKey, _ = GetConfigFromDB("epay_key")
	cfg.EpayAPI = strings.TrimRight(strings.TrimSpace(cfg.EpayAPI), "/")
	cfg.EpayPID = strings.TrimSpace(cfg.EpayPID)
	cfg.EpayKey = strings.TrimSpace(cfg.EpayKey)

	if raw, _ := GetConfigFromDB("bonus_weekday_switch"); raw != "" {
		cfg.BonusWeekdaySwitch = rechargeBoolValue(raw)
	}
	if raw, _ := GetConfigFromDB("bonus_weekdays"); raw != "" {
		cfg.BonusWeekdays = rechargeStringSliceValue(raw)
	}
	if raw, _ := GetConfigFromDB("bonus_weekday_rules"); raw != "" {
		cfg.BonusWeekdayRules = rechargeBonusRulesValue(raw)
	}
	if raw, _ := GetConfigFromDB("bonus_date_switch"); raw != "" {
		cfg.BonusDateSwitch = rechargeBoolValue(raw)
	}
	if raw, _ := GetConfigFromDB("bonus_date_rules"); raw != "" {
		cfg.BonusDateRules = rechargeBonusRulesValue(raw)
	}
	if raw, _ := GetConfigFromDB("bonus_normal_rules"); raw != "" {
		cfg.BonusNormalRules = rechargeBonusRulesValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_weekday_switch"); raw != "" {
		cfg.USDTBonusWeekdaySwitch = rechargeBoolValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_weekdays"); raw != "" {
		cfg.USDTBonusWeekdays = rechargeStringSliceValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_weekday_rules"); raw != "" {
		cfg.USDTBonusWeekdayRules = rechargeBonusRulesValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_date_switch"); raw != "" {
		cfg.USDTBonusDateSwitch = rechargeBoolValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_date_rules"); raw != "" {
		cfg.USDTBonusDateRules = rechargeBonusRulesValue(raw)
	}
	if raw, _ := GetConfigFromDB("usdt_bonus_normal_rules"); raw != "" {
		cfg.USDTBonusNormalRules = rechargeBonusRulesValue(raw)
	}

	return cfg, nil
}

func loadParentRechargeConfig(ctx context.Context, globalEnabled bool, parentUID int64) (*EffectiveRechargeConfig, error) {
	cfg := &EffectiveRechargeConfig{
		GlobalEnabled: globalEnabled,
		Enabled:       false,
		Source:        "agent",
		OwnerUID:      parentUID,
		PayMin:        decimal.Zero,
	}

	var raw sql.NullString
	if err := db.GetContext(ctx, &raw, "SELECT zxcz_json FROM lc_study_user WHERE uid = ? LIMIT 1", parentUID); err != nil {
		if err == sql.ErrNoRows {
			return cfg, nil
		}
		return nil, err
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return cfg, nil
	}

	return parseAgentRechargeConfig(globalEnabled, parentUID, raw.String), nil
}

func parseAgentRechargeConfig(globalEnabled bool, ownerUID int64, raw string) *EffectiveRechargeConfig {
	cfg := &EffectiveRechargeConfig{
		GlobalEnabled: globalEnabled,
		Enabled:       false,
		Source:        "agent",
		OwnerUID:      ownerUID,
		PayMin:        decimal.Zero,
	}

	var root map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &root); err != nil || root == nil {
		return cfg
	}

	payMethods := rechargeMapValue(root["payMethods"])
	bonus := rechargeMapValue(root["bonus"])

	cfg.Enabled = rechargeBoolFromKeys(root, "online_recharge_switch", "enabled")
	cfg.EpayPID = rechargeStringFromKeys(root, "epay_pid", "epayPid")
	cfg.EpayAPI = strings.TrimRight(rechargeStringFromKeys(root, "epay_api", "epay_url", "epayApi"), "/")
	cfg.EpayKey = rechargeStringFromKeys(root, "epay_key", "epayKey")
	cfg.PayMin = rechargeDecimalFromInterface(rechargeValueFromKeys(root, "pay_min", "payMin"))
	cfg.PaymentMethods.QQ = rechargeBoolFromFirst(root, payMethods, "is_qqpay", "qq")
	cfg.PaymentMethods.Wechat = rechargeBoolFromFirst(root, payMethods, "is_wxpay", "wechat")
	cfg.PaymentMethods.Alipay = rechargeBoolFromFirst(root, payMethods, "is_alipay", "alipay")
	cfg.PaymentMethods.USDT = false

	cfg.BonusWeekdaySwitch = rechargeBoolFromFirst(root, bonus, "bonus_weekday_switch", "weekdaySwitch")
	cfg.BonusWeekdays = rechargeStringSliceFromFirst(root, bonus, "bonus_weekdays", "weekdays")
	cfg.BonusWeekdayRules = rechargeBonusRulesFromFirst(root, bonus, "bonus_weekday_rules", "weekdayRules")
	cfg.BonusDateSwitch = rechargeBoolFromFirst(root, bonus, "bonus_date_switch", "dateSwitch")
	cfg.BonusDateRules = rechargeBonusRulesFromFirst(root, bonus, "bonus_date_rules", "dateRules")
	cfg.BonusNormalRules = rechargeBonusRulesFromFirst(root, bonus, "bonus_normal_rules", "normalRules")

	return cfg
}

func (cfg *EffectiveRechargeConfig) publicPayload() map[string]interface{} {
	payMin, _ := cfg.PayMin.Float64()
	return map[string]interface{}{
		"globalEnabled": cfg.GlobalEnabled,
		"enabled":       cfg.GlobalEnabled && cfg.Enabled,
		"source":        cfg.Source,
		"ownerUid":      cfg.OwnerUID,
		"payMin":        payMin,
		"paymentMethods": map[string]bool{
			"wechat": cfg.PaymentMethods.Wechat,
			"alipay": cfg.PaymentMethods.Alipay,
			"qq":     cfg.PaymentMethods.QQ,
			"usdt":   cfg.PaymentMethods.USDT,
		},
	}
}

func (cfg *EffectiveRechargeConfig) epayConfig() (*EpayConfig, error) {
	epayCfg := &EpayConfig{
		API: strings.TrimRight(strings.TrimSpace(cfg.EpayAPI), "/"),
		PID: strings.TrimSpace(cfg.EpayPID),
		Key: strings.TrimSpace(cfg.EpayKey),
	}
	if epayCfg.API == "" || epayCfg.PID == "" || epayCfg.Key == "" {
		return nil, fmt.Errorf("epay config incomplete")
	}
	return epayCfg, nil
}

func (cfg *EffectiveRechargeConfig) paymentEnabled(method string) bool {
	switch method {
	case "wechat":
		return cfg.PaymentMethods.Wechat
	case "alipay":
		return cfg.PaymentMethods.Alipay
	case "qq":
		return cfg.PaymentMethods.QQ
	case "usdt":
		return cfg.PaymentMethods.USDT
	default:
		return false
	}
}

func (cfg *EffectiveRechargeConfig) bonusRulesPayload() map[string]interface{} {
	return bonusRulesPayloadValues(cfg.BonusWeekdaySwitch, cfg.BonusWeekdays, cfg.BonusWeekdayRules, cfg.BonusDateSwitch, cfg.BonusDateRules, cfg.BonusNormalRules)
}

func (cfg *EffectiveRechargeConfig) bonusConfigForPayment(paymentMethod string) *EffectiveRechargeConfig {
	if cfg == nil || !strings.EqualFold(strings.TrimSpace(paymentMethod), "usdt") {
		return cfg
	}
	return &EffectiveRechargeConfig{
		BonusWeekdaySwitch: cfg.USDTBonusWeekdaySwitch,
		BonusWeekdays:      cfg.USDTBonusWeekdays,
		BonusWeekdayRules:  cfg.USDTBonusWeekdayRules,
		BonusDateSwitch:    cfg.USDTBonusDateSwitch,
		BonusDateRules:     cfg.USDTBonusDateRules,
		BonusNormalRules:   cfg.USDTBonusNormalRules,
	}
}

func (cfg *EffectiveRechargeConfig) bonusRulesPayloadForPayment(paymentMethod string) map[string]interface{} {
	return cfg.bonusConfigForPayment(paymentMethod).bonusRulesPayload()
}

func bonusRulesPayloadValues(weekdaySwitch bool, weekdays []string, weekdayRules []BonusRule, dateSwitch bool, dateRules []BonusRule, normalRules []BonusRule) map[string]interface{} {
	if normalRules == nil {
		normalRules = []BonusRule{}
	}
	if weekdays == nil {
		weekdays = []string{}
	}
	if weekdayRules == nil {
		weekdayRules = []BonusRule{}
	}
	if dateRules == nil {
		dateRules = []BonusRule{}
	}
	return map[string]interface{}{
		"bonus_normal_rules":   normalRules,
		"bonus_weekday_switch": weekdaySwitch,
		"bonus_weekdays":       weekdays,
		"bonus_weekday_rules":  weekdayRules,
		"bonus_date_switch":    dateSwitch,
		"bonus_date_rules":     dateRules,
	}
}

func rechargeValueFromKeys(values map[string]interface{}, keys ...string) interface{} {
	if values == nil {
		return nil
	}
	for _, key := range keys {
		if value, ok := values[key]; ok {
			return value
		}
	}
	return nil
}

func rechargeBoolFromKeys(values map[string]interface{}, keys ...string) bool {
	return rechargeBoolValue(rechargeValueFromKeys(values, keys...))
}

func rechargeBoolFromFirst(primary map[string]interface{}, secondary map[string]interface{}, primaryKey string, secondaryKeys ...string) bool {
	if primary != nil {
		if value, ok := primary[primaryKey]; ok {
			return rechargeBoolValue(value)
		}
	}
	return rechargeBoolValue(rechargeValueFromKeys(secondary, secondaryKeys...))
}

func rechargeStringFromKeys(values map[string]interface{}, keys ...string) string {
	value := rechargeValueFromKeys(values, keys...)
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%v", value))
}

func rechargeStringSliceFromFirst(primary map[string]interface{}, secondary map[string]interface{}, primaryKey string, secondaryKey string) []string {
	if primary != nil {
		if value, ok := primary[primaryKey]; ok {
			return rechargeStringSliceValue(value)
		}
	}
	return rechargeStringSliceValue(rechargeValueFromKeys(secondary, secondaryKey))
}

func rechargeBonusRulesFromFirst(primary map[string]interface{}, secondary map[string]interface{}, primaryKey string, secondaryKey string) []BonusRule {
	if primary != nil {
		if value, ok := primary[primaryKey]; ok {
			return rechargeBonusRulesValue(value)
		}
	}
	return rechargeBonusRulesValue(rechargeValueFromKeys(secondary, secondaryKey))
}

func rechargeMapValue(value interface{}) map[string]interface{} {
	switch v := value.(type) {
	case map[string]interface{}:
		return v
	case string:
		var out map[string]interface{}
		if json.Unmarshal([]byte(strings.TrimSpace(v)), &out) == nil {
			return out
		}
	}
	return nil
}

func rechargeBoolValue(value interface{}) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "yes", "on":
			return true
		default:
			return false
		}
	case int:
		return v != 0
	case int64:
		return v != 0
	case float64:
		return v != 0
	case decimal.Decimal:
		return !v.Equal(decimal.Zero)
	default:
		return false
	}
}

func rechargeDecimalFromString(raw string) decimal.Decimal {
	return rechargeDecimalFromInterface(strings.TrimSpace(raw))
}

func rechargeDecimalFromInterface(value interface{}) decimal.Decimal {
	switch v := value.(type) {
	case nil:
		return decimal.Zero
	case decimal.Decimal:
		return v
	case float64:
		return decimal.NewFromFloat(v)
	case int:
		return decimal.NewFromInt(int64(v))
	case int64:
		return decimal.NewFromInt(v)
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return decimal.Zero
		}
		dec, err := decimal.NewFromString(text)
		if err != nil || dec.LessThan(decimal.Zero) {
			return decimal.Zero
		}
		return dec
	default:
		text := strings.TrimSpace(fmt.Sprintf("%v", value))
		if text == "" || text == "<nil>" {
			return decimal.Zero
		}
		dec, err := decimal.NewFromString(text)
		if err != nil || dec.LessThan(decimal.Zero) {
			return decimal.Zero
		}
		return dec
	}
}

func rechargeStringSliceValue(value interface{}) []string {
	switch v := value.(type) {
	case nil:
		return []string{}
	case []string:
		return v
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			text := strings.TrimSpace(fmt.Sprintf("%v", item))
			if text != "" {
				out = append(out, text)
			}
		}
		return out
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return []string{}
		}
		var out []string
		if json.Unmarshal([]byte(text), &out) == nil {
			return out
		}
		return []string{text}
	default:
		return []string{}
	}
}

func rechargeBonusRulesValue(value interface{}) []BonusRule {
	switch v := value.(type) {
	case nil:
		return []BonusRule{}
	case []BonusRule:
		return v
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return []BonusRule{}
		}
		var out []BonusRule
		if json.Unmarshal([]byte(text), &out) == nil {
			return out
		}
		return []BonusRule{}
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return []BonusRule{}
		}
		var out []BonusRule
		if json.Unmarshal(raw, &out) != nil {
			return []BonusRule{}
		}
		return out
	}
}

// ================================
// 在线充值 - 上级信息 & 订单创建 & 回调
// ================================

// rechargeInfoHandler 获取充值页面信息（包含自己和上级信息）
func rechargeInfoHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	// 查询当前用户信息（使用 sqlx 结构体映射）
	var currentUser struct {
		Name   *string `db:"name"`
		UID    *string `db:"uid"`
		Avatar *string `db:"avatar"`
		Money  *string `db:"money"`
		UUID   *int64  `db:"uuid"`
	}
	if err := db.GetContext(ctx, &currentUser, "SELECT name, uid, avatar, money, uuid FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "用户不存在", 400)
			return
		}
		sendError(w, "查询用户信息失败", 500)
		return
	}

	// 上级信息
	var superiorInfo struct {
		Avatar  *string `db:"avatar"`
		Name    *string `db:"name"`
		Notice  *string `db:"notice"`
		Endtime *string `db:"endtime"`
	}
	parentUID := currentUser.UUID
	if parentUID != nil && *parentUID > 0 {
		_ = db.GetContext(ctx, &superiorInfo, "SELECT avatar, name, notice, endtime FROM lc_study_user WHERE uid = ? LIMIT 1", *parentUID)
	}

	rechargeCfg, err := loadEffectiveRechargeConfig(ctx, uid)
	if err != nil {
		sendError(w, "获取充值配置失败", 500)
		return
	}

	resp := map[string]interface{}{
		"myInfo": map[string]interface{}{
			"name":   strings.TrimSpace(SafeStr(currentUser.Name)),
			"uid":    strings.TrimSpace(SafeStr(currentUser.UID)),
			"avatar": strings.TrimSpace(SafeStr(currentUser.Avatar)),
			"money":  SafeStr(currentUser.Money),
		},
		"superiorInfo": map[string]interface{}{
			"avatar":  strings.TrimSpace(SafeStr(superiorInfo.Avatar)),
			"name":    strings.TrimSpace(SafeStr(superiorInfo.Name)),
			"notice":  SafeStr(superiorInfo.Notice),
			"endtime": SafeStr(superiorInfo.Endtime),
		},
		"rechargeConfig": rechargeCfg.publicPayload(),
	}
	sendSuccess(w, resp, "获取充值信息成功")
}

// rechargeSubmitHandler 创建充值订单并返回支付链接
func rechargeSubmitHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 使用 validator 强类型校验
	var req RechargeSubmitReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	uid := mustGetUID(r)
	rechargeCfg, err := loadEffectiveRechargeConfig(ctx, uid)
	if err != nil {
		sendError(w, "获取充值配置失败", 500)
		return
	}
	if !rechargeCfg.GlobalEnabled || !rechargeCfg.Enabled {
		sendError(w, "在线充值暂未开通", 400)
		return
	}

	paymentMethod := req.PaymentMethod
	if !rechargeCfg.paymentEnabled(paymentMethod) {
		sendError(w, "该支付方式暂未开通", 400)
		return
	}

	if req.Amount.LessThanOrEqual(decimal.Zero) {
		sendError(w, "充值金额必须大于0", 400)
		return
	}

	if rechargeCfg.PayMin.GreaterThan(decimal.Zero) && req.Amount.LessThan(rechargeCfg.PayMin) {
		minAmount, _ := rechargeCfg.PayMin.Float64()
		sendError(w, fmt.Sprintf("在线充值最低 %.2f 元", minAmount), 400)
		return
	}

	// 映射支付方式
	estimatedActualAmountDec, _, _ := calculateBonusDecimalWithPaymentConfig(req.Amount, time.Now(), rechargeCfg, paymentMethod)
	if err := validateAgentRechargeParentBalance(ctx, uid, estimatedActualAmountDec); err != nil {
		if errors.Is(err, errAgentRechargeParentBalanceInsufficient) {
			sendError(w, "上级余额不足，暂无法在线充值", 402)
			return
		}
		sendError(w, "校验上级余额失败", 500)
		return
	}

	payType := "alipay"
	switch req.PaymentMethod {
	case "wechat":
		payType = "wxpay"
	case "alipay":
		payType = "alipay"
	case "qq":
		payType = "qqpay"
	case "usdt":
		payType = "usdt"
	}

	var epayCfg *EpayConfig
	if payType != "usdt" {
		var epayErr error
		epayCfg, epayErr = rechargeCfg.epayConfig()
		if epayErr != nil {
			sendError(w, "易支付未正确配置", 500)
			return
		}
	}

	outTradeNo := GenerateOrderID()
	name := fmt.Sprintf("在线充值-%s 学费", FormatPrice(req.Amount, ctx))

	clientIP := r.Header.Get("X-Real-IP")
	if clientIP == "" {
		clientIP = r.Header.Get("X-Forwarded-For")
	}
	if clientIP == "" {
		clientIP = strings.Split(r.RemoteAddr, ":")[0]
	}

	nowTime := time.Now()
	now := nowTime.Format("2006-01-02 15:04:05")

	var usdtPayment map[string]interface{}
	if payType == "usdt" {
		cfg, cfgErr := getBuiltinUSDTConfig()
		if cfgErr != nil {
			sendError(w, "USDT支付未正确配置", 500)
			return
		}
		usdtPayment, _, err = createBuiltinUSDTRechargeOrder(ctx, uid, outTradeNo, req.Amount, name, payType, nowTime, cfg)
		if err != nil {
			if errors.Is(err, errBuiltinUSDTAmountExhausted) {
				sendError(w, "当前USDT支付订单较多，请稍后重试", http.StatusConflict)
				return
			}
			sendError(w, "生成USDT支付信息失败", 500)
			return
		}
	} else {
		// 写入充值订单表（待支付）
		_, err = db.ExecContext(r.Context(),
			`INSERT INTO lc_study_recharge (out_trade_no, uid, money, name, type, status, created_at)
	         VALUES (?, ?, ?, ?, ?, 0, ?)`,
			CleanStr(outTradeNo), uid, FormatPrice(req.Amount, ctx), CleanStr(name), CleanStr(payType), now,
		)
		if err != nil {
			sendError(w, "生成订单失败", 500)
			return
		}
	}

	// 构造易支付跳转地址
	// 当前站点域名 & 协议
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	domain := r.Host

	notifyURL := fmt.Sprintf("%s://%s/api/recharge/notify", scheme, domain)
	returnURL := fmt.Sprintf("%s://%s/#/recharge/charge", scheme, domain)

	var payURL string
	if payType == "usdt" {
		payURL = ""
	} else {
		params := map[string]string{
			"pid":          epayCfg.PID,
			"type":         payType,
			"notify_url":   notifyURL,
			"return_url":   returnURL,
			"out_trade_no": outTradeNo,
			"name":         name,
			"money":        FormatPrice(req.Amount, ctx),
			"sitename":     domain,
		}

		signStr := buildEpaySignString(params)
		sign := md5Sign(signStr, epayCfg.Key)
		params["sign"] = sign
		params["sign_type"] = "MD5"

		q := url.Values{}
		for k, v := range params {
			q.Set(k, v)
		}

		submitURL := epayCfg.API
		if !strings.HasSuffix(strings.ToLower(submitURL), "/submit.php") {
			submitURL += "/submit.php"
		}
		payURL = submitURL + "?" + q.Encode()
	}

	resp := map[string]interface{}{
		"out_trade_no": outTradeNo,
		"pay_url":      payURL,
		"pay_type":     payType,
		"ip":           clientIP,
	}
	if usdtPayment != nil {
		resp["usdt"] = usdtPayment
	}
	sendSuccess(w, resp, "生成订单成功")
}

type BuiltinUSDTConfig struct {
	Address string
	Chain   string
	Rate    decimal.Decimal
}

func getBuiltinUSDTConfig() (*BuiltinUSDTConfig, error) {
	cfg, err := getBuiltinUSDTWalletConfig()
	if err != nil {
		return nil, err
	}
	rateRaw, err := GetConfigFromDB("usdt_rate")
	if err != nil {
		return nil, fmt.Errorf("读取USDT汇率配置失败: %w", err)
	}
	rate, err := decimal.NewFromString(strings.TrimSpace(rateRaw))
	if err != nil || rate.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("USDT汇率配置无效，请在系统配置中填写正数")
	}
	cfg.Rate = rate
	return cfg, nil
}

func getBuiltinUSDTWalletConfig() (*BuiltinUSDTConfig, error) {
	address, _ := GetConfigFromDB("usdt_receive_address")
	chain, _ := GetConfigFromDB("usdt_chain")
	chain = strings.ToUpper(strings.TrimSpace(chain))
	if chain == "" {
		chain = "TRC20"
	}
	if chain != "TRC20" {
		return nil, fmt.Errorf("当前仅支持 TRC20")
	}
	cfg := &BuiltinUSDTConfig{
		Address: strings.TrimSpace(address),
		Chain:   chain,
	}
	if cfg.Address == "" {
		return nil, fmt.Errorf("USDT钱包地址未配置")
	}
	return cfg, nil
}

const (
	builtinUSDTAmountLockName       = "lc_study_recharge_usdt_amount"
	builtinUSDTExpireMinutes        = 15
	builtinUSDTFeeRate              = "0.02"
	builtinUSDTAmountQuarantineTime = 24 * time.Hour
)

func createBuiltinUSDTRechargeOrder(ctx context.Context, uid int64, outTradeNo string, cnyAmount decimal.Decimal, name string, payType string, createdAt time.Time, cfg *BuiltinUSDTConfig) (map[string]interface{}, string, error) {
	var usdtPayment map[string]interface{}
	var tradeNo string
	createdAtText := createdAt.Format("2006-01-02 15:04:05")
	expireAt := createdAt.Add(builtinUSDTExpireMinutes * time.Minute)
	conn, err := db.Connx(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("获取数据库连接失败: %w", err)
	}
	defer conn.Close()

	var lockResult sql.NullInt64
	if err := conn.GetContext(ctx, &lockResult, "SELECT GET_LOCK(?, 5)", builtinUSDTAmountLockName); err != nil {
		return nil, "", fmt.Errorf("获取USDT金额锁失败: %w", err)
	}
	if !lockResult.Valid || lockResult.Int64 != 1 {
		return nil, "", fmt.Errorf("USDT金额生成繁忙，请稍后重试")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(releaseCtx, "SELECT RELEASE_LOCK(?)", builtinUSDTAmountLockName)
	}()

	tx, err := conn.BeginTxx(ctx, nil)
	if err != nil {
		return nil, "", fmt.Errorf("开启USDT订单事务失败: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	usdtPayment, tradeNo, err = buildBuiltinUSDTPayment(ctx, tx, cfg, cnyAmount, expireAt)
	if err != nil {
		return nil, "", err
	}

	_, err = tx.ExecContext(ctx,
		`INSERT INTO lc_study_recharge (out_trade_no, uid, money, name, type, status, trade_no, created_at)
	     VALUES (?, ?, ?, ?, ?, 0, ?, ?)`,
		CleanStr(outTradeNo), uid, FormatPrice(cnyAmount, ctx), CleanStr(name), CleanStr(payType), CleanStr(tradeNo), createdAtText,
	)
	if err != nil {
		return nil, "", fmt.Errorf("生成订单失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, "", fmt.Errorf("提交USDT订单事务失败: %w", err)
	}
	committed = true
	return usdtPayment, tradeNo, nil
}

func buildBuiltinUSDTPayment(ctx context.Context, tx *sqlx.Tx, cfg *BuiltinUSDTConfig, cnyAmount decimal.Decimal, expireAt time.Time) (map[string]interface{}, string, error) {
	baseAmount := calculateUSDTAmount(cnyAmount, cfg.Rate)
	usdtAmount, err := chooseAvailableBuiltinUSDTAmount(ctx, tx, baseAmount)
	if err != nil {
		return nil, "", err
	}
	amountText := usdtAmount.StringFixed(2)
	qrDataURL, err := makeQRCodeDataURL(cfg.Address)
	if err != nil {
		return nil, "", err
	}

	return map[string]interface{}{
		"address": cfg.Address,
		"chain":   cfg.Chain,
		"amount":  amountText,
		// Include the offset so browsers in another timezone calculate the same deadline.
		"expire_at":   expireAt.Format(time.RFC3339),
		"expire_in":   builtinUSDTExpireMinutes * 60,
		"rate":        cfg.Rate.StringFixed(4),
		"qr_content":  cfg.Address,
		"qr_data_url": qrDataURL,
	}, "USDT:" + amountText, nil
}

func calculateUSDTAmount(cnyAmount decimal.Decimal, rate decimal.Decimal) decimal.Decimal {
	feeRate, _ := decimal.NewFromString(builtinUSDTFeeRate)
	return cnyAmount.Div(rate).Mul(decimal.NewFromInt(1).Add(feeRate)).Round(2)
}

func chooseAvailableBuiltinUSDTAmount(ctx context.Context, tx *sqlx.Tx, baseAmount decimal.Decimal) (decimal.Decimal, error) {
	var tradeNos []string
	activeSince := time.Now().Add(-builtinUSDTAmountQuarantineTime).Format("2006-01-02 15:04:05")
	if err := tx.SelectContext(ctx, &tradeNos, `
		SELECT trade_no
		FROM lc_study_recharge
		WHERE type = 'usdt'
		  AND status IN (0, 2)
		  AND created_at >= ?
		  AND trade_no LIKE 'USDT:%'
	`, activeSince); err != nil {
		return decimal.Zero, fmt.Errorf("查询USDT占用金额失败: %w", err)
	}

	occupied := make(map[string]struct{}, len(tradeNos))
	for _, tradeNo := range tradeNos {
		amountText := strings.TrimSpace(strings.TrimPrefix(tradeNo, "USDT:"))
		if amountText == "" || amountText == tradeNo {
			continue
		}
		amount, err := decimal.NewFromString(amountText)
		if err != nil {
			continue
		}
		occupied[amount.Round(2).StringFixed(2)] = struct{}{}
	}

	baseAmount = baseAmount.Round(2)
	for offset := int64(0); offset < 100; offset++ {
		candidate := baseAmount.Add(decimal.NewFromInt(offset).Div(decimal.NewFromInt(100))).Round(2)
		if _, exists := occupied[candidate.StringFixed(2)]; !exists {
			return candidate, nil
		}
	}
	return decimal.Zero, errBuiltinUSDTAmountExhausted
}

func makeQRCodeDataURL(content string) (string, error) {
	code, err := qr.Encode(content, qr.M, qr.Auto)
	if err != nil {
		return "", err
	}
	scaled, err := barcode.Scale(code, 220, 220)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, scaled); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// ================================
// 充值赠送规则计算
// ================================

// BonusRule 赠送规则结构
type BonusRule struct {
	StartDate string  `json:"startDate"` // 开始日期（用于日期范围规则）
	EndDate   string  `json:"endDate"`   // 结束日期（用于日期范围规则）
	Amount    float64 `json:"amount"`    // 满xx元（用于日期/星期规则）
	Ratio     float64 `json:"ratio"`     // 赠送比例
	Desc      string  `json:"desc"`      // 说明
	MinAmount float64 `json:"minAmount"` // 最小金额（用于普通规则）
	MaxAmount float64 `json:"maxAmount"` // 最大金额（用于普通规则）
}

// calculateBonusWithTime 根据指定时间计算充值赠送金额
// 返回实际到账金额（包含本金+赠送）
func calculateBonusWithTime(amount float64, t time.Time) (actualAmount float64, bonusAmount float64, ruleDesc string) {
	actualAmountDec, bonusAmountDec, desc := calculateBonusDecimal(decimal.NewFromFloat(amount), t)
	actualAmount, _ = actualAmountDec.Float64()
	bonusAmount, _ = bonusAmountDec.Float64()
	ruleDesc = desc
	return
}

func calculateBonusDecimal(amount decimal.Decimal, t time.Time) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	cfg, err := loadSystemRechargeConfig(true)
	if err != nil {
		return amount.Round(2), decimal.Zero, "无赠送"
	}
	return calculateBonusDecimalWithConfig(amount, t, cfg)
}

func calculateBonusDecimalForUser(ctx context.Context, uid int64, amount decimal.Decimal, t time.Time) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	cfg, err := loadEffectiveRechargeConfig(ctx, uid)
	if err != nil {
		return calculateBonusDecimal(amount, t)
	}
	return calculateBonusDecimalWithConfig(amount, t, cfg)
}

// calculateBonusDecimalForUserPayment 根据实际付款方式选择赠送规则。
// USDT 使用独立系统配置；规则为空时保持无赠送，不回退到易支付规则。
func calculateBonusDecimalForUserPayment(ctx context.Context, uid int64, amount decimal.Decimal, t time.Time, paymentMethod string) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	if !strings.EqualFold(strings.TrimSpace(paymentMethod), "usdt") {
		return calculateBonusDecimalForUser(ctx, uid, amount, t)
	}
	cfg, err := loadEffectiveRechargeConfig(ctx, uid)
	if err != nil {
		return amount.Round(2), decimal.Zero, "无赠送"
	}
	return calculateBonusDecimalWithPaymentConfig(amount, t, cfg, paymentMethod)
}

func calculateBonusDecimalWithPaymentConfig(amount decimal.Decimal, t time.Time, cfg *EffectiveRechargeConfig, paymentMethod string) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	return calculateBonusDecimalWithConfig(amount, t, cfg.bonusConfigForPayment(paymentMethod))
}

func calculateBonusDecimalWithConfig(amount decimal.Decimal, t time.Time, cfg *EffectiveRechargeConfig) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	if cfg == nil {
		return amount.Round(2), decimal.Zero, "无赠送"
	}
	return calculateBonusDecimalWithRules(amount, t, cfg.BonusWeekdaySwitch, cfg.BonusWeekdays, cfg.BonusWeekdayRules, cfg.BonusDateSwitch, cfg.BonusDateRules, cfg.BonusNormalRules)
}

func calculateBonusDecimalWithRules(amount decimal.Decimal, t time.Time, weekdaySwitch bool, weekdays []string, weekdayRules []BonusRule, dateSwitch bool, dateRules []BonusRule, normalRules []BonusRule) (actualAmount decimal.Decimal, bonusAmount decimal.Decimal, ruleDesc string) {
	actualAmount = amount.Round(2)
	bonusAmount = decimal.Zero
	ruleDesc = "无赠送"
	currentWeekday := int(t.Weekday())
	if currentWeekday == 0 {
		currentWeekday = 7
	}
	currentDate := t.Format("2006-01-02")

	if dateSwitch {
		if actual, bonus, desc, ok := matchBestBonusRule(amount, dateRules, "日期范围赠送", func(rule BonusRule) bool {
			if rule.StartDate == "" || rule.EndDate == "" {
				return false
			}
			return currentDate >= rule.StartDate && currentDate <= rule.EndDate && amount.GreaterThanOrEqual(decimal.NewFromFloat(rule.Amount))
		}); ok {
			return actual, bonus, desc
		}
	}

	if weekdaySwitch {
		currentWeekdayStr := strconv.Itoa(currentWeekday)
		isWeekdayActive := false
		for _, d := range weekdays {
			if d == currentWeekdayStr {
				isWeekdayActive = true
				break
			}
		}
		if isWeekdayActive {
			if actual, bonus, desc, ok := matchBestBonusRule(amount, weekdayRules, "星期特殊赠送", func(rule BonusRule) bool {
				return amount.GreaterThanOrEqual(decimal.NewFromFloat(rule.Amount))
			}); ok {
				return actual, bonus, desc
			}
		}
	}

	if actual, bonus, desc, ok := matchBestBonusRule(amount, normalRules, "常规阶梯赠送", func(rule BonusRule) bool {
		minAmount := decimal.NewFromFloat(rule.MinAmount)
		maxAmount := decimal.NewFromFloat(rule.MaxAmount)
		return amount.GreaterThanOrEqual(minAmount) && (rule.MaxAmount <= 0 || amount.LessThanOrEqual(maxAmount))
	}); ok {
		return actual, bonus, desc
	}

	return actualAmount, bonusAmount, ruleDesc
}

func matchBestBonusRule(amount decimal.Decimal, rules []BonusRule, defaultDesc string, match func(BonusRule) bool) (decimal.Decimal, decimal.Decimal, string, bool) {
	bestActual := amount.Round(2)
	bestBonus := decimal.Zero
	bestDesc := defaultDesc
	matched := false
	for _, rule := range rules {
		if rule.Ratio <= 0 || !match(rule) {
			continue
		}
		actual := amount.Mul(decimal.NewFromFloat(rule.Ratio)).Round(2)
		bonus := actual.Sub(amount).Round(2)
		if bonus.LessThan(decimal.Zero) {
			continue
		}
		if !matched || actual.GreaterThan(bestActual) {
			bestActual = actual
			bestBonus = bonus
			bestDesc = defaultDesc
			if strings.TrimSpace(rule.Desc) != "" {
				bestDesc = rule.Desc
			}
			matched = true
		}
	}
	return bestActual, bestBonus, bestDesc, matched
}

// rechargeNotifyHandler 易支付回调（同步/异步均可使用）
// 验签后同步入账，只有事务提交成功才返回 success，失败时允许支付平台重试。
func rechargeNotifyHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		fmt.Fprint(w, "fail")
		return
	}

	params := make(map[string]string)
	for k, v := range r.Form {
		if len(v) > 0 {
			params[k] = v[0]
		}
	}

	outTradeNo := strings.TrimSpace(params["out_trade_no"])
	if outTradeNo == "" {
		fmt.Fprint(w, "fail")
		return
	}

	var orderInfo struct {
		UID  int64  `db:"uid"`
		Type string `db:"type"`
	}
	if err := db.GetContext(r.Context(), &orderInfo, "SELECT uid, type FROM lc_study_recharge WHERE out_trade_no = ? LIMIT 1", outTradeNo); err != nil {
		fmt.Fprint(w, "fail")
		return
	}
	if epayPaymentType(orderInfo.Type) == "" || params["type"] != epayPaymentType(orderInfo.Type) {
		fmt.Fprint(w, "fail")
		return
	}

	rechargeCfg, err := loadEffectiveRechargeConfig(r.Context(), orderInfo.UID)
	if err != nil {
		fmt.Fprint(w, "fail")
		return
	}
	epayCfg, err := rechargeCfg.epayConfig()
	if err != nil {
		fmt.Fprint(w, "fail")
		return
	}
	if strings.TrimSpace(params["pid"]) != epayCfg.PID {
		fmt.Fprint(w, "fail")
		return
	}

	sign := params["sign"]
	if sign == "" {
		fmt.Fprint(w, "fail")
		return
	}

	signStr := buildEpaySignString(params)
	expectSign := md5Sign(signStr, epayCfg.Key)
	if !strings.EqualFold(sign, expectSign) {
		fmt.Fprint(w, "fail")
		return
	}

	tradeNo := params["trade_no"]
	moneyStr := params["money"]
	tradeStatus := params["trade_status"]

	// 使用 decimal 验证金额（避免 float64 比较问题）
	moneyDec, err := decimal.NewFromString(moneyStr)
	if err != nil || moneyDec.LessThanOrEqual(decimal.Zero) {
		fmt.Fprint(w, "fail")
		return
	}

	if tradeStatus != "TRADE_SUCCESS" && tradeStatus != "TRADE_FINISHED" {
		fmt.Fprint(w, "fail")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := settleRechargePaid(ctx, rechargePayment{
		OutTradeNo: outTradeNo, TradeNo: tradeNo, Money: moneyDec, PaidAt: time.Now(), UID: orderInfo.UID, Type: orderInfo.Type,
	}); err != nil {
		fmt.Printf("[ERROR] recharge paid transaction failed: %v, outTradeNo: %s\n", err, outTradeNo)
		fmt.Fprint(w, "fail")
		return
	}
	fmt.Fprint(w, "success")
}

type rechargePayment struct {
	OutTradeNo string
	TradeNo    string
	Money      decimal.Decimal
	PaidAt     time.Time
	UID        int64
	Type       string
}

func settleRechargePaid(ctx context.Context, payment rechargePayment) (bool, error) {
	outTradeNo, tradeNo, paidMoney, paidTime := payment.OutTradeNo, payment.TradeNo, payment.Money, payment.PaidAt
	if strings.TrimSpace(tradeNo) == "" || paidMoney.LessThanOrEqual(decimal.Zero) || paidTime.IsZero() {
		return false, fmt.Errorf("支付凭据不完整")
	}
	settled := false
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var order struct {
			UID     int64           `db:"uid"`
			Money   decimal.Decimal `db:"money"`
			Type    string          `db:"type"`
			Status  int             `db:"status"`
			PaidAt  sql.NullString  `db:"paid_at"`
			TradeNo sql.NullString  `db:"trade_no"`
		}
		err := tx.GetContext(ctx, &order, "SELECT uid, money, type, status, paid_at, trade_no FROM lc_study_recharge WHERE out_trade_no = ? FOR UPDATE", outTradeNo)
		if err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("订单不存在: %s", outTradeNo)
			}
			return fmt.Errorf("查询订单失败: %w", err)
		}
		if (payment.UID > 0 && order.UID != payment.UID) || order.Type != payment.Type || !paidMoney.Equal(order.Money) {
			return fmt.Errorf("支付凭据与订单不匹配")
		}
		if order.Status == 1 {
			if order.TradeNo.Valid && order.TradeNo.String != "" && order.TradeNo.String != tradeNo {
				return fmt.Errorf("支付流水号与已到账订单不匹配")
			}
			settled = true
			return nil
		}
		if order.Status != 0 || (order.PaidAt.Valid && order.PaidAt.String != "") {
			return fmt.Errorf("订单状态不可入账: %d", order.Status)
		}
		if order.Type == "usdt" {
			var usedID int64
			err = tx.GetContext(ctx, &usedID, "SELECT id FROM lc_study_recharge WHERE type = 'usdt' AND status = 1 AND trade_no = ? AND out_trade_no <> ? LIMIT 1", tradeNo, outTradeNo)
			if err == nil && usedID > 0 {
				return fmt.Errorf("USDT链上交易已被其他订单使用: %s", tradeNo)
			}
			if err != nil && err != sql.ErrNoRows {
				return fmt.Errorf("校验USDT交易唯一性失败: %w", err)
			}
		}

		actualAmountDec, bonusAmountDec, ruleDesc := calculateBonusDecimalForUserPayment(ctx, order.UID, order.Money, paidTime, order.Type)
		now := paidTime.Format("2006-01-02 15:04:05")
		result, err := tx.ExecContext(ctx, `UPDATE lc_study_recharge SET status = 1, trade_no = ?, paid_at = ?, bonus_amount = ?, rule_desc = ? WHERE out_trade_no = ? AND status = 0`,
			tradeNo, now, FormatPrice(bonusAmountDec, ctx), CleanStr(ruleDesc), outTradeNo)
		if err != nil {
			return fmt.Errorf("更新充值订单状态失败: %w", err)
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("充值订单状态变更失败")
		}

		addMoneyStr := FormatPrice(actualAmountDec, ctx)
		result, err = tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", addMoneyStr, order.UID)
		if err != nil {
			return fmt.Errorf("给用户加款失败: %w", err)
		}
		rowsAffected, err = result.RowsAffected()
		if err != nil || rowsAffected != 1 {
			return fmt.Errorf("用户不存在或加款失败")
		}

		if err := settleAgentRechargeDebit(ctx, tx, order.UID, actualAmountDec, now); err != nil {
			return err
		}

		var newMoneyStr string
		if err := tx.GetContext(ctx, &newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", order.UID); err != nil {
			return fmt.Errorf("查询用户余额失败: %w", err)
		}

		orderMoneyFloat, _ := order.Money.Float64()
		actualAmountFloat, _ := actualAmountDec.Float64()
		bonusAmountFloat, _ := bonusAmountDec.Float64()
		logTitle := "在线充值"
		logContent := fmt.Sprintf("充值 %.2f 元，余额：%s", orderMoneyFloat, newMoneyStr)
		if bonusAmountDec.GreaterThan(decimal.Zero) {
			logContent = fmt.Sprintf("充值 %.2f 元，赠送 %.2f 元，实到账 %.2f 元，规则：%s，余额：%s", orderMoneyFloat, bonusAmountFloat, actualAmountFloat, ruleDesc, newMoneyStr)
		}

		_, err = tx.ExecContext(ctx, "INSERT INTO lc_study_logs (uid, title, content, consume_amount, remaining_amount, operation_time) VALUES (?, ?, ?, ?, ?, ?)",
			order.UID, logTitle, logContent, addMoneyStr, newMoneyStr, now)
		if err != nil {
			return fmt.Errorf("写入资金日志失败: %w", err)
		}
		settled = true
		return nil
	})
	return settled && err == nil, err
}

// rechargeStatusHandler 查询充值订单状态（前端轮询用）
// 仅允许查询当前登录用户自己的订单
func settleAgentRechargeDebit(ctx context.Context, tx *sqlx.Tx, childUID int64, actualAmount decimal.Decimal, now string) error {
	var childInfo struct {
		ParentUID sql.NullInt64 `db:"uuid"`
		Addprice  string        `db:"addprice"`
		User      string        `db:"user"`
		Name      string        `db:"name"`
	}
	if err := tx.GetContext(ctx, &childInfo, "SELECT uuid, addprice, user, name FROM lc_study_user WHERE uid = ? LIMIT 1", childUID); err != nil {
		log.Printf("[recharge] query child for agent debit failed: child_uid=%d err=%v", childUID, err)
		return errAgentRechargeInternal
	}
	if !childInfo.ParentUID.Valid || childInfo.ParentUID.Int64 <= 1 {
		return nil
	}

	parentUID := childInfo.ParentUID.Int64
	var parentInfo struct {
		Addprice string `db:"addprice"`
	}
	if err := tx.GetContext(ctx, &parentInfo, "SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1", parentUID); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("上级用户不存在: %d", parentUID)
		}
		log.Printf("[recharge] query parent for agent debit failed: parent_uid=%d child_uid=%d err=%v", parentUID, childUID, err)
		return errAgentRechargeInternal
	}

	parentLevelDec, err := decimal.NewFromString(strings.TrimSpace(parentInfo.Addprice))
	if err != nil || parentLevelDec.LessThan(decimal.Zero) {
		return fmt.Errorf("上级等级配置异常")
	}
	childLevelDec, err := decimal.NewFromString(strings.TrimSpace(childInfo.Addprice))
	if err != nil || childLevelDec.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("充值用户等级配置异常")
	}

	debitDec := parentLevelDec.Div(childLevelDec).Mul(actualAmount)
	if debitDec.LessThan(decimal.Zero) {
		debitDec = decimal.Zero
	}
	if debitDec.IsZero() {
		return nil
	}
	debitStr := FormatPrice(debitDec, ctx)

	result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = COALESCE(money,0) - ? WHERE uid = ? AND COALESCE(money,0) >= CAST(? AS DECIMAL(20,4))",
		debitStr, parentUID, debitStr)
	if err != nil {
		log.Printf("[recharge] debit parent balance failed: parent_uid=%d child_uid=%d debit=%s err=%v", parentUID, childUID, debitStr, err)
		return errAgentRechargeInternal
	}
	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		// settleAgentRechargeDebit 只在支付结算阶段调用，走到这里意味着下级用户已在
		// 外部真实付款，但结算时上级余额不足、整笔入账事务将回滚——钱处于"平台已收、
		// 用户未到账"的悬挂态。下单前虽有预检，但下单到支付之间上级余额可能已变化，
		// 无法根除。此处落一条醒目告警供人工发现并补账（补上级余额或手动给下级入账）。
		SyncLog.With("task_type", "recharge_agent_hang").Errorf(
			"【需人工补账】代理充值悬挂：下级已付款但上级余额不足，入账已回滚。parent_uid=%d child_uid=%d 应扣=%s",
			parentUID, childUID, debitStr)
		return errAgentRechargeParentBalanceInsufficient
	}

	var parentNewMoneyStr string
	if err := tx.GetContext(ctx, &parentNewMoneyStr, "SELECT COALESCE(money,'0') FROM lc_study_user WHERE uid = ?", parentUID); err != nil {
		log.Printf("[recharge] query parent balance after debit failed: parent_uid=%d child_uid=%d err=%v", parentUID, childUID, err)
		return errAgentRechargeInternal
	}

	unit := getPriceUnit()
	childName := strings.TrimSpace(childInfo.Name)
	childUser := strings.TrimSpace(childInfo.User)
	logContent := fmt.Sprintf("下级用户 %d 在线充值到账 %s%s，按等级比例扣除 -%s%s",
		childUID, FormatPrice(actualAmount, ctx), unit, debitStr, unit)
	if childUser != "" || childName != "" {
		logContent = fmt.Sprintf("下级用户 %d 在线充值到账 %s%s，按等级比例扣除 -%s%s（账号：%s，昵称：%s）",
			childUID, FormatPrice(actualAmount, ctx), unit, debitStr, unit, childUser, childName)
	}

	_, err = tx.ExecContext(ctx, "INSERT INTO lc_study_logs (uid, title, content, consume_amount, remaining_amount, operation_time) VALUES (?, ?, ?, ?, ?, ?)",
		parentUID, "在线充值扣款", logContent, "-"+debitStr, parentNewMoneyStr, now)
	if err != nil {
		log.Printf("[recharge] insert parent debit log failed: parent_uid=%d child_uid=%d err=%v", parentUID, childUID, err)
		return errAgentRechargeInternal
	}
	return nil
}

func validateAgentRechargeParentBalance(ctx context.Context, childUID int64, actualAmount decimal.Decimal) error {
	var childInfo struct {
		ParentUID sql.NullInt64 `db:"uuid"`
		Addprice  string        `db:"addprice"`
	}
	if err := db.GetContext(ctx, &childInfo, "SELECT uuid, addprice FROM lc_study_user WHERE uid = ? LIMIT 1", childUID); err != nil {
		return fmt.Errorf("查询充值用户信息失败: %w", err)
	}
	if !childInfo.ParentUID.Valid || childInfo.ParentUID.Int64 <= 1 {
		return nil
	}

	var parentInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
	}
	if err := db.GetContext(ctx, &parentInfo, "SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", childInfo.ParentUID.Int64); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("上级用户不存在: %d", childInfo.ParentUID.Int64)
		}
		return fmt.Errorf("查询上级用户信息失败: %w", err)
	}

	parentLevelDec, err := decimal.NewFromString(strings.TrimSpace(parentInfo.Addprice))
	if err != nil || parentLevelDec.LessThan(decimal.Zero) {
		return fmt.Errorf("上级等级配置异常")
	}
	childLevelDec, err := decimal.NewFromString(strings.TrimSpace(childInfo.Addprice))
	if err != nil || childLevelDec.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("充值用户等级配置异常")
	}
	parentMoneyDec, err := decimal.NewFromString(strings.TrimSpace(parentInfo.Money))
	if err != nil {
		return fmt.Errorf("上级余额格式异常")
	}

	debitDec := parentLevelDec.Div(childLevelDec).Mul(actualAmount)
	if debitDec.LessThan(decimal.Zero) {
		debitDec = decimal.Zero
	}
	debitDec, _ = decimal.NewFromString(FormatPrice(debitDec, ctx))
	if parentMoneyDec.LessThan(debitDec) {
		return errAgentRechargeParentBalanceInsufficient
	}
	return nil
}

func rechargeStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	rechargeCfg, err := loadEffectiveRechargeConfig(r.Context(), uid)
	if err != nil {
		sendError(w, "获取充值配置失败", 500)
		return
	}
	if !rechargeCfg.GlobalEnabled {
		sendError(w, "在线充值暂未开通", 400)
		return
	}

	outTradeNo := strings.TrimSpace(r.URL.Query().Get("out_trade_no"))
	if outTradeNo == "" {
		sendError(w, "缺少订单号", 400)
		return
	}

	type RechargeOrder struct {
		UID       int64           `db:"uid"`
		Money     decimal.Decimal `db:"money"`
		Type      string          `db:"type"`
		Status    int             `db:"status"`
		TradeNo   sql.NullString  `db:"trade_no"`
		CreatedAt string          `db:"created_at"`
	}
	var order RechargeOrder
	err = db.GetContext(r.Context(), &order, "SELECT uid, money, type, status, trade_no, created_at FROM lc_study_recharge WHERE out_trade_no = ? LIMIT 1", outTradeNo)
	if err != nil {
		if err == sql.ErrNoRows {
			sendSuccess(w, map[string]interface{}{"paid": false}, "订单不存在")
			return
		}
		sendError(w, "查询订单失败", 500)
		return
	}
	orderUID, status := order.UID, order.Status

	// 只能查自己的订单
	if orderUID != uid {
		sendError(w, "无权查看该订单", 403)
		return
	}

	paid := status == 1
	expired := status == 2
	if !paid && !expired && order.Type == "usdt" {
		if isBuiltinUSDTOrderExpired(order.CreatedAt, time.Now()) {
			expired = true
			_, _ = expireBuiltinUSDTRecharge(r.Context(), outTradeNo)
		} else {
			settled, settleErr := settleBuiltinUSDTRecharge(r.Context(), outTradeNo, order.Money, order.TradeNo.String, order.CreatedAt)
			if settleErr != nil {
				logUpstreamFailure(r.Context(), "tronscan.transfers", settleErr, "")
			}
			if errors.Is(settleErr, errAgentRechargeParentBalanceInsufficient) {
				sendError(w, "上级余额不足，充值暂未到账", 402)
				return
			}
			if errors.Is(settleErr, errAgentRechargeInternal) {
				sendError(w, "充值处理失败，请稍后重试", 500)
				return
			}
			if settleErr == nil && settled {
				paid = true
			}
		}
	}
	sendSuccess(w, map[string]interface{}{"paid": paid, "expired": expired}, upstreamLastMessage(r.Context(), "查询成功"))
}

func settleBuiltinUSDTRecharge(ctx context.Context, outTradeNo string, orderMoney decimal.Decimal, tradeNo string, createdAt string) (bool, error) {
	if !strings.HasPrefix(tradeNo, "USDT:") {
		return false, nil
	}
	expectedAmount, err := decimal.NewFromString(strings.TrimPrefix(tradeNo, "USDT:"))
	if err != nil || expectedAmount.LessThanOrEqual(decimal.Zero) {
		return false, err
	}
	expectedAmount = expectedAmount.Round(2)
	if isBuiltinUSDTOrderExpired(createdAt, time.Now()) {
		_, _ = expireBuiltinUSDTRecharge(ctx, outTradeNo)
		return false, nil
	}

	cfg, err := getBuiltinUSDTWalletConfig()
	if err != nil {
		return false, err
	}

	createdTime, _ := time.ParseInLocation("2006-01-02 15:04:05", createdAt, time.Local)
	txID, err := findUSDTTransfer(ctx, cfg, expectedAmount, createdTime)
	if err != nil || txID == "" {
		return false, err
	}

	builtinUSDTSettlementMu.Lock()
	defer builtinUSDTSettlementMu.Unlock()
	return settleRechargePaid(ctx, rechargePayment{
		OutTradeNo: outTradeNo, TradeNo: txID, Money: orderMoney, PaidAt: time.Now(), Type: "usdt",
	})
}

func isBuiltinUSDTOrderExpired(createdAt string, now time.Time) bool {
	createdTime, err := time.ParseInLocation("2006-01-02 15:04:05", createdAt, time.Local)
	if err != nil || createdTime.IsZero() {
		return false
	}
	return now.After(createdTime.Add(builtinUSDTExpireMinutes * time.Minute))
}

func expireBuiltinUSDTRecharge(ctx context.Context, outTradeNo string) (bool, error) {
	result, err := db.ExecContext(ctx, "UPDATE lc_study_recharge SET status = 2 WHERE out_trade_no = ? AND type = 'usdt' AND status = 0", outTradeNo)
	if err != nil {
		return false, err
	}
	rows, _ := result.RowsAffected()
	return rows > 0, nil
}

func findUSDTTransfer(ctx context.Context, cfg *BuiltinUSDTConfig, expectedAmount decimal.Decimal, createdTime time.Time) (string, error) {
	if cfg.Chain != "TRC20" {
		return "", fmt.Errorf("unsupported usdt chain: %s", cfg.Chain)
	}
	expectedAmount = expectedAmount.Round(2)
	apiURL := "https://apilist.tronscanapi.com/api/token_trc20/transfers"
	params := map[string]string{
		"limit":            "50",
		"start":            "0",
		"sort":             "-timestamp",
		"count":            "true",
		"relatedAddress":   cfg.Address,
		"contract_address": "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t",
	}

	body, statusCode, err := HttpDo(ctx, http.MethodGet, apiURL, params, nil, "", 10000)
	if err != nil {
		return "", err
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("%s", upstreamMessageFromRaw(string(body), fmt.Sprintf("tronscan http status: %d", statusCode)))
	}

	transfers := gjson.GetBytes(body, "token_transfers")
	if !transfers.Exists() {
		transfers = gjson.GetBytes(body, "data")
	}
	var txID string
	transfers.ForEach(func(_, item gjson.Result) bool {
		toAddress := strings.TrimSpace(item.Get("to_address").String())
		if toAddress == "" {
			toAddress = strings.TrimSpace(item.Get("toAddress").String())
		}
		if !strings.EqualFold(toAddress, cfg.Address) {
			return true
		}
		confirmed := item.Get("confirmed")
		if !confirmed.Exists() || !confirmed.Bool() {
			return true
		}
		blockTS := item.Get("block_ts").Int()
		if blockTS == 0 {
			blockTS = item.Get("timestamp").Int()
		}
		// Do not accept transfers from before this invoice was created. With a
		// shared wallet, a backward tolerance can attach an old same-amount
		// transfer to a new order.
		if !createdTime.IsZero() && blockTS > 0 && time.UnixMilli(blockTS).Before(createdTime) {
			return true
		}

		amount := parseTRC20TransferAmount(item).Round(2)
		if amount.Equal(expectedAmount) {
			txID = item.Get("transaction_id").String()
			if txID == "" {
				txID = item.Get("transaction_hash").String()
			}
			return false
		}
		return true
	})
	return txID, nil
}

func parseTRC20TransferAmount(item gjson.Result) decimal.Decimal {
	for _, key := range []string{"amount_str", "amount", "value"} {
		raw := strings.TrimSpace(item.Get(key).String())
		if raw == "" {
			continue
		}
		if dec, err := decimal.NewFromString(raw); err == nil {
			if dec.GreaterThan(decimal.NewFromInt(100000)) {
				return dec.Div(decimal.NewFromInt(1000000)).Round(6)
			}
			return dec.Round(6)
		}
	}
	raw := strings.TrimSpace(item.Get("quant").String())
	if raw == "" {
		return decimal.Zero
	}
	dec, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero
	}
	tokenDecimal := item.Get("tokenInfo.tokenDecimal").Int()
	if tokenDecimal <= 0 {
		tokenDecimal = 6
	}
	return dec.Div(decimal.NewFromInt(1).Shift(int32(tokenDecimal))).Round(6)
}

// getBonusRulesHandler 获取当前用户生效的充值赠送规则
func getBonusRulesHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	rechargeCfg, err := loadEffectiveRechargeConfig(r.Context(), uid)
	if err != nil {
		sendError(w, "获取充值配置失败", 500)
		return
	}
	sendSuccess(w, rechargeCfg.bonusRulesPayloadForPayment(r.URL.Query().Get("paymentMethod")), "查询成功")
}

// =============================
// 充值日志管理
// =============================

// RechargeLogRow 充值日志表结构
type RechargeLogRow struct {
	ID          int64           `db:"id"`
	OutTradeNo  string          `db:"out_trade_no"`
	UID         int64           `db:"uid"`
	Money       decimal.Decimal `db:"money"`
	Name        string          `db:"name"`
	Type        string          `db:"type"`
	Status      int             `db:"status"`
	TradeNo     sql.NullString  `db:"trade_no"`
	BonusAmount decimal.Decimal `db:"bonus_amount"`
	RuleDesc    sql.NullString  `db:"rule_desc"`
	CreatedAt   string          `db:"created_at"`
	PaidAt      sql.NullString  `db:"paid_at"`
}

// getRechargeLogListHandler 获取充值日志列表
func getRechargeLogListHandler(w http.ResponseWriter, r *http.Request) {
	// 解析查询参数
	query := r.URL.Query()
	outTradeNo := query.Get("out_trade_no")
	uidStr := query.Get("uid")
	payType := query.Get("type")
	statusStr := query.Get("status")
	pageStr := query.Get("page")
	pageSizeStr := query.Get("page_size")

	// 分页参数
	page := 1
	pageSize := 10
	if p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
		page = p
	}
	if ps, err := strconv.Atoi(pageSizeStr); err == nil && ps > 0 {
		pageSize = ps
	}
	offset := (page - 1) * pageSize

	// 构建查询条件
	whereClause := "1=1"
	args := []interface{}{}

	if outTradeNo != "" {
		whereClause += " AND out_trade_no = ?"
		args = append(args, outTradeNo)
	}
	if uidStr != "" {
		whereClause += " AND uid = ?"
		args = append(args, uidStr)
	}
	if payType != "" {
		whereClause += " AND type = ?"
		args = append(args, payType)
	}
	if statusStr != "" {
		whereClause += " AND status = ?"
		args = append(args, statusStr)
	}

	// 查询总数
	var total int
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM lc_study_recharge WHERE %s", whereClause)
	if err := db.GetContext(r.Context(), &total, countSQL, args...); err != nil {
		sendError(w, "查询总数失败", 500)
		return
	}

	// 查询列表
	listSQL := fmt.Sprintf("SELECT id, out_trade_no, uid, money, name, type, status, trade_no, bonus_amount, rule_desc, created_at, paid_at FROM lc_study_recharge WHERE %s ORDER BY id DESC LIMIT ? OFFSET ?", whereClause)
	args = append(args, pageSize, offset)

	var list []RechargeLogRow
	if err := db.SelectContext(r.Context(), &list, listSQL, args...); err != nil {
		sendError(w, "查询列表失败", 500)
		return
	}

	// 转换数据
	result := make([]map[string]interface{}, len(list))
	for i, item := range list {
		result[i] = map[string]interface{}{
			"id":           item.ID,
			"out_trade_no": item.OutTradeNo,
			"uid":          item.UID,
			"money":        item.Money,
			"name":         item.Name,
			"type":         item.Type,
			"status":       item.Status,
			"trade_no":     item.TradeNo.String,
			"bonus_amount": item.BonusAmount,
			"rule_desc":    item.RuleDesc.String,
			"created_at":   item.CreatedAt,
			"paid_at":      item.PaidAt.String,
		}
	}

	sendSuccess(w, map[string]interface{}{
		"records": result,
		"total":   total,
	}, "查询成功")
}

// manualRechargeCallbackHandler 手动回调（给用户到账）
// 严格遵循银行级资金安全规范：强事务 + FOR UPDATE 排他锁 + decimal 精确计算 + 事务内同步写日志
func manualRechargeCallbackHandler(w http.ResponseWriter, r *http.Request) {
	// 使用 validator 强类型校验
	var req ManualRechargeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	outTradeNo := strings.TrimSpace(req.OutTradeNo)

	// 使用统一的强事务封装（RunInTransactionCtx）
	ctx := r.Context()
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		// 1. 查询订单并加排他锁（防止重复到账）
		var order struct {
			ID          int64           `db:"id"`
			UID         int64           `db:"uid"`
			Money       decimal.Decimal `db:"money"`
			Type        string          `db:"type"`
			Status      int             `db:"status"`
			TradeNo     sql.NullString  `db:"trade_no"`
			BonusAmount decimal.Decimal `db:"bonus_amount"`
			RuleDesc    sql.NullString  `db:"rule_desc"`
			PaidAt      sql.NullString  `db:"paid_at"`
			CreatedAt   sql.NullString  `db:"created_at"`
		}

		err := tx.Get(&order, "SELECT id, uid, money, type, status, trade_no, bonus_amount, rule_desc, paid_at, created_at FROM lc_study_recharge WHERE out_trade_no = ? LIMIT 1 FOR UPDATE", outTradeNo)
		if err == sql.ErrNoRows {
			return fmt.Errorf("订单不存在: %s", outTradeNo)
		}
		if err != nil {
			return fmt.Errorf("查询订单失败: %w", err)
		}

		// 2. 幂等性判断：已支付或已回调过
		if order.Status == 1 {
			return fmt.Errorf("订单已支付，不能重复回调")
		}
		if order.PaidAt.Valid && order.PaidAt.String != "" {
			return fmt.Errorf("订单已处理，不能重复回调")
		}

		// 3. 实时计算赠送金额（与正常支付回调一致），使用订单创建时间计算赠送
		orderTime := time.Now()
		if order.CreatedAt.Valid && order.CreatedAt.String != "" {
			if parsedTime, err := time.Parse("2006-01-02 15:04:05", order.CreatedAt.String); err == nil {
				orderTime = parsedTime
			} else if parsedTime, err := time.Parse("2006-01-02", order.CreatedAt.String); err == nil {
				orderTime = parsedTime
			}
		}
		orderMoneyFloat, _ := order.Money.Float64()
		actualAmountDec, bonusAmountDec, ruleDesc := calculateBonusDecimalForUserPayment(ctx, order.UID, order.Money, orderTime, order.Type)
		actualAmount, _ := actualAmountDec.Float64()
		bonusAmount, _ := bonusAmountDec.Float64()

		// 4. 先更新订单状态为已支付（标记订单已完成，防止并发重复处理）
		now := time.Now().Format("2006-01-02 15:04:05")
		_, err = tx.Exec("UPDATE lc_study_recharge SET status = 1, paid_at = ?, bonus_amount = ?, rule_desc = ? WHERE out_trade_no = ?",
			now, FormatPrice(bonusAmountDec, ctx), CleanStr(ruleDesc), CleanStr(outTradeNo))
		if err != nil {
			return fmt.Errorf("更新订单状态失败: %w", err)
		}

		// 5. 安全给用户加余额（使用 decimal）
		addMoneyStr := FormatPrice(actualAmountDec, ctx)
		result, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", addMoneyStr, order.UID)
		if err != nil {
			return fmt.Errorf("更新余额失败: %w", err)
		}

		rowsAffected, _ := result.RowsAffected()
		if rowsAffected == 0 {
			return fmt.Errorf("用户不存在或更新失败")
		}

		// 6. 查询加钱后的最新余额
		var newMoneyStr string
		if err := settleAgentRechargeDebit(ctx, tx, order.UID, actualAmountDec, now); err != nil {
			return err
		}

		if err := tx.Get(&newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", order.UID); err != nil {
			return fmt.Errorf("查询用户余额失败: %w", err)
		}

		// 7. 事务内同步写入资金明细日志（严格遵循规范字段）
		var logTitle, logContent string
		if bonusAmount > 0 {
			logTitle = "在线充值"
			logContent = fmt.Sprintf("充值 %.2f 元，赠送 %.2f 元，实到账 %.2f 元，规则：%s，余额：%s", orderMoneyFloat, bonusAmount, actualAmount, ruleDesc, newMoneyStr)
		} else {
			logTitle = "在线充值"
			logContent = fmt.Sprintf("充值 %.2f 元，余额：%s", orderMoneyFloat, newMoneyStr)
		}

		_, err = tx.Exec("INSERT INTO lc_study_logs (uid, title, content, consume_amount, remaining_amount, operation_time) VALUES (?, ?, ?, ?, ?, ?)",
			order.UID, logTitle, logContent, addMoneyStr, newMoneyStr, now)
		if err != nil {
			return fmt.Errorf("写入资金日志失败: %w", err)
		}

		return nil
	})

	if err != nil {
		if errors.Is(err, errAgentRechargeParentBalanceInsufficient) {
			sendError(w, "上级余额不足，充值暂未到账", 402)
			return
		}
		if errors.Is(err, errAgentRechargeInternal) {
			sendError(w, "处理失败，请稍后重试", 500)
			return
		}
		// 业务阻断性错误可安全抛出给前端
		if strings.Contains(err.Error(), "订单已支付") || strings.Contains(err.Error(), "订单不存在") || strings.Contains(err.Error(), "订单已处理") {
			sendClientSafeError(w, err, "操作失败", 400)
			return
		}
		// 其他内部错误不泄露
		sendError(w, "处理失败，请检查订单状态", 500)
		return
	}

	// 重新查询订单获取最终状态用于返回（使用 decimal.Decimal）
	var finalOrder struct {
		UID         int64           `db:"uid"`
		Money       decimal.Decimal `db:"money"`
		BonusAmount decimal.Decimal `db:"bonus_amount"`
	}
	_ = db.GetContext(r.Context(), &finalOrder, "SELECT uid, money, bonus_amount FROM lc_study_recharge WHERE out_trade_no = ?", outTradeNo)

	totalAmount, _ := finalOrder.Money.Add(finalOrder.BonusAmount).Float64()
	sendSuccess(w, map[string]interface{}{
		"message":      fmt.Sprintf("充值成功，已给用户 %d 到账 %.2f元", finalOrder.UID, totalAmount),
		"uid":          finalOrder.UID,
		"amount":       finalOrder.Money,
		"bonus_amount": finalOrder.BonusAmount,
	}, "充值成功")
}
