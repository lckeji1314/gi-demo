package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func jzPHPTestRequest(t *testing.T, uid int64, action string, payload any) *http.Request {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	form := url.Values{"act": {action}, "payload": {string(body)}}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/juzi_sport/api.php", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx := context.WithValue(r.Context(), "userID", uid)
	ctx = context.WithValue(ctx, apiDockRequestContextKey{}, true)
	return r.WithContext(ctx)
}

func jzPHPTestLock(mock sqlmock.Sqlmock, uid int64, requestID string) string {
	lock := "juzi:dock:" + jzDigest([]any{uid, requestID})[:48]
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	return lock
}

func jzPHPTestUnlock(mock sqlmock.Sqlmock, lock string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
}

func TestJuziPHPInputSeparatesEnvelopeAndPayload(t *testing.T) {
	for _, content := range []string{"application/json", "application/x-www-form-urlencoded"} {
		payload := `{"service":"ttts","login_uid":"evil","uid":1,"act":"refund","quoteToken":"forged","school":"测试大学","user":"student","pass":"a'b","sportNum":"10","runWeekTimes":"5","norunWeekDay":[6,7],"speedRange":["5",8]}`
		body := url.Values{"login_uid": {"actual"}, "login_key": {"secret"}, "act": {"order"}, "payload": {payload}}.Encode()
		if content == "application/json" {
			body = `{"login_uid":"actual","login_key":"secret","act":"order","payload":` + payload + `}`
		}
		r := httptest.NewRequest(http.MethodPost, "/api.php", strings.NewReader(body))
		r.Header.Set("Content-Type", content)
		envelope, values, err := jzPHPInput(r)
		if err != nil || envelope["login_uid"] != "actual" || envelope["act"] != "order" {
			t.Fatalf("bad envelope: %#v %v", envelope, err)
		}
		for _, key := range []string{"uid", "login_uid", "act", "quoteToken"} {
			if _, exists := values[key]; exists {
				t.Fatalf("nested privileged field retained: %s", key)
			}
		}
		form, err := jzPHPForm(values)
		if err != nil || form.SportNum != 10 || form.Pass != "a'b" || form.SpeedRange[0] != 5 || form.NorunWeekDay[0] != "6" {
			t.Fatalf("form conversion: %+v %v", form, err)
		}
	}
	for _, payload := range []string{"null", "[]", "{} {}", strings.Repeat("x", 12001)} {
		r := httptest.NewRequest(http.MethodPost, "/api.php", strings.NewReader(url.Values{"payload": {payload}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, _, err := jzPHPInput(r); err == nil {
			t.Fatal("invalid payload accepted")
		}
	}
}

func TestJuziPHPDockAuthIPAndActivePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, storedKey, ip string
		active              int
		want                bool
	}{
		{"valid", "secret", "192.0.2.10", 1, true},
		{"wrong key", "other", "192.0.2.10", 1, false},
		{"wrong IP", "secret", "192.0.2.11", 1, false},
		{"disabled", "secret", "192.0.2.10", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			oldConfig, oldAuth := configCache, DockAuthCache
			configCache = NewRedisJSONCache[string, string](-1, "jz-dock-test", time.Minute)
			DockAuthCache = NewRedisJSONCache[string, *DockAuthInfo](-1, "jz-dock-auth-test", time.Minute)
			t.Cleanup(func() { configCache, DockAuthCache = oldConfig, oldAuth })
			mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("agent_backend_open").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("1"))
			mock.ExpectQuery("SELECT uid, dock_key, ip_address FROM lc_study_user WHERE dock_uid").WithArgs(sha256Hex("Abc_123")).WillReturnRows(sqlmock.NewRows([]string{"uid", "dock_key", "ip_address"}).AddRow(2, sha256Hex(tc.storedKey), tc.ip))
			if tc.storedKey == "secret" && tc.ip == "192.0.2.10" {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(active,1) FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"active"}).AddRow(tc.active))
			}
			called := false
			handler := jzPHPAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if mustGetUID(r) != 2 {
					t.Error("dock owner not propagated")
				}
				jzPHPWrite(w, true, 200, "ok", nil)
			}))
			values := url.Values{"login_uid": {"Abc_123"}, "login_key": {"secret"}, "act": {"list"}, "payload": {`{"uid":1}`}}
			r := httptest.NewRequest(http.MethodPost, "/api/v1/juzi_sport/api.php", strings.NewReader(values.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Visitor-IP", "192.0.2.10")
			r.RemoteAddr = "198.51.100.20:1234"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called != tc.want || w.Code != 200 || gjson.Get(w.Body.String(), "success").Bool() != tc.want {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJuziPHPRejectsSessionWithoutDockAuthentication(t *testing.T) {
	r := jzPHPTestRequest(t, 1, "list", map[string]any{})
	r = r.WithContext(context.WithValue(r.Context(), apiDockRequestContextKey{}, false))
	w := httptest.NewRecorder()
	jzPHPHandler(w, r)
	if gjson.Get(w.Body.String(), "code").Int() != 401 {
		t.Fatal(w.Body.String())
	}
}

func TestJuziPHPRequiresExactConfirmedAmount(t *testing.T) {
	for _, amount := range []any{nil, "", "1.23456", "1.2344", "1e0", "-1.2345", "NaN", "01.23450"} {
		if jzPHPConfirmAmount(map[string]any{"quotedAmount": amount}, "1.2345") == nil {
			t.Fatalf("accepted amount %v", amount)
		}
	}
	if err := jzPHPConfirmAmount(map[string]any{"quotedAmount": "1.2345"}, "1.2345"); err != nil {
		t.Fatal(err)
	}
	if err := jzPHPConfirmAmount(map[string]any{"quotedAmount": "1.2345"}, "1.234501"); err == nil {
		t.Fatal("six decimal actual debit accepted behind rounded confirmation")
	}
}

func TestJuziPHPEverySingleOrderActionIsOwnerScopedEvenUIDOne(t *testing.T) {
	for _, action := range []string{"sync", "pass", "status", "facerecord", "renew", "refund", "refund_receipt", "quote"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			lock := ""
			if action == "renew" || action == "refund" {
				lock = jzPHPTestLock(mock, 1, strings.Repeat("a", 32))
			}
			mock.ExpectQuery(regexp.QuoteMeta(jzOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(int64(7), int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			if lock != "" {
				jzPHPTestUnlock(mock, lock)
			}
			r := jzPHPTestRequest(t, 1, action, map[string]any{"id": 7, "kind": "renew", "service": "ttts", "requestId": strings.Repeat("a", 32), "addTimes": 3})
			w := httptest.NewRecorder()
			jzPHPHandler(w, r)
			if gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJuziPHPBatchChecksEveryOwnerBeforeUpstream(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.UID = 1
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(int64(8), int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, 1, "sync_many", map[string]any{"ids": []int{7, 8}}))
	if gjson.Get(w.Body.String(), "success").Bool() {
		t.Fatal(w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJuziPHPPublicReceiptUsesLocalIDsAndActualRefund(t *testing.T) {
	row := jzCoreRow(t)
	row.SourceID, row.YID = "private-source", 999999
	row.Detail = `{"password":"hidden","orderId":999999,"records":["已完成"],"distance":2.5}`
	for _, kind := range []string{"order", "renew", "refund"} {
		op := jzOperation{ID: 8, OrderID: row.ID, UID: row.UID, RequestID: strings.Repeat("a", 32), SourceRequest: strings.Repeat("b", 32), Kind: kind, State: "success", Quantity: 3, BeforeQuantity: 10, Receipt: `{"orderId":999999,"quantity":3,"afterQuantity":13,"refundedTimes":8}`}
		if kind == "refund" {
			row.Status, row.RefundAmount = "已退款", decimal.RequireFromString("4.123456")
		}
		data, err := jzPHPOperationData(op, row)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(data)
		text := string(body)
		if strings.Contains(text, "999999") || strings.Contains(text, "private-source") || strings.Contains(text, op.SourceRequest) || gjson.Get(text, "receipt.orderId").Int() != row.ID {
			t.Fatal("private mapping leaked", text)
		}
		if kind == "renew" && (gjson.Get(text, "receipt.quantity").Int() != 3 || gjson.Get(text, "receipt.afterQuantity").Int() != 13) {
			t.Fatal(text)
		}
		if kind == "refund" && gjson.Get(text, "receipt.refundedAmount").String() != "4.123456" {
			t.Fatal("persisted credit changed", text)
		}
	}
	data, err := jzPHPOrderData(row)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(data)
	if strings.Contains(string(body), "999999") || strings.Contains(string(body), "password") || gjson.GetBytes(body, "account").String() != row.User {
		t.Fatal(string(body))
	}
}

func TestJuziPHPOperationLookupNeverSubmits(t *testing.T) {
	for _, state := range []string{"not_found", "unknown", "rejected"} {
		t.Run(state, func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			rid := strings.Repeat("a", 32)
			query := mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid)
			if state == "not_found" {
				query.WillReturnRows(jzCoreOpRows())
			} else {
				query.WillReturnRows(jzCoreOpRows(jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: rid, Kind: "order", State: state, Message: "学校未开放"}))
				jzCoreGet(mock, row)
			}
			w := httptest.NewRecorder()
			jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "operation", map[string]any{"requestId": rid}))
			if !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.operationState").String() != state {
				t.Fatal(w.Body.String())
			}
			if state == "rejected" && gjson.Get(w.Body.String(), "message").String() != "学校未开放" {
				t.Fatal("rejection reason lost", w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJuziPHPRepeatedOrderDoesNotQuoteOrDebit(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	form, err := jzDecodeForm(row)
	if err != nil {
		t.Fatal(err)
	}
	rid := strings.Repeat("a", 32)
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: rid, Kind: "order", State: "success", Quantity: 10, PayloadHash: jzDigest(form), Receipt: `{"orderId":31,"quantity":10}`}
	lock := jzPHPTestLock(mock, row.UID, rid)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid).WillReturnRows(jzCoreOpRows(op))
	jzCoreGet(mock, row)
	jzPHPTestUnlock(mock, lock)
	body, _ := json.Marshal(form)
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	payload["requestId"] = rid
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "order", payload))
	if !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.id").Int() != row.ID {
		t.Fatal(w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJuziPHPOrderQuoteKeepsFourDecimalChargeAndSignature(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	form := jzClientModelForm("ttts")
	form.StartDate, form.SportNum = jzToday(), 3
	jzNormalizeForm(&form)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"ttts","price":"0.123456","enabled":true}]}`))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.Form.Get("act") {
		case "info":
			fmt.Fprintf(w, `{"code":1,"service":"ttts","schools":[%q],"canOrder":true}`, form.School)
		case "quote":
			fmt.Fprint(w, `{"code":1,"amount":"0.2000"}`)
		default:
			t.Errorf("unexpected mutation %s", r.Form.Get("act"))
		}
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "test-uid", "test-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), jzPHPContextKey{}, true)
	quote, err := jzOrderQuote(ctx, c, 2, form)
	if err != nil || quote.Amount != "0.3705" || quote.UnitPrice != "0.1235" {
		t.Fatalf("quote=%+v err=%v", quote, err)
	}
	if err := jzCheckQuote(c.sourceID, 2, "order", []any{form, quote.ChargeRate.String()}, quote.Amount, quote.QuoteToken); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJuziPHPQuoteMismatchNeverReachesReserveOrMutation(t *testing.T) {
	for _, confirmed := range []any{nil, "0.3704", "0.370500"} {
		t.Run(fmt.Sprint(confirmed), func(t *testing.T) {
			pjTestConfigCaches(t)
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			_ = xtTestEncryptedForm(t)
			form := jzClientModelForm("ttts")
			form.StartDate, form.SportNum = jzToday(), 3
			jzNormalizeForm(&form)
			calls := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				action := r.Form.Get("act")
				calls = append(calls, action)
				if action == "info" {
					fmt.Fprintf(w, `{"code":1,"service":"ttts","schools":[%q],"canOrder":true}`, form.School)
				} else if action == "quote" {
					fmt.Fprint(w, `{"code":1,"amount":"0.2000"}`)
				} else {
					t.Errorf("unexpected mutation %s", action)
				}
			}))
			defer server.Close()
			source := HuoyuanRow{Hid: "88", Name: "橘子", URL: server.URL, User: "supplier-uid", Pass: "supplier-key", Status: 1}
			HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
			rid := strings.Repeat("a", 32)
			lock := jzPHPTestLock(mock, 2, rid)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(int64(2), rid).WillReturnRows(jzCoreOpRows())
			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"ttts","price":"0.123456","enabled":true}]}`))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
			jzPHPTestUnlock(mock, lock)
			body, _ := json.Marshal(form)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			payload["requestId"], payload["quotedAmount"] = rid, confirmed
			w := httptest.NewRecorder()
			jzPHPHandler(w, jzPHPTestRequest(t, 2, "order", payload))
			if gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.operationState").String() != "not_submitted" || strings.Join(calls, ",") != "info,quote" {
				t.Fatalf("bad confirmation handling: %s calls=%v", w.Body.String(), calls)
			}
		})
	}
}

func TestJuziPHPRecoveryUnknownNotFoundNeverResubmits(t *testing.T) {
	pjSupplierTestCache(t)
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	rid, upstreamRequest := strings.Repeat("a", 32), strings.Repeat("b", 32)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls++
		if r.Form.Get("act") != "operation" || gjson.Get(r.Form.Get("payload"), "requestId").String() != upstreamRequest {
			t.Errorf("unsafe replay: %s", r.Form.Encode())
		}
		fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"not_found","operationKind":null}`, upstreamRequest)
	}))
	defer server.Close()
	source := HuoyuanRow{Hid: "88", Name: "橘子", URL: server.URL, User: "supplier-uid", Pass: "supplier-key", Status: 1}
	HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
	c, err := jzNewHTTPClient(source.URL, source.User, source.Pass, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	row.SourceID = c.sourceID
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: rid, SourceRequest: upstreamRequest, Kind: "refund", State: "unknown"}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid).WillReturnRows(jzCoreOpRows(op))
	jzCoreGet(mock, row)
	lock := jzAccountLockKey(row.SourceID, row.Service, row.School, row.User)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=?")).WithArgs(op.ID).WillReturnRows(jzCoreOpRows(op))
	jzCoreGet(mock, row)
	jzPHPTestUnlock(mock, lock)
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "recover", map[string]any{"requestId": rid}))
	if calls != 1 || gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.operationState").String() != "unknown" {
		t.Fatalf("bad recover: %s calls=%d", w.Body.String(), calls)
	}
}
