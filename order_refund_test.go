package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

const batchRefundTestOID = "567749248704057344"

func batchRefundTestDB(t *testing.T) sqlmock.Sqlmock {
	t.Helper()
	mock := xtTestDB(t)
	previousConfig, previousPush := configCache, pushChan
	configCache = NewRedisJSONCache[string, string](-1, "batch-refund-test", time.Minute)
	pushChan = make(chan PushTask, 1)
	t.Cleanup(func() { configCache, pushChan = previousConfig, previousPush })
	return mock
}

func expectBatchRefundLock(mock sqlmock.Sqlmock, dockStatus string) {
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT oid, uid, cost, dockstatus FROM lc_study_order WHERE oid = ? LIMIT 1 FOR UPDATE")).
		WithArgs(batchRefundTestOID).WillReturnRows(sqlmock.NewRows([]string{"oid", "uid", "cost", "dockstatus"}).AddRow(batchRefundTestOID, 2, 12.50, dockStatus))
}

func expectBatchRefundCredit(mock sqlmock.Sqlmock, balanceErr, ledgerErr error) {
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_order SET status = '已退款', dockstatus = '4' WHERE oid = ? AND dockstatus <> '4'")).
		WithArgs(batchRefundTestOID).WillReturnResult(sqlmock.NewResult(0, 1))
	balance := mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money = money + ? WHERE uid = ?")).WithArgs("12.50", int64(2))
	if balanceErr != nil {
		balance.WillReturnError(balanceErr)
		return
	}
	balance.WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT money FROM lc_study_user WHERE uid = ?")).
		WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("112.50"))
	for i := 0; i < 2; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").
			WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
	}
	ledger := mock.ExpectExec("INSERT INTO lc_study_logs").
		WithArgs("订单退款", "管理员退款，订单号 "+batchRefundTestOID+"，退款 12.50 元，余额：112.50", sqlmock.AnyArg(), "-12.50", "112.50", int64(2))
	if ledgerErr != nil {
		ledger.WillReturnError(ledgerErr)
	} else {
		ledger.WillReturnResult(sqlmock.NewResult(1, 1))
	}
}

func callBatchRefund(t *testing.T, oids ...string) gjson.Result {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{"oids": oids})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/order/list/batchRefund", strings.NewReader(string(body)))
	w := httptest.NewRecorder()
	batchRefundOrderHandler(w, r)
	response := gjson.Parse(w.Body.String())
	if w.Code != http.StatusOK || !response.Get("success").Bool() || response.Get("data.total").Int() != int64(len(oids)) {
		t.Fatalf("batch response contract changed: %s", w.Body.String())
	}
	return response.Get("data")
}

func callBatchRefundTicket(t *testing.T, ticketID string, oid string) gjson.Result {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{"oids": []string{oid}, "ticket_id": ticketID})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/order/list/batchRefund", strings.NewReader(string(body)))
	w := httptest.NewRecorder()
	batchRefundOrderHandler(w, r)
	response := gjson.Parse(w.Body.String())
	if w.Code != http.StatusOK || !response.Get("success").Bool() {
		t.Fatalf("ticket refund response contract changed: %s", w.Body.String())
	}
	return response.Get("data")
}

func TestBatchRefundUpstreamRefundedOrderCreditsBalance(t *testing.T) {
	// 上游状态可以先变为已退款；读取和认领本地退款均不依赖展示状态。
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	expectBatchRefundCredit(mock, nil, nil)
	mock.ExpectCommit()
	result := callBatchRefund(t, batchRefundTestOID)
	if result.Get("success_count").Int() != 1 || !result.Get("details.0.success").Bool() {
		t.Fatalf("unrefunded local balance was not credited: %s", result.Raw)
	}
	if len(pushChan) != 1 {
		t.Fatal("committed refund did not queue its notification")
	}
}

func TestBatchRefundAlreadyCreditedOrderDoesNotPayAgain(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "4")
	mock.ExpectRollback()
	result := callBatchRefund(t, batchRefundTestOID)
	if result.Get("success_count").Int() != 0 || result.Get("fail_count").Int() != 1 || result.Get("details.0.message").String() != "订单已退款，请勿重复操作" {
		t.Fatalf("already credited order was not rejected: %s", result.Raw)
	}
	if len(pushChan) != 0 {
		t.Fatal("rejected refund queued a notification")
	}
}

func TestBatchRefundRepeatedOrderCreditsOnlyOnce(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	expectBatchRefundCredit(mock, nil, nil)
	mock.ExpectCommit()
	expectBatchRefundLock(mock, "4")
	mock.ExpectRollback()
	result := callBatchRefund(t, batchRefundTestOID, batchRefundTestOID)
	if result.Get("success_count").Int() != 1 || result.Get("fail_count").Int() != 1 || !result.Get("details.0.success").Bool() || result.Get("details.1.success").Bool() || len(pushChan) != 1 {
		t.Fatalf("repeated order must credit once: %s", result.Raw)
	}
}

func TestBatchRefundFailedTransactionDoesNotReportSuccess(t *testing.T) {
	for _, tc := range []struct {
		name, message         string
		balanceErr, ledgerErr error
	}{
		{name: "balance update fails", balanceErr: errors.New("balance write failed"), message: "退还余额失败"},
		{name: "ledger insert fails", ledgerErr: errors.New("ledger write failed"), message: "写入资金日志失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := batchRefundTestDB(t)
			expectBatchRefundLock(mock, "1")
			expectBatchRefundCredit(mock, tc.balanceErr, tc.ledgerErr)
			mock.ExpectRollback()
			result := callBatchRefund(t, batchRefundTestOID)
			if result.Get("success_count").Int() != 0 || result.Get("fail_count").Int() != 1 || result.Get("details.0.message").String() != tc.message || len(pushChan) != 0 {
				t.Fatalf("uncommitted refund reported success: %s", result.Raw)
			}
		})
	}
}

func TestTicketRefundMarksMatchingTicketAnsweredInRefundTransaction(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_tickets WHERE id = ? AND order_id = ? AND uid = ? LIMIT 1 FOR UPDATE")).
		WithArgs("ticket-19", batchRefundTestOID, int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("ticket-19"))
	expectBatchRefundCredit(mock, nil, nil)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_tickets SET answer = ?, status = 1 WHERE id = ? AND order_id = ? AND uid = ?")).
		WithArgs("管理员已退款", "ticket-19", batchRefundTestOID, int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	result := callBatchRefundTicket(t, "ticket-19", batchRefundTestOID)
	if result.Get("success_count").Int() != 1 || !result.Get("details.0.success").Bool() || len(pushChan) != 1 {
		t.Fatalf("ticket refund or reply did not commit: %s", result.Raw)
	}
}

func TestTicketRefundRejectsUnrelatedTicketWithoutCreditingOrder(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_tickets WHERE id = ? AND order_id = ? AND uid = ? LIMIT 1 FOR UPDATE")).
		WithArgs("ticket-from-another-order", batchRefundTestOID, int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()
	result := callBatchRefundTicket(t, "ticket-from-another-order", batchRefundTestOID)
	if result.Get("success_count").Int() != 0 || result.Get("fail_count").Int() != 1 || len(pushChan) != 0 {
		t.Fatalf("unrelated ticket was refunded or credited: %s", result.Raw)
	}
}

func TestTicketRefundReplyFailureRollsBackCredit(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{{"write error", errors.New("ticket write failed")}, {"mismatched platform", nil}} {
		t.Run(tc.name, func(t *testing.T) {
			mock := batchRefundTestDB(t)
			expectBatchRefundLock(mock, "1")
			mock.ExpectQuery(`SELECT id FROM lc_study_tickets .* FOR UPDATE`).WithArgs("ticket-19", batchRefundTestOID, 2).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("ticket-19"))
			expectBatchRefundCredit(mock, nil, nil)
			reply := mock.ExpectExec(`UPDATE lc_study_tickets SET answer = \?, status = 1 .*platform > 0 AND platform = \(SELECT hid FROM lc_study_order`).WithArgs("管理员已退款", "ticket-19", batchRefundTestOID, 2)
			if tc.err != nil {
				reply.WillReturnError(tc.err)
			} else {
				reply.WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectQuery(`SELECT id FROM lc_study_tickets .*platform > 0 .* AND status = 1 AND answer = \? LIMIT 1 FOR UPDATE`).WithArgs("ticket-19", batchRefundTestOID, 2, "管理员已退款").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}
			mock.ExpectRollback()
			result := callBatchRefundTicket(t, "ticket-19", batchRefundTestOID)
			if result.Get("fail_count").Int() != 1 || result.Get("details.0.success").Bool() || len(pushChan) != 0 {
				t.Fatal("failed ticket reply must not commit or notify")
			}
		})
	}
}

func TestTicketRefundRequiresExactlyOneOrder(t *testing.T) {
	for _, body := range []string{`{"ticket_id":" ","oids":["1"]}`, `{"ticket_id":"ticket-19","oids":["1","2"]}`, `{"ticket_id":"ticket-19","oids":[" "]}`} {
		w := httptest.NewRecorder()
		batchRefundOrderHandler(w, httptest.NewRequest(http.MethodPost, "/api/order/list/batchRefund", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid ticket refund: %s", w.Body.String())
		}
	}
}

func TestTicketRefundRepeatDoesNotCreditOrReplyTwice(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	mock.ExpectQuery(`SELECT id FROM lc_study_tickets .* FOR UPDATE`).WithArgs("ticket-19", batchRefundTestOID, 2).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("ticket-19"))
	expectBatchRefundCredit(mock, nil, nil)
	mock.ExpectExec(`UPDATE lc_study_tickets SET answer`).WithArgs("管理员已退款", "ticket-19", batchRefundTestOID, 2).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	expectBatchRefundLock(mock, "4")
	mock.ExpectRollback()
	first := callBatchRefundTicket(t, "ticket-19", batchRefundTestOID)
	repeat := callBatchRefundTicket(t, "ticket-19", batchRefundTestOID)
	if first.Get("success_count").Int() != 1 || repeat.Get("fail_count").Int() != 1 || len(pushChan) != 1 {
		t.Fatal("duplicate refund request not blocked")
	}
}

func TestTicketRefundSameAnswerStillCreditsUnsettledOrder(t *testing.T) {
	mock := batchRefundTestDB(t)
	expectBatchRefundLock(mock, "1")
	mock.ExpectQuery(`SELECT id FROM lc_study_tickets .* FOR UPDATE`).WithArgs("ticket-19", batchRefundTestOID, 2).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("ticket-19"))
	expectBatchRefundCredit(mock, nil, nil)
	mock.ExpectExec(`UPDATE lc_study_tickets SET answer`).WithArgs("管理员已退款", "ticket-19", batchRefundTestOID, 2).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id FROM lc_study_tickets .*platform > 0 .* AND status = 1 AND answer = \? LIMIT 1 FOR UPDATE`).WithArgs("ticket-19", batchRefundTestOID, 2, "管理员已退款").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("ticket-19"))
	mock.ExpectCommit()
	result := callBatchRefundTicket(t, "ticket-19", batchRefundTestOID)
	if result.Get("success_count").Int() != 1 || len(pushChan) != 1 {
		t.Fatal("unchanged answer incorrectly prevented local settlement")
	}
}

func TestBatchRefundPreservesFractionalCost(t *testing.T) {
	mock := batchRefundTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT oid, uid, cost, dockstatus FROM lc_study_order .* FOR UPDATE`).WithArgs(batchRefundTestOID).WillReturnRows(sqlmock.NewRows([]string{"oid", "uid", "cost", "dockstatus"}).AddRow(batchRefundTestOID, 2, "0.0045", "1"))
	mock.ExpectExec(`UPDATE lc_study_order SET status`).WithArgs(batchRefundTestOID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lc_study_user SET money`).WithArgs("0.0045", 2).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT money FROM lc_study_user`).WithArgs(2).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("1.0045"))
	for range 2 {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
	}
	mock.ExpectExec(`INSERT INTO lc_study_logs`).WithArgs("订单退款", sqlmock.AnyArg(), sqlmock.AnyArg(), "-0.0045", "1.0045", 2).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if !callBatchRefund(t, batchRefundTestOID).Get("details.0.success").Bool() {
		t.Fatal("fractional cost did not reach balance and ledger")
	}
}
