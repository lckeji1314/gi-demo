package main

import (
	"context"
	"fmt"
	"github.com/gorilla/mux"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func getOrderListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)

	requestUID := mustGetUID(r)

	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	cidFilter := strings.TrimSpace(r.URL.Query().Get("cid"))
	uidFilter := strings.TrimSpace(r.URL.Query().Get("uid"))
	userFilter := strings.TrimSpace(r.URL.Query().Get("user"))
	ptnameFilter := strings.TrimSpace(r.URL.Query().Get("ptname"))
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	oidFilter := strings.TrimSpace(r.URL.Query().Get("oid"))
	schoolFilter := strings.TrimSpace(r.URL.Query().Get("school"))
	kcnameFilter := strings.TrimSpace(r.URL.Query().Get("kcname"))
	passFilter := strings.TrimSpace(r.URL.Query().Get("pass"))
	dockstatusFilter := strings.TrimSpace(r.URL.Query().Get("dockstatus"))
	startDate := strings.TrimSpace(r.URL.Query().Get("startDate"))
	endDate := strings.TrimSpace(r.URL.Query().Get("endDate"))

	var whereBuilder strings.Builder
	whereBuilder.WriteString("1=1")
	args := make([]interface{}, 0, 20)

	// 所有查询条件前统一加上主表别名 o.
	if cidFilter != "" {
		whereBuilder.WriteString(" AND o.cid = ?")
		args = append(args, cidFilter)
	}

	if uidFilter != "" {
		whereBuilder.WriteString(" AND o.uid = ?")
		args = append(args, uidFilter)
	}

	if userFilter != "" {
		whereBuilder.WriteString(" AND o.`user` LIKE ?")
		args = append(args, "%"+userFilter+"%")
	}

	if ptnameFilter != "" {
		whereBuilder.WriteString(" AND o.ptname LIKE ?")
		args = append(args, "%"+ptnameFilter+"%")
	}

	if statusFilter != "" {
		whereBuilder.WriteString(" AND o.status LIKE ?")
		args = append(args, "%"+statusFilter+"%")
	}

	if oidFilter != "" {
		whereBuilder.WriteString(" AND o.oid = ?")
		args = append(args, oidFilter)
	}

	if schoolFilter != "" {
		whereBuilder.WriteString(" AND o.school LIKE ?")
		args = append(args, "%"+schoolFilter+"%")
	}

	if kcnameFilter != "" {
		whereBuilder.WriteString(" AND o.kcname LIKE ?")
		args = append(args, "%"+kcnameFilter+"%")
	}

	if passFilter != "" {
		whereBuilder.WriteString(" AND o.`pass` LIKE ?")
		args = append(args, "%"+passFilter+"%")
	}

	if dockstatusFilter != "" {
		whereBuilder.WriteString(" AND o.dockstatus = ?")
		args = append(args, dockstatusFilter)
	}

	if startDate != "" && endDate != "" {
		whereBuilder.WriteString(" AND DATE(o.addtime) >= ?")
		args = append(args, startDate)
		whereBuilder.WriteString(" AND DATE(o.addtime) <= ?")
		args = append(args, endDate)
	} else if startDate != "" {
		whereBuilder.WriteString(" AND DATE(o.addtime) >= ?")
		args = append(args, startDate)
	} else if endDate != "" {
		whereBuilder.WriteString(" AND DATE(o.addtime) <= ?")
		args = append(args, endDate)
	}

	if !isAdmin {
		whereBuilder.WriteString(" AND o.uid = ?")
		args = append(args, requestUID)
	}

	whereBuilder.WriteString(" AND o.dockstatus != ?")
	args = append(args, "8")

	whereClause := whereBuilder.String()

	// 统计总数（MySQL 5.7 不支持窗口函数 COUNT(*) OVER()，保持两次查询）
	var total int
	if err := db.Get(&total, "SELECT COUNT(*) FROM lc_study_order o WHERE "+whereClause, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	// 结构体中新增关联查询的字段
	type OrderListRow struct {
		OID           string  `db:"oid"`
		UID           int64   `db:"uid"`
		CID           int64   `db:"cid"`
		Ptname        string  `db:"ptname"`
		School        string  `db:"school"`
		User          string  `db:"user"`
		Pass          string  `db:"pass"`
		KCID          string  `db:"kcid"`
		KCname        string  `db:"kcname"`
		Cost          float64 `db:"cost"`
		Addtime       string  `db:"addtime"`
		Dockstatus    string  `db:"dockstatus"`
		Status        string  `db:"status"`
		Remarks       string  `db:"remarks"`
		Ddremark      string  `db:"ddremark"`
		Process       string  `db:"process"`
		ExamStartTime string  `db:"examStartTime"`
		ExamEndTime   string  `db:"examEndTime"`
		Sellingprice  string  `db:"selling_price"`
		Paytime       string  `db:"paytime"`
		ClassCID      *int64  `db:"class_cid"`
		ClassRemarks  string  `db:"class_remarks"`
		CanModifyPwd  int     `db:"can_modify_pwd"`
		CanViewLog    int     `db:"can_view_log"`
		CanPauseOrder int     `db:"can_pause_order"`
		SetCycle      int     `db:"set_cycle"`
		SetScore      int     `db:"set_score"`
		SetDuration   int     `db:"set_duration"`
	}

	// 先分页取订单 ID，再关联当前页详情和商品配置；历史商品缺失时保留订单，避免逐条重建全量缓存。
	query := "SELECT " +
		"o.oid, o.uid, o.cid, o.ptname, o.school, o.`user`, o.`pass`, o.kcid, o.kcname, o.cost, " +
		"DATE_FORMAT(o.addtime, '%Y-%m-%d %H:%i:%s') as addtime, o.dockstatus, o.status, " +
		"o.remarks, o.process, o.examStartTime, o.examEndTime, o.selling_price, o.paytime, " +
		"IFNULL(o.ddremark, '') AS ddremark, c.cid AS class_cid, COALESCE(c.remarks, '') AS class_remarks, " +
		"COALESCE(c.can_modify_pwd, 0) AS can_modify_pwd, COALESCE(c.can_view_log, 0) AS can_view_log, " +
		"COALESCE(c.can_pause_order, 0) AS can_pause_order, COALESCE(c.set_cycle, 0) AS set_cycle, " +
		"COALESCE(c.set_score, 0) AS set_score, COALESCE(c.set_duration, 0) AS set_duration " +
		"FROM (SELECT o.oid FROM lc_study_order o WHERE " + whereClause + " ORDER BY o.oid DESC LIMIT ?, ?) page " +
		"JOIN lc_study_order o ON o.oid = page.oid " +
		"LEFT JOIN lc_study_class c ON c.cid = o.cid ORDER BY o.oid DESC"

	var orderRows []OrderListRow
	listArgs := append(append([]interface{}{}, args...), offset, pageSize)
	if err := db.Select(&orderRows, query, listArgs...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(orderRows))
	for _, row := range orderRows {
		item := map[string]interface{}{
			"oid":           row.OID,
			"uid":           row.UID,
			"cid":           row.CID,
			"ptname":        row.Ptname,
			"school":        row.School,
			"user":          row.User,
			"pass":          row.Pass,
			"kcid":          row.KCID,
			"kcname":        row.KCname,
			"cost":          fmt.Sprintf("%.2f", row.Cost),
			"addtime":       row.Addtime,
			"dockstatus":    row.Dockstatus,
			"status":        row.Status,
			"remarks":       row.Remarks,
			"process":       row.Process,
			"examStartTime": row.ExamStartTime,
			"examEndTime":   row.ExamEndTime,
			"selling_price": row.Sellingprice,
			"paytime":       row.Paytime,
		}

		if row.ClassCID != nil {
			item["can_modify_pwd"] = row.CanModifyPwd
			item["can_view_log"] = row.CanViewLog
			item["can_pause_order"] = row.CanPauseOrder
			item["set_cycle"] = row.SetCycle
			item["set_score"] = row.SetScore
			item["set_duration"] = row.SetDuration
		}

		// ddremark 存的是下单时提交的原始 JSON，按商品备注配置翻译成
		// label/value 列表后，详情抽屉可直接渲染出「备注了什么」。
		if remarkItems := buildOrderRemarkItems(row.ClassRemarks, row.Ddremark); len(remarkItems) > 0 {
			item["remark_items"] = remarkItems
		}

		records = append(records, item)
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "请求成功")
}

func getOrderCategoriesHandler(w http.ResponseWriter, r *http.Request) {
	type CategoryRow struct {
		ID   int64  `db:"id"`
		Sort int64  `db:"sort"`
		Name string `db:"name"`
	}
	var categories []CategoryRow
	if err := db.Select(&categories, "SELECT id, sort, name FROM lc_study_category WHERE status = 1 ORDER BY sort ASC"); err != nil {
		sendError(w, "查询分类", 500)
		return
	}

	cats := make([]map[string]interface{}, 0, len(categories))
	for _, row := range categories {
		cats = append(cats, map[string]interface{}{
			"id":   row.ID,
			"sort": int(row.Sort),
			"name": row.Name,
		})
	}
	sendSuccess(w, cats, "查询成功")
}

func getOrderProductsHandler(w http.ResponseWriter, r *http.Request) {
	categoryId := r.URL.Query().Get("categoryId")
	nochakeParam := r.URL.Query().Get("nochake")

	var classes []*ClassCacheItem
	if nochakeParam != "" {
		classes = QueryClassesFromCache(0, "", 1, "", "", "")
		var filtered []*ClassCacheItem
		for _, c := range classes {
			if c.Nochake == 1 {
				filtered = append(filtered, c)
			}
		}
		classes = filtered
	} else if categoryId != "" && categoryId != "all" {
		classes = QueryClassesFromCache(0, "", 1, categoryId, "", "")
	} else if categoryId == "all" {
		classes = QueryClassesFromCache(0, "", 1, "", "", "")
	} else {
		classes = []*ClassCacheItem{}
	}

	// 按 sort 升序排序
	sort.Slice(classes, func(i, j int) bool {
		return classes[i].Sort < classes[j].Sort
	})

	uid := mustGetUID(r)
	ctx := r.Context()

	// ====== [新增] 提前查出该用户的密价字典，仅仅用于判断是否要加【密价】前缀 ======
	// （价格计算已经在 GetFinalProductPrice 里处理了，这里只为了改显示名字）
	pledgePrices := GetUserPledgePricesCached(ctx, uid)
	addpriceVal, _ := GetUserAddpriceCached(ctx, uid)
	addprice := decimal.NewFromFloat(addpriceVal)
	priceScale := getConfiguredPriceScale()
	products := make([]map[string]interface{}, 0, len(classes))
	for _, c := range classes {
		pledgePrice, isPledge := pledgePrices[c.Cid]

		item := map[string]interface{}{
			"cid":       c.Cid,
			"name":      c.Name,   // <--- 这里使用修改后的名字，如果是密价商品会带前缀
			"is_pledge": isPledge, // true 或 false，把判断权交给前端
			"fenlei":    c.Fenlei,
		}

		// ====== 【极简修改】统一调用终极算价函数 ======
		// 内部自动处理了：查密价拦截 -> 查用户加价 -> 算价格 -> 截断精度
		if isPledge {
			item["price"] = DecimalToString(pledgePrice)
		} else {
			unitPrice, priceErr := calculateClassPrice(c, addprice, priceScale)
			if priceErr == nil {
				item["price"] = DecimalToString(unitPrice)
			} else {
				item["price"] = c.Price
			}
		}
		// ===========================================

		products = append(products, item)
	}
	sendSuccess(w, products, "查询成功")
}

func getOrderProductDetailHandler(w http.ResponseWriter, r *http.Request) {
	cidStr := strings.TrimSpace(r.URL.Query().Get("cid"))
	cid, err := strconv.ParseInt(cidStr, 10, 64)
	if err != nil || cid <= 0 {
		sendError(w, "商品ID参数错误", 400)
		return
	}

	classInfo, ok := GetClassByCid(cid)
	if !ok || classInfo.Status != 1 {
		sendError(w, "商品不存在或已下架", 404)
		return
	}

	sendSuccess(w, map[string]interface{}{
		"content": classInfo.Content,
		"remarks": classInfo.Remarks,
	}, "查询成功")
}

func getClassSimpleListHandler(w http.ResponseWriter, r *http.Request) {

	allClasses := GetAllClasses()
	var classes []map[string]interface{}
	for _, c := range allClasses {
		if c.Status != 1 {
			continue
		}
		classes = append(classes, map[string]interface{}{
			"cid":  c.Cid,
			"name": c.Name,
		})
	}
	if classes == nil {
		classes = []map[string]interface{}{}
	}
	sendSuccess(w, classes, "查询成功")
}

// ======================= 新增/替换的核心解析函数 =======================

// parseRespMapConfig 解析响应映射配置 JSON（保留此函数供某些特定逻辑需要对象时使用）

func postOrderQueryHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Cid      string `json:"cid"`
		Userinfo string `json:"userinfo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if strings.TrimSpace(payload.Cid) == "" {
		sendError(w, "商品ID不能为空", 400)
		return
	}
	if strings.TrimSpace(payload.Userinfo) == "" {
		sendError(w, "账号或密码不能为空", 400)
		return
	}

	opUid := mustGetUID(r)

	cacheSwitchEnabled := false
	cacheTTL := 5 * time.Minute

	cacheSwitchStr, err := GetConfigFromDB("cache_course_switch")
	if err == nil && (cacheSwitchStr == "1") {
		cacheSwitchEnabled = true
	}

	if cacheSwitchEnabled {
		cacheTimeStr, err := GetConfigFromDB("cache_course_time")
		if err == nil && cacheTimeStr != "" {
			if cacheTimeSec, parseErr := strconv.Atoi(cacheTimeStr); parseErr == nil && cacheTimeSec > 0 {
				cacheTTL = time.Duration(cacheTimeSec) * time.Second
			}
		}
	}

	cacheKey := generateQueryCacheKey(opUid, payload.Cid, payload.Userinfo)

	if cacheSwitchEnabled {
		if cachedData, exists := getQueryCourseCache(cacheKey); exists {
			sendSuccess(w, cachedData, "查询成功（缓存）")
			return
		}
	}

	cidInt, _ := strconv.ParseInt(payload.Cid, 10, 64)

	classInfo, ok := GetClassByCid(cidInt)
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
	if err != nil {
		sendError(w, "没有找到接口", 400)
		return
	}
	if huoyuanRow == nil {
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

	kms := strings.ReplaceAll(payload.Userinfo, "\r\n", "[br]")
	kms = strings.ReplaceAll(kms, "\r", "[br]")
	kms = strings.ReplaceAll(kms, "\n", "[br]")
	infoLines := strings.Split(kms, "[br]")

	validLines := make([]string, 0)
	for _, line := range infoLines {
		if strings.TrimSpace(line) != "" {
			validLines = append(validLines, strings.TrimSpace(line))
		}
	}

	if len(validLines) == 0 {
		sendError(w, "账号信息不能为空", 400)
		return
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	const maxConcurrent = 10
	limit := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	var mu sync.Mutex
	results := make([]map[string]interface{}, 0, len(validLines))
	ctx := r.Context()

	processAccount := func(line string) {
		defer wg.Done()
		defer func() { <-limit }()

		str := mergeSpaces(line)
		parts := strings.Split(str, " ")
		school := ""
		account := ""
		password := ""

		if len(parts) >= 3 {
			school = strings.TrimSpace(parts[0])
			account = strings.TrimSpace(parts[1])
			password = strings.TrimSpace(parts[2])
		} else if len(parts) >= 2 {
			school = "自动识别"
			account = strings.TrimSpace(parts[0])
			password = strings.TrimSpace(parts[1])
		}

		cb := &ContextBundle{
			Huoyuan:  huoyuan,
			Order:    map[string]interface{}{},
			Input:    map[string]interface{}{},
			Ddremark: nil,
		}
		cb.Input["raw"] = line
		cb.Input["school"] = school
		cb.Input["account"] = account
		cb.Input["password"] = password
		cb.Input["noun"] = classInfo.Getnoun

		res, err := ExecTemplate(ctx, &tpl, baseURL, cb)
		if err != nil {
			mu.Lock()
			results = append(results, map[string]interface{}{"code": 400, "msg": upstreamErrorMessage(err, "执行失败"), "userinfo": line})
			mu.Unlock()
			return
		}

		respStr := res["raw"].(string)

		code := -1
		var msg string
		var mappedData interface{}

		// 使用四合一解析函数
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

		out := map[string]interface{}{
			"code":     code,
			"msg":      msg,
			"userinfo": line,
			"data":     mappedData,
		}

		mu.Lock()
		results = append(results, out)
		mu.Unlock()
	}

Loop:
	for _, line := range validLines {
		wg.Add(1)
		select {
		case limit <- struct{}{}:
			go processAccount(line)
		case <-ctx.Done():
			wg.Done()
			break Loop
		}
	}

	wg.Wait()

	hasSuccess := false
	var firstSuccessMsg string
	var firstErrorMsg string

	for _, result := range results {
		dataVal := result["data"]
		hasData := dataVal != nil && dataVal != "" && !isEmptyData(dataVal)

		if hasData {
			hasSuccess = true
			if firstSuccessMsg == "" {
				if m, ok3 := result["msg"].(string); ok3 {
					firstSuccessMsg = m
				}
			}
		} else {
			if firstErrorMsg == "" {
				if m, ok3 := result["msg"].(string); ok3 {
					firstErrorMsg = m
				}
			}
		}
	}

	apiSuccess := hasSuccess
	apiCode := 200
	apiMessage := "请求成功"
	if hasSuccess {
		apiCode = 200
		if firstSuccessMsg != "" {
			apiMessage = firstSuccessMsg
		} else {
			apiMessage = "查询完成"
		}
	} else {
		apiCode = 500
		if firstErrorMsg != "" {
			apiMessage = firstErrorMsg
		} else {
			apiMessage = "查询失败"
		}
	}

	dataArray := make([]interface{}, 0, len(results))
	for _, r := range results {
		if d, ok := r["data"]; ok && d != nil {
			switch v := d.(type) {
			case []interface{}:
				for _, e := range v {
					dataArray = append(dataArray, e)
				}
			default:
				dataArray = append(dataArray, v)
			}
		}
	}

	opUid = mustGetUID(r)
	var userInfo struct {
		Money *string `db:"money"`
	}
	if opUid != 0 {
		_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", opUid)
	}
	rem := decimal.NewFromFloat(SafeStringToFloat(userInfo.Money))
	prdName := classInfo.Name
	_ = insertLog("查课", fmt.Sprintf("%s-查课信息：%s", prdName, payload.Userinfo), decimal.Zero, rem, opUid)

	var responseData interface{} = dataArray
	if !apiSuccess {
		responseData = nil
	}

	if cacheSwitchEnabled && apiSuccess {
		var cacheData []map[string]interface{}
		for _, item := range dataArray {
			if m, ok := item.(map[string]interface{}); ok {
				cacheData = append(cacheData, m)
			}
		}
		if len(cacheData) > 0 {
			setQueryCourseCache(cacheKey, cacheData, cacheTTL)
		}
	}

	if apiSuccess {
		sendSuccess(w, responseData, apiMessage)
	} else {
		sendError(w, apiMessage, apiCode)
	}
}

func getFavoriteCIDsHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	type FavoriteCID struct {
		CID int64 `db:"cid"`
	}
	var favorites []FavoriteCID
	err := db.Select(&favorites, "SELECT cid FROM lc_study_user_favorite_product WHERE uid = ?", uid)
	if err != nil {
		sendError(w, "查询收藏数据失败", 500)
		return
	}

	cids := make([]string, 0, 64)
	for _, f := range favorites {
		cids = append(cids, strconv.FormatInt(f.CID, 10))
	}
	sendSuccess(w, cids, "查询成功")
}

func addFavoriteHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var payload struct {
		Cid string `json:"cid"`
	}
	json.NewDecoder(r.Body).Decode(&payload)
	if CleanStr(payload.Cid) != "" {
		db.Exec("INSERT IGNORE INTO lc_study_user_favorite_product (uid, cid) VALUES (?, ?)", uid, CleanStr(payload.Cid))
	}
	sendSuccess(w, nil, "添加成功")
}

func removeFavoriteHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	cid := CleanStr(vars["cid"])
	uid := mustGetUID(r)
	if cid != "" {
		db.Exec("DELETE FROM lc_study_user_favorite_product WHERE uid = ? AND cid = ?", uid, cid)
	}
	sendSuccess(w, nil, "移除成功")
}

func clearQueryCourseCacheHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	InvalidateUserQueryCourseCache(uid)

	sendSuccess(w, nil, "查课缓存已清除")
}

// gjsonGet 使用 gjson 获取任意类型的值

func resetCycleHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid   string `json:"oid"`
		Cycle string `json:"cycle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	oid := strings.TrimSpace(payload.Oid)
	if oid == "" {
		sendError(w, "订单ID无效", 400)
		return
	}
	cycle := strings.TrimSpace(payload.Cycle)
	if cycle == "" {
		sendError(w, "周期值不能为空", 400)
		return
	}

	var order struct {
		Yid *string `db:"yid"`
		Hid *string `db:"hid"`
		UID int64   `db:"uid"`
	}
	if err := db.Get(&order, "SELECT yid, hid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	yid := strings.TrimSpace(SafeStr(order.Yid))
	if yid == "" {
		sendError(w, "订单缺少上游订单号", 400)
		return
	}
	hidStr := strings.TrimSpace(SafeStr(order.Hid))
	if hidStr == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "reset_cycle")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到重设周期模板", 404)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": yid,
		},
		Input: map[string]interface{}{
			"cycle": cycle,
		},
		Ddremark: nil,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendUpstreamError(w, err, "操作失败", 500)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)

	if respMsg == "" {
		respMsg = "操作完成"
	}

	if isSuccess {
		insertOrderOpLog(order.UID, oid, "用户重新设置了该订单发执行周期")
		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}

// resetScoreHandler 重设分数

func resetScoreHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid   string `json:"oid"`
		Score string `json:"score"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	oid := strings.TrimSpace(payload.Oid)
	if oid == "" {
		sendError(w, "订单ID无效", 400)
		return
	}
	score := strings.TrimSpace(payload.Score)
	if score == "" {
		sendError(w, "分数值不能为空", 400)
		return
	}

	var order struct {
		Yid *string `db:"yid"`
		Hid *string `db:"hid"`
		UID int64   `db:"uid"`
	}
	if err := db.Get(&order, "SELECT yid, hid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	yid := strings.TrimSpace(SafeStr(order.Yid))
	if yid == "" {
		sendError(w, "订单缺少上游订单号", 400)
		return
	}
	hidStr := strings.TrimSpace(SafeStr(order.Hid))
	if hidStr == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "reset_score")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到重设分数模板", 404)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": yid,
		},
		Input: map[string]interface{}{
			"score": score,
		},
		Ddremark: nil,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendUpstreamError(w, err, "操作失败", 500)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)

	if respMsg == "" {
		respMsg = "操作完成"
	}

	if isSuccess {
		insertOrderOpLog(order.UID, oid, fmt.Sprintf("用户重新设置了该订单的分数为%s", score))
		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}

// resetDurationHandler 重设时长

func resetDurationHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid      string `json:"oid"`
		Duration string `json:"duration"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	oid := strings.TrimSpace(payload.Oid)
	if oid == "" {
		sendError(w, "订单ID无效", 400)
		return
	}
	duration := strings.TrimSpace(payload.Duration)
	if duration == "" {
		sendError(w, "时长值不能为空", 400)
		return
	}

	var order struct {
		Yid *string `db:"yid"`
		Hid *string `db:"hid"`
		UID int64   `db:"uid"`
	}
	if err := db.Get(&order, "SELECT yid, hid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		sendError(w, "订单不存在", 404)
		return
	}

	yid := strings.TrimSpace(SafeStr(order.Yid))
	if yid == "" {
		sendError(w, "订单缺少上游订单号", 400)
		return
	}
	hidStr := strings.TrimSpace(SafeStr(order.Hid))
	if hidStr == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "reset_duration")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到重设时长模板", 404)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": yid,
		},
		Input: map[string]interface{}{
			"duration": duration,
		},
		Ddremark: nil,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendUpstreamError(w, err, "操作失败", 500)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)

	if respMsg == "" {
		respMsg = "操作完成"
	}

	if isSuccess {
		insertOrderOpLog(order.UID, oid, fmt.Sprintf("用户重新设置了该订单的时长为%s", duration))
		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}

const pendingOrderFeedbackQuery = "SELECT EXISTS (" +
	"SELECT 1 FROM lc_study_tickets t WHERE t.order_id = ? AND t.status = 0" +
	") OR EXISTS (" +
	"SELECT 1 FROM lc_study_order selected " +
	"JOIN lc_study_order related ON related.cid = selected.cid " +
	"AND related.`user` = selected.`user` AND related.`pass` = selected.`pass` " +
	"JOIN lc_study_tickets t ON t.order_id = related.oid AND t.status = 0 " +
	"WHERE selected.oid = ? " +
	"AND NULLIF(TRIM(selected.`user`), '') IS NOT NULL " +
	"AND NULLIF(TRIM(selected.`pass`), '') IS NOT NULL" +
	")"

func hasPendingOrderFeedback(oid string) (bool, error) {
	var pending int
	err := db.Get(&pending, pendingOrderFeedbackQuery, oid, oid)
	return pending > 0, err
}

func feedbackHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()
	type ticketReq struct {
		OrderID string `json:"oid" validate:"required,gt=0"`
		Title   string `json:"title" validate:"required"`
		Content string `json:"content" validate:"required"`
	}
	var req ticketReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "订单ID、标题和内容不能为空", 400)
		return
	}
	// 反馈内容字数限制 5~300 字
	contentLen := len([]rune(strings.TrimSpace(req.Content)))
	if contentLen < 5 || contentLen > 300 {
		sendError(w, "反馈内容需为 5~300 字", 400)
		return
	}
	// 反馈只能提交给当前用户自己的订单，避免仅凭 oid 访问或创建他人订单工单。
	var orderRow struct {
		UID int64  `db:"uid"`
		Hid string `db:"hid"`
		Yid string `db:"yid"`
	}
	if err := db.Get(&orderRow, "SELECT uid, IFNULL(hid, '') AS hid, IFNULL(yid, '') AS yid FROM lc_study_order WHERE oid = ? LIMIT 1", req.OrderID); err != nil {
		sendError(w, "订单不存在或无权访问", 403)
		return
	}
	if orderRow.UID != uid {
		sendError(w, "订单不存在或无权访问", 403)
		return
	}
	// 下单 1 小时内不允许反馈
	var orderRecent int
	_ = db.Get(&orderRecent, "SELECT COUNT(*) FROM lc_study_order WHERE oid = ? AND addtime > DATE_SUB(NOW(), INTERVAL 1 HOUR)", req.OrderID)
	if orderRecent > 0 {
		sendError(w, "下单未满 1 小时，暂时无法反馈，请稍后再试", 400)
		return
	}
	// 同账号、密码、课程分类下任一订单有未回复工单时，阻止重复反馈。
	pending, err := hasPendingOrderFeedback(req.OrderID)
	if err != nil {
		sendError(w, "检查未回复工单失败，请稍后重试", 500)
		return
	}
	if pending {
		sendError(w, "当前账号存在未回复工单，请等待回复后再提交", 400)
		return
	}

	// 生成工单ID
	ticketID := GenerateOrderID()
	hid, yid := orderRow.Hid, orderRow.Yid

	_, err = db.ExecContext(ctx,
		"INSERT INTO lc_study_tickets (id, uid, order_id, title, content, answer, status, platform, super_order_id, created_at) VALUES (?, ?, ?, ?, ?, '', 0, ?, ?, ?)",
		ticketID, uid, req.OrderID, CleanStr(req.Title), CleanStr(req.Content),
		hid, yid,
		time.Now().Format("2006-01-02 15:04:05"),
	)
	if err != nil {
		sendError(w, "提交工单失败", 500)
		return
	}
	// 异步调用远程工单API（不影响主响应）
	type orderInfo struct {
		Hid string
		Yid string
	}
	go func(info orderInfo) {
		gCtx := context.Background()
		if info.Hid == "" {
			return
		}

		tplPtr, _ := GetTemplateCached(info.Hid, "gongdan")
		if tplPtr == nil {
			return
		}
		tpl := *tplPtr

		huoyuanRow, err := GetHuoyuanByHidCached(gCtx, info.Hid)
		if err != nil || huoyuanRow == nil {
			return
		}

		huoyuan := map[string]interface{}{
			"pt":   huoyuanRow.Pt,
			"name": huoyuanRow.Name,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		}

		cb := &ContextBundle{
			Huoyuan: huoyuan,
			Orderform: map[string]interface{}{
				"super_order_id": info.Yid,
				"content":        CleanStr(req.Content),
			},
		}

		baseURL := huoyuanRow.URL
		result, err := ExecTemplate(gCtx, &tpl, baseURL, cb)
		if err != nil {
			return
		}

		respStr := result["raw"].(string)
		respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
		isSuccess, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)
		if !isSuccess {
			return
		}

		supergid := extData["supergid"]
		if supergid != "" {
			db.ExecContext(gCtx, "UPDATE lc_study_tickets SET super_gid = ? WHERE id = ?", supergid, ticketID)
		}
	}(orderInfo{
		Hid: orderRow.Hid,
		Yid: orderRow.Yid,
	})

	sendSuccess(w, nil, "提交成功")
}

// batchImportRefreshHandler POST /order/list/batchImportRefresh
// 前端上传 Excel 后解析出行信息，按选定模式查库找对应订单，再批量补刷
