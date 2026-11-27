package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// 全局防抖组
var lightningSfg singleflight.Group

// ---------------------------------------------------------
// 更新跑步计划
// ---------------------------------------------------------
func updateRunRuleHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StudentID string `json:"student_id" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	_, data, msg, err := CallLightningJSONData(r.Context(), "update_run_rule", map[string]interface{}{
		"student_id": req.StudentID,
	})
	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	sendSuccess(w, data, msg)
}

// ================================
// 闪电运动订单 Handler
// ================================

// ---------------------------------------------------------
// 获取闪电订单列表
// ---------------------------------------------------------
func getLightningOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	userInfo, _ := queryUserInfoByUID(uid)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	_, pageSize, offset := getPageParams(r)
	q := r.URL.Query()
	idStr := q.Get("id")
	account := q.Get("account")
	password := q.Get("password")
	school := q.Get("school")
	status := q.Get("status")
	project := q.Get("project")

	// 搜索参数五选一：id/account/password/school 只能传一个，多传直接 400；数值型解析失败 400
	searchCount := 0
	if idStr != "" {
		searchCount++
	}
	if account != "" {
		searchCount++
	}
	if password != "" {
		searchCount++
	}
	if school != "" {
		searchCount++
	}
	if searchCount > 1 {
		sendError(w, "搜索参数只能选择一种（id/account/password/school）", 400)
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
		whereSQL += " AND uid = ?"
		args = append(args, uid)
	}
	if idStr != "" {
		whereSQL += " AND id = ?"
		args = append(args, idStr)
	}
	if account != "" {
		whereSQL += " AND user LIKE ?"
		args = append(args, "%"+account+"%")
	}
	if password != "" {
		whereSQL += " AND pass LIKE ?"
		args = append(args, "%"+password+"%")
	}
	if school != "" {
		whereSQL += " AND school LIKE ?"
		args = append(args, "%"+school+"%")
	}
	if status != "" {
		whereSQL += " AND status = ?"
		args = append(args, status)
	}
	if project != "" {
		whereSQL += " AND platform = ?"
		args = append(args, project)
	}

	// 查询列表
	var list []LightningOrder
	args = append(args, pageSize, offset)
	err := db.Select(&list, "SELECT id, uid, platform, agg_order_id, sdxy_order_id, user, pass, school, num, distance, run_type, run_rule, pause, status, fees, created_at FROM lc_study_sdorder "+whereSQL+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		sendError(w, "查询出错", 500)
		return
	}

	var total int
	countArgs := args[:len(args)-2] // 移除 LIMIT 和 OFFSET 参数
	_ = db.Get(&total, "SELECT COUNT(*) FROM lc_study_sdorder "+whereSQL, countArgs...)

	sendSuccess(w, map[string]interface{}{
		"records": list,
		"total":   total,
	}, "获取成功")
}

// ---------------------------------------------------------
// 通过密码查询用户信息
// ---------------------------------------------------------
type lightningUserByPasswordForm struct {
	Phone      string `json:"phone" validate:"required"`
	UK         string `json:"uk"`
	Schoolname string `json:"school_name"`
	Password   string `json:"password"`
}

func getUserByPasswordHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Project string                      `json:"project"`
		Form    lightningUserByPasswordForm `json:"form" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	project := CleanStr(req.Project)
	if project == "" {
		project = lightningCampusProjectID
	}
	handleLightningUserByPassword(w, r, project, req.Form)
}

func handleLightningUserByPassword(w http.ResponseWriter, r *http.Request, project string, form lightningUserByPasswordForm) {
	action, err := lightningActionByPlatform(project, "get_user_info_by_password")
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	uk := CleanStr(form.UK)
	if uk == "" {
		uk = form.Phone
	}
	payload := map[string]interface{}{
		"form[phone]":       form.Phone,
		"form[uk]":          uk,
		"form[password]":    form.Password,
		"form[school_name]": form.Schoolname,
	}
	_, data, msg, err := CallLightningJSONData(r.Context(), action, payload)
	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	sendSuccess(w, data, msg)
}

func getUserBycodeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Form struct {
			Phone      string `json:"phone" validate:"required"`
			Code       string `json:"code" validate:"required"`
			Schoolname string `json:"school_name"`
		} `json:"form" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	_, data, msg, err := CallLightningJSONData(r.Context(), "get_user_info_by_code", map[string]interface{}{
		"form[phone]":       req.Form.Phone,
		"form[code]":        req.Form.Code,
		"form[school_name]": req.Form.Schoolname,
	})
	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	sendSuccess(w, data, msg)
}

// ================================
// 闪电运动配置接口
// ================================
const lightningCampusProjectID = "shandian_xdxy"

// LightningConfigItem 闪电运动配置项
type LightningConfigItem struct {
	LightningList []LightningProjectConfig `json:"lightningList"`
}

type LightningProjectConfig struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	BasePrice    decimal.Decimal `json:"basePrice"`
	Announcement string          `json:"announcement"`
}

type lightningFlashRunConfig struct {
	App          string
	ConfigID     string
	OrderIDKey   string
	StudentIDKey string
	AccountKey   string
	FallbackName string
	DisplayName  string
}

type lightningOrderTask struct {
	StartTime string `json:"start_time"`
}

type lightningOrderForm struct {
	ProjectID string               `json:"project_id"`
	UID       string               `json:"uid"`
	StudentID string               `json:"student_id"`
	Phone     string               `json:"phone"`
	UK        string               `json:"uk"`
	Account   string               `json:"account"`
	Password  string               `json:"password"`
	RunType   string               `json:"run_type"`
	RunRuleID string               `json:"run_rule_id"`
	Dis       string               `json:"dis"`
	Repair    bool                 `json:"repair"`
	ZoneID    string               `json:"zone_id"`
	FenceID   string               `json:"fence_id"`
	TaskList  []lightningOrderTask `json:"task_list"`
}

type lightningOrderRequest struct {
	Form lightningOrderForm `json:"form"`
}

type lightningOrderAddResult struct {
	Data        interface{}
	ProjectName string
	Account     string
	RunType     string
	TaskCount   int
	TotalPrice  decimal.Decimal
	NewMoney    decimal.Decimal
}

func getLightningConfigFromDB() (LightningConfigItem, error) {
	configValue, err := GetConfigFromDB("sports_config_shandian")
	if err != nil || configValue == "" {
		return LightningConfigItem{}, fmt.Errorf("未获取到价格配置")
	}

	var item LightningConfigItem
	if err := json.Unmarshal([]byte(configValue), &item); err != nil {
		return LightningConfigItem{}, fmt.Errorf("价格配置解析失败")
	}
	return item, nil
}

func getLightningProjectConfig(projectID string) (LightningProjectConfig, error) {
	config, err := getLightningConfigFromDB()
	if err != nil {
		return LightningProjectConfig{}, err
	}

	for _, item := range config.LightningList {
		if item.ID == projectID {
			return item, nil
		}
	}
	return LightningProjectConfig{}, fmt.Errorf("未找到价格配置")
}

// getLightningConfigHandler 获取闪电运动配置（价格、公告）
func getLightningConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 获取当前用户ID
	uid := mustGetUID(r)

	userAddprice, err := GetUserAddpriceCached(ctx, uid)
	if err != nil || userAddprice <= 0 {
		userAddprice = 1.0
	}

	item, err := getLightningConfigFromDB()
	if err != nil {
		sendSuccess(w, LightningConfigItem{LightningList: []LightningProjectConfig{}}, "获取成功")
		return
	}

	userAddpriceDec := decimal.NewFromFloat(userAddprice)
	for i := range item.LightningList {
		item.LightningList[i].BasePrice = item.LightningList[i].BasePrice.Mul(userAddpriceDec)
	}

	sendSuccess(w, item, "获取成功")
}

// ---------------------------------------------------------
// 闪电运动下单 Handler
// ---------------------------------------------------------
func addLightningOrderHandler(w http.ResponseWriter, r *http.Request) {
	operatorUID := mustGetUID(r)
	ctx := r.Context()

	var req lightningOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if req.Form.ProjectID == "" {
		req.Form.ProjectID = lightningCampusProjectID
	}
	if err := validateLightningOrderForm(req.Form); err != nil {
		sendError(w, err.Error(), 400)
		return
	}

	account := firstNonEmpty(req.Form.Phone, req.Form.Account, req.Form.UK, req.Form.UID, req.Form.StudentID)
	orderKey := "lightning_order:" + req.Form.ProjectID + ":" + strconv.FormatInt(operatorUID, 10) + ":" + account
	resultData, err, _ := lightningSfg.Do(orderKey, func() (interface{}, error) {
		return handleLightningAddOrder(ctx, operatorUID, req.Form)
	})


	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	result := resultData.(lightningOrderAddResult)
	insertLog("闪电运动下单",
		fmt.Sprintf("闪电运动下单成功。项目：%s，账号：%s，跑步类型：%s，跑步次数：%d，扣除金额：-%s元",
			result.ProjectName, result.Account, result.RunType, result.TaskCount, FormatPrice(result.TotalPrice, ctx)),
		result.TotalPrice.Neg(), result.NewMoney, operatorUID)

	sendSuccess(w, result.Data, "下单成功")
}

func validateLightningOrderForm(form lightningOrderForm) error {
	project := CleanStr(form.ProjectID)
	if project == "" {
		return fmt.Errorf("请选择项目")
	}
	if project != lightningCampusProjectID && !isLightningFlashRunProject(project) {
		return fmt.Errorf("暂不支持该项目")
	}
	if CleanStr(form.Phone) == "" {
		return fmt.Errorf("请输入账号")
	}
	if CleanStr(form.RunType) == "" {
		return fmt.Errorf("请选择跑步类型")
	}
	if len(form.TaskList) == 0 {
		return fmt.Errorf("请设置任务时间")
	}
	for _, task := range form.TaskList {
		if CleanStr(task.StartTime) == "" {
			return fmt.Errorf("任务时间不能为空")
		}
	}
	if !isLightningFlashRunProject(project) {
		if CleanStr(form.StudentID) == "" {
			return fmt.Errorf("缺少学生ID")
		}
		if CleanStr(form.RunRuleID) == "" {
			return fmt.Errorf("请选择跑步计划")
		}
		if CleanStr(form.ZoneID) == "" {
			return fmt.Errorf("请选择跑步区域")
		}
		return nil
	}

	if CleanStr(form.Password) == "" {
		return fmt.Errorf("请输入密码")
	}
	if project == "shandian_ydsj" {
		if CleanStr(form.UID) == "" {
			return fmt.Errorf("缺少运动世界用户ID")
		}
		if CleanStr(form.ZoneID) == "" {
			return fmt.Errorf("请选择跑区")
		}
	}
	if project == "shandian_xbd" {
		if CleanStr(form.StudentID) == "" {
			return fmt.Errorf("缺少小步点学生ID")
		}
		if CleanStr(form.FenceID) == "" {
			return fmt.Errorf("请选择围栏")
		}
	}
	distance, err := decimal.NewFromString(form.Dis)
	if err != nil || distance.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("下单公里格式错误")
	}
	return nil
}

func handleLightningAddOrder(ctx context.Context, operatorUID int64, form lightningOrderForm) (lightningOrderAddResult, error) {
	project := CleanStr(form.ProjectID)
	lightningConfig, err := getLightningProjectConfig(project)
	if err != nil {
		return lightningOrderAddResult{}, err
	}

	userAddprice, err := GetUserAddpriceCached(ctx, operatorUID)
	if err != nil || userAddprice <= 0 {
		userAddprice = 1.0
	}

	taskCount := len(form.TaskList)
	totalPrice := lightningConfig.BasePrice.Mul(decimal.NewFromFloat(userAddprice)).Mul(decimal.NewFromInt(int64(taskCount)))
	if isLightningFlashRunProject(project) {
		distance, err := decimal.NewFromString(form.Dis)
		if err != nil || distance.LessThanOrEqual(decimal.Zero) {
			return lightningOrderAddResult{}, fmt.Errorf("下单公里格式错误")
		}
		totalPrice = totalPrice.Mul(distance)
	}
	if err := ensureUserBalanceBeforeUpstream(ctx, operatorUID, totalPrice); err != nil {
		return lightningOrderAddResult{}, err
	}

	action, err := lightningActionByPlatform(project, "add")
	if err != nil {
		return lightningOrderAddResult{}, err
	}
	respStr, _, _, err := CallLightningJSONData(ctx, action, buildLightningAddPayload(project, form))
	if err != nil {
		return lightningOrderAddResult{}, err
	}

	result := lightningOrderAddResult{
		Data:        gjson.Get(respStr, "data").Value(),
		ProjectName: lightningConfig.Name,
		Account:     firstNonEmpty(form.Account, form.Phone, form.UK, form.UID, form.StudentID),
		RunType:     form.RunType,
		TaskCount:   taskCount,
		TotalPrice:  totalPrice,
		NewMoney:    decimal.Zero,
	}

	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		totalPriceStr := FormatPrice(totalPrice, ctx)
		execResult, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
			totalPriceStr, operatorUID, totalPriceStr)
		if err != nil {
			return fmt.Errorf("扣除余额失败")
		}
		rowsAffected, _ := execResult.RowsAffected()
		if rowsAffected == 0 {
			return fmt.Errorf("余额不足")
		}

		var userMoneyRow UserMoneyRow
		if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", operatorUID); err == nil {
			result.NewMoney = userMoneyRow.Money
		}

		if isLightningFlashRunProject(project) {
			account, runType, orderNum, err := insertLightningFlashRunOrder(ctx, tx, project, lightningConfig, form, operatorUID, respStr, totalPrice)
			if err != nil {
				return err
			}
			result.Account = account
			result.RunType = runType
			result.TaskCount = orderNum
			return nil
		}
		account, runType, orderNum, err := insertLightningCampusOrder(ctx, tx, project, form, operatorUID, respStr, totalPrice)
		if err != nil {
			return err
		}
		result.Account = account
		result.RunType = runType
		result.TaskCount = orderNum
		return nil
	})
	if err != nil {
		return lightningOrderAddResult{}, err
	}
	return result, nil
}

func buildLightningAddPayload(project string, form lightningOrderForm) map[string]interface{} {
	payload := map[string]interface{}{}
	if isLightningFlashRunProject(project) {
		account := CleanStr(form.Phone)
		payload["form[uid]"] = form.UID
		payload["form[student_id]"] = form.StudentID
		payload["form[phone]"] = account
		payload["form[uk]"] = firstNonEmpty(form.UK, account)
		payload["form[account]"] = firstNonEmpty(form.Account, account)
		payload["form[password]"] = form.Password
		payload["form[dis]"] = form.Dis
		payload["form[run_type]"] = form.RunType
		payload["form[repair]"] = strconv.FormatBool(form.Repair)
		if project == "shandian_ydsj" {
			payload["form[zone_id]"] = form.ZoneID
		} else {
			payload["form[fence_id]"] = form.FenceID
		}
	} else {
		payload["form[phone]"] = form.Phone
		payload["form[password]"] = form.Password
		payload["form[student_id]"] = form.StudentID
		payload["form[run_type]"] = form.RunType
		payload["form[run_rule_id]"] = form.RunRuleID
		payload["form[dis]"] = form.Dis
		payload["form[zone_id]"] = form.ZoneID
	}
	for i, task := range form.TaskList {
		payload[fmt.Sprintf("form[task_list][%d][start_time]", i)] = task.StartTime
	}
	return payload
}

func insertLightningCampusOrder(ctx context.Context, tx *sqlx.Tx, project string, form lightningOrderForm, operatorUID int64, respStr string, totalPrice decimal.Decimal) (string, string, int, error) {
	orderData := gjson.Get(respStr, "data")
	aggOrderID := CleanStr(orderData.Get("agg_order_id").String())
	sdxyOrderID := CleanStr(orderData.Get("sub_order.sdxy_order_id").String())
	schoolName := CleanStr(orderData.Get("sub_order.student.school.name").String())
	runRuleLabel := CleanStr(orderData.Get("sub_order.run_rule.label").String())
	createdAt := time.Now().Format("2006-01-02 15:04:05")
	fees := FormatPrice(totalPrice, ctx)

	_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_sdorder
		(uid, platform, agg_order_id, sdxy_order_id, user, pass, school, num, distance, run_type, run_rule, fees, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operatorUID,
		project,
		aggOrderID,
		sdxyOrderID,
		CleanStr(form.Phone),
		CleanStr(form.Password),
		schoolName,
		len(form.TaskList),
		CleanStr(form.Dis),
		CleanStr(form.RunType),
		runRuleLabel,
		fees,
		createdAt,
	)
	if err != nil {
		return "", "", 0, fmt.Errorf("订单保存失败")
	}
	return CleanStr(form.Phone), CleanStr(form.RunType), len(form.TaskList), nil
}

func insertLightningFlashRunOrder(ctx context.Context, tx *sqlx.Tx, project string, lightningConfig LightningProjectConfig, form lightningOrderForm, operatorUID int64, respStr string, totalPrice decimal.Decimal) (string, string, int, error) {
	flashRunConfig, err := lightningFlashRunConfigByProject(project)
	if err != nil {
		return "", "", 0, err
	}

	orderData := gjson.Get(respStr, "data")
	subOrder := orderData.Get("sub_order")
	student := subOrder.Get("student")
	if !student.Exists() {
		student = orderData.Get("student")
	}
	schoolInfo := student.Get("school")
	aggOrderID := firstNonEmpty(
		orderData.Get("agg_order_id").String(),
		orderData.Get("order.agg_order_id").String(),
		orderData.Get("order_id").String(),
		orderData.Get("id").String(),
	)
	subOrderID := firstNonEmpty(
		subOrder.Get(flashRunConfig.OrderIDKey).String(),
		subOrder.Get("order_id").String(),
		orderData.Get("sdxy_order_id").String(),
		orderData.Get("order_id").String(),
		aggOrderID,
	)
	if CleanStr(aggOrderID) == "" || CleanStr(subOrderID) == "" {
		return "", "", 0, fmt.Errorf("订单创建成功，但上游未返回完整订单号，请联系管理员")
	}
	var existingID int64
	existsErr := tx.GetContext(ctx, &existingID, "SELECT id FROM lc_study_sdorder WHERE agg_order_id = ? OR sdxy_order_id = ? LIMIT 1", CleanStr(aggOrderID), CleanStr(subOrderID))
	if existsErr == nil {
		return "", "", 0, fmt.Errorf("订单已存在，请勿重复下单")
	}
	if existsErr != sql.ErrNoRows {
		return "", "", 0, fmt.Errorf("订单重复校验失败")
	}

	schoolName := firstNonEmpty(
		func() string {
			if flashRunConfig.App == "sportworld" {
				return subOrder.Get("student.default_zone.name").String()
			}
			return ""
		}(),
		schoolInfo.Get("name").String(),
		orderData.Get("app.name").String(),
		flashRunConfig.FallbackName,
		lightningConfig.Name,
	)
	accountForOrder := firstNonEmpty(
		form.Account,
		formValueByKey(form, flashRunConfig.AccountKey),
		form.Phone,
		form.UK,
		student.Get(flashRunConfig.StudentIDKey).String(),
		orderData.Get("user.nickname").String(),
	)
	orderNum := int(orderData.Get("num").Int())
	if orderNum <= 0 {
		orderNum = len(form.TaskList)
	}
	runType := firstNonEmpty(subOrder.Get("run_type").String(), form.RunType)
	runTypeDisplay := CleanStr(subOrder.Get("run_type_display").String())
	runRuleDisplay := flashRunConfig.DisplayName
	if runTypeDisplay != "" && !strings.Contains(runTypeDisplay, flashRunConfig.DisplayName) {
		runRuleDisplay += "-" + runTypeDisplay
	}
	runRule := firstNonEmpty(
		runRuleDisplay,
		subOrder.Get("run_rule.label").String(),
		orderData.Get("run_rule.label").String(),
		orderData.Get("run_rule").String(),
		lightningConfig.Name,
	)
	pause := 1
	if orderData.Get("pause").Bool() {
		pause = 0
	}
	createdAt := firstNonEmpty(orderData.Get("created").String(), time.Now().Format("2006-01-02 15:04:05"))

	_, err = tx.ExecContext(ctx, `INSERT INTO lc_study_sdorder
		(uid, platform, agg_order_id, sdxy_order_id, user, pass, school, num, distance, run_type, run_rule, pause, status, fees, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		operatorUID,
		project,
		CleanStr(aggOrderID),
		CleanStr(subOrderID),
		CleanStr(accountForOrder),
		CleanStr(form.Password),
		CleanStr(schoolName),
		orderNum,
		CleanStr(form.Dis),
		CleanStr(runType),
		CleanStr(runRule),
		pause,
		"1",
		FormatPrice(totalPrice, ctx),
		createdAt,
	)
	if err != nil {
		return "", "", 0, fmt.Errorf("订单保存失败")
	}
	return CleanStr(accountForOrder), CleanStr(runType), orderNum, nil
}

// ---------------------------------------------------------
// 闪电订单日志：转发到货源 /flash/api.php?act=log
// ---------------------------------------------------------
func getLightningOrderLogHandler(w http.ResponseWriter, r *http.Request) {
	sdxyOrderID := r.URL.Query().Get("sdxy_order_id")
	aggOrderID := r.URL.Query().Get("agg_order_id")
	pageNum := r.URL.Query().Get("page_num")
	pageSize := r.URL.Query().Get("page_size")
	if sdxyOrderID == "" && aggOrderID == "" {
		sendError(w, "id 不能为空", 400)
		return
	}
	if pageNum == "" {
		pageNum = "1"
	}
	if pageSize == "" {
		pageSize = "10"
	}

	ctx := r.Context()

	// 查询订单是否存在
	var orderRow struct {
		ID          int
		UID         int64
		Platform    string
		AggOrderID  string `db:"agg_order_id"`
		SdxyOrderID string `db:"sdxy_order_id"`
	}
	var err error
	if sdxyOrderID != "" {
		err = db.GetContext(ctx, &orderRow, "SELECT id, uid, platform, agg_order_id, sdxy_order_id FROM lc_study_sdorder WHERE sdxy_order_id = ?", sdxyOrderID)
	} else {
		err = db.GetContext(ctx, &orderRow, "SELECT id, uid, platform, agg_order_id, sdxy_order_id FROM lc_study_sdorder WHERE agg_order_id = ?", aggOrderID)
	}
	if err != nil {
		sendError(w, "订单不存在", 400)
		return
	}
	if sdxyOrderID == "" {
		sdxyOrderID = orderRow.SdxyOrderID
	}
	if aggOrderID == "" {
		aggOrderID = orderRow.AggOrderID
	}

	// 检查权限：只有管理员或有权限的用户可以查看
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")
	if !isAdmin && orderRow.UID != operatorUID {
		sendError(w, "无权限操作该订单", 403)
		return
	}

	action, err := lightningActionByPlatform(orderRow.Platform, "log")
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	_, data, msg, err := CallLightningJSONData(ctx, action, map[string]interface{}{
		"sdxy_order_id": sdxyOrderID,
		"agg_order_id":  aggOrderID,
		"page_num":      pageNum,
		"page_size":     pageSize,
	})
	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	sendSuccess(w, data, msg)
}

// 修改跑步任务时间
// ---------------------------------------------------------
func changeTaskTimeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunTaskID   string `json:"run_task_id" validate:"required"`
		SdxyOrderID string `json:"sdxy_order_id" validate:"required"`
		StartTime   string `json:"start_time" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	ctx := r.Context()

	// 使用 singleflight 防抖，Key: sdxy_order_id
	resultData, err, _ := lightningSfg.Do("lightning_changetime:"+req.SdxyOrderID, func() (interface{}, error) {
		// ========================
		// 1. 查询订单信息及权限检查
		// ========================
		var orderRow struct {
			ID       int
			UID      int64
			Platform string
		}
		err := db.GetContext(ctx, &orderRow, "SELECT id, uid, platform FROM lc_study_sdorder WHERE sdxy_order_id = ?", req.SdxyOrderID)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}

		// 检查权限：只有管理员或有权限的用户可以修改
		operatorUID := mustGetUID(r)
		userInfo, _ := queryUserInfoByUID(operatorUID)
		roles := userInfo["roles"]
		isAdmin := hasRole(roles, "role_admin")
		if !isAdmin && orderRow.UID != operatorUID {
			return nil, fmt.Errorf("无权限操作该订单")
		}

		action, err := lightningActionByPlatform(orderRow.Platform, "change_task_time")
		if err != nil {
			return nil, err
		}
		_, data, msg, err := CallLightningJSONData(ctx, action, map[string]interface{}{
			"run_task_id":   req.RunTaskID,
			"sdxy_order_id": req.SdxyOrderID,
			"start_time":    req.StartTime,
		})
		if err != nil {
			return nil, err
		}

		return map[string]interface{}{
			"data": data,
			"msg":  msg,
		}, nil
	})


	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	resMap := resultData.(map[string]interface{})
	sendSuccess(w, resMap["data"], resMap["msg"].(string))
}

func delaytaskHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Aggorderid string `json:"agg_order_id" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	ctx := r.Context()
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	// 使用 singleflight 防抖，Key: agg_order_id
	resultData, err, _ := lightningSfg.Do("lightning_delay:"+req.Aggorderid, func() (interface{}, error) {
		// ========================
		// 1. 查询订单状态
		// ========================
		var orderRow struct {
			ID       int
			UID      int64
			Platform string
			Status   int
		}
		err := db.GetContext(ctx, &orderRow, "SELECT id, uid, platform, status FROM lc_study_sdorder WHERE agg_order_id = ?", req.Aggorderid)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}
		if !isAdmin && orderRow.UID != operatorUID {
			return nil, fmt.Errorf("无权限操作该订单")
		}

		// 检查订单状态：只有 status 为 3 或 4 时才能延期
		if orderRow.Status != 3 && orderRow.Status != 4 {
			return nil, fmt.Errorf("当前订单状态不允许延期")
		}

		action, err := lightningActionByPlatform(orderRow.Platform, "delay_task")
		if err != nil {
			return nil, err
		}
		_, data, msg, err := CallLightningJSONData(ctx, action, map[string]interface{}{
			"agg_order_id": req.Aggorderid,
		})
		if err != nil {
			return nil, err
		}

		// API成功后更新订单状态为 1
		_, _ = db.ExecContext(ctx, "UPDATE lc_study_sdorder SET status = 1 WHERE agg_order_id = ?", req.Aggorderid)

		return map[string]interface{}{
			"data": data,
			"msg":  msg,
		}, nil
	})


	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	resMap := resultData.(map[string]interface{})
	sendSuccess(w, resMap["data"], resMap["msg"].(string))
}

func changestatusHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Aggorderid string `json:"agg_order_id" validate:"required"`
		Status     string `json:"status" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	ctx := r.Context()

	// 使用 singleflight 防抖，Key: agg_order_id + status
	resultData, err, _ := lightningSfg.Do("lightning_changestatus:"+req.Aggorderid+":"+req.Status, func() (interface{}, error) {
		// ========================
		// 1. 查询订单信息及权限检查
		// ========================
		var orderRow struct {
			ID       int
			UID      int64
			Platform string
		}
		err := db.GetContext(ctx, &orderRow, "SELECT id, uid, platform FROM lc_study_sdorder WHERE agg_order_id = ?", req.Aggorderid)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}
		if isLightningFlashRunProject(orderRow.Platform) {
			return nil, fmt.Errorf("该项目不支持修改跑步状态")
		}

		// 检查权限：只有管理员或有权限的用户可以操作
		operatorUID := mustGetUID(r)
		userInfo, _ := queryUserInfoByUID(operatorUID)
		roles := userInfo["roles"]
		isAdmin := hasRole(roles, "role_admin")
		if !isAdmin && orderRow.UID != operatorUID {
			return nil, fmt.Errorf("无权限操作该订单")
		}

		_, data, msg, err := CallLightningJSONData(ctx, "pause", map[string]interface{}{
			"agg_order_id": req.Aggorderid,
			"pause":        req.Status,
		})
		if err != nil {
			return nil, err
		}

		// 成功后更新本地订单
		_, _ = db.ExecContext(ctx, "UPDATE lc_study_sdorder SET pause = ? WHERE agg_order_id = ?", req.Status, req.Aggorderid)

		return map[string]interface{}{
			"data": data,
			"msg":  msg,
		}, nil
	})


	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	resMap := resultData.(map[string]interface{})
	sendSuccess(w, resMap["data"], resMap["msg"].(string))
}

func refundHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Aggorderid string `json:"agg_order_id" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	ctx := r.Context()
	operatorUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(operatorUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	// 使用 singleflight 防抖，Key: agg_order_id
	resultData, err, _ := lightningSfg.Do("lightning_refund:"+req.Aggorderid, func() (interface{}, error) {
		// ========================
		// 1. 查询订单信息
		// ========================
		var orderRow struct {
			ID       int
			UID      int64
			Platform string
			Status   int
			Fees     string
		}
		err := db.GetContext(ctx, &orderRow, "SELECT id, uid, platform, status, fees FROM lc_study_sdorder WHERE agg_order_id = ?", req.Aggorderid)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}
		if !isAdmin && orderRow.UID != operatorUID {
			return nil, fmt.Errorf("无权限操作该订单")
		}

		// 检查是否已退款（status = 5 表示已退款）
		if orderRow.Status == 5 {
			return nil, fmt.Errorf("订单已退款，请勿重复操作")
		}

		// ========================
		// 2. 强制使用缓存获取用户加价（err 必须兜底：否则缓存抖动时 addprice=0，
		//    unitPrice=0 → 退款 0 元，但订单仍会被标记已退款，用户的钱直接消失）
		// ========================
		userAddprice, err := GetUserAddpriceCached(ctx, orderRow.UID)
		if err != nil || userAddprice <= 0 {
			userAddprice = 1.0
		}

		// ========================
		// 3. 准备退款所需的配置/价格（前置到调上游退款之前）
		// 关键：上游 refund 一旦成功，次数就被扣掉、无法回退。若把配置读取放在
		// refund 之后，一旦 getLightningProjectConfig 失败就会出现"上游已退、本地
		// 未退"，用户重试时已无剩余次数 → 钱永久卡死。故配置读取必须在 refund 之前。
		// ========================
		adapter := NewLightningPlatformAdapter()
		action, err := lightningActionByPlatform(orderRow.Platform, "refund")
		if err != nil {
			return nil, err
		}

		projectID := CleanStr(orderRow.Platform)
		if projectID == "" {
			projectID = lightningCampusProjectID
		}
		lightningConfig, err := getLightningProjectConfig(projectID)
		if err != nil {
			return nil, err
		}
		userAddpriceDec := decimal.NewFromFloat(userAddprice)
		unitPriceDec := lightningConfig.BasePrice.Mul(userAddpriceDec)

		// ========================
		// 4. 配置就绪后才调外部退款 API
		// ========================
		respStr, err := adapter.DoJSON(ctx, action, map[string]interface{}{
			"agg_order_id": req.Aggorderid,
		})
		if err != nil {
			return nil, err
		}

		// 获取退款次数 cnt
		cnt := adapter.ParseRefundCount(respStr)
		if cnt <= 0 {
			return nil, fmt.Errorf("没有剩余次数")
		}

		// 高精度计算：单价 * 退款次数
		cntDec := decimal.NewFromInt(int64(cnt))
		refundAmountDec := unitPriceDec.Mul(cntDec)
		refundAmountStr := FormatPrice(refundAmountDec, ctx)

		// ========================
		// 6. 强事务退款
		// ========================
		var newMoney string
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			// 6.1 退还余额（带条件判断）
			result, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?",
				refundAmountStr, orderRow.UID)
			if err != nil {
				return fmt.Errorf("退还余额失败")
			}
			rowsAffected, _ := result.RowsAffected()
			if rowsAffected == 0 {
				return fmt.Errorf("退还余额失败")
			}

			// 6.2 查询退款后余额
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", orderRow.UID).Scan(&newMoney); err != nil {
				newMoney = "0"
			}

			// 6.3 更新订单状态为 5（已退款）
			_, err = tx.Exec("UPDATE lc_study_sdorder SET status = 5 WHERE agg_order_id = ?", req.Aggorderid)
			if err != nil {
				return fmt.Errorf("更新订单状态失败")
			}

			return nil
		})

		if err != nil {
			return nil, err
		}

		// 记录资金日志（insertLog 本身已是异步，无需再套 go func）
		newMoneyDec, _ := decimal.NewFromString(newMoney)
		insertLog("闪电运动退款",
			fmt.Sprintf("闪电运动退款成功。订单号：%d，退款次数：%d，退款金额：+%s元",
				orderRow.ID, cnt, refundAmountStr),
			refundAmountDec, newMoneyDec, orderRow.UID)

		// 返回上游数据及新余额和日志所需的参数
		return map[string]interface{}{
			"cnt": cnt,
		}, nil
	})


	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	resMap := resultData.(map[string]interface{})
	sendSuccess(w, resMap, "退款成功")
}

func addlightningticketHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var req struct {
		OrderID int    `json:"order_id" validate:"required,gt=0"`
		Title   string `json:"title" validate:"required"`
		Content string `json:"content" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	ticketID := GenerateOrderID()

	// 插入工单到 lc_study_tickets 表
	_, err := db.Exec(`INSERT INTO lc_study_tickets (id, uid, order_id, title, content, answer, status, created_at) VALUES (?, ?, ?, ?, ?, '', 0, ?)`,
		ticketID,
		uid,
		req.OrderID,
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

func sendlightningcodeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Form struct {
			Phone string `json:"phone" validate:"required"`
		} `json:"form" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}

	_, data, msg, err := CallLightningJSONData(r.Context(), "send_code", map[string]interface{}{
		"form[phone]": req.Form.Phone,
	})
	if err != nil {
		sendLightningUpstreamError(w, err)
		return
	}

	sendSuccess(w, data, msg)
}

func lightningFlashRunConfigByProject(project string) (lightningFlashRunConfig, error) {
	switch project {
	case "shandian_ydsj":
		return lightningFlashRunConfig{
			App:          "sportworld",
			ConfigID:     "shandian_ydsj",
			OrderIDKey:   "ydsjxy_order_id",
			StudentIDKey: "uid",
			AccountKey:   "uk",
			FallbackName: "运动世界校园",
			DisplayName:  "运动世界",
		}, nil
	case "shandian_xbd":
		return lightningFlashRunConfig{
			App:          "xiaobudian",
			ConfigID:     "shandian_xbd",
			OrderIDKey:   "xbd_order_id",
			StudentIDKey: "student_id",
			AccountKey:   "phone",
			FallbackName: "小步点",
			DisplayName:  "小步点",
		}, nil
	default:
		return lightningFlashRunConfig{}, fmt.Errorf("暂不支持该项目")
	}
}

func lightningFlashRunAction(app, suffix string) string {
	return app + "_" + suffix
}

func isLightningFlashRunProject(project string) bool {
	switch CleanStr(project) {
	case "shandian_ydsj", "shandian_xbd":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if cleaned := CleanStr(value); cleaned != "" {
			return cleaned
		}
	}
	return ""
}

func lightningActionByPlatform(platform, defaultAction string) (string, error) {
	switch CleanStr(platform) {
	case "", lightningCampusProjectID:
		return defaultAction, nil
	case "shandian_ydsj", "shandian_xbd":
		flashRunConfig, err := lightningFlashRunConfigByProject(platform)
		if err != nil {
			return "", err
		}
		return lightningFlashRunAction(flashRunConfig.App, defaultAction), nil
	default:
		return "", fmt.Errorf("暂不支持该项目")
	}
}

func formValueByKey(form lightningOrderForm, key string) string {
	switch key {
	case "uid":
		return form.UID
	case "student_id":
		return form.StudentID
	case "uk":
		return form.UK
	case "phone":
		return form.Phone
	case "account":
		return form.Account
	default:
		return ""
	}
}

// ---------------------------------------------------------
