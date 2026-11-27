package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	json "github.com/json-iterator/go"
	"github.com/tidwall/gjson"
)

// ================================
// 优优 模板管理（纯 CRUD 透传，无计费、无本地落单）
// 复用 handler_youyou.go 的 doYouyouRequest / sendSuccess / sendError 等基础设施。
// 上游协议见 uuwrite.com：
//   列表  GET    /api/templates/list（?is_public&user_id&search）
//   新建  POST   /api/templates/create（{name, config, isPublic}）
//   更新  PUT    /api/templates/{id}（{name?, config?, isPublic?}）
//   删除  DELETE /api/templates/{id}
//   上传封面 POST   /api/templates/{id}/upload-cover（multipart file，.docx ≤ 10MB）
//   删除封面 DELETE /api/templates/{id}/cover
//   解析格式 POST   /api/templates/{id}/parse-format（multipart file，.docx ≤ 10MB）
// 模板按上游 auth_token 做用户隔离，本层不做额外 uid 归属校验。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Get("/templates/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateListHandler))))
//   sub.Post("/templates/create", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateCreateHandler))))
//   sub.Put("/templates/{id}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateUpdateHandler))))
//   sub.Delete("/templates/{id}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateDeleteHandler))))
//   sub.Post("/templates/{id}/upload-cover", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateUploadCoverHandler))))
//   sub.Delete("/templates/{id}/cover", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateDeleteCoverHandler))))
//   sub.Post("/templates/{id}/parse-format", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateParseFormatHandler))))
//
// 注：/templates/{id} 与 /templates/list、/templates/create 同前缀，chi 静态段优先于 {id} 参数段，
// 故 list/create 不会被 {id} 误匹配（由控制器按上面顺序注册）。

// youyouTemplateCoverMaxBytes 封面 / 格式文件上游限制：.docx ≤ 10MB。
const youyouTemplateCoverMaxBytes int64 = 10 << 20

// youyouTemplateID 取并校验路径参数 {id}（防止空段与路径穿越）。
func youyouTemplateID(r *http.Request) (string, bool) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	if id == "" || strings.ContainsAny(id, "/?#") {
		return "", false
	}
	return id, true
}

// ================================
// 1. 列表（双存储合并）
// ================================

// youyouTemplateRow 本地个人模板表 lc_study_yy_template 的行。
type youyouTemplateRow struct {
	TemplateID string  `db:"template_id"`
	UID        int64   `db:"uid"`
	Name       string  `db:"name"`
	Config     *string `db:"config"`
	IsPublic   int     `db:"is_public"`
	IsReadonly int     `db:"is_readonly"`
	CreateTime string  `db:"create_time"`
	UpdateTime string  `db:"update_time"`
}

// youyouTemplateItem 前端契约：{id,name,isPublic,isReadOnly,userId,config,createdAt,updatedAt,source}。
// 与 vendor get_templates 暴露的字段一一对应，前端 isPublicTpl/isLocked/filteredList 依赖之。
type youyouTemplateItem struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	IsPublic     bool        `json:"isPublic"`
	IsReadOnly   bool        `json:"isReadOnly"`
	UserID       interface{} `json:"userId"`
	Config       interface{} `json:"config"`
	PreviewImage string      `json:"previewImage,omitempty"`
	CreatedAt    string      `json:"createdAt"`
	UpdatedAt    string      `json:"updatedAt"`
	Source       string      `json:"source"`
}

// parseTemplateConfig 把存库的 config JSON 字符串还原为对象；空/非法则返回空对象 {}（与 vendor json_decode 行为一致）。
func parseTemplateConfig(cfg *string) interface{} {
	if cfg != nil && gjson.Valid(*cfg) {
		return gjson.Parse(*cfg).Value()
	}
	return map[string]interface{}{}
}

// localTemplateRowToItem 本地行 → 前端 item（source='local'，userId=归属uid）。
// 封面从 config.previewImage 取出（与上游一致），由 list handler 统一绝对化。
func localTemplateRowToItem(row youyouTemplateRow) youyouTemplateItem {
	preview := ""
	if row.Config != nil {
		preview = gjson.Get(*row.Config, "previewImage").String()
	}
	return youyouTemplateItem{
		ID:           row.TemplateID,
		Name:         row.Name,
		IsPublic:     row.IsPublic != 0,
		IsReadOnly:   row.IsReadonly != 0,
		UserID:       row.UID,
		Config:       parseTemplateConfig(row.Config),
		PreviewImage: preview,
		CreatedAt:    row.CreateTime,
		UpdatedAt:    row.UpdateTime,
		Source:       "local",
	}
}

// absolutizeYouyouPreview 把上游返回的 previewImage 相对路径补成完整 URL（货源 base + path）。
// 已是 http(s) 绝对地址或空则原样返回。base 取货源缓存数据的 URL，不写死。
func absolutizeYouyouPreview(base, preview string) string {
	preview = strings.TrimSpace(preview)
	if preview == "" || strings.HasPrefix(preview, "http://") || strings.HasPrefix(preview, "https://") {
		return preview
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(preview, "/")
}

// remoteTemplateItems 从上游 /api/templates/list 的响应里取「公共/只读」模板作为远程项（source='remote'，userId=null）。
// 与 vendor get_templates 一致：仅收 isPublic||isReadOnly 的远程模板，个人模板一律走本地表。
// previewImage 原样带出（相对路径），由 list handler 统一绝对化。
func remoteTemplateItems(raw []byte) []youyouTemplateItem {
	items := gjson.GetBytes(raw, "items")
	if !items.IsArray() {
		return nil
	}
	out := make([]youyouTemplateItem, 0, len(items.Array()))
	for _, t := range items.Array() {
		isPublic := t.Get("isPublic").Bool()
		isReadOnly := t.Get("isReadOnly").Bool()
		if !isPublic && !isReadOnly {
			continue
		}
		cfg := t.Get("config")
		var cfgVal interface{} = map[string]interface{}{}
		if cfg.Exists() {
			cfgVal = cfg.Value()
		}
		// previewImage 上游嵌在 config.previewImage 内（兼容顶层）。
		preview := t.Get("config.previewImage").String()
		if preview == "" {
			preview = t.Get("previewImage").String()
		}
		out = append(out, youyouTemplateItem{
			ID:           t.Get("id").String(),
			Name:         t.Get("name").String(),
			IsPublic:     true,
			IsReadOnly:   isReadOnly,
			UserID:       nil,
			Config:       cfgVal,
			PreviewImage: preview,
			CreatedAt:    t.Get("createdAt").String(),
			UpdatedAt:    t.Get("updatedAt").String(),
			Source:       "remote",
		})
	}
	return out
}

// listLocalTemplates 读本地个人模板：管理员看全部，普通用户仅看自己的；最新在前。
func listLocalTemplates(ctx context.Context, uid int64) ([]youyouTemplateRow, error) {
	query := "SELECT template_id, uid, name, config, is_public, is_readonly, create_time, update_time FROM lc_study_yy_template"
	var args []interface{}
	if uid != youyouAdminUID {
		query += " WHERE uid = ?"
		args = append(args, uid)
	}
	query += " ORDER BY id DESC"
	var rows []youyouTemplateRow
	if err := db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// ================================
// 1. 列表（双存储合并：远程公共模板 + 本地个人模板）
// ================================

func youyouTemplateListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	// 货源 base URL（用于把上游 previewImage 相对路径补成完整 URL，不写死）。
	base := ""
	if hy, err := getYouyouHuoyuan(); err == nil && hy != nil {
		base = hy.URL
	}

	// (a) 远程公共模板（上游失败不致命：仍返回本地个人模板，避免新建的模板因上游抖动而整体消失）。
	var remote []youyouTemplateItem
	resp, status, remoteErr := doYouyouRequest(ctx, http.MethodGet, "/api/templates/list", nil, false)
	remoteMessage := upstreamMessageFromRawOptional(string(resp))
	if remoteErr == nil && status >= http.StatusOK && status < http.StatusMultipleChoices {
		remote = remoteTemplateItems(resp)
	}

	// (b) 本地个人模板（按 uid 归属）。本地表缺失/查询失败不致命：降级为仅返回远程公共模板，
	// 避免因迁移未执行或数据库抖动导致整页"暂无模板"。
	localRows, err := listLocalTemplates(ctx, uid)
	if err != nil {
		localRows = nil
	}

	// (c) 合并：远程公共在前，本地个人在后（本地已按最新在前）。
	items := make([]youyouTemplateItem, 0, len(remote)+len(localRows))
	items = append(items, remote...)
	for _, row := range localRows {
		items = append(items, localTemplateRowToItem(row))
	}

	// (d) 封面统一绝对化：上游返回的 previewImage 是相对路径，前缀货源 base URL 后前端可直接显示。
	for i := range items {
		items[i].PreviewImage = absolutizeYouyouPreview(base, items[i].PreviewImage)
	}

	if remoteMessage == "" {
		remoteMessage = "成功"
	}
	sendSuccess(w, map[string]interface{}{"items": items}, remoteMessage)
}

// ================================
// 3. 新建（透传 body）
// ================================

// youyouTemplateSaveReq 新建/更新模板请求体（前端 YouyouTemplateSavePayload）。
type youyouTemplateSaveReq struct {
	Name     string          `json:"name"`
	Config   json.RawMessage `json:"config"`
	IsPublic bool            `json:"isPublic"`
}

func youyouTemplateCreateHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	ctx := r.Context()

	body, _ := io.ReadAll(r.Body)
	var req youyouTemplateSaveReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		sendError(w, "模板名称不能为空", 400)
		return
	}
	if len(req.Config) == 0 || !gjson.ValidBytes(req.Config) {
		sendError(w, "模板配置不能为空", 400)
		return
	}

	// 先同步到上游创建模板（透传原始 body，含 name/config/isPublic）。
	resp, status, err := doYouyouRequest(ctx, http.MethodPost, "/api/templates/create", body, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendPaperUpstreamResponseError(w, string(resp), "创建模板失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 取上游返回的模板ID：vendor 读 $result['data']['id']，data 即整个响应体，故路径为顶层 id；
	// 个别封装可能再裹一层 data，故兜底读 data.id。
	bodyStr := string(resp)
	templateID := strings.TrimSpace(gjson.Get(bodyStr, "id").String())
	if templateID == "" {
		templateID = strings.TrimSpace(gjson.Get(bodyStr, "data.id").String())
	}
	if templateID == "" {
		sendPaperUpstreamResponseError(w, string(resp), "创建模板失败：上游未返回模板ID", 500)
		return
	}

	// 落本地表（个人模板按 uid 归属）。config 存原始 JSON 字符串。
	isPublic := 0
	if req.IsPublic {
		isPublic = 1
	}
	_, err = db.ExecContext(ctx,
		"INSERT INTO lc_study_yy_template (template_id, uid, name, config, is_public) VALUES (?,?,?,?,?)",
		templateID, uid, req.Name, string(req.Config), isPublic)
	if err != nil {
		// 本地落库失败：上游已创建，回滚上游模板，避免产生本地不可见的孤儿模板。
		_, _, _ = doYouyouRequest(ctx, http.MethodDelete, "/api/templates/"+url.PathEscape(templateID), nil, false)
		sendError(w, "模板创建失败：本地保存出错", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{"id": templateID}, upstreamMessageFromRaw(string(resp), "模板创建成功"))
}

// ================================
// 4. 更新（透传 body）
// ================================

func youyouTemplateUpdateHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := youyouTemplateID(r)
	if !ok {
		sendError(w, "缺少模板ID", 400)
		return
	}
	uid := mustGetUID(r)
	ctx := r.Context()

	body, _ := io.ReadAll(r.Body)
	var req youyouTemplateSaveReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}

	// 归属校验：仅本地个人模板可改，所有者或管理员可改；公共/远程模板只读。
	var row youyouTemplateRow
	err := db.GetContext(ctx, &row,
		"SELECT template_id, uid, name, config, is_public, is_readonly, create_time, update_time FROM lc_study_yy_template WHERE template_id = ? LIMIT 1", id)
	if err == sql.ErrNoRows {
		sendError(w, "模板不存在或不可修改", 404)
		return
	}
	if err != nil {
		sendError(w, "查询模板失败", 500)
		return
	}
	if row.IsReadonly != 0 {
		sendError(w, "系统模板不能修改", 403)
		return
	}
	if row.UID != uid && uid != youyouAdminUID {
		sendError(w, "无权修改此模板", 403)
		return
	}

	// 先同步上游（透传原始 body）。上游失败则不改本地，避免本地/上游不一致。
	resp, status, err := doYouyouRequest(ctx, http.MethodPut, "/api/templates/"+url.PathEscape(id), body, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		sendPaperUpstreamResponseError(w, string(resp), "更新模板失败", upstreamFailureWebCode(int64(status)))
		return
	}

	// 更新本地行：仅更新本次请求提供的字段（name / config / isPublic）。
	sets := []string{}
	args := []interface{}{}
	if name := strings.TrimSpace(req.Name); name != "" {
		sets = append(sets, "name = ?")
		args = append(args, name)
	}
	if len(req.Config) > 0 && gjson.ValidBytes(req.Config) {
		sets = append(sets, "config = ?")
		args = append(args, string(req.Config))
	}
	if gjson.GetBytes(body, "isPublic").Exists() {
		isPublic := 0
		if req.IsPublic {
			isPublic = 1
		}
		sets = append(sets, "is_public = ?")
		args = append(args, isPublic)
	}
	if len(sets) > 0 {
		args = append(args, id)
		if _, err := db.ExecContext(ctx,
			"UPDATE lc_study_yy_template SET "+strings.Join(sets, ", ")+" WHERE template_id = ?", args...); err != nil {
			sendError(w, "模板更新失败：本地保存出错", 500)
			return
		}
	}

	sendSuccess(w, nil, upstreamMessageFromRaw(string(resp), "模板更新成功"))
}

// ================================
// 5. 删除
// ================================

func youyouTemplateDeleteHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := youyouTemplateID(r)
	if !ok {
		sendError(w, "缺少模板ID", 400)
		return
	}
	uid := mustGetUID(r)
	ctx := r.Context()

	// 仅本地个人模板可删；归属校验：所有者或管理员；只读系统模板不可删。
	var row youyouTemplateRow
	err := db.GetContext(ctx, &row,
		"SELECT template_id, uid, name, config, is_public, is_readonly, create_time, update_time FROM lc_study_yy_template WHERE template_id = ? LIMIT 1", id)
	if err == sql.ErrNoRows {
		sendError(w, "模板不存在或不可删除", 404)
		return
	}
	if err != nil {
		sendError(w, "查询模板失败", 500)
		return
	}
	if row.IsReadonly != 0 {
		sendError(w, "系统模板不能删除", 403)
		return
	}
	if row.UID != uid && uid != youyouAdminUID {
		sendError(w, "无权删除此模板", 403)
		return
	}

	// 先同步上游删除（上游失败不阻断本地删除：上游可能已不存在，与 vendor 一致）。
	deleteResp, _, _ := doYouyouRequest(ctx, http.MethodDelete, "/api/templates/"+url.PathEscape(id), nil, false)

	if _, err := db.ExecContext(ctx, "DELETE FROM lc_study_yy_template WHERE template_id = ?", id); err != nil {
		sendError(w, "模板删除失败", 500)
		return
	}

	sendSuccess(w, nil, upstreamMessageFromRaw(string(deleteResp), "模板删除成功"))
}

// ================================
// 6. 上传封面（multipart）
// ================================

func youyouTemplateUploadCoverHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := youyouTemplateID(r)
	if !ok {
		sendError(w, "缺少模板ID", 400)
		return
	}
	youyouTemplateProxyDocxUpload(w, r, "/api/templates/"+url.PathEscape(id)+"/upload-cover", "封面上传失败")
}

// ================================
// 7. 删除封面
// ================================

func youyouTemplateDeleteCoverHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := youyouTemplateID(r)
	if !ok {
		sendError(w, "缺少模板ID", 400)
		return
	}
	resp, status, err := doYouyouRequest(r.Context(), http.MethodDelete, "/api/templates/"+url.PathEscape(id)+"/cover", nil, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, "删除封面失败")
}

// ================================
// 8. 解析格式（multipart）
// ================================

func youyouTemplateParseFormatHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := youyouTemplateID(r)
	if !ok {
		sendError(w, "缺少模板ID", 400)
		return
	}
	youyouTemplateProxyDocxUpload(w, r, "/api/templates/"+url.PathEscape(id)+"/parse-format", "格式解析失败")
}

// youyouTemplateProxyDocxUpload 封面上传 / 格式解析共用的 .docx multipart 透传流程。
// 解析表单 -> 校验 ≤10MB -> 透传上游 -> 透传 JSON 响应。
func youyouTemplateProxyDocxUpload(w http.ResponseWriter, r *http.Request, path, fallbackMsg string) {
	ctx, cancel := prepareZhiwenSlowRequest(w, r)
	defer cancel()

	if !parseZhiwenUploadForm(w, r) {
		return
	}
	defer cleanupZhiwenMultipartForm(r)

	// 上游限制 .docx ≤ 10MB，在通用 50MB 校验之外再补一道。
	if fhs := r.MultipartForm.File["file"]; len(fhs) > 0 && fhs[0] != nil && fhs[0].Size > youyouTemplateCoverMaxBytes {
		sendError(w, "文件过大，最大支持 10MB", http.StatusRequestEntityTooLarge)
		return
	}

	resp, status, err := proxyYouyouTemplateUpload(ctx, path, r, false)
	if err != nil {
		sendUpstreamError(w, err, "请求上游API失败，请稍后重试", 500)
		return
	}
	processYouyouJSONResponse(w, resp, status, fallbackMsg)
}

// proxyYouyouTemplateUpload 把当前请求里的 file 字段透传到优优上游（带 Cookie auth_token，401 重登重试一次）。
// 复用 handler_zhiwen.go 的临时文件 multipart 构造工具，避免大文件占内存。
// 私有、模板模块专用，避免与其它 handler_youyou_<module>.go 兄弟文件符号冲突。
func proxyYouyouTemplateUpload(ctx context.Context, path string, r *http.Request, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	if r.MultipartForm == nil {
		return nil, 0, errors.New("上传表单未解析")
	}
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, 500, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, 500, err
	}

	file, handler, err := r.FormFile("file")
	if err != nil {
		return nil, 400, errors.New("缺少有效载荷(File)")
	}
	defer file.Close()
	if handler == nil || handler.Size <= 0 {
		return nil, 400, errors.New("上传文件不能为空")
	}

	uploadPath, cleanupUpload, err := copyZhiwenUploadToTemp(file)
	if err != nil {
		return nil, 500, err
	}
	defer cleanupUpload()

	fileContentType := handler.Header.Get("Content-Type")
	if fileContentType == "" {
		fileContentType = "application/octet-stream"
	}

	bodyFile, contentType, cleanupBody, err := buildZhiwenMultipartBodyTemp(uploadPath, handler.Filename, fileContentType, r.MultipartForm.Value)
	if err != nil {
		return nil, 500, err
	}
	defer cleanupBody()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(hy.URL, "/")+path, bodyFile)
	if err != nil {
		return nil, 500, err
	}
	// 显式 Content-Length，避免 *os.File 走 chunked，uuwrite(PHP) 上游不接受 chunked。
	if fi, statErr := bodyFile.Stat(); statErr == nil {
		req.ContentLength = fi.Size()
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Cookie", "auth_token="+token)

	resp, err := upstreamUploadHTTPClient.Do(req)
	if err != nil {
		return nil, 502, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()
	respBody, readErr := io.ReadAll(resp.Body)
	observeYouyouResponse(ctx, path, resp.StatusCode, respBody)
	if readErr != nil {
		logUpstreamFailure(ctx, path, readErr, string(respBody))
	}

	if resp.StatusCode == http.StatusUnauthorized && !isRetry {
		if _, lerr := getYouyouToken(ctx, true); lerr == nil {
			return proxyYouyouTemplateUpload(ctx, path, r, true)
		}
	}
	return respBody, resp.StatusCode, nil
}
