package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tidwall/gjson"
	"golang.org/x/text/width"
)

// 每次只做一次查课，调度器将重试持久化，避免一个失败账号持续占用工作线程。
func queryMatchJobAccount(ctx context.Context, product matchJobProduct, payload matchAccountPayload) matchAccountOutcome {
	if err := ctx.Err(); err != nil {
		return matchAccountOutcome{Message: "查课已中断，等待恢复", Retryable: true}
	}
	tpl, err := GetTemplateCached(product.Class.Queryplat, "query_course")
	if err != nil || tpl == nil || tpl.Method == nil || tpl.Path == nil || tpl.Encode == nil {
		return matchAccountOutcome{Message: "查课接口配置不可用"}
	}
	source, err := GetHuoyuanByHidCached(ctx, product.Class.Queryplat)
	if err != nil || source == nil {
		return matchAccountOutcome{Message: "查课货源配置不可用"}
	}
	rawInput := payload.Account + " " + payload.Password
	if payload.School != "" && payload.School != noCourseAutoSchool {
		rawInput = payload.School + " " + rawInput
	}
	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{"pt": source.Pt, "name": source.Name, "user": source.User, "pass": source.Pass, "status": source.Status, "hid": product.Class.Queryplat},
		Order:   map[string]interface{}{},
		Input:   map[string]interface{}{"raw": rawInput, "school": payload.School, "account": payload.Account, "password": payload.Password, "noun": product.Class.Getnoun},
	}
	// 使用模板副本，避免并发修改共享缓存；单次上游请求最多 30 秒。
	queryTemplate := *tpl
	timeout := 10000
	if tpl.TimeoutMs != nil && *tpl.TimeoutMs > 0 {
		timeout = min(*tpl.TimeoutMs, 30000)
	}
	queryTemplate.TimeoutMs = &timeout
	// 上游可能在错误文本中回显密码。先收集本次诊断，按实际凭据清洗后再输出。
	diagnostics := &upstreamDiagnostics{}
	ctx = context.WithValue(ctx, upstreamDiagnosticsKey{}, diagnostics)
	defer func() {
		diagnostics.mu.Lock()
		for _, observations := range [][]upstreamObservation{diagnostics.observations, diagnostics.failures} {
			for i := range observations {
				observation := &observations[i]
				observation.Operation = matchJobSafeMessage(observation.Operation, payload.Password, source.Pass, source.User)
				observation.Message = matchJobSafeMessage(observation.Message, payload.Password, source.Pass, source.User)
				observation.Detail = matchJobSafeMessage(observation.Detail, payload.Password, source.Pass, source.User)
				observation.Code = matchJobSafeMessage(observation.Code, payload.Password, source.Pass, source.User)
			}
		}
		diagnostics.mu.Unlock()
		diagnostics.flush()
	}()
	result, err := ExecTemplate(ctx, &queryTemplate, source.URL, cb)
	if err != nil {
		var networkErr net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkErr) && networkErr.Timeout() {
			return matchAccountOutcome{Message: "查课超时", Retryable: true}
		}
		// 请求构造错误不可重试；HttpDo 的请求/读响应错误按临时网络异常处理。
		if strings.Contains(err.Error(), "params_json") || strings.Contains(err.Error(), "headers_json") || strings.Contains(err.Error(), "解析请求URL") {
			return matchAccountOutcome{Message: "查课接口参数配置无效"}
		}
		return matchAccountOutcome{Message: "查课网络异常", Retryable: true}
	}
	status, _ := result["status_code"].(int)
	if status < 200 || status >= 300 {
		return matchAccountOutcome{Message: fmt.Sprintf("查课接口 HTTP %d", status), Retryable: status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500}
	}
	raw, ok := result["raw"].(string)
	if !ok || !gjson.Valid(raw) {
		return matchAccountOutcome{Message: "查课接口响应格式异常", Retryable: true}
	}
	cfg := parseRespMapConfig(tpl.RespMapJSON)
	success, message, _ := ParseAPIResponse(raw, cfg, cb)
	if !success {
		message = matchJobSafeMessage(firstNonEmpty(message, "查课接口返回失败"), payload.Password, source.Pass, source.User)
		lower := strings.ToLower(message)
		// 只重试明确临时失败，密码、账号和业务参数错误不会额外请求三次。
		retryable := false
		for _, fragment := range []string{"超时", "繁忙", "频繁", "限流", "稍后", "timeout", "too many requests", "temporarily unavailable"} {
			if strings.Contains(lower, fragment) {
				retryable = true
				break
			}
		}
		for _, fragment := range []string{"密码错误", "密码不正确", "账号不存在", "账户不存在", "参数错误", "余额不足", "invalid password", "incorrect password"} {
			if strings.Contains(lower, fragment) {
				retryable = false
				break
			}
		}
		return matchAccountOutcome{Message: "查课失败：" + message, Retryable: retryable}
	}
	if cfg == nil || cfg.Map == nil || strings.TrimSpace(cfg.Map["data"]) == "" {
		return matchAccountOutcome{Message: "查课课程列表映射未配置"}
	}
	value := gjsonGet(raw, cfg.Map["data"])
	list, ok := value.([]interface{})
	if !ok {
		return matchAccountOutcome{Message: "查课接口未返回有效课程列表", Retryable: true}
	}
	if len(list) == 0 {
		return matchAccountOutcome{Message: "查课成功，但账号没有可选课程"}
	}
	items := make([]matchJobItem, 0, len(payload.Courses))
	for _, input := range payload.Courses {
		item := matchJobItem{Index: input.Index, School: payload.School, Account: payload.Account, InputCourse: input.Course, Status: "failed"}
		normalizedInput := normalizeMatchCourseName(input.Course)
		best := -1
		for _, rawCourse := range list {
			course, ok := rawCourse.(map[string]interface{})
			if !ok {
				continue
			}
			name, _ := course["name"].(string)
			if strings.TrimSpace(name) == "" {
				continue
			}
			// 无法存入订单的候选不参与匹配，避免超长名称的编辑距离计算。
			if utf8.RuneCountInString(name) > 255 {
				continue
			}
			similarity := calculateSimilarity(normalizedInput, normalizeMatchCourseName(name))
			if similarity <= best {
				continue
			}
			best = similarity
			item.MatchedCourse, item.Similarity = name, similarity
			item.MatchedKcid = matchJobCourseID(course["id"])
		}
		if best >= 70 {
			item.Status, item.Msg = "matched", "课程匹配成功，等待创建订单"
		} else {
			item.Msg = fmt.Sprintf("未匹配到课程（最高相似度 %d%%）", max(best, 0))
		}
		// 失败候选也会写入任务明细，长度检查必须覆盖两种结果。
		if utf8.RuneCountInString(item.MatchedKcid) > 6000 {
			item.Status, item.Msg = "failed", "上游课程字段超过订单存储限制"
			item.MatchedCourse, item.MatchedKcid = "", ""
		}
		items = append(items, item)
	}
	return matchAccountOutcome{Items: items}
}

// 只统一书写格式；保留课程编号、括号和括号内专业，展示及入库仍使用上游原名。
func normalizeMatchCourseName(name string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return -1
		}
		return unicode.ToLower(char)
	}, width.Fold.String(name))
}

func matchJobCourseID(value interface{}) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func matchJobSafeMessage(message string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[已隐藏]")
		}
	}
	runes := []rune(strings.TrimSpace(message))
	if len(runes) > 400 {
		runes = runes[:400]
	}
	return string(runes)
}
