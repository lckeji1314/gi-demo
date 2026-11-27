package main

import (
	json "github.com/json-iterator/go"
	"sort"
	"strings"
)

// parseList 解析角色/权限字符串（支持 JSON array 或 逗号分隔）
func parseList(s string) []string {
	if s == "" {
		return nil
	}
	// 尝试 JSON 数组
	var arr []string
	if err := json.Unmarshal([]byte(s), &arr); err == nil {
		return arr
	}
	// 逗号分隔
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			result = append(result, t)
		}
	}
	return result
}

// hasRole 精确判断角色字符串中是否包含指定角色（支持 JSON 数组和逗号分隔格式）
// 使用精确匹配，避免 strings.Contains 导致的子串误匹配（如 "role_admin_readonly" 匹配 "role_admin"）
func hasRole(rolesStr, targetRole string) bool {
	for _, r := range parseList(rolesStr) {
		if r == targetRole {
			return true
		}
	}
	return false
}

// loadMenusFromDB 从数据库加载菜单数据并构建树结构（使用 sqlx 结构体映射）
func loadMenusFromDB() ([]*MenuItem, error) {
	return LoadMenuTreeFromDB()
}

// LoadMenuTreeFromDB 从数据库加载菜单数据并构建树结构（公共版本，供 cache_warmer 等模块使用）
func LoadMenuTreeFromDB() ([]*MenuItem, error) {
	type MenuDBRow struct {
		ID         string  `db:"id"`
		ParentID   *string `db:"parent_id"`
		Path       *string `db:"path"`
		Component  *string `db:"component"`
		Redirect   *string `db:"redirect"`
		Type       *int64  `db:"type"`
		Title      *string `db:"title"`
		SvgIcon    *string `db:"svg_icon"`
		Icon       *string `db:"icon"`
		KeepAlive  *int64  `db:"keep_alive"`
		Hidden     *int64  `db:"hidden"`
		Sort       *int64  `db:"sort"`
		ActiveMenu *string `db:"active_menu"`
		Breadcrumb *int64  `db:"breadcrumb"`
		Status     *int64  `db:"status"`
		Permission *string `db:"permission"`
		ShowInTabs *int64  `db:"show_in_tabs"`
		Affix      *int64  `db:"affix"`
		AlwaysShow *int64  `db:"always_show"`
		Roles      *string `db:"roles"`
	}

	var rows []MenuDBRow
	err := db.Select(&rows, `
		SELECT
			m.id, m.parent_id, m.path, m.component, m.redirect, m.type, m.title, m.svg_icon, m.icon,
			m.keep_alive, m.hidden, m.sort, m.active_menu, m.breadcrumb, m.status, m.permission,
			m.show_in_tabs, m.affix, m.always_show,
			r.roles
		FROM lc_study_menu m
		LEFT JOIN (
			SELECT menu_id, GROUP_CONCAT(DISTINCT TRIM(role)) AS roles
			FROM lc_study_menu_role
			GROUP BY menu_id
		) r ON r.menu_id = m.id
		ORDER BY ISNULL(m.parent_id) DESC, m.parent_id ASC, m.sort ASC, m.id ASC`)
	if err != nil {
		return nil, err
	}

	items := make(map[string]*MenuItem)
	order := make([]string, 0, 128)

	for _, row := range rows {
		mi := &MenuItem{ID: row.ID, Children: []*MenuItem{}}

		if row.ParentID != nil {
			mi.ParentID = *row.ParentID
		}
		if row.Path != nil {
			mi.Path = *row.Path
		}
		if row.Component != nil {
			mi.Component = *row.Component
		}
		if row.Redirect != nil {
			mi.Redirect = *row.Redirect
		}
		if row.Type != nil {
			mi.Type = int(*row.Type)
		}
		if row.Title != nil {
			mi.Title = *row.Title
		}
		if row.SvgIcon != nil {
			mi.SvgIcon = *row.SvgIcon
		}
		if row.Icon != nil {
			mi.Icon = *row.Icon
		}
		if row.KeepAlive != nil && *row.KeepAlive != 0 {
			mi.KeepAlive = true
		}
		if row.Hidden != nil && *row.Hidden != 0 {
			mi.Hidden = true
		}
		if row.Sort != nil {
			mi.Sort = int(*row.Sort)
		}
		if row.ActiveMenu != nil {
			mi.ActiveMenu = *row.ActiveMenu
		}
		if row.Breadcrumb != nil && *row.Breadcrumb != 0 {
			mi.Breadcrumb = true
		}
		if row.Status != nil {
			mi.Status = int(*row.Status)
		}
		if row.Permission != nil {
			mi.Permission = *row.Permission
		}
		if row.ShowInTabs != nil && *row.ShowInTabs != 0 {
			mi.ShowInTabs = true
		}
		if row.Affix != nil && *row.Affix != 0 {
			mi.Affix = true
		}
		if row.AlwaysShow != nil && *row.AlwaysShow != 0 {
			mi.AlwaysShow = true
		}

		// 使用公共函数解析 roles（含去重）
		if row.Roles != nil && *row.Roles != "" {
			mi.Roles = parseCommaList(*row.Roles)
		} else {
			mi.Roles = []string{}
		}

		items[mi.ID] = mi
		order = append(order, mi.ID)
	}

	roots := make([]*MenuItem, 0)
	for _, id := range order {
		node := items[id]
		if node.ParentID == "" {
			roots = append(roots, node)
		} else {
			if parent, ok := items[node.ParentID]; ok {
				parent.Children = append(parent.Children, node)
			} else {
				roots = append(roots, node)
			}
		}
	}

	sort.Slice(roots, func(i, j int) bool {
		if roots[i].Sort != roots[j].Sort {
			return roots[i].Sort < roots[j].Sort
		}
		return roots[i].ID < roots[j].ID
	})

	return roots, nil
}

// parseCommaList 解析逗号分隔字符串并进行去重和 trim
func parseCommaList(s string) []string {
	parts := strings.Split(s, ",")
	seen := make(map[string]bool)
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" && !seen[t] {
			seen[t] = true
			result = append(result, t)
		}
	}
	return result
}

// deepCopyMenus 深拷贝菜单树（只拷贝结构，不拷贝所有字段以提高性能）
func deepCopyMenus(items []*MenuItem) []*MenuItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]*MenuItem, len(items))
	for i, item := range items {
		cp := &MenuItem{
			ID:         item.ID,
			ParentID:   item.ParentID,
			Path:       item.Path,
			Component:  item.Component,
			Redirect:   item.Redirect,
			Type:       item.Type,
			Title:      item.Title,
			SvgIcon:    item.SvgIcon,
			Icon:       item.Icon,
			KeepAlive:  item.KeepAlive,
			Hidden:     item.Hidden,
			Sort:       item.Sort,
			ActiveMenu: item.ActiveMenu,
			Breadcrumb: item.Breadcrumb,
			Status:     item.Status,
			Permission: item.Permission,
			ShowInTabs: item.ShowInTabs,
			Affix:      item.Affix,
			AlwaysShow: item.AlwaysShow,
			Roles:      make([]string, len(item.Roles)), // 浅拷贝 roles
		}
		copy(cp.Roles, item.Roles)
		if len(item.Children) > 0 {
			cp.Children = deepCopyMenus(item.Children)
		} else {
			cp.Children = []*MenuItem{}
		}
		out[i] = cp
	}
	return out
}

// sortMenuChildrenPtr 递归排序菜单的子项（指针版本）
func sortMenuChildrenPtr(menu *MenuItem) {
	if len(menu.Children) == 0 {
		return
	}
	// 按照sort字段排序子菜单，如果sort相同则按ID排序
	sort.Slice(menu.Children, func(i, j int) bool {
		if menu.Children[i].Sort != menu.Children[j].Sort {
			return menu.Children[i].Sort < menu.Children[j].Sort
		}
		return menu.Children[i].ID < menu.Children[j].ID
	})
	// 递归排序所有子菜单
	for _, child := range menu.Children {
		sortMenuChildrenPtr(child)
	}
}

// filterMenuByRoles 根据用户角色过滤菜单数据（wrapper 函数）
func filterMenuByRoles(menuItems []*MenuItem, userRoles, userPerms []string) []*MenuItem {
	roleSet := toSet(userRoles)
	permSet := toSet(userPerms)
	return filterMenuByRolesWithSet(menuItems, roleSet, permSet)
}

// toSet 将字符串数组转换为集合，用于加速查找
func toSet(arr []string) map[string]struct{} {
	m := make(map[string]struct{}, len(arr))
	for _, s := range arr {
		s = strings.TrimSpace(s)
		if s != "" {
			m[s] = struct{}{}
		}
	}
	return m
}

// filterMenuByRolesWithSet 根据用户角色过滤菜单数据（内部使用set版本，避免递归重复创建set）
func filterMenuByRolesWithSet(menuItems []*MenuItem, roleSet, permSet map[string]struct{}) []*MenuItem {
	filtered := make([]*MenuItem, 0, len(menuItems))

	for _, item := range menuItems {
		// 先递归过滤子菜单
		filteredChildren := filterMenuByRolesWithSet(item.Children, roleSet, permSet)

		// 检查角色匹配：为空表示不可见（必须显式分配角色）
		roleMatch := false
		if len(item.Roles) > 0 {
			for _, ir := range item.Roles {
				if _, ok := roleSet[ir]; ok {
					roleMatch = true
					break
				}
			}
		}

		// 检查权限匹配：permission 为空视为通过
		permMatch := true
		if item.Permission != "" {
			_, permMatch = permSet[item.Permission]
		}

		// 如果当前节点匹配（角色+权限）或有任何子节点匹配，则保留当前节点
		if (roleMatch && permMatch) || len(filteredChildren) > 0 {
			cp := *item

			// 拷贝 roles slice，避免未来有人改 cp.Roles 影响原数据
			if item.Roles != nil {
				cp.Roles = append([]string(nil), item.Roles...)
			}

			if len(filteredChildren) > 0 {
				cp.Children = filteredChildren
			} else {
				cp.Children = []*MenuItem{}
			}

			filtered = append(filtered, &cp)
		}
	}

	return filtered
}
