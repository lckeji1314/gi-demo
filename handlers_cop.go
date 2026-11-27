package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrNetwork 标记网络层/系统层底层报错（如DNS失败、TCP超时、数据库连不上等），不暴露给前端
var ErrNetwork = errors.New("network_error")

// copNetworkError retains the old ErrNetwork-only chain and the upstream diagnostic.
type copNetworkError struct {
	cause error
	raw   string
}

func (e *copNetworkError) Error() string { return fmt.Sprintf("%s: %s", ErrNetwork, e.cause) }
func (e *copNetworkError) Unwrap() error { return ErrNetwork }
func (e *copNetworkError) UpstreamResponseRaw() string {
	if e.raw != "" {
		return e.raw
	}
	var upstreamErr *upstreamAPIError
	if errors.As(e.cause, &upstreamErr) {
		return upstreamErr.Raw
	}
	return ""
}
func (e *copNetworkError) UpstreamDiagnosticError() error { return e.cause }

type copLocalResponseError struct {
	cause   error
	message string
}

func (e *copLocalResponseError) Error() string                  { return e.cause.Error() }
func (e *copLocalResponseError) UpstreamMessage() string        { return e.message }
func (e *copLocalResponseError) UpstreamDiagnosticError() error { return e.cause }
func sendCopUpstreamError(w http.ResponseWriter, err error, fallback string, code int) {
	var apiErr *upstreamAPIError
	if err != nil && !errors.Is(err, ErrNetwork) && !errors.As(err, &apiErr) {
		sendUpstreamError(w, &copLocalResponseError{cause: err, message: fallback}, fallback, code)
		return
	}
	sendUpstreamError(w, err, fallback, code)
}

type copActionResult struct{ Raw string }
type copResponseMessageContextKey struct{}

func captureCopResponseMessage(ctx context.Context, raw string) {
	if message, ok := ctx.Value(copResponseMessageContextKey{}).(*string); ok && *message == "" {
		*message = upstreamMessageFromRawOptional(raw)
	}
}

// ================================
// COP 打卡项目配置处理
// ================================

const copConfigUnifiedKey = "cop_config"

// CopSchoolCache COP 学校列表缓存
var CopSchoolCache = NewRedisJSONCache[string, interface{}](RedisDBMiscRuntime, "cop:school", 12*time.Hour)

// CopConfigItem COP 单个平台配置
type CopConfigItem struct {
	BasePrice    float64 `json:"basePrice"`
	Announcement string  `json:"announcement"`
}

type CopConfigUnified struct {
	Prices       map[string]float64 `json:"prices"`
	Announcement string             `json:"announcement"`
	DeleteRefund *bool              `json:"deleteRefund,omitempty"`
	UpstreamURLs []string           `json:"upstreamUrls,omitempty"`
}

// CopAdminConfigResponse COP 管理员配置响应（仅基准价格）
type CopAdminConfigResponse struct {
	Configs      map[string]CopConfigItem `json:"configs"`
	Announcement string                   `json:"announcement"`
	DeleteRefund bool                     `json:"deleteRefund"`
	UpstreamURLs []string                 `json:"upstreamUrls"`
	Version      string                   `json:"version"`
}

// CopUserConfigResponse COP 用户端配置响应（仅公告和计算后价格）
type CopUserConfigResponse struct {
	Prices       map[string]float64 `json:"prices"`
	Announcement string             `json:"announcement"`
	Version      string             `json:"version"`
}

// SaveCopConfigRequest 保存 COP 配置请求结构
type SaveCopConfigRequest struct {
	Platform     string    `json:"platform"`
	BasePrice    *float64  `json:"basePrice"`
	Announcement *string   `json:"announcement"`
	DeleteRefund *bool     `json:"deleteRefund"`
	UpstreamURLs *[]string `json:"upstreamUrls"`
}

func (cfg CopConfigUnified) deleteRefundEnabled() bool {
	return cfg.DeleteRefund == nil || *cfg.DeleteRefund
}

func loadCopUnifiedConfig(ctx context.Context) (CopConfigUnified, error) {
	_ = ctx
	raw, err := GetConfigFromDB(copConfigUnifiedKey)
	if err != nil {
		return CopConfigUnified{}, err
	}
	if raw == "" {
		return CopConfigUnified{Prices: map[string]float64{}, Announcement: ""}, nil
	}
	var cfg CopConfigUnified
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return CopConfigUnified{}, err
	}
	if cfg.Prices == nil {
		cfg.Prices = map[string]float64{}
	}
	return cfg, nil
}

func saveCopUnifiedConfig(ctx context.Context, cfg CopConfigUnified) error {
	data, err := json.MarshalToString(cfg)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		"INSERT INTO lc_study_config (config_key, config_value) VALUES (?, ?) ON DUPLICATE KEY UPDATE config_value = VALUES(config_value)",
		copConfigUnifiedKey, data)
	if err != nil {
		return err
	}
	deleteCachedConfig(copConfigUnifiedKey)
	return nil
}

// saveCopConfigHandler 保存 COP 配置（统一 key：价格 map + 全局公告）
func saveCopConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req SaveCopConfigRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}

	if req.BasePrice == nil && req.Announcement == nil && req.DeleteRefund == nil && req.UpstreamURLs == nil {
		sendError(w, "缺少配置内容", 400)
		return
	}

	unified, err := loadCopUnifiedConfig(ctx)
	if err != nil {
		sendError(w, "读取旧配置失败", 500)
		return
	}

	if req.BasePrice != nil {
		if req.Platform == "" {
			sendError(w, "平台代码不能为空", 400)
			return
		}
		if *req.BasePrice < 0 {
			sendError(w, "基准价格不能为负数", 400)
			return
		}
		unified.Prices[req.Platform] = *req.BasePrice
	}

	if req.Announcement != nil {
		unified.Announcement = *req.Announcement
	}
	if req.DeleteRefund != nil {
		value := *req.DeleteRefund
		unified.DeleteRefund = &value
	}
	if req.UpstreamURLs != nil {
		urls, parseErr := canonicalizeCopUpstreamURLs(*req.UpstreamURLs)
		if parseErr != nil {
			sendError(w, parseErr.Error(), http.StatusBadRequest)
			return
		}
		unified.UpstreamURLs = urls
	}

	if err := saveCopUnifiedConfig(ctx, unified); err != nil {
		sendError(w, "保存配置失败，请稍后重试", 500)
		return
	}

	InvalidateDictDataCache()
	sendSuccess(w, nil, "保存成功")
}

// getCopAdminConfigHandler 获取 COP 管理员端配置（仅基准价格，不计算用户等级）
func getCopAdminConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	configs := make(map[string]CopConfigItem)
	unified, err := loadCopUnifiedConfig(ctx)
	if err != nil {
		sendError(w, "读取配置出错", 500)
		return
	}
	for platform, basePrice := range unified.Prices {
		configs[platform] = CopConfigItem{BasePrice: basePrice}
	}

	response := CopAdminConfigResponse{
		Configs:      configs,
		Announcement: unified.Announcement,
		DeleteRefund: unified.deleteRefundEnabled(),
		UpstreamURLs: unified.UpstreamURLs,
		Version:      copProtocolVersion,
	}
	sendSuccess(w, response, "获取成功")
}

// ================================
// COP 打卡订单处理
// ================================

// CopOrder COP 订单结构
type CopOrder struct {
	ID            int     `json:"id" db:"id"`
	Uid           int64   `json:"uid" db:"uid"`
	Platform      string  `json:"platform" db:"platform"`
	Phone         string  `json:"phone" db:"phone"`
	Password      string  `json:"password" db:"password"`
	Code          int     `json:"code" db:"code"`
	Wxpush        *string `json:"wxpush" db:"wxpush"`
	Name          string  `json:"name" db:"name"`
	Address       string  `json:"address" db:"address"`
	UpCheckTime   string  `json:"up_check_time" db:"up_check_time"`
	DownCheckTime string  `json:"down_check_time" db:"down_check_time"`
	CheckWeek     string  `json:"check_week" db:"check_week"`
	EndTime       string  `json:"end_time" db:"end_time"`
	DayPaper      int     `json:"day_paper" db:"day_paper"`
	WeekPaper     int     `json:"week_paper" db:"week_paper"`
	MonthPaper    int     `json:"month_paper" db:"month_paper"`
	SxdkID        int     `json:"sxdk_id" db:"sxdk_id"`
	CreateTime    string  `json:"create_time" db:"create_time"`
	UpdateTime    string  `json:"update_time" db:"update_time"`
}

// getCopOrderListHandler 获取 COP 订单列表
func getCopOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	userInfo, _ := queryUserInfoByUID(uid)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	_, pageSize, offset := getPageParams(r)

	q := r.URL.Query()
	searchPhone := q.Get("phone")
	searchPassword := q.Get("password")
	searchUid := q.Get("uid")
	platform := q.Get("platform")
	idStr := q.Get("id")

	args := []interface{}{}
	whereSQL := "WHERE 1=1"

	if uid > 0 && !isAdmin {
		whereSQL += " AND uid = ?"
		args = append(args, uid)
	}

	if searchUid != "" && isAdmin {
		whereSQL += " AND uid = ?"
		args = append(args, searchUid)
	}

	if idStr != "" {
		whereSQL += " AND id = ?"
		args = append(args, idStr)
	}

	if searchPhone != "" {
		whereSQL += " AND phone LIKE ?"
		args = append(args, "%"+searchPhone+"%")
	}

	if searchPassword != "" {
		whereSQL += " AND `password` LIKE ?"
		args = append(args, "%"+searchPassword+"%")
	}

	if platform != "" {
		whereSQL += " AND platform = ?"
		args = append(args, platform)
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM lc_study_cop_order " + whereSQL
	err := db.Get(&total, countSQL, args...)
	if err != nil {
		sendError(w, "查询总数失败", 500)
		return
	}

	var list []CopOrder
	args = append(args, pageSize, offset)
	querySQL := "SELECT id, uid, platform, phone, password, code, wxpush, name, address, up_check_time, down_check_time, check_week, end_time, day_paper, week_paper, month_paper, sxdk_id, create_time, update_time FROM lc_study_cop_order " + whereSQL + " ORDER BY id DESC LIMIT ? OFFSET ?"
	err = db.Select(&list, querySQL, args...)
	if err != nil {
		sendError(w, "查询列表失败", 500)
		return
	}

	for i := range list {
		wxpush := list[i].Wxpush
		if wxpush == nil || *wxpush == "" {
			emptyStr := ""
			list[i].Wxpush = &emptyStr
			continue
		}
		wxpushVal := *wxpush
		var wxpushData map[string]interface{}
		if err := json.Unmarshal([]byte(wxpushVal), &wxpushData); err == nil {
			if v, ok := wxpushData["wxpush"]; ok {
				newVal := fmt.Sprintf("%v", v)
				list[i].Wxpush = &newVal
			}
		}
	}

	sendSuccess(w, map[string]interface{}{
		"list":  list,
		"total": total,
	}, "获取成功")
}

// ================================
// 请求体强类型 Struct 定义
// ================================

// AddCopOrderRequest 添加 COP 订单请求 (用于本地校验)
type AddCopOrderRequest struct {
	Platform      string `json:"platform" validate:"required"`
	Phone         string `json:"phone" validate:"required"`
	Password      string `json:"password" validate:"required"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	CheckTime     string `json:"check_time"`
	UpCheckTime   string `json:"up_check_time"`
	DownCheckTime string `json:"down_check_time"`
	CheckWeek     string `json:"check_week" validate:"required"`
	EndTime       string `json:"end_time" validate:"required"`
	DayPaper      int    `json:"day_paper"`
	WeekPaper     int    `json:"week_paper"`
	MonthPaper    int    `json:"month_paper"`
	RunType       int    `json:"runType"`
}

// DeleteCopOrderRequest 删除订单请求
type DeleteCopOrderRequest struct {
	ID int `json:"id" validate:"required,gt=0"`
}

// ChangeCopStatusRequest 改变订单状态请求
type ChangeCopStatusRequest struct {
	ID          int `json:"id" validate:"required,gt=0"`
	Code        int `json:"code" validate:"required"`
	HolidayType int `json:"holidayType"`
}

// NowCheckCopRequest 立即打卡请求
type NowCheckCopRequest struct {
	ID int `json:"id" validate:"required,gt=0"`
}

// BindCopWxRequest 绑微信请求
type BindCopWxRequest struct {
	ID int `json:"id" validate:"required,gt=0"`
}

// EditCopOrderRequest 编辑订单请求 (用于本地校验)
type EditCopOrderRequest struct {
	ID            int    `json:"id" validate:"required,gt=0"`
	Platform      string `json:"platform"`
	Phone         string `json:"phone"`
	Password      string `json:"password"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	CheckTime     string `json:"check_time"`
	UpCheckTime   string `json:"up_check_time"`
	DownCheckTime string `json:"down_check_time"`
	CheckWeek     string `json:"check_week"`
	EndTime       string `json:"end_time"`
	DayPaper      int    `json:"day_paper"`
	WeekPaper     int    `json:"week_paper"`
	MonthPaper    int    `json:"month_paper"`
	RunType       int    `json:"runType"`
}

// QueryCopSourceOrderRequest 查询源台订单请求
type QueryCopSourceOrderRequest struct {
	ID int `json:"id" validate:"required,gt=0"`
}

// GetCopPhoneInfoRequest 获取手机打卡信息请求
type GetCopPhoneInfoRequest struct {
	Phone    string `json:"phone" validate:"required"`
	Password string `json:"password" validate:"required"`
	Platform string `json:"platform" validate:"required"`
}

// BuPapersCopRequest 补报告请求
type BuPapersCopRequest struct {
	ID        int    `json:"id" validate:"required,gt=0"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
	LevelName string `json:"levelName"`
}

// UseCopShowDocRequest 使用 ShowDoc 微信推送请求
type UseCopShowDocRequest struct {
	ID     int    `json:"id" validate:"required,gt=0"`
	Wxpush string `json:"wxpush" validate:"required"`
}

// GetCopWxPushRequest 获取微信推送请求
type GetCopWxPushRequest struct {
	ID int `json:"id" validate:"required,gt=0"`
}

// AddCopCommentRequest 添加反馈请求
type AddCopCommentRequest struct {
	ID       int    `json:"id"`
	Question string `json:"question" validate:"required"`
}

// GetCopSchoolListRequest 获取学校列表请求
type GetCopSchoolListRequest struct {
	Type   string `json:"type"`
	Filter string `json:"filter"`
}

// ================================
// 资金计算工具函数（decimal）
// ================================

// getCopUserPriceDecimal 获取用户特定平台的单价（decimal版）
func getCopUserPriceDecimal(ctx context.Context, uid int64, platform string) (decimal.Decimal, error) {
	addprice, err := GetUserAddpriceCached(ctx, uid)
	if err != nil {
		return decimal.Zero, err
	}
	if addprice <= 0 {
		addprice = 1.0
	}

	unified, err := loadCopUnifiedConfig(ctx)
	if err != nil {
		return decimal.Zero, err
	}
	basePrice, ok := unified.Prices[platform]
	if !ok {
		basePrice = 0.0
	}

	baseDecimal := decimal.NewFromFloat(basePrice)
	addpriceDecimal := decimal.NewFromFloat(addprice)
	return baseDecimal.Mul(addpriceDecimal), nil
}

// calcCopOrderMoney 计算 COP 订单费用（decimal版）
func calcCopOrderMoney(ctx context.Context, uid int64, platform string, day int, bei decimal.Decimal) (decimal.Decimal, error) {
	price, err := getCopUserPriceDecimal(ctx, uid, platform)
	if err != nil {
		return decimal.Zero, err
	}
	dayDecimal := decimal.NewFromInt(int64(day))
	return price.Mul(dayDecimal).Mul(bei), nil
}

// ================================
// 外部 API 调用（[]byte + gjson）
// ================================

func callUpstreamRaw(ctx context.Context, endpoint string, payload map[string]interface{}) ([]byte, error) {
	raw, err := CallCopJSON(ctx, endpoint, payload, 0)
	if err != nil {
		var upstreamErr *upstreamAPIError
		if errors.As(err, &upstreamErr) {
			captureCopResponseMessage(ctx, upstreamErr.Raw)
			switch upstreamErr.Kind {
			case "network", "http", "invalid_response":
				return nil, &copNetworkError{cause: err, raw: raw}
			}
		}
		return nil, err
	}
	captureCopResponseMessage(ctx, raw)
	return []byte(raw), nil
}

func copOrderIDFromResponse(raw []byte, dataPath string) (int, error) {
	data := gjson.GetBytes(raw, dataPath)
	if !data.IsArray() {
		return 0, errors.New("上游未返回订单列表")
	}
	rows := data.Array()
	if len(rows) != 1 {
		return 0, errors.New("上游未返回唯一订单")
	}
	id := int(rows[0].Get("id").Int())
	if id <= 0 {
		return 0, errors.New("上游订单ID无效")
	}
	return id, nil
}

func copOrderIDFromAddResponse(raw []byte) (int, error) {
	selectOrder := gjson.GetBytes(raw, "selectOrderById")
	if !selectOrder.Exists() || upstreamJSONCode(selectOrder.Raw, "code") != 0 {
		return 0, errors.New("上游下单成功但预查订单失败")
	}
	return copOrderIDFromResponse(raw, "selectOrderById.data")
}

func parseCopOrderCreateTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		time.RFC3339,
		time.RFC3339Nano,
	} {
		parsed, err := time.ParseInLocation(layout, value, time.Local)
		if err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errors.New("上游订单创建时间无效")
}

func waitCopRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func recoverCopAddOrder(ctx context.Context, payload map[string]interface{}) (int, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := waitCopRetry(ctx, time.Second); err != nil {
				return 0, err
			}
		}
		raw, err := callUpstreamRaw(ctx, "selectOrderById", payload)
		if err != nil {
			logUpstreamFailure(ctx, "cop.selectOrderById.recovery", err, string(raw))
			lastErr = err
			continue
		}
		id, err := copOrderIDFromResponse(raw, "data")
		if err != nil {
			logUpstreamFailure(ctx, "cop.selectOrderById.recovery", err, string(raw))
			lastErr = err
			continue
		}
		createdAt, err := parseCopOrderCreateTime(gjson.GetBytes(raw, "data.0.createTime").String())
		if err != nil {
			logUpstreamFailure(ctx, "cop.selectOrderById.recovery", err, string(raw))
			lastErr = err
			continue
		}
		age := time.Since(createdAt)
		if age < 0 {
			age = -age
		}
		if age <= 5*time.Minute {
			return id, nil
		}
		lastErr = errors.New("回查到的订单不是本次新订单")
	}
	if lastErr == nil {
		lastErr = errors.New("回查未找到本次新订单")
	}
	return 0, lastErr
}

func copDeleteRefundEnabled(ctx context.Context) bool {
	cfg, err := loadCopUnifiedConfig(ctx)
	if err != nil {
		return true
	}
	return cfg.deleteRefundEnabled()
}

// ================================
// 打卡天数计算工具
// ================================

func timeCalcTrueday(nowSjc int64, endTime string, checkWeek string) int {
	weeks := strings.Split(checkWeek, ",")
	var checkWeekNums []int
	for _, w := range weeks {
		w = strings.TrimSpace(w)
		if w != "" {
			checkWeekNums = append(checkWeekNums, parseInt(w))
		}
	}
	if len(checkWeekNums) == 0 {
		return 0
	}
	sort.Ints(checkWeekNums)

	nowWeekDay := getDayOfWeek(nowSjc)
	endSjc := parseEndTime(endTime)
	if endSjc < nowSjc {
		return 0
	}
	weekEndSjc := getWeekEndSjc(nowSjc, nowWeekDay)

	var nowWeekLast []int
	for _, w := range checkWeekNums {
		if w >= nowWeekDay {
			nowWeekLast = append(nowWeekLast, w)
		}
	}

	endWeekDay := getDayOfWeek(endSjc)

	if endSjc <= weekEndSjc {
		var lastWeekLast []int
		for _, w := range nowWeekLast {
			if w <= endWeekDay {
				lastWeekLast = append(lastWeekLast, w)
			}
		}
		return len(lastWeekLast)
	}

	var endWeekLast []int
	for _, w := range checkWeekNums {
		if w <= endWeekDay {
			endWeekLast = append(endWeekLast, w)
		}
	}

	intSjc := endSjc - int64(endWeekDay+1)*86400 - weekEndSjc
	return len(nowWeekLast) + int(intSjc/7/86400)*len(checkWeekNums) + len(endWeekLast)
}

func parseInt(s string) int {
	var n int
	fmt.Sscanf(s, "%d", &n)
	return n
}

// 【修复时区 BUG】：强制按照本地时区解析字符串
func parseEndTime(endTime string) int64 {
	t, err := time.ParseInLocation("2006-01-02", endTime, time.Local)
	if err != nil {
		return 0
	}
	return t.Unix() + 86400 - 1
}

func getDayOfWeek(timestamp int64) int {
	t := time.Unix(timestamp, 0)
	weekday := int(t.Weekday())
	if weekday == 0 {
		return 6
	}
	return weekday - 1
}

func getWeekEndSjc(nowSjc int64, nowWeekDay int) int64 {
	daysUntilWeekend := 6 - nowWeekDay
	if daysUntilWeekend < 0 {
		daysUntilWeekend += 7
	}
	t := time.Unix(nowSjc, 0)
	weekend := time.Date(t.Year(), t.Month(), t.Day()+daysUntilWeekend, 23, 59, 59, 0, t.Location())
	return weekend.Unix()
}

// ================================
// 订单归属鉴权
// ================================

func getOrderOwnership(ctx context.Context, uid int64, orderID int) (CopOrder, error) {
	userInfo, _ := queryUserInfoByUID(uid)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	var order CopOrder
	query := "SELECT id, uid, sxdk_id, platform, phone, password, code, wxpush, check_week, end_time FROM lc_study_cop_order WHERE id = ?"
	args := []interface{}{orderID}

	if !isAdmin {
		query += " AND uid = ?"
		args = append(args, uid)
	}

	err := db.GetContext(ctx, &order, query, args...)
	if err != nil {
		return CopOrder{}, fmt.Errorf("您无此订单或订单不存在")
	}
	return order, nil
}

// ================================
// 核心业务 Handler（已修复全量数据透传）
// ================================

// addCopOrderHandler 添加 COP 订单
func addCopOrderHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	// 【修复数据丢失】：采用动态 map 接收全量 form 数据，保留所有前端隐式字段
	var raw struct {
		Form map[string]interface{} `json:"form"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	// 序列化后转为强类型 Struct 进行本地安全校验和扣费计算
	formBytes, _ := json.Marshal(raw.Form)
	var req AddCopOrderRequest
	if err := json.Unmarshal(formBytes, &req); err != nil {
		sendError(w, "参数转换失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	if req.UpCheckTime == "" {
		req.UpCheckTime = req.CheckTime
		raw.Form["up_check_time"] = req.CheckTime // 补全要透传的数据
	}

	day := timeCalcTrueday(time.Now().Unix(), req.EndTime, req.CheckWeek)
	if day <= 0 {
		sendError(w, "下单天数不符合规范", 400)
		return
	}

	bei := decimal.NewFromInt(1)
	if req.Platform == "xyb" && req.RunType == 3 {
		bei = decimal.NewFromInt(5)
	}

	consumeMoney, err := calcCopOrderMoney(ctx, uid, req.Platform, day, bei)
	if err != nil {
		sendError(w, "价格计算失败，请稍后重试", 500)
		return
	}
	if consumeMoney.IsNegative() {
		sendError(w, "价格计算错误", 400)
		return
	}

	var userMoney string
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&userMoney); err != nil {
		sendError(w, "系统内部错误，请稍后重试", 500)
		return
	}
	userMoneyDecimal, _ := decimal.NewFromString(userMoney)
	if userMoneyDecimal.LessThan(consumeMoney) {
		sendError(w, "余额不足", 400)
		return
	}

	var count int
	if err := db.Get(&count, "SELECT COUNT(*) FROM lc_study_cop_order WHERE uid = ? AND phone = ? AND platform = ?", uid, req.Phone, req.Platform); err != nil {
		sendError(w, "检查订单失败", 500)
		return
	}
	if count > 0 {
		sendError(w, "订单已存在", 400)
		return
	}

	// 【修复数据丢失】：直接将全量 Form 传递给源台，包含 lat/lng/adcode 等所有未定义的隐式字段
	upstreamPayload := raw.Form

	sfKey := fmt.Sprintf("cop_action_%d", uid)
	var newBalance decimal.Decimal
	actionResult, _, err := DoWithDebounce(sfKey, func() (interface{}, error) {
		respBody, requestErr := callUpstreamRaw(ctx, "addOrder", upstreamPayload)
		sxdkID := 0
		if requestErr == nil {
			sxdkID, requestErr = copOrderIDFromAddResponse(respBody)
		}
		if requestErr != nil {
			logUpstreamFailure(ctx, "cop.addOrder", requestErr, string(respBody))
			shouldRecover := errors.Is(requestErr, ErrNetwork) || len(respBody) > 0
			if !shouldRecover {
				return nil, requestErr
			}
			recoveredID, recoverErr := recoverCopAddOrder(ctx, upstreamPayload)
			if recoverErr != nil {
				return nil, &copNetworkError{cause: fmt.Errorf("上游下单结果不确定，原始错误：%v；回查未找到新订单：%w", requestErr, recoverErr), raw: string(respBody)}
			}
			sxdkID = recoveredID
		}

		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			moneyStr := FormatPrice(consumeMoney, ctx)
			res, err := tx.ExecContext(ctx,
				"UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				moneyStr, uid, moneyStr)
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			if affected == 0 {
				return fmt.Errorf("余额不足，无法扣款")
			}

			now := time.Now().Format("2006-01-02 15:04:05")
			wxpush := ""
			if req.Platform == "xyb" {
				wxpush = fmt.Sprintf(`{"wxpush":"","runType":%d}`, req.RunType)
			} else {
				wxpush = `{"wxpush":""}`
			}

			_, err = tx.ExecContext(ctx, `INSERT INTO lc_study_cop_order
				(uid, platform, phone, password, code, wxpush, name, address, up_check_time, down_check_time, check_week, end_time, day_paper, week_paper, month_paper, sxdk_id, create_time, fee)
				VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				uid, req.Platform, req.Phone, req.Password, wxpush, req.Name, req.Address,
				req.UpCheckTime, req.DownCheckTime, req.CheckWeek, req.EndTime,
				req.DayPaper, req.WeekPaper, req.MonthPaper, sxdkID, now, moneyStr)
			if err != nil {
				return fmt.Errorf("插入订单失败")
			}

			var latestMoney string
			if err := tx.QueryRowContext(ctx, "SELECT money FROM lc_study_user WHERE uid = ?", uid).Scan(&latestMoney); err != nil {
				return fmt.Errorf("查询余额失败")
			}
			newBalance, _ = decimal.NewFromString(latestMoney)
			return nil
		})
		return copActionResult{Raw: string(respBody)}, err
	})

	if err != nil {
		sendCopUpstreamError(w, err, "操作失败", 500)
		return
	}

	insertRequestLog(ctx, "泰山下单成功",
		fmt.Sprintf("%s %s 下单天数：%d，结束日期：%s，扣除%s元",
			req.Platform, req.Phone, day, req.EndTime, FormatPrice(consumeMoney, ctx)),
		consumeMoney.Neg(), newBalance, uid)

	sendSuccess(w, nil, preferUpstreamMessage(actionResult.(copActionResult).Raw, fmt.Sprintf("订单添加成功，扣除%s%s！", FormatPrice(consumeMoney, ctx), GetCurrencyName(ctx))))
}

// deleteCopOrderHandler 删除订单
func deleteCopOrderHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req DeleteCopOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}
	// 退款目标必须是订单归属人，而非操作人。管理员删除他人订单时，
	// uid 是管理员自己，若按 uid 退款会把钱退到管理员账户、按管理员加价算错金额。
	ownerUID := order.Uid

	respBody, err := callUpstreamRaw(ctx, "deleteOrder", map[string]interface{}{
		"id":         order.SxdkID,
		"platform":   order.Platform,
		"check_week": order.CheckWeek,
		"end_time":   order.EndTime,
		"wxpush":     order.Wxpush,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	delReturnMoney := copDeleteRefundEnabled(ctx)
	refundMsg := ",此订单已到期或无需退款"
	var refundDecimal decimal.Decimal

	if delReturnMoney {
		day := timeCalcTrueday(time.Now().Unix(), order.EndTime, order.CheckWeek)
		bei := decimal.NewFromInt(1)
		if order.Platform == "xyb" && order.Wxpush != nil {
			var wxMap map[string]interface{}
			if err := json.Unmarshal([]byte(*order.Wxpush), &wxMap); err == nil {
				if rt, ok := wxMap["runType"].(float64); ok && int(rt) == 3 {
					bei = decimal.NewFromInt(5)
				}
			}
		}

		refundDecimal, _ = calcCopOrderMoney(ctx, ownerUID, order.Platform, day, bei)

		if !refundDecimal.IsZero() && parseEndTime(order.EndTime) > time.Now().Unix() {
			refundMsg = fmt.Sprintf(",订单未到期，已退款: %s", FormatPrice(refundDecimal, ctx))
		} else {
			refundDecimal = decimal.Zero
		}
	}

	sfKey := fmt.Sprintf("cop_delete_%d_%d", ownerUID, req.ID)
	var newBalance decimal.Decimal
	_, _, err = DoWithDebounce(sfKey, func() (interface{}, error) {
		err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			if !refundDecimal.IsZero() {
				refundStr := FormatPrice(refundDecimal, ctx)
				_, err := tx.ExecContext(ctx,
					"UPDATE lc_study_user SET money = money + ? WHERE uid = ?",
					refundStr, ownerUID)
				if err != nil {
					return fmt.Errorf("退款失败")
				}
			}

			_, err := tx.ExecContext(ctx, "DELETE FROM lc_study_cop_order WHERE id = ?", req.ID)
			if err != nil {
				return fmt.Errorf("删除订单失败")
			}

			var latestMoney string
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", ownerUID).Scan(&latestMoney); err != nil {
				return fmt.Errorf("查询余额失败")
			}
			newBalance, _ = decimal.NewFromString(latestMoney)
			return nil
		})
		return newBalance, err
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	insertRequestLog(ctx, "泰山删除订单", fmt.Sprintf("订单ID: %d %s", req.ID, refundMsg), refundDecimal, newBalance, ownerUID)

	sendSuccess(w, nil, preferUpstreamMessage(string(respBody), "删除成功"+refundMsg))
}

// bindCopWxHandler 绑微信 (xybBindWx)
func bindCopWxHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req BindCopWxRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	if order.Platform != "xyb" {
		sendError(w, "该接口仅xyb可用", 400)
		return
	}

	day := 0
	if parseEndTime(order.EndTime) > time.Now().Unix() {
		day = timeCalcTrueday(time.Now().Unix(), order.EndTime, order.CheckWeek)
		if day < 0 {
			day = 0
		}
	}

	price, err := getCopUserPriceDecimal(ctx, uid, order.Platform)
	if err != nil {
		sendError(w, "获取单价失败，请稍后重试", 500)
		return
	}

	bindDecimal := price.Mul(decimal.NewFromInt(1000))
	editDecimal := price.Mul(decimal.NewFromInt(int64(day))).Mul(decimal.NewFromInt(4))
	totalDecimal := bindDecimal.Add(editDecimal)

	var userMoney string
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&userMoney); err != nil {
		sendError(w, "系统内部错误，请稍后重试", 500)
		return
	}
	userMoneyDecimal, _ := decimal.NewFromString(userMoney)
	if userMoneyDecimal.LessThan(totalDecimal) {
		sendError(w, "余额不足", 400)
		return
	}

	upstreamPayload := map[string]interface{}{
		"id":         order.SxdkID,
		"platform":   order.Platform,
		"check_week": order.CheckWeek,
		"end_time":   order.EndTime,
		"wxpush":     order.Wxpush,
		"v":          1,
	}

	sfKey := fmt.Sprintf("cop_bindwx_%d_%d", uid, req.ID)
	var newBalance decimal.Decimal
	actionResult, _, err := DoWithDebounce(sfKey, func() (interface{}, error) {
		respBody, err := callUpstreamRaw(ctx, "xybBindWx", upstreamPayload)
		if err != nil {
			return nil, err
		}

		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			totalStr := FormatPrice(totalDecimal, ctx)
			res, err := tx.ExecContext(ctx,
				"UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				totalStr, uid, totalStr)
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			if affected == 0 {
				return fmt.Errorf("余额不足，无法扣款")
			}

			var wxMap map[string]interface{}
			if order.Wxpush != nil {
				json.Unmarshal([]byte(*order.Wxpush), &wxMap)
			}
			if wxMap == nil {
				wxMap = make(map[string]interface{})
			}
			wxMap["runType"] = 3
			b, _ := json.Marshal(wxMap)
			_, err = tx.ExecContext(ctx, "UPDATE lc_study_cop_order SET wxpush = ? WHERE id = ?", string(b), req.ID)
			if err != nil {
				return fmt.Errorf("更新订单失败")
			}

			var latestMoney string
			if err := tx.QueryRowContext(ctx, "SELECT money FROM lc_study_user WHERE uid = ?", uid).Scan(&latestMoney); err != nil {
				return fmt.Errorf("查询余额失败")
			}
			newBalance, _ = decimal.NewFromString(latestMoney)
			return nil
		})
		return copActionResult{Raw: string(respBody)}, err
	})

	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	insertRequestLog(ctx, "泰山xyb绑微成功",
		fmt.Sprintf("订单ID: %d 扣除%s%s", req.ID, FormatPrice(totalDecimal, ctx), GetCurrencyName(ctx)),
		totalDecimal.Neg(), newBalance, uid)

	sendSuccess(w, nil, preferUpstreamMessage(actionResult.(copActionResult).Raw, fmt.Sprintf("扣除费用: %s", FormatPrice(totalDecimal, ctx))))
}

// nowCheckCopHandler 立即打卡
func nowCheckCopHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req NowCheckCopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	var order CopOrder
	if err := db.GetContext(ctx, &order,
		"SELECT id, sxdk_id, platform, phone FROM lc_study_cop_order WHERE uid = ? AND id = ?",
		uid, req.ID); err != nil {
		sendError(w, "立即打卡涉及扣费，站长无法操作代理订单或订单不存在", 403)
		return
	}

	priceDecimal, err := getCopUserPriceDecimal(ctx, uid, order.Platform)
	if err != nil {
		sendError(w, "获取单价失败，请稍后重试", 500)
		return
	}

	var userMoney string
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&userMoney); err != nil {
		sendError(w, "系统内部错误，请稍后重试", 500)
		return
	}
	userMoneyDecimal, _ := decimal.NewFromString(userMoney)
	if userMoneyDecimal.LessThan(priceDecimal) {
		sendError(w, "余额不足", 400)
		return
	}

	upstreamPayload := map[string]interface{}{
		"id":       order.SxdkID,
		"platform": order.Platform,
	}

	sfKey := fmt.Sprintf("cop_nowcheck_%d_%d", uid, req.ID)
	var newBalance decimal.Decimal
	actionResult, _, err := DoWithDebounce(sfKey, func() (interface{}, error) {
		respBody, err := callUpstreamRaw(ctx, "nowCheck", upstreamPayload)
		if err != nil {
			return nil, err
		}

		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			priceStr := FormatPrice(priceDecimal, ctx)
			res, err := tx.ExecContext(ctx,
				"UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				priceStr, uid, priceStr)
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			affected, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			if affected == 0 {
				return fmt.Errorf("余额不足，无法扣款")
			}

			var latestMoney string
			if err := tx.QueryRowContext(ctx, "SELECT money FROM lc_study_user WHERE uid = ?", uid).Scan(&latestMoney); err != nil {
				return fmt.Errorf("查询余额失败")
			}
			newBalance, _ = decimal.NewFromString(latestMoney)
			return nil
		})
		return copActionResult{Raw: string(respBody)}, err
	})

	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	priceF, _ := priceDecimal.Float64()
	insertRequestLog(ctx, "泰山立即打卡",
		fmt.Sprintf("平台：%s，账号：%s，扣除%.2f元", order.Platform, order.Phone, priceF),
		priceDecimal.Neg(), newBalance, uid)

	sendSuccess(w, nil, preferUpstreamMessage(actionResult.(copActionResult).Raw, "打卡成功"))
}

// editCopOrderHandler 编辑订单
func editCopOrderHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	// 【修复数据丢失】：采用动态 map 接收全量 form 数据
	var raw struct {
		Form map[string]interface{} `json:"form"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	// 序列化后转为强类型 Struct 进行本地业务处理
	formBytes, _ := json.Marshal(raw.Form)
	var req EditCopOrderRequest
	if err := json.Unmarshal(formBytes, &req); err != nil {
		sendError(w, "参数转换失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	checkWeek := req.CheckWeek
	if checkWeek == "" {
		checkWeek = order.CheckWeek
	}
	endTime := req.EndTime
	if endTime == "" {
		endTime = order.EndTime
	}

	nowUnix := time.Now().Unix()
	oldEndSjc := parseEndTime(order.EndTime)
	newEndSjc := parseEndTime(endTime)

	day := 0
	if nowUnix >= oldEndSjc && nowUnix < newEndSjc {
		day = timeCalcTrueday(nowUnix, endTime, checkWeek)
	} else {
		if newEndSjc <= oldEndSjc && order.CheckWeek == checkWeek {
			day = 0
		} else {
			oldDay := timeCalcTrueday(nowUnix, order.EndTime, order.CheckWeek)
			newDay := timeCalcTrueday(nowUnix, endTime, checkWeek)
			day = newDay - oldDay
			if day < 0 {
				day = 0
			}
		}
	}

	bei := decimal.NewFromInt(1)
	runType := req.RunType
	if req.Platform == "xyb" && runType == 3 {
		bei = decimal.NewFromInt(5)
	}

	consumeDecimal, err := calcCopOrderMoney(ctx, uid, req.Platform, day, bei)
	if err != nil {
		sendError(w, "价格计算失败，请稍后重试", 500)
		return
	}

	var userMoney string
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&userMoney); err != nil {
		sendError(w, "系统内部错误，请稍后重试", 500)
		return
	}
	userMoneyDecimal, _ := decimal.NewFromString(userMoney)
	if userMoneyDecimal.LessThan(consumeDecimal) {
		sendError(w, "余额不足", 400)
		return
	}

	// 【修复数据丢失】：全量转发隐式字段
	upstreamPayload := raw.Form
	upstreamPayload["id"] = order.SxdkID // 确保传递的是源台的 ID
	if req.UpCheckTime == "" && req.CheckTime != "" {
		upstreamPayload["up_check_time"] = req.CheckTime
	}

	sfKey := fmt.Sprintf("cop_edit_%d_%d", uid, req.ID)
	var newBalance decimal.Decimal
	actionResult, _, err := DoWithDebounce(sfKey, func() (interface{}, error) {
		respBody, err := callUpstreamRaw(ctx, "editOrder", upstreamPayload)
		if err != nil {
			return nil, err
		}

		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			upCheckTime := req.UpCheckTime
			if upCheckTime == "" {
				upCheckTime = req.CheckTime
			}

			wxpushStr := ""
			if order.Wxpush != nil {
				wxpushStr = *order.Wxpush
			}
			if req.Platform == "xyb" {
				var wxMap map[string]interface{}
				json.Unmarshal([]byte(wxpushStr), &wxMap)
				if wxMap == nil {
					wxMap = make(map[string]interface{})
				}
				wxMap["runType"] = runType
				b, _ := json.Marshal(wxMap)
				wxpushStr = string(b)
			}

			_, err = tx.ExecContext(ctx, `UPDATE lc_study_cop_order SET
				password=?, name=?, address=?, up_check_time=?, down_check_time=?, check_week=?, end_time=?,
				wxpush=?, day_paper=?, week_paper=?, month_paper=?, update_time=? WHERE id=?`,
				req.Password, req.Name, req.Address, upCheckTime, req.DownCheckTime,
				checkWeek, endTime, wxpushStr, req.DayPaper, req.WeekPaper, req.MonthPaper,
				time.Now().Format("2006-01-02 15:04:05"), req.ID)
			if err != nil {
				return fmt.Errorf("更新订单失败")
			}

			if !consumeDecimal.IsZero() {
				consumeStr := FormatPrice(consumeDecimal, ctx)
				res, err := tx.ExecContext(ctx,
					"UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
					consumeStr, uid, consumeStr)
				if err != nil {
					return fmt.Errorf("扣除余额失败")
				}
				affected, err := res.RowsAffected()
				if err != nil {
					return fmt.Errorf("扣除余额失败")
				}
				if affected == 0 {
					return fmt.Errorf("余额不足，无法扣款")
				}
			}

			var latestMoney string
			if err := tx.QueryRowContext(ctx, "SELECT money FROM lc_study_user WHERE uid = ?", uid).Scan(&latestMoney); err != nil {
				return fmt.Errorf("查询余额失败")
			}
			newBalance, _ = decimal.NewFromString(latestMoney)
			return nil
		})
		return copActionResult{Raw: string(respBody)}, err
	})

	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	if !consumeDecimal.IsZero() {
		consumeF, _ := consumeDecimal.Float64()
		insertRequestLog(ctx, "泰山编辑订单",
			fmt.Sprintf("%s %s 增加天数：%d，扣除%.2f元",
				req.Platform, req.Phone, day, consumeF),
			consumeDecimal.Neg(), newBalance, uid)
	}

	sendSuccess(w, nil, preferUpstreamMessage(actionResult.(copActionResult).Raw, fmt.Sprintf("订单修改成功, 扣费: %s", FormatPrice(consumeDecimal, ctx))))
}

// changeCopStatusHandler 改变订单状态 (启动/暂停/节假日)
func changeCopStatusHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req ChangeCopStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	endpoint := "setCheckCode"
	if req.HolidayType > 0 {
		endpoint = "setHolidayCode"
	}

	respBody, err := callUpstreamRaw(ctx, endpoint, map[string]interface{}{
		"id":       order.SxdkID,
		"platform": order.Platform,
		"code":     req.Code,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	if endpoint == "setCheckCode" {
		if _, err := db.ExecContext(ctx, "UPDATE lc_study_cop_order SET code=? WHERE id=?", req.Code, req.ID); err != nil {
			sendError(w, "本地状态更新失败，请稍后重试", 500)
			return
		}
	}
	sendSuccess(w, nil, preferUpstreamMessage(string(respBody), "状态更新成功"))
}

// ================================
// 查询类 Handler
// ================================

// getCopPhoneInfoHandler 获取手机打卡信息
func getCopPhoneInfoHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var payload map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	reqBytes, _ := json.Marshal(payload)
	var req GetCopPhoneInfoRequest
	if err := json.Unmarshal(reqBytes, &req); err != nil {
		sendError(w, "参数转换失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "searchPhoneInfo", payload)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	if dataStr == "" || dataStr == "null" {
		dataStr = "[]"
	}
	var data interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		data = nil
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// getCopUserConfigHandler 获取 COP 用户端配置
func getCopUserConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	addprice, err := GetUserAddpriceCached(ctx, uid)
	if err != nil {
		addprice = 1.0
	}
	if addprice <= 0 {
		addprice = 1.0
	}

	prices := make(map[string]float64)
	unified, err := loadCopUnifiedConfig(ctx)
	if err != nil {
		sendError(w, "读取配置出错", 500)
		return
	}
	for platform, basePrice := range unified.Prices {
		prices[platform] = basePrice * addprice
	}

	response := CopUserConfigResponse{
		Prices:       prices,
		Announcement: unified.Announcement,
		Version:      copProtocolVersion,
	}
	sendSuccess(w, response, "获取成功")
}

// getCopSchoolListHandler 获取学校列表
func getCopSchoolListHandler(w http.ResponseWriter, r *http.Request) {
	message := ""
	ctx := context.WithValue(r.Context(), copResponseMessageContextKey{}, &message)

	var req GetCopSchoolListRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数解析失败", 400)
		return
	}

	platform := strings.ToLower(req.Type)

	var data interface{}
	var err error

	switch platform {
	case "xxy":
		data, err = getXXYSchoolList(ctx)
	case "xxt":
		data, err = getXXTSchoolList(ctx, req.Filter)
	case "hzj":
		data, err = getHZJSchoolList(ctx)
	default:
		data, err = getXXYSchoolList(ctx)
	}

	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	if message == "" {
		message = "获取成功"
	}
	sendSuccess(w, data, message)
}

func getXXYSchoolList(ctx context.Context) ([]interface{}, error) {
	cacheKey := "xxy_school_list"

	if item := CopSchoolCache.Get(cacheKey); item != nil {
		return item.Value().([]interface{}), nil
	}

	type apiResult struct {
		body []byte
		err  error
		url  string
	}
	resultChan := make(chan apiResult, 2)

	fetchAPI := func(urlName, reqURL string) {
		res := apiResult{url: urlName}
		defer func() { resultChan <- res }()

		respBody, err := CallExternalAPIRaw(ctx, "GET", reqURL,
			map[string]string{
				"User-Agent":    "MyCustomUserAgent/1.0",
				"Authorization": "Bearer YOUR_TOKEN",
			}, nil)
		if err != nil {
			logUpstreamFailure(ctx, "cop.school."+urlName, err, string(respBody))
			res.err = ErrNetwork
			return
		}
		res.body = respBody
	}

	go fetchAPI("xixunyun", "https://api.xixunyun.com/login/schoolmap?from=app")
	go fetchAPI("nxeduyun", "http://sxapi.nxeduyun.com/login/schoolmap?from=app")

	var respBody1, respBody2 []byte
	for i := 0; i < 2; i++ {
		result := <-resultChan
		if result.err != nil {
			continue
		}
		if result.url == "xixunyun" {
			respBody1 = result.body
		} else {
			respBody2 = result.body
		}
	}
	close(resultChan)

	data1, valid1 := copSchoolGroupsFromJSON(string(respBody1))
	data2, valid2 := copSchoolGroupsFromJSON(string(respBody2))
	if len(respBody1) > 0 && !valid1 {
		logUpstreamFailure(ctx, "cop.school.xixunyun", fmt.Errorf("学校列表响应结构无效"), string(respBody1))
	}
	if len(respBody2) > 0 && !valid2 {
		logUpstreamFailure(ctx, "cop.school.nxeduyun", fmt.Errorf("学校列表响应结构无效"), string(respBody2))
	}
	if !valid1 && !valid2 {
		return getXXYSchoolListFromHuoyuan(ctx)
	}

	finalData := make([]interface{}, 0, len(data1)+len(data2))
	if valid1 {
		finalData = append(finalData, data1...)
	}

	if valid2 {
		for _, group := range data2 {
			if groupMap, ok := group.(map[string]interface{}); ok {
				if schools, ok := groupMap["schools"].([]interface{}); ok {
					for _, school := range schools {
						if schoolMap, ok := school.(map[string]interface{}); ok {
							if existing, exists := schoolMap["differ_api"]; !exists || strings.TrimSpace(fmt.Sprint(existing)) == "" {
								schoolMap["differ_api"] = "http://sxapi.nxeduyun.com/"
							}
						}
					}
				}
			}
			finalData = append(finalData, group)
		}
	}
	if len(finalData) == 0 {
		return getXXYSchoolListFromHuoyuan(ctx)
	}

	if valid1 {
		captureCopResponseMessage(ctx, string(respBody1))
	}
	if valid2 {
		captureCopResponseMessage(ctx, string(respBody2))
	}
	CopSchoolCache.Set(cacheKey, finalData, 12*time.Hour)
	return finalData, nil
}

func copSchoolGroupsFromJSON(raw string) ([]interface{}, bool) {
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, false
	}
	switch value := decoded.(type) {
	case []interface{}:
		return value, true
	case map[string]interface{}:
		groups, ok := value["data"].([]interface{})
		return groups, ok
	default:
		return nil, false
	}
}

func getXXYSchoolListFromHuoyuan(ctx context.Context) ([]interface{}, error) {
	raw, err := CallCopSchoolJSON(ctx, "xxyGetSchoolList", nil, 0, 200, 20000)
	if err != nil {
		return nil, &copNetworkError{cause: err, raw: raw}
	}
	captureCopResponseMessage(ctx, raw)
	data, err := copSchoolListFromJSON(raw)
	if err != nil {
		return nil, err
	}

	CopSchoolCache.Set("xxy_school_list", data, 12*time.Hour)
	return data, nil
}

func getXXTSchoolList(ctx context.Context, filter string) ([]interface{}, error) {
	raw, err := CallCopSchoolJSON(ctx, "xxtGetSchoolList", map[string]interface{}{"filter": filter}, 0, 200, 20000)
	if err != nil {
		return nil, &copNetworkError{cause: err, raw: raw}
	}
	captureCopResponseMessage(ctx, raw)
	data, err := copSchoolListFromJSON(raw)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func copSchoolListFromJSON(raw string) ([]interface{}, error) {
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, errors.New("学校列表响应解析失败")
	}
	var value interface{}
	switch response := decoded.(type) {
	case []interface{}:
		value = response
	case map[string]interface{}:
		value = response["data"]
	default:
		return nil, errors.New("学校列表响应结构无效")
	}
	if value == nil {
		return []interface{}{}, nil
	}
	data, ok := value.([]interface{})
	if !ok {
		return nil, errors.New("学校列表 data 不是数组")
	}
	return data, nil
}

func getHZJSchoolList(ctx context.Context) (map[string]interface{}, error) {
	cacheKey := "hzj_school_list"

	if item := CopSchoolCache.Get(cacheKey); item != nil {
		return item.Value().(map[string]interface{}), nil
	}

	respBody, err := CallExternalAPIRaw(ctx, "POST", "https://hzj.gzdekan.com/api/getSchoolListWeb?authorization=",
		map[string]string{
			"Content-Type": "application/json",
			"User-Agent":   "MyCustomUserAgent/1.0",
		}, bytes.NewReader(nil))
	if err != nil {
		return nil, &copNetworkError{cause: err, raw: string(respBody)}
	}

	bodyStr := string(respBody)
	res := gjson.Get(bodyStr, "res").String()
	if res != "success" {
		msg := upstreamMessageFromRawOptional(bodyStr)
		if msg == "" {
			msg = "HZJ API 返回错误"
		}
		return nil, &upstreamAPIError{Kind: "business", HTTPStatus: 500, Message: upstreamMessageFromRaw(bodyStr, msg), Raw: bodyStr}
	}

	dataStr := gjson.Get(bodyStr, "data").Raw
	var data map[string]interface{}
	if dataStr != "" && dataStr != "null" {
		json.Unmarshal([]byte(dataStr), &data)
	}
	if data == nil {
		data = map[string]interface{}{}
	}

	captureCopResponseMessage(ctx, string(respBody))
	CopSchoolCache.Set(cacheKey, data, 5*time.Minute)
	return data, nil
}

// getCopNoticeHandler 获取 COP 公告通知
func getCopNoticeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	cacheKey := "cop_notice"

	if item := CopSchoolCache.Get(cacheKey); item != nil {
		sendSuccess(w, item.Value().([]interface{}), "获取成功")
		return
	}

	respBody, err := callUpstreamRaw(ctx, "getNotice", nil)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	apiCode := upstreamJSONCode(string(respBody), "code")
	if apiCode == 0 {
		dataStr := gjson.Get(string(respBody), "data").Raw
		var apiData []interface{}
		if dataStr != "" && dataStr != "null" {
			json.Unmarshal([]byte(dataStr), &apiData)
		}
		if apiData == nil {
			apiData = []interface{}{}
		}
		CopSchoolCache.Set(cacheKey, apiData, 3*time.Minute)
		sendSuccess(w, apiData, preferUpstreamMessage(string(respBody), "获取成功"))
	} else {
		msg := upstreamMessageFromRawOptional(string(respBody))
		sendError(w, upstreamMessageFromRaw(string(respBody), msg), 400)
	}
}

// copSyncResult yunOrder 拉取并回写本地订单的结果
type copSyncResult struct {
	Message     string
	Data        []interface{}
	Count       int
	UpdateCount int
	FixCount    int
}

// syncCopOrdersFromUpstream 拉取源台 yunOrder 订单列表并回写本地订单，
// 供前端「拉取进度」接口与定时任务共用。
func syncCopOrdersFromUpstream(ctx context.Context) (copSyncResult, error) {
	respBody, err := callUpstreamRaw(ctx, "yunOrder", nil)
	if err != nil {
		return copSyncResult{}, err
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var apiData []interface{}
	if dataStr != "" && dataStr != "null" {
		json.Unmarshal([]byte(dataStr), &apiData)
	}
	if apiData == nil {
		apiData = []interface{}{}
	}

	fixOrderNum := 0
	updateOrderNum := 0

	for _, item := range apiData {
		row, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		remoteID := int64(0)
		if id, ok := row["id"].(float64); ok {
			remoteID = int64(id)
		}
		platform := CleanStr(row["platform"])
		phone := CleanStr(row["phone"])
		password := CleanStr(row["password"])
		code := 0
		if c, ok := row["code"].(float64); ok {
			code = int(c)
		}

		wxpush := ""
		if w, ok := row["wxpush"]; ok && w != nil {
			switch v := w.(type) {
			case string:
				wxpush = CleanStr(v)
			case nil:
				wxpush = ""
			default:
				wxpush = CleanStr(fmt.Sprintf("%v", v))
			}
		}
		if wxpush != "" && strings.HasPrefix(wxpush, "{") {
			var wxpushMap map[string]interface{}
			if err := json.Unmarshal([]byte(wxpush), &wxpushMap); err == nil {
				if val, ok := wxpushMap["wxpush"]; ok && val == nil {
					wxpushMap["wxpush"] = ""
					if newBytes, err := json.Marshal(wxpushMap); err == nil {
						wxpush = string(newBytes)
					}
				}
			}
		}

		endTime := ""
		if e, ok := row["end_time"]; ok && e != nil {
			switch v := e.(type) {
			case string:
				endTime = CleanStr(v)
			case nil:
				endTime = ""
			default:
				endTime = CleanStr(fmt.Sprintf("%v", v))
			}
		}

		now := time.Now().Format("2006-01-02 15:04:05")

		if remoteID > 0 && platform != "" {
			result, err := db.Exec("UPDATE lc_study_cop_order SET code=?, wxpush=IFNULL(NULLIF(?, ''), wxpush), update_time=? WHERE sxdk_id=? AND platform=?",
				code, wxpush, now, remoteID, platform)
			if err == nil {
				rowsAffected, _ := result.RowsAffected()
				if rowsAffected > 0 {
					updateOrderNum++
					continue
				}
			}
		}

		if phone != "" && password != "" && platform != "" {
			result, err := db.Exec("UPDATE lc_study_cop_order SET sxdk_id=?, code=?, wxpush=IFNULL(NULLIF(?, ''), wxpush), end_time=IFNULL(NULLIF(?, ''), end_time), update_time=? WHERE phone=? AND password=? AND platform=? AND sxdk_id=0",
				remoteID, code, wxpush, endTime, now, phone, password, platform)
			if err == nil {
				rowsAffected, _ := result.RowsAffected()
				if rowsAffected > 0 {
					fixOrderNum++
				}
			}
		}
	}

	return copSyncResult{
		Message:     upstreamMessageFromRawOptional(string(respBody)),
		Data:        apiData,
		Count:       len(apiData),
		UpdateCount: updateOrderNum,
		FixCount:    fixOrderNum,
	}, nil
}

// updateCopOrderHandler 拉取远程订单并更新本地订单
func updateCopOrderHandler(w http.ResponseWriter, r *http.Request) {
	result, err := syncCopOrdersFromUpstream(r.Context())
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	msg := fmt.Sprintf("拉取完成！同步：'%d'条成功，修复订单：'%d'条", result.Count, result.FixCount)
	if result.Message != "" {
		msg = result.Message
	}
	sendSuccess(w, map[string]interface{}{
		"count":       result.Count,
		"fixOrderNum": result.FixCount,
		"data":        result.Data,
	}, msg)
}

// queryCopSourceOrderHandler 查询源台订单信息
func queryCopSourceOrderHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var raw struct {
		Form map[string]interface{} `json:"form"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	// 2. 将数据序列化到强类型 Struct 中，仅仅为了在本地做安全校验和鉴权
	formBytes, _ := json.Marshal(raw.Form)
	var req QueryCopSourceOrderRequest
	if err := json.Unmarshal(formBytes, &req); err != nil {
		sendError(w, "参数转换失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	if order.SxdkID <= 0 {
		sendError(w, "源台订单ID未同步，请先同步订单", 400)
		return
	}

	upstreamPayload := make(map[string]interface{}, len(raw.Form)+2)
	for k, v := range raw.Form {
		upstreamPayload[k] = v
	}
	upstreamPayload["id"] = order.SxdkID
	upstreamPayload["platform"] = order.Platform

	respBody, err := callUpstreamRaw(ctx, "selectOrderById", upstreamPayload)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var dataArr []interface{}
	if dataStr != "" && dataStr != "null" {
		json.Unmarshal([]byte(dataStr), &dataArr)
	}
	if len(dataArr) != 1 {
		sendError(w, "订单不存在或源台数据异常，请联系管理员", 400)
		return
	}

	if data, ok := dataArr[0].(map[string]interface{}); ok {
		if sourceID, exists := data["id"]; exists {
			data["sxdk_id"] = sourceID
		}
		data["id"] = order.ID
		data["platform"] = order.Platform
		sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
		return
	}

	sendSuccess(w, dataArr[0], preferUpstreamMessage(string(respBody), "获取成功"))
}

// getCopLogHandler 获取打卡日志
func getCopLogHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	orderID := parseInt(r.URL.Query().Get("id"))
	order, err := getOrderOwnership(ctx, uid, orderID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "getLog", map[string]interface{}{
		"phone":    order.Phone,
		"platform": order.Platform,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var data interface{}
	if dataStr != "" && dataStr != "null" {
		_ = json.Unmarshal([]byte(dataStr), &data)
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// searchCopPoiHandler 搜索打卡地址 (xxy)
func searchCopPoiHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 【修复数据丢失】：使用动态 map 接收全量查询条件，完整透传给搜索 API
	var raw struct {
		Form map[string]interface{} `json:"form"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "xxyAddressSearchPoi", raw.Form)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var data interface{}
	if dataStr != "" && dataStr != "null" {
		_ = json.Unmarshal([]byte(dataStr), &data)
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// buPapersCopHandler 补报告
func buPapersCopHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req BuPapersCopRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "buPapers", map[string]interface{}{
		"id":        order.SxdkID,
		"platform":  order.Platform,
		"startTime": req.StartTime,
		"endTime":   req.EndTime,
		"type":      req.LevelName,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}
	sendSuccess(w, nil, preferUpstreamMessage(string(respBody), "补报告下单成功"))
}

// getCopAsyncTaskHandler 获取补报告进度
func getCopAsyncTaskHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	orderID := parseInt(r.URL.Query().Get("id"))
	order, err := getOrderOwnership(ctx, uid, orderID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "getAsyncTask", map[string]interface{}{
		"phone":    order.Phone,
		"platform": order.Platform,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var data interface{}
	if dataStr != "" && dataStr != "null" {
		_ = json.Unmarshal([]byte(dataStr), &data)
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// getCopWxPushHandler 获取微信推送二维码等
func getCopWxPushHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req GetCopWxPushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	respBody, err := callUpstreamRaw(ctx, "getWxPush", map[string]interface{}{
		"phone":    order.Phone,
		"platform": order.Platform,
	})
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var data interface{}
	if dataStr != "" && dataStr != "null" {
		_ = json.Unmarshal([]byte(dataStr), &data)
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// useCopShowDocHandler 使用 ShowDoc 微信推送
func useCopShowDocHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	// 【修复数据丢失】：兼容前端传过来的 form 全量结构
	var raw struct {
		Form map[string]interface{} `json:"form"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	formBytes, _ := json.Marshal(raw.Form)
	var req UseCopShowDocRequest
	if err := json.Unmarshal(formBytes, &req); err != nil {
		sendError(w, "参数转换失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	matched, _ := regexp.MatchString(`^https:\/\/push\.showdoc\.com\.cn\/server\/api\/push\/.+$`, req.Wxpush)
	if !matched {
		sendError(w, "推送地址不合规", 400)
		return
	}

	order, err := getOrderOwnership(ctx, uid, req.ID)
	if err != nil {
		sendError(w, "您无此订单或订单不存在", 403)
		return
	}

	upstreamPayload := raw.Form
	upstreamPayload["id"] = order.SxdkID
	upstreamPayload["platform"] = order.Platform
	upstreamPayload["wxpushUid"] = req.Wxpush

	respBody, err := callUpstreamRaw(ctx, "wxpush", upstreamPayload)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	var wxMap map[string]interface{}
	if order.Wxpush != nil {
		json.Unmarshal([]byte(*order.Wxpush), &wxMap)
	}
	if wxMap == nil {
		wxMap = make(map[string]interface{})
	}
	wxMap["wxpush"] = req.Wxpush
	b, _ := json.Marshal(wxMap)
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_cop_order SET wxpush = ? WHERE id = ?", string(b), req.ID); err != nil {
		sendError(w, "设置成功但本地更新失败，请稍后重试", 500)
		return
	}

	sendSuccess(w, nil, preferUpstreamMessage(string(respBody), "设置成功"))
}

// getCopCommentListHandler 获取反馈列表
func getCopCommentListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	idStr := r.URL.Query().Get("id")
	payload := map[string]interface{}{"uid": uid}

	if idStr != "" && idStr != "0" {
		orderID := parseInt(idStr)
		order, err := getOrderOwnership(ctx, uid, orderID)
		if err == nil {
			payload["id"] = order.SxdkID
			payload["platform"] = order.Platform
		}
	}

	respBody, err := callUpstreamRaw(ctx, "getCommentList", payload)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}

	dataStr := gjson.Get(string(respBody), "data").Raw
	var data []map[string]interface{}
	if dataStr != "" && dataStr != "null" {
		_ = json.Unmarshal([]byte(dataStr), &data)
	}
	for i := range data {
		delete(data[i], "admin")
	}
	sendSuccess(w, data, preferUpstreamMessage(string(respBody), "获取成功"))
}

// addCopCommentHandler 添加反馈
func addCopCommentHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var raw struct {
		Form AddCopCommentRequest `json:"form" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	req := raw.Form
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}
	payload := map[string]interface{}{
		"uid":      uid,
		"question": req.Question,
	}

	if req.ID > 0 {
		order, err := getOrderOwnership(ctx, uid, req.ID)
		if err == nil {
			payload["id"] = order.SxdkID
			payload["platform"] = order.Platform
		}
	}

	respBody, err := callUpstreamRaw(ctx, "addComment", payload)
	if err != nil {
		if errors.Is(err, ErrNetwork) {
			sendCopUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		} else {
			sendCopUpstreamError(w, err, "操作失败", 500)
		}
		return
	}
	sendSuccess(w, nil, preferUpstreamMessage(string(respBody), "反馈成功"))
}

// BatchCopOperationRequest 批量操作订单请求
type BatchCopOperationRequest struct {
	IDs        []int  `json:"ids" validate:"required,min=1"`
	ActionType string `json:"action_type" validate:"required"`
}

// batchCopOperationHandler 批量操作订单 (启动/暂停/节假日/删除)
func batchCopOperationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	var req BatchCopOperationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "请求参数校验失败", 400)
		return
	}
	if len(req.IDs) == 0 {
		sendError(w, "请至少选择一个订单进行操作", 400)
		return
	}

	var successCount int32
	var failCount int32
	var wg sync.WaitGroup
	messages := make([]string, len(req.IDs))

	maxConcurrency := 10
	sem := make(chan struct{}, maxConcurrency)

	for index, id := range req.IDs {
		wg.Add(1)
		go func(index, orderID int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			actionCtx := context.WithValue(ctx, copResponseMessageContextKey{}, &messages[index])
			err := processSingleCopBatchAction(actionCtx, uid, orderID, req.ActionType)
			if err != nil {
				logUpstreamFailure(ctx, "cop.batch."+req.ActionType, err, "")
				atomic.AddInt32(&failCount, 1)
			} else {
				atomic.AddInt32(&successCount, 1)
			}
		}(index, id)
	}

	wg.Wait()

	msg := fmt.Sprintf("批量执行完毕！成功: %d 个，失败: %d 个", successCount, failCount)
	apiMessages := make([]string, 0, len(messages))
	seen := make(map[string]bool)
	for _, message := range messages {
		if message != "" && !seen[message] {
			apiMessages = append(apiMessages, message)
			seen[message] = true
		}
	}
	if len(apiMessages) > 0 {
		msg = strings.Join(apiMessages, "；")
	}
	sendSuccess(w, nil, msg)
}

func processSingleCopBatchAction(ctx context.Context, uid int64, orderID int, actionType string) error {
	order, err := getOrderOwnership(ctx, uid, orderID)
	if err != nil {
		return err
	}

	switch actionType {
	case "batchOpenOrder":
		return execBatchStatusChange(ctx, order, 1, false)
	case "batchCloseOrder":
		return execBatchStatusChange(ctx, order, 0, false)
	case "batchOpenHoliday":
		return execBatchStatusChange(ctx, order, 1, true)
	case "batchCloseHoliday":
		return execBatchStatusChange(ctx, order, 0, true)
	case "batchDelOrder":
		return execBatchDelete(ctx, order)
	default:
		return errors.New("不支持的批量操作类型")
	}
}

func execBatchStatusChange(ctx context.Context, order CopOrder, code int, isHoliday bool) error {
	endpoint := "setCheckCode"
	if isHoliday {
		endpoint = "setHolidayCode"
	}

	_, err := callUpstreamRaw(ctx, endpoint, map[string]interface{}{
		"id":       order.SxdkID,
		"platform": order.Platform,
		"code":     code,
	})
	if err != nil {
		return err
	}

	if endpoint == "setCheckCode" {
		if _, err := db.ExecContext(ctx, "UPDATE lc_study_cop_order SET code=? WHERE id=?", code, order.ID); err != nil {
			return errors.New("本地状态同步失败")
		}
	}
	return nil
}

func execBatchDelete(ctx context.Context, order CopOrder) error {
	// 退款目标 = 订单归属人（order.Uid），而非操作人。管理员批量删除他人订单时，
	// 若按操作人退款会把钱退到管理员账户、并按管理员加价算错金额。
	ownerUID := order.Uid
	_, err := callUpstreamRaw(ctx, "deleteOrder", map[string]interface{}{
		"id":         order.SxdkID,
		"platform":   order.Platform,
		"check_week": order.CheckWeek,
		"end_time":   order.EndTime,
		"wxpush":     order.Wxpush,
	})
	if err != nil {
		return err
	}

	var refundDecimal decimal.Decimal
	if copDeleteRefundEnabled(ctx) {
		day := timeCalcTrueday(time.Now().Unix(), order.EndTime, order.CheckWeek)
		bei := decimal.NewFromInt(1)

		if order.Platform == "xyb" && order.Wxpush != nil {
			var wxMap map[string]interface{}
			if err := json.Unmarshal([]byte(*order.Wxpush), &wxMap); err == nil {
				if rt, ok := wxMap["runType"].(float64); ok && int(rt) == 3 {
					bei = decimal.NewFromInt(5)
				}
			}
		}

		refundDecimal, _ = calcCopOrderMoney(ctx, ownerUID, order.Platform, day, bei)

		if parseEndTime(order.EndTime) <= time.Now().Unix() {
			refundDecimal = decimal.Zero
		}
	}

	var newBalance float64
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if !refundDecimal.IsZero() {
			refundStr := FormatPrice(refundDecimal, ctx)
			_, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", refundStr, ownerUID)
			if err != nil {
				return errors.New("退款失败")
			}
		}

		_, err := tx.ExecContext(ctx, "DELETE FROM lc_study_cop_order WHERE id = ?", order.ID)
		if err != nil {
			return errors.New("删除本地订单记录失败")
		}

		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", ownerUID).Scan(&newBalance); err != nil {
			return errors.New("查询最新余额失败")
		}

		return nil
	})

	if err != nil {
		return err
	}

	refundF, _ := refundDecimal.Float64()
	logContent := fmt.Sprintf("订单ID: %d, 已执行批量删除处理", order.ID)
	if !refundDecimal.IsZero() {
		logContent += fmt.Sprintf(", 订单未到期，已退款: %.2f", refundF)
	} else {
		logContent += ", 订单已到期或无需退款"
	}

	insertRequestLog(ctx, "泰山批量删除订单", logContent, refundDecimal, decimal.NewFromFloat(newBalance), ownerUID)

	return nil
}
