package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// ================================
// 类目管理请求结构体（validator 驱动）
// ================================

type AddClassReq struct {
	Sort          float64 `json:"sort"`
	Name          string  `json:"name" validate:"required"`
	Getnoun       string  `json:"getnoun" validate:"required"`
	Noun          string  `json:"noun" validate:"required"`
	Price         string  `json:"price" validate:"required"`
	Queryplat     string  `json:"queryplat" validate:"required"`
	Queryplatid   string  `json:"queryplat_id" validate:"required"`
	Docking       string  `json:"docking" validate:"required"`
	Dockingid     string  `json:"docking_id" validate:"required"`
	Yunsuan       string  `json:"yunsuan" validate:"required"`
	Content       string  `json:"content" validate:"required"`
	Status        int     `json:"status" validate:"oneof=0 1"`
	Fenlei        string  `json:"fenlei" validate:"required"`
	Fenleiid      int     `json:"fenlei_id" validate:"required"`
	Remarks       string  `json:"remarks"`
	Nochake       int     `json:"nochake" validate:"oneof=0 1"`
	CanModifyPwd  int     `json:"can_modify_pwd" validate:"oneof=0 1"`
	CanViewLog    int     `json:"can_view_log" validate:"oneof=0 1"`
	CanPauseOrder int     `json:"can_pause_order" validate:"oneof=0 1"`
	SetCycle      int     `json:"set_cycle" validate:"oneof=0 1"`
	SetScore      int     `json:"set_score" validate:"oneof=0 1"`
	SetDuration   int     `json:"set_duration" validate:"oneof=0 1"`
}

type UpdateClassReq struct {
	Cid           int64   `json:"cid" validate:"required,gt=0"`
	Sort          float64 `json:"sort"`
	Name          string  `json:"name" validate:"required"`
	Getnoun       string  `json:"getnoun" validate:"required"`
	Noun          string  `json:"noun" validate:"required"`
	Price         string  `json:"price" validate:"required"`
	Queryplat     string  `json:"queryplat" validate:"required"`
	Queryplatid   string  `json:"queryplat_id" validate:"required"`
	Docking       string  `json:"docking" validate:"required"`
	Dockingid     string  `json:"docking_id" validate:"required"`
	Yunsuan       string  `json:"yunsuan" validate:"required"`
	Content       string  `json:"content" validate:"required"`
	Status        int     `json:"status" validate:"oneof=0 1"`
	Fenlei        string  `json:"fenlei" validate:"required"`
	Fenleiid      int     `json:"fenlei_id" validate:"required"`
	Remarks       string  `json:"remarks"`
	Nochake       int     `json:"nochake" validate:"oneof=0 1"`
	CanModifyPwd  int     `json:"can_modify_pwd" validate:"oneof=0 1"`
	CanViewLog    int     `json:"can_view_log" validate:"oneof=0 1"`
	CanPauseOrder int     `json:"can_pause_order" validate:"oneof=0 1"`
	SetCycle      int     `json:"set_cycle" validate:"oneof=0 1"`
	SetScore      int     `json:"set_score" validate:"oneof=0 1"`
	SetDuration   int     `json:"set_duration" validate:"oneof=0 1"`
}

type ToggleClassFieldsReq struct {
	IDs   []int64 `json:"ids" validate:"required,min=1"`
	Field string  `json:"field" validate:"required,oneof=can_modify_pwd can_view_log can_pause_order set_cycle set_score set_duration status nochake"`
	Value int     `json:"value" validate:"oneof=0 1"`
}

type DeleteClassReq struct {
	IDs []string `json:"ids" validate:"required,min=1"`
}

// ================================
// 类目列表
// ================================

func getClassListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)
	name := r.URL.Query().Get("name")
	statusStr := r.URL.Query().Get("status")
	fenlei := r.URL.Query().Get("fenlei_id")

	var status int = -1
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			status = v
		}
	}

	// 使用缓存查询（支持 cid/name模糊/status/fenlei 组合查询）
	allClasses := QueryClassesFromCache(0, name, status, fenlei, "", "")
	total := len(allClasses)

	// 按 cid 降序排序
	sort.Slice(allClasses, func(i, j int) bool {
		return allClasses[i].Cid > allClasses[j].Cid
	})

	// 分页
	var records []map[string]interface{}
	if offset >= len(allClasses) {
		records = []map[string]interface{}{}
	} else {
		end := offset + pageSize
		if end > len(allClasses) {
			end = len(allClasses)
		}
		for _, c := range allClasses[offset:end] {
			records = append(records, map[string]interface{}{
				"cid":             c.Cid,
				"sort":            c.Sort,
				"name":            c.Name,
				"getnoun":         c.Getnoun,
				"noun":            c.Noun,
				"price":           c.Price,
				"queryplat":       c.Queryplat,
				"docking":         c.Docking,
				"yunsuan":         c.Yunsuan,
				"content":         c.Content,
				"addtime":         c.Addtime,
				"status":          c.Status,
				"fenlei":          c.Fenlei,
				"remarks":         c.Remarks,
				"nochake":         c.Nochake,
				"can_modify_pwd":  c.CanModifyPwd,
				"can_view_log":    c.CanViewLog,
				"can_pause_order": c.CanPauseOrder,
				"set_cycle":       c.SetCycle,
				"set_score":       c.SetScore,
				"set_duration":    c.SetDuration,
			})
		}
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "ok")
}

// ================================
// 新增类目
// ================================

func addClassHandler(w http.ResponseWriter, r *http.Request) {
	var req AddClassReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	ctx := r.Context()
	addtime := time.Now().Format("2006-01-02 15:04:05")
	query := `INSERT INTO lc_study_class (sort, name, getnoun, noun, price, queryplat, docking,
		yunsuan, content, addtime, status, fenlei, remarks, nochake,
		can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	res, err := db.ExecContext(ctx, query,
		req.Sort, CleanStr(req.Name), CleanStr(req.Getnoun), CleanStr(req.Noun),
		CleanStr(req.Price), CleanStr(req.Queryplatid), CleanStr(req.Dockingid),
		CleanStr(req.Yunsuan), CleanStr(req.Content), addtime, req.Status,
		CleanStr(req.Fenleiid), CleanStr(req.Remarks), req.Nochake,
		req.CanModifyPwd, req.CanViewLog, req.CanPauseOrder, req.SetCycle, req.SetScore, req.SetDuration)
	if err != nil {
		sendError(w, "数据库写入失败", 500)
		return
	}
	lastId, _ := res.LastInsertId()
	InvalidateClassCache()
	sendSuccess(w, map[string]interface{}{"cid": lastId}, "新增成功")
}

// ================================
// 更新类目
// ================================

func updateClassHandler(w http.ResponseWriter, r *http.Request) {
	var req UpdateClassReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	ctx := r.Context()
	query := `UPDATE lc_study_class SET sort=?, name=?, getnoun=?, noun=?, price=?,
		queryplat=?, docking=?, yunsuan=?, content=?, status=?, fenlei=?, remarks=?, nochake=?,
		can_modify_pwd=?, can_view_log=?, can_pause_order=?, set_cycle=?, set_score=?, set_duration=?
		WHERE cid=?`
	_, err := db.ExecContext(ctx, query,
		req.Sort, CleanStr(req.Name), CleanStr(req.Getnoun), CleanStr(req.Noun),
		CleanStr(req.Price), CleanStr(req.Queryplatid), CleanStr(req.Dockingid),
		CleanStr(req.Yunsuan), CleanStr(req.Content), req.Status,
		CleanStr(req.Fenleiid), CleanStr(req.Remarks), req.Nochake,
		req.CanModifyPwd, req.CanViewLog, req.CanPauseOrder, req.SetCycle, req.SetScore, req.SetDuration, req.Cid)
	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}
	InvalidateClassCache()
	sendSuccess(w, nil, "更新成功")
}

// ================================
// 批量切换开关状态（支持所有 TINYINT 字段）
// ================================

// toggleClassAllowedFields 代码级白名单，防止 validate tag 被绕过导致 SQL 注入
var toggleClassAllowedFields = map[string]bool{
	"can_modify_pwd":  true,
	"can_view_log":    true,
	"can_pause_order": true,
	"set_cycle":       true,
	"set_score":       true,
	"set_duration":    true,
	"status":          true,
	"nochake":         true,
}

func toggleClassFieldsHandler(w http.ResponseWriter, r *http.Request) {
	var req ToggleClassFieldsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	// 代码级白名单二次校验，防止 SQL 注入
	if !toggleClassAllowedFields[req.Field] {
		sendError(w, "非法字段", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.IDs))
	placeholders = placeholders[:len(placeholders)-1]
	query := "UPDATE lc_study_class SET `" + req.Field + "` = ? WHERE cid IN (" + placeholders + ")"

	ctx := r.Context()
	args := make([]interface{}, 0, len(req.IDs)+1)
	args = append(args, req.Value)
	for _, id := range req.IDs {
		args = append(args, id)
	}

	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "更新失败", 500)
		return
	}
	InvalidateClassCache()
	sendSuccess(w, map[string]interface{}{"affected": len(req.IDs)}, "设置成功")
}

// ================================
// 删除类目
// ================================

func deleteClassHandler(w http.ResponseWriter, r *http.Request) {
	var req DeleteClassReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.IDs))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_class WHERE cid IN (" + placeholders + ")"

	ctx := r.Context()
	args := make([]interface{}, len(req.IDs))
	for i, id := range req.IDs {
		args[i] = id
	}
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	InvalidateClassCache()
	sendSuccess(w, nil, "删除成功")
}
