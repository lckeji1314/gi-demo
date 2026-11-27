package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
)

// ================================
// 菜单请求结构体定义（强类型 + Validator）
// ================================

// AddMenuRequest 新增菜单请求
type AddMenuRequest struct {
	ID         string   `json:"id"`
	ParentID   string   `json:"parentId"`
	Path       string   `json:"path" validate:"max=255"`
	Component  string   `json:"component" validate:"max=255"`
	Redirect   string   `json:"redirect" validate:"max=255"`
	Type       int      `json:"type"`
	Title      string   `json:"title" validate:"required,max=100"`
	SvgIcon    string   `json:"svgIcon" validate:"max=100"`
	Icon       string   `json:"icon" validate:"max=100"`
	KeepAlive  bool     `json:"keepAlive"`
	Hidden     bool     `json:"hidden"`
	Sort       int      `json:"sort"`
	ActiveMenu string   `json:"activeMenu" validate:"max=255"`
	Breadcrumb bool     `json:"breadcrumb"`
	Status     int      `json:"status"`
	Roles      []string `json:"roles"`
	Permission string   `json:"permission" validate:"max=100"`
	ShowInTabs bool     `json:"showInTabs"`
	Affix      bool     `json:"affix"`
	AlwaysShow bool     `json:"alwaysShow"`
}

// UpdateMenuRequest 更新菜单请求
type UpdateMenuRequest struct {
	ID         string   `json:"id" validate:"required"`
	ParentID   string   `json:"parentId"`
	Path       string   `json:"path" validate:"max=255"`
	Component  string   `json:"component" validate:"max=255"`
	Redirect   string   `json:"redirect" validate:"max=255"`
	Type       int      `json:"type"`
	Title      string   `json:"title" validate:"required,max=100"`
	SvgIcon    string   `json:"svgIcon" validate:"max=100"`
	Icon       string   `json:"icon" validate:"max=100"`
	KeepAlive  bool     `json:"keepAlive"`
	Hidden     bool     `json:"hidden"`
	Sort       int      `json:"sort"`
	ActiveMenu string   `json:"activeMenu" validate:"max=255"`
	Breadcrumb bool     `json:"breadcrumb"`
	Status     int      `json:"status"`
	Roles      []string `json:"roles"`
	Permission string   `json:"permission" validate:"max=100"`
	ShowInTabs bool     `json:"showInTabs"`
	Affix      bool     `json:"affix"`
	AlwaysShow bool     `json:"alwaysShow"`
}

// DeleteMenuRequest 删除菜单请求
type DeleteMenuRequest struct {
	IDs []string `json:"ids" validate:"required,min=1"`
}

// ================================
// 菜单处理器
// ================================

// getMenuListHandler 获取菜单列表
func getMenuListHandler(w http.ResponseWriter, r *http.Request) {
	// 支持可选的 name/status/page/size 过滤（简单实现：在内存中过滤）
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	statusStr := strings.TrimSpace(r.URL.Query().Get("status"))
	var statusFilter *int
	if statusStr != "" {
		// try numeric parse first
		if v, err := strconv.Atoi(statusStr); err == nil {
			statusFilter = &v
		} else {
			// support common textual values (Chinese/English/boolean)
			l := strings.ToLower(statusStr)
			switch l {
			case "1", "true", "启用", "enabled", "enable", "on":
				v := 1
				statusFilter = &v
			case "0", "false", "禁用", "disabled", "disable", "off":
				v := 0
				statusFilter = &v
			default:
				// unknown text — leave filter nil (treat as "all")
				statusFilter = nil
			}
		}
	}

	// load all menus as tree roots
	rootsPtr, err := getMenusCached()
	if err != nil {
		sendError(w, "加载菜单失败", 500)
		return
	}

	// filter the tree (keep node if it matches or any child matches)
	var filterTree func(items []*MenuItem) []*MenuItem
	filterTree = func(items []*MenuItem) []*MenuItem {
		out := make([]*MenuItem, 0, len(items))
		for _, it := range items {
			// recursively filter children
			var filteredChildren []*MenuItem
			if len(it.Children) > 0 {
				filteredChildren = filterTree(it.Children)
			}

			// check match for current node
			match := true
			if name != "" && !strings.Contains(strings.ToLower(it.Title), strings.ToLower(name)) {
				match = false
			}
			if statusFilter != nil && it.Status != *statusFilter {
				match = false
			}

			// When statusFilter is provided, only include nodes that themselves match the status.
			// This avoids promoting a parent node into the result set merely because one of its
			// children matches a different status.
			if statusFilter != nil {
				if match {
					cp := *it
					cp.Children = filteredChildren
					out = append(out, &cp)
				}
			} else {
				// original behavior: include node if it matches or any child matches
				if match || len(filteredChildren) > 0 {
					cp := *it
					cp.Children = filteredChildren
					out = append(out, &cp)
				}
			}
		}
		return out
	}

	filteredRootsPtr := filterTree(rootsPtr)
	total := len(filteredRootsPtr)

	// pagination on top-level roots (if requested)
	page := 1
	pageSize := 20
	if p := r.URL.Query().Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if s := r.URL.Query().Get("pageSize"); s != "" {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			pageSize = v
		}
	}
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	records := filteredRootsPtr[start:end]

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "获取菜单列表成功")
}

// addMenuHandler 新增菜单
func addMenuHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req AddMenuRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	// generate id if empty
	if req.ID == "" {
		req.ID = GenerateOrderID()
	}

	// 强制 roles 为空数组而非 nil
	if req.Roles == nil {
		req.Roles = []string{}
	}

	txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_menu
			(id, parent_id, path, component, redirect, type, title, svg_icon, icon, keep_alive, hidden, `+"`sort`"+`, active_menu, breadcrumb, status, permission, show_in_tabs, affix, always_show)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			req.ID,
			req.ParentID,
			CleanStr(req.Path),
			CleanStr(req.Component),
			CleanStr(req.Redirect),
			req.Type,
			CleanStr(req.Title),
			CleanStr(req.SvgIcon),
			CleanStr(req.Icon),
			boolToInt(req.KeepAlive),
			boolToInt(req.Hidden),
			req.Sort,
			CleanStr(req.ActiveMenu),
			boolToInt(req.Breadcrumb),
			req.Status,
			CleanStr(req.Permission),
			boolToInt(req.ShowInTabs),
			boolToInt(req.Affix),
			boolToInt(req.AlwaysShow),
		)
		if err != nil {
			return fmt.Errorf("新增菜单失败")
		}

		if len(req.Roles) > 0 {
			stmt, err := tx.PrepareContext(ctx, "INSERT INTO lc_study_menu_role (menu_id, `role`) VALUES (?, ?)")
			if err != nil {
				return fmt.Errorf("准备写入角色映射失败")
			}
			defer stmt.Close()
			for _, role := range req.Roles {
				if _, err := stmt.ExecContext(ctx, req.ID, role); err != nil {
					return fmt.Errorf("写入角色映射失败")
				}
			}
		}

		return nil
	})
	if txErr != nil {
		sendError(w, txErr.Error(), 500)
		return
	}

	sendSuccess(w, req, "新增成功")
	invalidateMenuCache()
}

// boolToInt 布尔转整型（用于数据库 tinyint 字段）
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// updateMenuHandler 更新菜单
func updateMenuHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req UpdateMenuRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	// 强制 roles 为空数组而非 nil
	if req.Roles == nil {
		req.Roles = []string{}
	}

	txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE lc_study_menu SET
			parent_id = ?, path = ?, component = ?, redirect = ?, type = ?, title = ?, svg_icon = ?, icon = ?, keep_alive = ?, hidden = ?, `+"`sort` = ?"+`, active_menu = ?, breadcrumb = ?, status = ?, permission = ?, show_in_tabs = ?, affix = ?, always_show = ?
			WHERE id = ?`,
			req.ParentID,
			CleanStr(req.Path),
			CleanStr(req.Component),
			CleanStr(req.Redirect),
			req.Type,
			CleanStr(req.Title),
			CleanStr(req.SvgIcon),
			CleanStr(req.Icon),
			boolToInt(req.KeepAlive),
			boolToInt(req.Hidden),
			req.Sort,
			CleanStr(req.ActiveMenu),
			boolToInt(req.Breadcrumb),
			req.Status,
			CleanStr(req.Permission),
			boolToInt(req.ShowInTabs),
			boolToInt(req.Affix),
			boolToInt(req.AlwaysShow),
			req.ID,
		)
		if err != nil {
			return fmt.Errorf("更新菜单失败")
		}

		// 同步角色映射
		if _, err := tx.ExecContext(ctx, "DELETE FROM lc_study_menu_role WHERE menu_id = ?", req.ID); err != nil {
			return fmt.Errorf("删除旧角色映射失败")
		}
		if len(req.Roles) > 0 {
			stmt, err := tx.PrepareContext(ctx, "INSERT INTO lc_study_menu_role (menu_id, `role`) VALUES (?, ?)")
			if err != nil {
				return fmt.Errorf("准备写入角色映射失败")
			}
			defer stmt.Close()
			for _, role := range req.Roles {
				if _, err := stmt.ExecContext(ctx, req.ID, role); err != nil {
					return fmt.Errorf("写入角色映射失败")
				}
			}
		}

		return nil
	})
	if txErr != nil {
		sendError(w, txErr.Error(), 500)
		return
	}

	sendSuccess(w, req, "更新成功")
	invalidateMenuCache()
}

// deleteMenuHandler 删除菜单（Validator）
func deleteMenuHandler(w http.ResponseWriter, r *http.Request) {
	var req DeleteMenuRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	query := "DELETE FROM lc_study_menu WHERE id IN (" + SQLPlaceholders(len(req.IDs)) + ")"
	if _, err := ExecAndInvalidateCache(r.Context(), query, StringSliceToArgs(req.IDs), invalidateMenuCache); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	sendSuccess(w, nil, "删除成功")
}
