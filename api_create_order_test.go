package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func TestAPICreateOrderInitializesRemarks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		courses []string
		ids     []string
		config  string
	}{
		{name: "single_course_without_config", courses: []string{"课程一"}, ids: []string{"101"}},
		{name: "multiple_courses_with_config", courses: []string{"课程一", "课程二"}, ids: []string{"101", "102"}, config: `{"remark":"仅必修","proxyIp":"北京"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			product := matchJobTestCaches(t, "", 1000)
			previousQueue := logQueue
			logQueue = make(chan LogEntry, 1)
			t.Cleanup(func() { logQueue = previousQueue })

			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).
				WithArgs("api_xd").WillReturnRows(sqlmock.NewRows([]string{"config_value"}))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1")).
				WithArgs(matchJobTestUID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("100"))
			mock.ExpectBegin()
			for i, course := range tc.courses {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT oid FROM lc_study_order WHERE noun = ? AND school = ? AND `user` = ? AND `pass` = ? AND kcid = ? AND kcname = ? AND hid = ?"+orderDuplicateActiveSQL+" LIMIT 1")).
					WithArgs(product.Class.Noun, "测试学校", "fixture-account", matchJobTestPassword, tc.ids[i], course, int64(0)).
					WillReturnRows(sqlmock.NewRows([]string{"oid"}))
				// remarks has no database default. Every inserted course must explicitly
				// initialize it while preserving the caller's config in ddremark.
				mock.ExpectExec(regexp.QuoteMeta("INSERT INTO lc_study_order (oid, uid, cid, fenlei, hid, ptname, school, `user`, `pass`, kcid, kcname, cost, noun, addtime, dockstatus, remarks, ddremark) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")).
					WithArgs(sqlmock.AnyArg(), matchJobTestUID, product.Class.Cid, int64(0), int64(0), product.Class.Name, "测试学校", "fixture-account", matchJobTestPassword, tc.ids[i], course, "0.8752", product.Class.Noun, sqlmock.AnyArg(), "99", "", tc.config).
					WillReturnResult(sqlmock.NewResult(0, 1))
			}
			total := product.UnitPrice.Mul(decimal.NewFromInt(int64(len(tc.courses))))
			remaining := decimal.NewFromInt(100).Sub(total)
			mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?")).
				WithArgs(total.String(), matchJobTestUID, total.String()).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT money FROM lc_study_user WHERE uid = ?")).
				WithArgs(matchJobTestUID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow(remaining.String()))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = 'hb_name' LIMIT 1")).
				WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("元"))
			mock.ExpectCommit()

			form := url.Values{
				"platform": {"6546"}, "school": {"测试学校"}, "user": {"fixture-account"}, "pass": {matchJobTestPassword},
				"kcname": {strings.Join(tc.courses, ",")}, "kcid": {strings.Join(tc.ids, ",")},
			}
			if tc.config != "" {
				form.Set("config", tc.config)
			}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/createOrder", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r = r.WithContext(context.WithValue(r.Context(), "userID", matchJobTestUID))
			w := httptest.NewRecorder()
			apiCreateOrderHandler(w, r)
			if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "code").Int() != 1 || gjson.Get(w.Body.String(), "id").String() == "" {
				t.Fatalf("order creation failed: status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}
