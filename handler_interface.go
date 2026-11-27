package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// ================================
// 接口管理 - 请求强类型结构体（带 validator 校验）
// ================================

// encryptedPlaceholder 前端回传时表示"不修改此字段"的占位符
const encryptedPlaceholder = "[已加密]"

type AddInterfaceReq struct {
	Pt     string `json:"pt" validate:"required,max=50"`
	Name   string `json:"name" validate:"required,max=100"`
	URL    string `json:"url" validate:"required,max=500"`
	User   string `json:"user" validate:"max=100"`
	Pass   string `json:"pass"`
	Status int64  `json:"status" validate:"oneof=0 1"`
}

type UpdateInterfaceReq struct {
	Hid    string `json:"hid" validate:"required"`
	Name   string `json:"name" validate:"omitempty,max=100"`
	URL    string `json:"url" validate:"omitempty,max=500"`
	User   string `json:"user" validate:"omitempty,max=100"`
	Pass   string `json:"pass"`
	Status *int64 `json:"status" validate:"omitempty,oneof=0 1"`
}

type DeleteInterfaceReq struct {
	Hids []string `json:"ids" validate:"required,min=1,dive,required"`
}

type DeleteTplReq struct {
	Ids []int64 `json:"ids" validate:"required,min=1"`
}

type SaveTplReq struct {
	ID          *int64 `json:"id,omitempty"`
	Hid         string `json:"hid" validate:"required,max=50"`
	Action      string `json:"action" validate:"required,max=50"`
	Method      string `json:"method" validate:"required,oneof=GET POST PUT DELETE"`
	Path        string `json:"path" validate:"required,max=500"`
	Encode      string `json:"encode" validate:"omitempty,oneof=form json query"`
	ParamsJSON  string `json:"params_json"`
	HeadersJSON string `json:"headers_json"`
	RespMapJSON string `json:"resp_map_json"`
	TimeoutMs   *int   `json:"timeout_ms" validate:"omitempty,min=100,max=90000"`
	Retry       *int   `json:"retry" validate:"omitempty,min=0,max=10"`
	Remark      string `json:"remark"`
	Enabled     *bool  `json:"enabled"`
}

type DryRunReq struct {
	ID        int64                  `json:"id" validate:"required"`
	HuoyuanID *int64                 `json:"huoyuan_id,omitempty"`
	Input     map[string]interface{} `json:"input,omitempty"`
}

// QueryGoodsReq 已移除

// ================================
// 接口管理处理器
// ================================

func getInterfaceListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	statusStr := strings.TrimSpace(r.URL.Query().Get("status"))
	var statusFilter *int
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			statusFilter = &v
		}
	}

	_, pageSize, offset := getPageParams(r)

	query := "SELECT hid, pt, name, url, `user`, `pass`, status FROM lc_study_huoyuan WHERE 1=1"
	args := []interface{}{}
	if name != "" {
		query += " AND name LIKE ?"
		args = append(args, "%"+name+"%")
	}
	if statusFilter != nil {
		query += " AND status = ?"
		args = append(args, *statusFilter)
	}
	query += " ORDER BY hid DESC LIMIT ? OFFSET ?"
	args = append(args, pageSize, offset)

	var huoyuanList []HuoyuanRow
	if err := db.SelectContext(ctx, &huoyuanList, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(huoyuanList))
	for _, h := range huoyuanList {
		// 解密成功，敏感信息标记为已加密
		item := map[string]interface{}{
			"hid":    h.Hid,
			"pt":     h.Pt,
			"name":   h.Name,
			"url":    "[已加密]",
			"user":   "[已加密]",
			"pass":   "[已加密]",
			"status": 1,
		}
		records = append(records, item)
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_huoyuan WHERE 1=1"
	countArgs := []interface{}{}
	if name != "" {
		countQuery += " AND name LIKE ?"
		countArgs = append(countArgs, "%"+name+"%")
	}
	if statusFilter != nil {
		countQuery += " AND status = ?"
		countArgs = append(countArgs, *statusFilter)
	}
	_ = db.GetContext(ctx, &total, countQuery, countArgs...)

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "请求成功")
}

func addInterfaceHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req AddInterfaceReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：平台名称和货源名称不能为空", 400)
		return
	}
	// 对敏感字段加密后再存入数据库
	encryptedURL := req.URL
	encryptedUser := req.User
	encryptedPass := req.Pass

	// 加密 url
	if req.URL != "" {
		encryptedURL, _ = huoyuanEncrypt(req.URL)
	}
	// 加密 user
	if req.User != "" {
		encryptedUser, _ = huoyuanEncrypt(req.User)
	}
	// 加密 pass
	if req.Pass != "" {
		encryptedPass, _ = huoyuanEncrypt(req.Pass)
	}

	res, err := db.ExecContext(ctx,
		"INSERT INTO lc_study_huoyuan (pt, name, url, `user`, `pass`, status) VALUES (?, ?, ?, ?, ?, ?)",
		CleanStr(req.Pt), CleanStr(req.Name), encryptedURL,
		encryptedUser, encryptedPass, req.Status)
	if err != nil {
		sendError(w, "插入失败", 500)
		return
	}
	lastId, _ := res.LastInsertId()
	// 清除缓存，下次查询时自动重新加载
	HuoyuanCache.Delete(CleanStr(req.Pt))
	HuoyuanCache.Delete(strconv.FormatInt(lastId, 10))
	HuoyuanCache.Delete("name:星途")
	HuoyuanCache.Delete(pjHuoyuanCacheKey)
	HuoyuanCache.Delete(jzHuoyuanCacheKey)
	sendSuccess(w, map[string]interface{}{"hid": lastId}, "新增成功")
}

func updateInterfaceHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}

	// 先用 gjson 提取必填 hid，再用强类型解析其余字段
	hidRaw := gjson.Get(string(bodyBytes), "hid")
	if !hidRaw.Exists() || hidRaw.Int() == 0 {
		sendError(w, "hid 必须提供", 400)
		return
	}
	hid := hidRaw.Int()

	var req UpdateInterfaceReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：hid 不能为空", 400)
		return
	}

	// 通过缓存获取原数据用于比对（缓存中是解密后的明文）
	oldRow, err := GetHuoyuanByHidCached(ctx, hidRaw.String())
	if err != nil {
		sendError(w, "记录不存在", 404)
		return
	}

	setParts := []string{}
	args := []interface{}{}

	if req.Name != "" {
		setParts = append(setParts, "name = ?")
		args = append(args, CleanStr(req.Name))
	}
	// url: 跳过 pt 字段和 [已加密] 占位符
	if req.URL != "" && req.URL != encryptedPlaceholder && req.URL != oldRow.URL {
		encryptedURL, err := huoyuanEncrypt(req.URL)
		if err != nil {
			sendError(w, "加密处理失败", 500)
			return
		}
		setParts = append(setParts, "url = ?")
		args = append(args, encryptedURL)
	}
	// user: 跳过 [已加密] 占位符
	if req.User != "" && req.User != encryptedPlaceholder && req.User != oldRow.User {
		encryptedUser, err := huoyuanEncrypt(req.User)
		if err != nil {
			sendError(w, "加密处理失败", 500)
			return
		}
		setParts = append(setParts, "`user` = ?")
		args = append(args, encryptedUser)
	}
	// pass: 跳过 [已加密] 占位符
	if req.Pass != "" && req.Pass != encryptedPlaceholder && req.Pass != oldRow.Pass {
		encryptedPass, err := huoyuanEncrypt(req.Pass)
		if err != nil {
			sendError(w, "加密处理失败", 500)
			return
		}
		setParts = append(setParts, "`pass` = ?")
		args = append(args, encryptedPass)
	}
	if req.Status != nil {
		setParts = append(setParts, "status = ?")
		args = append(args, *req.Status)
	}
	if len(setParts) == 0 {
		// 即使没有字段更新，也清除缓存（前端可能只改了 status）
		HuoyuanCache.Delete(oldRow.Pt)
		HuoyuanCache.Delete(oldRow.Hid)
		HuoyuanCache.Delete(pjHuoyuanCacheKey)
		HuoyuanCache.Delete(jzHuoyuanCacheKey)
		sendSuccess(w, nil, "没有字段需要更新")
		return
	}
	args = append(args, hid)

	query := "UPDATE lc_study_huoyuan SET " + strings.Join(setParts, ", ") + " WHERE hid = ?"
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "更新失败", 500)
		return
	}
	// 清除缓存，下次查询时自动重新加载
	HuoyuanCache.Delete(oldRow.Pt)
	HuoyuanCache.Delete(oldRow.Hid)
	HuoyuanCache.Delete("name:星途")
	HuoyuanCache.Delete(pjHuoyuanCacheKey)
	HuoyuanCache.Delete(jzHuoyuanCacheKey)
	sendSuccess(w, nil, "更新成功")
}

func deleteInterfaceHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req DeleteInterfaceReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "ids 不能为空", 400)
		return
	}

	hids := make([]int64, len(req.Hids))
	for i, v := range req.Hids {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			sendError(w, "ID 格式错误", 400)
			return
		}
		hids[i] = id
	}
	// 删除前先查一遍，删除后批量清除缓存
	type ptRow struct {
		Pt string `db:"pt"`
	}
	ptArgs := make([]interface{}, len(req.Hids))
	for i, v := range req.Hids {
		ptArgs[i] = v
	}
	ptPlaceholders := strings.Repeat("?,", len(req.Hids))
	ptPlaceholders = ptPlaceholders[:len(ptPlaceholders)-1]
	var pts []ptRow
	_ = db.SelectContext(ctx, &pts, "SELECT pt FROM lc_study_huoyuan WHERE hid IN ("+ptPlaceholders+")", ptArgs...)

	placeholders := strings.Repeat("?,", len(hids))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_huoyuan WHERE hid IN (" + placeholders + ")"
	args := make([]interface{}, len(hids))
	for i, v := range hids {
		args[i] = v
	}
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	// 清除缓存
	for _, p := range pts {
		HuoyuanCache.Delete(p.Pt)
	}
	for _, hidStr := range req.Hids {
		HuoyuanCache.Delete(hidStr)
	}
	HuoyuanCache.Delete("name:星途")
	HuoyuanCache.Delete(pjHuoyuanCacheKey)
	HuoyuanCache.Delete(jzHuoyuanCacheKey)
	sendSuccess(w, nil, "删除成功")
}

// ================================
// 模板管理处理器
// ================================

func getTplListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, pageSize, offset := getPageParams(r)

	hid := strings.TrimSpace(r.URL.Query().Get("hid"))
	action := strings.TrimSpace(r.URL.Query().Get("action"))

	var statusFilter *bool
	if statusStr := strings.TrimSpace(r.URL.Query().Get("status")); statusStr != "" {
		if statusVal, err := strconv.Atoi(statusStr); err == nil && (statusVal == 0 || statusVal == 1) {
			enabledVal := statusVal == 1
			statusFilter = &enabledVal
		}
	}

	query := "SELECT id, hid, action, method, path, encode, " +
		"params_json, " +
		"headers_json, " +
		"resp_map_json, " +
		"timeout_ms, retry, remark, enabled " +
		"FROM lc_study_wk_api_tpl WHERE 1=1"
	args := []interface{}{}
	if hid != "" {
		query += " AND hid = ?"
		args = append(args, hid)
	}
	if action != "" {
		query += " AND action = ?"
		args = append(args, action)
	}
	if statusFilter != nil {
		query += " AND enabled = ?"
		args = append(args, *statusFilter)
	}
	query += " ORDER BY id DESC LIMIT ? OFFSET ?"
	args = append(args, pageSize, offset)

	type ApiTplRow struct {
		ID          int64   `db:"id"`
		Pt          string  `db:"hid"`
		Action      string  `db:"action"`
		Method      string  `db:"method"`
		Path        string  `db:"path"`
		Encode      string  `db:"encode"`
		ParamsJson  *string `db:"params_json"`
		HeadersJson *string `db:"headers_json"`
		RespMapJson *string `db:"resp_map_json"`
		TimeoutMs   *int64  `db:"timeout_ms"`
		Retry       *int64  `db:"retry"`
		Remark      *string `db:"remark"`
		Enabled     *int64  `db:"enabled"`
	}

	var apiRows []ApiTplRow
	if err := db.SelectContext(ctx, &apiRows, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(apiRows))
	for _, r := range apiRows {
		item := map[string]interface{}{
			"id":            r.ID,
			"hid":           r.Pt,
			"action":        r.Action,
			"method":        r.Method,
			"path":          r.Path,
			"encode":        r.Encode,
			"params_json":   SafeStr(r.ParamsJson),
			"headers_json":  SafeStr(r.HeadersJson),
			"resp_map_json": SafeStr(r.RespMapJson),
			"timeout_ms":    r.TimeoutMs,
			"retry":         r.Retry,
			"remark":        r.Remark,
			"enabled":       r.Enabled,
		}
		records = append(records, item)
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_wk_api_tpl WHERE 1=1"
	countArgs := []interface{}{}
	if hid != "" {
		countQuery += " AND hid = ?"
		countArgs = append(countArgs, hid)
	}
	if action != "" {
		countQuery += " AND action = ?"
		countArgs = append(countArgs, action)
	}
	if statusFilter != nil {
		countQuery += " AND enabled = ?"
		countArgs = append(countArgs, *statusFilter)
	}
	_ = db.GetContext(ctx, &total, countQuery, countArgs...)

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "查询成功")
}

func saveTplHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求体失败", 400)
		return
	}

	var req SaveTplReq
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数不完整：货源 ID、操作类型、请求方法、路径 不能为空", 400)
		return
	}
	if req.Action == pullOrderSyncTplAction {
		if err := pullOrderSyncValidateRespMap(pullOrderSyncParseRespMap(&req.RespMapJSON)); err != nil {
			sendError(w, "批量拉单配置错误："+err.Error(), 400)
			return
		}
	}

	timeoutMs := 10000
	if req.TimeoutMs != nil {
		timeoutMs = *req.TimeoutMs
	}
	retry := 0
	if req.Retry != nil {
		retry = *req.Retry
	}
	enabled := 1
	if req.Enabled != nil && !*req.Enabled {
		enabled = 0
	}

	if req.ID != nil && *req.ID > 0 {
		_, err := db.ExecContext(ctx,
			`UPDATE lc_study_wk_api_tpl SET
				hid=?, action=?, method=?, path=?, encode=?,
				params_json=?, headers_json=?, resp_map_json=?,
				timeout_ms=?, retry=?, remark=?, enabled=?,
				updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			CleanStr(req.Hid), CleanStr(req.Action), CleanStr(req.Method),
			CleanStr(req.Path), CleanStr(req.Encode),
			CleanStr(req.ParamsJSON), CleanStr(req.HeadersJSON),
			CleanStr(req.RespMapJSON),
			timeoutMs, retry, CleanStr(req.Remark), enabled, *req.ID)
		if err != nil {
			sendError(w, "更新失败", 500)
			return
		}
		InvalidateTemplateCache(req.Hid, req.Action)
		sendSuccess(w, nil, "更新成功")
		return
	}

	res, err := db.ExecContext(ctx,
		`INSERT INTO lc_study_wk_api_tpl
			(hid, action, method, path, encode, params_json, headers_json, resp_map_json,
			 timeout_ms, retry, remark, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		CleanStr(req.Hid), CleanStr(req.Action), CleanStr(req.Method),
		CleanStr(req.Path), CleanStr(req.Encode),
		CleanStr(req.ParamsJSON), CleanStr(req.HeadersJSON),
		CleanStr(req.RespMapJSON),
		timeoutMs, retry, CleanStr(req.Remark), enabled)
	if err != nil {
		sendError(w, "插入失败", 500)
		return
	}
	lastId, _ := res.LastInsertId()
	InvalidateTemplateCache(req.Hid, req.Action)
	sendSuccess(w, map[string]interface{}{"id": lastId}, "保存成功")
}

func deleteTplHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req DeleteTplReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "ids 不能为空", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.Ids))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_wk_api_tpl WHERE id IN (" + placeholders + ")"
	args := make([]interface{}, len(req.Ids))
	for i, v := range req.Ids {
		args[i] = v
	}
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	InvalidateTemplateCache("", "")
	sendSuccess(w, nil, "删除成功")
}

// dryRunTplHandler 模板试运行（gjson 极简比对，无类型断言屎山）
func dryRunTplHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req DryRunReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "id 必须提供", 400)
		return
	}

	type ApiTplEditRow struct {
		ID          int64   `db:"id"`
		Pt          *string `db:"pt"`
		Action      *string `db:"action"`
		Method      *string `db:"method"`
		Path        *string `db:"path"`
		Encode      *string `db:"encode"`
		ParamsJson  *string `db:"params_json"`
		HeadersJson *string `db:"headers_json"`
		RespMapJson *string `db:"resp_map_json"`
		SuccessRule *string `db:"success_rule"`
		TimeoutMs   *int    `db:"timeout_ms"`
		Retry       *int    `db:"retry"`
		Remark      *string `db:"remark"`
		Enabled     *bool   `db:"enabled"`
	}
	var tplRow ApiTplEditRow
	err := db.GetContext(ctx, &tplRow,
		`SELECT id, hid AS pt, action, method, path, encode,
			params_json,
			headers_json,
			resp_map_json,
			success_rule,
			timeout_ms, retry,
			remark,
			enabled
		 FROM lc_study_wk_api_tpl WHERE id = ? LIMIT 1`, req.ID)
	if err != nil {
		sendError(w, "查询模板失败", 500)
		return
	}

	tpl := ApiTemplate{
		ID:          tplRow.ID,
		Pt:          tplRow.Pt,
		Action:      tplRow.Action,
		Method:      tplRow.Method,
		Path:        tplRow.Path,
		Encode:      tplRow.Encode,
		ParamsJSON:  tplRow.ParamsJson,
		HeadersJSON: tplRow.HeadersJson,
		RespMapJSON: tplRow.RespMapJson,
		SuccessRule: tplRow.SuccessRule,
		TimeoutMs:   tplRow.TimeoutMs,
		Retry:       tplRow.Retry,
		Enabled:     tplRow.Enabled,
	}

	huoyuanID := req.HuoyuanID
	if huoyuanID == nil && tpl.Pt != nil && *tpl.Pt != "" {
		var hid int64
		if err := db.GetContext(ctx, &hid,
			"SELECT hid FROM lc_study_huoyuan WHERE hid = ? AND status = 1 LIMIT 1", *tpl.Pt); err == nil {
			huoyuanID = &hid
		}
	}

	var baseURL string
	huoyuan := make(map[string]interface{})
	if huoyuanID != nil {
		huoyuanInfo, err := GetHuoyuanByHidCached(ctx, strconv.FormatInt(*huoyuanID, 10))
		if err == nil && huoyuanInfo != nil {
			if huoyuanInfo.URL != "" {
				baseURL = huoyuanInfo.URL
			}
			if huoyuanInfo.Pt != "" {
				huoyuan["pt"] = huoyuanInfo.Pt
			}
			if huoyuanInfo.Name != "" {
				huoyuan["name"] = huoyuanInfo.Name
			}
			if huoyuanInfo.User != "" {
				huoyuan["user"] = huoyuanInfo.User
			}
			if huoyuanInfo.Pass != "" {
				huoyuan["pass"] = huoyuanInfo.Pass
			}
			if huoyuanInfo.Hid != "" {
				huoyuan["hid"] = huoyuanInfo.Hid
			}
		}
	}

	cb := &ContextBundle{
		Huoyuan:  huoyuan,
		Order:    map[string]interface{}{},
		Input:    req.Input,
		Ddremark: nil,
	}

	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)
	if err != nil {
		sendUpstreamError(w, err, "执行失败", -1)
		return
	}

	// gjson 极简比对：全部转 String 一行比较
	if tpl.Action != nil && *tpl.Action == pullOrderSyncTplAction {
		cfg := pullOrderSyncParseRespMap(tpl.RespMapJSON)
		if err := pullOrderSyncValidateRespMap(cfg); err != nil {
			sendError(w, "批量拉单配置错误："+err.Error(), 400)
			return
		}
		rows, count, mapErr := pullOrderSyncMapRows(fmt.Sprint(result["raw"]), cfg)
		preview := map[string]interface{}{"rows": rows, "row_count": count}
		isSuccess, _ := result["success"].(bool)
		if mapErr != nil {
			preview["mapping_error"] = mapErr.Error()
			isSuccess = false
		}
		sendSuccess(w, map[string]interface{}{"id": tpl.ID, "raw": result["raw"], "data": preview, "success": isSuccess}, "试运行完成，未回写订单或水位")
		return
	}
	isSuccess := false
	var respMapCfg struct {
		SuccessPath  string            `json:"success_path"`
		SuccessValue interface{}       `json:"success_value"`
		Map          map[string]string `json:"map"`
	}
	if tpl.RespMapJSON != nil && len(*tpl.RespMapJSON) > 0 {
		_ = json.Unmarshal([]byte(*tpl.RespMapJSON), &respMapCfg)
	}
	if respMapCfg.SuccessPath != "" && respMapCfg.SuccessValue != nil && respMapCfg.Map != nil {
		if path, ok := respMapCfg.Map[respMapCfg.SuccessPath]; ok {
			resultJSON, _ := json.Marshal(result["data"])
			actualValStr := gjson.Get(string(resultJSON), path).String()
			expectedValStr := fmt.Sprintf("%v", respMapCfg.SuccessValue)
			isSuccess = (actualValStr == expectedValStr)
		}
	}

	sendSuccess(w, map[string]interface{}{
		"id":      tpl.ID,
		"raw":     result["raw"],
		"data":    result["data"],
		"success": isSuccess,
	}, preferUpstreamMessage(fmt.Sprint(result["raw"]), "试运行完成"))
}
