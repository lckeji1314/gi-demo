package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
)

// ================================
// 分类管理请求结构体（带 validator 校验）
// ================================

type AddCategoryReq struct {
	Name          string `json:"name" validate:"required,max=100"`
	Sort          int    `json:"sort"`
	Status        int    `json:"status" validate:"oneof=0 1"`
	CanModifyPwd  int    `json:"can_modify_pwd" validate:"oneof=0 1"`
	CanViewLog    int    `json:"can_view_log" validate:"oneof=0 1"`
	CanPauseOrder int    `json:"can_pause_order" validate:"oneof=0 1"`
	SetCycle      int    `json:"set_cycle" validate:"oneof=0 1"`
	SetScore      int    `json:"set_score" validate:"oneof=0 1"`
	SetDuration   int    `json:"set_duration" validate:"oneof=0 1"`
}

type UpdateCategoryReq struct {
	ID            int    `json:"id" validate:"required,gt=0"`
	Name          string `json:"name" validate:"required,max=100"`
	Sort          int    `json:"sort"`
	Status        int    `json:"status" validate:"oneof=0 1"`
	CanModifyPwd  int    `json:"can_modify_pwd" validate:"oneof=0 1"`
	CanViewLog    int    `json:"can_view_log" validate:"oneof=0 1"`
	CanPauseOrder int    `json:"can_pause_order" validate:"oneof=0 1"`
	SetCycle      int    `json:"set_cycle" validate:"oneof=0 1"`
	SetScore      int    `json:"set_score" validate:"oneof=0 1"`
	SetDuration   int    `json:"set_duration" validate:"oneof=0 1"`
}

type DeleteCategoryReq struct {
	IDs []int `json:"ids" validate:"required,min=1"`
}

// ensureCategoryConfigSchema 为 lc_study_category 补齐分类级功能开关字段，
// 商品同步自动上新/更新时会按分类继承这些开关到 lc_study_class 对应商品。
func ensureCategoryConfigSchema(ctx context.Context) error {
	columns := []struct {
		name       string
		definition string
	}{
		{name: "can_modify_pwd", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持改密'"},
		{name: "can_view_log", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持查看日志'"},
		{name: "can_pause_order", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持暂停'"},
		{name: "set_cycle", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持设置周期'"},
		{name: "set_score", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持设置分数'"},
		{name: "set_duration", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '分类级-是否支持设置时长'"},
	}
	for _, column := range columns {
		var count int
		if err := db.GetContext(ctx, &count, `
			SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'lc_study_category' AND COLUMN_NAME = ?
		`, column.name); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := db.ExecContext(ctx, "ALTER TABLE lc_study_category ADD COLUMN "+column.name+" "+column.definition); err != nil {
			return fmt.Errorf("add category config column %s: %w", column.name, err)
		}
	}
	return nil
}

// catFlag 将可空的 TINYINT 分类开关列转成 0/1，NULL 视为 0（旧数据兼容）。
func catFlag(v *int64) int {
	if v == nil {
		return 0
	}
	return int(*v)
}

// ================================
// 分类管理处理器
// ================================

func getCategoryListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)
	name := r.URL.Query().Get("name")
	statusStr := r.URL.Query().Get("status")
	statusInt := -1
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			statusInt = v
		}
	}

	cacheKey := "category_list"
	hasFilter := name != "" || statusStr != ""

	// 无筛选时：优先从全量缓存中截取分页数据
	if !hasFilter {
		if cached, ok := getCachedList(cacheKey); ok {
			total := len(cached)
			// 从全量缓存中截取当前页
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
			sendSuccess(w, map[string]interface{}{"records": pageRecords, "total": total}, "ok")
			return
		}

		// 缓存未命中：全量查询数据库（不走 LIMIT，存全量再截取）
		type CategoryRow struct {
			ID            *int64  `db:"id"`
			Sort          *int64  `db:"sort"`
			Name          *string `db:"name"`
			Status        *int64  `db:"status"`
			CanModifyPwd  *int64  `db:"can_modify_pwd"`
			CanViewLog    *int64  `db:"can_view_log"`
			CanPauseOrder *int64  `db:"can_pause_order"`
			SetCycle      *int64  `db:"set_cycle"`
			SetScore      *int64  `db:"set_score"`
			SetDuration   *int64  `db:"set_duration"`
		}

		var categoryRows []CategoryRow
		if err := db.SelectContext(r.Context(), &categoryRows, `
			SELECT id, sort, name, status, can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration
			FROM lc_study_category ORDER BY id DESC`); err != nil {
			sendError(w, "操作失败，请稍后重试", 500)
			return
		}

		// 构建全量 records 并写入缓存
		allRecords := make([]map[string]interface{}, 0, len(categoryRows))
		for _, c := range categoryRows {
			item := map[string]interface{}{}
			if c.ID != nil {
				item["id"] = *c.ID
			}
			if c.Sort != nil {
				item["sort"] = int(*c.Sort)
			}
			if c.Name != nil {
				item["name"] = *c.Name
			} else {
				item["name"] = ""
			}
			if c.Status != nil {
				item["status"] = int(*c.Status)
			}
			item["can_modify_pwd"] = catFlag(c.CanModifyPwd)
			item["can_view_log"] = catFlag(c.CanViewLog)
			item["can_pause_order"] = catFlag(c.CanPauseOrder)
			item["set_cycle"] = catFlag(c.SetCycle)
			item["set_score"] = catFlag(c.SetScore)
			item["set_duration"] = catFlag(c.SetDuration)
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
		sendSuccess(w, map[string]interface{}{"records": pageRecords, "total": total}, "ok")
		return
	}

	// 有筛选条件时：走数据库正常分页查询（不使用缓存）
	whereSQL, args := "WHERE 1=1", []interface{}{}
	if name != "" {
		whereSQL += " AND name LIKE ?"
		args = append(args, "%"+name+"%")
	}
	if statusStr != "" {
		whereSQL += " AND status = ?"
		args = append(args, statusInt)
	}

	type CategoryRowDB struct {
		ID            *int64  `db:"id"`
		Sort          *int64  `db:"sort"`
		Name          *string `db:"name"`
		Status        *int64  `db:"status"`
		CanModifyPwd  *int64  `db:"can_modify_pwd"`
		CanViewLog    *int64  `db:"can_view_log"`
		CanPauseOrder *int64  `db:"can_pause_order"`
		SetCycle      *int64  `db:"set_cycle"`
		SetScore      *int64  `db:"set_score"`
		SetDuration   *int64  `db:"set_duration"`
	}

	var categoryRows []CategoryRowDB
	args = append(args, pageSize, offset)
	if err := db.SelectContext(r.Context(), &categoryRows, `
		SELECT id, sort, name, status, can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration
		FROM lc_study_category `+whereSQL+` ORDER BY id DESC LIMIT ? OFFSET ?`, args...); err != nil {
		sendError(w, "操作失败，请稍后重试", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(categoryRows))
	for _, c := range categoryRows {
		item := map[string]interface{}{}
		if c.ID != nil {
			item["id"] = *c.ID
		}
		if c.Sort != nil {
			item["sort"] = int(*c.Sort)
		}
		if c.Name != nil {
			item["name"] = *c.Name
		} else {
			item["name"] = ""
		}
		if c.Status != nil {
			item["status"] = int(*c.Status)
		}
		item["can_modify_pwd"] = catFlag(c.CanModifyPwd)
		item["can_view_log"] = catFlag(c.CanViewLog)
		item["can_pause_order"] = catFlag(c.CanPauseOrder)
		item["set_cycle"] = catFlag(c.SetCycle)
		item["set_score"] = catFlag(c.SetScore)
		item["set_duration"] = catFlag(c.SetDuration)
		records = append(records, item)
	}

	// COUNT(*) 复用 whereSQL，截掉 LIMIT/OFFSET 参数
	countArgs := args[:len(args)-2]
	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_category " + whereSQL
	if err := db.GetContext(r.Context(), &total, countQuery, countArgs...); err != nil {
		total = len(records)
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "ok")
}

func addCategoryHandler(w http.ResponseWriter, r *http.Request) {
	var req AddCategoryReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	result, err := ExecAndInvalidateCache(r.Context(),
		`INSERT INTO lc_study_category
			(sort, name, status, can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]interface{}{req.Sort, CleanStr(req.Name), req.Status,
			req.CanModifyPwd, req.CanViewLog, req.CanPauseOrder, req.SetCycle, req.SetScore, req.SetDuration},
		cacheInvalidator("category_list"),
	)
	if err != nil {
		sendError(w, "操作失败，请稍后重试", 500)
		return
	}
	id, _ := result.LastInsertId()
	sendSuccess(w, map[string]interface{}{"id": id}, "添加成功")
}

func updateCategoryHandler(w http.ResponseWriter, r *http.Request) {
	var req UpdateCategoryReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	_, err := ExecAndInvalidateCache(r.Context(),
		`UPDATE lc_study_category
			SET sort = ?, name = ?, status = ?, can_modify_pwd = ?, can_view_log = ?, can_pause_order = ?, set_cycle = ?, set_score = ?, set_duration = ?
			WHERE id = ?`,
		[]interface{}{req.Sort, CleanStr(req.Name), req.Status,
			req.CanModifyPwd, req.CanViewLog, req.CanPauseOrder, req.SetCycle, req.SetScore, req.SetDuration, req.ID},
		cacheInvalidator("category_list"),
	)
	if err != nil {
		sendError(w, "操作失败，请稍后重试", 500)
		return
	}
	sendSuccess(w, nil, "更新成功")
}

func deleteCategoryHandler(w http.ResponseWriter, r *http.Request) {
	var req DeleteCategoryReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	query := "DELETE FROM lc_study_category WHERE id IN (" + SQLPlaceholders(len(req.IDs)) + ")"
	_, err := ExecAndInvalidateCache(r.Context(), query, IntSliceToArgs(req.IDs), cacheInvalidator("category_list"))
	if err != nil {
		sendError(w, "操作失败，请稍后重试", 500)
		return
	}
	sendSuccess(w, nil, "删除成功")
}
