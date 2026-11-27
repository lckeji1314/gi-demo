package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	json "github.com/json-iterator/go"
)

// 提交仅保存任务；后台查课和扣费不依赖本次 HTTP 连接。
func postMatchOrderHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "请先登录", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	var req matchJobRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "下单数据无效或超过大小限制", http.StatusBadRequest)
		return
	}
	groups, hash, err := prepareMatchJobRequest(&req)
	if err != nil {
		sendError(w, err.Error(), http.StatusBadRequest)
		return
	}
	previous, err := findMatchJobRequest(r.Context(), uid, req.RequestID)
	if err == nil {
		if previous.PayloadHash != hash {
			sendError(w, errMatchJobRequestConflict.Error(), http.StatusConflict)
			return
		}
		sendSuccess(w, previous, "已找到原匹配任务")
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		sendError(w, "任务读取失败，请使用原请求标识重试", http.StatusInternalServerError)
		return
	}
	classInfo, ok := GetClassByCid(req.CID)
	if !ok || classInfo.Status != 1 || classInfo.Queryplat == "" {
		sendError(w, "商品不存在、已下架或未配置查课接口", http.StatusBadRequest)
		return
	}
	unitPrice, err := GetFinalProductPrice(r.Context(), uid, req.CID)
	if err != nil || !unitPrice.IsPositive() {
		sendError(w, "商品价格获取失败", http.StatusBadRequest)
		return
	}
	if !matchJobPriceValid(unitPrice) {
		sendError(w, "商品价格超过订单支持的金额范围或四位小数精度", http.StatusBadRequest)
		return
	}
	for i := range groups {
		raw, marshalErr := json.Marshal(groups[i].Payload)
		if marshalErr != nil {
			sendError(w, "账号资料处理失败", http.StatusInternalServerError)
			return
		}
		groups[i].EncryptedPayload, err = huoyuanEncrypt(string(raw))
		if err != nil {
			sendError(w, "账号资料加密失败", http.StatusInternalServerError)
			return
		}
	}
	job, err := createMatchJob(r.Context(), uid, req, matchJobProduct{Class: *classInfo, UnitPrice: unitPrice}, groups, hash)
	if err != nil {
		writeMatchJobError(w, err, "任务保存失败，请使用原请求标识重试")
		return
	}
	sendSuccess(w, job, "匹配任务已提交，可关闭页面，后台会继续处理")
}

func prepareMatchJobRequest(req *matchJobRequest) ([]matchJobGroup, string, error) {
	if req.CID <= 0 {
		return nil, "", fmt.Errorf("请选择商品")
	}
	if len(req.Inputs) == 0 || len(req.Inputs) > matchJobMaxRows {
		return nil, "", fmt.Errorf("每次提交需包含 1 至 %d 条订单", matchJobMaxRows)
	}
	req.RequestID = strings.TrimSpace(req.RequestID)
	if req.RequestID == "" {
		// 兼容旧调用方；客户端需携带稳定的 requestId 才能安全重试提交。
		req.RequestID = uuid.NewString()
	}
	if len(req.RequestID) > 96 {
		return nil, "", fmt.Errorf("请求标识过长")
	}
	for _, char := range req.RequestID {
		if char < 33 || char > 126 {
			return nil, "", fmt.Errorf("请求标识需使用可见 ASCII 字符")
		}
	}
	groups := make([]matchJobGroup, 0)
	indexes := make(map[string]int)
	for i := range req.Inputs {
		inp := &req.Inputs[i]
		inp.School, inp.Account = CleanStr(inp.School), CleanStr(inp.Account)
		inp.Password, inp.Course = CleanStr(inp.Password), CleanStr(inp.Course)
		if inp.School == "" {
			inp.School = noCourseAutoSchool
		}
		if inp.Account == "" || inp.Password == "" || inp.Course == "" {
			return nil, "", fmt.Errorf("第 %d 行缺少账号、密码或课程", i+1)
		}
		for _, value := range []string{inp.School, inp.Account, inp.Password, inp.Course} {
			if utf8.RuneCountInString(value) > 255 {
				return nil, "", fmt.Errorf("第 %d 行字段超过 255 个字符", i+1)
			}
		}
		keyBytes, _ := json.Marshal([]string{inp.School, inp.Account, inp.Password})
		key := matchJobDigest(keyBytes)
		groupIndex, exists := indexes[key]
		if !exists {
			groupIndex = len(groups)
			indexes[key] = groupIndex
			groups = append(groups, matchJobGroup{Key: key, Payload: matchAccountPayload{School: inp.School, Account: inp.Account, Password: inp.Password}})
		}
		groups[groupIndex].Payload.Courses = append(groups[groupIndex].Payload.Courses, matchAccountCourse{Index: i, Course: inp.Course})
	}
	raw, _ := json.Marshal(struct {
		CID    int64           `json:"cid"`
		Inputs []matchJobInput `json:"inputs"`
	}{req.CID, req.Inputs})
	return groups, matchJobDigest(raw), nil
}

func matchJobDigest(raw []byte) string {
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func getMatchJobListHandler(w http.ResponseWriter, r *http.Request) {
	jobs, err := listMatchJobs(r.Context(), mustGetUID(r))
	if err != nil {
		writeMatchJobError(w, err, "任务列表读取失败")
		return
	}
	if jobs == nil {
		jobs = []matchJobRow{}
	}
	sendSuccess(w, jobs, "查询成功")
}

func getMatchJobHandler(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != "" && status != "failed" {
		sendError(w, "任务明细状态仅支持 failed，省略时查询全部", http.StatusBadRequest)
		return
	}
	uid, id := mustGetUID(r), chi.URLParam(r, "jobId")
	job, err := getMatchJob(r.Context(), uid, id)
	if err != nil {
		writeMatchJobError(w, err, "任务读取失败")
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}
	if page > matchJobMaxRows {
		page = matchJobMaxRows
	}
	items, total, err := getMatchJobItems(r.Context(), uid, id, page, pageSize, status)
	if err != nil {
		writeMatchJobError(w, err, "任务明细读取失败")
		return
	}
	if items == nil {
		items = []matchJobItem{}
	}
	sendSuccess(w, map[string]interface{}{"job": job, "results": items, "total": total, "page": page, "pageSize": pageSize}, "查询成功")
}

func retryMatchJobHandler(w http.ResponseWriter, r *http.Request) {
	uid, id := mustGetUID(r), chi.URLParam(r, "jobId")
	if err := retryMatchJob(r.Context(), uid, id); err != nil {
		writeMatchJobError(w, err, "任务恢复失败")
		return
	}
	job, err := getMatchJob(r.Context(), uid, id)
	if err != nil {
		writeMatchJobError(w, err, "任务已恢复，请刷新查看")
		return
	}
	sendSuccess(w, job, "待处理明细已重新加入队列，成功订单不会重复下单")
}

func writeMatchJobError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		sendError(w, "任务不存在或无权访问", http.StatusNotFound)
	case errors.Is(err, errMatchJobRequestConflict), errors.Is(err, errMatchJobNotRetryable):
		sendError(w, err.Error(), http.StatusConflict)
	default:
		sendError(w, fallback, http.StatusInternalServerError)
	}
}
