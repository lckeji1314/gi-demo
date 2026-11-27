package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

func TestAgentUpgradeDoesNotOverwriteConcurrentSportsBalance(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT roles FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(`["role_admin"]`))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice, money, xgkf, status FROM lc_study_grade WHERE id = ? LIMIT 1")).WithArgs(int64(3)).WillReturnRows(sqlmock.NewRows([]string{"addprice", "money", "xgkf", "status"}).AddRow("0.5", "0", 0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"addprice", "money"}).AddRow("0.1", "100"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice, COALESCE(money,'0') as money, name, user FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice", "money", "name", "user"}).AddRow("1", "100", "测试用户", "test"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("user_gjmoney").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("0"))
	mock.ExpectBegin()
	// A concurrent purchase has changed 100 to 90. The stale snapshot must
	// match no rows instead of replacing the committed balance with 50.
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET addprice = ?, money = ? WHERE uid = ? AND addprice = ? AND COALESCE(money,'0') = ? LIMIT 1")).WithArgs("0.50", "50.00", int64(2), "1", "100").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	r := httptest.NewRequest(http.MethodPost, "/api/user/upgrade", strings.NewReader(`{"uid":2,"gradeId":3}`))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(1)))
	w := httptest.NewRecorder()
	agentUpgradeHandler(w, r)
	if w.Code != http.StatusBadRequest || gjson.Get(w.Body.String(), "success").Bool() {
		t.Fatalf("stale balance upgrade succeeded: %d %s", w.Code, w.Body.String())
	}
}
