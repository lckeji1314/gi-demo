package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

const youyouGraduationService = "graduation_project"
const youyouGraduationUpstream = "/api/gradproject/"
const youyouGraduationDraftColumns = "id, uid, blueprint_key, title, category, word_count, state, config_json, description, outline_json, request_json, status_json, upstream_task_id, order_id, error_message"

type youyouGraduationDraft struct {
	ID              string `db:"id"`
	UID             int64  `db:"uid"`
	BlueprintKey    string `db:"blueprint_key"`
	Title           string `db:"title"`
	Category        string `db:"category"`
	WordCount       int    `db:"word_count"`
	State           string `db:"state"`
	ConfigJSON      string `db:"config_json"`
	Description     string `db:"description"`
	OutlineJSON     string `db:"outline_json"`
	RequestJSON     string `db:"request_json"`
	StatusJSON      string `db:"status_json"`
	UpstreamTaskID  string `db:"upstream_task_id"`
	OrderID         int64  `db:"order_id"`
	ErrorMessage    string `db:"error_message"`
	ResponseMessage string `db:"-" json:"-"`
}

type youyouGraduationError struct {
	code       int
	text       string
	raw        string
	diagnostic error
}

func (e *youyouGraduationError) Error() string { return e.text }
func (e *youyouGraduationError) UpstreamMessage() string {
	return upstreamMessageFromRawOptional(e.raw)
}
func (e *youyouGraduationError) UpstreamDiagnosticError() error { return e.diagnostic }

func graduationError(code int, message string) error {
	return &youyouGraduationError{code: code, text: message}
}

func graduationSendError(w http.ResponseWriter, err error) {
	var known *youyouGraduationError
	if errors.As(err, &known) {
		if known.raw != "" || known.diagnostic != nil {
			sendUpstreamError(w, known, known.text, known.code)
			return
		}
		sendError(w, known.text, known.code)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		sendError(w, "毕业设计记录不存在", http.StatusNotFound)
		return
	}
	sendError(w, "毕业设计服务暂时不可用，请稍后重试", http.StatusInternalServerError)
}

func graduationDecode(w http.ResponseWriter, r *http.Request, target interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		sendError(w, "请求内容无效或过大", http.StatusBadRequest)
		return false
	}
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		sendError(w, "请求只能包含一个 JSON 对象", http.StatusBadRequest)
		return false
	}
	return true
}

func graduationJSONString(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func graduationObject(raw []byte) (map[string]interface{}, error) {
	var result map[string]interface{}
	if err := json.Unmarshal(raw, &result); err != nil || result == nil {
		return nil, graduationError(502, "上游返回了无效数据")
	}
	if success, exists := result["success"]; exists && success == false {
		return nil, &youyouGraduationError{code: 502, text: upstreamMessageFromRaw(string(raw), "上游处理失败"), raw: string(raw)}
	}
	if data, ok := result["data"].(map[string]interface{}); ok {
		return data, nil
	}
	return result, nil
}

func graduationString(value interface{}) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	}
	return ""
}

func graduationBool(value interface{}) bool {
	return value == true || value == float64(1) || value == "true" || value == "1"
}

func graduationCall(ctx context.Context, method, path string, body interface{}) (map[string]interface{}, error) {
	data, _, err := graduationCallWithMessage(ctx, method, path, body)
	return data, err
}

func graduationCallWithMessage(ctx context.Context, method, path string, body interface{}) (map[string]interface{}, string, error) {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	resp, status, err := doYouyouGraduationRequest(ctx, method, youyouGraduationUpstream+path, payload, false)
	if err != nil {
		logUpstreamFailure(ctx, youyouGraduationUpstream+path, err, string(resp))
		return nil, "", &youyouGraduationError{code: 502, text: upstreamErrorMessage(err, "上游服务暂时不可用，请稍后重试"), raw: string(resp), diagnostic: err}
	}
	if status < 200 || status >= 300 {
		return nil, "", &youyouGraduationError{code: upstreamFailureWebCode(int64(status)), text: upstreamMessageFromRaw(string(resp), "上游处理失败"), raw: string(resp)}
	}
	data, parseErr := graduationObject(resp)
	if parseErr != nil {
		logUpstreamFailure(ctx, youyouGraduationUpstream+path, parseErr, string(resp))
	}
	return data, upstreamMessageFromRawOptional(string(resp)), parseErr
}

// AI configuration and outline calls can exceed the shared client's 30 second timeout.
// Keep authentication behavior, but let the bounded handler context govern slow POSTs.
func doYouyouGraduationRequest(ctx context.Context, method, path string, body []byte, retried bool) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	if method == http.MethodGet {
		return doYouyouRequest(ctx, method, path, body, retried)
	}
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, 0, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(hy.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "auth_token="+token)
	response, err := upstreamUploadHTTPClient.Do(req)
	if err != nil {
		return nil, 0, normalizeUpstreamRequestError(err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized && !retried {
		if _, err := getYouyouToken(ctx, true); err == nil {
			return doYouyouGraduationRequest(ctx, method, path, body, true)
		}
	}
	const maxJSONBytes = 8 << 20
	resp, err := io.ReadAll(io.LimitReader(response.Body, maxJSONBytes+1))
	observeYouyouResponse(ctx, path, response.StatusCode, resp)
	if len(resp) > maxJSONBytes {
		return nil, response.StatusCode, errors.New("upstream response exceeds limit")
	}
	return resp, response.StatusCode, err
}

type youyouGraduationConfigRequest struct {
	Title     string `json:"title"`
	Category  string `json:"category"`
	Language  string `json:"language"`
	Client    string `json:"client"`
	WordCount int    `json:"word_count"`
	DataType  string `json:"data_type,omitempty"`
}

func graduationValidateConfig(req *youyouGraduationConfigRequest) error {
	req.Title = strings.TrimSpace(req.Title)
	if n := utf8.RuneCountInString(req.Title); n < 5 || n > 50 {
		return graduationError(400, "请输入 5 至 50 字的毕业设计题目")
	}
	if req.Category != "computer" && req.Category != "empirical" {
		return graduationError(400, "请选择计算机类或实证分析类")
	}
	switch req.WordCount {
	case 5000, 8000, 10000, 15000, 20000:
	default:
		return graduationError(400, "请选择有效的论文字数")
	}
	if req.Language == "" {
		req.Language = "python"
	}
	if req.Language != "python" && req.Language != "java" {
		return graduationError(400, "请选择 Python 或 Java")
	}
	if req.Client == "" {
		req.Client = "web"
	}
	if req.Client != "web" && req.Client != "mp" {
		return graduationError(400, "请选择有效的客户端类型")
	}
	// The published UI delegates empirical data type selection to the provider.
	if req.DataType != "" {
		return graduationError(400, "实证分析数据类型由题目自动匹配")
	}
	return nil
}

func youyouGraduationConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	r = r.WithContext(ctx)
	var req youyouGraduationConfigRequest
	if !graduationDecode(w, r, &req) {
		return
	}
	if err := graduationValidateConfig(&req); err != nil {
		graduationSendError(w, err)
		return
	}
	data, responseMessage, err := graduationCallWithMessage(r.Context(), http.MethodPost, "config", req)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	key := graduationString(data["blueprint_key"])
	if key == "" || len(key) > 191 {
		graduationSendError(w, graduationError(502, firstNonEmpty(responseMessage, "上游未返回有效的配置编号")))
		return
	}
	id, err := graduationSaveConfig(r.Context(), mustGetUID(r), key, req, data)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	delete(data, "blueprint_key")
	data["draft_id"] = id
	if responseMessage == "" {
		responseMessage = "配置生成成功"
	}
	sendSuccess(w, data, responseMessage)
}

func graduationSaveConfig(ctx context.Context, uid int64, key string, req youyouGraduationConfigRequest, data map[string]interface{}) (string, error) {
	id := uuid.NewString()
	encoded := graduationJSONString(data)
	_, err := db.ExecContext(ctx, `INSERT INTO lc_study_yy_grad_draft
		(id, uid, blueprint_key, title, category, word_count, config_json, description, outline_json, request_json, status_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, '', '[]', '{}', '{}')`,
		id, uid, key, req.Title, req.Category, req.WordCount, encoded)
	if err == nil {
		return id, nil
	}
	// Providers may return a cached blueprint. Reuse only this user's unsubmitted
	// draft; never share a mutable remote blueprint across local users or orders.
	if lookupErr := db.GetContext(ctx, &id, "SELECT id FROM lc_study_yy_grad_draft WHERE blueprint_key = ? AND uid = ?", key, uid); lookupErr != nil {
		if errors.Is(lookupErr, sql.ErrNoRows) {
			return "", graduationError(409, "该配置暂不可复用，请调整题目后重新生成配置")
		}
		return "", lookupErr
	}
	_, err = graduationEditDraft(ctx, uid, id, func(tx *sqlx.Tx, draft *youyouGraduationDraft) (map[string]interface{}, error) {
		_, updateErr := tx.ExecContext(ctx, `UPDATE lc_study_yy_grad_draft
			SET title = ?, category = ?, word_count = ?, config_json = ?, description = '', outline_json = '[]', state = 'configured'
			WHERE id = ? AND uid = ?`, req.Title, req.Category, req.WordCount, encoded, draft.ID, uid)
		return nil, updateErr
	})
	return id, err
}

func graduationOwnedDraft(ctx context.Context, uid int64, id string) (*youyouGraduationDraft, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, graduationError(404, "毕业设计记录不存在")
	}
	var draft youyouGraduationDraft
	err := db.GetContext(ctx, &draft, "SELECT "+youyouGraduationDraftColumns+" FROM lc_study_yy_grad_draft WHERE id = ? AND uid = ?", id, uid)
	return &draft, err
}

type youyouGraduationDraftRequest struct {
	DraftID    string          `json:"draft_id"`
	Selections json.RawMessage `json:"selections"`
	Chapters   json.RawMessage `json:"chapters"`
}

// Lock the owned draft until upstream changes finish so generation cannot race an outline edit.
func graduationEditDraft(ctx context.Context, uid int64, id string, edit func(*sqlx.Tx, *youyouGraduationDraft) (map[string]interface{}, error)) (map[string]interface{}, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, graduationError(404, "毕业设计草稿不存在")
	}
	var data map[string]interface{}
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var draft youyouGraduationDraft
		if err := tx.GetContext(ctx, &draft, "SELECT "+youyouGraduationDraftColumns+" FROM lc_study_yy_grad_draft WHERE id = ? AND uid = ? FOR UPDATE", id, uid); err != nil {
			return err
		}
		if draft.OrderID != 0 {
			return graduationError(409, "已提交的毕业设计不能修改，请创建新草稿")
		}
		var err error
		data, err = edit(tx, &draft)
		return err
	})
	return data, err
}

func graduationSelections(raw json.RawMessage, configJSON string) ([]map[string]interface{}, error) {
	var selections []map[string]interface{}
	if err := json.Unmarshal(raw, &selections); err != nil {
		var values map[string]interface{}
		if err := json.Unmarshal(raw, &values); err != nil || values == nil {
			return nil, graduationError(400, "配置选项无效")
		}
		for dim, value := range values {
			entry := map[string]interface{}{"dim": dim}
			if list, ok := value.([]interface{}); ok {
				entry["selected_list"] = list
			} else {
				entry["selected"] = value
			}
			selections = append(selections, entry)
		}
	}
	var config struct {
		Dimensions []struct {
			Dim     string   `json:"dim"`
			Multi   bool     `json:"multi"`
			Options []string `json:"options"`
		} `json:"dimensions"`
	}
	if err := json.Unmarshal([]byte(configJSON), &config); err != nil || len(config.Dimensions) == 0 {
		return nil, graduationError(409, "配置已失效，请重新生成")
	}
	if len(selections) != len(config.Dimensions) {
		return nil, graduationError(400, "请完成全部配置选项")
	}
	selected := make(map[string]map[string]interface{}, len(selections))
	for _, entry := range selections {
		name := graduationString(entry["dim"])
		if name == "" || selected[name] != nil {
			return nil, graduationError(400, "配置选项重复或无效")
		}
		selected[name] = entry
	}
	result := make([]map[string]interface{}, 0, len(config.Dimensions))
	for _, dimension := range config.Dimensions {
		entry := selected[dimension.Dim]
		if entry == nil {
			return nil, graduationError(400, "缺少配置选项："+dimension.Dim)
		}
		allowed := map[string]bool{}
		for _, option := range dimension.Options {
			allowed[option] = true
		}
		clean := map[string]interface{}{"dim": dimension.Dim}
		if dimension.Multi {
			values, ok := entry["selected_list"].([]interface{})
			if !ok || len(values) > len(allowed) {
				return nil, graduationError(400, "多选配置无效："+dimension.Dim)
			}
			seen := map[string]bool{}
			for _, value := range values {
				s, ok := value.(string)
				if !ok || !allowed[s] || seen[s] {
					return nil, graduationError(400, "配置选项不在允许范围内")
				}
				seen[s] = true
			}
			clean["selected_list"] = values
		} else {
			value, ok := entry["selected"].(string)
			if !ok || !allowed[value] {
				return nil, graduationError(400, "请选择："+dimension.Dim)
			}
			clean["selected"] = value
		}
		result = append(result, clean)
	}
	return result, nil
}

func youyouGraduationDescriptionHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	r = r.WithContext(ctx)
	var req youyouGraduationDraftRequest
	if !graduationDecode(w, r, &req) {
		return
	}
	responseMessage := "描述生成成功"
	data, err := graduationEditDraft(r.Context(), mustGetUID(r), req.DraftID, func(tx *sqlx.Tx, draft *youyouGraduationDraft) (map[string]interface{}, error) {
		selections, err := graduationSelections(req.Selections, draft.ConfigJSON)
		if err != nil {
			return nil, err
		}
		data, message, err := graduationCallWithMessage(r.Context(), http.MethodPost, "description", map[string]interface{}{
			"blueprint_key": draft.BlueprintKey, "title": draft.Title, "word_count": draft.WordCount, "selections": selections,
		})
		if err != nil {
			return nil, err
		}
		if message != "" {
			responseMessage = message
		}
		description := graduationString(data["description"])
		if description == "" {
			return nil, graduationError(502, firstNonEmpty(message, "上游未返回毕业设计描述"))
		}
		_, err = tx.ExecContext(r.Context(), "UPDATE lc_study_yy_grad_draft SET description = ?, outline_json = '[]', state = 'described' WHERE id = ? AND uid = ?", description, draft.ID, draft.UID)
		delete(data, "blueprint_key")
		data["draft_id"] = draft.ID
		return data, err
	})
	if err != nil {
		graduationSendError(w, err)
		return
	}
	sendSuccess(w, data, responseMessage)
}

func graduationValidateChapters(raw json.RawMessage) ([]map[string]interface{}, error) {
	var chapters []map[string]interface{}
	if err := json.Unmarshal(raw, &chapters); err != nil || len(chapters) < 4 || len(chapters) > 30 {
		return nil, graduationError(400, "论文大纲须包含 4 至 30 章")
	}
	for _, chapter := range chapters {
		title := graduationString(chapter["title"])
		if title == "" || utf8.RuneCountInString(title) > 200 {
			return nil, graduationError(400, "章节标题不能为空且不能超过 200 字")
		}
		chapter["title"] = title
		sections, ok := chapter["sections"].([]interface{})
		if !ok || len(sections) > 50 {
			return nil, graduationError(400, "章节小节格式无效")
		}
		for _, section := range sections {
			item, ok := section.(map[string]interface{})
			if !ok || graduationString(item["title"]) == "" || utf8.RuneCountInString(graduationString(item["title"])) > 200 {
				return nil, graduationError(400, "小节标题不能为空且不能超过 200 字")
			}
		}
	}
	return chapters, nil
}

func youyouGraduationOutlineGetHandler(w http.ResponseWriter, r *http.Request) {
	youyouGraduationOutline(w, r, false)
}

func youyouGraduationOutlineSaveHandler(w http.ResponseWriter, r *http.Request) {
	youyouGraduationOutline(w, r, true)
}

func youyouGraduationOutline(w http.ResponseWriter, r *http.Request, save bool) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	r = r.WithContext(ctx)
	var req youyouGraduationDraftRequest
	if !graduationDecode(w, r, &req) {
		return
	}
	responseMessage := "成功"
	data, err := graduationEditDraft(r.Context(), mustGetUID(r), req.DraftID, func(tx *sqlx.Tx, draft *youyouGraduationDraft) (map[string]interface{}, error) {
		if draft.Description == "" {
			return nil, graduationError(409, "请先生成毕业设计描述")
		}
		payload := map[string]interface{}{"blueprint_key": draft.BlueprintKey}
		path := "outline/get"
		if save {
			chapters, err := graduationValidateChapters(req.Chapters)
			if err != nil {
				return nil, err
			}
			payload["chapters"] = chapters
			path = "outline/save"
		}
		data, message, err := graduationCallWithMessage(r.Context(), http.MethodPost, path, payload)
		if err != nil {
			return nil, err
		}
		if message != "" {
			responseMessage = message
		}
		chapters := data["chapters"]
		if chapters == nil && save {
			chapters = payload["chapters"]
			data["chapters"] = chapters
		}
		if _, err := graduationValidateChapters(json.RawMessage(graduationJSONString(chapters))); err != nil {
			return nil, graduationError(502, firstNonEmpty(message, "上游返回的大纲格式无效"))
		}
		_, err = tx.ExecContext(r.Context(), "UPDATE lc_study_yy_grad_draft SET outline_json = ?, state = 'ready' WHERE id = ? AND uid = ?", graduationJSONString(chapters), draft.ID, draft.UID)
		delete(data, "blueprint_key")
		data["draft_id"] = draft.ID
		return data, err
	})
	if err != nil {
		graduationSendError(w, err)
		return
	}
	sendSuccess(w, data, responseMessage)
}

type youyouGraduationGenerateRequest struct {
	DraftID        string          `json:"draft_id"`
	TemplateID     json.RawMessage `json:"template_id"`
	TemplateConfig json.RawMessage `json:"template_config"`
}

func graduationLedger(ctx context.Context, tx *sqlx.Tx, uid int64, amount decimal.Decimal, title, content string) error {
	var balance decimal.Decimal
	if err := tx.GetContext(ctx, &balance, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_logs
		(title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)`,
		title, content, time.Now().Format("2006-01-02 15:04:05"), amount.String(), balance.String(), uid)
	return err
}

func graduationReserve(ctx context.Context, uid int64, req youyouGraduationGenerateRequest, cfg *YouyouPriceConfig) (*youyouGraduationDraft, bool, error) {
	if _, err := uuid.Parse(req.DraftID); err != nil {
		return nil, false, graduationError(404, "毕业设计草稿不存在")
	}
	if !cfg.GraduationProjectConfigured || !cfg.GraduationProject.GreaterThan(decimal.Zero) {
		return nil, false, graduationError(409, "毕业设计尚未配置价格，请联系管理员")
	}
	rate := getYouyouUserRate(ctx, uid)
	scale := int32(GetPriceScale(ctx))
	currencyName := GetCurrencyName(ctx)
	base := cfg.GraduationProject.Round(scale)
	price := cfg.GraduationProject.Mul(rate).Round(scale)
	if !price.GreaterThan(decimal.Zero) {
		return nil, false, graduationError(409, "毕业设计价格无效，请联系管理员")
	}
	return graduationReservePriced(ctx, uid, req, base, rate, price, currencyName)
}

func graduationReservePriced(ctx context.Context, uid int64, req youyouGraduationGenerateRequest, base, rate, price decimal.Decimal, currencyName string) (*youyouGraduationDraft, bool, error) {
	var draft youyouGraduationDraft
	created := false
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if err := tx.GetContext(ctx, &draft, "SELECT "+youyouGraduationDraftColumns+" FROM lc_study_yy_grad_draft WHERE id = ? AND uid = ? FOR UPDATE", req.DraftID, uid); err != nil {
			return err
		}
		if draft.OrderID != 0 {
			return nil
		}
		if draft.State != "ready" || draft.Description == "" {
			return graduationError(409, "请先完成毕业设计配置、描述和论文大纲")
		}
		if _, err := graduationValidateChapters(json.RawMessage(draft.OutlineJSON)); err != nil {
			return err
		}
		payload := map[string]interface{}{"blueprint_key": draft.BlueprintKey}
		if len(req.TemplateID) > 0 && string(req.TemplateID) != "null" {
			var id interface{}
			if err := json.Unmarshal(req.TemplateID, &id); err != nil || graduationString(id) == "" || len(graduationString(id)) > 100 {
				return graduationError(400, "模板编号无效")
			}
			payload["template_id"] = id
		}
		if len(req.TemplateConfig) > 0 && string(req.TemplateConfig) != "null" {
			var template map[string]interface{}
			if err := json.Unmarshal(req.TemplateConfig, &template); err != nil || template == nil {
				return graduationError(400, "模板配置无效")
			}
			payload["template_config"] = template
		}
		if price.GreaterThan(decimal.Zero) {
			result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", price.String(), uid, price.String())
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if rows != 1 {
				return graduationError(400, "余额不足，需要 "+price.String()+" "+currencyName)
			}
		}
		ext := graduationJSONString(map[string]interface{}{"draft_id": draft.ID, "category": draft.Category, "stage": "submitting"})
		result, err := tx.ExecContext(ctx, `INSERT INTO lc_study_yy_order
			(uid, service_type, task_id, title, word_count, base_price, user_rate, final_price, status, ext_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'processing', ?)`,
			uid, youyouGraduationService, draft.ID, draft.Title, draft.WordCount, base.String(), rate.String(), price.String(), ext)
		if err != nil {
			return err
		}
		draft.OrderID, err = result.LastInsertId()
		if err != nil {
			return err
		}
		draft.RequestJSON = graduationJSONString(payload)
		draft.State = "submitting"
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_grad_draft SET order_id = ?, state = 'submitting', request_json = ? WHERE id = ? AND uid = ?", draft.OrderID, draft.RequestJSON, draft.ID, uid); err != nil {
			return err
		}
		if price.GreaterThan(decimal.Zero) {
			if err := graduationLedger(ctx, tx, uid, price.Neg(), "优优毕业设计", "毕业设计提交，订单 "+draft.ID); err != nil {
				return err
			}
		}
		created = true
		return nil
	})
	return &draft, created, err
}

// A timeout or server error can occur after the upstream has accepted a paid job.
func graduationDefinitiveRejection(status int, transportErr error) bool {
	return transportErr == nil && status >= 400 && status < 500 && status != 408 && status != 409 && status != 425
}

func graduationValidRemoteID(id string) bool {
	if len(id) == 0 || len(id) > 191 {
		return false
	}
	for _, char := range id {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

func graduationRefund(ctx context.Context, draft *youyouGraduationDraft, reason string) error {
	if len(reason) > 480 {
		reason = string([]rune(reason)[:min(150, utf8.RuneCountInString(reason))])
	}
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var locked youyouGraduationDraft
		if err := tx.GetContext(ctx, &locked, "SELECT "+youyouGraduationDraftColumns+" FROM lc_study_yy_grad_draft WHERE id = ? AND uid = ? FOR UPDATE", draft.ID, draft.UID); err != nil {
			return err
		}
		if locked.OrderID == 0 || locked.State == "completed" {
			return graduationError(409, "订单不能退款")
		}
		var order struct {
			Price    decimal.Decimal `db:"final_price"`
			Refunded int             `db:"refunded"`
		}
		if err := tx.GetContext(ctx, &order, "SELECT final_price, refunded FROM lc_study_yy_order WHERE id = ? AND uid = ? AND service_type = ? FOR UPDATE", locked.OrderID, locked.UID, youyouGraduationService); err != nil {
			return err
		}
		if order.Refunded == 1 {
			return nil
		}
		if order.Price.GreaterThan(decimal.Zero) {
			result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", order.Price.String(), locked.UID)
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil || rows != 1 {
				return fmt.Errorf("refund account unavailable")
			}
			if err := graduationLedger(ctx, tx, locked.UID, order.Price, "优优毕业设计失败退款", "订单 "+locked.ID+"："+reason); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_order SET refunded = 1, status = 'failed' WHERE id = ? AND uid = ? AND service_type = ?", locked.OrderID, locked.UID, youyouGraduationService); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_grad_draft SET state = 'failed', error_message = ? WHERE id = ? AND uid = ?", reason, locked.ID, locked.UID)
		return err
	})
}

func youyouGraduationGenerateHandler(w http.ResponseWriter, r *http.Request) {
	requestCtx, requestCancel := prepareZhiwenSlowRequest(w, r)
	defer requestCancel()
	r = r.WithContext(requestCtx)
	var req youyouGraduationGenerateRequest
	if !graduationDecode(w, r, &req) {
		return
	}
	cfg, err := getYouyouPriceConfig()
	if err != nil {
		graduationSendError(w, err)
		return
	}
	draft, created, err := graduationReserve(r.Context(), mustGetUID(r), req, cfg)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	if !created {
		sendSuccess(w, map[string]interface{}{"draft_id": draft.ID, "task_id": draft.ID, "order_id": draft.ID, "stage": draft.State, "status": draft.State, "charged": draft.State != "failed"}, "任务已提交，请查看生成记录")
		return
	}
	// Persist the reservation first and finish recording the outcome even if the browser disconnects.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
	defer cancel()
	resp, status, callErr := doYouyouGraduationRequest(ctx, http.MethodPost, youyouGraduationUpstream+"generate", []byte(draft.RequestJSON), false)
	if graduationDefinitiveRejection(status, callErr) {
		reason := upstreamMessageFromRaw(string(resp), "上游拒绝了生成请求")
		if err := graduationRefund(ctx, draft, reason); err != nil {
			graduationSendError(w, err)
			return
		}
		graduationSendError(w, &youyouGraduationError{code: 400, text: reason + "，已退还本次费用", raw: string(resp)})
		return
	}
	var upstreamID string
	if callErr == nil && status >= 200 && status < 300 {
		if data, parseErr := graduationObject(resp); parseErr == nil {
			upstreamID = graduationString(data["order_id"])
			if upstreamID == "" {
				upstreamID = graduationString(data["task_id"])
			}
		}
	}
	state, detail := "submission_unknown", "提交结果待确认，请勿重复下单；可在生成记录中刷新或联系管理员核实"
	if graduationValidRemoteID(upstreamID) {
		state, detail = "processing", "毕业设计已提交，正在生成"
	} else {
		upstreamID = ""
	}
	settleCtx, settleCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer settleCancel()
	_, err = db.ExecContext(settleCtx, "UPDATE lc_study_yy_grad_draft SET upstream_task_id = ?, state = ?, error_message = ? WHERE id = ? AND uid = ? AND state = 'submitting'", upstreamID, state, detail, draft.ID, draft.UID)
	if err != nil {
		graduationSendError(w, graduationError(503, "任务已扣费并保留记录，提交结果待核实，请勿重复下单"))
		return
	}
	sendSuccess(w, map[string]interface{}{"draft_id": draft.ID, "task_id": draft.ID, "order_id": draft.ID, "stage": state, "status": state, "charged": true, "detail": detail}, upstreamMessageFromRaw(string(resp), detail))
}

func graduationPublicStatus(draft *youyouGraduationDraft, data map[string]interface{}) map[string]interface{} {
	result := map[string]interface{}{
		"task_id": draft.ID, "order_id": draft.ID, "draft_id": draft.ID,
		"stage": draft.State, "status": draft.State, "detail": draft.ErrorMessage, "has_zip": false, "paper_done": false, "expired": false,
	}
	for _, key := range []string{"stage", "detail", "file_count", "has_zip", "paper_done", "expired", "progress", "paper_status", "paper_progress", "paper_error", "refunded"} {
		if value, ok := data[key]; ok {
			result[key] = value
		}
	}
	if draft.State == "failed" {
		result["stage"] = "failed"
		result["refunded"] = true
		result["detail"] = draft.ErrorMessage
	}
	if draft.State == "completed" {
		result["stage"] = "done"
		result["paper_done"] = true
	}
	if (draft.State == "submitting" || draft.State == "submission_unknown") && graduationString(result["detail"]) == "" {
		result["detail"] = "提交结果待确认，请勿重复下单；可刷新进度或联系管理员核实"
	}
	if detail, ok := result["paper_error"]; ok {
		result["paper_detail"] = detail
	}
	return result
}

func graduationReconcile(ctx context.Context, draft *youyouGraduationDraft) error {
	data, err := graduationCall(ctx, http.MethodGet, "history", nil)
	if err != nil {
		return err
	}
	items, _ := data["items"].([]interface{})
	for _, value := range items {
		item, ok := value.(map[string]interface{})
		if !ok || graduationString(item["blueprint_key"]) != draft.BlueprintKey {
			continue
		}
		id := graduationString(item["order_id"])
		if !graduationValidRemoteID(id) {
			continue
		}
		_, err = db.ExecContext(ctx, "UPDATE lc_study_yy_grad_draft SET upstream_task_id = ?, state = 'processing', error_message = '' WHERE id = ? AND uid = ? AND upstream_task_id = '' AND state IN ('submitting', 'submission_unknown')", id, draft.ID, draft.UID)
		if err == nil {
			draft.UpstreamTaskID, draft.State = id, "processing"
		}
		return err
	}
	return nil
}

func graduationSyncStatus(ctx context.Context, draft *youyouGraduationDraft) (map[string]interface{}, error) {
	if draft.OrderID == 0 {
		return nil, graduationError(404, "毕业设计任务不存在")
	}
	var cached map[string]interface{}
	_ = json.Unmarshal([]byte(draft.StatusJSON), &cached)
	if draft.State == "failed" || draft.State == "completed" {
		return graduationPublicStatus(draft, cached), nil
	}
	if draft.UpstreamTaskID == "" {
		_ = graduationReconcile(ctx, draft)
		if draft.UpstreamTaskID == "" {
			return graduationPublicStatus(draft, cached), nil
		}
	}
	data, responseMessage, err := graduationCallWithMessage(ctx, http.MethodGet, "status/"+url.PathEscape(draft.UpstreamTaskID), nil)
	draft.ResponseMessage = responseMessage
	if err != nil {
		return nil, err
	}
	stage := graduationString(data["stage"])
	if stage == "failed" {
		reason := graduationString(data["detail"])
		if reason == "" {
			reason = "毕业设计生成失败"
		}
		if err := graduationRefund(ctx, draft, reason); err != nil {
			return nil, err
		}
		draft.State, draft.ErrorMessage = "failed", reason
	} else {
		paperID := graduationString(data["paper_task_id"])
		if graduationValidRemoteID(paperID) && !graduationBool(data["paper_done"]) {
			resp, status, pollErr := doYouyouRequest(ctx, http.MethodGet, "/api/paper/status/"+url.PathEscape(paperID), nil, false)
			if pollErr == nil && status >= 200 && status < 300 {
				if paper, parseErr := graduationObject(resp); parseErr == nil {
					data["paper_status"] = graduationString(paper["status"])
					data["paper_progress"] = paper["progress"]
					if data["paper_status"] == "failed" {
						data["paper_error"] = graduationString(paper["message"])
					}
					if data["paper_status"] == "completed" {
						if _, finalizeErr := graduationCall(ctx, http.MethodPost, "paper-finalize/"+url.PathEscape(draft.UpstreamTaskID), nil); finalizeErr == nil {
							data["paper_done"] = true
						}
					}
				}
			}
		}
		if stage == "done" && graduationBool(data["paper_done"]) {
			draft.State = "completed"
		} else {
			draft.State = "processing"
		}
	}
	public := graduationPublicStatus(draft, data)
	encoded := graduationJSONString(public)
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var state string
		if err := tx.GetContext(ctx, &state, "SELECT state FROM lc_study_yy_grad_draft WHERE id = ? AND uid = ? FOR UPDATE", draft.ID, draft.UID); err != nil {
			return err
		}
		// Late poll responses must not overwrite an already finalized or refunded order.
		if state == "completed" || (state == "failed" && draft.State != "failed") {
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_grad_draft SET state = ?, status_json = ? WHERE id = ? AND uid = ?", draft.State, encoded, draft.ID, draft.UID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_order SET status = ?, ext_json = ? WHERE id = ? AND uid = ? AND service_type = ?", draft.State, encoded, draft.OrderID, draft.UID, youyouGraduationService)
		return err
	})
	if err != nil {
		return nil, err
	}
	current, err := graduationOwnedDraft(ctx, draft.UID, draft.ID)
	if err != nil {
		return nil, err
	}
	var latest map[string]interface{}
	_ = json.Unmarshal([]byte(current.StatusJSON), &latest)
	return graduationPublicStatus(current, latest), nil
}

func youyouGraduationStatusHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	r = r.WithContext(ctx)
	draft, err := graduationOwnedDraft(r.Context(), mustGetUID(r), chi.URLParam(r, "taskId"))
	if err != nil {
		graduationSendError(w, err)
		return
	}
	data, err := graduationSyncStatus(r.Context(), draft)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	message := draft.ResponseMessage
	if message == "" {
		message = "成功"
	}
	sendSuccess(w, data, message)
}

func youyouGraduationHistoryHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	uid := mustGetUID(r)
	page, pageSize, _ := getPageParams(r)
	if pageSize > 100 {
		pageSize = 100
	}
	if page > 1000000 {
		page = 1000000
	}
	offset := (page - 1) * pageSize
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_yy_order WHERE uid = ? AND service_type = ?", uid, youyouGraduationService); err != nil {
		graduationSendError(w, err)
		return
	}
	var rows []struct {
		ID           int64  `db:"id"`
		TaskID       string `db:"task_id"`
		Title        string `db:"title"`
		Category     string `db:"category"`
		Price        string `db:"final_price"`
		Status       string `db:"status"`
		DraftState   string `db:"state"`
		StatusJSON   string `db:"status_json"`
		ErrorMessage string `db:"error_message"`
		Refunded     int    `db:"refunded"`
		CreateTime   string `db:"create_time"`
		UpdateTime   string `db:"update_time"`
	}
	err := db.SelectContext(ctx, &rows, `SELECT o.id, o.task_id, o.title, o.final_price, o.status, o.refunded,
		DATE_FORMAT(o.create_time, '%Y-%m-%d %H:%i:%s') AS create_time,
		DATE_FORMAT(o.update_time, '%Y-%m-%d %H:%i:%s') AS update_time,
		d.category, d.state, d.status_json, d.error_message
		FROM lc_study_yy_order o JOIN lc_study_yy_grad_draft d ON d.order_id = o.id AND d.uid = o.uid
		WHERE o.uid = ? AND o.service_type = ? ORDER BY o.id DESC LIMIT ? OFFSET ?`, uid, youyouGraduationService, pageSize, offset)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	// Refresh a bounded set of stale visible tasks; individual status polling remains
	// available for every row without waiting for the rest of the page.
	var refresh sync.WaitGroup
	started := 0
	indices := make([]int, len(rows))
	checkedAt := make([]int64, len(rows))
	for index, row := range rows {
		indices[index] = index
		var statusData map[string]interface{}
		_ = json.Unmarshal([]byte(row.StatusJSON), &statusData)
		checked, _ := statusData["checked_at"].(float64)
		checkedAt[index] = int64(checked)
	}
	sort.SliceStable(indices, func(i, j int) bool { return checkedAt[indices[i]] < checkedAt[indices[j]] })
	for _, index := range indices {
		row := &rows[index]
		if started >= 3 || row.DraftState == "failed" || row.DraftState == "completed" {
			continue
		}
		if checkedAt[index] > 0 && time.Now().Unix()-checkedAt[index] < 25 {
			continue
		}
		started++
		refresh.Add(1)
		go func(index int) {
			defer refresh.Done()
			pollCtx, pollCancel := context.WithTimeout(ctx, 12*time.Second)
			defer pollCancel()
			draft, err := graduationOwnedDraft(pollCtx, uid, rows[index].TaskID)
			if err != nil {
				return
			}
			// Record attempts as well as successes so a failing provider task cannot
			// monopolize the limited refresh slots on every list request.
			_, _ = db.ExecContext(pollCtx, "UPDATE lc_study_yy_grad_draft SET status_json = JSON_SET(status_json, '$.checked_at', ?) WHERE id = ? AND uid = ?", time.Now().Unix(), draft.ID, uid)
			if status, err := graduationSyncStatus(pollCtx, draft); err == nil {
				status["checked_at"] = time.Now().Unix()
				encoded := graduationJSONString(status)
				rows[index].StatusJSON = encoded
				rows[index].DraftState = graduationString(status["status"])
				rows[index].ErrorMessage = graduationString(status["detail"])
				if graduationBool(status["refunded"]) {
					rows[index].Refunded = 1
				}
				_, _ = db.ExecContext(pollCtx, "UPDATE lc_study_yy_grad_draft SET status_json = ? WHERE id = ? AND uid = ? AND state = ?", encoded, draft.ID, uid, rows[index].DraftState)
			}
		}(index)
	}
	refresh.Wait()
	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		var data map[string]interface{}
		_ = json.Unmarshal([]byte(row.StatusJSON), &data)
		draft := &youyouGraduationDraft{ID: row.TaskID, State: row.DraftState, ErrorMessage: row.ErrorMessage}
		item := graduationPublicStatus(draft, data)
		item["id"], item["title"], item["category"] = row.ID, row.Title, row.Category
		item["final_price"], item["refunded"] = row.Price, row.Refunded == 1
		item["create_time"], item["update_time"] = row.CreateTime, row.UpdateTime
		if created, parseErr := time.ParseInLocation("2006-01-02 15:04:05", row.CreateTime, time.Local); parseErr == nil && time.Since(created) > 7*24*time.Hour {
			item["expired"] = true
		}
		item["ext_json"] = data
		records = append(records, item)
	}
	sendSuccess(w, map[string]interface{}{"records": records, "items": records, "total": total}, "成功")
}

func youyouGraduationDownloadHandler(w http.ResponseWriter, r *http.Request) {
	youyouGraduationDownload(w, r, false)
}

func youyouGraduationPaperHandler(w http.ResponseWriter, r *http.Request) {
	youyouGraduationDownload(w, r, true)
}

func youyouGraduationDownload(w http.ResponseWriter, r *http.Request, paper bool) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()
	r = r.WithContext(ctx)
	draft, err := graduationOwnedDraft(r.Context(), mustGetUID(r), chi.URLParam(r, "taskId"))
	if err != nil {
		graduationSendError(w, err)
		return
	}
	if draft.OrderID == 0 || !graduationValidRemoteID(draft.UpstreamTaskID) || draft.State == "failed" {
		graduationSendError(w, graduationError(409, "文件尚未生成或任务已失败"))
		return
	}
	path, suffix, contentType := "download/", ".zip", "application/zip"
	if paper {
		path, suffix, contentType = "paper/", ".docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	response, err := graduationDownloadResponse(r.Context(), youyouGraduationUpstream+path+url.PathEscape(draft.UpstreamTaskID), false)
	if err != nil {
		logUpstreamFailure(r.Context(), youyouGraduationUpstream+path, err, "")
		graduationSendError(w, graduationError(502, upstreamErrorMessage(err, "下载暂时失败，请稍后重试")))
		return
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	magic, _ := reader.Peek(4)
	if response.StatusCode < 200 || response.StatusCode >= 300 || len(magic) != 4 || string(magic[:2]) != "PK" {
		body, readErr := io.ReadAll(io.LimitReader(reader, 32<<10))
		observeUpstreamResponse(r.Context(), youyouGraduationUpstream+path, response.StatusCode, string(body))
		if readErr != nil {
			logUpstreamFailure(r.Context(), youyouGraduationUpstream+path, readErr, string(body))
		}
		logUpstreamFailure(r.Context(), youyouGraduationUpstream+path, &upstreamAPIError{Kind: "invalid_response", HTTPStatus: response.StatusCode, Message: "优优下载返回无效文件", Raw: string(body)}, string(body))
		graduationSendError(w, graduationError(409, upstreamMessageFromRaw(string(body), "文件尚未生成或已过期")))
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(draft.Title+suffix))
	if response.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if _, copyErr := io.Copy(w, reader); copyErr != nil {
		logUpstreamFailure(r.Context(), youyouGraduationUpstream+path, copyErr, "")
	}
}

func graduationDownloadResponse(ctx context.Context, path string, retried bool) (*http.Response, error) {
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(hy.URL, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", "auth_token="+token)
	response, err := upstreamUploadHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusUnauthorized && !retried {
		if _, err := getYouyouToken(ctx, true); err == nil {
			response.Body.Close()
			return graduationDownloadResponse(ctx, path, true)
		}
	}
	return response, nil
}

func graduationCasePath(raw, upstreamBase string) (string, error) {
	base, err := url.Parse(upstreamBase)
	if err != nil || base.Host == "" {
		return "", graduationError(502, "上游地址无效")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Fragment != "" {
		return "", graduationError(502, "案例图片地址无效")
	}
	if strings.Contains(parsed.Path, "%") || strings.Contains(parsed.Path, "\\") {
		return "", graduationError(502, "案例图片路径无效")
	}
	for _, part := range strings.Split(parsed.Path, "/") {
		if part == ".." || part == "." {
			return "", graduationError(502, "案例图片路径无效")
		}
	}
	resolved := base.ResolveReference(parsed)
	if resolved.Host != base.Host || resolved.Scheme != base.Scheme || !strings.HasPrefix(resolved.Path, "/") || strings.Contains(resolved.Path, "\\") {
		return "", graduationError(502, "案例图片地址不受信任")
	}
	for _, part := range strings.Split(resolved.Path, "/") {
		if part == ".." || part == "." {
			return "", graduationError(502, "案例图片路径无效")
		}
	}
	return resolved.RequestURI(), nil
}

func youyouGraduationCaseHandler(w http.ResponseWriter, r *http.Request) {
	category := r.URL.Query().Get("category")
	if category != "computer" && category != "empirical" {
		graduationSendError(w, graduationError(400, "案例类别无效"))
		return
	}
	data, responseMessage, err := graduationCallWithMessage(r.Context(), http.MethodGet, "case?category="+url.QueryEscape(category), nil)
	if err != nil {
		graduationSendError(w, err)
		return
	}
	pages, _ := data["pages"].([]interface{})
	if page := r.URL.Query().Get("page"); page != "" {
		index, parseErr := strconv.Atoi(page)
		if parseErr != nil || index < 0 || index >= len(pages) {
			graduationSendError(w, graduationError(404, "案例页面不存在"))
			return
		}
		hy, err := getYouyouHuoyuan()
		if err != nil {
			graduationSendError(w, err)
			return
		}
		path, err := graduationCasePath(graduationString(pages[index]), hy.URL)
		if err != nil {
			graduationSendError(w, err)
			return
		}
		body, status, err := doYouyouRequest(r.Context(), http.MethodGet, path, nil, false)
		contentType := http.DetectContentType(body)
		if err != nil || status < 200 || status >= 300 || (contentType != "image/png" && contentType != "image/jpeg" && contentType != "image/webp") {
			logUpstreamFailure(r.Context(), path, err, string(body))
			graduationSendError(w, graduationError(502, upstreamMessageFromRaw(string(body), upstreamErrorMessage(err, "案例图片加载失败"))))
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=300")
		_, _ = w.Write(body)
		return
	}
	urls := make([]string, 0, len(pages))
	for index := range pages {
		urls = append(urls, "/api/youyou/gradproject/case/page?category="+url.QueryEscape(category)+"&page="+strconv.Itoa(index))
	}
	if responseMessage == "" {
		responseMessage = "成功"
	}
	sendSuccess(w, map[string]interface{}{"available": graduationBool(data["available"]), "pages": urls, "total": len(urls), "title": graduationString(data["title"])}, responseMessage)
}

func youyouGraduationCasePageHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("page") == "" {
		graduationSendError(w, graduationError(400, "缺少案例页码"))
		return
	}
	youyouGraduationCaseHandler(w, r)
}
