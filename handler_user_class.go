package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

// ================================
// 数据模型
// ================================
// 默认商品图片（不可删除）
const defaultProductImage = "/uploads/wk.png"

// UserClassRow 用户课程关联表行
type UserClassRow struct {
	ID                int64           `db:"id" json:"id"`
	UID               int64           `db:"uid" json:"uid"`
	Cid               string          `db:"cid" json:"cid"`
	Sort              int             `db:"sort" json:"sort"`
	Sales             int             `db:"sales" json:"sales"`
	AgentClassName    string          `db:"agent_class_name" json:"agent_class_name"`
	AgentClassPrice   decimal.Decimal `db:"agent_class_price" json:"agent_class_price"`
	AgentClassStatus  int             `db:"agent_class_status" json:"agent_class_status"`
	AgentClassContent string          `db:"agent_class_content" json:"agent_class_content"`
	AgentClassImage   string          `db:"agent_class_image" json:"agent_class_image"`
	CreatedAt         sql.NullTime    `db:"created_at" json:"created_at,omitempty"`
	UpdatedAt         sql.NullTime    `db:"updated_at" json:"updated_at,omitempty"`
}

// UserClassListResp 列表响应
type UserClassListResp struct {
	Records []UserClassRecord `json:"records"`
	Total   int64             `json:"total"`
}

// UserClassRecord 列表记录（含原始 class name）
type UserClassRecord struct {
	ID                int64  `json:"id"`
	UID               int64  `json:"uid"`
	Cid               string `json:"cid"`
	Sort              int    `json:"sort"`
	Sales             int    `json:"sales"`
	AgentClassName    string `json:"agent_class_name"`
	AgentClassPrice   string `json:"agent_class_price"`
	AgentClassStatus  int    `json:"agent_class_status"`
	AgentClassContent string `json:"agent_class_content"`
	AgentClassImage   string `json:"agent_class_image"`
	OriginalClassName string `json:"original_class_name,omitempty"`
	CreatedAt         string `json:"created_at,omitempty"`
	UpdatedAt         string `json:"updated_at,omitempty"`
}

// ================================
// 用户课程关联列表 [GET] /api/mall/user_class/list
//
// Query 参数：
//   - cid      精确匹配 CID
//   - status   精确匹配状态（1=启用，0=禁用）
//   - uid      精确匹配用户UID
//   - page     页码（默认1）
//   - pageSize 每页条数（默认20）
//
// 响应：
//   - records：当前页数据
//   - total：满足条件的总条数
//
// 查询 lc_study_user_class 时，对 cid 字段通过 ClassCache 查 class 表的 name，
// 作为 original_class_name 返回给前端展示"原商品"。
// ================================
func userClassListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	// --- 当前用户身份判断 ---
	requestUID := mustGetUID(r)

	// --- 分页参数 ---
	_, pageSize, offset := getPageParams(r)

	// --- 过滤参数 ---
	statusStr := q.Get("status")
	keyword := q.Get("keyword")

	var statusVal int = -1
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			statusVal = v
		}
	}

	// --- 动态 WHERE 构造 ---
	args := []interface{}{}
	where := "1=1"
	if statusVal >= 0 {
		where += " AND agent_class_status = ?"
		args = append(args, statusVal)
	}

	where += " AND uid = ?"
	args = append(args, requestUID)

	if keyword != "" {
		where += " AND agent_class_name LIKE ?"
		args = append(args, "%"+keyword+"%")
	}

	// --- COUNT ---
	var total int64
	countSQL := "SELECT COUNT(*) FROM lc_study_user_class WHERE " + where
	if err := db.GetContext(ctx, &total, countSQL, args...); err != nil {
		if err == sql.ErrNoRows {
			total = 0
		} else {
			sendError(w, "查询失败", 500)
			return
		}
	}

	// --- 数据查询 ---
	querySQL := `SELECT id, uid, cid, sort, sales,
		agent_class_name, agent_class_price, agent_class_status,
		agent_class_content, agent_class_image
		FROM lc_study_user_class WHERE ` + where + ` ORDER BY sort ASC, id DESC LIMIT ?, ?`
	args = append(args, offset, pageSize)

	var rows []UserClassRow
	if err := db.SelectContext(ctx, &rows, querySQL, args...); err != nil {
		if err == sql.ErrNoRows {
			rows = []UserClassRow{}
		} else {
			sendError(w, "查询失败", 500)
			return
		}
	}

	// --- 收集所有 cid，批量查 ClassCache ---
	cidSet := make(map[string]struct{})
	for _, row := range rows {
		if row.Cid != "" {
			cidSet[row.Cid] = struct{}{}
		}
	}

	// --- 转换为前端响应结构（含 original_class_name） ---
	records := make([]UserClassRecord, 0, len(rows))
	for _, row := range rows {
		rec := UserClassRecord{
			ID:                row.ID,
			UID:               row.UID,
			Cid:               row.Cid,
			Sort:              row.Sort,
			Sales:             row.Sales,
			AgentClassName:    row.AgentClassName,
			AgentClassPrice:   FormatPrice(row.AgentClassPrice, ctx),
			AgentClassStatus:  row.AgentClassStatus,
			AgentClassContent: row.AgentClassContent,
			AgentClassImage:   row.AgentClassImage,
		}
		if row.CreatedAt.Valid {
			rec.CreatedAt = row.CreatedAt.Time.Format("2006-01-02 15:04:05")
		}
		if row.UpdatedAt.Valid {
			rec.UpdatedAt = row.UpdatedAt.Time.Format("2006-01-02 15:04:05")
		}

		// 通过 ClassCache 查 class 表的 name（走Redis缓存）
		if row.Cid != "" {
			if cidInt, err := strconv.ParseInt(row.Cid, 10, 64); err == nil {
				if classItem, ok := GetClassByCid(cidInt); ok {
					rec.OriginalClassName = classItem.Name
				}
			}
		}

		records = append(records, rec)
	}

	sendSuccess(w, UserClassListResp{Records: records, Total: total}, "查询成功")
}

// ================================
// 新增用户课程 [POST] /api/mall/user_class/add
//
// 请求体：
//   - uid                int64   用户UID（可选，不传则取当前登录用户）
//   - cid                string  必填，课程CID
//   - sort               int     排序（默认0）
//   - agent_class_name   string  课程名称（必填）
//   - agent_class_price  string  售价（必填，格式如 "9.90"）
//   - agent_class_status int     状态（默认1启用）
//   - agent_class_content string 课程说明
//   - agent_class_image  string  图片URL
//
// ================================
func userClassAddHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	uid := mustGetUID(r)

	var req UserClassAddReq
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		sendError(w, "请求体解析失败", 400)
		return
	}

	// 参数校验
	if strings.TrimSpace(req.Cid) == "" {
		sendError(w, "请填写 CID", 400)
		return
	}
	if strings.TrimSpace(req.AgentClassName) == "" {
		sendError(w, "请填写课程名称", 400)
		return
	}
	if req.AgentClassPrice == "" {
		sendError(w, "请填写售价", 400)
		return
	}
	// 校验价格格式
	if _, err := decimal.NewFromString(req.AgentClassPrice); err != nil {
		sendError(w, "售价格式不正确", 400)
		return
	}

	status := req.AgentClassStatus
	if status != 0 {
		status = 1
	}

	userInfo, _ := queryUserInfoByUID(uid)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	// 普通用户只能给自己的商城新增商品；管理员可显式指定目标 UID。
	insertUID := uid
	if isAdmin && req.UID > 0 {
		insertUID = req.UID
	}

	sortVal := req.Sort
	if sortVal < 0 {
		sortVal = 0
	}

	salesVal := req.Sales
	if salesVal < 0 {
		salesVal = 0
	}

	// 图片为空时使用默认图片
	productImage := req.AgentClassImage
	if strings.TrimSpace(productImage) == "" {
		productImage = defaultProductImage
	}

	insertSQL := `INSERT INTO lc_study_user_class
		(uid, cid, sort, sales, agent_class_name, agent_class_price, agent_class_status,
		agent_class_content, agent_class_image)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := db.ExecContext(ctx, insertSQL,
		insertUID, req.Cid, sortVal, salesVal, req.AgentClassName,
		req.AgentClassPrice, status,
		CleanStr(req.AgentClassContent), CleanStr(productImage))

	if err != nil {
		sendError(w, "新增失败", 500)
		return
	}

	sendSuccess(w, nil, "新增成功")
}

// UserClassAddReq 新增请求
type UserClassAddReq struct {
	UID               int64  `json:"uid"`
	Cid               string `json:"cid"`
	Sort              int    `json:"sort"`
	Sales             int    `json:"sales"`
	AgentClassName    string `json:"agent_class_name"`
	AgentClassPrice   string `json:"agent_class_price"`
	AgentClassStatus  int    `json:"agent_class_status"`
	AgentClassContent string `json:"agent_class_content"`
	AgentClassImage   string `json:"agent_class_image"`
}

// ================================
// 更新用户课程 [POST] /api/mall/user_class/update
//
// 请求体：
//   - id                 int64   必填，记录ID
//   - uid                int64   可选
//   - cid                string  课程CID
//   - sort               int     排序
//   - agent_class_name   string  课程名称
//   - agent_class_price  string  售价
//   - agent_class_status int     状态
//   - agent_class_content string 课程说明
//   - agent_class_image  string  图片URL
//
// ================================
func userClassUpdateHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	var req UserClassUpdateReq
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		sendError(w, "请求体解析失败", 400)
		return
	}

	if req.ID <= 0 {
		sendError(w, "记录ID不能为空", 400)
		return
	}
	if strings.TrimSpace(req.Cid) == "" {
		sendError(w, "请填写 CID", 400)
		return
	}
	if strings.TrimSpace(req.AgentClassName) == "" {
		sendError(w, "请填写课程名称", 400)
		return
	}
	if req.AgentClassPrice == "" {
		sendError(w, "请填写售价", 400)
		return
	}
	if _, err := decimal.NewFromString(req.AgentClassPrice); err != nil {
		sendError(w, "售价格式不正确", 400)
		return
	}

	status := req.AgentClassStatus
	if status != 0 {
		status = 1
	}

	sortVal := req.Sort
	if sortVal < 0 {
		sortVal = 0
	}

	salesVal := req.Sales
	if salesVal < 0 {
		salesVal = 0
	}

	// 图片为空时使用默认图片
	productImage := req.AgentClassImage
	if strings.TrimSpace(productImage) == "" {
		productImage = defaultProductImage
	}

	updateSQL := `UPDATE lc_study_user_class SET
		cid = ?, sort = ?, sales = ?, agent_class_name = ?, agent_class_price = ?,
		agent_class_status = ?, agent_class_content = ?, agent_class_image = ?
		WHERE id = ?`
	args := []interface{}{
		req.Cid, sortVal, salesVal, req.AgentClassName, req.AgentClassPrice,
		status, CleanStr(req.AgentClassContent), CleanStr(productImage), req.ID,
	}
	if !isAdmin {
		updateSQL += " AND uid = ?"
		args = append(args, requestUID)
	}

	result, err := db.ExecContext(ctx, updateSQL, args...)

	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		sendError(w, "记录不存在或无权修改", http.StatusForbidden)
		return
	}

	sendSuccess(w, nil, "更新成功")
}

// UserClassUpdateReq 更新请求
type UserClassUpdateReq struct {
	ID                int64  `json:"id"`
	UID               int64  `json:"uid"`
	Cid               string `json:"cid"`
	Sort              int    `json:"sort"`
	Sales             int    `json:"sales"`
	AgentClassName    string `json:"agent_class_name"`
	AgentClassPrice   string `json:"agent_class_price"`
	AgentClassStatus  int    `json:"agent_class_status"`
	AgentClassContent string `json:"agent_class_content"`
	AgentClassImage   string `json:"agent_class_image"`
}

// ================================
// 删除用户课程 [POST] /api/mall/user_class/delete
//
// 请求体：
//   - ids int[] 必填，要删除的记录ID列表
//
// ================================
func userClassDeleteHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	var req struct {
		IDs []int64 `json:"ids"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		sendError(w, "请求体解析失败", 400)
		return
	}

	if len(req.IDs) == 0 {
		sendError(w, "请选择要删除的记录", 400)
		return
	}

	// 构造 IN (?,?,...)
	placeholders := make([]string, len(req.IDs))
	args := make([]interface{}, len(req.IDs))
	for i, id := range req.IDs {
		placeholders[i] = "?"
		args[i] = id
	}
	inClause := strings.Join(placeholders, ",")

	deleteSQL := "DELETE FROM lc_study_user_class WHERE id IN (" + inClause + ")"
	if !isAdmin {
		deleteSQL += " AND uid = ?"
		args = append(args, requestUID)
	}
	_, err := db.ExecContext(ctx, deleteSQL, args...)
	if err != nil {
		sendError(w, "删除失败", 500)
		return
	}

	sendSuccess(w, nil, "删除成功")
}
