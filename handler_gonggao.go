package main

import (
	"net/http"
	"strconv"
	"strings"
)

// ================================
// 公告管理请求体定义（带 validator 强校验）
// ================================

type AddNoticeReq struct {
	Title   string `json:"title"   validate:"required,max=100"`
	Content string `json:"content" validate:"required"`
	Status  int    `json:"status"  validate:"oneof=0 1"`
	IsTop   int    `json:"is_top"  validate:"oneof=0 1"`
}

type UpdateNoticeReq struct {
	ID      int64  `json:"id"      validate:"required,gt=0"`
	Title   string `json:"title"   validate:"required,max=100"`
	Content string `json:"content" validate:"required"`
	Status  int    `json:"status"  validate:"oneof=0 1"`
	IsTop   int    `json:"is_top"  validate:"oneof=0 1"`
}

type DeleteNoticeReq struct {
	Ids []int64 `json:"ids" validate:"required,min=1"`
}

// ================================
// 公告处理器
// ================================

func getNoticeListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, limit, offset := getPageParams(r)

	type NoticeRow struct {
		ID        *int64  `db:"id"`
		Title     *string `db:"notice_title"`
		Content   *string `db:"notice_content"`
		Status    *string `db:"status"`
		IsTop     *int64  `db:"is_top"`
		CreatedAt *string `db:"created_at"`
	}
	var noticesList []NoticeRow
	if err := db.SelectContext(ctx, &noticesList,
		"SELECT id, notice_title, notice_content, status, is_top, created_at FROM lc_study_notice WHERE status = 1 ORDER BY is_top DESC, id DESC LIMIT ?, ?",
		offset, limit); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	notices := make([]map[string]interface{}, 0, len(noticesList))
	for _, n := range noticesList {
		item := map[string]interface{}{}
		if n.ID != nil {
			item["id"] = *n.ID
		}
		if n.Title != nil {
			item["title"] = *n.Title
		}
		if n.Content != nil {
			item["content"] = *n.Content
		}
		if n.Status != nil {
			item["status"] = *n.Status
		}
		if n.IsTop != nil {
			item["is_top"] = *n.IsTop
		}
		// 数据库直接返回时间字符串，前端直接使用
		if n.CreatedAt != nil {
			item["created_at"] = *n.CreatedAt
		}
		notices = append(notices, item)
	}
	sendSuccess(w, notices, "查询成功")
}

func getAdminNoticeListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, pageSize, offset := getPageParams(r)

	titleFilter := strings.TrimSpace(r.URL.Query().Get("title"))
	statusFilter := r.URL.Query().Get("status")

	// 构建统一查询条件，SELECT 与 COUNT 共用同一套 whereClause + args
	var args []interface{}
	whereClause := "WHERE 1=1"

	if titleFilter != "" {
		whereClause += " AND notice_title LIKE ?"
		args = append(args, "%"+titleFilter+"%")
	}
	if statusFilter != "" {
		if status, parseErr := strconv.Atoi(statusFilter); parseErr == nil {
			whereClause += " AND status = ?"
			args = append(args, status)
		}
	}

	// 查询列表
	type AdminNoticeRow struct {
		ID      *int64  `db:"id"`
		Title   *string `db:"notice_title"`
		Content *string `db:"notice_content"`
		Status  *int64  `db:"status"`
		IsTop   *int64  `db:"is_top"`
	}
	var noticesList []AdminNoticeRow
	listArgs := append(args, offset, pageSize)
	if err := db.SelectContext(ctx, &noticesList,
		"SELECT id, notice_title, notice_content, status, is_top FROM lc_study_notice "+whereClause+" ORDER BY is_top DESC, id DESC LIMIT ?, ?",
		listArgs...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(noticesList))
	for _, n := range noticesList {
		item := map[string]interface{}{}
		if n.ID != nil {
			item["id"] = *n.ID
		}
		if n.Title != nil {
			item["title"] = *n.Title
		}
		if n.Content != nil {
			item["content"] = *n.Content
		}
		if n.Status != nil {
			item["status"] = int(*n.Status)
		}
		if n.IsTop != nil {
			item["is_top"] = int(*n.IsTop)
		}
		records = append(records, item)
	}

	// 统计总数（复用 whereClause + args）
	var total int
	if err := db.GetContext(ctx, &total,
		"SELECT COUNT(*) FROM lc_study_notice "+whereClause, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "获取公告列表成功")
}

func addNoticeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req AddNoticeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	res, err := ExecAndInvalidateCache(ctx,
		"INSERT INTO lc_study_notice (notice_title, notice_content, status, is_top) VALUES (?, ?, ?, ?)",
		[]interface{}{CleanStr(req.Title), CleanStr(req.Content), req.Status, req.IsTop},
	)
	if err != nil {
		sendError(w, "新增公告失败", 500)
		return
	}
	lastId, _ := res.LastInsertId()
	sendSuccess(w, map[string]interface{}{"id": lastId}, "新增成功")
}

func updateNoticeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req UpdateNoticeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	_, err := ExecAndInvalidateCache(ctx,
		"UPDATE lc_study_notice SET notice_title = ?, notice_content = ?, status = ?, is_top = ? WHERE id = ?",
		[]interface{}{CleanStr(req.Title), CleanStr(req.Content), req.Status, req.IsTop, req.ID},
	)
	if err != nil {
		sendError(w, "更新公告失败", 500)
		return
	}
	sendSuccess(w, nil, "更新成功")
}

func deleteNoticeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req DeleteNoticeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	query := "DELETE FROM lc_study_notice WHERE id IN (" + SQLPlaceholders(len(req.Ids)) + ")"
	if _, err := ExecAndInvalidateCache(ctx, query, Int64SliceToArgs(req.Ids)); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	sendSuccess(w, nil, "删除成功")
}
