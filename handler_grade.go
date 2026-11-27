package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// ================================
// 等级管理请求体定义（带 validator 校验）
// ================================

type AddGradeReq struct {
	Addprice decimal.Decimal `json:"addprice" validate:"required"`
	Sort     int             `json:"sort"`
	Name     string          `json:"name" validate:"required,max=50"`
	Money    decimal.Decimal `json:"money"`
	Addkf    int             `json:"addkf"`
	Xgkf     int             `json:"xgkf"`
	Status   int             `json:"status" validate:"omitempty,oneof=0 1"`
}

type UpdateGradeReq struct {
	Id       int64           `json:"id" validate:"required"`
	Addprice decimal.Decimal `json:"addprice" validate:"required"`
	Sort     int             `json:"sort"`
	Name     string          `json:"name" validate:"required,max=50"`
	Money    decimal.Decimal `json:"money"`
	Addkf    int             `json:"addkf"`
	Xgkf     int             `json:"xgkf"`
	Status   int             `json:"status" validate:"omitempty,oneof=0 1"`
}

type DeleteGradeReq struct {
	Ids []int64 `json:"ids" validate:"required,min=1"`
}

// ================================
// 等级管理处理器
// ================================

func getGradeListHandler(w http.ResponseWriter, r *http.Request) {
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

	cacheKey := "grade_list"
	hasFilter := name != "" || statusStr != ""

	// 无筛选时：优先从全量缓存中截取分页数据
	if !hasFilter {
		if cached, ok := getCachedList(cacheKey); ok {
			total := len(cached)
			var pageRecords []map[string]interface{}
			if offset < total {
				end := offset + pageSize
				if end > total {
					end = total
				}
				pageRecords = cached[offset:end]
			} else {
				pageRecords = []map[string]interface{}{}
			}
			sendSuccess(w, map[string]interface{}{"records": pageRecords, "total": total}, "获取等级列表成功")
			return
		}

		// 缓存未命中：全量查询数据库（不走 LIMIT，存全量再截取）
		var grades []GradeRow
		if err := db.SelectContext(ctx, &grades, `
			SELECT id, addprice, sort, name, money, addkf, xgkf, status
			FROM lc_study_grade ORDER BY sort ASC, id DESC`); err != nil {
			sendError(w, "查询失败", 500)
			return
		}

		// 构建全量 records 并写入缓存
		allRecords := make([]map[string]interface{}, 0, len(grades))
		for _, g := range grades {
			item := map[string]interface{}{}
			if g.ID != nil && *g.ID != 0 {
				item["id"] = *g.ID
			}
			if g.Addprice != nil {
				item["addprice"] = FormatPrice(*g.Addprice, ctx)
			}
			if g.Sort != nil && *g.Sort != 0 {
				item["sort"] = *g.Sort
			}
			if g.Name != nil && *g.Name != "" {
				item["name"] = *g.Name
			}
			if g.Money != nil {
				item["money"] = FormatPrice(*g.Money, ctx)
			}
			if g.Addkf != nil && *g.Addkf != 0 {
				item["addkf"] = *g.Addkf
			}
			if g.Xgkf != nil && *g.Xgkf != 0 {
				item["xgkf"] = *g.Xgkf
			}
			if g.Status != nil && *g.Status != 0 {
				item["status"] = *g.Status
			}
			allRecords = append(allRecords, item)
		}
		setCachedList(cacheKey, allRecords)

		// 从全量缓存中截取当前页返回
		total := len(allRecords)
		var pageRecords []map[string]interface{}
		if offset < total {
			end := offset + pageSize
			if end > total {
				end = total
			}
			pageRecords = allRecords[offset:end]
		} else {
			pageRecords = []map[string]interface{}{}
		}
		sendSuccess(w, map[string]interface{}{"records": pageRecords, "total": total}, "获取等级列表成功")
		return
	}

	// 有筛选条件时：走数据库正常分页查询（不使用缓存）
	query := "SELECT id, addprice, sort, name, money, addkf, xgkf, status FROM lc_study_grade WHERE 1=1"
	args := []interface{}{}
	if name != "" {
		query += " AND (name LIKE ? OR addprice = ?)"
		args = append(args, "%"+name+"%", name)
	}
	if statusFilter != nil {
		query += " AND status = ?"
		args = append(args, *statusFilter)
	}
	query += " ORDER BY sort ASC, id DESC LIMIT ?, ?"
	args = append(args, offset, pageSize)

	var grades []GradeRow
	if err := db.SelectContext(ctx, &grades, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0)
	for _, g := range grades {
		item := map[string]interface{}{}
		if g.ID != nil && *g.ID != 0 {
			item["id"] = *g.ID
		}
		if g.Addprice != nil {
			item["addprice"] = FormatPrice(*g.Addprice, ctx)
		}
		if g.Sort != nil && *g.Sort != 0 {
			item["sort"] = *g.Sort
		}
		if g.Name != nil && *g.Name != "" {
			item["name"] = *g.Name
		}
		if g.Money != nil {
			item["money"] = FormatPrice(*g.Money, ctx)
		}
		if g.Addkf != nil && *g.Addkf != 0 {
			item["addkf"] = *g.Addkf
		}
		if g.Xgkf != nil && *g.Xgkf != 0 {
			item["xgkf"] = *g.Xgkf
		}
		if g.Status != nil && *g.Status != 0 {
			item["status"] = *g.Status
		}
		records = append(records, item)
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_grade WHERE 1=1"
	countArgs := []interface{}{}
	if name != "" {
		countQuery += " AND (name LIKE ? OR addprice = ?)"
		countArgs = append(countArgs, "%"+name+"%", name)
	}
	if statusFilter != nil {
		countQuery += " AND status = ?"
		countArgs = append(countArgs, *statusFilter)
	}
	if err := db.GetContext(ctx, &total, countQuery, countArgs...); err != nil {
		sendError(w, "统计失败", 500)
		return
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "获取等级列表成功")
}

func getGradeListForUsersHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	page := 1
	size := 99999
	if p := r.URL.Query().Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if s := r.URL.Query().Get("size"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			size = v
		}
	}
	offset := (page - 1) * size

	// 无过滤条件时尝试走缓存（分页走缓存逻辑）
	cacheKey := "grade_list"
	if name == "" && offset == 0 && size > 0 {
		if cached, ok := getCachedList(cacheKey); ok {
			sendSuccess(w, map[string]interface{}{"records": cached, "total": len(cached)}, "获取等级列表成功")
			return
		}
	}

	operatorUID := mustGetUID(r)

	// 用户 addprice 以字符串存储，查询后转 decimal 进行比较
	var userAddprice sql.NullString
	if err := db.GetContext(ctx, &userAddprice, "SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "用户不存在", 400)
			return
		}
		sendError(w, "查询用户等级失败", 500)
		return
	}

	// 构建查询条件：只返回等级相同或更低的等级
	query := "SELECT id, addprice, sort, name, money, addkf, xgkf, status FROM lc_study_grade WHERE status = 1"
	args := []interface{}{}

	if userAddprice.Valid && userAddprice.String != "" {
		if _, err := decimal.NewFromString(userAddprice.String); err == nil {
			query += " AND addprice >= ?"
			args = append(args, userAddprice.String)
		}
	}

	if name != "" {
		query += " AND (name LIKE ? OR addprice = ?)"
		args = append(args, "%"+name+"%", name)
	}
	query += " ORDER BY sort ASC, id DESC LIMIT ?, ?"
	args = append(args, offset, size)

	var grades []GradeRow
	if err := db.SelectContext(ctx, &grades, query, args...); err != nil {
		if strings.Contains(err.Error(), "1146") || strings.Contains(err.Error(), "doesn't exist") {
			sendSuccess(w, map[string]interface{}{"records": []interface{}{}, "total": 0}, "请求成功")
			return
		}
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0)
	for _, g := range grades {
		item := map[string]interface{}{}
		if g.ID != nil && *g.ID != 0 {
			item["id"] = *g.ID
		}
		if g.Addprice != nil {
			item["addprice"] = FormatPrice(*g.Addprice, ctx)
		}
		if g.Sort != nil && *g.Sort != 0 {
			item["sort"] = *g.Sort
		}
		if g.Name != nil && *g.Name != "" {
			item["name"] = *g.Name
		}
		if g.Money != nil {
			item["money"] = FormatPrice(*g.Money, ctx)
		}
		if g.Addkf != nil && *g.Addkf != 0 {
			item["addkf"] = *g.Addkf
		}
		if g.Xgkf != nil && *g.Xgkf != 0 {
			item["xgkf"] = *g.Xgkf
		}
		if g.Status != nil && *g.Status != 0 {
			item["status"] = *g.Status
		}
		records = append(records, item)
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_grade WHERE status = 1"
	countArgs := []interface{}{}

	if userAddprice.Valid && userAddprice.String != "" {
		if _, err := decimal.NewFromString(userAddprice.String); err == nil {
			countQuery += " AND addprice >= ?"
			countArgs = append(countArgs, userAddprice.String)
		}
	}

	if name != "" {
		countQuery += " AND (name LIKE ? OR addprice = ?)"
		countArgs = append(countArgs, "%"+name+"%", name)
	}
	if err := db.GetContext(ctx, &total, countQuery, countArgs...); err != nil {
		total = len(records)
	}

	// 无条件过滤时缓存结果
	if name == "" && offset == 0 {
		setCachedList(cacheKey, records)
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "获取等级列表成功")
}

func addGradeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req AddGradeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	// 资金字段禁止为负数
	if req.Money.IsNegative() {
		sendError(w, "金额不能为负数", 400)
		return
	}

	res, err := ExecAndInvalidateCache(ctx,
		"INSERT INTO lc_study_grade (addprice, sort, name, money, addkf, xgkf, status) VALUES (?, ?, ?, ?, ?, ?, ?)",
		[]interface{}{req.Addprice.String(), req.Sort, CleanStr(req.Name), req.Money.String(), req.Addkf, req.Xgkf, req.Status},
		cacheInvalidator("grade_list"),
	)
	if err != nil {
		sendError(w, "插入失败", 500)
		return
	}
	id, _ := res.LastInsertId()
	sendSuccess(w, map[string]interface{}{"id": id}, "新增成功")
}

func updateGradeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req UpdateGradeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	if req.Money.IsNegative() {
		sendError(w, "金额不能为负数", 400)
		return
	}

	_, err := ExecAndInvalidateCache(ctx,
		"UPDATE lc_study_grade SET addprice=?, sort=?, name=?, money=?, addkf=?, xgkf=?, status=? WHERE id=?",
		[]interface{}{req.Addprice.String(), req.Sort, CleanStr(req.Name), req.Money.String(), req.Addkf, req.Xgkf, req.Status, req.Id},
		cacheInvalidator("grade_list"),
	)
	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}
	sendSuccess(w, nil, "更新成功")
}

func deleteGradeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req DeleteGradeReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	query := "DELETE FROM lc_study_grade WHERE id IN (" + SQLPlaceholders(len(req.Ids)) + ")"
	if _, err := ExecAndInvalidateCache(ctx, query, Int64SliceToArgs(req.Ids), cacheInvalidator("grade_list")); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	sendSuccess(w, nil, "删除成功")
}
