package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// editOrderReq 龙龙订单修改请求体。
// remarks/city/config 用 *string 区分三态：字段缺失或 null=不修改；""=清空；有值=设置。
// password 空串=不修改。
type editOrderReq struct {
	Oid         string  `json:"oid"`
	Remarks     *string `json:"remarks"`
	City        *string `json:"city"`
	Config      *string `json:"config"`
	Password    string  `json:"password"`
	AutoReorder bool    `json:"autoReorder"`
}

// editLongLongOrderHandler 调用龙龙上游 /api/editOrders 修改订单备注/城市/配置/密码，
// autoReorder=true 时由上游负责重置待处理并重新入队（本地不补单）。
func editLongLongOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req editOrderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if strings.TrimSpace(req.Oid) == "" {
		sendError(w, "订单ID无效", 400)
		return
	}

	uid := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(uid)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	msg, err := execEditOrder(r.Context(), req, uid, isAdmin)
	if err != nil {
		sendError(w, err.Error(), -1)
		return
	}
	sendSuccess(w, map[string]interface{}{"oid": req.Oid}, msg)
}

// execEditOrder 执行龙龙改单核心流程（供内部 handler 与对接 API 复用）。
// requesterUID/isAdmin 用于归属校验；非管理员只能改自己的订单。成功返回提示信息。
func execEditOrder(ctx context.Context, req editOrderReq, requesterUID int64, isAdmin bool) (string, error) {
	// 1. 查订单：校验归属 + yid 非空
	var order struct {
		CID      int64  `db:"cid"`
		UID      int64  `db:"uid"`
		Yid      string `db:"yid"`
		Ddremark string `db:"ddremark"`
	}
	err := db.GetContext(ctx, &order, "SELECT cid, uid, IFNULL(yid, '') AS yid, IFNULL(ddremark, '') AS ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", req.Oid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", errors.New("未找到订单")
		}
		return "", errors.New("查询订单失败")
	}
	if !isAdmin && order.UID != requesterUID {
		return "", errors.New("无权修改该订单")
	}
	if strings.TrimSpace(order.Yid) == "" {
		return "", errors.New("订单尚未下单成功，无法修改")
	}

	// 2. 取商品渠道
	classInfo, ok := GetClassByCid(order.CID)
	if !ok || classInfo.Docking == "" {
		return "", errors.New("未找到商品的下单渠道配置")
	}

	// 3. 取 update_order 模板（path/method/timeout/headers/resp_map）
	tplPtr, err := GetTemplateCached(classInfo.Docking, "update_order")
	if err != nil {
		return "", errors.New("查询模板失败")
	}
	if tplPtr == nil || tplPtr.Path == nil {
		return "", errors.New("未配置改单模板")
	}
	tpl := *tplPtr

	// 4. 取货源凭据
	huoyuanRow, err := GetHuoyuanByHidCached(ctx, classInfo.Docking)
	if err != nil || huoyuanRow == nil {
		return "", errors.New("未找到有效的货源配置")
	}

	// 5. 手工构造 JSON body（保留 bool/数组/三态 null 的正确类型）
	reqBody := map[string]interface{}{
		"uid":         huoyuanRow.User,
		"key":         huoyuanRow.Pass,
		"ids":         []string{order.Yid},
		"autoReorder": req.AutoReorder,
	}
	if req.Remarks != nil {
		reqBody["remarks"] = *req.Remarks
	}
	if req.City != nil {
		reqBody["city"] = *req.City
	}
	if req.Config != nil {
		reqBody["config"] = *req.Config
	}
	if req.Password != "" {
		reqBody["password"] = req.Password
	}

	bodyBytes, _ := json.Marshal(reqBody)

	// Build the same context used by the generic template executor so
	// headers_json can reference credentials and order/request values.  The
	// request body remains deliberately explicit: params_json must not be able
	// to change its required uid/key/ids/autoReorder types.
	cb := buildOrderEditTemplateContext(req, order.CID, order.UID, order.Yid, order.Ddremark, huoyuanRow)
	headers, err := buildOrderEditHeaders(tpl.HeadersJSON, cb)
	if err != nil {
		return "", errors.New("改单模板请求头配置无效: " + err.Error())
	}

	// 6. 构建请求 URL（沿用模板 path，货源 URL 为 base）
	fullURL := buildUpstreamURL(huoyuanRow.URL, *tpl.Path)

	timeoutDuration := 2 * time.Minute
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeoutDuration)
	defer cancel()

	method := http.MethodPost
	if tpl.Method != nil && *tpl.Method != "" {
		method = *tpl.Method
	}

	respBytes, err := CallExternalAPIRaw(reqCtx, method, fullURL, headers, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", errors.New("改单请求失败: " + err.Error())
	}

	// 7. 解析结果（成功判断 code==200 等由模板 resp_map 决定）
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, msg, _ := ParseAPIResponse(string(respBytes), respMapCfg, cb)

	if !isSuccess {
		if strings.TrimSpace(msg) == "" {
			msg = "改单失败"
		}
		return "", errors.New(msg)
	}

	// 8. 同步更新本地 ddremark（仅成功时）
	mergeAndSaveDdremark(ctx, req.Oid, order.Ddremark, req.Remarks, req.City, req.Config)

	if strings.TrimSpace(msg) == "" {
		msg = "修改成功"
	}
	return msg, nil
}

// buildOrderEditTemplateContext builds the values exposed to update_order
// header templates.  It intentionally includes the decrypted upstream
// credentials, the local/order identifiers, submitted edit values, and the
// existing ddremark object.  This keeps header interpolation useful without
// making params_json responsible for the required JSON request body.
func buildOrderEditTemplateContext(req editOrderReq, cid, uid int64, yid, rawDdremark string, huoyuan *HuoyuanRow) *ContextBundle {
	huoyuanCtx := map[string]interface{}{}
	if huoyuan != nil {
		huoyuanCtx = map[string]interface{}{
			"hid":  huoyuan.Hid,
			"pt":   huoyuan.Pt,
			"name": huoyuan.Name,
			"url":  huoyuan.URL,
			"user": huoyuan.User,
			"pass": huoyuan.Pass,
		}
	}

	orderCtx := map[string]interface{}{
		"oid": req.Oid,
		"yid": yid,
		"cid": cid,
		"uid": uid,
	}
	inputCtx := map[string]interface{}{
		"oid":         req.Oid,
		"yid":         yid,
		"remarks":     stringPtrValue(req.Remarks),
		"city":        stringPtrValue(req.City),
		"config":      stringPtrValue(req.Config),
		"password":    req.Password,
		"autoReorder": req.AutoReorder,
	}

	ddremarkCtx := map[string]interface{}{}
	if strings.TrimSpace(rawDdremark) != "" {
		if err := json.Unmarshal([]byte(rawDdremark), &ddremarkCtx); err != nil || ddremarkCtx == nil {
			ddremarkCtx = map[string]interface{}{}
		}
	}

	return &ContextBundle{
		Huoyuan:   huoyuanCtx,
		Order:     orderCtx,
		Orderform: map[string]interface{}{},
		Input:     inputCtx,
		Ddremark:  ddremarkCtx,
	}
}

func stringPtrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// buildOrderEditHeaders renders update_order headers_json and supplies the
// JSON content type required by the hand-built request body.  Template values
// override defaults (including Content-Type); header names are canonicalized
// so Content-Type matching is case-insensitive and deterministic.
func buildOrderEditHeaders(headersJSON *string, cb *ContextBundle) (map[string]string, error) {
	var raw []byte
	if headersJSON != nil {
		raw = []byte(*headersJSON)
	}
	rendered, err := renderTemplateStringMap(raw, cb, "headers_json")
	if err != nil {
		return nil, err
	}

	headers := map[string]string{
		"Content-Type": "application/json",
	}
	for key, value := range rendered {
		name := http.CanonicalHeaderKey(strings.TrimSpace(key))
		if name == "" {
			continue
		}
		for existing := range headers {
			if strings.EqualFold(existing, name) {
				delete(headers, existing)
			}
		}
		headers[name] = value
	}
	return headers, nil
}

// mergeAndSaveDdremark 按本次提交的字段合并写回本地 ddremark。
// nil=不动该字段；""=删除该键（清空）；有值=覆盖。字段名以上游为准：remarks→remark、city→proxyIp、config→config。
func mergeAndSaveDdremark(ctx context.Context, oid, rawDdremark string, remarks, city, config *string) {
	m := map[string]interface{}{}
	if rawDdremark != "" {
		_ = json.Unmarshal([]byte(rawDdremark), &m)
	}
	applyField := func(key string, val *string) {
		if val == nil {
			return
		}
		if *val == "" {
			delete(m, key)
			return
		}
		m[key] = *val
	}
	applyField("remark", remarks)
	applyField("proxyIp", city)
	applyField("config", config)

	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_, _ = db.ExecContext(ctx, "UPDATE lc_study_order SET ddremark = ? WHERE oid = ?", string(b), oid)
}

// buildUpstreamURL 拼接货源 base 与模板 path；path 已是绝对 URL 时直接返回。
func buildUpstreamURL(baseURL, path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	base := strings.TrimRight(baseURL, "/")
	if base != "" && !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	return base + "/" + strings.TrimLeft(path, "/")
}

// getOrderEditInfoHandler 返回改单弹窗所需：cid、yid、当前 ddremark、商品 remarks 结构、是否可改密。
func getOrderEditInfoHandler(w http.ResponseWriter, r *http.Request) {
	oid := strings.TrimSpace(r.URL.Query().Get("oid"))
	if oid == "" {
		sendError(w, "订单ID无效", 400)
		return
	}
	uid := mustGetUID(r)

	var order struct {
		CID      int64  `db:"cid"`
		UID      int64  `db:"uid"`
		Yid      string `db:"yid"`
		Ddremark string `db:"ddremark"`
	}
	err := db.Get(&order, "SELECT cid, uid, IFNULL(yid, '') AS yid, IFNULL(ddremark, '') AS ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			sendError(w, "未找到订单", -1)
			return
		}
		sendError(w, "查询订单失败", 500)
		return
	}
	userInfo, _ := queryUserInfoByUID(uid)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	if !isAdmin && order.UID != uid {
		sendError(w, "无权查看该订单", 403)
		return
	}

	classInfo, ok := GetClassByCid(order.CID)
	if !ok {
		sendError(w, "商品不存在或已下架", -1)
		return
	}

	ddremarkObj := map[string]interface{}{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkObj)
	}

	sendSuccess(w, map[string]interface{}{
		"cid":            order.CID,
		"yid":            order.Yid,
		"ddremark":       ddremarkObj,
		"remarks":        classInfo.Remarks,
		"can_modify_pwd": classInfo.CanModifyPwd,
	}, "查询成功")
}
