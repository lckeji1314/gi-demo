package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// youyouStatusPathByService 各 service_type 对应的上游状态查询端点（论文管理列表覆盖的三类）。
var youyouStatusPathByService = map[string]string{
	"paper":            "/api/paper/status/",
	"rewrite_document": "/api/rewrite/status/",
	"polish_document":  "/api/polish/status/",
}

// syncYouyouPaperStatuses 对列表中未完成（pending/processing/queued）的订单，
// 逐个查一次上游状态并写回本地 lc_study_yy_order（对齐源台 get_task_status 每次都 UPDATE 的行为）。
// 这样无论用户停在哪个页面、轮询多久，本地状态都会随列表刷新被同步，不依赖下单页的前端轮询。
// 单次最多同步 maxSync 个，避免上游慢时拖垮列表接口。
func syncYouyouPaperStatuses(ctx context.Context, rows []youyouListRow) {
	const maxSync = 20
	synced := 0
	for i := range rows {
		if synced >= maxSync {
			break
		}
		st := strings.ToLower(strings.TrimSpace(rows[i].Status))
		if st == "completed" || st == "failed" {
			continue
		}
		taskID := strings.TrimSpace(rows[i].TaskID)
		if taskID == "" {
			continue
		}
		base, ok := youyouStatusPathByService[rows[i].ServiceType]
		if !ok {
			continue
		}
		synced++
		resp, code, err := doYouyouRequest(ctx, http.MethodGet, base+taskID, nil, false)
		if err != nil || code < http.StatusOK || code >= http.StatusMultipleChoices {
			continue
		}
		body := string(resp)
		upStatus := strings.TrimSpace(gjson.Get(body, "status").String())
		if upStatus == "" || upStatus == st {
			continue
		}
		// 写回本地：状态 + 主文件下载路径（completed 时）。service_type 限定避免跨模块串改。
		filepath := strings.TrimSpace(gjson.Get(body, "filepath").String())
		if filepath != "" {
			_, _ = db.ExecContext(ctx,
				"UPDATE lc_study_yy_order SET status = ?, download_url = ? WHERE task_id = ? AND service_type = ?",
				upStatus, filepath, taskID, rows[i].ServiceType)
		} else {
			_, _ = db.ExecContext(ctx,
				"UPDATE lc_study_yy_order SET status = ? WHERE task_id = ? AND service_type = ?",
				upStatus, taskID, rows[i].ServiceType)
		}
		// 同步内存行，使本次返回即为最新状态。
		rows[i].Status = upStatus
		if filepath != "" {
			rows[i].DownloadURL = &filepath
		}
	}
}

// ================================
// 优优 论文管理（论文列表 / order management）
// 1:1 还原 vendor youyou_list.php（title=论文管理）。
// vendor 从 youyou_paper_order 单表读取论文 + 改写/润色文档行；本项目统一存于
// lc_study_yy_order（service_type 区分），故这里按论文族 service_type 过滤聚合：
//   paper / rewrite_document / polish_document
// 并把本地字段派生成 vendor 列：product_type/product_name、with_taskbook/with_proposal/
// with_reduce_aigc、task_type，以及 24h 下载过期（download_expired/taskbook_download_expired/
// proposal_download_expired）。复用 handler_youyou_paper.go 的下载代理与归属校验。
// ================================

// ROUTES（由控制器集中注册到 /youyou 路由组，请勿改动 main.go）：
//   sub.Get("/paper/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperListHandler))))
//
// 注：下载仍复用 /youyou/paper/download/{taskId}（见 handler_youyou_paper.go），
// 论文管理页的 论文/任务书/开题报告 下载均走该代理（file_type 区分）。

// youyouPaperListServiceTypes 论文管理页纳入的 service_type，对应 vendor youyou_paper_order 的范围。
var youyouPaperListServiceTypes = []string{"paper", "rewrite_document", "polish_document"}

// youyouDownloadExpireSeconds 优优文件 24h 后过期，与 vendor get_paper_list 一致（使用 created_at 计算）。
const youyouDownloadExpireSeconds = 86400

// youyouListRow lc_study_yy_order 的论文管理列表行。
type youyouListRow struct {
	ID          int64   `db:"id"`
	UID         int64   `db:"uid"`
	ServiceType string  `db:"service_type"`
	TaskID      string  `db:"task_id"`
	Title       string  `db:"title"`
	WordCount   int     `db:"word_count"`
	FinalPrice  string  `db:"final_price"`
	Status      string  `db:"status"`
	DownloadURL *string `db:"download_url"`
	ExtJSON     *string `db:"ext_json"`
	CreateTime  string  `db:"create_time"`
}

// youyouUpstreamPaperFlags 上游 /api/paper-management/list 单项里与显示相关的真值字段。
type youyouUpstreamPaperFlags struct {
	hasFile         bool
	hasTaskbook     bool
	hasProposal     bool
	downloadExpired bool
	taskbookExpired bool
	proposalExpired bool
	present         bool
}

// fetchYouyouUpstreamPaperFlags 一次性拉上游论文管理列表，建 task_id→真值标志 映射。
// 上游为共享账号、返回全量；这里只用于富化本地当前页的行（has_file/has_task_book/has_proposal/各 expired）。
// 失败返回空 map，调用方回退本地派生，不致命。
func fetchYouyouUpstreamPaperFlags(ctx context.Context) map[string]youyouUpstreamPaperFlags {
	out := map[string]youyouUpstreamPaperFlags{}
	resp, code, err := doYouyouRequest(ctx, http.MethodGet, "/api/paper-management/list?page=1&page_size=500", nil, false)
	if err != nil || code < http.StatusOK || code >= http.StatusMultipleChoices {
		return out
	}
	gjson.GetBytes(resp, "items").ForEach(func(_, item gjson.Result) bool {
		id := strings.TrimSpace(item.Get("task_id").String())
		if id == "" {
			id = strings.TrimSpace(item.Get("id").String())
		}
		if id == "" {
			return true
		}
		out[id] = youyouUpstreamPaperFlags{
			hasFile:         item.Get("has_file").Bool(),
			hasTaskbook:     item.Get("has_task_book").Bool(),
			hasProposal:     item.Get("has_proposal").Bool(),
			downloadExpired: item.Get("download_expired").Bool(),
			taskbookExpired: item.Get("taskbook_download_expired").Bool(),
			proposalExpired: item.Get("proposal_download_expired").Bool(),
			present:         true,
		}
		return true
	})
	return out
}

// youyouProductInfo 由 service_type + word_count(+ mode) 派生 vendor 的商品类型/商品名称。
// vendor 的 product_type 取值见 youyou_list.php 的 productTypes 下拉。
// 改写文档按 ext.mode 细分为 降重复率/降AIGC/降重+降AIGC（与源台 rewrite_duplicate/_aigc/_both 一致）。
func youyouProductInfo(serviceType string, wordCount int, mode string) (productType, productName, taskType string) {
	switch serviceType {
	case "rewrite_document":
		switch mode {
		case "aigc":
			return "rewrite_aigc", "降AIGC", "rewrite"
		case "both":
			return "rewrite_both", "降重+降AIGC", "rewrite"
		default: // duplicate（含历史无 mode 的旧单）
			return "rewrite_duplicate", "降重复率", "rewrite"
		}
	case "polish_document":
		return "polish_document", "润色修改", "polish"
	default: // paper
		// 论文按精确字数命名（与源台 'paper_'.$word_count / "论文{字数}字" 一致，不分档）。
		wc := strconv.Itoa(wordCount)
		return "paper_" + wc, "论文" + wc + "字", "paper"
	}
}

// youyouPaperListHandler 论文管理列表：本地 lc_study_yy_order 分页，最新在前，
// 普通用户仅看自己（uid==1 看全部）。支持 product_type/title/status 过滤，
// 派生 vendor 列与 24h 下载过期。
func youyouPaperListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	q := r.URL.Query()

	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	if pageSize <= 0 {
		pageSize, _ = strconv.Atoi(q.Get("pageSize"))
	}
	if pageSize <= 0 {
		pageSize = 14 // 与 vendor 默认一致
	}
	offset := (page - 1) * pageSize

	// service_type 限定为论文族；普通用户加 uid 过滤。
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(youyouPaperListServiceTypes)), ",")
	where := "service_type IN (" + placeholders + ")"
	args := make([]interface{}, 0, len(youyouPaperListServiceTypes)+4)
	for _, st := range youyouPaperListServiceTypes {
		args = append(args, st)
	}
	if uid != youyouAdminUID {
		where += " AND uid = ?"
		args = append(args, uid)
	}

	// product_type 过滤：论文按精确字数过滤（paper_6000 → service_type='paper' AND word_count=6000）；
	// 降重/润色按对应 service_type。
	if pt := strings.TrimSpace(q.Get("product_type")); pt != "" {
		switch {
		case strings.HasPrefix(pt, "paper_"):
			where += " AND service_type = ?"
			args = append(args, "paper")
			if wc, err := strconv.Atoi(strings.TrimPrefix(pt, "paper_")); err == nil && wc > 0 {
				where += " AND word_count = ?"
				args = append(args, wc)
			}
		case pt == "rewrite_duplicate" || pt == "rewrite_aigc" || pt == "rewrite_both":
			where += " AND service_type = ?"
			args = append(args, "rewrite_document")
		case pt == "polish" || pt == "polish_document":
			where += " AND service_type = ?"
			args = append(args, "polish_document")
		}
	}
	if title := strings.TrimSpace(q.Get("title")); title != "" {
		where += " AND title LIKE ?"
		args = append(args, "%"+title+"%")
	}
	if status := strings.TrimSpace(q.Get("status")); status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}

	var total int
	if err := db.Get(&total, "SELECT COUNT(*) FROM lc_study_yy_order WHERE "+where, args...); err != nil {
		sendError(w, "查询记录总数失败", 500)
		return
	}
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}

	listQuery := "SELECT id, uid, service_type, task_id, title, word_count, final_price, status, download_url, ext_json, create_time " +
		"FROM lc_study_yy_order WHERE " + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	listArgs := append(append([]interface{}{}, args...), pageSize, offset)

	var rows []youyouListRow
	if err := db.Select(&rows, listQuery, listArgs...); err != nil {
		sendError(w, "查询订单详情失败", 500)
		return
	}

	// 同步未完成订单的上游状态并写回本地（对齐源台：状态接口每次都 UPDATE）。
	syncYouyouPaperStatuses(r.Context(), rows)

	// 拉上游论文管理列表，取 has_file/has_task_book/has_proposal/各 expired 真值（用于富化本页行）。
	upstreamFlags := fetchYouyouUpstreamPaperFlags(r.Context())

	now := time.Now()
	items := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		// 加价开关 / 模式：从 ext_json 还原。
		// 论文 generate 写入 generate_task_book/generate_proposal/reduce_aigc；
		// 改写文档写入 mode(duplicate/aigc/both)/platform/language。
		var withTaskbook, withProposal, withReduceAIGC int
		var requirements, mode string
		if row.ExtJSON != nil && gjson.Valid(*row.ExtJSON) {
			ext := gjson.Parse(*row.ExtJSON)
			if ext.Get("generate_task_book").Bool() {
				withTaskbook = 1
			}
			if ext.Get("generate_proposal").Bool() {
				withProposal = 1
			}
			if ext.Get("reduce_aigc").Bool() {
				withReduceAIGC = 1
			}
			requirements = strings.TrimSpace(ext.Get("requirements").String())
			mode = strings.TrimSpace(ext.Get("mode").String())
		}

		productType, productName, taskType := youyouProductInfo(row.ServiceType, row.WordCount, mode)

		// 是否降重 / 降低AIGC 列：
		//   改写文档按 mode 派生（duplicate→仅降重；aigc→仅降AIGC；both→两者）；
		//   论文订单沿用 ext.reduce_aigc（降重列对论文无意义，保持 false）。
		plagiarismCheck := false
		reduceAIGC := withReduceAIGC == 1
		if row.ServiceType == "rewrite_document" {
			plagiarismCheck = mode == "duplicate" || mode == "both" || mode == ""
			reduceAIGC = mode == "aigc" || mode == "both"
		}

		// 24h 下载过期：以 create_time 计算（与 vendor 一致，不用 update_time）。
		expired := isYouyouDownloadExpired(row.CreateTime, now)
		statusNorm := strings.ToLower(strings.TrimSpace(row.Status))
		downloadExpired, taskbookExpired, proposalExpired := 0, 0, 0
		if statusNorm == "completed" && expired {
			downloadExpired = 1
			if withTaskbook == 1 {
				taskbookExpired = 1
			}
			if withProposal == 1 {
				proposalExpired = 1
			}
		}

		filepath := ""
		if row.DownloadURL != nil {
			filepath = *row.DownloadURL
		}

		// 上游真值优先：has_file/has_task_book/has_proposal 与各 expired 取自上游；缺失时回退本地派生。
		statusCompleted := statusNorm == "completed"
		hasFile := statusCompleted && filepath != ""
		hasTaskbook := false
		hasProposal := false
		if f, ok := upstreamFlags[row.TaskID]; ok && f.present {
			hasFile = f.hasFile
			hasTaskbook = f.hasTaskbook
			hasProposal = f.hasProposal
			if f.downloadExpired {
				downloadExpired = 1
			}
			if f.taskbookExpired {
				taskbookExpired = 1
			}
			if f.proposalExpired {
				proposalExpired = 1
			}
		}

		items = append(items, map[string]interface{}{
			"id":                        row.ID,
			"uid":                       row.UID,
			"task_id":                   row.TaskID,
			"service_type":              row.ServiceType,
			"task_type":                 taskType,
			"product_type":              productType,
			"product_name":              productName,
			"title":                     row.Title,
			"requirements":              requirements,
			"word_count":                row.WordCount,
			"price":                     row.FinalPrice,
			"final_price":               row.FinalPrice,
			"status":                    row.Status,
			"filepath":                  filepath,
			"has_file":                  hasFile,
			"has_task_book":             hasTaskbook,
			"has_proposal":              hasProposal,
			"plagiarism_check":          plagiarismCheck,
			"reduce_aigc":               reduceAIGC,
			"with_taskbook":             withTaskbook,
			"with_proposal":             withProposal,
			"with_reduce_aigc":          withReduceAIGC,
			"download_expired":          downloadExpired,
			"taskbook_download_expired": taskbookExpired,
			"proposal_download_expired": proposalExpired,
			"created_at":                row.CreateTime,
		})
	}

	sendSuccess(w, map[string]interface{}{
		"items":        items,
		"total":        total,
		"total_pages":  totalPages,
		"current_page": page,
	}, "查询成功")
}

// isYouyouDownloadExpired 解析 create_time（DATETIME，本地时区）判断是否超过 24h。
// 解析失败按已过期处理（与 vendor strtotime 失败语义一致）。
func isYouyouDownloadExpired(createTime string, now time.Time) bool {
	createTime = strings.TrimSpace(createTime)
	if createTime == "" {
		return true
	}
	layouts := []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05Z07:00"}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, createTime, time.Local); err == nil {
			return now.Sub(t).Seconds() > youyouDownloadExpireSeconds
		}
	}
	return true
}
