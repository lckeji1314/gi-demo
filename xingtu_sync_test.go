package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestXingtuScheduledRunLogsOutcome(t *testing.T) {
	for _, scenario := range []string{"missing_source", "empty_batch", "query_failed"} {
		t.Run(scenario, func(t *testing.T) {
			mock := xtTestDB(t)
			core, logs := observer.New(zap.InfoLevel)
			previousLog, previousCursor, previousCache := SyncLog, xtSyncCursor, HuoyuanCache
			SyncLog, xtSyncCursor = zap.New(core).Sugar(), 0
			HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](-1, "xingtu-sync-test", time.Minute)
			t.Cleanup(func() { SyncLog, xtSyncCursor, HuoyuanCache = previousLog, previousCursor, previousCache })
			mock.ExpectQuery("SELECT id, is_enabled, cron_expression FROM lc_study_sync_task").
				WithArgs("xingtu_sync").WillReturnRows(sqlmock.NewRows([]string{"id", "is_enabled", "cron_expression"}).AddRow(42, true, "0 */10 * * * *"))
			if scenario == "missing_source" {
				mock.ExpectQuery("SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan").WithArgs("星途").
					WillReturnRows(sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"}))
			} else {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Error("empty/error batch must not contact upstream")
					w.WriteHeader(http.StatusInternalServerError)
				}))
				t.Cleanup(server.Close)
				sourceID := xtReplyTestSource(t, mock, server)
				query := mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order o WHERE source_id=\\?").WithArgs(sourceID, int64(0))
				if scenario == "query_failed" {
					query.WillReturnError(errors.New("database unavailable"))
				} else {
					query.WillReturnRows(sqlmock.NewRows([]string{"id"}))
				}
			}
			mock.ExpectExec("UPDATE lc_study_sync_task SET last_run_time = NOW\\(\\) WHERE id = \\?").WithArgs(int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
			scheduler := NewDBTaskScheduler("xingtu_sync", "星途运动同步", time.Minute, func(int64) { runXingtuSync(context.Background()) })
			// Register the real Cron job, then invoke its callback without waiting ten minutes.
			scheduler.check()
			scheduler.cron.Stop()
			t.Cleanup(scheduler.Stop)
			if logs.Len() != 1 {
				t.Fatalf("expected registration log, got %d entries", logs.Len())
			}
			scheduler.runSafely()
			entries := logs.FilterField(zap.String("task_type", "xingtu_sync"))
			if entries.Len() <= 1 {
				t.Fatalf("task executed and last_run_time updated, but only registration log remains (%d entries)", entries.Len())
			}
			if scenario != "empty_batch" && entries.FilterLevelExact(zap.ErrorLevel).Len() == 0 {
				t.Fatal("failed sync must explain the failure in task logs")
			}
			if scenario == "empty_batch" && entries.FilterMessageSnippet("无待同步订单").Len() == 0 {
				t.Fatal("empty batch must be visible in task logs")
			}
		})
	}
}
