package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func jzCoreOrderRows(row jzOrderRow) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uid", "yid", "source_id", "service", "school", "user", "payload", "quantity", "finished", "amount", "unit_price", "charge_rate", "refund_amount", "state", "status", "today_status", "detail", "created_at", "updated_at", "pending_kind", "pending_state", "pending_request"}).AddRow(row.ID, row.UID, row.YID, row.SourceID, row.Service, row.School, row.User, row.Payload, row.Quantity, row.Finished, row.Amount.String(), row.UnitPrice.String(), row.ChargeRate.String(), row.RefundAmount.String(), row.State, row.Status, row.TodayStatus, firstNonEmpty(row.Detail, "{}"), "2026-10-25 12:00:00", "2026-10-25 12:00:00", row.PendingKind, row.PendingState, row.PendingRequest)
}
func jzCoreOpRows(ops ...jzOperation) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "uid", "order_id", "request_id", "source_request", "kind", "state", "payload_hash", "payload", "amount", "unit_price", "charge_rate", "quantity", "before_quantity", "receipt", "message", "created_at", "updated_at"})
	for _, op := range ops {
		rows.AddRow(op.ID, op.UID, op.OrderID, op.RequestID, op.SourceRequest, op.Kind, op.State, op.PayloadHash, op.Payload, op.Amount.String(), op.UnitPrice.String(), op.ChargeRate.String(), op.Quantity, op.BeforeQuantity, op.Receipt, op.Message, "2026-10-25 12:00:00", "2026-10-25 12:00:00")
	}
	return rows
}
func jzCoreRow(t *testing.T) jzOrderRow {
	t.Helper()
	_ = xtTestEncryptedForm(t)
	f := jzClientModelForm("ttts")
	f.StartDate = jzToday()
	jzNormalizeForm(&f)
	payload, e := jzEncode(f)
	if e != nil {
		t.Fatal(e)
	}
	return jzOrderRow{ID: 7, UID: 2, YID: 31, SourceID: "source", Service: "ttts", School: f.School, User: f.User, Payload: payload, Quantity: 10, Finished: 2, Amount: decimal.NewFromInt(10), UnitPrice: decimal.NewFromInt(1), ChargeRate: decimal.NewFromInt(1), State: "confirmed", Status: "正常", TodayStatus: "待跑步", Detail: "{}"}
}
func jzCoreGet(mock sqlmock.Sqlmock, row jzOrderRow) {
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(row.ID, row.UID).WillReturnRows(jzCoreOrderRows(row))
}
func jzCoreBalance(mock sqlmock.Sqlmock, uid int64, amount, remaining, title string) {
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money=money+? WHERE uid=? AND money+?>=0")).WithArgs(amount, uid, amount).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT money FROM lc_study_user WHERE uid=?")).WithArgs(uid).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow(remaining))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(uid, title, sqlmock.AnyArg(), amount, remaining).WillReturnResult(sqlmock.NewResult(1, 1))
}

func TestJuziReserveDebitAndIntentAreAtomicAndKeepEffectiveUnit(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	form := jzClientModelForm("ttts")
	form.SportNum = 3
	req := jzAddRequest{jzForm: form, RequestID: strings.Repeat("a", 32)}
	unit := "0.185184"
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "prepared", Quantity: 3, Amount: decimal.RequireFromString("0.555552"), UnitPrice: decimal.RequireFromString(unit)}
	mock.ExpectBegin()
	jzCoreRate(mock, 2, "1")
	mock.ExpectExec("INSERT INTO xl_study_jz_order").WithArgs(int64(2), "source", "ttts", form.School, form.User, sqlmock.AnyArg(), 3, "0.555552", unit, "1").WillReturnResult(sqlmock.NewResult(7, 1))
	mock.ExpectExec("INSERT INTO xl_study_jz_operation").WithArgs(int64(2), int64(7), req.RequestID, sqlmock.AnyArg(), "order", jzDigest(form), sqlmock.AnyArg(), "0.555552", unit, "1", 3, 0).WillReturnResult(sqlmock.NewResult(8, 1))
	jzCoreBalance(mock, 2, "-0.555552", "9.444448", "橘子运动下单预扣")
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=?")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	got, e := jzReserveOrder(context.Background(), &jzClient{sourceID: "source"}, 2, req, jzQuote{Amount: "0.555552", UnitPrice: "0.123456", Backfill: true, ChargeRate: decimal.NewFromInt(1)})
	if e != nil || got.ID != 8 || !got.UnitPrice.Equal(decimal.RequireFromString(unit)) {
		t.Fatalf("operation=%+v err=%v", got, e)
	}
}
func TestJuziPendingOrderReadsAndSettlesWithoutUpstreamID(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.YID = 0
	row.State = "pending"
	jzCoreGet(mock, row)
	got, e := jzGetOrder(context.Background(), row.ID, row.UID)
	if e != nil || got.YID != 0 {
		t.Fatalf("pending read failed: %+v %v", got, e)
	}
	if !strings.Contains(jzOrderSelect, "COALESCE(o.yid,0)") || !strings.Contains(jzOrderBaseSelect, "COALESCE(o.yid,0)") {
		t.Fatal("nullable source ID not normalized")
	}
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "acknowledged", Quantity: 10, Receipt: `{"orderId":31,"quantity":10}`}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectExec("UPDATE xl_study_jz_order SET yid=").WithArgs(int64(31), int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_operation SET state='success',payload='' WHERE id=?")).WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if e = jzSettleOperation(context.Background(), 8); e != nil {
		t.Fatal(e)
	}
}
func TestJuziReceiptRejectsCrossServiceOwnerAndChangedCounts(t *testing.T) {
	row := jzCoreRow(t)
	op := jzOperation{Kind: "order", SourceRequest: strings.Repeat("a", 32), Quantity: 10}
	valid := fmt.Sprintf(`{"code":1,"id":31,"requestId":%q,"operationKind":"order","operationState":"success","receipt":{"orderId":31,"service":"ttts","school":%q,"account":%q,"quantity":10}}`, op.SourceRequest, row.School, row.User)
	if _, e := jzAcceptReceipt(row, op, gjson.Parse(valid)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(valid, `"service":"ttts"`, `"service":"hqt"`, 1), strings.Replace(valid, `"quantity":10`, `"quantity":9`, 1), strings.Replace(valid, `"id":31`, `"id":30`, 1), strings.Replace(valid, row.School, "其他大学", 1), strings.Replace(valid, op.SourceRequest, strings.Repeat("b", 32), 1)} {
		if _, e := jzAcceptReceipt(row, op, gjson.Parse(bad)); e == nil {
			t.Fatalf("accepted mismatched receipt %s", bad)
		}
	}
}
func TestJuziUnknownMissingReceiptNeverRepeatsRefundOrPurchase(t *testing.T) {
	for _, kind := range []string{"order", "renew", "refund"} {
		t.Run(kind, func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			calls := []string{}
			rid := strings.Repeat("a", 32)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				calls = append(calls, r.Form.Get("act"))
				fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"not_found"}`, rid)
			}))
			defer server.Close()
			c, e := jzNewHTTPClient(server.URL, "1", "key", server.Client())
			if e != nil {
				t.Fatal(e)
			}
			row.SourceID = c.sourceID
			jzCoreGet(mock, row)
			op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: kind, State: "unknown", SourceRequest: rid}
			if _, e = jzRunOperation(context.Background(), c, op); e == nil {
				t.Fatal("missing original receipt accepted")
			}
			if strings.Join(calls, ",") != "operation" {
				t.Fatalf("unsafe replay: %v", calls)
			}
		})
	}
}
func TestJuziRecoveryReconcilesOriginalOperationWithoutNewDebit(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.State = "pending"
	row.YID = 0
	row.Finished = 0
	rid := strings.Repeat("b", 32)
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		act := r.Form.Get("act")
		calls = append(calls, act)
		if gjson.Get(r.Form.Get("payload"), "requestId").String() != rid {
			t.Error("changed source request")
		}
		if act == "operation" {
			fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"unknown","operationKind":"order"}`, rid)
		} else if act == "recover" {
			fmt.Fprintf(w, `{"code":1,"id":31,"requestId":%q,"operationState":"success","operationKind":"order","receipt":{"orderId":31,"service":"ttts","school":%q,"account":%q,"quantity":10}}`, rid, row.School, row.User)
		} else {
			t.Errorf("unexpected action %s", act)
		}
	}))
	defer server.Close()
	c, e := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if e != nil {
		t.Fatal(e)
	}
	row.SourceID = c.sourceID
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "unknown", SourceRequest: rid, Quantity: 10}
	jzCoreGet(mock, row)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_operation SET state='unknown' WHERE id=? AND state IN ('prepared','unknown')")).WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='acknowledged'").WithArgs(sqlmock.AnyArg(), int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	ack := op
	ack.State = "acknowledged"
	ack.Receipt = `{"orderId":31,"quantity":10}`
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(ack))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectExec("UPDATE xl_study_jz_order SET yid=").WithArgs(int64(31), int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	row.YID = 31
	row.State = "confirmed"
	jzCoreGet(mock, row)
	got, e := jzRunOperation(context.Background(), c, op)
	if e != nil || got.State != "confirmed" {
		t.Fatalf("got=%+v err=%v", got, e)
	}
	if strings.Join(calls, ",") != "operation,recover" {
		t.Fatalf("unexpected actions %v", calls)
	}
}
func TestJuziRefundUsesPaidPartsAndCreditsOnlyOnce(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.Quantity = 15
	row.Finished = 7
	row.Amount = decimal.NewFromInt(20)
	op := jzOperation{ID: 9, UID: 2, OrderID: 7, Kind: "refund", State: "acknowledged", BeforeQuantity: 15, Receipt: `{"orderId":31,"refundedTimes":8}`}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(9)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE order_id=? AND kind IN ('order','renew') AND state='success' ORDER BY id")).WithArgs(int64(7)).WillReturnRows(jzCoreOpRows(jzOperation{ID: 1, Quantity: 10, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}, jzOperation{ID: 2, Quantity: 5, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}))
	jzCoreRate(mock, 2, "1")
	jzCoreBalance(mock, 2, "13.000000", "33.0000", "橘子运动退款")
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_order SET status='已退款',today_status='已退款',refund_amount=refund_amount+? WHERE id=?")).WithArgs("13", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if e := jzSettleOperation(context.Background(), 9); e != nil {
		t.Fatal(e)
	}
	op.State = "success"
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(9)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectCommit()
	if e := jzSettleOperation(context.Background(), 9); e != nil {
		t.Fatal(e)
	}
	parts := []jzOperation{{Quantity: 3, Amount: decimal.RequireFromString("1"), ChargeRate: decimal.NewFromInt(1)}}
	amount, e := jzRefundAmount(parts, 2, decimal.NewFromInt(1))
	if e != nil || amount.String() != "0.666666" {
		t.Fatalf("refund=%v %v", amount, e)
	}
	if _, e = jzRefundAmount(parts, 4, decimal.NewFromInt(1)); e == nil {
		t.Fatal("over-refund accepted")
	}
}
func TestJuziRefundRollsBackIfLedgerFails(t *testing.T) {
	mock := xtTestDB(t)
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "unknown", Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	jzCoreRate(mock, 2, "1")
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("10.000000", int64(2), "10.000000").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("20"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WillReturnError(fmt.Errorf("ledger unavailable"))
	mock.ExpectRollback()
	if e := jzRejectOperation(context.Background(), 8, "未受理"); e == nil {
		t.Fatal("partial refund committed")
	}
}
func TestJuziQuoteTokenBindsSourceOwnerIntentAndAmount(t *testing.T) {
	f := jzClientModelForm("ttts")
	token := jzMakeQuote("source", 2, "order", f, "10.00")
	if e := jzCheckQuote("source", 2, "order", f, "10.00", token); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		source       string
		uid          int64
		kind, amount string
	}{{"changed", 2, "order", "10.00"}, {"source", 3, "order", "10.00"}, {"source", 2, "renew", "10.00"}, {"source", 2, "order", "11.00"}} {
		if jzCheckQuote(tc.source, tc.uid, tc.kind, f, tc.amount, token) == nil {
			t.Fatal("quote accepted changed billing context")
		}
	}
	f.SportNum++
	if jzCheckQuote("source", 2, "order", f, "10.00", token) == nil {
		t.Fatal("quote accepted changed count")
	}
}
func TestJuziProgressPreservesNumericDetailAndRejectsRegressions(t *testing.T) {
	row := jzCoreRow(t)
	raw := fmt.Sprintf(`{"data":{"id":31,"service":"ttts","school":%q,"account":%q,"quantity":10,"finished":3,"status":"正常","todayStatus":"已跑","detail":{"distance":2.5,"todaySpeed":6,"pass":"secret","records":["完成一次"]}}}`, row.School, row.User)
	finished, _, _, detail, e := jzParseProgress(&jzClient{}, row, gjson.Parse(raw))
	if e != nil || finished != 3 || gjson.Get(detail, "distance").String() != "2.5" || strings.Contains(detail, "secret") {
		t.Fatalf("detail=%s err=%v", detail, e)
	}
	for _, bad := range []string{strings.Replace(raw, `"finished":3`, `"finished":1`, 1), strings.Replace(raw, `"quantity":10`, `"quantity":11`, 1), strings.Replace(raw, `"service":"ttts"`, `"service":"hqt"`, 1)} {
		if _, _, _, _, e := jzParseProgress(&jzClient{}, row, gjson.Parse(bad)); e == nil {
			t.Fatal("accepted inconsistent progress")
		}
	}
}

func TestJuziAddDuplicateRequestReturnsOriginalWithoutDebitOrUpstreamCall(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	pjSupplierTestCache(t)
	source := HuoyuanRow{Hid: "88", Name: "橘子", URL: "https://supplier.example", User: "supplier-uid", Pass: "supplier-key", Status: 1}
	HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
	c, e := jzNewHTTPClient(source.URL, source.User, source.Pass, nil)
	if e != nil {
		t.Fatal(e)
	}
	row.SourceID = c.sourceID
	form, e := jzDecodeForm(row)
	if e != nil {
		t.Fatal(e)
	}
	req := jzAddRequest{jzForm: form, RequestID: strings.Repeat("a", 32), QuoteToken: "not-needed-for-original-request"}
	body, e := json.Marshal(req)
	if e != nil {
		t.Fatal(e)
	}
	lock := jzAccountLockKey(c.sourceID, row.Service, row.School, row.User)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, req.RequestID).WillReturnRows(jzCoreOpRows(jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, Kind: "order", State: "success", PayloadHash: jzDigest(form)}))
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	request := httptest.NewRequest(http.MethodPost, "/api/juzi/order/add", strings.NewReader(string(body)))
	request = request.WithContext(context.WithValue(request.Context(), "userID", row.UID))
	response := httptest.NewRecorder()
	jzAddHandler(response, request)
	if response.Code != http.StatusOK || gjson.Get(response.Body.String(), "data.id").Int() != row.ID || gjson.Get(response.Body.String(), "data.state").String() != "confirmed" {
		t.Fatalf("response %d %s", response.Code, response.Body.String())
	}
}
func TestJuziRecoverRequiresOriginalOwnerEvenForAdministrator(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(int64(7), int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	request := httptest.NewRequest(http.MethodPost, "/api/juzi/order/recover", strings.NewReader(`{"id":7}`))
	request = request.WithContext(context.WithValue(request.Context(), "userID", int64(1)))
	response := httptest.NewRecorder()
	jzRecoverHandler(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("administrator resumed foreign request: %d %s", response.Code, response.Body.String())
	}
}
func TestJuziReserveCommitUncertaintyRetainsOriginalRequestIdentity(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	form := jzClientModelForm("ttts")
	req := jzAddRequest{jzForm: form, RequestID: strings.Repeat("a", 32)}
	mock.ExpectBegin()
	jzCoreRate(mock, 2, "1")
	mock.ExpectExec("INSERT INTO xl_study_jz_order").WillReturnResult(sqlmock.NewResult(7, 1))
	mock.ExpectExec("INSERT INTO xl_study_jz_operation").WillReturnResult(sqlmock.NewResult(8, 1))
	jzCoreBalance(mock, 2, "-10.0000", "90.0000", "橘子运动下单预扣")
	mock.ExpectCommit().WillReturnError(fmt.Errorf("commit response lost"))
	op, e := jzReserveOrder(context.Background(), &jzClient{sourceID: "source"}, 2, req, jzQuote{Amount: "10", UnitPrice: "1", ChargeRate: decimal.NewFromInt(1)})
	if e == nil || op.ID != 8 || op.OrderID != 7 {
		t.Fatalf("uncertain saved request identity lost: %+v %v", op, e)
	}
}
func TestJuziRenewQuoteUsesHistoricalEffectiveUnitRegardlessOfOrderDate(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.UnitPrice = decimal.RequireFromString("1.5")
	oldConfig, oldRates := configCache, UserAddpriceCache
	configCache = NewRedisJSONCache[string, string](-1, "jz-renew-config", time.Minute)
	UserAddpriceCache = NewRedisJSONCache[int64, float64](-1, "jz-renew-rate", time.Minute)
	t.Cleanup(func() { configCache, UserAddpriceCache = oldConfig, oldRates })
	configCache.Set("sports_config_juzi", `{"projects":[{"id":"ttts","price":"999","enabled":true}]}`, time.Minute)
	configCache.Set("jg_price_scale", "6", time.Minute)
	UserAddpriceCache.Set(row.UID, 1, time.Minute)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"ttts","price":"999","enabled":true}]}`))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=?")).WithArgs(row.UID).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
	for i := 0; i < 3; i++ {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("6"))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("act") != "quote" || gjson.Get(r.Form.Get("payload"), "kind").String() != "renew" {
			t.Error("wrong renewal quote request")
		}
		fmt.Fprint(w, `{"code":1,"amount":"1.00"}`)
	}))
	defer server.Close()
	c, e := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if e != nil {
		t.Fatal(e)
	}
	form, e := jzDecodeForm(row)
	if e != nil {
		t.Fatal(e)
	}
	form.StartDate = "2020-01-01"
	row.Payload, e = jzEncode(form)
	if e != nil {
		t.Fatal(e)
	}
	quote, e := jzRenewQuote(context.Background(), c, row, 3)
	if e != nil || quote.Amount != "4.500000" {
		t.Fatalf("historical original rate changed: %+v %v", quote, e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}

func TestJuziPreparedOperationUsesQuotedAmountAndDurableRequest(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.State = "pending"
	row.YID = 0
	rid := strings.Repeat("c", 32)
	calls := []string{}
	payload, e := jzEncode(map[string]any{"school": row.School, "user": row.User, "sportNum": 10})
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		act := r.Form.Get("act")
		calls = append(calls, act)
		p := gjson.Parse(r.Form.Get("payload"))
		switch act {
		case "operation":
			fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"not_found"}`, rid)
		case "quote":
			if p.Get("requestId").String() != rid || p.Get("kind").String() != "order" {
				t.Error("quote changed original request")
			}
			fmt.Fprint(w, `{"code":1,"amount":"1.2345"}`)
		case "order":
			if p.Get("quotedAmount").String() != "1.2345" || p.Get("requestId").String() != rid {
				t.Error("mutation changed amount or request id")
			}
			fmt.Fprintf(w, `{"code":1,"id":31,"requestId":%q,"operationState":"success","operationKind":"order","receipt":{"orderId":31,"service":"ttts","school":%q,"account":%q,"quantity":10}}`, rid, row.School, row.User)
		default:
			t.Errorf("unexpected action %s", act)
		}
	}))
	defer server.Close()
	c, e := jzNewHTTPClient(server.URL, "1", "key", server.Client())
	if e != nil {
		t.Fatal(e)
	}
	row.SourceID = c.sourceID
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "prepared", SourceRequest: rid, Quantity: 10, Payload: payload}
	jzCoreGet(mock, row)
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_operation SET state='unknown' WHERE id=? AND state IN ('prepared','unknown')")).WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='acknowledged'").WithArgs(sqlmock.AnyArg(), int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	ack := op
	ack.State = "acknowledged"
	ack.Receipt = `{"orderId":31,"quantity":10}`
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(ack))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(int64(7)).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectExec("UPDATE xl_study_jz_order SET yid=").WithArgs(int64(31), int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	row.YID = 31
	row.State = "confirmed"
	jzCoreGet(mock, row)
	got, e := jzRunOperation(context.Background(), c, op)
	if e != nil || got.YID != 31 {
		t.Fatalf("got=%+v err=%v", got, e)
	}
	if strings.Join(calls, ",") != "operation,quote,order" {
		t.Fatalf("unexpected actions %v", calls)
	}
}
func TestJuziInvalidUpstreamQuotesNeverSubmitPurchase(t *testing.T) {
	for _, raw := range []string{`{"code":1}`, `{"code":1,"amount":"-1"}`, `{"code":1,"amount":"1.12345"}`} {
		t.Run(raw, func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			row.State = "pending"
			rid := strings.Repeat("c", 32)
			calls := []string{}
			payload, e := jzEncode(map[string]any{"school": row.School, "user": row.User})
			if e != nil {
				t.Fatal(e)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				act := r.Form.Get("act")
				calls = append(calls, act)
				if act == "operation" {
					fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"not_found"}`, rid)
				} else if act == "quote" {
					fmt.Fprint(w, raw)
				} else {
					t.Errorf("sent purchase despite invalid quote %s", act)
				}
			}))
			defer server.Close()
			c, e := jzNewHTTPClient(server.URL, "1", "key", server.Client())
			if e != nil {
				t.Fatal(e)
			}
			row.SourceID = c.sourceID
			jzCoreGet(mock, row)
			if _, e = jzRunOperation(context.Background(), c, jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "prepared", SourceRequest: rid, Payload: payload}); e == nil {
				t.Fatal("invalid amount accepted")
			}
			if strings.Join(calls, ",") != "operation,quote" {
				t.Fatalf("unexpected actions %v", calls)
			}
		})
	}
}

func jzCoreRate(mock sqlmock.Sqlmock, uid int64, rate string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=? FOR UPDATE")).WithArgs(uid).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow(rate))
}
func TestJuziRateRebaseMatchesWalletValueAndEachPurchasePart(t *testing.T) {
	parts := []jzOperation{{Quantity: 10, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}, {Quantity: 5, Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(2)}}
	amount, e := jzRefundAmount(parts, 8, decimal.RequireFromString("0.5"))
	if e != nil || amount.String() != "4" {
		t.Fatalf("refund rebasing=%s err=%v", amount, e)
	}
	full, e := jzRefundAmount(parts, 15, decimal.RequireFromString("0.5"))
	if e != nil || full.String() != "7.5" {
		t.Fatalf("full refund rebasing=%s err=%v", full, e)
	}
	for _, rate := range []decimal.Decimal{decimal.Zero, decimal.NewFromInt(-1)} {
		if _, e = jzRebase(decimal.NewFromInt(10), rate, decimal.NewFromInt(1)); e == nil {
			t.Fatal("invalid original rate accepted")
		}
	}
}
func TestJuziDebitRejectsRateChangeBeforeAnyOrderInsert(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	mock.ExpectBegin()
	jzCoreRate(mock, 2, "0.5")
	mock.ExpectRollback()
	req := jzAddRequest{jzForm: jzClientModelForm("ttts"), RequestID: strings.Repeat("a", 32)}
	op, e := jzReserveOrder(context.Background(), &jzClient{sourceID: "source"}, 2, req, jzQuote{Amount: "10", UnitPrice: "1", ChargeRate: decimal.NewFromInt(1)})
	if e == nil || op.ID != 0 {
		t.Fatalf("changed rate charged: %+v %v", op, e)
	}
}
func TestJuziRejectedPurchaseRefundUsesCurrentLockedRate(t *testing.T) {
	mock := xtTestDB(t)
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "unknown", Amount: decimal.NewFromInt(10), ChargeRate: decimal.NewFromInt(1)}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	jzCoreRate(mock, 2, "0.5")
	jzCoreBalance(mock, 2, "5.000000", "50.0000", "橘子运动请求退回")
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_order SET state='rejected',status='提交失败',refund_amount=? WHERE id=? AND state='pending'")).WithArgs("5", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_operation SET state='rejected',payload='',message=? WHERE id=?")).WithArgs("未受理", int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if e := jzRejectOperation(context.Background(), 8, "未受理"); e != nil {
		t.Fatal(e)
	}
	op.State = "rejected"
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	mock.ExpectCommit()
	if e := jzRejectOperation(context.Background(), 8, "未受理"); e != nil {
		t.Fatal(e)
	}
}
func TestJuziExecutionRecordsPreserveMultilineText(t *testing.T) {
	for _, records := range []string{`"第一天完成\n第二天完成"`, `["第一天完成\n第二天完成"]`} {
		detail := jzSafeDetail(&jzClient{}, gjson.Parse(`{"records":`+records+`}`))
		raw, e := json.Marshal(detail)
		if e != nil {
			t.Fatal(e)
		}
		if len(gjson.GetBytes(raw, "records").Array()) != 2 {
			t.Fatalf("lost multiline execution records: %s", raw)
		}
	}
}
func TestJuziRateQuoteTokenRejectsChangedRateEvenWhenRoundedTotalMatches(t *testing.T) {
	f := jzClientModelForm("ttts")
	intent := []any{f, "1"}
	token := jzMakeQuote("source", 2, "order", intent, "0.01")
	if e := jzCheckQuote("source", 2, "order", []any{f, "0.99"}, "0.01", token); e == nil {
		t.Fatal("quote accepted a changed rate hidden by total rounding")
	}
}
func TestJuziRebasedZeroRejectionStillCompletesWithoutNoopDebit(t *testing.T) {
	mock := xtTestDB(t)
	op := jzOperation{ID: 8, UID: 2, OrderID: 7, Kind: "order", State: "unknown", Amount: decimal.RequireFromString("0.000001"), ChargeRate: decimal.NewFromInt(1)}
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(op))
	jzCoreRate(mock, 2, "0.1")
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_order SET state='rejected',status='提交失败',refund_amount=? WHERE id=? AND state='pending'")).WithArgs("0", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_operation SET state='rejected',payload='',message=? WHERE id=?")).WithArgs("未受理", int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if e := jzRejectOperation(context.Background(), 8, "未受理"); e != nil {
		t.Fatal(e)
	}
}
func TestJuziRecoverReportsOriginalRejectionAfterSchedulerSettlement(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.State = "rejected"
	row.YID = 0
	row.PendingRequest = ""
	rid := strings.Repeat("a", 32)
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, Kind: "order", State: "rejected", RequestID: rid, Message: "上游明确未受理"}
	pjSupplierTestCache(t)
	source := HuoyuanRow{Hid: "88", Name: "橘子", URL: "https://supplier.example", User: "supplier-uid", Pass: "supplier-key", Status: 1}
	HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
	c, e := jzNewHTTPClient(source.URL, source.User, source.Pass, nil)
	if e != nil {
		t.Fatal(e)
	}
	row.SourceID = c.sourceID
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid).WillReturnRows(jzCoreOpRows(op))
	lock := jzAccountLockKey(c.sourceID, row.Service, row.School, row.User)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE order_id=? AND state IN ('prepared','unknown','acknowledged') ORDER BY id LIMIT 1")).WithArgs(row.ID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid).WillReturnRows(jzCoreOpRows(op))
	request := httptest.NewRequest(http.MethodPost, "/api/juzi/order/recover", strings.NewReader(fmt.Sprintf(`{"id":7,"requestId":%q}`, rid)))
	request = request.WithContext(context.WithValue(request.Context(), "userID", row.UID))
	response := httptest.NewRecorder()
	jzRecoverHandler(response, request)
	if response.Code != 400 || gjson.Get(response.Body.String(), "data.operation_state").String() != "rejected" {
		t.Fatalf("rejection presented as success: %d %s", response.Code, response.Body.String())
	}
}
