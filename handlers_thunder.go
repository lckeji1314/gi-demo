package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// 全局防抖组
var thunderSfg singleflight.Group

type thunderOperationMessageResult struct {
	Data         interface{}
	Raw          string
	LocalOrderID int64
}

// ================================
// 雷电运动配置接口
// ================================

type SportsConfigUrl struct {
	Name string `json:"name"`
	Url  string `json:"url"`
}

// ThunderItem 雷电运动配置项
type ThunderItem struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Price        string            `json:"price"`
	Announcement string            `json:"announcement"`
	Urls         []SportsConfigUrl `json:"urls"`
}

func (t *ThunderItem) UnmarshalJSON(data []byte) error {
	type tmp ThunderItem
	var raw struct {
		tmp
		Price interface{} `json:"price"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.Price.(type) {
	case string:
		t.Price = v
	case float64:
		t.Price = FormatPrice(decimal.NewFromFloat(v), context.Background())
	}
	t.ID = raw.tmp.ID
	t.Name = raw.tmp.Name
	t.Announcement = raw.tmp.Announcement
	t.Urls = raw.tmp.Urls
	return nil
}

// ThunderConfig 雷电运动完整配置
type ThunderConfig struct {
	LeidianList []ThunderItem `json:"leidianList"`
}

// thunderPlatformConfigIDs mirrors the platform IDs defined by the v7 relay.
// Platforms 5 and 6 share the face-run base price in the source package, but
// keep their own configuration entries so they can be enabled independently.
var thunderPlatformConfigIDs = map[string]string{
	"1": "leidian_bdlp",   // 步道乐跑
	"2": "leidian_bdlr",   // 步道人脸跑
	"3": "leidian_bdzyyp", // 步道自由跑
	"4": "leidian_lejian", // 乐健体育
	"5": "leidian_wugan",  // 步道无感抓拍
	"6": "leidian_wxmini", // 步道微信小程序
}

// getThunderConfigHandler 获取雷电运动配置（价格、公告、按钮）
func getThunderConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 获取当前用户ID
	uid := mustGetUID(r)

	// 强制使用缓存获取用户加价
	userAddprice, err := GetUserAddpriceCached(ctx, uid)
	if err != nil || userAddprice <= 0 {
		userAddprice = 1
	}
	userAddpriceDec := decimal.NewFromFloat(userAddprice)

	configValue, err := GetConfigFromDB("sports_config_leidian")
	if err != nil || configValue == "" {
		sendSuccess(w, ThunderConfig{
			LeidianList: []ThunderItem{},
		}, "获取成功")
		return
	}

	var item ThunderConfig
	if err := json.Unmarshal([]byte(configValue), &item); err != nil {
		item = ThunderConfig{
			LeidianList: []ThunderItem{},
		}
	}

	// 使用 decimal.Decimal 高精度计算：价格 = 配置价格 * 用户 addprice
	for i := range item.LeidianList {
		basePriceDec, err := decimal.NewFromString(item.LeidianList[i].Price)
		if err != nil {
			basePriceDec = decimal.Zero
		}
		newPrice := basePriceDec.Mul(userAddpriceDec)
		item.LeidianList[i].Price = FormatPrice(newPrice, ctx)
	}

	sendSuccess(w, item, "获取成功")
}

// ================================
// 雷电运动订单接口
// ================================

// ThunderOrder 雷电运动订单结构
type ThunderOrder struct {
	ID            int     `json:"id" db:"id"`
	SourceOrderID string  `json:"source_order_id" db:"source_order_id"`
	UserUid       string  `json:"user_uid" db:"user_uid"`
	UserID        int     `json:"user_id" db:"user_id"`
	PlatformID    int     `json:"platform_id" db:"platform_id"`
	RunCount      int     `json:"run_count" db:"run_count"`
	RunDistance   float64 `json:"run_distance" db:"run_distance"`
	ZoneName      string  `json:"zone_name" db:"zone_name"`
	ZoneID        int     `json:"zone_id" db:"zone_id"`
	RunStartDate  string  `json:"run_start_date" db:"run_start_date"`
	RunTimePeriod string  `json:"run_time_period" db:"run_time_period"`
	RunCycle      string  `json:"run_cycle" db:"run_cycle"`
	OrderStatus   int     `json:"order_status" db:"order_status"`
	OrderAmount   string  `json:"order_amount" db:"order_amount"`
	CreateTime    string  `json:"create_time" db:"create_time"`
}

// ThunderAddOrderRequest 雷电下单请求结构
type ThunderAddOrderRequest struct {
	UID        string   `json:"uid"`
	ZoneID     string   `json:"zone_id"`
	ZoneName   string   `json:"zone_name"`
	StartDate  string   `json:"start_date"`
	Mile       string   `json:"mile"`
	RunTime    string   `json:"run_time"`
	Weeks      []string `json:"weeks"`
	Days       string   `json:"days"`
	AppID      string   `json:"app_id"`
	SchoolName string   `json:"school_name"`
	CustomTime bool     `json:"custom_time"`
	RequestID  string   `json:"request_id,omitempty"`
	Price      string   `json:"price"` // 订单金额
}

// getThunderOrderListHandler 获取雷电订单列表
func getThunderOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	userInfo, _ := queryUserInfoByUID(uid)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	_, pageSize, offset := getPageParams(r)
	q := r.URL.Query()
	idStr := q.Get("id")
	uidStr := q.Get("uid")
	zoneName := q.Get("zone_name")
	platformID := q.Get("platform_id")
	status := q.Get("status")
	userIDStr := q.Get("user_id") // UID 搜索

	// 搜索参数：id/uid/zone_name 只能传一个，多传直接 400
	searchCount := 0
	if idStr != "" {
		searchCount++
	}
	if uidStr != "" {
		searchCount++
	}
	if zoneName != "" {
		searchCount++
	}
	if userIDStr != "" {
		searchCount++
	}
	if searchCount > 1 {
		sendError(w, "搜索参数只能选择一种（id/uid/zone_name）", 400)
		return
	}
	if idStr != "" {
		if _, err := strconv.Atoi(idStr); err != nil {
			sendError(w, "订单ID格式错误", 400)
			return
		}
	}

	args := []interface{}{}
	whereSQL := "WHERE 1=1"

	if uid > 0 && !isAdmin {
		whereSQL += " AND user_id = ?"
		args = append(args, uid)
	}
	if idStr != "" {
		whereSQL += " AND id = ?"
		args = append(args, idStr)
	}
	if uidStr != "" {
		whereSQL += " AND user_uid LIKE ?"
		args = append(args, "%"+uidStr+"%")
	}
	if zoneName != "" {
		whereSQL += " AND zone_name LIKE ?"
		args = append(args, "%"+zoneName+"%")
	}
	if userIDStr != "" {
		whereSQL += " AND user_id = ?"
		args = append(args, userIDStr)
	}
	if platformID != "" {
		whereSQL += " AND platform_id = ?"
		args = append(args, platformID)
	}
	if status != "" {
		whereSQL += " AND order_status = ?"
		args = append(args, status)
	}

	// 查询列表
	var list []ThunderOrder
	args = append(args, pageSize, offset)
	err := db.Select(&list, "SELECT id, source_order_id, user_uid, user_id, platform_id, run_count, run_distance, zone_name, zone_id, run_start_date, run_time_period, run_cycle, order_status, order_amount, create_time FROM lx_study_thunder_order "+whereSQL+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		sendError(w, "查询出错", 500)
		return
	}

	var total int
	countArgs := args[:len(args)-2] // 移除 LIMIT 和 OFFSET 参数
	_ = db.Get(&total, "SELECT COUNT(*) FROM lx_study_thunder_order "+whereSQL, countArgs...)

	sendSuccess(w, map[string]interface{}{
		"records": list,
		"total":   total,
	}, "获取成功")
}

// ---------------------------------------------------------
// 获取雷电运动打卡规则（转发到货源）
// ---------------------------------------------------------
func getThunderRuleHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UID   string `json:"uid"`
		AppID string `json:"app_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UID == "" {
		sendError(w, "UID不能为空", 400)
		return
	}

	ctx := r.Context()
	adapter := NewThunderPlatformAdapter()
	raw, err := adapter.DoJSON(ctx, "get_rule", map[string]interface{}{
		"uid": req.UID,
	})
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}

	var dataMap map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &dataMap); err != nil {
		sendError(w, "上游响应解析失败", 502)
		return
	}
	delete(dataMap, "code")
	delete(dataMap, "msg")
	delete(dataMap, "message")
	delete(dataMap, "success")
	if data, exists := dataMap["data"].(map[string]interface{}); exists {
		for key, value := range data {
			if _, exists := dataMap[key]; !exists {
				dataMap[key] = value
			}
		}
		delete(dataMap, "data")
	}
	sendSuccess(w, dataMap, thunderMessage(raw, "获取成功"))
}

// ---------------------------------------------------------
// 雷电运动下单接口
// ---------------------------------------------------------
func addThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	uid := mustGetUID(r)
	ctx := r.Context()

	var req ThunderAddOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求参数解析失败", 400)
		return
	}

	// 验证必填参数
	if req.UID == "" {
		sendError(w, "UID不能为空", 400)
		return
	}
	if _, ok := thunderPlatformConfigIDs[req.AppID]; !ok {
		sendError(w, "平台参数无效", 400)
		return
	}
	if req.ZoneID == "" {
		sendError(w, "跑区ID不能为空", 400)
		return
	}
	if req.ZoneName == "" {
		sendError(w, "跑区名称不能为空", 400)
		return
	}

	// 使用 singleflight 防抖，Key: uid + 用户UID
	orderKey := "thunder_order:" + strconv.FormatInt(uid, 10) + ":" + req.UID
	if req.RequestID != "" {
		requestHash := sha256.Sum256([]byte(req.RequestID))
		orderKey += ":" + hex.EncodeToString(requestHash[:])
	}

	resultData, err, _ := thunderSfg.Do(orderKey, func() (interface{}, error) {
		var err error
		// 计算有效里程（app_id 为 1 2 3 时，最多按 2km 计算）
		// 里程必须为正数：否则负里程会算出负总价，ensureUserBalanceBeforeUpstream 对
		// amount<=0 直接放行，最终 money = money - 负数 等于给用户加钱。
		mileDec, mileErr := decimal.NewFromString(req.Mile)
		if mileErr != nil || !mileDec.IsPositive() || mileDec.GreaterThan(decimal.NewFromInt(100)) {
			return nil, fmt.Errorf("里程数无效")
		}
		mile, _ := mileDec.Float64()
		effectiveMileDec := decimal.NewFromFloat(mile)
		if req.AppID == "1" || req.AppID == "2" || req.AppID == "3" || req.AppID == "5" || req.AppID == "6" {
			if mile > 2 {
				effectiveMileDec = decimal.NewFromInt(2)
			}
		}

		// 新版规则：单次费用先保留两位小数，再乘下单次数。
		days, daysErr := strconv.Atoi(req.Days)
		if daysErr != nil || days <= 0 || days > 100 {
			return nil, fmt.Errorf("天数无效")
		}
		userAddprice, err := GetUserAddpriceCached(ctx, uid)
		if err != nil {
			return nil, fmt.Errorf("获取用户加价失败")
		}
		if userAddprice <= 0 {
			userAddprice = 1
		}
		configValue, err := GetConfigFromDB("sports_config_leidian")
		if err != nil || configValue == "" {
			return nil, fmt.Errorf("未获取到价格配置")
		}
		var config ThunderConfig
		if json.Unmarshal([]byte(configValue), &config) != nil {
			return nil, fmt.Errorf("价格配置解析失败")
		}
		baseUnitPrice := decimal.Zero
		for _, item := range config.LeidianList {
			if item.ID == thunderPlatformConfigIDs[req.AppID] {
				baseUnitPrice, _ = decimal.NewFromString(item.Price)
				break
			}
		}
		if !baseUnitPrice.IsPositive() {
			return nil, fmt.Errorf("未找到对应的平台配置价格")
		}
		totalPriceDec := baseUnitPrice.Mul(decimal.NewFromFloat(userAddprice)).Mul(effectiveMileDec).Round(2).Mul(decimal.NewFromInt(int64(days)))
		if !totalPriceDec.IsPositive() {
			return nil, fmt.Errorf("平台计费金额无效")
		}
		totalPriceStr := FormatPrice(totalPriceDec, ctx)

		if err := ensureUserBalanceBeforeUpstream(ctx, uid, totalPriceDec); err != nil {
			return nil, err
		}

		// ========================
		// 4. 调用上游 API 预下单（不落本地库）
		// ========================
		payload := map[string]interface{}{
			"form[uid]":       req.UID,
			"form[appId]":     req.AppID,
			"form[zoneId]":    req.ZoneID,
			"form[zoneName]":  req.ZoneName,
			"form[startDate]": req.StartDate,
			"form[mile]":      req.Mile,
			"form[runTime]":   req.RunTime,
			"form[days]":      req.Days,
		}
		if len(req.Weeks) > 0 {
			payload["form[weeks][]"] = req.Weeks
		}
		if req.SchoolName != "" {
			payload["form[schoolName]"] = req.SchoolName
		}
		// The relay validates custom periods separately from official rule periods.
		if req.CustomTime {
			payload["form[customTime]"] = "1"
		}
		requestID := req.RequestID
		if requestID == "" {
			requestID = uuid.NewString()
		}
		requestKey := sha256.Sum256([]byte(strconv.FormatInt(uid, 10) + "|" + requestID))
		payload["requestId"] = hex.EncodeToString(requestKey[:])

		adapter := NewThunderPlatformAdapter()
		respStr, err := adapter.DoJSON(ctx, "add_order", payload)
		if err != nil {
			return nil, err
		}

		// The relay must return the created order ID before local balance is charged.
		sourceOrderID := adapter.ParseOrderID(respStr)
		if sourceOrderID == "" {
			return nil, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadGateway, Message: "上游已受理但未返回订单号，请联系管理员处理"}
		}

		// 解析跑步周期
		runCycle := ""
		if len(req.Weeks) > 0 {
			runCycle = strings.Join(req.Weeks, ",")
		}

		// 转换 zone_id 为 int
		zoneID, _ := strconv.Atoi(req.ZoneID)
		platformID, _ := strconv.Atoi(req.AppID)
		createTime := time.Now().Format("2006-01-02 15:04:05")

		// ========================
		// 5. 强一致性事务落库
		// ========================
		var newMoneyDec decimal.Decimal
		var localOrderID int64
		reusedOrder := false
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			// Serialize this account across Go instances using the existing wallet row.
			var lockedUID int64
			if err := tx.GetContext(ctx, &lockedUID, "SELECT uid FROM lc_study_user WHERE uid = ? FOR UPDATE", uid); err != nil {
				return fmt.Errorf("用户余额锁定失败")
			}
			var existing struct {
				ID       int64  `db:"id"`
				Student  string `db:"user_uid"`
				Platform int    `db:"platform_id"`
			}
			err := tx.GetContext(ctx, &existing, "SELECT id, user_uid, platform_id FROM lx_study_thunder_order WHERE source_order_id = ? AND user_id = ? LIMIT 1 FOR UPDATE", sourceOrderID, uid)
			if err == nil {
				if existing.Student != req.UID || existing.Platform != platformID {
					return fmt.Errorf("上游订单与当前账号参数不符")
				}
				localOrderID, reusedOrder = existing.ID, true
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("查询已有订单失败")
			}
			// 5.1 安全扣减余额（带条件判断）
			result, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				totalPriceStr, uid, totalPriceStr)
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			rowsAffected, _ := result.RowsAffected()
			if rowsAffected == 0 {
				return fmt.Errorf("余额不足")
			}

			// 5.2 查询扣款后余额
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newMoneyDec); err != nil {
				newMoneyDec = decimal.Zero
			}

			// 5.3 写入本地订单表
			inserted, err := tx.ExecContext(ctx, `
				INSERT INTO lx_study_thunder_order
				(source_order_id, user_uid, user_id, platform_id, run_count, run_distance, zone_name, zone_id, run_start_date, run_time_period, run_cycle, order_status, order_amount, create_time, fee)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, CleanStr(sourceOrderID), CleanStr(req.UID), uid, platformID, days, mile, CleanStr(req.ZoneName), zoneID, CleanStr(req.StartDate), CleanStr(req.RunTime), CleanStr(runCycle), 1, totalPriceStr, createTime, totalPriceStr)
			if err != nil {
				return fmt.Errorf("订单保存失败")
			}
			localOrderID, err = inserted.LastInsertId()
			if err != nil || localOrderID <= 0 {
				return fmt.Errorf("读取本地订单号失败")
			}
			return nil
		})

		if err != nil {
			return nil, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusInternalServerError, Message: "上游已受理，本地订单保存失败，请联系管理员处理", Cause: err}
		}

		// 记录资金日志（insertLog 本身已是异步，无需再套 go func）
		priceFloat, _ := strconv.ParseFloat(totalPriceStr, 64)
		if !reusedOrder {
			insertRequestLog(ctx, "雷电运动下单",
				fmt.Sprintf("雷电运动下单成功。账号：%s，平台：%s，跑步区域：%s，跑步天数：%d，有效里程：%.1fkm，扣除金额：-%.2f元",
					req.UID, req.AppID, req.ZoneName, days, mile, priceFloat),
				decimal.NewFromFloat(priceFloat).Neg(), newMoneyDec, uid)
		}

		// 返回上游数据
		return thunderOperationMessageResult{Data: sourceOrderID, Raw: respStr, LocalOrderID: localOrderID}, nil
	})

	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}

	result := resultData.(thunderOperationMessageResult)
	orderID := result.Data.(string)
	if apiRequest, _ := ctx.Value(apiDockRequestContextKey{}).(bool); apiRequest {
		orderID = strconv.FormatInt(result.LocalOrderID, 10)
	}
	sendSuccess(w, map[string]string{"id": orderID}, thunderMessage(result.Raw, "下单成功"))
}

func logsThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	var req struct {
		Orderid string `json:"order_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Orderid == "" {
		sendError(w, "ID不能为空", 400)
		return
	}

	ctx := r.Context()

	// 查询订单信息用于权限验证
	var order struct {
		UID string `db:"user_id"`
	}
	err := db.Get(&order, "SELECT user_id FROM lx_study_thunder_order WHERE source_order_id = ?", req.Orderid)
	if err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	// 权限验证：非管理员只能查看自己的订单
	if !isAdmin && order.UID != strconv.FormatInt(operatorUID, 10) {
		sendError(w, "无权限操作该订单", 403)
		return
	}

	_, data, msg, err := CallThunderJSONData(ctx, "get_log", map[string]interface{}{
		"orderId": req.Orderid,
	})
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}
	sendSuccess(w, data, msg)
}
func edittimeThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	var req struct {
		Orderid   string `json:"order_id"`
		Id        string `json:"id"`
		Starttime string `json:"start_time"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Orderid == "" || req.Id == "" || req.Starttime == "" {
		sendError(w, "所有项不能为空", 400)
		return
	}

	ctx := r.Context()

	// 查询订单信息用于权限验证
	var order struct {
		UID string `db:"user_id"`
	}
	err := db.Get(&order, "SELECT user_id FROM lx_study_thunder_order WHERE source_order_id = ?", req.Orderid)
	if err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	// 权限验证：非管理员只能操作自己的订单
	if !isAdmin && order.UID != strconv.FormatInt(operatorUID, 10) {
		sendError(w, "无权限操作该订单", 403)
		return
	}

	_, data, msg, err := CallThunderJSONData(ctx, "edit_run_time", map[string]interface{}{
		"orderId": req.Orderid,
		"runTime": req.Starttime,
		"id":      req.Id,
	})
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}
	sendSuccess(w, data, msg)
}
func batchedittimeThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	var req struct {
		Orderid   string `json:"order_id"`
		Endtime   string `json:"end_time"`
		Starttime string `json:"start_time"`
		Startdate string `json:"start_date"`
		Weeks     []int  `json:"weeks"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Orderid == "" {
		sendError(w, "所有项不能为空", 400)
		return
	}

	ctx := r.Context()

	// 查询订单信息用于权限验证
	var order struct {
		UID string `db:"user_id"`
	}
	err := db.Get(&order, "SELECT user_id FROM lx_study_thunder_order WHERE source_order_id = ?", req.Orderid)
	if err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	// 权限验证：非管理员只能操作自己的订单
	if !isAdmin && order.UID != strconv.FormatInt(operatorUID, 10) {
		sendError(w, "无权限操作该订单", 403)
		return
	}

	weeksJSON, err := json.Marshal(req.Weeks)
	if err != nil {
		sendError(w, "跑步周期格式错误", http.StatusBadRequest)
		return
	}

	_, data, msg, err := CallThunderJSONData(ctx, "batch_edit_time", map[string]interface{}{
		"orderId":   req.Orderid,
		"startDate": req.Startdate,
		"startTime": req.Starttime,
		"endTime":   req.Endtime,
		"weeks":     string(weeksJSON),
	})
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}
	sendSuccess(w, data, msg)
}
func authlinkThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	var req struct {
		Orderid string `json:"order_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Orderid == "" {
		sendError(w, "所有项不能为空", 400)
		return
	}

	ctx := r.Context()

	// 查询订单信息用于权限验证
	var order struct {
		UID string `db:"user_id"`
	}
	err := db.Get(&order, "SELECT user_id FROM lx_study_thunder_order WHERE source_order_id = ?", req.Orderid)
	if err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	// 权限验证：非管理员只能操作自己的订单
	if !isAdmin && order.UID != strconv.FormatInt(operatorUID, 10) {
		sendError(w, "无权限操作该订单", 403)
		return
	}

	raw, data, _, err := CallThunderJSONData(ctx, "get_auth_link", map[string]interface{}{
		"orderId": req.Orderid,
	})
	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}
	if data == nil {
		data = thunderMessage(raw, "获取成功")
	}
	sendSuccess(w, data, thunderMessage(raw, "获取成功"))
}
func refundThunderOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取当前用户ID
	operatorUID := mustGetUID(r)
	isAdmin := false
	if apiRequest, _ := r.Context().Value(apiDockRequestContextKey{}).(bool); !apiRequest {
		userInfo, _ := queryUserInfoByUID(operatorUID)
		isAdmin = hasRole(userInfo["roles"], "role_admin")
	}

	var req struct {
		Orderid string `json:"order_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Orderid == "" {
		sendError(w, "所有项不能为空", 400)
		return
	}

	ctx := r.Context()

	// 使用 singleflight 防抖，Key: order_id
	refundKey := "thunder_refund:" + strconv.FormatInt(operatorUID, 10) + ":" + req.Orderid
	resultData, err, _ := thunderSfg.Do(refundKey, func() (interface{}, error) {
		// ========================
		// 1. 查询订单信息
		// ========================
		var order struct {
			ID       int     `db:"id"`
			UID      string  `db:"user_id"`
			Platform int     `db:"platform_id"`
			Mile     float64 `db:"run_distance"`
			Days     int     `db:"run_count"`
			Amount   string  `db:"order_amount"`
		}
		query := "SELECT id, user_id, platform_id, run_distance, run_count, order_amount FROM lx_study_thunder_order WHERE source_order_id = ?"
		args := []interface{}{req.Orderid}
		if !isAdmin {
			query += " AND user_id = ?"
			args = append(args, operatorUID)
		}
		err := db.Get(&order, query, args...)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}

		// 权限验证：非管理员只能操作自己的订单
		if !isAdmin && order.UID != strconv.FormatInt(operatorUID, 10) {
			return nil, fmt.Errorf("无权限操作该订单")
		}

		adapter := NewThunderPlatformAdapter()

		// ========================
		// 2. 调用外部 API 查询剩余次数
		// ========================
		respStr, err := adapter.DoJSON(ctx, "get_residue_num", map[string]interface{}{"orderId": req.Orderid})
		if err != nil {
			return nil, err
		}
		refundCnt := adapter.ParseRefundCountFloat(respStr)
		if refundCnt < 0 {
			return nil, fmt.Errorf("上游未返回有效剩余次数")
		}
		if refundCnt == 0 {
			return nil, fmt.Errorf("无可退次数")
		}
		if refundCnt < 0 || refundCnt > float64(order.Days) || refundCnt != float64(int(refundCnt)) {
			return nil, fmt.Errorf("上游返回的退款次数超出原订单范围")
		}

		// 3. Calculate the refund from the original local charge before cancellation.
		orderUID, err := strconv.ParseInt(order.UID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("解析用户UID失败")
		}
		// 退款以原订单金额为基准，避免调价或改费率影响历史订单。
		originalAmount, parseErr := decimal.NewFromString(order.Amount)
		if parseErr != nil || !originalAmount.IsPositive() || order.Days <= 0 {
			return nil, fmt.Errorf("原订单金额无效，请联系管理员处理")
		}
		cntDec := decimal.NewFromFloat(refundCnt)
		refundAmountDec := originalAmount.Mul(cntDec).Div(decimal.NewFromInt(int64(order.Days))).Round(2)
		refundAmountStr := FormatPrice(refundAmountDec, ctx)

		// ========================
		// 4. 金额已算好，才调外部 API 取消订单（此后不再有可因配置失败的步骤）
		// ========================
		cancelRaw, err := adapter.DoJSON(ctx, "cancel_order", map[string]interface{}{
			"orderId": req.Orderid,
		})
		if err != nil {
			return nil, err
		}
		// 上游最终确认的退款次数优先于取消前的预估值。
		if n := gjson.Get(cancelRaw, "refund_times"); n.Exists() {
			refundCnt, err = strconv.ParseFloat(n.String(), 64)
		} else if n := gjson.Get(cancelRaw, "data.refund_times"); n.Exists() {
			refundCnt, err = strconv.ParseFloat(n.String(), 64)
		}
		if err != nil || refundCnt < 0 || refundCnt > float64(order.Days) || refundCnt != float64(int(refundCnt)) {
			return nil, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusBadGateway, Message: "上游取消结果缺少有效退款次数，请联系管理员处理"}
		}
		if gjson.Get(cancelRaw, "refund_times").Exists() || gjson.Get(cancelRaw, "data.refund_times").Exists() {
			refundAmountDec = originalAmount.Mul(decimal.NewFromFloat(refundCnt)).Div(decimal.NewFromInt(int64(order.Days))).Round(2)
			refundAmountStr = FormatPrice(refundAmountDec, ctx)
		}

		// ========================
		// 5. 强事务退款
		// ========================
		var newMoneyDec decimal.Decimal
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			var lockedUID int64
			if err := tx.GetContext(ctx, &lockedUID, "SELECT uid FROM lc_study_user WHERE uid = ? FOR UPDATE", orderUID); err != nil {
				return fmt.Errorf("用户余额锁定失败")
			}
			// Lock and delete the exact paid order before crediting; concurrent refunds
			// (including separate app instances) can consume the order only once.
			deleted, err := tx.ExecContext(ctx, "DELETE FROM lx_study_thunder_order WHERE id = ? AND user_id = ?", order.ID, orderUID)
			if err != nil {
				return fmt.Errorf("删除订单失败")
			}
			deletedCount, _ := deleted.RowsAffected()
			if deletedCount != 1 {
				return fmt.Errorf("订单已退款，请勿重复操作")
			}
			// 6.1 退还余额（带条件判断）
			if refundAmountDec.IsPositive() {
				result, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", refundAmountStr, orderUID)
				if err != nil {
					return fmt.Errorf("退还余额失败")
				}
				rowsAffected, _ := result.RowsAffected()
				if rowsAffected == 0 {
					return fmt.Errorf("退还余额失败")
				}
			}

			// 6.3 查询退款后余额
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", orderUID).Scan(&newMoneyDec); err != nil {
				newMoneyDec = decimal.Zero
			}

			return nil
		})

		if err != nil {
			return nil, &upstreamAPIError{Kind: "business", HTTPStatus: http.StatusInternalServerError, Message: "上游已取消，本地退款失败，请联系管理员处理", Cause: err}
		}

		// 记录资金日志（insertLog 本身已是异步，无需再套 go func）
		refundFloat, _ := strconv.ParseFloat(refundAmountStr, 64)
		insertRequestLog(ctx, "雷电退款",
			fmt.Sprintf("雷电退款成功。订单号：%d，退款次数：%.0f，退款金额：+%.2f元",
				order.ID, refundCnt, refundFloat),
			decimal.NewFromFloat(refundFloat), newMoneyDec, orderUID)

		// 返回结果
		return thunderOperationMessageResult{Data: map[string]interface{}{"refund_count": refundCnt, "refund_times": refundCnt}, Raw: cancelRaw}, nil
	})

	if err != nil {
		sendThunderUpstreamError(w, err)
		return
	}

	result := resultData.(thunderOperationMessageResult)
	sendSuccess(w, result.Data, thunderMessage(result.Raw, "退款成功"))
}
