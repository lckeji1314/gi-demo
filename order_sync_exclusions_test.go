package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

func orderSyncExclusionTestState(t *testing.T) {
	t.Helper()
	previousSources, previousRedis, previousLog := syncRuntimeExclusions.Load(), syncRedis, SyncLog
	previousID, previousEnabled := syncTaskID, syncTaskEnabled.Load()
	previousConcurrency := syncRuntimeConcurrency.Load()
	previousCooldown, previousTimeout := syncRuntimeActiveCooldownSec.Load(), syncRuntimeRequestTimeoutSec.Load()
	syncRedis, SyncLog = nil, zap.NewNop().Sugar()
	setOrderSyncRules(nil, 0, nil, nil, nil)
	t.Cleanup(func() {
		syncRuntimeExclusions.Store(previousSources)
		syncRedis, SyncLog, syncTaskID = previousRedis, previousLog, previousID
		syncTaskEnabled.Store(previousEnabled)
		syncRuntimeConcurrency.Store(previousConcurrency)
		syncRuntimeActiveCooldownSec.Store(previousCooldown)
		syncRuntimeRequestTimeoutSec.Store(previousTimeout)
	})
}

type orderSyncConfigArgument struct{}

func (orderSyncConfigArgument) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var cfg orderSyncConfig
	return json.Unmarshal([]byte(raw), &cfg) == nil &&
		reflect.DeepEqual(cfg.ExcludedHIDs, []string{"7", "source-x"}) && cfg.SyncConcurrency == 10 &&
		cfg.MaxAgeDays == 180 && reflect.DeepEqual(cfg.ExcludedResponseKeywords, []string{"停止同步"}) &&
		reflect.DeepEqual(cfg.FinalStatusKeywords, []string{"已退款", "异常"}) &&
		reflect.DeepEqual(cfg.HourlyStatusKeywords, []string{"自定义完成"})
}

func TestOrderSyncExclusionsSaveAndToggle(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	configJSON := `{"sync_concurrency":10,"excluded_hids":["7","source-x"],"max_age_days":180,"excluded_response_keywords":["停止同步"],"final_status_keywords":["已退款","异常"],"hourly_status_keywords":["自定义完成"]}`
	for _, config := range []string{`,"order_sync_config":{"sync_concurrency":10,"excluded_hids":[" 7 ","source-x","7",""],"max_age_days":180,"excluded_response_keywords":[" 停止同步 ","停止同步",""],"final_status_keywords":[" 已退款 ","异常","已退款",""],"hourly_status_keywords":[" 自定义完成 ","自定义完成",""]}`, ""} {
		mock.ExpectQuery("SELECT id FROM lc_study_sync_task").WithArgs("order_sync").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(12))
		if config == "" {
			mock.ExpectExec(`UPDATE lc_study_sync_task SET is_enabled = \? WHERE id = \?`).
				WithArgs(true, int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
		} else {
			mock.ExpectExec(`UPDATE lc_study_sync_task SET is_enabled = \?, config_json = \? WHERE id = \?`).
				WithArgs(true, orderSyncConfigArgument{}, int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		mock.ExpectExec("DELETE FROM lc_study_sync_task").WithArgs("order_sync", int64(12)).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT id, is_enabled, cron_expression, COALESCE").
			WillReturnRows(sqlmock.NewRows([]string{"id", "is_enabled", "cron_expression", "config_json"}).AddRow(12, true, "", configJSON))
		r := httptest.NewRequest(http.MethodPost, "/api/system/cron/save", strings.NewReader(`{"task_key":"order_sync","is_enabled":true`+config+`}`))
		w := httptest.NewRecorder()
		SaveCronTaskHandler(w, r)
		if w.Code != http.StatusOK || !isOrderSyncHIDExcluded("7") || !isOrderSyncHIDExcluded("source-x") || isOrderSyncHIDExcluded("8") {
			t.Fatalf("saved exclusions were not applied: %s", w.Body.String())
		}
		if rules := syncRuntimeExclusions.Load(); rules.maxAgeDays != 180 || !reflect.DeepEqual(rules.responseKeywords, []string{"停止同步"}) || !reflect.DeepEqual(rules.finalStatusKeywords, []string{"已退款", "异常"}) {
			t.Fatalf("age/response exclusions not restored: %+v", rules)
		}
		if !orderSyncIsFinalStatus("自定义完成") || orderSyncIsFinalStatus("已完成") {
			t.Fatal("saved hourly status keywords were not applied")
		}
	}
	applyOrderSyncTaskConfig(&orderSyncTaskConfigRow{ConfigJSON: `{"excluded_hids":[]}`})
	if isOrderSyncHIDExcluded("7") {
		t.Fatal("clearing exclusions must immediately re-enable the source")
	}
	if !orderSyncIsFinalStatus("上游已退款") {
		t.Fatal("legacy config without status keywords must retain the default terminal statuses")
	}
	applyOrderSyncTaskConfig(&orderSyncTaskConfigRow{ConfigJSON: `{"final_status_keywords":[],"hourly_status_keywords":[]}`})
	if orderSyncIsFinalStatus("已退款") || orderSyncIsFinalStatus("已完成") || syncEnqueueFinishedOrdersForRefresh() != 0 {
		t.Fatal("an explicitly empty status keyword list must disable status-based termination")
	}
}

func TestOrderSyncFinalStatusKeywordsAreConfigurable(t *testing.T) {
	orderSyncExclusionTestState(t)
	setOrderSyncRules(nil, 0, nil, []string{"refund", "拒绝"}, nil)
	for _, status := range []string{"UPSTREAM REFUND", "订单已拒绝"} {
		if !orderSyncIsFinalStatus(status) {
			t.Fatalf("configured keyword did not terminate status %q", status)
		}
	}
	if orderSyncIsFinalStatus("已退款") {
		t.Fatal("unconfigured status must not terminate synchronization")
	}
	if !isOrderSyncTaskExcluded(&OrderSyncTask{Status: "订单已拒绝"}) {
		t.Fatal("queued order with a configured terminal status must be excluded")
	}
}

func TestOrderSyncExclusionsAgeAndKeywordBeforeLimit(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	setOrderSyncRules(nil, 180, []string{"停止同步"}, nil, nil)
	mock.ExpectQuery(`WHERE sync_queued = 0 .* AND addtime >= \? AND sync_excluded_keyword NOT IN \(\?\) ORDER BY oid ASC LIMIT \?`).
		WithArgs(sqlmock.AnyArg(), "停止同步", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	syncEnqueuePendingOrdersFromDB()
	setOrderSyncRules(nil, 180, []string{"停止同步"}, nil, []string{"已完成"})
	mock.ExpectQuery(`AND oid > \? AND addtime >= \? AND sync_excluded_keyword NOT IN \(\?\) AND \(LOCATE\(\?, LOWER\(status\)\) > 0\) ORDER BY oid ASC LIMIT \?`).
		WithArgs("", sqlmock.AnyArg(), "停止同步", "已完成", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	syncEnqueueFinishedOrdersForRefresh()
	for _, row := range []*syncOrderDBRow{
		{Addtime: time.Now().AddDate(0, 0, -181).Format("2006-01-02 15:04:05")},
		{ExcludedKeyword: "停止同步"},
	} {
		if !isOrderSyncTaskExcluded(syncBuildRedisItemFromRow(row).Task) {
			t.Fatal("excluded DB order would reenter queue")
		}
	}
	setOrderSyncRules(nil, 0, nil, nil, nil)
	if isOrderSyncTaskExcluded(&OrderSyncTask{Addtime: "2020-01-01 00:00:00", ExcludedKeyword: "停止同步"}) {
		t.Fatal("removing rules must restore automatic sync")
	}
}

func TestOrderSyncExclusionsOldQueuedOrder(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	setOrderSyncRules(nil, 180, nil, nil, nil)
	hook := &orderSyncRedisTestHook{}
	syncRedis = redis.NewClient(&redis.Options{Addr: "unused"})
	syncRedis.AddHook(hook)
	t.Cleanup(func() { _ = syncRedis.Close() })
	mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 0 WHERE oid = \?`).WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
	syncProcessTask(&OrderSyncRedisItem{Task: &OrderSyncTask{OID: "42", Hid: "7", Addtime: time.Now().AddDate(0, 0, -181).Format("2006-01-02 15:04:05")}})
	if len(hook.commands) != 5 {
		t.Fatalf("old order remained in Redis: %v", hook.commands)
	}
}

func TestOrderSyncExclusionsUpstreamResponse(t *testing.T) {
	for _, response := range []string{`{"code":-1,"msg":"订单已超6个月，停止同步"}`, `{"code":-1,"msg":"订单已超6个月，\u505c\u6b62\u540c\u6b65"}`} {
		t.Run(response, func(t *testing.T) {
			orderSyncExclusionTestState(t)
			orderSyncTestCaches(t)
			mock := xtTestDB(t)
			setOrderSyncRules(nil, 0, []string{"停止同步"}, nil, nil)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(response)) }))
			defer server.Close()
			expectOrderSyncUpstream(mock, server.URL, false)
			mock.ExpectExec(`UPDATE lc_study_order SET sync_excluded_keyword = \? WHERE oid = \?`).WithArgs("停止同步", "42").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 0 WHERE oid = \?`).WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
			hook := &orderSyncRedisTestHook{}
			syncRedis = redis.NewClient(&redis.Options{Addr: "unused"})
			syncRedis.AddHook(hook)
			t.Cleanup(func() { _ = syncRedis.Close() })
			previous := syncDBChan
			syncDBChan = make(chan *OrderSyncPayload, 1)
			t.Cleanup(func() { syncDBChan = previous })
			syncProcessTask(&OrderSyncRedisItem{Task: &OrderSyncTask{OID: "42", Hid: "7"}})
			if len(syncDBChan) != 0 || len(hook.commands) != 5 {
				t.Fatalf("excluded response was retried instead of removed: queued=%d redis=%v", len(syncDBChan), hook.commands)
			}
		})
	}
}

func TestOrderSyncExclusionsFilterBeforeBatchLimit(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	setOrderSyncRules([]string{"7", "source-x"}, 0, nil, []string{"已退款", "异常"}, nil)
	// 在 SQL 层过滤，确保排除订单不会占用每批名额。
	mock.ExpectQuery(`WHERE sync_queued = 0 .* AND hid NOT IN \(\?,\?\).*LOCATE\(\?, LOWER\(status\)\) = 0 AND LOCATE\(\?, LOWER\(status\)\) = 0.*ORDER BY oid ASC LIMIT \?`).
		WithArgs("7", "source-x", "已退款", "异常", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	if got := syncEnqueuePendingOrdersFromDB(); got != 0 {
		t.Fatalf("empty pending batch returned %d", got)
	}
	setOrderSyncRules([]string{"7", "source-x"}, 0, nil, []string{"已退款", "异常"}, []string{"已完成"})
	mock.ExpectQuery(`AND oid > \? AND hid NOT IN \(\?,\?\) AND \(LOCATE\(\?, LOWER\(status\)\) > 0\) ORDER BY oid ASC LIMIT \?`).
		WithArgs("", "7", "source-x", "已完成", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	if got := syncEnqueueFinishedOrdersForRefresh(); got != 0 {
		t.Fatalf("empty completed refresh batch returned %d", got)
	}
	mock.ExpectQuery(`WHERE sync_queued = 1 .* AND oid > \? ORDER BY oid ASC LIMIT \?`).
		WithArgs("", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	if got := syncRepairMissingQueuedOrders(); got != 0 {
		t.Fatalf("empty repair batch returned %d", got)
	}
	setOrderSyncRules(nil, 0, nil, nil, nil)
	mock.ExpectQuery(`WHERE sync_queued = 0 .* ORDER BY oid ASC LIMIT \?`).
		WithArgs(syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
	syncEnqueuePendingOrdersFromDB()
}

func TestCompletedOrderHourlyRefreshBypassesTerminalKeywords(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	setOrderSyncRules(nil, 0, nil, []string{"已完成", "已退款", "异常"}, []string{"已完成"})

	var enqueued bool
	hook := &orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
		switch result := cmd.(type) {
		case *redis.StringCmd:
			if cmd.Name() == "get" {
				result.SetVal("")
			}
		case *redis.Cmd:
			enqueued = true
			result.SetVal(int64(1))
		case *redis.StatusCmd:
			result.SetVal("OK")
		default:
			return errors.New("unexpected Redis command")
		}
		return nil
	}}
	client := redis.NewClient(&redis.Options{Addr: "unused"})
	client.AddHook(hook)
	previousRedis := syncRedis
	syncRedis = client
	t.Cleanup(func() {
		syncRedis = previousRedis
		_ = client.Close()
	})

	mock.ExpectQuery(`AND oid > \? AND \(LOCATE\(\?, LOWER\(status\)\) > 0\) ORDER BY oid ASC LIMIT \?`).
		WithArgs("", "已完成", syncEnqueueBatchSize).
		WillReturnRows(sqlmock.NewRows([]string{"oid", "uid", "yid", "kcname", "user", "pass", "noun", "kcid", "hid", "ddremark", "addtime", "sync_excluded_keyword", "status", "remarks", "process", "examStartTime", "examEndTime"}).
			AddRow("42", int64(5), "up-42", "course", "account", "pass", "noun", "kcid", "7", "{}", "2026-11-02 10:00:00", "", "已完成", "", "", "", ""))
	mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 1 WHERE oid = \? AND sync_queued = 0`).
		WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
	if got := syncEnqueueFinishedOrdersForRefresh(); got != 1 {
		t.Fatalf("completed order was not scheduled for its hourly refresh: %d", got)
	}
	if !enqueued {
		t.Fatalf("completed order did not reach Redis despite terminal keywords: %#v", hook.commands)
	}
}

func TestOrderSyncExclusionsSkipDirectEnqueue(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	setOrderSyncRules([]string{"7"}, 0, nil, nil, nil)
	mock.ExpectQuery("SELECT oid, uid, yid, kcname").WithArgs("42").
		WillReturnRows(sqlmock.NewRows([]string{"oid", "hid"}).AddRow("42", "7"))
	if err := EnqueueOrderSyncByOID(context.Background(), "42", 0); err != nil {
		t.Fatal(err)
	}
	// 排除货源不应修改入队标记或连接 Redis。
}

type orderSyncRedisTestHook struct {
	commands [][]interface{}
	err      error
	process  func(redis.Cmder) error
}

func (h *orderSyncRedisTestHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *orderSyncRedisTestHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error {
		if h.process != nil {
			return h.process(cmd)
		}
		return errors.New("unexpected Redis command")
	}
}
func (h *orderSyncRedisTestHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(_ context.Context, commands []redis.Cmder) error {
		for _, cmd := range commands {
			h.commands = append(h.commands, cmd.Args())
		}
		return h.err
	}
}

func TestOrderSyncExclusionsReleaseQueuedOrders(t *testing.T) {
	for _, entry := range []string{"worker", "enqueue", "requeue"} {
		t.Run(entry, func(t *testing.T) {
			orderSyncExclusionTestState(t)
			mock := xtTestDB(t)
			setOrderSyncRules([]string{"7"}, 0, nil, nil, nil)
			hook := &orderSyncRedisTestHook{}
			syncRedis = redis.NewClient(&redis.Options{Addr: "unused"})
			syncRedis.AddHook(hook)
			t.Cleanup(func() { _ = syncRedis.Close() })
			mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 0 WHERE oid = \?`).WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
			item := &OrderSyncRedisItem{Task: &OrderSyncTask{OID: "42", Hid: "7"}}
			switch entry {
			case "worker":
				syncProcessTask(item) // 必须在查询模板或访问上游之前返回。
			case "enqueue":
				if queued, err := syncEnsureEnqueuedItem(context.Background(), item); err != nil || queued {
					t.Fatalf("excluded order enqueued: queued=%v err=%v", queued, err)
				}
			case "requeue":
				if err := syncRequeueProcessingItem(context.Background(), item); err != nil {
					t.Fatal(err)
				}
			}
			want := [][]interface{}{
				{"del", syncRedisItemKey("42")}, {"lrem", syncRedisLoopKey, int64(0), "42"},
				{"lrem", syncRedisProcessingKey, int64(0), "42"}, {"del", syncCooldownKey("42")}, {"del", syncLeaseKey("42")},
			}
			if !reflect.DeepEqual(hook.commands, want) {
				t.Fatalf("queued order state not fully removed: %#v", hook.commands)
			}
		})
	}
}

func TestOrderSyncExclusionsKeepQueueFlagWhenRedisRemovalFails(t *testing.T) {
	orderSyncExclusionTestState(t)
	_ = xtTestDB(t)
	syncRedis = redis.NewClient(&redis.Options{Addr: "unused"})
	syncRedis.AddHook(&orderSyncRedisTestHook{err: errors.New("Redis unavailable")})
	t.Cleanup(func() { _ = syncRedis.Close() })
	if err := syncReleaseExcludedOrder(context.Background(), "42"); err == nil {
		t.Fatal("Redis removal failure must be reported without clearing the DB flag")
	}
}

func TestOrderSyncExclusionsRepairQueuedOrderAfterPartialCleanup(t *testing.T) {
	orderSyncExclusionTestState(t)
	mock := xtTestDB(t)
	syncRedis = redis.NewClient(&redis.Options{Addr: "unused"})
	syncRedis.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
		switch result := cmd.(type) {
		case *redis.StringCmd:
			result.SetVal("")
		case *redis.IntCmd:
			result.SetVal(0)
		case *redis.StatusCmd:
			result.SetVal("OK")
		default:
			t.Fatalf("unexpected Redis command: %v", cmd.Args())
		}
		return nil
	}})
	t.Cleanup(func() { _ = syncRedis.Close() })
	// Redis 清理成功但入队标记重置失败时，队列标记应能恢复。
	mock.ExpectQuery(`WHERE sync_queued = 1 .* AND oid > \?`).
		WithArgs("", syncEnqueueBatchSize).WillReturnRows(sqlmock.NewRows([]string{"oid"}).AddRow("42"))
	mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 0 WHERE oid = \? AND sync_queued = 1`).
		WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
	if repaired := syncRepairMissingQueuedOrders(); repaired != 1 {
		t.Fatalf("expected queued order to be repaired, repaired=%d", repaired)
	}
}
