package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func pjTestForm() pjForm {
	return pjForm{Platform: "sportworld", User: "student", Pass: "secret", Distance: decimal.NewFromInt(2), RunTimes: 30, StartDate: "2026-10-25", StartTime: "06:20", EndTime: "07:20", RunDays: []int{1, 2, 3, 4, 5}}
}
func TestPojieFormValidationAndPayload(t *testing.T) {
	f := pjTestForm()
	if e := pjValidateForm(f); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*pjForm){func(f *pjForm) { f.Platform = "unknown" }, func(f *pjForm) { f.RunTimes = 201 }, func(f *pjForm) { f.Distance = decimal.RequireFromString("2.001") }, func(f *pjForm) { f.RunDays = []int{1, 1} }, func(f *pjForm) { f.EndTime = "06:00" }, func(f *pjForm) { f.Platform = "hqt"; f.School = "某大学" }, func(f *pjForm) { f.Platform = "yzyun" }, func(f *pjForm) { f.Platform = "joyrunworld" }} {
		bad := pjTestForm()
		mutate(&bad)
		if pjValidateForm(bad) == nil {
			t.Fatalf("accepted invalid form: %+v", bad)
		}
	}
	f.Platform = "hqt"
	f.SchoolNo = "123"
	f.Pace = "8"
	p := pjPayload(f, "pj-reference")
	if p["studentno"] != "student" || p["schoolno"] != "123" || p["speed"] != "8" || p["station_ref"] != "pj-reference" {
		t.Fatalf("invalid hqt payload: %#v", p)
	}
	f.Platform = "youma"
	f.Rule = "晨跑"
	if pjPayload(f, "ref")["run_type"] != "1" {
		t.Fatal("missing youma type mapping")
	}
	f.Platform = "yzyun"
	f.SchoolID = "12"
	if pjPayload(f, "ref")["password"] != "secret" {
		t.Fatal("missing yzyun password alias")
	}
}
func TestPojieQuoteBindsOwnerSourcePayloadAndPrice(t *testing.T) {
	f := pjTestForm()
	token := pjMakeQuote("source", 42, f, "12.00")
	if e := pjCheckQuote("source", 42, f, "12.00", token); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		source string
		uid    int64
		amount string
	}{{"other", 42, "12.00"}, {"source", 43, "12.00"}, {"source", 42, "13.00"}} {
		if pjCheckQuote(tc.source, tc.uid, f, tc.amount, token) == nil {
			t.Fatal("quote accepted changed source, owner or amount")
		}
	}
	f.RunTimes++
	if pjCheckQuote("source", 42, f, "12.00", token) == nil {
		t.Fatal("quote accepted changed quantity")
	}
}
func TestPojiePriceAndRefundUseDecimalsAndSupplierRatio(t *testing.T) {
	fee, e := pjCalculateFee(decimal.RequireFromString("0.123456"), 3, 6)
	if e != nil || fee.String() != "0.370368" {
		t.Fatalf("fee=%s err=%v", fee, e)
	}
	row := pjOrderRow{RunTimes: 10, Amount: decimal.RequireFromString("12.345678"), SourceCost: decimal.RequireFromString("0.5")}
	refund, e := pjRefundFromReceipt(row, gjson.Parse(`{"money":"999","amount":"2.5"}`), true)
	if e != nil || refund.String() != "6.172839" {
		t.Fatalf("gateway refund=%s err=%v", refund, e)
	}
	refund, e = pjRefundFromReceipt(row, gjson.Parse(`{"data":{"amount":"2.5"}}`), false)
	if e != nil || refund.String() != "6.172839" {
		t.Fatalf("direct refund=%s err=%v", refund, e)
	}
	for _, raw := range []string{`{}`, `{"money":"-1"}`, `{"money":"5.1"}`, `{"money":"NaN"}`} {
		if _, e = pjRefundFromReceipt(row, gjson.Parse(raw), true); e == nil {
			t.Fatalf("accepted invalid refund: %s", raw)
		}
	}
	row.SourceCost = decimal.Zero
	if _, e = pjRefundFromReceipt(row, gjson.Parse(`{"money":"1"}`), true); e == nil {
		t.Fatal("accepted refund without cost evidence")
	}
}
func TestPojieRefundUsesOriginalUnitAfterPHPAccountRateChange(t *testing.T) {
	row := pjOrderRow{YID: "pj-remote", User: "student", Platform: "sportworld", RunTimes: 10, Amount: decimal.NewFromInt(20), SourceCost: decimal.NewFromInt(1), SourceAmount: decimal.NewFromInt(10)}
	// The PHP supplier doubled this account's rate after the original 10-unit
	// charge. Its current wallet credit is twice the original accounting basis.
	for _, tc := range []struct{ receipt, want string }{
		{`{"amount":"5","money":"10"}`, "10"},
		{`{"data":{"amount":"5","money":"10"}}`, "10"},
		{`{"amount":"10","money":"20"}`, "20"},
		{`{"money":"5"}`, "10"},
	} {
		credit, err := pjRefundFromReceipt(row, gjson.Parse(tc.receipt), true)
		if err != nil || credit.String() != tc.want {
			t.Fatalf("receipt=%s credit=%s error=%v; want %s", tc.receipt, credit, err, tc.want)
		}
	}
	if _, err := pjRefundFromReceipt(row, gjson.Parse(`{"amount":"invalid","money":"5"}`), true); err == nil {
		t.Fatal("invalid original-unit evidence fell back to today's wallet credit")
	}
	response := gjson.Parse(`{"data":{"yid":"pj-remote","user":"student","platform":"sportworld","submit_state":"confirmed","refund_state":"done","status":"已退款","refund_basis":"5","refund_money":"10"}}`)
	receipt, err := pjRecoveredRefundReceipt(row, response)
	if err != nil || gjson.Get(receipt, "amount").String() != "5" {
		t.Fatalf("lost-reply recovery lost original-unit basis: %s %v", receipt, err)
	}
	credit, err := pjRefundFromReceipt(row, gjson.Parse(receipt), true)
	if err != nil || credit.String() != "10" {
		t.Fatalf("lost-reply refund=%s error=%v", credit, err)
	}
}
func TestPojieProgressMatchesOrderAndNeverDecreases(t *testing.T) {
	c := &pjClient{isPack: true}
	row := pjOrderRow{YID: "pj-remote", User: "student", Platform: "sportworld", RunTimes: 30, DoneTimes: 4, Status: "运行中"}
	status, done, _, e := pjParseProgress(c, row, gjson.Parse(`{"data":{"yid":"pj-remote","user":"student","platform":"sportworld","status":"已退款","done_times":5}}`))
	if e != nil || status != "上游已退款" || done != 5 {
		t.Fatalf("status=%s done=%d err=%v", status, done, e)
	}
	for _, raw := range []string{`{"data":{"yid":"other","status":"运行中","done_times":5}}`, `{"data":{"yid":"pj-remote","status":"运行中","done_times":3}}`, `{"data":{"yid":"pj-remote","status":"运行中","done_times":31}}`, `{"data":{"yid":"pj-remote","user":"other","status":"运行中","done_times":5}}`} {
		if _, _, _, e = pjParseProgress(c, row, gjson.Parse(raw)); e == nil {
			t.Fatalf("accepted bad progress: %s", raw)
		}
	}
}
func TestPojieViewDoesNotExposeCredentialsOrSupplierCost(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	raw, _ := json.Marshal(pjTestForm())
	encrypted, e := huoyuanEncrypt(string(raw))
	if e != nil {
		t.Fatal(e)
	}
	view, e := pjView(pjOrderRow{Payload: encrypted, SourceCost: decimal.NewFromInt(99)})
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(view)
	if gjson.GetBytes(encoded, "pass").Exists() || gjson.GetBytes(encoded, "source_cost").Exists() {
		t.Fatalf("view leaks protected fields: %s", encoded)
	}
}
func TestPojieOrderListCannotChangeOwner(t *testing.T) {
	mock := xtTestDB(t)
	previous := UserCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "pojie-test-owner", time.Minute)
	t.Cleanup(func() { UserCache = previous })
	mock.ExpectQuery("SELECT name, avatar, roles, permissions, active, .* FROM lc_study_user WHERE uid = ").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_user"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_order WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE uid=? ORDER BY id DESC LIMIT ? OFFSET ?")).WithArgs(int64(2), 20, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	r := httptest.NewRequest(http.MethodGet, "/pojie/orders?uid=42", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	pjOrdersHandler(w, r)
	if w.Code != 200 {
		t.Fatalf("status=%d: %s", w.Code, w.Body.String())
	}
}
func TestPojieRefundAlreadySettledDoesNotCreditTwice(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE id=? AND uid=? FOR UPDATE")).WithArgs(int64(7), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "refund_state"}).AddRow(7, 2, "done"))
	mock.ExpectCommit()
	if e := pjSettleRefund(context.Background(), pjOrderRow{ID: 7, UID: 2}, true); e != nil {
		t.Fatal(e)
	}
}

func TestPojieLostRefundRecoveryRequiresCompletedMatchingReceipt(t *testing.T) {
	row := pjOrderRow{YID: "pj-remote", User: "student", Platform: "sportworld", RunTimes: 10, Amount: decimal.NewFromInt(20), SourceCost: decimal.NewFromInt(1), SourceAmount: decimal.NewFromInt(12)}
	valid := `{"data":{"yid":"pj-remote","user":"student","platform":"sportworld","submit_state":"confirmed","refund_state":"done","status":"已退款","refund_money":"6"}}`
	raw, e := pjRecoveredRefundReceipt(row, gjson.Parse(valid))
	if e != nil {
		t.Fatal(e)
	}
	credit, e := pjRefundFromReceipt(row, gjson.Parse(raw), true)
	if e != nil || credit.String() != "10" {
		t.Fatalf("refund=%s err=%v", credit, e)
	}
	for _, raw := range []string{`{"data":{"yid":"wrong","user":"student","platform":"sportworld","submit_state":"confirmed","refund_state":"done","status":"已退款","refund_money":"6"}}`, `{"data":{"yid":"pj-remote","user":"student","platform":"sportworld","submit_state":"confirmed","refund_state":"sending","status":"上游已退款","refund_money":"6"}}`, `{"data":{"yid":"pj-remote","user":"student","platform":"sportworld","submit_state":"confirmed","refund_state":"done","status":"已退款"}}`} {
		if _, e = pjRecoveredRefundReceipt(row, gjson.Parse(raw)); e == nil {
			t.Fatalf("accepted invalid recovery %s", raw)
		}
	}
}

func TestPojieRejectedOrderRefundIsTransactionalAndIdempotent(t *testing.T) {
	mock := xtTestDB(t)
	for _, state := range []string{"confirmed", "rejected"} {
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect + " WHERE id=? FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state"}).AddRow(7, 2, state))
		mock.ExpectCommit()
		if e := pjRejectOrder(context.Background(), 7, "reject"); e != nil {
			t.Fatal(e)
		}
	}
}

func TestPojieReserveStoresDebitAndIntentInOneTransaction(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	form := pjTestForm()
	form.RunTimes = 3
	req := pjAddRequest{pjForm: form, RequestID: "request-1"}
	c := &pjClient{sourceID: "source"}
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO xl_study_pj_order").WithArgs(int64(2), "source", sqlmock.AnyArg(), "request-1", pjDigest(form), sqlmock.AnyArg(), "sportworld", "运动世界", "student", "", 3, "0.370368", "0.123456", "0.1", "0.3").WillReturnResult(sqlmock.NewResult(7, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money=money+? WHERE uid=? AND money+?>=0")).WithArgs("-0.370368", int64(2), "-0.370368").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT money FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("99.629632"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), "破界下单预扣", sqlmock.AnyArg(), "-0.370368", "99.629632").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	id, e := pjReserveOrder(context.Background(), 2, c, req, pjQuote{Amount: "0.370368", UnitPrice: "0.123456"}, decimal.RequireFromString("0.1"))
	if e != nil || id != 7 {
		t.Fatalf("id=%d err=%v", id, e)
	}
}

func TestPojieRefundSettlementUsesOriginalOwnerAndSingleCredit(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE id=? AND uid=? FOR UPDATE")).WithArgs(int64(7), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "refund_state", "refund_receipt", "amount", "source_cost", "source_amount", "run_times", "refund_amount"}).AddRow(7, 2, "acknowledged", `{"money":"6"}`, "20", "1", "12", 10, "0"))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money=money+? WHERE uid=? AND money+?>=0")).WithArgs("10.0000", int64(2), "10.0000").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT money FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("30"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), "破界退款", sqlmock.AnyArg(), "10.0000", "30.0000").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_order SET refund_state='done',refund_amount=?,status='已退款',info=? WHERE id=?")).WithArgs("10", "已退回 ¥10", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if e := pjSettleRefund(context.Background(), pjOrderRow{ID: 7, UID: 2}, true); e != nil {
		t.Fatal(e)
	}
}

func TestPojieLostSubmissionRecoversThroughReadActionsOnly(t *testing.T) {
	mock := xtTestDB(t)
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		act := gjson.GetBytes(body, "act").String()
		calls = append(calls, act)
		switch act {
		case "list":
			if gjson.GetBytes(body, "keyword").String() != "pj-local" {
				t.Error("missing original request key")
			}
			_, _ = w.Write([]byte(`{"code":1,"data":[{"yid":"pj-remote","request_id":"pj-local","user":"student","platform":"sportworld","submit_state":"sending"}]}`))
		case "sync":
			_, _ = w.Write([]byte(`{"code":1,"data":{"yid":"pj-remote","user":"student","platform":"sportworld","submit_state":"confirmed","money":"3"}}`))
		default:
			t.Errorf("unexpected write action %q", act)
			http.Error(w, "unexpected", 500)
		}
	}))
	defer server.Close()
	c, e := pjNewHTTPClient(server.URL+"/upstream.php", "up-user", "up-key", server.Client())
	if e != nil {
		t.Fatal(e)
	}
	row := pjOrderRow{ID: 7, UID: 2, SourceID: c.sourceID, StationRef: "pj-local", User: "student", Platform: "sportworld", State: "pending"}
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_order SET receipt=? WHERE id=? AND state='pending'")).WithArgs("pj-remote", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_order SET source_amount=? WHERE id=? AND refund_state='idle'")).WithArgs("3", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_order SET yid=?,state='confirmed',status='已提交',info='' WHERE id=? AND source_id=? AND state='pending' AND (yid IS NULL OR yid=?)")).WithArgs("pj-remote", int64(7), c.sourceID, "pj-remote").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE id=? AND uid=?")).WithArgs(int64(7), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "yid", "state"}).AddRow(7, 2, "pj-remote", "confirmed"))
	recovered, e := pjRecoverSubmission(context.Background(), c, row)
	if e != nil || recovered.State != "confirmed" {
		t.Fatalf("recovered=%+v err=%v", recovered, e)
	}
	if len(calls) != 2 || calls[0] != "list" || calls[1] != "sync" {
		t.Fatalf("actions=%v", calls)
	}
}
