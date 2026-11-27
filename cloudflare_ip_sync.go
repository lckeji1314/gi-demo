package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// ================================
// Cloudflare IP 列表同步模块
// ================================
// 用户修改对接 IP 白名单成功后，异步将变更同步到 Cloudflare 账号级 IP 列表（api_dock）：
//   - 新增 IP → POST 追加到 CF 列表（不影响已有项）
//   - 删除 IP → DELETE 按 item_id 移除（仍被其他用户白名单使用的 IP 跳过，防止误删共享 IP）
//   - 更换 IP → 先追加新 IP 再删除旧 IP（避免中间出现无 IP 可用的空窗）
// CF 官方不支持对列表并发修改（bulk operation 同一时间只允许一个）：
// 使用单 worker 串行消费队列，且每次修改后轮询 bulk operation 完成才执行下一次修改。
// 配置从 .env 读取：CF_ACCOUNT_ID / CF_TOKEN / CF_LIST_ID，缺任一项则禁用同步（仅打日志）。

type cfIPSyncTask struct {
	UID   int64
	OldIP string // 变更前的白名单（逗号分隔，可为空）
	NewIP string // 变更后的白名单（逗号分隔，可为空）
}

var (
	cfIPSyncChan    chan cfIPSyncTask
	cfIPSyncEnabled bool
	cfAccountID     string
	cfToken         string
	cfListID        string
)

// StartCfIPSyncWorker 启动 Cloudflare IP 列表同步 Worker（单协程串行消费）
func StartCfIPSyncWorker() {
	cfAccountID = strings.TrimSpace(os.Getenv("CF_ACCOUNT_ID"))
	cfToken = strings.TrimSpace(os.Getenv("CF_TOKEN"))
	cfListID = strings.TrimSpace(os.Getenv("CF_LIST_ID"))
	if cfAccountID == "" || cfToken == "" || cfListID == "" {
		log.Println("[CF-IPSync] 未配置 CF_ACCOUNT_ID/CF_TOKEN/CF_LIST_ID，IP白名单变更不会同步到 Cloudflare")
		return
	}
	cfIPSyncChan = make(chan cfIPSyncTask, 256)
	cfIPSyncEnabled = true
	go cfIPSyncWorker()
	log.Println("[CF-IPSync] Cloudflare IP 列表同步 Worker 已启动")
}

// enqueueCfIPSync 异步入口（非阻塞），在用户 IP 白名单变更保存成功后调用
func enqueueCfIPSync(uid int64, oldIP, newIP string) {
	if !cfIPSyncEnabled {
		return
	}
	select {
	case cfIPSyncChan <- cfIPSyncTask{UID: uid, OldIP: oldIP, NewIP: newIP}:
	default:
		log.Printf("[CF-IPSync] 队列已满，丢弃任务 uid=%d old=%q new=%q", uid, oldIP, newIP)
	}
}

// cfIPSyncWorker 串行消费任务：CF 列表不支持并发修改，必须等一个完成后再处理下一个
func cfIPSyncWorker() {
	for task := range cfIPSyncChan {
		ctx, finishDiagnostics := withUpstreamDiagnostics(context.Background())
		var err error
		for attempt := 1; attempt <= 3; attempt++ {
			if err = syncIPTaskToCloudflare(ctx, task); err == nil {
				break
			}
			logUpstreamFailure(ctx, fmt.Sprintf("cloudflare.ip-list.uid=%d", task.UID), err, "")
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		if err != nil {
			logUpstreamFailure(ctx, fmt.Sprintf("cloudflare.ip-list.uid=%d", task.UID), err, "")
		}
		finishDiagnostics()
	}
}

// parseIPWhitelist 解析逗号分隔的白名单为去重集合，跳过无法识别为 IP/CIDR 的条目。
// IP 经 net.ParseIP 归一化（IPv6 压缩小写），与 CF 返回的规范形式保持一致，避免字符串比对失配。
func parseIPWhitelist(s string, logInvalid bool) map[string]struct{} {
	set := make(map[string]struct{})
	for _, part := range strings.Split(s, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if parsed := net.ParseIP(entry); parsed != nil {
			set[parsed.String()] = struct{}{}
			continue
		}
		if _, _, err := net.ParseCIDR(entry); err == nil {
			set[strings.ToLower(entry)] = struct{}{}
			continue
		}
		if logInvalid {
			log.Printf("[CF-IPSync] 跳过无效IP条目: %q", entry)
		}
	}
	return set
}

// syncIPTaskToCloudflare 执行单个同步任务：diff 新旧白名单 → 追加新增 IP → 删除废弃 IP
func syncIPTaskToCloudflare(parent context.Context, task cfIPSyncTask) error {
	oldSet := parseIPWhitelist(task.OldIP, false)
	newSet := parseIPWhitelist(task.NewIP, true)

	var toAdd, toRemove []string
	for ip := range newSet {
		if _, ok := oldSet[ip]; !ok {
			toAdd = append(toAdd, ip)
		}
	}
	for ip := range oldSet {
		if _, ok := newSet[ip]; !ok {
			toRemove = append(toRemove, ip)
		}
	}
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	// 共享列表保护：仍被其他用户白名单使用的 IP 不能删
	if len(toRemove) > 0 {
		toRemove = filterCfIPsStillInUse(toRemove)
	}

	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()

	ctx, finishDiagnostics := withUpstreamDiagnostics(ctx)

	defer finishDiagnostics()

	// 拉取现有列表：新增时去重（追加已存在项会报错）、删除时定位 item_id
	existing, err := cfFetchListItems(ctx)
	if err != nil {
		return fmt.Errorf("拉取CF列表失败: %w", err)
	}

	var addItems []cfListItemPayload
	for _, ip := range toAdd {
		if _, ok := existing[ip]; ok {
			continue
		}
		addItems = append(addItems, cfListItemPayload{IP: ip, Comment: fmt.Sprintf("uid:%d", task.UID)})
	}
	var removeIDs []string
	for _, ip := range toRemove {
		removeIDs = append(removeIDs, existing[ip]...)
	}

	// 先追加后删除，每步都是一次 bulk operation，轮询完成后才进行下一步
	if len(addItems) > 0 {
		if err := cfAppendListItems(ctx, addItems); err != nil {
			return fmt.Errorf("追加CF列表项失败: %w", err)
		}
	}
	if len(removeIDs) > 0 {
		if err := cfDeleteListItems(ctx, removeIDs); err != nil {
			return fmt.Errorf("删除CF列表项失败: %w", err)
		}
	}
	log.Printf("[CF-IPSync] 同步成功 uid=%d add=%d del=%d", task.UID, len(addItems), len(removeIDs))
	return nil
}

// filterCfIPsStillInUse 过滤掉仍被任意用户白名单引用的 IP（此时 DB 已保存新值，发起变更的用户自身不再引用旧 IP）
func filterCfIPsStillInUse(ips []string) []string {
	var rows []string
	if err := db.Select(&rows, "SELECT ip_address FROM lc_study_user WHERE ip_address IS NOT NULL AND ip_address != ''"); err != nil {
		log.Printf("[CF-IPSync] 查询在用IP失败，本次跳过删除: %v", err)
		return nil
	}
	inUse := make(map[string]struct{})
	for _, r := range rows {
		for ip := range parseIPWhitelist(r, false) {
			inUse[ip] = struct{}{}
		}
	}
	var result []string
	for _, ip := range ips {
		if _, ok := inUse[ip]; ok {
			log.Printf("[CF-IPSync] IP %s 仍被其他用户使用，跳过删除", ip)
			continue
		}
		result = append(result, ip)
	}
	return result
}

// ================================
// Cloudflare Rules Lists API
// ================================

type cfListItemPayload struct {
	IP      string `json:"ip"`
	Comment string `json:"comment,omitempty"`
}

func cfListsAPIBase() string {
	return fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/rules/lists", url.PathEscape(cfAccountID))
}

// cfDoRequest 发送 CF API 请求并校验通用响应外壳（success 字段），result 非 nil 时解析完整响应
func cfDoRequest(ctx context.Context, method, reqURL string, body interface{}, result interface{}) error {
	var bodyReader io.Reader
	if body != nil {
		bs, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("序列化请求体失败: %w", err)
		}
		bodyReader = bytes.NewReader(bs)
	}
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+cfToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求执行失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("读取响应失败: %w", err)
	}

	var envelope struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(respBody, &envelope); err != nil {
		return fmt.Errorf("解析响应失败(HTTP %d): %s", resp.StatusCode, truncateStr(string(respBody), 200))
	}
	if !envelope.Success {
		return fmt.Errorf("%s", upstreamMessageFromRaw(string(respBody), fmt.Sprintf("CF接口返回失败(HTTP %d)", resp.StatusCode)))
	}
	if result != nil {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("解析响应result失败: %w", err)
		}
	}
	return nil
}

// cfFetchListItems 分页拉取列表全部项，返回 归一化IP → []item_id
func cfFetchListItems(ctx context.Context) (map[string][]string, error) {
	items := make(map[string][]string)
	cursor := ""
	for {
		reqURL := fmt.Sprintf("%s/%s/items?per_page=500", cfListsAPIBase(), url.PathEscape(cfListID))
		if cursor != "" {
			reqURL += "&cursor=" + url.QueryEscape(cursor)
		}
		var page struct {
			Result []struct {
				ID string `json:"id"`
				IP string `json:"ip"`
			} `json:"result"`
			ResultInfo struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
			} `json:"result_info"`
		}
		if err := cfDoRequest(ctx, http.MethodGet, reqURL, nil, &page); err != nil {
			return nil, err
		}
		for _, it := range page.Result {
			key := strings.ToLower(strings.TrimSpace(it.IP))
			if key == "" {
				continue
			}
			// 与 parseIPWhitelist 相同的归一化，保证 IPv6 等形式差异不影响匹配
			if parsed := net.ParseIP(key); parsed != nil {
				key = parsed.String()
			}
			items[key] = append(items[key], it.ID)
		}
		cursor = page.ResultInfo.Cursors.After
		if cursor == "" {
			break
		}
	}
	return items, nil
}

// cfAppendListItems 追加列表项（POST 为追加语义，不影响已有项），等待 bulk operation 完成
func cfAppendListItems(ctx context.Context, items []cfListItemPayload) error {
	reqURL := fmt.Sprintf("%s/%s/items", cfListsAPIBase(), url.PathEscape(cfListID))
	var resp struct {
		Result struct {
			OperationID string `json:"operation_id"`
		} `json:"result"`
	}
	if err := cfDoRequest(ctx, http.MethodPost, reqURL, items, &resp); err != nil {
		return err
	}
	return cfWaitBulkOperation(ctx, resp.Result.OperationID)
}

// cfDeleteListItems 按 item_id 删除列表项，等待 bulk operation 完成
func cfDeleteListItems(ctx context.Context, itemIDs []string) error {
	type delItem struct {
		ID string `json:"id"`
	}
	payload := struct {
		Items []delItem `json:"items"`
	}{}
	for _, id := range itemIDs {
		payload.Items = append(payload.Items, delItem{ID: id})
	}
	reqURL := fmt.Sprintf("%s/%s/items", cfListsAPIBase(), url.PathEscape(cfListID))
	var resp struct {
		Result struct {
			OperationID string `json:"operation_id"`
		} `json:"result"`
	}
	if err := cfDoRequest(ctx, http.MethodDelete, reqURL, payload, &resp); err != nil {
		return err
	}
	return cfWaitBulkOperation(ctx, resp.Result.OperationID)
}

// cfWaitBulkOperation 轮询 bulk operation 直到完成。
// CF 列表修改是异步执行的，且同账号同一时间只允许一个 bulk operation，
// 必须等上一个完成后才能发起下一次修改。
func cfWaitBulkOperation(ctx context.Context, operationID string) error {
	if operationID == "" {
		return nil
	}
	reqURL := fmt.Sprintf("%s/bulk_operations/%s", cfListsAPIBase(), url.PathEscape(operationID))
	for {
		var resp struct {
			Result struct {
				Status string `json:"status"`
				Error  string `json:"error"`
			} `json:"result"`
		}
		if err := cfDoRequest(ctx, http.MethodGet, reqURL, nil, &resp); err != nil {
			return err
		}
		switch resp.Result.Status {
		case "completed":
			return nil
		case "failed":
			return fmt.Errorf("bulk operation 执行失败: %s", resp.Result.Error)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
