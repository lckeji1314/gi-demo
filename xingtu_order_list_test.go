package main

import (
	"context"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

func TestXingtuOrderListUIDScope(t *testing.T) {
	for _, tc := range []struct {
		name, roles, query, where string
		args                      []driver.Value
		status                    int
	}{
		{"admin all", "role_admin", "", "1=1", nil, http.StatusOK},
		{"admin uid and filters", "role_admin", "?uid=42&keyword=student&project_id=1&status=3&page=2&pageSize=10", "o.uid=? AND (CAST(o.id AS CHAR)=? OR o.account LIKE ? OR o.school LIKE ?) AND o.project_id=? AND o.status=?", []driver.Value{int64(42), "student", "%student%", "%student%", "1", "3"}, http.StatusOK},
		{"user cannot switch uid", "role_user", "?uid=42", "o.uid=?", []driver.Value{int64(2)}, http.StatusOK},
		{"similar role is not admin", "role_admin_readonly", "?uid=42", "o.uid=?", []driver.Value{int64(2)}, http.StatusOK},
		{"invalid uid", "role_admin", "?uid=abc", "", nil, http.StatusBadRequest},
		{"negative uid", "role_admin", "?uid=-1", "", nil, http.StatusBadRequest},
		{"zero uid", "role_admin", "?uid=0", "", nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			previous := UserCache
			UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "xingtu-list-user-test", time.Minute)
			t.Cleanup(func() { UserCache = previous })
			mock.ExpectQuery("SELECT name, avatar, roles, permissions, active, .* FROM lc_study_user WHERE uid = ").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(tc.roles))
			r := httptest.NewRequest(http.MethodGet, "/xingtu/orders"+tc.query, nil)
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			if tc.status == http.StatusOK {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_xt_order o WHERE " + tc.where)).WithArgs(tc.args...).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				page, size := xtPagination(r)
				args := append(append([]driver.Value{}, tc.args...), size, (page-1)*size)
				mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect + " WHERE " + tc.where + " ORDER BY o.id DESC LIMIT ? OFFSET ?")).WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			}
			w := httptest.NewRecorder()
			xtOrdersHandler(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.status == http.StatusOK && !gjson.Get(w.Body.String(), "data.records").IsArray() {
				t.Fatalf("missing records: %s", w.Body.String())
			}
		})
	}
}
