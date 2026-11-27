package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func jzRefundSyncWire(row jzOrderRow, finished, times int) string {
	return fmt.Sprintf(`{"code":1,"id":%d,"requestId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","operationKind":"refund","operationState":"success","receipt":{"orderId":%d,"service":%q,"school":%q,"account":%q,"totalQuantity":%d,"finished":%d,"refundedTimes":%d,"refundedAmount":"7.123456"}}`, row.YID, row.YID, row.Service, row.School, row.User, row.Quantity, finished, times)
}

func TestJuziSettledRefundRequiresMatchingDurableReceipt(t *testing.T) {
	row := jzCoreRow(t)
	valid := jzRefundSyncWire(row, 3, 7)
	ack, err := jzAcceptSettledRefund(row, 3, gjson.Parse(valid))
	if err != nil || ack.VerifiedFinished == nil || *ack.VerifiedFinished != 3 || ack.RefundedTimes != 7 {
		t.Fatalf("ack=%+v err=%v", ack, err)
	}
	for name, bad := range map[string]string{
		"unsettled":        strings.Replace(valid, `"operationState":"success"`, `"operationState":"acknowledged"`, 1),
		"wrong service":    strings.Replace(valid, `"service":"ttts"`, `"service":"hqt"`, 1),
		"wrong order":      strings.Replace(valid, `"orderId":31`, `"orderId":32`, 1),
		"wrong account":    strings.Replace(valid, `"account":`, `"account":"another","ignored":`, 1),
		"wrong school":     strings.Replace(valid, `"school":`, `"school":"another","ignored":`, 1),
		"changed quantity": strings.Replace(valid, `"totalQuantity":10`, `"totalQuantity":11`, 1),
		"changed progress": strings.Replace(valid, `"finished":3`, `"finished":4`, 1),
		"excess refund":    strings.Replace(valid, `"refundedTimes":7`, `"refundedTimes":8`, 1),
		"negative money":   strings.Replace(valid, `"7.123456"`, `"-7"`, 1),
		"malformed money":  strings.Replace(valid, `"7.123456"`, `"7e0"`, 1),
		"invalid request":  strings.Replace(valid, strings.Repeat("a", 32), "invalid", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := jzAcceptSettledRefund(row, 3, gjson.Parse(bad)); err == nil {
				t.Fatal("accepted inconsistent refund settlement")
			}
		})
	}
	if _, err := jzAcceptSettledRefund(row, 10, gjson.Parse(jzRefundSyncWire(row, 10, 0))); err != nil {
		t.Fatalf("valid zero refundable quantity: %v", err)
	}
}

func jzExpectRefundRecord(mock sqlmock.Sqlmock, row jzOrderRow, ops ...jzOperation) {
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE order_id=\\? AND uid=\\? AND").WithArgs(row.ID, row.UID).WillReturnRows(jzCoreOpRows(ops...))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(row.ID).WillReturnRows(jzCoreOrderRows(row))
}

func TestJuziPlatformRefundSyncRebasesPaidPartsAndDoesNotRepeat(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.Amount = decimal.NewFromInt(25)
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		act := r.Form.Get("act")
		calls = append(calls, act)
		switch act {
		case "sync":
			fmt.Fprintf(w, `{"code":1,"data":{"id":31,"service":"ttts","school":%q,"account":%q,"quantity":10,"finished":3,"status":"已退款","todayStatus":"已退款","detail":{}}}`, row.School, row.User)
		case "refund_receipt":
			fmt.Fprint(w, jzRefundSyncWire(row, 3, 7))
		default:
			t.Errorf("must not submit or recover a refund: %s", act)
		}
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	row.SourceID = c.sourceID
	mock.ExpectExec("UPDATE xl_study_jz_order SET finished=").WithArgs(3, "上游已退款", "已退款", sqlmock.AnyArg(), row.ID, 3).WillReturnResult(sqlmock.NewResult(0, 1))
	progress := row
	progress.Finished, progress.Status = 3, "上游已退款"
	jzExpectRefundRecord(mock, progress)
	mock.ExpectExec("INSERT INTO xl_study_jz_operation").WithArgs(row.UID, row.ID, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "0", "1", "1", 10, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(9, 1))
	mock.ExpectCommit()
	finished := 3
	ack, _ := json.Marshal(jzAcceptedReceipt{OrderID: 31, RefundedTimes: 7, VerifiedFinished: &finished})
	op := jzOperation{ID: 9, UID: row.UID, OrderID: row.ID, Kind: "refund", State: "acknowledged", BeforeQuantity: 10, Receipt: string(ack)}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(row.ID).WillReturnRows(jzCoreOrderRows(progress))
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE order_id=\\? AND kind IN").WithArgs(row.ID).WillReturnRows(jzCoreOpRows(
		jzOperation{ID: 1, Quantity: 5, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(2)},
		jzOperation{ID: 2, Quantity: 5, Amount: decimal.NewFromInt(15), ChargeRate: decimal.NewFromInt(3)},
	))
	jzCoreRate(mock, row.UID, "4")
	jzCoreBalance(mock, row.UID, "28.000000", "38.000000", "橘子运动退款")
	mock.ExpectExec("UPDATE xl_study_jz_order SET status='已退款'").WithArgs("28", row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_order SET finished=").WithArgs(3, row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	settled := progress
	settled.Status, settled.TodayStatus, settled.RefundAmount = "已退款", "已退款", decimal.NewFromInt(28)
	jzCoreGet(mock, settled)
	got, err := jzRefreshProgress(context.Background(), c, row)
	if err != nil || got.Status != "已退款" || !got.RefundAmount.Equal(decimal.NewFromInt(28)) {
		t.Fatalf("settled=%+v err=%v", got, err)
	}
	if _, err = jzRefreshProgress(context.Background(), c, got); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "sync,refund_receipt" {
		t.Fatalf("unexpected requests %v", calls)
	}
}

func TestJuziRefundSyncReusesUnknownRequestAndRejectsConflictingWork(t *testing.T) {
	for _, kind := range []string{"refund", "renew", "conflicting_ack"} {
		t.Run(kind, func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			ack, err := jzAcceptSettledRefund(row, 3, gjson.Parse(jzRefundSyncWire(row, 3, 7)))
			if err != nil {
				t.Fatal(err)
			}
			op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, Kind: kind, State: "unknown", BeforeQuantity: 10, RequestID: strings.Repeat("b", 32)}
			if kind == "conflicting_ack" {
				op.Kind, op.State, op.Receipt = "refund", "acknowledged", `{"orderId":31,"refundedTimes":6}`
			}
			jzExpectRefundRecord(mock, row, op)
			if kind == "refund" {
				mock.ExpectExec("UPDATE xl_study_jz_operation SET state='acknowledged',receipt=").WithArgs(sqlmock.AnyArg(), int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			id, err := jzRecordSettledRefund(context.Background(), row, ack, strings.Repeat("a", 32))
			if kind == "refund" && (err != nil || id != 8) {
				t.Fatalf("id=%d err=%v", id, err)
			}
			if kind != "refund" && err == nil {
				t.Fatal("settled despite conflicting work")
			}
		})
	}
}

func TestJuziRefundSyncMissingReceiptNeverMutates(t *testing.T) {
	_ = xtTestDB(t)
	row := jzCoreRow(t)
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls = append(calls, r.Form.Get("act"))
		fmt.Fprint(w, `{"code":1,"operationState":"not_found"}`)
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jzSyncSettledRefund(context.Background(), c, row, 3); err == nil {
		t.Fatal("missing receipt accepted")
	}
	if strings.Join(calls, ",") != "refund_receipt" {
		t.Fatalf("unexpected requests: %v", calls)
	}
}

func TestJuziProgressSavesIdentifiedSchoolWithoutChangingOriginalPayload(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	school := row.School
	row.School = ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"code":1,"data":{"id":31,"service":"ttts","school":%q,"account":%q,"quantity":10,"finished":3,"status":"正常","todayStatus":"已跑","detail":{}}}`, school, row.User)
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	row.SourceID = c.sourceID
	mock.ExpectExec("UPDATE xl_study_jz_order SET school=").WithArgs(school, row.ID, row.UID, c.sourceID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_order SET finished=").WithArgs(3, "正常", "已跑", sqlmock.AnyArg(), row.ID, 3).WillReturnResult(sqlmock.NewResult(0, 1))
	identified := row
	identified.School, identified.Finished = school, 3
	jzCoreGet(mock, identified)
	got, err := jzRefreshProgress(context.Background(), c, row)
	if err != nil || got.School != school || got.Payload != row.Payload {
		t.Fatalf("school=%s err=%v", got.School, err)
	}
}

func TestJuziAcknowledgedRefundRecoveryDoesNotNeedSupplier(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.PendingKind, row.PendingState = "refund", "acknowledged"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("durable local receipt must settle without contacting supplier")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	row.SourceID = c.sourceID
	lock := jzAccountLockKey(row.SourceID, row.Service, row.School, row.User)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	jzCoreGet(mock, row)
	op := jzOperation{ID: 9, UID: row.UID, OrderID: row.ID, Kind: "refund", State: "acknowledged", BeforeQuantity: 10, Receipt: `{"orderId":31,"refundedTimes":8}`}
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE order_id=\\? AND state IN").WithArgs(row.ID).WillReturnRows(jzCoreOpRows(op))
	jzCoreGet(mock, row)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(row.ID).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE order_id=\\? AND kind IN").WithArgs(row.ID).WillReturnRows(jzCoreOpRows(jzOperation{ID: 1, Quantity: 10, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}))
	jzCoreRate(mock, row.UID, "1")
	jzCoreBalance(mock, row.UID, "8.000000", "18.000000", "橘子运动退款")
	mock.ExpectExec("UPDATE xl_study_jz_order SET status='已退款'").WithArgs("8", row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	row.Status, row.TodayStatus, row.RefundAmount = "已退款", "已退款", decimal.NewFromInt(8)
	row.PendingKind, row.PendingState = "", ""
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	got, err := jzSync(context.Background(), c, row)
	if err != nil || got.Status != "已退款" {
		t.Fatalf("status=%s err=%v", got.Status, err)
	}
}

func TestJuziRefundSettlementRollsBackWalletWhenLedgerFails(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	op := jzOperation{ID: 9, UID: row.UID, OrderID: row.ID, Kind: "refund", State: "acknowledged", BeforeQuantity: 10, Receipt: `{"orderId":31,"refundedTimes":7,"verifiedFinished":3}`}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(row.ID).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectQuery("SELECT \\* FROM xl_study_jz_operation WHERE order_id=\\? AND kind IN").WithArgs(row.ID).WillReturnRows(jzCoreOpRows(jzOperation{ID: 1, Quantity: 10, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}))
	jzCoreRate(mock, row.UID, "1")
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("7.000000", row.UID, "7.000000").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user WHERE uid=").WithArgs(row.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("17"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WillReturnError(fmt.Errorf("ledger unavailable"))
	mock.ExpectRollback()
	if err := jzSettleOperation(context.Background(), 9); err == nil {
		t.Fatal("committed balance without refund ledger")
	}
}

func TestJuziRefundSyncReusesCommittedSettlementAfterRetry(t *testing.T) {
	mock := xtTestDB(t)
	expected := jzCoreRow(t)
	ack, err := jzAcceptSettledRefund(expected, 3, gjson.Parse(jzRefundSyncWire(expected, 3, 7)))
	if err != nil {
		t.Fatal(err)
	}
	settled := expected
	settled.Finished, settled.Status, settled.RefundAmount = 3, "已退款", decimal.NewFromInt(7)
	op := jzOperation{ID: 9, UID: expected.UID, OrderID: expected.ID, Kind: "refund", State: "success"}
	jzExpectRefundRecord(mock, settled, op)
	mock.ExpectCommit()
	id, err := jzRecordSettledRefund(context.Background(), expected, ack, strings.Repeat("a", 32))
	if err != nil || id != 9 {
		t.Fatalf("id=%d err=%v", id, err)
	}
}
