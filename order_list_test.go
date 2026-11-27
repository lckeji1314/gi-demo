package main

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

func TestOrderListDoesNotReloadCatalogForMissingClasses(t *testing.T) {
	const pageSize = 20
	catalogReads := 0
	conn, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		if strings.Contains(actual, "FROM lc_study_class ORDER BY sort DESC") {
			catalogReads++
		}
		return sqlmock.QueryMatcherRegexp.Match(expected, actual)
	})))
	if err != nil {
		t.Fatal(err)
	}
	previousDB, previousUsers, previousClasses, previousClassList := db, UserCache, ClassCache, ClassListCache
	db = &loggedDB{DB: sqlx.NewDb(conn, "mysql")}
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "order-list-users-test", time.Minute)
	ClassCache = NewRedisJSONCache[string, *ClassCacheItem](-1, "order-list-classes-test", time.Minute)
	ClassListCache = NewRedisJSONCache[string, []*ClassCacheItem](-1, "order-list-catalog-test", time.Minute)
	t.Cleanup(func() {
		db, UserCache, ClassCache, ClassListCache = previousDB, previousUsers, previousClasses, previousClassList
		_ = conn.Close()
	})

	mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_admin"))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM lc_study_order o WHERE 1=1 AND o.dockstatus != \\?").WithArgs("8").
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(27820))
	rows := sqlmock.NewRows([]string{"oid", "uid", "cid"})
	for i := 0; i < pageSize; i++ {
		rows.AddRow(fmt.Sprintf("%d", 100-i), 2, 9001)
	}
	mock.ExpectQuery("SELECT .*FROM lc_study_order").WithArgs("8", 27800, pageSize).WillReturnRows(rows)
	// 这些可选探针允许旧实现完成整个真实请求，再以实际重建次数判定失败。
	// 不检查未消费的探针；响应断言确保用户、总数和分页查询都已执行。
	for i := 0; i < pageSize; i++ {
		mock.ExpectQuery("SELECT cid, sort, name,.*FROM lc_study_class ORDER BY sort DESC").
			WillReturnRows(sqlmock.NewRows([]string{"cid"}))
	}

	r := httptest.NewRequest(http.MethodGet, "/api/order/list?page=1391&pageSize=20", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	getOrderListHandler(w, r)
	response := gjson.Parse(w.Body.String())
	if w.Code != http.StatusOK || !response.Get("success").Bool() || response.Get("data.total").Int() != 27820 || response.Get("data.records.#").Int() != pageSize {
		t.Fatalf("list request failed: %s", w.Body.String())
	}
	if response.Get("data.records.0.oid").String() != "100" || response.Get("data.records.19.oid").String() != "81" {
		t.Fatalf("page ordering changed: %s", w.Body.String())
	}
	if catalogReads != 0 {
		t.Fatalf("20 historical orders with a missing class triggered %d full catalog reloads; list must not rebuild the catalog", catalogReads)
	}
}

func orderListTestCaches(t *testing.T) {
	t.Helper()
	previousUsers, previousClasses, previousClassList := UserCache, ClassCache, ClassListCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "order-list-users-test", time.Minute)
	ClassCache = NewRedisJSONCache[string, *ClassCacheItem](-1, "order-list-classes-test", time.Minute)
	ClassListCache = NewRedisJSONCache[string, []*ClassCacheItem](-1, "order-list-catalog-test", time.Minute)
	t.Cleanup(func() { UserCache, ClassCache, ClassListCache = previousUsers, previousClasses, previousClassList })
}

func callOrderList(t *testing.T, url string) gjson.Result {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, url, nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	getOrderListHandler(w, r)
	response := gjson.Parse(w.Body.String())
	if w.Code != http.StatusOK || !response.Get("success").Bool() {
		t.Fatalf("list request failed: %s", w.Body.String())
	}
	return response.Get("data")
}

func TestOrderListKeepsClassOptionsAndHistoricalRemarks(t *testing.T) {
	mock := xtTestDB(t)
	orderListTestCaches(t)
	mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_admin"))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM lc_study_order").WithArgs("8").
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(2))
	rows := sqlmock.NewRows([]string{"oid", "uid", "cid", "remarks", "ddremark", "class_cid", "class_remarks", "can_modify_pwd", "can_view_log", "can_pause_order", "set_cycle", "set_score", "set_duration"}).
		AddRow("102", 2, 7, "订单进度", `{"mode":"fast"}`, 7, `[{"value":"mode","label":"服务方式","option_items":[{"flag_id":"fast","label":"加急"}]}]`, 1, 0, 1, 1, 0, 1).
		AddRow("101", 2, 9001, "历史订单进度", `{"legacy":"旧备注"}`, nil, "", 0, 0, 0, 0, 0, 0)
	mock.ExpectQuery("SELECT .*LEFT JOIN lc_study_class .* ORDER BY o.oid DESC$").WithArgs("8", 0, 20).WillReturnRows(rows)
	data := callOrderList(t, "/api/order/list?page=1&pageSize=20")
	if data.Get("records.#").Int() != 2 || data.Get("total").Int() != 2 {
		t.Fatalf("missing classes must not remove historical orders: %s", data.Raw)
	}
	for field, expected := range map[string]int64{"can_modify_pwd": 1, "can_view_log": 0, "can_pause_order": 1, "set_cycle": 1, "set_score": 0, "set_duration": 1} {
		if value := data.Get("records.0." + field); !value.Exists() || value.Int() != expected {
			t.Errorf("class option %s changed: %s", field, data.Raw)
		}
		if data.Get("records.1." + field).Exists() {
			t.Errorf("deleted class unexpectedly supplies %s", field)
		}
	}
	if data.Get("records.0.remarks").String() != "订单进度" || data.Get("records.0.remark_items.0.label").String() != "服务方式" || data.Get("records.0.remark_items.0.value").String() != "加急" {
		t.Fatalf("class-based remark rendering changed: %s", data.Raw)
	}
	if data.Get("records.1.remark_items.0.label").String() != "legacy" || data.Get("records.1.remark_items.0.value").String() != "旧备注" {
		t.Fatalf("historical remark was lost: %s", data.Raw)
	}
}

func TestOrderListScopesFiltersBeforePagination(t *testing.T) {
	for _, role := range []string{"role_admin", "role_user", "role_admin_readonly"} {
		for _, page := range []int{2, 3} {
			t.Run(fmt.Sprintf("%s/page%d", role, page), func(t *testing.T) {
				mock := xtTestDB(t)
				orderListTestCaches(t)
				mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(2)).
					WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(role))
				where := "1=1 AND o.cid = ? AND o.uid = ? AND o.`user` LIKE ? AND o.dockstatus = ? AND DATE(o.addtime) >= ? AND DATE(o.addtime) <= ?"
				args := []driver.Value{"7", "2", "%student%", "1", "2026-10-01", "2026-10-27"}
				if role != "role_admin" {
					where += " AND o.uid = ?"
					args = append(args, int64(2))
				}
				where += " AND o.dockstatus != ?"
				args = append(args, "8")
				mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM lc_study_order o WHERE " + where)).WithArgs(args...).
					WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(23))
				rows := sqlmock.NewRows([]string{"oid", "uid", "cid"})
				if page == 2 {
					rows.AddRow("103", 2, 0).AddRow("102", 2, 0).AddRow("101", 2, 0)
				}
				// 权限和筛选必须在取分页订单号之前执行；外层排序保持原倒序。
				pageQuery := "SELECT .*" + regexp.QuoteMeta("FROM (SELECT o.oid FROM lc_study_order o WHERE "+where+" ORDER BY o.oid DESC LIMIT ?, ?) page") + ".* ORDER BY o.oid DESC$"
				mock.ExpectQuery(pageQuery).WithArgs(append(args, (page-1)*20, 20)...).WillReturnRows(rows)
				data := callOrderList(t, fmt.Sprintf("/api/order/list?page=%d&pageSize=20&cid=7&uid=2&user=student&dockstatus=1&startDate=2026-10-01&endDate=2026-10-27", page))
				if data.Get("total").Int() != 23 {
					t.Fatalf("pagination total changed: %s", data.Raw)
				}
				if page == 2 {
					if data.Get("records.#").Int() != 3 || data.Get("records.0.oid").String() != "103" || data.Get("records.2.oid").String() != "101" {
						t.Fatalf("partial last page changed: %s", data.Raw)
					}
				} else if data.Get("records").Raw != "[]" {
					t.Fatalf("out-of-range page must remain empty: %s", data.Raw)
				}
			})
		}
	}
}
