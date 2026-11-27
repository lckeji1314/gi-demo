package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// validateDomainAndGetUID 验证请求域名是否绑定了商城，并返回对应的 uid
// 返回值：uid（字符串），isValid（是否有效），error（错误信息）
func validateDomainAndGetUID(w http.ResponseWriter, r *http.Request) (string, bool) {
	// 获取请求的 Host（域名）
	host := r.Host
	if idx := strings.Index(host, ":"); idx != -1 {
		host = host[:idx]
	}

	// 域名格式校验：防止注入和非法字符
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || len(host) > 253 {
		sendError(w, "域名格式错误", 400)
		return "", false
	}
	// 只允许字母、数字、点、连字符
	for _, c := range host {
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '-') {
			sendError(w, "域名包含非法字符", 400)
			return "", false
		}
	}
	// 防止空标签和连续点
	if strings.Contains(host, "..") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") || strings.HasPrefix(host, "-") || strings.HasSuffix(host, "-") {
		sendError(w, "域名格式错误", 400)
		return "", false
	}

	// 查询域名绑定的 uid（精确匹配，防止子域名绕过）
	type mallStoreRow struct {
		UID         int64  `db:"uid"`
		Storedomain string `db:"storedomain"`
	}
	var row mallStoreRow
	err := db.GetContext(r.Context(), &row,
		`SELECT uid, storedomain FROM lc_study_user WHERE storedomain = ? LIMIT 1`, host)
	if err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "商城不存在", 403)
			return "", false
		}
		sendError(w, "域名校验失败", 500)
		return "", false
	}

	// 二次验证：确保返回的域名与请求域名完全一致
	if row.Storedomain != host {
		sendError(w, "域名验证失败", 403)
		return "", false
	}

	return strconv.FormatInt(row.UID, 10), true
}

// initshopHandler 获取商城初始化配置
// GET /api/shop/init
// 根据请求域名查询商城配置，返回站点名称、公告、支付配置等信息
func initshopHandler(w http.ResponseWriter, r *http.Request) {
	// 获取请求的 Host（域名）
	host := r.Host
	// 去掉端口号（如果有的话）
	if idx := strings.Index(host, ":"); idx != -1 {
		host = host[:idx]
	}

	// 从数据库查询商城配置（根据域名查询 storedomain）
	type mallStoreRow struct {
		UID         int64  `db:"uid"`
		Touristdata string `db:"touristdata"`
		Paydata     string `db:"paydata"`
		Storedomain string `db:"storedomain"`
	}

	var row mallStoreRow
	err := db.GetContext(r.Context(), &row,
		`SELECT uid, touristdata, paydata, storedomain FROM lc_study_user 
		 WHERE storedomain = ? LIMIT 1`, host)

	// 商城不存在（域名未绑定或用户不存在）
	if err != nil {
		if err == sql.ErrNoRows {
			// 返回商城不存在的响应
			sendError(w, "商城不存在", 404)
			return
		}
		// 数据库查询出错
		sendError(w, "获取商城配置失败", 500)
		return
	}

	// 解析基本信息（touristdata）
	type MallBasicInfo struct {
		MallName       string `json:"mall_name"`
		MallNotice     string `json:"mall_notice"`
		ShowFakeOrders int    `json:"show_fake_orders"`
	}
	basic := MallBasicInfo{}
	if row.Touristdata != "" {
		_ = json.Unmarshal([]byte(row.Touristdata), &basic)
	}

	// 解析支付配置（paydata）
	type PayConfig struct {
		IsAlipay int `json:"pay_alipay"`
		IsWxpay  int `json:"pay_wxpay"`
		IsQqpay  int `json:"pay_qqpay"`
	}
	payCfg := PayConfig{}
	if row.Paydata != "" {
		_ = json.Unmarshal([]byte(row.Paydata), &payCfg)
	}

	// 构造返回数据
	type Data struct {
		Uid            string    `json:"uid"`
		SiteName       string    `json:"siteName"`
		Notice         string    `json:"notice"`
		PayConfig      PayConfig `json:"payConfig"`
		ShowFakeOrders int       `json:"showFakeOrders"`
	}

	siteName := basic.MallName
	if siteName == "" {
		siteName = "大学生商城"
	}

	// 返回成功响应
	sendSuccess(w, Data{
		Uid:            strconv.FormatInt(row.UID, 10),
		SiteName:       siteName,
		Notice:         basic.MallNotice,
		PayConfig:      payCfg,
		ShowFakeOrders: basic.ShowFakeOrders,
	}, "获取成功")
}

func listshopHandler(w http.ResponseWriter, r *http.Request) {
	// 校验域名并获取绑定的 uid
	bindUID, valid := validateDomainAndGetUID(w, r)
	if !valid {
		return
	}

	// 使用 JSON 格式接收参数
	var payload struct {
		Uid     string `json:"uid"`
		Page    int    `json:"page"`
		Keyword string `json:"keyword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	// 获取请求参数 uid
	if payload.Uid == "" {
		sendError(w, "缺少uid参数", 400)
		return
	}

	// 关键安全校验：前端传入的 uid 必须与域名绑定的 uid 一致
	if bindUID != payload.Uid {
		sendError(w, "非法请求：uid 与域名不匹配", 403)
		return
	}

	// 定义返回的商品结构体
	type GoodsItem struct {
		Cid               string  `json:"cid"`
		Sort              int     `json:"sort"`
		Sales             int     `json:"sales"`
		AgentClassName    string  `db:"agent_class_name"`    // 对应 agent_class_name ✅ 必须写对
		AgentClassPrice   float64 `db:"agent_class_price"`   // 对应 agent_class_price
		AgentClassContent string  `db:"agent_class_content"` // 对应 agent_class_content
		AgentClassImage   string  `db:"agent_class_image"`   // 对应 agent_class_image
	}

	// 查询 lc_study_user_class 表中 uid 对应且 agent_class_status=1 的所有商品
	query := `SELECT
		cid,
		sort,
		sales,
		agent_class_name,
		agent_class_price,
		agent_class_content,
		agent_class_image
	FROM lc_study_user_class
	WHERE uid = ? AND agent_class_status = 1
	ORDER BY sort ASC`

	var goodsList []GoodsItem
	err := db.SelectContext(r.Context(), &goodsList, query, payload.Uid)
	if err != nil {
		sendError(w, "查询商品列表失败", 500)
		return
	}

	// 如果没有数据，返回空数组
	if goodsList == nil {
		goodsList = []GoodsItem{}
	}

	// 返回成功响应
	sendSuccess(w, goodsList, "获取成功")
}

// ================================================================
// 商城支付订单表结构
// ================================================================

// MallPayOrder 商城支付订单
type MallPayOrder struct {
	ID          int64           `db:"id"`
	OutTradeNo  string          `db:"out_trade_no"`
	TradeNo     sql.NullString  `db:"trade_no"`
	Uid         int64           `db:"uid"`
	Amount      decimal.Decimal `db:"amount"`
	DeductMoney decimal.Decimal `db:"deduct_money"`
	Status      int             `db:"status"`
	PayType     sql.NullString  `db:"pay_type"`
	PayTime     sql.NullTime    `db:"pay_time"`
	AddTime     time.Time       `db:"add_time"`
}

// MallPayOrderRow 查询返回的行结构
type MallPayOrderRow struct {
	ID          int64  `db:"id"`
	OutTradeNo  string `db:"out_trade_no"`
	TradeNo     string `db:"trade_no"`
	Uid         int64  `db:"uid"`
	Amount      string `db:"amount"`
	DeductMoney string `db:"deduct_money"`
	Status      int    `db:"status"`
	PayType     string `db:"pay_type"`
	PayTime     string `db:"pay_time"`
	AddTime     string `db:"add_time"`
}

// ================================================================
// 商城查课接口 POST /api/shop/check
// ================================================================

func mallCheckCourseHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Uid      string `json:"uid"`
		Cid      string `json:"cid"`
		School   string `json:"school"`
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if strings.TrimSpace(payload.Cid) == "" {
		sendError(w, "商品ID不能为空", 400)
		return
	}
	if strings.TrimSpace(payload.Account) == "" {
		sendError(w, "账号不能为空", 400)
		return
	}
	if strings.TrimSpace(payload.Password) == "" {
		sendError(w, "密码不能为空", 400)
		return
	}

	// 校验域名并获取绑定的 uid
	bindUID, valid := validateDomainAndGetUID(w, r)
	if !valid {
		return
	}
	// 安全校验
	if bindUID != payload.Uid {
		sendError(w, "非法请求", 403)
		return
	}

	// 查询 lc_study_user_class 表获取商品信息
	var userClassRow struct {
		ID               int64  `db:"id"`
		AgentClassName   string `db:"agent_class_name"`
		AgentClassPrice  string `db:"agent_class_price"`
		AgentClassStatus int    `db:"agent_class_status"`
		Cid              string `db:"cid"`
	}
	err := db.GetContext(r.Context(), &userClassRow,
		`SELECT id, cid, agent_class_name, agent_class_price, agent_class_status 
		 FROM lc_study_user_class WHERE uid = ? AND cid = ? LIMIT 1`,
		bindUID, payload.Cid)
	if err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "商品不存在", 400)
			return
		}
		sendError(w, "查询商品失败", 500)
		return
	}
	// 检查商品是否上架
	if userClassRow.AgentClassStatus != 1 {
		sendError(w, "商品已下架", 400)
		return
	}

	// 通过 cid 查询 class 表获取查询平台信息
	classCid, _ := strconv.ParseInt(userClassRow.Cid, 10, 64)
	classInfo, ok := GetClassByCid(classCid)
	if !ok || classInfo.Queryplat == "" {
		sendError(w, "未找到对应的商品信息，请检查商品id是否正确", 400)
		return
	}

	actionValue := "query_course"
	tplPtr, err := GetTemplateCached(classInfo.Queryplat, actionValue)
	if err != nil || tplPtr == nil {
		sendError(w, "没有找到接口", 400)
		return
	}
	tpl := *tplPtr

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), classInfo.Queryplat)
	if err != nil || huoyuanRow == nil {
		sendError(w, "没有找到接口", 400)
		return
	}

	huoyuan := map[string]interface{}{
		"pt":     huoyuanRow.Pt,
		"name":   huoyuanRow.Name,
		"user":   huoyuanRow.User,
		"pass":   huoyuanRow.Pass,
		"status": huoyuanRow.Status,
		"hid":    strconv.FormatInt(huoyuanRow.ID, 10),
	}
	baseURL := huoyuanRow.URL

	school := strings.TrimSpace(payload.School)
	if school == "" {
		school = "自动识别"
	}
	account := strings.TrimSpace(payload.Account)
	password := strings.TrimSpace(payload.Password)

	cb := &ContextBundle{
		Huoyuan:  huoyuan,
		Order:    map[string]interface{}{},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}
	cb.Input["raw"] = fmt.Sprintf("%s %s %s", school, account, password)
	cb.Input["school"] = school
	cb.Input["account"] = account
	cb.Input["password"] = password
	cb.Input["noun"] = classInfo.Getnoun

	res, err := ExecTemplate(r.Context(), &tpl, baseURL, cb)
	if err != nil {
		sendUpstreamError(w, err, "执行失败", 500)
		return
	}

	respStr := res["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	code := -1
	var msg string
	var mappedData interface{}

	_, extMsg, extData := ParseAPIResponse(respStr, respMapCfg, cb)
	msg = extMsg

	if codeStr, ok := extData["code"]; ok && codeStr != "" {
		if parsed, err := strconv.Atoi(codeStr); err == nil {
			code = parsed
		}
	}

	if respMapCfg != nil && respMapCfg.Map != nil {
		if dataPath, ok := respMapCfg.Map["data"]; ok {
			mappedData = gjsonGet(respStr, dataPath)
		}
	}

	msg = sanitizeMessage(msg)

	successVal := ""
	if respMapCfg != nil && respMapCfg.SuccessValue != nil {
		successVal = fmt.Sprintf("%v", respMapCfg.SuccessValue)
	}
	apiSuccess := strings.TrimSpace(strconv.Itoa(code)) == strings.TrimSpace(successVal)

	// 记录日志（标题是商城查课）
	uidInt, _ := strconv.ParseInt(bindUID, 10, 64)
	var userInfo struct {
		Money float64 `db:"money"`
	}
	if uidInt != 0 {
		_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", uidInt)
	}
	rem := decimal.NewFromFloat(userInfo.Money)
	userinfoStr := fmt.Sprintf("%s %s %s", school, account, password)
	_ = insertLog("商城查课", fmt.Sprintf("%s-商城查课信息：%s", userClassRow.AgentClassName, userinfoStr), decimal.Zero, rem, uidInt)

	if apiSuccess {
		sendSuccess(w, mappedData, msg)
	} else {
		sendError(w, firstNonEmpty(msg, "查询失败"), 500)
	}
}

// ================================================================
// 商城下单接口 POST /api/shop/create
// ================================================================

func mallCreateOrderHandler(w http.ResponseWriter, r *http.Request) {
	var rawPayload map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&rawPayload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	cidRaw, ok := rawPayload["cid"]
	if !ok || cidRaw == nil || fmt.Sprintf("%v", cidRaw) == "" {
		sendError(w, "商品ID不能为空", 400)
		return
	}
	cidVal, _ := strconv.ParseInt(fmt.Sprintf("%v", cidRaw), 10, 64)

	uidRaw, ok := rawPayload["uid"]
	if !ok || uidRaw == nil {
		sendError(w, "用户ID不能为空", 400)
		return
	}
	uidVal, _ := strconv.ParseInt(fmt.Sprintf("%v", uidRaw), 10, 64)

	school := CleanStr(rawPayload["school"])
	account := CleanStr(rawPayload["account"])
	password := CleanStr(rawPayload["password"])
	if school == "" || account == "" || password == "" {
		sendError(w, "账号信息不完整", 400)
		return
	}

	coursesRaw, ok := rawPayload["courses"].([]interface{})
	if !ok || len(coursesRaw) == 0 {
		sendError(w, "课程信息不能为空", 400)
		return
	}

	// 防抖
	debounceKey := "mall_order_create:" + strconv.FormatInt(uidVal, 10)
	result, shared, err := DoWithDebounce(debounceKey, func() (interface{}, error) {
		var userClassRow struct {
			ID               int64           `db:"id"`
			AgentClassName   string          `db:"agent_class_name"`
			AgentClassPrice  decimal.Decimal `db:"agent_class_price"`
			AgentClassStatus int             `db:"agent_class_status"`
			Cid              string          `db:"cid"`
		}
		err := db.GetContext(r.Context(), &userClassRow,
			`SELECT id, cid, agent_class_name, agent_class_price, agent_class_status 
			 FROM lc_study_user_class WHERE uid = ? AND cid = ? LIMIT 1`, uidVal, cidVal)
		if err != nil {
			return nil, fmt.Errorf("商品不存在或查询失败")
		}
		if userClassRow.AgentClassStatus != 1 {
			return nil, fmt.Errorf("商品已下架")
		}

		classCid, _ := strconv.ParseInt(userClassRow.Cid, 10, 64)
		classInfo, ok := GetClassByCid(classCid)
		if !ok {
			return nil, fmt.Errorf("商品配置信息不存在")
		}

		// ====== 【核心精简】直接调用终极算价函数获取成本价 ======
		// 自动融合了：密价拦截、用户等级加价、原价计算、全局精度截断
		costPrice, err := GetFinalProductPrice(r.Context(), uidVal, classCid)
		if err != nil || costPrice.IsZero() {
			return nil, fmt.Errorf("商品成本价获取失败: %v", err)
		}
		// =======================================================

		fenleiVal := int64(0)
		if classInfo.Fenlei != "" {
			fenleiVal, _ = strconv.ParseInt(classInfo.Fenlei, 10, 64)
		}

		sellingPrice := userClassRow.AgentClassPrice

		// ===============================================================
		// 【核心修复】：计算订单总价
		// ===============================================================
		totalCourses := int64(len(coursesRaw))
		totalSellingPrice := sellingPrice.Mul(decimal.NewFromInt(totalCourses))
		totalCostPrice := costPrice.Mul(decimal.NewFromInt(totalCourses))

		// 余额校验
		var userInfo struct {
			Money string `db:"money"`
		}
		if err := db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", uidVal); err != nil {
			return nil, fmt.Errorf("查询用户余额失败")
		}
		curMoney, _ := DecimalFromString(userInfo.Money)
		if curMoney.LessThan(totalSellingPrice) {
			return nil, fmt.Errorf("余额不足")
		}

		type CourseItem struct {
			Kcid string
			Name string
		}
		courses := make([]CourseItem, 0, len(coursesRaw))
		for _, c := range coursesRaw {
			if cm, ok := c.(map[string]interface{}); ok {
				courses = append(courses, CourseItem{Kcid: CleanStr(cm["id"]), Name: CleanStr(cm["name"])})
			}
		}

		// 【核心修复】：生成唯一的一个主支付单号 (Master Trade No)
		masterOutTradeNo := GenerateOrderID()

		nowStr := time.Now().Format("2006-01-02 15:04:05")
		nounStr := classInfo.Noun
		ptnameStr := classInfo.Name

		// 开启事务
		txErr := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {

			// 1. 【核心修复】插入仅仅一条支付总单，金额为多门课的总和
			_, err := tx.Exec(`INSERT INTO lc_study_mall_pay_order 
				(out_trade_no, uid, amount, deduct_money, status, add_time) 
				VALUES (?, ?, ?, ?, ?, ?)`,
				masterOutTradeNo, uidVal, DecimalToString(totalSellingPrice), DecimalToString(totalCostPrice), 0, time.Now())
			if err != nil {
				return fmt.Errorf("支付总单创建失败: %w", err)
			}

			// 2. 预编译子订单插入
			insertStmt, err := tx.Prepare(`INSERT INTO lc_study_order 
				(oid, out_trade_no, uid, cid, fenlei, hid, ptname, school, ` + "`user`" + `, ` + "`pass`" + `, kcid, kcname, cost, selling_price, noun, addtime, dockstatus, status, type, remarks) 
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
			if err != nil {
				return fmt.Errorf("子单预编译失败")
			}
			defer insertStmt.Close()

			for _, c := range courses {
				// 每门课有独立的 oid，但共享一个 out_trade_no (合并支付)
				subOid := GenerateOrderID()
				costStr := DecimalToString(costPrice)
				sellingStr := DecimalToString(sellingPrice)
				kcname := cleanKcname(c.Name)

				_, err = insertStmt.Exec(subOid, masterOutTradeNo, uidVal, classCid, fenleiVal, classInfo.Docking, ptnameStr,
					school, account, password, c.Kcid, kcname, costStr, sellingStr,
					nounStr, nowStr, 8, "待支付", 1, "")
				if err != nil {
					return fmt.Errorf("子订单创建失败")
				}

				unit := getPriceUnit()
				_ = insertLog("商城下单", fmt.Sprintf("%s %s %s %s 待扣 -%s%s ", ptnameStr, school, account, c.Name, sellingStr, unit),
					sellingPrice.Neg(), curMoney, uidVal)
			}
			return nil
		})

		if txErr != nil {
			return nil, txErr
		}

		// 返回主支付单号给前端发起支付
		return map[string]interface{}{
			"out_trade_no": masterOutTradeNo,
			"total":        DecimalToString(totalSellingPrice),
		}, nil
	})

	if err != nil {
		if shared {
			sendError(w, "请求处理中，请勿重复点击", 429)
			return
		}
		errMsg := fmt.Sprintf("%v", err)
		if strings.Contains(errMsg, "余额不足") {
			sendError(w, errMsg, 402)
			return
		}
		sendError(w, errMsg, 500)
		return
	}

	sendSuccess(w, result, "下单成功")
}

// ================================================================
// 商城订单查询接口 POST /api/shop/query
// ================================================================

func mallQueryOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Uid      string `json:"uid"`
		Username string `json:"username"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if strings.TrimSpace(payload.Username) == "" {
		sendError(w, "查询内容不能为空", 400)
		return
	}

	// 校验域名并获取绑定的 uid
	bindUID, valid := validateDomainAndGetUID(w, r)
	if !valid {
		return
	}
	// 安全校验
	if bindUID != payload.Uid {
		sendError(w, "非法请求", 403)
		return
	}

	uidInt, _ := strconv.ParseInt(bindUID, 10, 64)

	// 查询订单
	query := `SELECT oid, uid, ptname, school, ` + "`user`" + `, kcname, 
		DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') as addtime, status, process, remarks
		FROM lc_study_order 
		WHERE uid = ? AND ` + "`user`" + ` = ?
		ORDER BY oid DESC LIMIT 50`

	searchKey := payload.Username
	var rows []struct {
		Oid     string `db:"oid"`
		Uid     int64  `db:"uid"`
		Ptname  string `db:"ptname"`
		School  string `db:"school"`
		User    string `db:"user"`
		Kcname  string `db:"kcname"`
		Addtime string `db:"addtime"`
		Status  string `db:"status"`
		Process string `db:"process"`
		Remarks string `db:"remarks"`
	}

	err := db.SelectContext(r.Context(), &rows, query, uidInt, searchKey)
	if err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	// 转换为响应格式
	orders := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		orders = append(orders, map[string]interface{}{
			"id":      row.Oid,
			"kcname":  row.Kcname,
			"status":  row.Status,
			"school":  row.School,
			"ptname":  row.Ptname,
			"user":    row.User,
			"process": row.Process,
			"remarks": row.Remarks,
			"addtime": row.Addtime,
		})
	}

	sendSuccess(w, orders, "查询成功")
}

// ================================================================
// 商城支付接口 POST /api/shop/pay/get-url
// ================================================================
func mallPayGetUrlHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Uid        string `json:"uid"`
		OutTradeNo string `json:"out_trade_no"`
		Type       string `json:"type"`
		ReturnUrl  string `json:"return_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if payload.OutTradeNo == "" || payload.Type == "" {
		sendError(w, "参数不完整", 400)
		return
	}

	bindUID, valid := validateDomainAndGetUID(w, r)
	if !valid {
		return
	}
	if bindUID != payload.Uid {
		sendError(w, "非法请求", 403)
		return
	}
	uidInt, _ := strconv.ParseInt(bindUID, 10, 64)

	var paydataStr string
	_ = db.GetContext(r.Context(), &paydataStr, `SELECT paydata FROM lc_study_user WHERE uid = ? LIMIT 1`, uidInt)

	type PayConfigForPay struct {
		EpayURL  string `json:"epay_url"`
		EpayPID  string `json:"epay_pid"`
		EpayKey  string `json:"epay_key"`
		IsAlipay int    `json:"pay_alipay"`
		IsWxpay  int    `json:"pay_wxpay"`
		IsQqpay  int    `json:"pay_qqpay"`
	}
	payCfg := PayConfigForPay{}
	if paydataStr != "" {
		_ = json.Unmarshal([]byte(paydataStr), &payCfg)
	}

	if payCfg.EpayURL == "" || payCfg.EpayPID == "" || payCfg.EpayKey == "" {
		sendError(w, "支付通道未配置", 400)
		return
	}

	switch payload.Type {
	case "alipay":
		if payCfg.IsAlipay != 1 {
			sendError(w, "支付宝未启用", 400)
			return
		}
	case "wxpay":
		if payCfg.IsWxpay != 1 {
			sendError(w, "微信支付未启用", 400)
			return
		}
	case "qqpay":
		if payCfg.IsQqpay != 1 {
			sendError(w, "QQ钱包未启用", 400)
			return
		}
	default:
		sendError(w, "不支持的支付方式", 400)
		return
	}

	// ===============================================================
	// 【核心修复】：直接查主支付表获取合并的总金额，而不是查子单表
	// ===============================================================
	var payOrderRow struct {
		Amount string `db:"amount"`
	}
	err := db.GetContext(r.Context(), &payOrderRow,
		`SELECT amount FROM lc_study_mall_pay_order WHERE out_trade_no = ? AND uid = ? LIMIT 1`,
		payload.OutTradeNo, uidInt)
	if err != nil {
		sendError(w, "支付订单不存在", 404)
		return
	}

	// 从子单里随便抽一个商品名用来展示
	var kcname string
	_ = db.GetContext(r.Context(), &kcname, "SELECT kcname FROM lc_study_order WHERE out_trade_no = ? LIMIT 1", payload.OutTradeNo)

	productName := "商城购买"
	if kcname != "" {
		productName = kcname + " 等" // 表示合并付款
	}

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	domain := r.Host

	notifyURL := fmt.Sprintf("%s://%s/api/shop/pay/notify", scheme, domain)
	returnURL := payload.ReturnUrl
	if returnURL == "" {
		returnURL = fmt.Sprintf("%s://%s/", scheme, domain)
	}

	params := map[string]string{
		"pid":          payCfg.EpayPID,
		"type":         payload.Type,
		"notify_url":   notifyURL,
		"return_url":   returnURL,
		"out_trade_no": payload.OutTradeNo,
		"name":         productName,
		"money":        payOrderRow.Amount, // 这里就是正确的总金额了
		"sitename":     domain,
	}

	signStr := buildEpaySignString(params)
	params["sign"] = md5Sign(signStr, payCfg.EpayKey)
	params["sign_type"] = "MD5"

	payURL := strings.TrimRight(payCfg.EpayURL, "/") + "/submit.php?"
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	payURL += q.Encode()

	sendSuccess(w, map[string]interface{}{
		"pay_url":      payURL,
		"out_trade_no": payload.OutTradeNo,
	}, "获取支付链接成功")
}
func mallPayNotifyHandler(w http.ResponseWriter, r *http.Request) {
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

	outTradeNo := params["out_trade_no"]
	tradeStatus := params["trade_status"]
	sign := params["sign"]
	// ✅ 修复1：取回真实流水号和金额
	tradeNo := params["trade_no"]
	moneyStr := params["money"]

	if outTradeNo == "" || sign == "" || moneyStr == "" {
		fmt.Fprint(w, "fail")
		return
	}

	if tradeStatus != "TRADE_SUCCESS" && tradeStatus != "TRADE_FINISHED" {
		fmt.Fprint(w, "fail")
		return
	}

	// ✅ 修复2：把 DeductMoney (成本价) 也查出来，一会扣余额得用这个！
	var payOrder struct {
		UID         int64           `db:"uid"`
		Amount      decimal.Decimal `db:"amount"`       // 售价 (客户付的钱)
		DeductMoney decimal.Decimal `db:"deduct_money"` // 成本价 (要扣代理商的钱)
		Status      int             `db:"status"`
	}
	err := db.GetContext(r.Context(), &payOrder, "SELECT uid, amount, deduct_money, status FROM lc_study_mall_pay_order WHERE out_trade_no = ? LIMIT 1", outTradeNo)
	if err != nil {
		fmt.Fprint(w, "fail")
		return
	}

	if payOrder.Status == 1 {
		fmt.Fprint(w, "success")
		return
	}

	var paydataStr string
	_ = db.GetContext(r.Context(), &paydataStr, "SELECT paydata FROM lc_study_user WHERE uid = ? LIMIT 1", payOrder.UID)

	epayKey := gjson.Get(paydataStr, "epay_key").String()
	if epayKey == "" {
		fmt.Fprint(w, "fail")
		return
	}

	signStr := buildEpaySignString(params)
	expectSign := md5Sign(signStr, epayKey)
	if !strings.EqualFold(sign, expectSign) {
		fmt.Fprint(w, "fail")
		return
	}

	// ✅ 修复3：强校验支付金额，防 1分钱白嫖
	moneyDec, err := decimal.NewFromString(moneyStr)
	if err != nil || !moneyDec.Equal(payOrder.Amount) {
		fmt.Printf("[安全拦截] 单号 %s 金额被篡改！应付: %s, 实付: %s\n", outTradeNo, payOrder.Amount, moneyStr)
		fmt.Fprint(w, "fail")
		return
	}

	// 只有结算事务持久化成功后才确认回调，失败时让支付网关重试。
	txErr := func(tOutTradeNo string, tTradeNo string, uID int64, tAmount decimal.Decimal, tDeduct decimal.Decimal) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			var lockedStatus int
			if err := tx.Get(&lockedStatus, "SELECT status FROM lc_study_mall_pay_order WHERE out_trade_no = ? FOR UPDATE", tOutTradeNo); err != nil {
				return err
			}
			if lockedStatus == 1 {
				return nil
			}

			nowStr := time.Now().Format("2006-01-02 15:04:05")
			deductStr := FormatPrice(tDeduct, ctx)

			// 1. 优先更新主支付总单 (只要走到这里，说明客户钱已经付了，坚决不能回滚主单状态)
			if _, err := tx.Exec("UPDATE lc_study_mall_pay_order SET status = 1, trade_no = ?, pay_time = ? WHERE out_trade_no = ?", tTradeNo, nowStr, tOutTradeNo); err != nil {
				return err
			}

			// 一笔商城支付总单可能对应多个子订单；资金日志应展示真实订单号 oid，
			// 而不是支付网关使用的共享 out_trade_no。
			var orderOIDs []string
			if err := tx.Select(&orderOIDs, "SELECT oid FROM lc_study_order WHERE out_trade_no = ? AND uid = ? ORDER BY oid", tOutTradeNo, uID); err != nil {
				return err
			}
			if len(orderOIDs) == 0 {
				return fmt.Errorf("支付单 %s 未找到关联订单", tOutTradeNo)
			}
			orderNos := strings.Join(orderOIDs, ", ")

			// 2. 尝试扣除代理商成本价
			res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", deductStr, uID, deductStr)
			if err != nil {
				return err
			}

			affected, _ := res.RowsAffected()

			// 3. 根据扣款结果决定子单状态
			if affected > 0 {
				// 扣款成功：正常发货流转
				if _, err := tx.Exec("UPDATE lc_study_order SET dockstatus = 0, status = '待处理', paytime = ? WHERE out_trade_no = ? AND uid = ?", nowStr, tOutTradeNo, uID); err != nil {
					return err
				}

				// 写入资金明细日志
				var currentMoney string
				_ = tx.Get(&currentMoney, "SELECT money FROM lc_study_user WHERE uid = ?", uID)
				logTitle := "顾客下单"
				logContent := fmt.Sprintf("商城客户支付 %s 成功，扣除成本。单号: %s", FormatPrice(tAmount, ctx), orderNos)
				remMoney, _ := decimal.NewFromString(currentMoney)
				_ = insertLog(logTitle, logContent, tDeduct.Neg(), remMoney, uID)

			} else {
				// ❌ 扣款失败 (代理商余额不足)
				// 仅仅将子订单挂起标记为异常，不阻断外部事务提交，让总单成功落地
				if _, err := tx.Exec("UPDATE lc_study_order SET dockstatus = 8, status = '异常', paytime = ?, remarks = '代理商可用余额不足以抵扣成本，发货拦截' WHERE out_trade_no = ? AND uid = ?", nowStr, tOutTradeNo, uID); err != nil {
					return err
				}

				// 可以选择在这里给代理商发个站内信或特殊日志提醒充值
				var currentMoney string
				_ = tx.Get(&currentMoney, "SELECT money FROM lc_study_user WHERE uid = ?", uID)
				logTitle := "发货拦截"
				logContent := fmt.Sprintf("商城客户已付款，但您的账户余额(%s)不足以支付成本(%s)，发货已拦截，请充值后手动处理。单号: %s", currentMoney, deductStr, orderNos)
				remMoney, _ := decimal.NewFromString(currentMoney)
				_ = insertLog(logTitle, logContent, decimal.Zero, remMoney, uID)
			}

			return nil
		})
	}(outTradeNo, tradeNo, payOrder.UID, payOrder.Amount, payOrder.DeductMoney)
	if txErr != nil {
		fmt.Printf("[MallPayNotify Error] 处理失败 %s: %v\n", outTradeNo, txErr)
		fmt.Fprint(w, "fail")
		return
	}
	fmt.Fprint(w, "success")
}

// ================================================================
// 2. 商城前端防抖轮询接口 (仅读查岗)
// POST /api/shop/pay/poll
// 架构准则：SingleFlight 防击穿 + 严格 Struct 绑定 + 零外部请求
// ================================================================
var mallPollGroup singleflight.Group

func mallPollOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 1. 【规范】严格使用 Struct 和 json-iterator 解析
	var req struct {
		Uid        string `json:"uid" validate:"required"`
		OutTradeNo string `json:"out_trade_no" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	// 2. 安全校验
	bindUID, valid := validateDomainAndGetUID(w, r)
	if !valid {
		return
	}
	if bindUID != req.Uid {
		sendError(w, "非法请求", 403)
		return
	}

	// 3. 【规范】Singleflight 接口防抖：同一单号并发轮询，合并为一次 DB 查询
	debounceKey := fmt.Sprintf("poll:%s:%s", bindUID, req.OutTradeNo)
	res, err, _ := mallPollGroup.Do(debounceKey, func() (interface{}, error) {
		var status int

		// 纯净查库：业务成功与否，完全取决于上方的 Notify 有没有干完活
		err := db.GetContext(r.Context(), &status, "SELECT status FROM lc_study_mall_pay_order WHERE out_trade_no = ? AND uid = ? LIMIT 1", req.OutTradeNo, bindUID)

		if err != nil {
			if err == sql.ErrNoRows {
				return nil, fmt.Errorf("订单不存在")
			}
			return nil, fmt.Errorf("查询异常")
		}
		return status, nil
	})

	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	// 返回极简状态码 (前端只要看到 status == 1 就放行)
	sendSuccess(w, map[string]interface{}{"status": res.(int)}, "查询成功")
}

// ================================================================
// 商城订单更新进度接口 POST /api/shop/update
// 参考 handler_order.go updateProgressHandler
// ================================================================
func mallUpdateProgressHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendSuccess(w, nil, "更新成功")
		return
	}

	if strings.TrimSpace(payload.Oid) == "" {
		sendSuccess(w, nil, "更新成功")
		return
	}

	var orderQuery struct {
		Yid      string `db:"yid"`
		Hid      string `db:"hid"`
		User     string `db:"user"`
		Pass     string `db:"pass"`
		School   string `db:"school"`
		Noun     string `db:"noun"`
		KCname   string `db:"kcname"`
		Ddremark string `db:"ddremark"`
	}
	err := db.Get(&orderQuery, "SELECT yid, hid, user, pass, school, noun, kcname, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil || orderQuery.Yid == "" || orderQuery.Hid == "" {
		sendSuccess(w, nil, "更新成功")
		return
	}

	hidStr := orderQuery.Hid

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendSuccess(w, nil, "更新成功")
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "query_order")
	if err != nil || tplPtr == nil {
		sendSuccess(w, nil, "更新成功")
		return
	}
	tpl := *tplPtr

	var ddremarkMap map[string]interface{}
	if orderQuery.Ddremark != "" {
		_ = json.Unmarshal([]byte(orderQuery.Ddremark), &ddremarkMap)
	}

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"hid":  hidStr,
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"oid":    payload.Oid,
			"yid":    orderQuery.Yid,
			"user":   orderQuery.User,
			"pass":   orderQuery.Pass,
			"school": orderQuery.School,
			"noun":   orderQuery.Noun,
			"kcname": orderQuery.KCname,
		},
		Ddremark: ddremarkMap,
	}

	result, upstreamRequestErr := ExecTemplate(r.Context(), &tpl, huoyuanRow.URL, cb)

	respStr := ""
	if raw, ok := result["raw"].(string); ok {
		respStr = raw
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	_, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)

	respYid := extData["yid"]
	respKcname := extData["kcname"]
	statusText := extData["status_text"]
	remarks := extData["remarks"]
	process := extData["process"]
	ksks := extData["ksks"]
	ksjs := extData["ksjs"]

	orderYidVal := orderQuery.Yid
	orderKcnameVal := orderQuery.KCname
	if orderYidVal != "" {
		if respYid != "" && respYid != orderYidVal {
			sendSuccess(w, nil, preferUpstreamMessage(respStr, upstreamErrorMessage(upstreamRequestErr, "更新成功")))
			return
		}
		_, _ = db.Exec("UPDATE lc_study_order SET yid=?, status=?, remarks=?, process=?, examStartTime=?, examEndTime=? WHERE oid=? AND yid=?",
			respYid, statusText, remarks, process, ksks, ksjs, payload.Oid, respYid)
	} else {
		if respKcname != "" && respKcname != orderKcnameVal {
			sendSuccess(w, nil, preferUpstreamMessage(respStr, upstreamErrorMessage(upstreamRequestErr, "更新成功")))
			return
		}
		_, _ = db.Exec("UPDATE lc_study_order SET yid=?, status=?, remarks=?, process=?, examStartTime=?, examEndTime=? WHERE oid=? AND kcname=?",
			respYid, statusText, remarks, process, ksks, ksjs, payload.Oid, respKcname)
	}

	sendSuccess(w, nil, preferUpstreamMessage(respStr, upstreamErrorMessage(upstreamRequestErr, "更新成功")))
}

// ================================================================
// 商城订单补单接口 POST /api/shop/refresh
// 参考 handler_order.go refreshOrderHandler，补单成功需记录日志
// ================================================================
func mallRefreshOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if strings.TrimSpace(payload.Oid) == "" {
		sendError(w, "订单ID无效", 500)
		return
	}

	type OrderFullRow struct {
		OID        string `db:"oid"`
		HID        string `db:"hid"`
		CID        int64  `db:"cid"`
		UID        int64  `db:"uid"`
		User       string `db:"user"`
		Pass       string `db:"pass"`
		School     string `db:"school"`
		KCname     string `db:"kcname"`
		Noun       string `db:"noun"`
		KCID       string `db:"kcid"`
		Status     string `db:"status"`
		Yid        string `db:"yid"`
		Dockstatus string `db:"dockstatus"`
		Bsnum      string `db:"bsnum"`
		Ddremark   string `db:"ddremark"`
	}
	var order OrderFullRow
	err := db.Get(&order, "SELECT oid, hid, cid, uid, user, pass, school, kcname, noun, kcid, status, yid, dockstatus, bsnum, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil || order.HID == "" {
		sendError(w, "未找到订单", 500)
		return
	}

	dockstatus := order.Dockstatus

	if dockstatus == "0" {
		sendError(w, "该订单尚未处理", 500)
		return
	}
	if dockstatus == "8" {
		sendError(w, "该订单未支付", 500)
		return
	}

	currentBsnum := int64(0)
	if order.Bsnum != "" {
		currentBsnum, _ = strconv.ParseInt(order.Bsnum, 10, 64)
	}
	newBsnum := currentBsnum + 1

	if dockstatus == "99" {
		if err := markOrderRefreshStarted(payload.Oid, newBsnum, false); err != nil {
			sendError(w, "更新订单状态失败", 500)
			return
		}
		userStr := order.User
		kcnameStr := order.KCname
		logContent := fmt.Sprintf("商城补单：%s %s", userStr, kcnameStr)
		var userInfo struct {
			Money float64 `db:"money"`
		}
		_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", order.UID)
		rem := decimal.NewFromFloat(userInfo.Money)
		_ = insertLog("商城补单", logContent, decimal.Zero, rem, order.UID)
		insertOrderOpLog(order.UID, payload.Oid, "用户补刷了该订单，已进行补刷")

		sendSuccess(w, nil, "补单成功")
		return
	}

	hidStr := order.HID

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil {
		sendError(w, "未找到货源配置", 500)
		return
	}

	huoyuan := map[string]interface{}{
		"pt":   huoyuanRow.Pt,
		"name": huoyuanRow.Name,
		"user": huoyuanRow.User,
		"pass": huoyuanRow.Pass,
		"hid":  hidStr,
	}
	baseURL := huoyuanRow.URL

	var ddremarkMap map[string]interface{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkMap)
	}

	tplPtr, err := GetTemplateCached(hidStr, "refresh_order")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到模板", 500)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: huoyuan,
		Order: map[string]interface{}{
			"noun":   order.Noun,
			"user":   order.User,
			"pass":   order.Pass,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
			"yid":    order.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	ctx := context.Background()
	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)

	if err != nil {
		sendError(w, "补单执行失败", 500)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)

	if respMsg == "" {
		respMsg = "补单失败"
	}

	if isSuccess {
		if err := markOrderRefreshStarted(payload.Oid, newBsnum, dockstatus == "1"); err != nil {
			sendError(w, "更新订单状态失败", 500)
			return
		}
		userStr := order.User
		kcnameStr := order.KCname
		logContent := fmt.Sprintf("商城补单：%s %s", userStr, kcnameStr)
		var userInfo struct {
			Money float64 `db:"money"`
		}
		_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", order.UID)
		rem := decimal.NewFromFloat(userInfo.Money)
		_ = insertLog("商城补单", logContent, decimal.Zero, rem, order.UID)
		insertOrderOpLog(order.UID, payload.Oid, "用户补刷了该订单，已进行补刷")

		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}
