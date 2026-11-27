package main

import (
	"context"
	json "github.com/json-iterator/go"
	"golang.org/x/sync/singleflight"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// 全局防抖组
var whaleSfg singleflight.Group

// ================================
// 通用请求结构体与平台配置映射
// ================================
// callBdlpAPI 调用 bdlp 上游接口（GET，携带 X-WTK 认证头，query 参数拼接在 URL）
// token: 货源 pass；query: URL路径 + 查询参数
func callBdlpAPI(ctx context.Context, token, query string, useXWTK bool) ([]byte, error) {
	return callWhaleUpstreamAPI(ctx, http.MethodGet, token, query, nil, useXWTK)
}

func callBdlpAPIPost(ctx context.Context, token, query string, body io.Reader, useXWTK bool) ([]byte, error) {
	return callWhaleUpstreamAPI(ctx, http.MethodPost, token, query, body, useXWTK)
}

// ================================
// 鲸鱼运动统一订单 Handler（四合一）
// ================================

// WhaleItem 鲸鱼系列配置项
type whaleItemDB struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Code          string                 `json:"code"`
	BasePrice     string                 `json:"price"`
	CalcType      string                 `json:"calcType"`
	NeedPassword  bool                   `json:"needPassword"`
	Announcement  string                 `json:"announcement"`
	Enabled       bool                   `json:"enabled"`
	EnabledSource bool                   `json:"enabledSource"`
	SourceID      string                 `json:"sourceId"`
	BanVal        bool                   `json:"banVal"`
	Other         map[string]interface{} `json:"other"`
}

func (item *whaleItemDB) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string                 `json:"id"`
		Name          string                 `json:"name"`
		Code          string                 `json:"code"`
		BasePrice     interface{}            `json:"price"`
		CalcType      string                 `json:"calcType"`
		NeedPassword  bool                   `json:"needPassword"`
		Announcement  string                 `json:"announcement"`
		Enabled       bool                   `json:"enabled"`
		EnabledSource bool                   `json:"enabledSource"`
		SourceID      string                 `json:"sourceId"`
		BanVal        interface{}            `json:"banVal"`
		Other         map[string]interface{} `json:"other"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*item = whaleItemDB{
		ID:            raw.ID,
		Name:          raw.Name,
		Code:          raw.Code,
		BasePrice:     whaleConfigPriceString(raw.BasePrice),
		CalcType:      raw.CalcType,
		NeedPassword:  raw.NeedPassword,
		Announcement:  raw.Announcement,
		Enabled:       raw.Enabled,
		EnabledSource: raw.EnabledSource,
		SourceID:      raw.SourceID,
		BanVal:        whaleConfigBool(raw.BanVal),
		Other:         raw.Other,
	}
	return nil
}

func whaleConfigPriceString(value interface{}) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

func whaleConfigBool(value interface{}) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		text := strings.ToLower(strings.TrimSpace(v))
		return text == "true" || text == "1" || text == "yes"
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	default:
		return false
	}
}

func (item whaleItemDB) basePriceDecimal() decimal.Decimal {
	priceDec, err := decimal.NewFromString(strings.TrimSpace(item.BasePrice))
	if err != nil {
		return decimal.Zero
	}
	return priceDec
}

func (item whaleItemDB) priceWithUserAddprice(addprice float64) decimal.Decimal {
	if addprice <= 0 {
		addprice = 1.0
	}
	addpriceDec, err := decimal.NewFromString(strconv.FormatFloat(addprice, 'f', -1, 64))
	if err != nil {
		addpriceDec = decimal.NewFromInt(1)
	}
	return item.basePriceDecimal().Mul(addpriceDec)
}

// WhaleGroupConfig 对应数据库里 whale_group 配置的整体 JSON 结构
type WhaleGroupConfig struct {
	WhaleList []whaleItemDB `json:"whaleList"`
}

// WhaleOrder 统一运动订单结构
type WhaleOrder struct {
	ID            int             `json:"id" db:"id"`
	UID           int             `json:"uid" db:"uid"`
	Platform      string          `json:"platform" db:"platform"`
	AggOrderID    string          `json:"agg_order_id" db:"agg_order_id"`
	User          string          `json:"user" db:"user"`
	Pass          string          `json:"pass" db:"pass"`
	SchoolName    string          `json:"school_name" db:"school_name"`
	RunType       string          `json:"run_type" db:"run_type"`
	Num           int             `json:"num" db:"num"`
	Price         float64         `json:"price" db:"price"`
	Pause         int             `json:"pause" db:"pause"`
	StatusDisplay string          `json:"status_display" db:"status_display"`
	AddTime       string          `json:"addtime" db:"addtime"`
	SubOrder      json.RawMessage `json:"sub_order" db:"sub_order"`
}

// checkWhaleOrderStatusByPlatformOrderID 根据 agg_order_id 检查鲸鱼订单状态并验证归属权
// isAdmin=true 表示管理员可操作任意订单；uid 为当前操作用户 UID
// 返回值：exists=是否存在，refunded=是否已退款，notOwned=是否无权限，errMsg=错误信息
func checkWhaleOrderStatusByPlatformOrderID(ctx context.Context, platformOrderID string, uid int64, isAdmin bool) (exists bool, refunded bool, notOwned bool, errMsg string) {
	if platformOrderID == "" {
		return false, false, false, "订单ID不能为空"
	}
	var row struct {
		StatusDisplay string `db:"status_display"`
		OrderUID      int    `db:"uid"`
	}
	err := db.GetContext(ctx, &row, "SELECT status_display, uid FROM lc_study_whale_orders WHERE agg_order_id = ?", platformOrderID)
	if err != nil {
		return false, false, false, "订单查询失败"
	}
	if row.StatusDisplay == "" {
		return false, false, false, "订单不存在"
	}
	if row.StatusDisplay == "REFUND" {
		return true, true, false, "订单已退款，无法操作"
	}
	// 归属权验证：管理员可操作所有订单，普通用户只能操作自己的订单
	if !isAdmin && int64(row.OrderUID) != uid {
		return true, false, true, "无权操作他人订单"
	}
	return true, false, false, ""
}

// 与官方 PHP 相同，页面常量从固定源台读取。
func whaleChoiceConstHandler(w http.ResponseWriter, r *http.Request) {
	raw, err := callBdlpAPI(r.Context(), "", "https://www.yjer.top/prod-api/myauth/choice/const", false)
	if err != nil {
		sendUpstreamError(w, err, "获取源台常量失败", whaleAPIHTTPStatus(err, http.StatusBadGateway))
		return
	}
	sendWhaleDataResponse(w, raw)
}

// getWhaleConfigHandler 获取鲸鱼项目价格配置
func getWhaleConfigHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	addprice, _ := GetUserAddpriceCached(r.Context(), uid)
	if addprice == 0 {
		addprice = 1.0
	}

	configValue, err := GetConfigFromDB("sports_config_whale_group")
	var groupConfig WhaleGroupConfig
	if err != nil || configValue == "" {
		sendError(w, "配置获取失败", 500)
		return
	}
	if err := json.Unmarshal([]byte(configValue), &groupConfig); err != nil {
		sendError(w, "配置解析失败", 500)
		return
	}

	var result []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Code         string `json:"code"`
		BasePrice    string `json:"basePrice"`
		CalcType     string `json:"calcType"`
		NeedPassword bool   `json:"needPassword"`
		Announcement string `json:"announcement"`
		BanVal       bool   `json:"banVal"`
	}
	for _, item := range groupConfig.WhaleList {
		if !item.Enabled {
			continue
		}
		result = append(result, struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Code         string `json:"code"`
			BasePrice    string `json:"basePrice"`
			CalcType     string `json:"calcType"`
			NeedPassword bool   `json:"needPassword"`
			Announcement string `json:"announcement"`
			BanVal       bool   `json:"banVal"`
		}{
			ID:           item.ID,
			Name:         item.Name,
			Code:         item.Code,
			BasePrice:    FormatPrice(item.priceWithUserAddprice(addprice), r.Context()),
			CalcType:     item.CalcType,
			NeedPassword: item.NeedPassword,
			Announcement: item.Announcement,
			BanVal:       item.BanVal,
		})
	}

	sendSuccess(w, result, "获取成功")
}

// addWhaleTicketHandler 统一工单反馈接口（order_id 使用 yid）
func addWhaleTicketHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		OrderID int    `json:"order_id"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	// 校验必要字段
	if req.OrderID == 0 || req.Title == "" || req.Content == "" {
		sendError(w, "订单ID、标题和内容不能为空", 400)
		return
	}

	ticketID := GenerateOrderID()

	// 插入工单到 lc_study_tickets 表
	_, err := db.Exec(`INSERT INTO lc_study_tickets (id, uid, order_id, title, content, answer, status, created_at) VALUES (?, ?, ?, ?, ?, '', 0, ?)`,
		ticketID,
		uid,
		CleanStr(req.OrderID),
		CleanStr(req.Title),
		CleanStr(req.Content),
		time.Now().Format("2006-01-02 15:04:05"),
	)
	if err != nil {
		sendError(w, "提交工单失败", 500)
		return
	}

	sendSuccess(w, nil, "提交成功")
}

func changewhaleStatusHandler(w http.ResponseWriter, r *http.Request) {
	uid, isAdmin := currentWhaleRequestUser(r)

	var req struct {
		AggOrderID string `json:"agg_order_id" validate:"required"`
		Pause      bool   `json:"pause"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查必填项", 400)
		return
	}

	ctx := r.Context()

	// 1. 订单状态检查 + 归属权验证
	exists, refunded, notOwned, _ := checkWhaleOrderStatusByPlatformOrderID(ctx, req.AggOrderID, int64(uid), isAdmin)
	if !exists {
		sendError(w, "订单不存在", 400)
		return
	}
	if refunded {
		sendError(w, "订单已退款，无法操作", 400)
		return
	}
	if notOwned {
		sendError(w, "无权操作他人订单", 403)
		return
	}

	var orderRow struct {
		UID      int
		Pause    int
		Platform string
	}
	err := db.GetContext(ctx, &orderRow, "SELECT uid, pause, platform FROM lc_study_whale_orders WHERE agg_order_id = ?", req.AggOrderID)
	if err != nil {
		sendError(w, "订单查询失败", 500)
		return
	}

	// 3. 按订单所属平台读取上游配置，不能用 bdlp 的全局模式覆盖其他平台。
	rt, err := getWhaleUpstreamRuntime(ctx, orderRow.Platform)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	postBody := map[string]interface{}{
		"agg_order_id": req.AggOrderID,
		"pause":        req.Pause,
	}
	bodyBytes, _ := json.Marshal(postBody)
	apiURL := buildWhaleURL(rt, "/order/agg_order/change", nil)
	respBytes, err := callBdlpAPIPost(ctx, rt.Token, apiURL, strings.NewReader(string(bodyBytes)), rt.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败", whaleAPIHTTPStatus(err, 502))
		return
	}
	// 5. 更新本地 pause 状态。上游 pause=true 表示暂停，本站 pause=1
	// 表示运行中；同步任务使用同一映射（true→0，false→1）。
	newPause := 1
	if req.Pause {
		newPause = 0
	}
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_whale_orders SET pause = ? WHERE agg_order_id = ?", newPause, req.AggOrderID); err != nil {
		sendError(w, "本地订单状态更新失败", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{
		"agg_order_id": req.AggOrderID,
		"pause":        newPause,
	}, whaleMessageFromRaw(string(respBytes), "状态修改成功"))
}

// syncWhaleOrderHandler 手动同步单个鲸鱼订单：从上游 /order/agg_order/view 拉取最新数据，
// 校验后更新本地 status_display、pause、sub_order
func syncWhaleOrderHandler(w http.ResponseWriter, r *http.Request) {
	uid, isAdmin := currentWhaleRequestUser(r)
	ctx := r.Context()

	var req struct {
		AggOrderID string `json:"agg_order_id" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查必填项", 400)
		return
	}

	// 订单存在性 + 归属权验证（管理员可操作所有订单），已退款订单不允许同步
	if status, err := ensureWhaleOrderWritable(ctx, req.AggOrderID, uid, isAdmin); err != nil {
		sendError(w, err.Error(), status)
		return
	}

	var platform string
	platformQuery := "SELECT platform FROM lc_study_whale_orders WHERE agg_order_id = ?"
	platformArgs := []interface{}{req.AggOrderID}
	if !isAdmin {
		platformQuery += " AND uid = ?"
		platformArgs = append(platformArgs, uid)
	}
	platformQuery += " LIMIT 1"
	if err := db.GetContext(ctx, &platform, platformQuery, platformArgs...); err != nil || strings.TrimSpace(platform) == "" {
		sendError(w, "订单不存在", http.StatusNotFound)
		return
	}
	rt, err := getWhaleUpstreamRuntime(ctx, platform)
	if err != nil {
		sendError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	values := url.Values{}
	values.Set("agg_order_id", req.AggOrderID)
	queryURL := buildWhaleURL(rt, "/order/agg_order/view", values)
	respBytes, err := callBdlpAPI(ctx, rt.Token, queryURL, rt.EnabledSource)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败", whaleAPIHTTPStatus(err, 502))
		return
	}

	// 校验外部数据并提取该订单
	respStr := string(respBytes)
	dataList := gjson.Get(respStr, "data.list")
	if !dataList.Exists() || !dataList.IsArray() {
		sendUpstreamError(w, whaleResponseError(ctx, "whale/order/agg_order/view", respStr, "上游返回数据格式错误"), "上游返回数据格式错误", 502)
		return
	}
	var target gjson.Result
	found := false
	for _, row := range dataList.Array() {
		if strings.TrimSpace(row.Get("agg_order_id").String()) == req.AggOrderID {
			target = row
			found = true
			break
		}
	}
	if !found {
		sendUpstreamError(w, whaleResponseError(ctx, "whale/order/agg_order/view", respStr, "上游未查询到该订单"), "上游未查询到该订单", 400)
		return
	}

	statusDisplay := strings.TrimSpace(target.Get("status").String())
	if statusDisplay == "" {
		sendUpstreamError(w, whaleResponseError(ctx, "whale/order/agg_order/view", respStr, "上游返回数据缺少订单状态"), "上游返回数据缺少订单状态", 502)
		return
	}
	// pause：上游 true=暂停→本地0，false=运行中→本地1（与同步调度器一致）
	pauseInt := 0
	if v, ok := target.Get("pause").Value().(bool); ok && !v {
		pauseInt = 1
	}
	subOrder := normalizeWhaleSubOrderJSON(target.Get("sub_order").Raw)

	// 更新本地状态、暂停状态与子订单
	if subOrder != "" {
		_, err = db.ExecContext(ctx, "UPDATE lc_study_whale_orders SET status_display = ?, pause = ?, sub_order = ? WHERE agg_order_id = ?",
			statusDisplay, pauseInt, subOrder, req.AggOrderID)
	} else {
		_, err = db.ExecContext(ctx, "UPDATE lc_study_whale_orders SET status_display = ?, pause = ? WHERE agg_order_id = ?",
			statusDisplay, pauseInt, req.AggOrderID)
	}
	if err != nil {
		sendError(w, "本地订单更新失败", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{
		"agg_order_id":   req.AggOrderID,
		"status_display": statusDisplay,
		"pause":          pauseInt,
	}, whaleMessageFromRaw(string(respBytes), "同步成功"))
}

func handleBdlpOrderAdd(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "bdlp")
}

func getLepaoUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleBdlpUserInfoHandler(w, r)
}

// getLepaoZoneHandler 获取鲸鱼乐跑跑步区域
func getLepaoZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleBdlpZoneHandler(w, r)
}

func updaterunruleLepaoZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "bdlp")
}

func checkLepaoRecordHandler(w http.ResponseWriter, r *http.Request) {
	whaleBdlpCheckRecordHandler(w, r)
}

// getWhaleOrderListHandler 获取鲸鱼统一订单列表
func getWhaleOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid, isAdmin := currentWhaleRequestUser(r)

	_, pageSize, offset := getPageParams(r)
	platform := r.URL.Query().Get("platform")
	keywords := r.URL.Query().Get("keywords")
	searchType := r.URL.Query().Get("type")
	status := r.URL.Query().Get("status")

	if keywords != "" && searchType != "" {
		switch searchType {
		case "1", "4":
			if _, err := strconv.Atoi(keywords); err != nil {
				sendError(w, "按ID或UID搜索时关键词必须为合法整数", 400)
				return
			}
		case "2", "3", "5":
		default:
			sendError(w, "搜索类型不合法", 400)
			return
		}
	}

	args := []interface{}{}
	whereSQL := "WHERE 1=1"

	if !isAdmin {
		whereSQL += " AND uid = ?"
		args = append(args, uid)
	}

	if platform != "" {
		whereSQL += " AND platform = ?"
		args = append(args, platform)
	}

	if status != "" {
		whereSQL += " AND status_display = ?"
		args = append(args, status)
	}

	if keywords != "" && searchType != "" {
		switch searchType {
		case "1":
			idVal, _ := strconv.Atoi(keywords)
			whereSQL += " AND id = ?"
			args = append(args, idVal)
		case "2":
			whereSQL += " AND user LIKE ?"
			args = append(args, "%"+keywords+"%")
		case "3":
			whereSQL += " AND pass LIKE ?"
			args = append(args, "%"+keywords+"%")
		case "4":
			uidVal, _ := strconv.Atoi(keywords)
			whereSQL += " AND uid = ?"
			args = append(args, uidVal)
		case "5":
			whereSQL += " AND school_name LIKE ?"
			args = append(args, "%"+keywords+"%")
		}
	}

	var list []WhaleOrder
	args = append(args, pageSize, offset)
	// sub_order 列已存在，直接查；COALESCE 把老订单的 NULL/空串转成 '{}'，防止 json.RawMessage 扫描报错
	err := db.Select(&list, "SELECT id, uid, platform, agg_order_id, user, pass, school_name, run_type, num, price, status_display, pause, addtime, COALESCE(NULLIF(sub_order, ''), '{}') AS sub_order FROM lc_study_whale_orders "+whereSQL+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)

	if err != nil {
		sendError(w, "查询出错", 500)
		return
	}

	var total int
	countArgs := args[:len(args)-2]
	_ = db.Get(&total, "SELECT COUNT(*) FROM lc_study_whale_orders "+whereSQL, countArgs...)

	sendSuccess(w, map[string]interface{}{
		"records": list,
		"total":   total,
	}, "")
}

// getLepaoTaskDetailHandler 获取鲸鱼乐跑任务详情（分页）
// 前端 GET /whale/bdlp/task_detail?platform_order_id=xxx&page_size=20&page_num=1&page=1
// 上游接口需要参数名: bdlp_order_id, page_size, page_num
func getLepaoTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "bdlp")
}

// editLepaoTaskTimeHandler 修改鲸鱼乐跑任务时间
// 前端 POST /whale/bdlp/edit_task
// 请求参数: platform_order_id, run_task_id, start_time
// 上游 API: POST /bdlp/run_task/change，参数: app_id, run_task_id, start_time
func editLepaoTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "bdlp")
}

// extendLepaoTaskHandler 延期单个鲸鱼乐跑任务
// 前端 POST /whale/bdlp/delay_task
// 请求参数: platform_order_id, run_task_id
// 上游 API: POST /bdlp/run_task/delay，参数: app_id, run_task_id, bdlp_order_id
func extendLepaoTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "bdlp")
}

// getLepaoOrdercntHandler 获取订单退款计数等信息
// 前端 POST /whale/bdlp/get_order_cnt
// 请求参数: agg_order_id（后端鉴权）, bdlp_order_id（传给上游）
// 上游 API: GET /bdlp/bdlp_order/refund/cnt?app_id=xxx&bdlp_order_id=xxx
func getLepaoOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "bdlp")
}

// editWhalelepaoOrderHandler 编辑鲸鱼乐跑订单（重新分配跑步时间 + 修改配速）
// 前端 POST /whale/bdlp/edit_order
// 请求参数: agg_order_id（后端鉴权）, bdlp_order_id（传给上游）, task_list, customs
// 上游 API: POST /bdlp/bdlp_order/change，参数: app_id, bdlp_order_id, task_list, customs
func editWhalelepaoOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "bdlp")
}

// fastDelayLepaoTaskHandler 鲸鱼乐跑一键延期（自动延期全部失败任务）
// 前端 POST /whale/bdlp/fast_delay，参数: agg_order_id
// 先用 agg_order_id 鉴权并查询 bdlp_order_id，再调用上游 POST /bdlp/run_task/delay，参数: app_id, bdlp_order_id
func fastDelayLepaoTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "bdlp")
}

// refundWhaleOrderHandler 鲸鱼乐跑订单退款
// 前端 POST /whale/bdlp/refund，参数: id, agg_order_id
// 退款金额取用户实付单价与配置单价较小值 * 剩余可退次数
func refundWhaleOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "bdlp")
}
func getWhaleKeepUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whalePasswordUserInfoHandler(w, r, "keep", "phone")
}

func sendWhaleKeepCodeHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepCaptchaSendHandler(w, r)
}

func getWhaleKeepUserInfoByCodeHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepCaptchaUserInfoHandler(w, r)
}

func getKeepZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepZoneHandler(w, r)
}

func keepSearchTipHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepSearchTipHandler(w, r)
}

func addKeepZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepZoneAddHandler(w, r)
}

func getKeepZoneDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleKeepZoneDetailHandler(w, r)
}

func addKeepOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "keep")
}

func getKeepTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "keep")
}
func editKeepTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "keep")
}
func extendKeepTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "keep")
}

func getKeepOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "keep")
}

func editWhaleKeepOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "keep")
}
func fastDelayKeepTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "keep")
}
func refundWhaleKeepOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "keep")
}

func getWhaleGdUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whalePasswordUserInfoHandler(w, r, "gd", "phone")
}

func getGdZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneHandler(w, r, "gd")
}

func gdSearchTipHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdSearchTipHandler(w, r, "gd")
}

func addGdZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneAddHandler(w, r, "gd")
}

func getGdZoneDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneDetailHandler(w, r, "gd")
}

func addGdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "gd")
}

func getGdTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "gd")
}

func editGdTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "gd")
}

func extendGdTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "gd")
}

func getGdOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "gd")
}

func editWhaleGdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "gd")
}

func fastDelayGdTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "gd")
}

func refundWhaleGdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "gd")
}

// ============================================================
// 鲸鱼悦跑世界(ypsj) —— 登录/逻辑同 gd（手机号+密码），单一跑型
// ============================================================
func getWhaleYpsjUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whalePasswordUserInfoHandler(w, r, "ypsj", "phone")
}
func updaterunruleYpsjHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "ypsj")
}
func getYpsjZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneHandler(w, r, "ypsj")
}
func ypsjSearchTipHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdSearchTipHandler(w, r, "ypsj")
}
func addYpsjZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneAddHandler(w, r, "ypsj")
}
func getYpsjZoneDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneDetailHandler(w, r, "ypsj")
}
func addYpsjOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "ypsj")
}
func getYpsjTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "ypsj")
}
func editYpsjTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "ypsj")
}
func extendYpsjTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "ypsj")
}
func getYpsjOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "ypsj")
}
func editWhaleYpsjOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "ypsj")
}
func fastDelayYpsjTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "ypsj")
}
func refundWhaleYpsjOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "ypsj")
}

// ============================================================
// 鲸鱼小步点(xbd) —— 登录/逻辑同 gd（手机号+密码），双跑型（学分跑1/休闲跑4）
// ============================================================
func getWhaleXbdUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whalePasswordUserInfoHandler(w, r, "xbd", "phone")
}
func updaterunruleXbdHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "xbd")
}
func getXbdZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneHandler(w, r, "xbd")
}
func xbdSearchTipHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdSearchTipHandler(w, r, "xbd")
}
func addXbdZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneAddHandler(w, r, "xbd")
}
func getXbdZoneDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleGdZoneDetailHandler(w, r, "xbd")
}
func addXbdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "xbd")
}
func getXbdTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "xbd")
}
func editXbdTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "xbd")
}
func extendXbdTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "xbd")
}
func getXbdOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "xbd")
}
func editWhaleXbdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "xbd")
}
func fastDelayXbdTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "xbd")
}
func refundWhaleXbdOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "xbd")
}

// ============================================================
// 鲸鱼闪动校园(sdxy)
// ============================================================
func getWhaleSdxyUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleSdxyUserInfoHandler(w, r)
}
func updateWhaleSdxyRunRuleHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "sdxy")
}
func addWhaleSdxyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "sdxy")
}
func getWhaleSdxyTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "sdxy")
}
func editWhaleSdxyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "sdxy")
}
func delayWhaleSdxyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "sdxy")
}
func getWhaleSdxyOrderCntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "sdxy")
}
func editWhaleSdxyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "sdxy")
}
func fastDelayWhaleSdxyHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "sdxy")
}
func refundWhaleSdxyHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "sdxy")
}

// ============================================================
// 鲸鱼运动世界校园(ydsjxy)
// ============================================================
func getWhaleYdsjxyUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleYdsjxyPasswordUserInfoHandler(w, r)
}
func checkWhaleYdsjxyRecordHandler(w http.ResponseWriter, r *http.Request) {
	whaleCheckRecordHandler(w, r, "ydsjxy")
}
func getWhaleYdsjxyGTHandler(w http.ResponseWriter, r *http.Request) {
	whaleYdsjxyGetGTHandler(w, r)
}
func submitWhaleYdsjxyGTHandler(w http.ResponseWriter, r *http.Request) {
	whaleYdsjxyGTAsyncPostHandler(w, r)
}
func pollWhaleYdsjxyGTHandler(w http.ResponseWriter, r *http.Request) {
	whaleYdsjxyGTAsyncResultHandler(w, r)
}
func addWhaleYdsjxyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "ydsjxy")
}
func getWhaleYdsjxyTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "ydsjxy")
}
func editWhaleYdsjxyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "ydsjxy")
}
func delayWhaleYdsjxyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "ydsjxy")
}
func getWhaleYdsjxyOrderCntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "ydsjxy")
}
func editWhaleYdsjxyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "ydsjxy")
}
func fastDelayWhaleYdsjxyHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "ydsjxy")
}
func refundWhaleYdsjxyHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "ydsjxy")
}

func getWhaleYmtyUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleYmtyPasswordUserInfoHandler(w, r)
}
func getWhaleYmtyCaptchaHandler(w http.ResponseWriter, r *http.Request) {
	whaleYmtyLoginCaptchaHandler(w, r)
}
func getWhaleYmtyUserInfoByCaptchaHandler(w http.ResponseWriter, r *http.Request) {
	whaleYmtyCaptchaUserInfoHandler(w, r)
}
func updaterunruymtyZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "ymty")
}
func updaterunruleYydZoneHandler(w http.ResponseWriter, r *http.Request) {
	whaleUpdateRunRuleHandler(w, r, "yyd")
}
func addYmtyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "ymty")
}

func getYmtyTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "ymty")
}
func editYmtyTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "ymty")
}
func extendYmtyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "ymty")
}
func getYmtyOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "ymty")
}

func editWhaleYmtyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "ymty")
}
func fastDelayYmtyTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "ymty")
}
func refundWhaleYmtyOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "ymty")
}
func getWhaleYydschoolHandler(w http.ResponseWriter, r *http.Request) {
	whaleYydSchoolHandler(w, r)
}
func getWhaleYydUserInfoHandler(w http.ResponseWriter, r *http.Request) {
	whaleYydUserInfoHandler(w, r)
}

func checkYydRecordHandler(w http.ResponseWriter, r *http.Request) {
	whaleYydCheckRecordHandler(w, r)
}

func addYydOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleAddOrderHandler(w, r, "yyd")
}
func getYydTaskDetailHandler(w http.ResponseWriter, r *http.Request) {
	whaleTaskDetailHandler(w, r, "yyd")
}
func editYydTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditTaskTimeHandler(w, r, "yyd")
}
func extendYydTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleExtendTaskHandler(w, r, "yyd")
}
func getYydOrdercntHandler(w http.ResponseWriter, r *http.Request) {
	whaleOrderCntHandler(w, r, "yyd")
}

func editWhaleYydOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleEditOrderHandler(w, r, "yyd")
}
func fastDelayYydTaskHandler(w http.ResponseWriter, r *http.Request) {
	whaleFastDelayTaskHandler(w, r, "yyd")
}
func refundWhaleYydOrderHandler(w http.ResponseWriter, r *http.Request) {
	whaleRefundOrderHandler(w, r, "yyd")
}
