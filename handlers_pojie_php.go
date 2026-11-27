package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// Both names expose the same account-scoped protocol used by the PHP package.
func registerPojieDockEndpoints(router chi.Router) {
	handler := pjPHPAuthMiddleware(http.HandlerFunc(pjPHPHandler))
	serve := func(w http.ResponseWriter, r *http.Request) {
		// Quote, account lookup and the durable submission can span several calls.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(180 * time.Second))
		handler.ServeHTTP(w, r)
	}
	router.Post("/upstream.php", serve)
	router.Post("/api.php", serve)
}

func pjPHPWrite(w http.ResponseWriter, success bool, code int, message string, fields map[string]any) {
	out := map[string]any{}
	for key, value := range fields {
		out[key] = value
	}
	out["success"], out["code"], out["message"] = success, code, pjSafeText(message, "操作暂未完成，请核对原请求")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func pjPHPError(w http.ResponseWriter, message string, code int) {
	pjPHPWrite(w, false, code, message, nil)
}

func pjPHPInput(r *http.Request) (map[string]any, error) {
	input := map[string]any{}
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		decoder := json.NewDecoder(r.Body)
		decoder.UseNumber()
		if decoder.Decode(&input) != nil || input == nil {
			return nil, fmt.Errorf("请求内容须为 JSON 对象")
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			return nil, fmt.Errorf("请求内容格式不正确")
		}
	} else {
		if err := r.ParseForm(); err != nil {
			return nil, fmt.Errorf("请求内容格式不正确")
		}
		for key, values := range r.PostForm {
			if len(values) > 0 {
				input[key] = values[len(values)-1]
			}
		}
		for _, key := range []string{"run_days", "images"} {
			if values, exists := r.PostForm[key+"[]"]; exists {
				input[key] = values
			}
		}
	}
	if _, exists := input["act"]; !exists {
		input["act"] = r.URL.Query().Get("act")
	}
	return input, nil
}

func pjPHPAuthMiddleware(next http.Handler) http.Handler {
	auth := apiKeyAuthMiddlewareWithError(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var active int
		if db.GetContext(r.Context(), &active, "SELECT COALESCE(active,1) FROM lc_study_user WHERE uid=?", mustGetUID(r)) != nil {
			pjPHPError(w, "账号状态读取失败", 503)
			return
		}
		if active != 1 {
			pjPHPError(w, "账号已停用", 403)
			return
		}
		next.ServeHTTP(w, r)
	}), pjPHPError)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			pjPHPError(w, "该操作仅支持 POST 请求", 405)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		input, err := pjPHPInput(r)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return
		}
		input["uid"] = firstNonEmpty(copPHPString(input["login_uid"]), copPHPString(input["uid"]), copPHPString(input["admin"]))
		input["key"] = firstNonEmpty(copPHPString(input["login_key"]), copPHPString(input["key"]), copPHPString(input["token"]))
		auth.ServeHTTP(w, thunderPHPRequest(r, input))
	})
}

func pjPHPCall(r *http.Request, handler http.HandlerFunc, input any, query url.Values) gjson.Result {
	request := thunderPHPRequest(r, input)
	target := *r.URL
	request.URL = &target
	request.URL.RawQuery = query.Encode()
	buffer := &copPHPBufferedResponse{header: make(http.Header)}
	handler(buffer, request)
	return gjson.ParseBytes(buffer.body.Bytes())
}

func pjPHPRelay(w http.ResponseWriter, result gjson.Result) {
	fields := map[string]any{}
	if result.Get("data").Exists() {
		fields["data"] = result.Get("data").Value()
	}
	ok := result.Get("success").Bool()
	message := firstNonEmpty(result.Get("message").String(), result.Get("msg").String(), "操作失败")
	code := 200
	if !ok {
		code = max(400, int(result.Get("code").Int()))
		if pjUncertainPattern.MatchString(message) {
			fields["pending"] = true
		}
	}
	pjPHPWrite(w, ok, code, message, fields)
}

var pjPHPRequestPattern = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{16,64}$`)

func pjPHPRequestID(uid int64, reference string) (string, error) {
	if !pjPHPRequestPattern.MatchString(reference) {
		return "", fmt.Errorf("请求编号须为 16 至 64 位字母、数字或 _.:-")
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("pojie-dock:%d:%s", uid, reference))).String(), nil
}

func pjPHPYID(id int64) string { return "pjg-" + strconv.FormatInt(id, 10) }

func pjPHPOrderID(value any) (int64, error) {
	text := copPHPString(value)
	if !strings.HasPrefix(text, "pjg-") {
		return 0, fmt.Errorf("订单编号不正确")
	}
	text = strings.TrimPrefix(text, "pjg-")
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != text {
		return 0, fmt.Errorf("订单编号不正确")
	}
	return id, nil
}

func pjPHPInt(value any, fallback, maximum int) (int, error) {
	if value == nil || copPHPString(value) == "" {
		return fallback, nil
	}
	text := copPHPString(value)
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > maximum || strconv.Itoa(n) != text {
		return 0, fmt.Errorf("次数或页码不正确")
	}
	return n, nil
}

func pjPHPForm(input map[string]any) (pjForm, error) {
	f := pjForm{Platform: copPHPString(input["platform"]), User: copPHPString(input["user"]), Pass: copPHPString(input["pass"])}
	fields := map[string]*string{"school": &f.School, "school_id": &f.SchoolID, "schoolno": &f.SchoolNo, "campus_id": &f.CampusID, "fence": &f.Fence, "start_date": &f.StartDate, "start_time": &f.StartTime, "end_time": &f.EndTime, "rule": &f.Rule, "pace": &f.Pace, "ra_id": &f.RAID, "plan_code": &f.PlanCode, "fence_code": &f.FenceCode, "origin_lat": &f.OriginLat, "origin_lng": &f.OriginLng, "run_type": &f.RunType}
	for key, target := range fields {
		*target = copPHPString(input[key])
	}
	var err error
	f.RunTimes, err = pjPHPInt(input["run_times"], 1, 200)
	if err != nil {
		return f, err
	}
	f.Distance, err = decimal.NewFromString(firstNonEmpty(copPHPString(input["distance"]), "2"))
	if err != nil {
		return f, fmt.Errorf("跑步距离不正确")
	}
	if f.StartDate == "" {
		f.StartDate = time.Now().Format("2006-01-02")
	}
	if f.StartTime == "" {
		f.StartTime = "06:20"
	}
	if f.EndTime == "" {
		f.EndTime = "07:20"
	}
	if f.Rule == "" {
		f.Rule = "计分跑"
	}
	days := input["run_days"]
	if days == nil {
		days = "1,2,3,4,5"
	}
	var values []string
	switch value := days.(type) {
	case string:
		values = strings.Split(value, ",")
	case []string:
		values = value
	case []any:
		for _, day := range value {
			values = append(values, copPHPString(day))
		}
	default:
		return f, fmt.Errorf("跑步周期不正确")
	}
	for _, day := range values {
		n, e := pjPHPInt(strings.TrimSpace(day), 0, 7)
		if e != nil || n == 0 {
			return f, fmt.Errorf("跑步周期不正确")
		}
		f.RunDays = append(f.RunDays, n)
	}
	if value, exists := input["use_face"]; exists {
		switch copPHPString(value) {
		case "1", "true":
			f.UseFace = true
		case "0", "false", "":
		default:
			return f, fmt.Errorf("人脸选项不正确")
		}
	}
	if value := copPHPString(input["runs_per_day"]); value != "" && value != "0" {
		f.RunsPerDay, err = pjPHPInt(value, 0, 1)
		if err != nil {
			return f, err
		}
	}
	return f, pjValidateForm(f)
}

func pjPHPOrderData(row pjOrderRow) (map[string]any, error) {
	view, err := pjView(row)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, fmt.Errorf("订单信息不可读取")
	}
	data := map[string]any{}
	if json.Unmarshal(raw, &data) != nil {
		return nil, fmt.Errorf("订单信息不可读取")
	}
	delete(data, "id")
	delete(data, "pass")
	delete(data, "amount")
	delete(data, "state")
	delete(data, "refund_amount")
	delete(data, "created_at")
	delete(data, "updated_at")
	days := []string{}
	for _, day := range view.RunDays {
		days = append(days, strconv.Itoa(day))
	}
	data["run_days"], data["yid"], data["uid"] = strings.Join(days, ","), pjPHPYID(row.ID), strconv.FormatInt(row.UID, 10)
	data["money"], data["refund_money"], data["submit_state"] = row.Amount.String(), row.RefundAmount.String(), row.State
	data["refund_basis"] = row.RefundAmount.String()
	data["addtime"], data["uptime"], data["plat_name"] = row.CreatedAt, row.UpdatedAt, row.ProjectName
	data["info"], data["status"] = pjSafeText(row.Info, ""), pjSafeText(row.Status, "处理中")
	return data, nil
}

func pjPHPSubmission(w http.ResponseWriter, row pjOrderRow, message string) {
	data, err := pjPHPOrderData(row)
	fields := map[string]any{"id": pjPHPYID(row.ID), "yid": pjPHPYID(row.ID)}
	if err == nil {
		fields["data"] = data
	}
	switch row.State {
	case "confirmed":
		fields["money"] = row.Amount.String()
		pjPHPWrite(w, true, 200, firstNonEmpty(message, "下单成功"), fields)
	case "rejected":
		pjPHPWrite(w, false, 400, firstNonEmpty(message, "订单提交失败，扣款已退回"), fields)
	default:
		fields["pending"] = true
		pjPHPWrite(w, false, 409, "原订单提交结果尚未确认，请勿重复下单", fields)
	}
}

func pjPHPHandler(w http.ResponseWriter, r *http.Request) {
	if dock, _ := r.Context().Value(apiDockRequestContextKey{}).(bool); !dock || mustGetUID(r) <= 0 {
		pjPHPError(w, "请使用接口 UID 和 KEY", 401)
		return
	}
	input, err := pjPHPInput(r)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	action := copPHPString(input["act"])
	if pjPHPTicketAction(w, r, action, input) {
		return
	}
	uid := mustGetUID(r)
	switch action {
	case "apps":
		result := pjPHPCall(r, pjProjectsHandler, nil, nil)
		if !result.Get("success").Bool() {
			pjPHPRelay(w, result)
			return
		}
		items := []map[string]any{}
		for _, project := range result.Get("data").Array() {
			items = append(items, map[string]any{"code": project.Get("id").String(), "name": project.Get("name").String(), "price": project.Get("price").String(), "unit": "元/次", "needs_face": project.Get("needs_face").Bool()})
		}
		pjPHPWrite(w, true, 200, "获取成功", map[string]any{"data": items})
	case "quote":
		count, e := pjPHPInt(input["run_times"], 1, 200)
		if e != nil {
			pjPHPError(w, e.Error(), 400)
			return
		}
		unit, e := pjUnitPrice(r.Context(), uid, copPHPString(input["platform"]))
		if e != nil {
			pjPHPError(w, e.Error(), 400)
			return
		}
		amount, e := pjCalculateFee(unit, count, int32(GetPriceScale(r.Context())))
		if e != nil {
			pjPHPError(w, e.Error(), 400)
			return
		}
		pjPHPWrite(w, true, 200, "报价成功", map[string]any{"unit": unit.String(), "money": amount.String(), "run_times": count})
	case "query":
		payload := map[string]string{}
		for _, key := range []string{"platform", "user", "pass", "school", "school_id", "schoolno", "campus_id"} {
			payload[key] = copPHPString(input[key])
		}
		pjPHPRelay(w, pjPHPCall(r, pjVerifyHandler, payload, nil))
	case "schools":
		pjPHPRelay(w, pjPHPCall(r, pjSchoolsHandler, nil, url.Values{"platform": {firstNonEmpty(copPHPString(input["platform"]), "yzyun")}, "q": {copPHPString(input["q"])}}))
	case "order":
		pjPHPAdd(w, r, input)
	case "list":
		pjPHPList(w, r, input)
	case "detail", "sync", "refund", "logs", "faceLink":
		id, e := pjPHPOrderID(input["yid"])
		if e != nil {
			pjPHPError(w, e.Error(), 400)
			return
		}
		row, e := pjGetOrder(r.Context(), id, uid)
		if e != nil {
			pjPHPError(w, e.Error(), 404)
			return
		}
		if action == "logs" || action == "faceLink" {
			handler := pjLogsHandler
			if action == "faceLink" {
				handler = pjFaceLinkHandler
			}
			pjPHPRelay(w, pjPHPCall(r, handler, pjIDRequest{ID: id}, url.Values{"id": {strconv.FormatInt(id, 10)}}))
			return
		}
		if action == "sync" {
			client, e := pjNewClient(r.Context())
			if e == nil {
				row, e = pjSync(r.Context(), client, row)
			}
			if e != nil {
				fields := map[string]any{"yid": pjPHPYID(id)}
				if row.State == "pending" || row.RefundState == "sending" || row.RefundState == "acknowledged" {
					fields["pending"] = true
				}
				pjPHPWrite(w, false, 409, e.Error(), fields)
				return
			}
		}
		if action == "refund" {
			result := pjPHPCall(r, pjRefundHandler, pjIDRequest{ID: id}, nil)
			row, e = pjGetOrder(r.Context(), id, uid)
			if e != nil {
				pjPHPWrite(w, false, 409, "退款结果尚未确认，请同步原订单", map[string]any{"pending": true, "yid": pjPHPYID(id)})
				return
			}
			if row.RefundState != "done" {
				fields := map[string]any{"yid": pjPHPYID(id)}
				if row.RefundState == "sending" || row.RefundState == "acknowledged" {
					fields["pending"] = true
				}
				pjPHPWrite(w, false, 409, firstNonEmpty(result.Get("message").String(), "退款结果尚未确认"), fields)
				return
			}
		}
		data, e := pjPHPOrderData(row)
		if e != nil {
			pjPHPError(w, "订单资料不可读取", 500)
			return
		}
		fields := map[string]any{"data": data}
		if action == "refund" {
			fields["money"], fields["amount"] = row.RefundAmount.String(), row.RefundAmount.String()
		}
		pjPHPWrite(w, true, 200, "获取成功", fields)
	default:
		pjPHPError(w, "不支持此操作", 400)
	}
}

func pjPHPAdd(w http.ResponseWriter, r *http.Request, input map[string]any) {
	f, err := pjPHPForm(input)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	uid := mustGetUID(r)
	requestID, err := pjPHPRequestID(uid, copPHPString(input["request_id"]))
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	old, exists, err := pjFindRequest(r.Context(), uid, requestID)
	if err != nil {
		pjPHPError(w, err.Error(), 500)
		return
	}
	if exists {
		if old.PayloadHash != pjDigest(f) {
			pjPHPError(w, "原请求内容已变化，请查看原订单", 400)
			return
		}
		pjPHPSubmission(w, old, pjSubmissionMessage(old))
		return
	}
	client, err := pjNewClient(r.Context())
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	quote, err := pjOrderQuote(r.Context(), client, uid, f)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	result := pjPHPCall(r, pjAddHandler, pjAddRequest{pjForm: f, RequestID: requestID, QuoteToken: quote.QuoteToken}, nil)
	if !result.Get("success").Bool() {
		pjPHPRelay(w, result)
		return
	}
	id := result.Get("data.id").Int()
	if id <= 0 {
		pjPHPWrite(w, false, 409, "提交结果尚未确认，请核对原请求", map[string]any{"pending": true})
		return
	}
	row, err := pjGetOrder(r.Context(), id, uid)
	if err != nil {
		pjPHPWrite(w, false, 409, "订单已记录，提交结果待核对", map[string]any{"pending": true, "id": pjPHPYID(id), "yid": pjPHPYID(id)})
		return
	}
	pjPHPSubmission(w, row, result.Get("data.message").String())
}

func pjPHPList(w http.ResponseWriter, r *http.Request, input map[string]any) {
	page, err := pjPHPInt(input["page"], 1, 100000)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	limit, err := pjPHPInt(input["limit"], 10, 50)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	uid := mustGetUID(r)
	where, args := "uid=?", []any{uid}
	for _, key := range []string{"platform", "status"} {
		if value := copPHPString(input[key]); value != "" {
			if len(value) > 96 {
				pjPHPError(w, "筛选内容过长", 400)
				return
			}
			where += " AND " + key + "=?"
			args = append(args, value)
		}
	}
	keyword := copPHPString(input["keyword"])
	if len(keyword) > 100 {
		pjPHPError(w, "搜索内容过长", 400)
		return
	}
	reference, _ := pjPHPRequestID(uid, keyword)
	if keyword != "" {
		id, _ := pjPHPOrderID(keyword)
		where += " AND (id=? OR user LIKE ? OR school LIKE ? OR request_id=?)"
		args = append(args, id, "%"+keyword+"%", "%"+keyword+"%", reference)
	}
	var total int
	if db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_pj_order WHERE "+where, args...) != nil {
		pjPHPError(w, "订单列表读取失败", 500)
		return
	}
	rows := []pjOrderRow{}
	args = append(args, limit, (page-1)*limit)
	if db.SelectContext(r.Context(), &rows, pjOrderSelect+" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?", args...) != nil {
		pjPHPError(w, "订单列表读取失败", 500)
		return
	}
	list := []map[string]any{}
	for _, row := range rows {
		data, err := pjPHPOrderData(row)
		if err != nil {
			pjPHPError(w, "订单资料不可读取", 500)
			return
		}
		// Recovery compares the original PHP reference, never the internal UUID.
		if reference != "" && row.RequestID == reference {
			data["request_id"] = keyword
		}
		list = append(list, data)
	}
	pjPHPWrite(w, true, 200, "获取成功", map[string]any{"data": list, "total": total, "page": page})
}

func pjPHPDecode(raw string, target any) error {
	return json.Unmarshal([]byte(raw), target)
}
