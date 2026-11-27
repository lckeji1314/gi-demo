package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/redis/go-redis/v9"
)

func orderSyncTestCaches(t *testing.T) {
	t.Helper()
	previousKey := huoyuanAesKey
	_ = InitHuoyuanAesKey("order-sync-test-key")
	t.Cleanup(func() { huoyuanAesKey = previousKey })
	users, sources, templates := UserCache, HuoyuanCache, tplCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "test", time.Minute)
	HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](-1, "test", time.Minute)
	tplCache = NewRedisJSONCache[string, *ApiTemplate](-1, "test", time.Minute)
	t.Cleanup(func() { UserCache, HuoyuanCache, tplCache = users, sources, templates })
}

func expectOrderSyncUpstream(mock sqlmock.Sqlmock, url string, manual bool) {
	encryptedURL, _ := huoyuanEncrypt(url)
	source := func() {
		mock.ExpectQuery("SELECT hid, pt, name, url").WithArgs("7").
			WillReturnRows(sqlmock.NewRows([]string{"hid", "url"}).AddRow("7", encryptedURL))
	}
	template := func() {
		mock.ExpectQuery("SELECT id, hid, action, method, path, encode").WithArgs("7", "query_order").
			WillReturnRows(sqlmock.NewRows([]string{"method", "path", "encode", "resp_map_json"}).
				AddRow("GET", "/", "query", `{"success_path":"code","success_value":1,"map":{"yid":"yid","status_text":"status","process":"process","remarks":"remarks"}}`))
	}
	if manual {
		source()
		template()
	} else {
		template()
		source()
	}
}

func TestManualProgressWritesLogAndSSE(t *testing.T) {
	for _, tc := range []struct {
		name, response, oldStatus, newStatus, newProgress, log string
		update, logFailure, updateFailure                      bool
		affected                                               int64
	}{
		{name: "new progress", response: `{"code":1,"yid":"up-42","status":"学习中","process":"50%"}`, update: true, affected: 1, newProgress: "50%", log: "50%"},
		{name: "progress without order id", response: `{"code":1,"process":"50%"}`, update: true, affected: 1, newProgress: "50%", log: "50%"},
		{name: "status only", response: `{"code":1,"status":"已完成"}`, update: true, affected: 1, newStatus: "已完成", log: "状态更新为：已完成"},
		{name: "unchanged", response: `{"code":1,"yid":"up-42","status":"学习中","process":"10%"}`},
		{name: "upstream rejected", response: `{"code":-1,"msg":"订单已超6个月，停止同步"}`},
		{name: "wrong order", response: `{"code":1,"yid":"another","process":"50%"}`},
		{name: "already refunded", oldStatus: "已退款", response: `{"code":1,"process":"50%"}`},
		{name: "refunded during request", response: `{"code":1,"process":"50%"}`, update: true, affected: 0, newProgress: "50%"},
		{name: "log insert fails", response: `{"code":1,"process":"50%"}`, update: true, affected: 1, newProgress: "50%", log: "50%", logFailure: true},
		{name: "order update fails", response: `{"code":1,"process":"50%"}`, update: true, updateFailure: true, newProgress: "50%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orderSyncExclusionTestState(t)
			orderSyncTestCaches(t)
			mock := xtTestDB(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(tc.response)) }))
			defer server.Close()
			mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(2)).
				WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_admin"))
			mock.ExpectQuery("SELECT .* FROM lc_study_order WHERE oid").WithArgs("42").
				WillReturnRows(sqlmock.NewRows([]string{"uid", "yid", "hid", "status", "remarks", "process"}).AddRow(3, "up-42", "7", firstNonEmpty(tc.oldStatus, "学习中"), "10%", "10%"))
			expectOrderSyncUpstream(mock, server.URL, true)
			if tc.update {
				mock.ExpectBegin()
				update := mock.ExpectExec("UPDATE lc_study_order SET").WithArgs("up-42", firstNonEmpty(tc.newStatus, "学习中"), firstNonEmpty(tc.newProgress, "10%"), firstNonEmpty(tc.newProgress, "10%"), "", "", "42", "up-42")
				if tc.updateFailure {
					update.WillReturnError(errors.New("update failed"))
				} else {
					update.WillReturnResult(sqlmock.NewResult(0, tc.affected))
				}
				if tc.log != "" {
					insert := mock.ExpectExec("INSERT INTO lc_study_order_logs").WithArgs("42", "3", tc.log, sqlmock.AnyArg())
					if tc.logFailure {
						insert.WillReturnError(errors.New("log insert failed"))
					} else {
						insert.WillReturnResult(sqlmock.NewResult(91, 1))
					}
				}
				if tc.logFailure || tc.updateFailure {
					mock.ExpectRollback()
				} else {
					mock.ExpectCommit()
				}
			}
			var streams []string
			client := redis.NewClient(&redis.Options{Addr: "unused"})
			client.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
				if cmd.Name() != "xadd" {
					t.Fatalf("unexpected command: %v", cmd.Args())
				}
				streams = append(streams, cmd.Args()[1].(string))
				if !strings.Contains(cmd.Args()[len(cmd.Args())-1].(string), `"remarks":"`+tc.log+`"`) {
					t.Fatalf("SSE missing new progress: %v", cmd.Args())
				}
				cmd.(*redis.StringCmd).SetVal("91-0")
				return nil
			}})
			previous := redisClients[RedisDBLogStream]
			redisClients[RedisDBLogStream] = client
			t.Cleanup(func() { redisClients[RedisDBLogStream] = previous; _ = client.Close() })
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"oid":"42"}`))
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			w := httptest.NewRecorder()
			updateProgressHandler(w, r)
			var want []string
			if tc.log != "" && !tc.logFailure {
				want = []string{orderLogStreamAllPrefix, orderLogStreamUIDPrefix + "3", orderLogStreamOIDPrefix + "42"}
			}
			if !reflect.DeepEqual(streams, want) {
				t.Fatalf("unexpected SSE streams: got %v want %v; response=%s", streams, want, w.Body.String())
			}
			if (tc.logFailure || tc.updateFailure) && !strings.Contains(w.Body.String(), "保存订单进度和日志失败") {
				t.Fatalf("database failure reported as success: %s", w.Body.String())
			}
		})
	}
}

func TestRefreshRequeuesOrderForProgressSync(t *testing.T) {
	for _, entry := range []string{"后台", "API", "商城"} {
		t.Run(entry, func(t *testing.T) {
			orderSyncExclusionTestState(t)
			orderSyncTestCaches(t)
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"code":1,"msg":"补刷成功"}`))
			}))
			defer server.Close()
			url, _ := huoyuanEncrypt(server.URL)
			user, _ := huoyuanEncrypt("source-user")
			pass, _ := huoyuanEncrypt("source-pass")

			mock.ExpectQuery("SELECT oid, hid, .* FROM lc_study_order WHERE oid").WithArgs("42").
				WillReturnRows(sqlmock.NewRows([]string{"oid", "hid", "uid", "user", "school", "kcname", "noun", "kcid", "yid", "dockstatus", "bsnum", "ddremark"}).
					AddRow("42", "7", int64(5), "account", "school", "course", "noun", "kcid", "up-42", "1", "0", "{}"))
			mock.ExpectQuery("SELECT hid, pt, name, url, user, pass, status FROM lc_study_huoyuan").WithArgs("7").
				WillReturnRows(sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"}).
					AddRow("7", "pt", "source", url, user, pass, 1))
			mock.ExpectQuery("SELECT id, hid, action, method, path, encode").WithArgs("7", "refresh_order").
				WillReturnRows(sqlmock.NewRows([]string{"id", "hid", "action", "method", "path", "encode", "params_json", "headers_json", "resp_map_json", "success_rule", "timeout_ms", "retry", "enabled"}).
					AddRow(1, "7", "refresh_order", "POST", "/refresh", "json", "{}", "{}", `{"success_path":"code","success_value":1}`, "", nil, 0, true))
			mock.ExpectExec("UPDATE lc_study_order SET status = '补刷中', bsnum = \\?, sync_queued = 0, sync_excluded_keyword = '' WHERE oid = \\?").
				WithArgs(int64(1), "42").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT oid, uid, yid, kcname").WithArgs("42").
				WillReturnRows(sqlmock.NewRows([]string{"oid", "uid", "yid", "kcname", "user", "pass", "noun", "kcid", "hid", "ddremark", "addtime", "sync_excluded_keyword", "status", "remarks", "process", "examStartTime", "examEndTime"}).
					AddRow("42", int64(5), "up-42", "course", "account", "pass", "noun", "kcid", "7", "{}", "2026-11-02 10:00:00", "", "补刷中", "", "", "", ""))
			mock.ExpectExec("UPDATE lc_study_order SET sync_queued = 1 WHERE oid = \\? AND sync_queued = 0").
				WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 0)) // 回填已抢先设为 1，仍须重建快照。
			mock.ExpectQuery("SELECT COALESCE\\(money,0\\) as money FROM lc_study_user WHERE uid = \\? LIMIT 1").WithArgs(int64(5)).
				WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("10.00"))

			var enqueued bool
			hook := &orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
				switch cmd.Name() {
				case "evalsha":
					enqueued = true
					raw := cmd.Args()[5].([]byte)
					if !strings.Contains(string(raw), `"status":"补刷中"`) {
						t.Fatalf("supplement enqueued with stale state: %s", raw)
					}
					cmd.(*redis.Cmd).SetVal(int64(1))
					return nil
				default:
					return errors.New("unexpected Redis command")
				}
			}}
			previousRedis := syncRedis
			client := redis.NewClient(&redis.Options{Addr: "unused"})
			syncRedis = client
			client.AddHook(hook)
			t.Cleanup(func() {
				syncRedis = previousRedis
				_ = client.Close()
			})

			if entry == "后台" {
				if ok, message := doRefreshOrder("42"); !ok {
					t.Fatalf("supplement failed: %s", message)
				}
			} else {
				body, contentType := `{"id":"42"}`, "application/json"
				if entry == "API" {
					body, contentType = "oid=42", "application/x-www-form-urlencoded"
				}
				r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
				r.Header.Set("Content-Type", contentType)
				r = r.WithContext(context.WithValue(r.Context(), "userID", int64(5)))
				w := httptest.NewRecorder()
				if entry == "API" {
					apiRefreshOrderHandler(w, r)
				} else {
					mallRefreshOrderHandler(w, r)
				}
				if !strings.Contains(w.Body.String(), "补刷成功") {
					t.Fatalf("supplement failed: %s", w.Body.String())
				}
			}
			if !enqueued || len(hook.commands) != 5 {
				t.Fatalf("supplement must clear the old snapshot and cooldown before enqueuing: enqueued=%v, cleanup=%v", enqueued, hook.commands)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("supplement did not immediately enqueue the order for progress sync: %v", err)
			}
		})
	}
}

func TestStaleTerminalSyncResultKeepsSupplementQueue(t *testing.T) {
	orderSyncExclusionTestState(t)
	setOrderSyncRules(nil, 0, nil, []string{"已完成", "异常"}, nil)
	mock := xtTestDB(t)
	// 查询完成后才补刷：只有状态仍等于查询开始时的旧值才能写回。
	mock.ExpectExec(`status=CASE WHEN oid = \? AND COALESCE\(status,''\) = \? THEN VALUES\(status\) ELSE status END`).
		WithArgs("42", "up-42", "已完成", "", "", "", "", "42", "已完成").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COALESCE\\(status,''\\) FROM lc_study_order WHERE oid = \\? FOR UPDATE").WithArgs("42").
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("补刷中"))
	mock.ExpectCommit()

	hook := &orderSyncRedisTestHook{}
	previousRedis := syncRedis
	client := redis.NewClient(&redis.Options{Addr: "unused"})
	syncRedis = client
	client.AddHook(hook)
	t.Cleanup(func() {
		syncRedis = previousRedis
		_ = client.Close()
	})

	previousBuf := syncBatchBuf
	t.Cleanup(func() { syncBatchBuf = previousBuf })
	syncBatchBuf = []*OrderSyncPayload{{
		OID:       "42",
		Yid:       "up-42",
		Status:    "已完成",
		OldStatus: "已完成",
		IsChanged: true,
		Requeue:   true,
		Task:      &OrderSyncTask{OID: "42", Status: "已完成"},
	}}
	syncFlushBatch()

	if len(hook.commands) < 2 || hook.commands[1][0] != "set" {
		t.Fatalf("stale terminal result removed or failed to refresh the supplement queue item: %#v", hook.commands)
	}
	raw, ok := hook.commands[1][2].([]byte)
	if !ok || !strings.Contains(string(raw), `"status":"补刷中"`) {
		t.Fatalf("requeued item retained the stale terminal status: %#v", hook.commands[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("stale terminal result was not checked against the current order status: %v", err)
	}
}

func TestCompletedOrderHourlyRefreshQueriesUpstream(t *testing.T) {
	for _, status := range []string{"已完成", "进行中"} {
		t.Run(status, func(t *testing.T) {
			orderSyncExclusionTestState(t)
			orderSyncTestCaches(t)
			setOrderSyncRules(nil, 0, nil, []string{"异常"}, []string{"已完成"})
			mock := xtTestDB(t)
			queried := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				queried = true
				_, _ = w.Write([]byte(`{"code":1,"yid":"up-42","status":"` + status + `"}`))
			}))
			defer server.Close()
			expectOrderSyncUpstream(mock, server.URL, false)
			previousChan := syncDBChan
			syncDBChan = make(chan *OrderSyncPayload, 1)
			t.Cleanup(func() { syncDBChan = previousChan })
			hook := &orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
				cmd.(*redis.StatusCmd).SetVal("OK")
				return nil
			}}
			client := redis.NewClient(&redis.Options{Addr: "unused"})
			client.AddHook(hook)
			syncRedis = client
			t.Cleanup(func() { _ = client.Close() })
			item := syncBuildRedisItemFromRow(&syncOrderDBRow{OID: "42", Hid: "7", Yid: "up-42", Status: "已完成"})
			item.Task.FinishedRefresh = true
			syncProcessTask(item)
			if !queried || len(syncDBChan) != 1 {
				t.Fatal("hourly refresh was blocked before querying upstream")
			}
			payload := <-syncDBChan
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT COALESCE\(status,''\) FROM lc_study_order WHERE oid = \? FOR UPDATE`).WithArgs("42").
				WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(status))
			if status == "已完成" {
				mock.ExpectExec(`UPDATE lc_study_order SET sync_queued = 0 WHERE oid = \?`).WithArgs("42").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			syncFinishLoopPayload(payload)
			requeued := false
			for _, command := range hook.commands {
				if command[0] == "lpush" {
					requeued = true
				}
			}
			if requeued != (status == "进行中") || (requeued && payload.Task.FinishedRefresh) {
				t.Fatalf("hourly refresh returned %q, unexpected regular requeue=%v", status, requeued)
			}
		})
	}
}
