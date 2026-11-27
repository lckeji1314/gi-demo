package main

import (
	"context"
	"fmt"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func processOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"oid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if strings.TrimSpace(payload.Oid) == "" {
		sendError(w, "订单ID无效", -1)
		return
	}

	var order OrderRow
	err := db.Get(&order, "SELECT cid, uid, user, pass, school, kcname, noun, kcid, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil {
		sendError(w, "未找到订单", -1)
		return
	}

	classInfo, ok := GetClassByCid(order.CID)
	if !ok || classInfo.Docking == "" {
		sendError(w, "未找到商品的下单渠道配置", -1)
		return
	}

	tplPtr, err := GetTemplateCached(classInfo.Docking, "create_order")
	if err != nil {
		sendError(w, "查询模板失败", 500)
		return
	}
	if tplPtr == nil {
		sendError(w, "未找到下单模板", -1)
		return
	}
	tpl := *tplPtr

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), classInfo.Docking)
	if err != nil {
		sendError(w, "查询货源失败", 500)
		return
	}
	if huoyuanRow == nil {
		sendError(w, "未找到有效的货源配置", -1)
		return
	}

	huoyuan := map[string]interface{}{
		"pt":   huoyuanRow.Pt,
		"name": huoyuanRow.Name,
		"user": huoyuanRow.User,
		"pass": huoyuanRow.Pass,
		"hid":  strconv.FormatInt(huoyuanRow.ID, 10),
	}

	baseURL := huoyuanRow.URL

	// =========================================================================
	// 【核心修复】：解决空备注时，占位符原样泄漏发给上游 API 的 Bug
	// =========================================================================
	var ddremarkMap map[string]interface{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkMap)
	}
	if ddremarkMap == nil {
		ddremarkMap = make(map[string]interface{})
	}

	tplBytes, _ := json.Marshal(tpl)
	re := regexp.MustCompile(`@Ddremark\.([a-zA-Z0-9_.,]+)`)
	matches := re.FindAllStringSubmatch(string(tplBytes), -1)
	for _, match := range matches {
		if len(match) > 1 {
			fullKey := match[1]
			// 【注意这里】：一定要加上这个判断，跳过 json. 开头的排除指令！
			if strings.HasPrefix(fullKey, "json.") {
				continue
			}
			if _, exists := ddremarkMap[fullKey]; !exists {
				ddremarkMap[fullKey] = ""
			}
		}
	}
	// =========================================================================
	cb := &ContextBundle{
		Huoyuan: huoyuan,
		Order: map[string]interface{}{
			"oid":    payload.Oid,
			"noun":   order.Noun,
			"user":   order.User,
			"pass":   order.Pass,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	ctx := context.Background()
	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)

	if err != nil {
		db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", payload.Oid)
		sendUpstreamError(w, err, "下单执行失败", -1)
		return
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	// 使用统一解析函数
	isSuccess, apiMessage, extData := ParseAPIResponse(respStr, respMapCfg, cb)
	yid := extData["yid"] // 自动提取出 yid

	dockStatus := 1
	if !isSuccess {
		dockStatus = 2
	}

	// 使用事务保护
	txErr := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		_, err := tx.Exec("UPDATE lc_study_order SET dockstatus = ?, status = '待处理', yid = ? WHERE oid = ?",
			dockStatus, yid, payload.Oid)
		if err != nil {
			return fmt.Errorf("更新订单状态失败: %w", err)
		}
		return nil
	})

	if txErr != nil {
		sendError(w, txErr.Error(), -1)
		return
	}

	sendSuccess(w, map[string]interface{}{
		"oid":       payload.Oid,
		"isSuccess": isSuccess,
		"raw":       result["raw"],
		"data":      result["data"],
		"yid":       yid,
	}, firstNonEmpty(apiMessage, "处理完成"))
}

func updateProgressHandler(w http.ResponseWriter, r *http.Request) {
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	var payload struct {
		Oid string `json:"oid"`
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
		UID           int64  `db:"uid"`
		Yid           string `db:"yid"`
		Hid           string `db:"hid"`
		User          string `db:"user"`
		Pass          string `db:"pass"`
		School        string `db:"school"`
		Noun          string `db:"noun"`
		KCname        string `db:"kcname"`
		KCID          string `db:"kcid"`
		Ddremark      string `db:"ddremark"`
		Status        string `db:"status"`
		Remarks       string `db:"remarks"`
		Process       string `db:"process"`
		ExamStartTime string `db:"examStartTime"`
		ExamEndTime   string `db:"examEndTime"`
	}
	// 归属校验：非管理员只能刷新自己的订单，防止凭 oid 触发对他人订单的上游查询与状态回写。
	selectSQL := "SELECT uid, yid, hid, user, pass, school, noun, kcname, kcid, ddremark, status, remarks, process, examStartTime, examEndTime FROM lc_study_order WHERE oid = ?"
	selectArgs := []interface{}{payload.Oid}
	if !isAdmin {
		selectSQL += " AND uid = ?"
		selectArgs = append(selectArgs, requestUID)
	}
	selectSQL += " LIMIT 1"
	err := db.Get(&orderQuery, selectSQL, selectArgs...)

	// 顺手补上的防崩溃拦截，防止找不到订单时后续报错
	if err != nil || orderQuery.Hid == "" {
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
			"kcid":   orderQuery.KCID,
		},
		Ddremark: ddremarkMap,
	}

	result, upstreamRequestErr := ExecTemplate(r.Context(), &tpl, huoyuanRow.URL, cb)

	respStr := ""
	if raw, ok := result["raw"].(string); ok {
		respStr = raw
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	// 使用统一解析函数直接映射所有字段
	_, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)

	respYid := extData["yid"]
	respKcname := extData["kcname"]
	statusText := extData["status_text"]
	remarks := extData["remarks"]
	process := extData["process"]
	ksks := extData["ksks"]
	ksjs := extData["ksjs"]

	// 与自动同步一致，将进度合并到订单备注。
	cleanRemarks := strings.TrimSpace(remarks)
	cleanProcess := strings.TrimSpace(process)

	if cleanRemarks == "" && cleanProcess != "" {
		remarks = cleanProcess
	} else if cleanRemarks != "" && cleanProcess != "" && cleanRemarks != cleanProcess {
		remarks = cleanProcess + " " + cleanRemarks
	}

	if (orderQuery.Yid != "" && respYid != "" && respYid != orderQuery.Yid) ||
		(orderQuery.Yid == "" && respKcname != "" && respKcname != orderQuery.KCname) ||
		orderQuery.Status == "已退款" ||
		(strings.TrimSpace(statusText) == "" && strings.TrimSpace(remarks) == "" && strings.TrimSpace(process) == "") {
		sendSuccess(w, nil, preferUpstreamMessage(respStr, upstreamErrorMessage(upstreamRequestErr, "更新成功")))
		return
	}

	// 上游省略的字段保留旧值，避免只返回进度时清空订单号和状态。
	respYid = firstNonEmpty(respYid, orderQuery.Yid)
	statusText = firstNonEmpty(statusText, orderQuery.Status)
	remarks = firstNonEmpty(remarks, orderQuery.Remarks)
	process = firstNonEmpty(process, orderQuery.Process)
	ksks = firstNonEmpty(ksks, orderQuery.ExamStartTime)
	ksjs = firstNonEmpty(ksjs, orderQuery.ExamEndTime)
	if respYid == orderQuery.Yid && statusText == orderQuery.Status && remarks == orderQuery.Remarks &&
		process == orderQuery.Process && ksks == orderQuery.ExamStartTime && ksjs == orderQuery.ExamEndTime {
		sendSuccess(w, nil, preferUpstreamMessage(respStr, "更新成功"))
		return
	}

	logRow := OrderLogRow{OID: payload.Oid, UID: strconv.FormatInt(orderQuery.UID, 10),
		Remarks: remarks, CreateAt: time.Now().Format("2006-01-02 15:04:05")}
	if remarks == orderQuery.Remarks && statusText != orderQuery.Status {
		logRow.Remarks = "状态更新为：" + statusText
	}
	matchField, matchValue := "yid", orderQuery.Yid
	if matchValue == "" {
		matchField, matchValue = "kcname", orderQuery.KCname
	}
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		res, err := tx.ExecContext(r.Context(), "UPDATE lc_study_order SET yid=?, status=?, remarks=?, process=?, examStartTime=?, examEndTime=? WHERE oid=? AND "+matchField+"=? AND (status IS NULL OR status<>'已退款')",
			respYid, statusText, remarks, process, ksks, ksjs, payload.Oid, matchValue)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil || affected == 0 {
			return err
		}
		if remarks == orderQuery.Remarks && process == orderQuery.Process && statusText == orderQuery.Status {
			return nil
		}
		res, err = tx.ExecContext(r.Context(), "INSERT INTO lc_study_order_logs (oid, uid, remarks, created_at) VALUES (?, ?, ?, ?)",
			logRow.OID, logRow.UID, logRow.Remarks, logRow.CreateAt)
		if err != nil {
			return err
		}
		logRow.ID, err = res.LastInsertId()
		return err
	})
	if err != nil {
		sendError(w, "保存订单进度和日志失败", 500)
		return
	}
	if logRow.ID > 0 {
		PublishOrderLogToSSE(logRow)
	}
	sendSuccess(w, nil, preferUpstreamMessage(respStr, "更新成功"))
}

func batchProcessOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids []string `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if len(payload.Oids) == 0 {
		sendError(w, "订单ID列表为空", 400)
		return
	}

	const maxConcurrent = 5
	limit := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	var successCount int64
	var failCount int64
	var mu sync.Mutex
	var firstSuccessMsg, firstFailMsg string

	processOrder := func(oid string) {
		defer wg.Done()
		defer func() { <-limit }()

		var orderInfo OrderRow
		err := db.Get(&orderInfo, "SELECT cid, uid, user, pass, school, kcname, noun, kcid, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
		if err != nil || orderInfo.CID == 0 {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			return
		}

		classInfo, ok := GetClassByCid(orderInfo.CID)
		if !ok || classInfo.Docking == "" {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			return
		}

		tplPtr, err := GetTemplateCached(classInfo.Docking, "create_order")
		if err != nil || tplPtr == nil {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			return
		}
		tpl := *tplPtr

		huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), classInfo.Docking)
		if err != nil || huoyuanRow == nil {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			return
		}

		huoyuan := map[string]interface{}{
			"pt":   huoyuanRow.Pt,
			"name": huoyuanRow.Name,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
			"hid":  strconv.FormatInt(huoyuanRow.ID, 10),
		}
		baseURL := huoyuanRow.URL

		// =========================================================================
		// 【核心修复】：解决空备注时，占位符原样泄漏发给上游 API 的 Bug
		// =========================================================================
		var ddremarkMap map[string]interface{}
		if orderInfo.Ddremark != "" {
			_ = json.Unmarshal([]byte(orderInfo.Ddremark), &ddremarkMap)
		}
		if ddremarkMap == nil {
			ddremarkMap = make(map[string]interface{})
		}

		tplBytes, _ := json.Marshal(tpl)
		re := regexp.MustCompile(`@Ddremark\.([a-zA-Z0-9_.,]+)`)
		matches := re.FindAllStringSubmatch(string(tplBytes), -1)
		for _, match := range matches {
			if len(match) > 1 {
				fullKey := match[1]
				// 【注意这里】：一定要加上这个判断，跳过 json. 开头的排除指令！
				if strings.HasPrefix(fullKey, "json.") {
					continue
				}
				if _, exists := ddremarkMap[fullKey]; !exists {
					ddremarkMap[fullKey] = ""
				}
			}
		}
		// =========================================================================

		cb := &ContextBundle{
			Huoyuan: huoyuan,
			Order: map[string]interface{}{
				"oid":    oid,
				"noun":   orderInfo.Noun,
				"user":   orderInfo.User,
				"pass":   orderInfo.Pass,
				"school": orderInfo.School,
				"kcname": orderInfo.KCname,
				"kcid":   orderInfo.KCID,
			},
			Input:    map[string]interface{}{},
			Ddremark: ddremarkMap,
		}

		result, err := ExecTemplate(context.Background(), &tpl, baseURL, cb)
		if err != nil {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			return
		}

		respStr := result["raw"].(string)
		respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

		// 使用统一解析函数
		isSuccess, respMsg, extData := ParseAPIResponse(respStr, respMapCfg, cb)

		if isSuccess {
			yid := extData["yid"] // 自动提取
			db.Exec("UPDATE lc_study_order SET hid = ?, status = '待处理', dockstatus = 1, yid = ? WHERE oid = ?", classInfo.Docking, yid, oid)
			atomic.AddInt64(&successCount, 1)
			mu.Lock()
			if firstSuccessMsg == "" && respMsg != "" {
				firstSuccessMsg = respMsg
			} else if firstSuccessMsg == "" {
				firstSuccessMsg = "处理成功"
			}
			mu.Unlock()
		} else {
			db.Exec("UPDATE lc_study_order SET dockstatus = 2 WHERE oid = ?", oid)
			atomic.AddInt64(&failCount, 1)
			mu.Lock()
			if firstFailMsg == "" {
				firstFailMsg = respMsg
				if firstFailMsg == "" {
					firstFailMsg = "处理失败"
				}
			}
			mu.Unlock()
		}
	}

Loop:
	for _, oid := range payload.Oids {
		wg.Add(1)
		select {
		case limit <- struct{}{}:
			go processOrder(oid)
		case <-r.Context().Done():
			wg.Done()
			break Loop
		}
	}

	wg.Wait()

	apiMessage := "批量处理完成"
	if successCount > 0 && failCount == 0 {
		if firstSuccessMsg != "" {
			apiMessage = firstSuccessMsg
		} else {
			apiMessage = fmt.Sprintf("批量处理完成: 成功 %d", successCount)
		}
	} else if successCount == 0 && failCount > 0 {
		if firstFailMsg != "" {
			apiMessage = firstFailMsg
		} else {
			apiMessage = "批量处理失败"
		}
	} else {
		if firstSuccessMsg != "" {
			apiMessage = firstSuccessMsg
		} else if firstFailMsg != "" {
			apiMessage = firstFailMsg
		} else {
			apiMessage = fmt.Sprintf("批量处理完成: 成功 %d, 失败 %d", successCount, failCount)
		}
	}

	sendSuccess(w, map[string]interface{}{
		"success": successCount,
		"failed":  failCount,
	}, apiMessage)
}

func updateOrderStatusHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids   []string `json:"oids"`
		Status string   `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if len(payload.Oids) == 0 {
		sendError(w, "订单ID列表为空", 400)
		return
	}

	if strings.TrimSpace(payload.Status) == "" {
		sendError(w, "订单状态不能为空", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(payload.Oids))
	placeholders = placeholders[:len(placeholders)-1]
	query := fmt.Sprintf("UPDATE lc_study_order SET status = ? WHERE oid IN (%s)", placeholders)
	args := append([]interface{}{payload.Status}, convertOidsToInterface(payload.Oids)...)
	result, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}

	affected, _ := result.RowsAffected()
	sendSuccess(w, map[string]interface{}{"affected": affected}, "更新成功")
}

func updateDockStatusHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oids       []string `json:"oids"`
		DockStatus int      `json:"dockstatus"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	if len(payload.Oids) == 0 {
		sendError(w, "订单ID列表为空", 400)
		return
	}

	validStatuses := map[int]bool{0: true, 1: true, 2: true, 4: true, 8: true, 99: true}
	if !validStatuses[payload.DockStatus] {
		sendError(w, "处理状态值不合法", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(payload.Oids))
	placeholders = placeholders[:len(placeholders)-1]
	query := fmt.Sprintf("UPDATE lc_study_order SET dockstatus = ? WHERE oid IN (%s)", placeholders)
	args := append([]interface{}{payload.DockStatus}, convertOidsToInterface(payload.Oids)...)
	result, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}

	affected, _ := result.RowsAffected()

	// 如果将订单设置为 dockstatus=0（重新对接），需要从 Redis 传送带中移除
	// 避免旧的快照数据继续循环，让订单重新入队时使用最新的数据库状态
	if payload.DockStatus == 0 && affected > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := syncBatchRemoveOrdersFromRedis(ctx, payload.Oids); err != nil {
			SyncLog.With("task_type", "update_dockstatus").Warnf("重新对接时清理 Redis 失败，订单:%v，错误:%v", payload.Oids, err)
			// 不中断更新流程
		}
	}

	sendSuccess(w, map[string]interface{}{"affected": affected}, "更新成功")
}

func batchDeleteOrderHandler(w http.ResponseWriter, r *http.Request) {
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	var payload struct {
		Oids []string `json:"oids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Oids) == 0 {
		sendError(w, "参数错误", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(payload.Oids))
	placeholders = placeholders[:len(placeholders)-1]
	query := fmt.Sprintf("DELETE FROM lc_study_order WHERE oid IN (%s)", placeholders)
	args := convertOidsToInterface(payload.Oids)
	if !isAdmin {
		query += " AND uid = ?"
		args = append(args, requestUID)
	}
	result, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	affected, _ := result.RowsAffected()

	// 从 Redis 传送带中移除已删除的订单，避免产生孤儿条目
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := syncBatchRemoveOrdersFromRedis(ctx, payload.Oids); err != nil {
		SyncLog.With("task_type", "order_delete").Warnf("清理 Redis 失败，订单:%v，错误:%v", payload.Oids, err)
		// 不中断删除流程，只记录警告
	}

	sendSuccess(w, map[string]interface{}{"affected": affected}, "删除成功")
}

func refreshOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"oid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	oid := strings.TrimSpace(payload.Oid)
	if oid == "" {
		sendError(w, "订单ID无效", 500)
		return
	}

	ok, msg := doRefreshOrder(oid)
	if ok {
		sendSuccess(w, nil, msg)
	} else {
		sendError(w, msg, 500)
	}
}

// doRefreshOrder 补刷核心逻辑，批量和单接口共用
// 返回 (成功, 消息)

func doRefreshOrder(oid string) (bool, string) {
	type OrderFullRow struct {
		OID        string `db:"oid"`
		HID        string `db:"hid"`
		UID        int64  `db:"uid"`
		User       string `db:"user"`
		School     string `db:"school"`
		KCname     string `db:"kcname"`
		Noun       string `db:"noun"`
		KCID       string `db:"kcid"`
		Yid        string `db:"yid"`
		Dockstatus string `db:"dockstatus"`
		Bsnum      string `db:"bsnum"`
		Ddremark   string `db:"ddremark"`
	}
	var order OrderFullRow
	err := db.Get(&order, "SELECT oid, hid, uid, user, school, kcname, noun, kcid, yid, dockstatus, bsnum, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.HID == "" {
		return false, "未找到订单"
	}

	dockstatus := order.Dockstatus
	if dockstatus == "0" {
		return false, "该订单尚未处理"
	}
	if dockstatus == "8" {
		return false, "该订单未支付"
	}

	currentBsnum := int64(0)
	if order.Bsnum != "" {
		v, _ := strconv.ParseInt(order.Bsnum, 10, 64)
		currentBsnum = v
	}
	newBsnum := currentBsnum + 1

	// dockstatus == "99"：无需调用上游，直接标记补刷中
	if dockstatus == "99" {
		if err := markOrderRefreshStarted(oid, newBsnum, false); err != nil {
			return false, "更新订单状态失败"
		}
		recordRefreshLog(order.UID, order.User, order.KCname)
		insertOrderOpLog(order.UID, oid, "用户补刷了该订单，已进行补刷")
		return true, "补刷成功"
	}

	hidStr := order.HID

	huoyuanRow, err := GetHuoyuanByHidCached(context.Background(), hidStr)
	if err != nil || huoyuanRow == nil {
		return false, "未找到货源配置"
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
		return false, "未找到模板"
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: huoyuan,
		Order: map[string]interface{}{
			"noun":   order.Noun,
			"user":   order.User,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
			"yid":    order.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	var timeoutDuration time.Duration = 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)
	if err != nil {
		return false, upstreamErrorMessage(err, "补刷执行失败")
	}

	// =====================================================================
	// 【重构核心】安全的类型断言，防止接口异常或模板写错导致整个调度器雪崩
	// =====================================================================
	rawVal, ok := result["raw"]
	if !ok || rawVal == nil {
		return false, "接口返回数据为空或异常"
	}
	respStr, ok := rawVal.(string)
	if !ok {
		return false, "接口返回类型异常(非字符串格式)"
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)
	if !isSuccess {
		if respMsg == "" {
			respMsg = "补刷失败"
		}
		return false, respMsg
	}

	if err := markOrderRefreshStarted(oid, newBsnum, dockstatus == "1"); err != nil {
		return false, "更新订单状态失败"
	}

	recordRefreshLog(order.UID, order.User, order.KCname)
	insertOrderOpLog(order.UID, oid, "用户补刷了该订单，已进行补刷")
	if respMsg == "" {
		respMsg = "补刷成功"
	}
	return true, respMsg
}

func markOrderRefreshStarted(oid string, bsnum int64, enqueueProgress bool) error {
	query := "UPDATE lc_study_order SET status = '补刷中', bsnum = ? WHERE oid = ?"
	if enqueueProgress {
		query = "UPDATE lc_study_order SET status = '补刷中', bsnum = ?, sync_queued = 0, sync_excluded_keyword = '' WHERE oid = ?"
	}
	if _, err := db.Exec(query, bsnum, oid); err != nil {
		return err
	}
	if enqueueProgress {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := syncRemoveOrderFromRedis(ctx, oid); err != nil {
			SyncLog.With("task_type", "order_sync").Warnf("补刷后清理旧同步队列失败，订单:%s，错误:%v", oid, err)
			return nil
		}
		if err := EnqueueOrderSyncByOID(ctx, oid, 0); err != nil && SyncLog != nil {
			SyncLog.With("task_type", "order_sync").Warnf("补刷后立即入队失败，订单:%s，错误:%v", oid, err)
		}
	}
	return nil
}

// recordRefreshLog 记录补刷日志

func recordRefreshLog(uid int64, user string, kcname string) {
	logContent := fmt.Sprintf("用户补刷了订单：%s %s", user, kcname)
	var userInfo struct {
		Money *string `db:"money"`
	}
	_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	rem := decimal.NewFromFloat(SafeStringToFloat(userInfo.Money))
	_ = insertLog("订单补刷", logContent, decimal.Zero, rem, uid)
}

// insertOrderOpLog 向 lc_study_order_logs 插入操作日志

func pauseOrderHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid string `json:"oid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	requestUID := mustGetUID(r)

	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil || userInfo == nil {
		sendError(w, "用户不存在", 401)
		return
	}
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	var orderInfo OrderRow
	err = db.Get(&orderInfo, "SELECT yid, hid, uid, user, kcname FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil || orderInfo.Yid == "" {
		sendError(w, "订单不存在", 404)
		return
	}

	orderUIDStr := fmt.Sprintf("%d", orderInfo.UID)
	if !isAdmin && orderUIDStr != fmt.Sprintf("%d", requestUID) {
		sendError(w, "权限不足，无法暂停他人的订单", 403)
		return
	}

	hidStr := orderInfo.Hid

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "pause_service")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到暂停服务模板", 404)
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
			"yid": orderInfo.Yid,
		},
		Input:    map[string]interface{}{},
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
		_, err := db.Exec("UPDATE lc_study_order SET status = '已暂停' WHERE oid = ?", payload.Oid)
		if err != nil {
			sendError(w, "暂停成功，但更新数据库失败", 500)
			return
		}
		insertOrderOpLog(orderInfo.UID, payload.Oid, "用户暂停了该订单")
		// 记录资金日志
		logContent := fmt.Sprintf("用户暂停了订单：%s %s", orderInfo.User, orderInfo.KCname)
		var userMoneyInfo struct {
			Money *string `db:"money"`
		}
		_ = db.Get(&userMoneyInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", orderInfo.UID)
		rem := decimal.NewFromFloat(SafeStringToFloat(userMoneyInfo.Money))
		_ = insertLog("订单暂停", logContent, decimal.Zero, rem, orderInfo.UID)
		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}

func updatePasswordHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Oid      string `json:"oid"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}

	password := strings.TrimSpace(payload.Password)
	if password == "" {
		sendError(w, "密码不能为空", 400)
		return
	}

	requestUID := mustGetUID(r)

	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil || userInfo == nil {
		sendError(w, "用户不存在", 401)
		return
	}
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	type OrderPassRow struct {
		Yid  string `db:"yid"`
		Hid  string `db:"hid"`
		UID  int64  `db:"uid"`
		Pass string `db:"pass"`
	}
	var order OrderPassRow
	err = db.Get(&order, "SELECT yid, hid, uid, pass FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
	if err != nil || order.Yid == "" {
		sendError(w, "订单不存在", 404)
		return
	}

	orderUIDStr := ""
	if order.UID != 0 {
		orderUIDStr = fmt.Sprintf("%d", order.UID)
	}
	if !isAdmin && orderUIDStr != fmt.Sprintf("%d", requestUID) {
		sendError(w, "权限不足，无法修改他人的订单", 403)
		return
	}

	if order.Pass != "" && password == order.Pass {
		sendError(w, "新密码不能与原密码相同", 400)
		return
	}

	hidStr := order.Hid

	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendError(w, "货源配置不存在", 404)
		return
	}

	tplPtr, err := GetTemplateCached(hidStr, "modify_password")
	if err != nil || tplPtr == nil {
		sendError(w, "未找到修改密码模板", 404)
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
			"yid": order.Yid,
		},
		Input: map[string]interface{}{
			"password": password,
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
		_, err := db.Exec("UPDATE lc_study_order SET pass = ? WHERE oid = ?", CleanStr(password), payload.Oid)
		if err != nil {
			sendError(w, "密码修改成功，但更新数据库失败", 500)
			return
		}
		insertOrderOpLog(order.UID, payload.Oid, fmt.Sprintf("用户修改了该订单的密码为%s", password))
		// 记录资金日志
		var orderDetail struct {
			User   string `db:"user"`
			KCname string `db:"kcname"`
		}
		_ = db.Get(&orderDetail, "SELECT user, kcname FROM lc_study_order WHERE oid = ? LIMIT 1", payload.Oid)
		logContent := fmt.Sprintf("修改密码：%s %s，新密码：%s", orderDetail.User, orderDetail.KCname, password)
		var userMoneyInfo struct {
			Money *string `db:"money"`
		}
		_ = db.Get(&userMoneyInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", order.UID)
		rem := decimal.NewFromFloat(SafeStringToFloat(userMoneyInfo.Money))
		_ = insertLog("修改密码", logContent, decimal.Zero, rem, order.UID)
		sendSuccess(w, nil, respMsg)
	} else {
		sendError(w, respMsg, 500)
	}
}

func batchImportRefreshHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Mode string     `json:"mode"` // school_user_pass_kcname | user_pass_kcname | user_kcname
		Rows [][]string `json:"rows"` // 每行是解析后的单元格值
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if len(payload.Rows) == 0 {
		sendError(w, "没有待处理的行数据", 400)
		return
	}
	if payload.Mode == "" {
		sendError(w, "缺少匹配模式参数", 400)
		return
	}

	type queryResult struct {
		School string `db:"school"`
		User   string `db:"user"`
		Pass   string `db:"pass"`
		Kcname string `db:"kcname"`
	}
	type matchResult struct {
		School string `json:"school"`
		User   string `json:"user"`
		Pass   string `json:"pass"`
		Kcname string `json:"kcname"`
		OID    string `json:"oid"`
		Found  bool   `json:"found"`
		Reason string `json:"reason"`
	}

	results := make([]matchResult, 0, len(payload.Rows))

	switch payload.Mode {
	case "school_user_pass_kcname":
		for _, row := range payload.Rows {
			if len(row) < 4 {
				results = append(results, matchResult{Reason: "列数不足4列", Found: false})
				continue
			}
			school, user, pass, kcname := strings.TrimSpace(row[0]), strings.TrimSpace(row[1]), strings.TrimSpace(row[2]), strings.TrimSpace(row[3])
			if school == "" || user == "" {
				results = append(results, matchResult{School: school, User: user, Pass: pass, Kcname: kcname, Reason: "学校或账号为空", Found: false})
				continue
			}
			var oid string
			err := db.Get(&oid, "SELECT oid FROM lc_study_order WHERE school=? AND `user`=? AND `pass`=? AND kcname=? LIMIT 1",
				school, user, pass, kcname)
			if err == nil && oid != "" {
				results = append(results, matchResult{School: school, User: user, Pass: pass, Kcname: kcname, OID: oid, Found: true})
			} else {
				results = append(results, matchResult{School: school, User: user, Pass: pass, Kcname: kcname, Reason: "未找到匹配订单", Found: false})
			}
		}

	case "user_pass_kcname":
		for _, row := range payload.Rows {
			if len(row) < 3 {
				results = append(results, matchResult{Reason: "列数不足3列", Found: false})
				continue
			}
			user, pass, kcname := strings.TrimSpace(row[0]), strings.TrimSpace(row[1]), strings.TrimSpace(row[2])
			if user == "" {
				results = append(results, matchResult{User: user, Pass: pass, Kcname: kcname, Reason: "账号为空", Found: false})
				continue
			}
			var oid string
			err := db.Get(&oid, "SELECT oid FROM lc_study_order WHERE `user`=? AND `pass`=? AND kcname=? LIMIT 1",
				user, pass, kcname)
			if err == nil && oid != "" {
				results = append(results, matchResult{User: user, Pass: pass, Kcname: kcname, OID: oid, Found: true})
			} else {
				results = append(results, matchResult{User: user, Pass: pass, Kcname: kcname, Reason: "未找到匹配订单", Found: false})
			}
		}

	case "user_kcname":
		for _, row := range payload.Rows {
			if len(row) < 2 {
				results = append(results, matchResult{Reason: "列数不足2列", Found: false})
				continue
			}
			user, kcname := strings.TrimSpace(row[0]), strings.TrimSpace(row[1])
			if user == "" {
				results = append(results, matchResult{User: user, Kcname: kcname, Reason: "账号为空", Found: false})
				continue
			}
			var oid string
			err := db.Get(&oid, "SELECT oid FROM lc_study_order WHERE `user`=? AND kcname=? LIMIT 1",
				user, kcname)
			if err == nil && oid != "" {
				results = append(results, matchResult{User: user, Kcname: kcname, OID: oid, Found: true})
			} else {
				results = append(results, matchResult{User: user, Kcname: kcname, Reason: "未找到匹配订单", Found: false})
			}
		}

	default:
		sendError(w, "不支持的匹配模式: "+payload.Mode, 400)
		return
	}

	// 收集所有匹配到的 OID 发起批量补刷
	var matchedOids []string
	var matchedRows []matchResult
	for _, r := range results {
		if r.Found {
			matchedOids = append(matchedOids, r.OID)
			matchedRows = append(matchedRows, r)
		}
	}

	if len(matchedOids) > 0 {
		go func(oids []string) {
			// 复用现有的批量补刷入队逻辑（不阻塞响应）
			submitBatchRefresh(oids)
		}(matchedOids)
	}

	total := len(results)
	successCount := len(matchedRows)
	failCount := total - successCount

	sendSuccess(w, map[string]interface{}{
		"total":         total,
		"success_count": successCount,
		"fail_count":    failCount,
		"submitted":     len(matchedOids) > 0,
		"details":       results,
	}, fmt.Sprintf("共%d条，解析成功%d条，失败%d条，已提交补刷%d条", total, successCount, failCount, len(matchedOids)))
}

// submitBatchRefresh 将 OID 列表推入批量补刷 Worker Pool（复用现有 channel）

func submitBatchRefresh(oids []string) {
	refreshMu.Lock()
	if isRefreshing.Load() {
		refreshMu.Unlock()
		return
	}
	isRefreshing.Store(true)
	refreshMu.Unlock()

	go func() {
		defer isRefreshing.Store(false)

		var batchWg sync.WaitGroup
		batchWg.Add(len(oids))
		var succCount atomic.Int64
		var failCount atomic.Int64

		seen := make(map[string]struct{}, len(oids))
		for _, oid := range oids {
			s := strings.TrimSpace(oid)
			if s == "" {
				batchWg.Done()
				continue
			}
			if _, ok := seen[s]; ok {
				batchWg.Done()
				continue
			}
			seen[s] = struct{}{}
			select {
			case refreshChan <- RefreshTask{
				OID:  s,
				Wg:   &batchWg,
				Succ: &succCount,
				Fail: &failCount,
			}:
			case <-refreshStopCh:
				for range seen {
					batchWg.Done()
				}
				return
			}
		}

		batchWg.Wait()
		SyncLog.With("task_type", "batch_import_refresh").Infof("批量导入补刷完成，共%d个，成功:%d，失败:%d",
			len(seen), succCount.Load(), failCount.Load())
	}()
}

// batchRefundOrderHandler 批量退款（管理员权限）
// 强事务规范：RunInTransactionCtx + decimal 精确计算 + 事务内同步写日志
