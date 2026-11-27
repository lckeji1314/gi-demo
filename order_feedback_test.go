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

func TestHasPendingOrderFeedbackIncludesMatchingAccountCourseOrders(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta(pendingOrderFeedbackQuery)).
		WithArgs("current-order", "current-order").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))

	pending, err := hasPendingOrderFeedback("current-order")
	if err != nil {
		t.Fatalf("checking pending feedback failed: %v", err)
	}
	if !pending {
		t.Fatal("expected a pending ticket on an order with matching account, password, and cid")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackHandlerBlocksWhenMatchingAccountHasPendingTicket(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT uid, IFNULL(hid, '') AS hid, IFNULL(yid, '') AS yid FROM lc_study_order WHERE oid = ? LIMIT 1")).
		WithArgs("123").WillReturnRows(sqlmock.NewRows([]string{"uid", "hid", "yid"}).AddRow(2, "1", "upstream-order"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM lc_study_order WHERE oid = ? AND addtime > DATE_SUB(NOW(), INTERVAL 1 HOUR)")).
		WithArgs("123").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(pendingOrderFeedbackQuery)).
		WithArgs("123", "123").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))

	r := httptest.NewRequest(http.MethodPost, "/order/list/feedback", strings.NewReader(`{"oid":"123","title":"订单反馈","content":"这是一个有效反馈"}`))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	feedbackHandler(w, r)

	if w.Code != http.StatusBadRequest || gjson.GetBytes(w.Body.Bytes(), "message").String() != "当前账号存在未回复工单，请等待回复后再提交" {
		t.Fatalf("pending feedback was not blocked with the expected message: %s", w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackHandlerRejectsOrderOwnedByAnotherUser(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT uid, IFNULL(hid, '') AS hid, IFNULL(yid, '') AS yid FROM lc_study_order WHERE oid = ? LIMIT 1")).
		WithArgs("123").WillReturnRows(sqlmock.NewRows([]string{"uid", "hid", "yid"}).AddRow(3, "1", "upstream-order"))

	r := httptest.NewRequest(http.MethodPost, "/order/list/feedback", strings.NewReader(`{"oid":"123","title":"订单反馈","content":"这是一个有效反馈"}`))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	feedbackHandler(w, r)

	if w.Code != http.StatusForbidden || gjson.GetBytes(w.Body.Bytes(), "message").String() != "订单不存在或无权访问" {
		t.Fatalf("foreign order was not rejected: %s", w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
