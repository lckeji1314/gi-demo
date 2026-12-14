package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

func callAdminBalanceEdit(t *testing.T, body string) (int, gjson.Result) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/agent/user/update", strings.NewReader(body))
	w := httptest.NewRecorder()
	updateUserHandler(w, req.WithContext(context.WithValue(req.Context(), "userID", int64(1))))
	return w.Code, gjson.Parse(w.Body.String())
}

func adminBalanceTestDB(t *testing.T, balance string) sqlmock.Sqlmock {
	t.Helper()
	mock := xtTestDB(t)
	prevCache := UserCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "admin-balance-test", time.Minute)
	t.Cleanup(func() { UserCache = prevCache })
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT money, roles, active, ip_address FROM lc_study_user WHERE uid = \? FOR UPDATE`).WithArgs(42).
		WillReturnRows(sqlmock.NewRows([]string{"money", "roles", "active", "ip_address"}).AddRow(balance, "role_user", "1", ""))
	return mock
}

func TestAdminUserBalanceAdjustment(t *testing.T) {
	for _, tc := range []struct{ mode, amount, after, delta, title string }{
		{"add", "0.0001", "100.0002", "0.0001", "加款"},
		{"subtract", "12.56", "87.4401", "-12.5600", "扣款"},
		{"set", "0", "0.0000", "-100.0001", "扣款"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			mock := adminBalanceTestDB(t, "100.0001")
			mock.ExpectExec("UPDATE lc_study_user SET `name` = \\?, `money` = \\? WHERE uid = \\?").WithArgs("代理", tc.after, 42).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO lc_study_logs`).WithArgs(42, tc.title, "管理员1调整余额：100.0001 → "+tc.after, tc.delta, tc.after).WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectCommit()
			code, out := callAdminBalanceEdit(t, `{"uid":42,"fields":{"name":"代理"},"balanceAdjustment":{"mode":"`+tc.mode+`","amount":"`+tc.amount+`","expectedBalance":"100.0001"}}`)
			if code != 200 || out.Get("data.money").String() != tc.after {
				t.Fatalf("adjustment failed: %d %s", code, out.Raw)
			}
		})
	}
}

func TestAdminUserBalanceRejectsStaleOrInvalidChange(t *testing.T) {
	for _, tc := range []struct {
		mode, amount, balance string
		code                  int
	}{
		{"add", "1", "11", 409}, {"set", "10", "11", 409}, {"subtract", "10.0001", "10", 400}, {"add", "999999.9999", "10", 400},
	} {
		t.Run(tc.mode+tc.amount, func(t *testing.T) {
			mock := adminBalanceTestDB(t, tc.balance)
			mock.ExpectRollback()
			code, _ := callAdminBalanceEdit(t, `{"uid":42,"balanceAdjustment":{"mode":"`+tc.mode+`","amount":"`+tc.amount+`","expectedBalance":"10.0000"}}`)
			if code != tc.code {
				t.Fatalf("want %d, got %d", tc.code, code)
			}
		})
	}
	for _, body := range []string{
		`{"uid":42,"balanceAdjustment":{"mode":"subtract","amount":"-1","expectedBalance":"10"}}`,
		`{"uid":42,"balanceAdjustment":{"mode":"add","amount":"0","expectedBalance":"10"}}`,
		`{"uid":42,"balanceAdjustment":{"mode":"add","amount":"0.00001","expectedBalance":"10"}}`,
		`{"uid":42,"balanceAdjustment":{"mode":"add","amount":"1e2","expectedBalance":"10"}}`,
		`{"uid":42,"balanceAdjustment":{"mode":"other","amount":"2","expectedBalance":"10"}}`,
		`{"uid":42,"balanceAdjustment":{"mode":"add","amount":"1"}}`,
		`{"uid":42,"fields":{"money":"100"},"balanceAdjustment":{"mode":"add","amount":"2","expectedBalance":"10"}}`,
	} {
		if code, _ := callAdminBalanceEdit(t, body); code != 400 {
			t.Fatalf("want rejection, got %d for %s", code, body)
		}
	}
}

func TestAdminUserBalanceLedgerFailureRollsBack(t *testing.T) {
	mock := adminBalanceTestDB(t, "20")
	mock.ExpectExec("UPDATE lc_study_user SET `money` = \\? WHERE uid = \\?").WithArgs("21.0000", 42).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO lc_study_logs`).WillReturnError(errors.New("ledger unavailable"))
	mock.ExpectRollback()
	code, out := callAdminBalanceEdit(t, `{"uid":42,"balanceAdjustment":{"mode":"add","amount":"1","expectedBalance":"20"}}`)
	if code != 500 || out.Get("success").Bool() {
		t.Fatalf("ledger failure reported success: %d %s", code, out.Raw)
	}
}
