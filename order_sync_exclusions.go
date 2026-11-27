package main

import (
	"context"
	"strings"
	"time"
)

// 配置发布后保持只读，让 worker 与配置刷新器共享快照，无需逐单加锁。
type orderSyncExclusionRules struct {
	hids                 []string
	set                  map[string]struct{}
	maxAgeDays           int
	responseKeywords     []string
	finalStatusKeywords  []string
	hourlyStatusKeywords []string
}

var defaultOrderSyncFinalStatusKeywords = []string{"已完成", "已完成学习", "已完结", "已退款", "异常", "done"}
var defaultOrderSyncHourlyStatusKeywords = []string{"已完成"}

func normalizeOrderSyncExclusionValues(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, exists := seen[value]; value == "" || exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func setOrderSyncRules(hids []string, maxAgeDays int, responseKeywords, finalStatusKeywords, hourlyStatusKeywords []string) {
	snapshot := &orderSyncExclusionRules{
		hids:                 normalizeOrderSyncExclusionValues(hids),
		set:                  make(map[string]struct{}, len(hids)),
		maxAgeDays:           max(0, min(maxAgeDays, 36500)),
		responseKeywords:     normalizeOrderSyncExclusionValues(responseKeywords),
		finalStatusKeywords:  normalizeOrderSyncExclusionValues(finalStatusKeywords),
		hourlyStatusKeywords: normalizeOrderSyncExclusionValues(hourlyStatusKeywords),
	}
	for _, hid := range snapshot.hids {
		snapshot.set[hid] = struct{}{}
	}
	syncRuntimeExclusions.Store(snapshot)
}

func isOrderSyncTaskExcluded(task *OrderSyncTask) bool {
	if isOrderSyncHIDExcluded(task.Hid) {
		return true
	}
	snapshot := syncRuntimeExclusions.Load()
	if snapshot == nil {
		return false
	}
	if !task.FinishedRefresh && orderSyncHasFinalStatusKeyword(task.Status) {
		return true
	}
	for _, keyword := range snapshot.responseKeywords {
		if task.ExcludedKeyword == keyword {
			return true
		}
	}
	if snapshot.maxAgeDays > 0 {
		created, err := time.ParseInLocation("2006-01-02 15:04:05", task.Addtime, time.Local)
		return err == nil && created.Before(time.Now().AddDate(0, 0, -snapshot.maxAgeDays))
	}
	return false
}

func orderSyncResponseExcludedKeyword(response string) string {
	snapshot := syncRuntimeExclusions.Load()
	if snapshot == nil {
		return ""
	}
	response = syncDecodeEscapedUnicode(response)
	for _, keyword := range snapshot.responseKeywords {
		if strings.Contains(response, keyword) {
			return keyword
		}
	}
	return ""
}

func orderSyncHasFinalStatusKeyword(status string) bool {
	snapshot := syncRuntimeExclusions.Load()
	if snapshot == nil {
		return false
	}
	status = strings.ToLower(strings.TrimSpace(status))
	for _, keywords := range [][]string{snapshot.finalStatusKeywords, snapshot.hourlyStatusKeywords} {
		for _, keyword := range keywords {
			if strings.Contains(status, strings.ToLower(keyword)) {
				return true
			}
		}
	}
	return false
}

func orderSyncFinalStatusKeywords() []string {
	if snapshot := syncRuntimeExclusions.Load(); snapshot != nil {
		return append(append([]string{}, snapshot.finalStatusKeywords...), snapshot.hourlyStatusKeywords...)
	}
	return nil
}

func isOrderSyncHIDExcluded(hid string) bool {
	snapshot := syncRuntimeExclusions.Load()
	if snapshot == nil {
		return false
	}
	_, excluded := snapshot.set[strings.TrimSpace(hid)]
	return excluded
}

// 在 LIMIT 前过滤，避免编号靠前的排除订单占满批次，阻塞其他货源。
func orderSyncExclusionFilter() (string, []interface{}) {
	snapshot := syncRuntimeExclusions.Load()
	if snapshot == nil {
		return "", nil
	}
	filter := ""
	var args []interface{}
	if len(snapshot.hids) > 0 {
		filter += " AND hid NOT IN (" + SQLPlaceholders(len(snapshot.hids)) + ")"
		for _, hid := range snapshot.hids {
			args = append(args, hid)
		}
	}
	if snapshot.maxAgeDays > 0 {
		filter += " AND addtime >= ?"
		args = append(args, time.Now().AddDate(0, 0, -snapshot.maxAgeDays).Format("2006-01-02 15:04:05"))
	}
	if len(snapshot.responseKeywords) > 0 {
		filter += " AND sync_excluded_keyword NOT IN (" + SQLPlaceholders(len(snapshot.responseKeywords)) + ")"
		for _, keyword := range snapshot.responseKeywords {
			args = append(args, keyword)
		}
	}
	return filter, args
}

func orderSyncFinalStatusSQLFilter(column string, keywords []string) (string, []interface{}) {
	if len(keywords) == 0 {
		return "", nil
	}
	conditions := make([]string, 0, len(keywords))
	args := make([]interface{}, 0, len(keywords))
	for _, keyword := range keywords {
		conditions = append(conditions, "LOCATE(?, LOWER("+column+")) = 0")
		args = append(args, strings.ToLower(keyword))
	}
	return " AND (" + column + " IS NULL OR (" + strings.Join(conditions, " AND ") + "))", args
}

func syncReleaseExcludedOrder(ctx context.Context, oid string) error {
	// 先移除 Redis 状态，再清除入队标记；取消排除后，回填扫描可恢复订单。
	if err := syncRemoveOrderFromRedis(ctx, oid); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, "UPDATE lc_study_order SET sync_queued = 0 WHERE oid = ?", oid)
	return err
}
