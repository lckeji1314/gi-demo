package main

import (
	"context"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type cancelAfterLogFlush struct {
	*httptest.ResponseRecorder
	cancel  context.CancelFunc
	flushes int
}

func (w *cancelAfterLogFlush) Flush() {
	w.ResponseRecorder.Flush()
	w.flushes++
	if w.flushes == 2 {
		w.cancel()
	}
}

func TestLocalLogStreamReadsQueryCredentials(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/queryLocalLogStream?uid=dock-user&key=dock-key&oid=42", nil)
	uid, key := extractDockCredentials(httptest.NewRecorder(), r)
	if uid != "dock-user" || key != "dock-key" {
		t.Fatalf("GET credentials not found: uid=%q key=%q", uid, key)
	}
}

func TestLocalLogStreamOrderScope(t *testing.T) {
	for _, tc := range []struct {
		name  string
		role  string
		owner int64
		allow bool
	}{
		{name: "owner", role: "role_user", owner: 2, allow: true},
		{name: "another user", role: "role_user", owner: 3},
		{name: "similar admin role", role: "role_admin_readonly", owner: 3},
		{name: "admin", role: "role_admin", owner: 3, allow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			previousCache := UserCache
			UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "local-log-stream-test", time.Minute)
			t.Cleanup(func() { UserCache = previousCache })
			mock.ExpectQuery(regexp.QuoteMeta("SELECT uid FROM lc_study_order WHERE oid = ? LIMIT 1")).
				WithArgs("42").WillReturnRows(sqlmock.NewRows([]string{"uid"}).AddRow(tc.owner))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT name, avatar, roles, permissions, active, user, money, money2, addprice, ip_address, google2fa_secret, yqm, yqprice, notice, tuisongtoken, `dock_key`, `dock_uid`, tongzhi FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(2)).WillReturnRows(
				sqlmock.NewRows([]string{"name", "avatar", "roles", "permissions", "active", "user", "money", "money2", "addprice", "ip_address", "google2fa_secret", "yqm", "yqprice", "notice", "tuisongtoken", "dock_key", "dock_uid", "tongzhi"}).
					AddRow("测试用户", "", tc.role, "", 1, "user", "0", "0", "1", "", "", "", "", "", "", "", "", ""))
			if tc.allow {
				query := "SELECT id, oid, uid, remarks, created_at FROM lc_study_order_logs WHERE oid = ?"
				args := []driver.Value{"42"}
				if tc.role != "role_admin" {
					query += " AND uid = ?"
					args = append(args, "2")
				}
				query += " AND id > ? ORDER BY id ASC LIMIT ?"
				args = append(args, int64(0), orderLogSSEPageSize)
				mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(args...).WillReturnRows(
					sqlmock.NewRows([]string{"id", "oid", "uid", "remarks", "created_at"}).
						AddRow(12, "42", "2", "本站日志", "2026-10-16 12:30:00"))
			}

			ctx, cancel := context.WithCancel(context.WithValue(context.Background(), "userID", int64(2)))
			defer cancel()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/queryLocalLogStream?oid=42", nil).WithContext(ctx)
			w := &cancelAfterLogFlush{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
			apiQueryLocalLogStreamHandler(w, r)
			if tc.allow {
				if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(w.Body.String(), "本站日志") {
					t.Fatalf("expected local SSE log, got %s", w.Body.String())
				}
			} else if strings.Contains(w.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(w.Body.String(), "权限不足") {
				t.Fatalf("unauthorized stream accepted: %s", w.Body.String())
			}
		})
	}
}

func TestLocalLogStreamRequiresOID(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/queryLocalLogStream", nil)
	w := httptest.NewRecorder()
	apiQueryLocalLogStreamHandler(w, r)
	if !strings.Contains(w.Body.String(), "订单ID不能为空") || strings.Contains(w.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("missing oid accepted: %s", w.Body.String())
	}
}
