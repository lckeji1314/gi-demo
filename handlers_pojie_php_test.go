package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func pjPHPTestRequest(t *testing.T, uid int64, action string, input map[string]any) *http.Request {
	t.Helper()
	values := map[string]any{"act": action}
	for key, value := range input {
		values[key] = value
	}
	body, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/pojie/upstream.php", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	ctx := context.WithValue(r.Context(), "userID", uid)
	return r.WithContext(context.WithValue(ctx, apiDockRequestContextKey{}, true))
}

func pjPHPTestRow(t *testing.T, state string) pjOrderRow {
	t.Helper()
	_ = xtTestEncryptedForm(t)
	f := pjTestForm()
	f.Rule = "计分跑"
	raw, _ := json.Marshal(f)
	payload, err := huoyuanEncrypt(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return pjOrderRow{ID: 7, UID: 1, YID: "supplier-private-id", SourceID: "supplier-private-source", Payload: payload, PayloadHash: pjDigest(f), Platform: f.Platform, ProjectName: "运动世界", User: f.User, RunTimes: f.RunTimes, State: state, Status: "运行中", RefundState: "idle", Amount: decimal.RequireFromString("7.25"), UnitPrice: decimal.RequireFromString("0.25")}
}

func pjPHPTestRows(row pjOrderRow) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uid", "yid", "source_id", "request_id", "payload_hash", "payload", "platform", "project_name", "user", "run_times", "done_times", "state", "status", "refund_state", "amount", "unit_price", "refund_amount"}).AddRow(row.ID, row.UID, row.YID, row.SourceID, row.RequestID, row.PayloadHash, row.Payload, row.Platform, row.ProjectName, row.User, row.RunTimes, row.DoneTimes, row.State, row.Status, row.RefundState, row.Amount.String(), row.UnitPrice.String(), row.RefundAmount.String())
}

func TestPojiePHPInputAndFormKeepPHPFields(t *testing.T) {
	input := map[string]any{"platform": "hqt", "user": "student", "pass": "a'b\\c", "schoolno": "123", "run_times": "5", "run_days": "1,3,5", "distance": "2.50", "start_date": "2026-10-26", "start_time": "06:20", "end_time": "07:20", "use_face": "1", "runs_per_day": "1"}
	f, err := pjPHPForm(input)
	if err != nil || f.Pass != "a'b\\c" || f.RunTimes != 5 || len(f.RunDays) != 3 || f.RunDays[1] != 3 || !f.UseFace {
		t.Fatalf("form=%+v err=%v", f, err)
	}
	input["run_times"] = "1;DROP TABLE orders"
	if _, err = pjPHPForm(input); err == nil {
		t.Fatal("invalid quantity accepted")
	}
	for _, body := range []string{"null", "[]", "{} {}"} {
		r := httptest.NewRequest(http.MethodPost, "/api.php", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if _, err := pjPHPInput(r); err == nil {
			t.Fatalf("accepted invalid JSON %s", body)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api.php?uid=evil&key=secret&act=query", strings.NewReader(url.Values{"user": {"student"}, "pass": {"a'b"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	got, err := pjPHPInput(r)
	if err != nil || got["uid"] != nil || got["key"] != nil || got["act"] != "query" || got["pass"] != "a'b" {
		t.Fatalf("unexpected input: %#v %v", got, err)
	}
}

func TestPojiePHPRequestMappingIsStableAndOwnerScoped(t *testing.T) {
	ref := "pj-ticket-" + strings.Repeat("a", 48)
	first, err := pjPHPRequestID(1, ref)
	second, _ := pjPHPRequestID(1, ref)
	other, _ := pjPHPRequestID(2, ref)
	if err != nil || first != second || first == other || len(first) != 36 {
		t.Fatalf("invalid request mapping: %s %s %s", first, second, other)
	}
	for _, bad := range []string{"1", "bad request id     ", strings.Repeat("x", 65)} {
		if _, err := pjPHPRequestID(1, bad); err == nil {
			t.Fatal("invalid reference accepted")
		}
	}
	for _, bad := range []string{"7", "pjg-0", "pjg-01", "pjg--1", "pjg-1 OR 1=1"} {
		if _, err := pjPHPOrderID(bad); err == nil {
			t.Fatal("invalid order ID accepted")
		}
	}
}

func TestPojiePHPEveryOrderActionChecksOwnerEvenAdministrator(t *testing.T) {
	for _, action := range []string{"detail", "sync", "refund", "logs", "faceLink", "ticket_submit"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE id=? AND uid=?")).WithArgs(int64(7), int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			w := httptest.NewRecorder()
			pjPHPHandler(w, pjPHPTestRequest(t, 1, action, map[string]any{"yid": "pjg-7", "uid": 2}))
			if gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "code").Int() != 404 {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, action := range []string{"ticket_detail", "ticket_reply"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket WHERE id=? AND uid=?")).WithArgs(int64(8), int64(1)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			w := httptest.NewRecorder()
			pjPHPHandler(w, pjPHPTestRequest(t, 1, action, map[string]any{"gid": 8, "uid": 2}))
			if gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPojiePHPRepeatedOrderNeverCallsSupplierOrDebits(t *testing.T) {
	for _, state := range []string{"confirmed", "pending", "rejected"} {
		t.Run(state, func(t *testing.T) {
			mock := xtTestDB(t)
			row := pjPHPTestRow(t, state)
			ref := strings.Repeat("b", 32)
			request, _ := pjPHPRequestID(1, ref)
			row.RequestID = request
			mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE uid=? AND request_id=?")).WithArgs(int64(1), request).WillReturnRows(pjPHPTestRows(row))
			f, _ := pjDecodeForm(row)
			raw, _ := json.Marshal(f)
			input := map[string]any{}
			_ = json.Unmarshal(raw, &input)
			input["request_id"] = ref
			w := httptest.NewRecorder()
			pjPHPHandler(w, pjPHPTestRequest(t, 1, "order", input))
			data := gjson.Parse(w.Body.String())
			if data.Get("success").Bool() != (state == "confirmed") || data.Get("pending").Bool() != (state == "pending") || data.Get("yid").String() != "pjg-7" {
				t.Fatal(w.Body.String())
			}
			if state == "confirmed" && data.Get("money").String() != "7.25" {
				t.Fatal("missing actual charge", w.Body.String())
			}
			if strings.Contains(w.Body.String(), "supplier-private") || data.Get("data.pass").Exists() {
				t.Fatal("supplier fields exposed", w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPojiePHPRecoveryListReturnsOriginalReferenceAndLocalIDs(t *testing.T) {
	mock := xtTestDB(t)
	row := pjPHPTestRow(t, "confirmed")
	keyword := "pj-original-reference-001"
	row.RequestID, _ = pjPHPRequestID(1, keyword)
	where := "uid=? AND (id=? OR user LIKE ? OR school LIKE ? OR request_id=?)"
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_order WHERE "+where)).WithArgs(int64(1), int64(0), "%"+keyword+"%", "%"+keyword+"%", row.RequestID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?")).WithArgs(int64(1), int64(0), "%"+keyword+"%", "%"+keyword+"%", row.RequestID, 50, 0).WillReturnRows(pjPHPTestRows(row))
	w := httptest.NewRecorder()
	pjPHPHandler(w, pjPHPTestRequest(t, 1, "list", map[string]any{"keyword": keyword, "limit": 50, "uid": 42}))
	d := gjson.Parse(w.Body.String())
	if !d.Get("success").Bool() || !d.Get("data").IsArray() || d.Get("data.0.request_id").String() != keyword || d.Get("data.0.yid").String() != "pjg-7" || d.Get("data.0.money").String() != "7.25" {
		t.Fatal(w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPojiePHPRefundPublishesMoneyOnlyAfterSettlement(t *testing.T) {
	for _, state := range []string{"done", "sending"} {
		t.Run(state, func(t *testing.T) {
			mock := xtTestDB(t)
			pjTicketTestCaches(t)
			row := pjPHPTestRow(t, "confirmed")
			row.RefundState = state
			row.RefundAmount = decimal.RequireFromString("3.625")
			query := regexp.QuoteMeta(pjOrderSelect + " WHERE id=? AND uid=?")
			mock.ExpectQuery(query).WithArgs(int64(7), int64(1)).WillReturnRows(pjPHPTestRows(row))
			mock.ExpectQuery("SELECT name, avatar, roles, permissions, active,").WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_user"))
			mock.ExpectQuery(query).WithArgs(int64(7), int64(1)).WillReturnRows(pjPHPTestRows(row))
			pjTicketTestLock(mock, "pojie:order:7")
			mock.ExpectQuery(query).WithArgs(int64(7), int64(1)).WillReturnRows(pjPHPTestRows(row))
			if state == "sending" {
				mock.ExpectQuery(regexp.QuoteMeta(pjSupplierSelectSQL)).WithArgs("破界").WillReturnRows(pjSupplierRows())
			}
			pjTicketTestUnlock(mock, "pojie:order:7")
			mock.ExpectQuery(query).WithArgs(int64(7), int64(1)).WillReturnRows(pjPHPTestRows(row))
			w := httptest.NewRecorder()
			pjPHPHandler(w, pjPHPTestRequest(t, 1, "refund", map[string]any{"yid": "pjg-7"}))
			result := gjson.Parse(w.Body.String())
			if result.Get("success").Bool() != (state == "done") || result.Get("pending").Bool() != (state == "sending") {
				t.Fatal(w.Body.String())
			}
			if state == "done" {
				if result.Get("money").String() != "3.625" || result.Get("amount").String() != "3.625" || result.Get("data.refund_basis").String() != "3.625" {
					t.Fatal(w.Body.String())
				}
			} else if result.Get("money").Exists() || result.Get("amount").Exists() {
				t.Fatal("unsettled refund was published", w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPojiePHPListBindsSearchTextAndCannotChangeOwner(t *testing.T) {
	mock := xtTestDB(t)
	keyword := "' OR 1=1 --"
	where := "uid=? AND (id=? OR user LIKE ? OR school LIKE ? OR request_id=?)"
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_order WHERE "+where)).WithArgs(int64(1), int64(0), "%"+keyword+"%", "%"+keyword+"%", "").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?")).WithArgs(int64(1), int64(0), "%"+keyword+"%", "%"+keyword+"%", "", 10, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	w := httptest.NewRecorder()
	pjPHPHandler(w, pjPHPTestRequest(t, 1, "list", map[string]any{"keyword": keyword, "uid": 42}))
	if !gjson.Get(w.Body.String(), "success").Bool() {
		t.Fatal(w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPojiePHPQuoteRequiresOnlyPlatformAndCount(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_pojie").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"sportworld","price":"1.25","enabled":true}]}`))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("0.2"))
	for i := 0; i < 2; i++ {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("4"))
	}
	w := httptest.NewRecorder()
	pjPHPHandler(w, pjPHPTestRequest(t, 1, "quote", map[string]any{"platform": "sportworld", "run_times": "3"}))
	d := gjson.Parse(w.Body.String())
	if !d.Get("success").Bool() || d.Get("unit").String() != "0.25" || d.Get("money").String() != "0.75" || d.Get("data.unit").Exists() {
		t.Fatal(w.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestPojiePHPAuthRequiresDockKeyIPAndActiveAccount(t *testing.T) {
	for _, tc := range []struct {
		name, key, ip string
		active        int
		want          bool
	}{{"valid", "secret", "192.0.2.10", 1, true}, {"key", "other", "192.0.2.10", 1, false}, {"ip", "secret", "192.0.2.11", 1, false}, {"disabled", "secret", "192.0.2.10", 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			oldConfig, oldAuth := configCache, DockAuthCache
			configCache = NewRedisJSONCache[string, string](-1, "pj-dock-test", time.Minute)
			DockAuthCache = NewRedisJSONCache[string, *DockAuthInfo](-1, "pj-dock-auth-test", time.Minute)
			t.Cleanup(func() { configCache, DockAuthCache = oldConfig, oldAuth })
			mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("agent_backend_open").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("1"))
			mock.ExpectQuery("SELECT uid, dock_key, ip_address FROM lc_study_user WHERE dock_uid").WithArgs(sha256Hex("dock-id")).WillReturnRows(sqlmock.NewRows([]string{"uid", "dock_key", "ip_address"}).AddRow(1, sha256Hex(tc.key), tc.ip))
			if tc.key == "secret" && tc.ip == "192.0.2.10" {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(active,1) FROM lc_study_user WHERE uid=?")).WithArgs(int64(1)).WillReturnRows(sqlmock.NewRows([]string{"active"}).AddRow(tc.active))
			}
			called := false
			handler := pjPHPAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if mustGetUID(r) != 1 {
					t.Fatal("wrong owner")
				}
				pjPHPWrite(w, true, 200, "ok", nil)
			}))
			body := url.Values{"uid": {"dock-id"}, "key": {"secret"}, "act": {"list"}}.Encode()
			r := httptest.NewRequest(http.MethodPost, "/upstream.php", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Visitor-IP", "192.0.2.10")
			r.RemoteAddr = "198.51.100.20:1234"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called != tc.want || gjson.Get(w.Body.String(), "success").Bool() != tc.want {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPojiePHPSessionAloneAndUnsupportedRoutesAreRejected(t *testing.T) {
	r := pjPHPTestRequest(t, 1, "list", nil)
	r = r.WithContext(context.WithValue(r.Context(), apiDockRequestContextKey{}, false))
	w := httptest.NewRecorder()
	pjPHPHandler(w, r)
	if gjson.Get(w.Body.String(), "code").Int() != 401 {
		t.Fatal(w.Body.String())
	}
	router := chi.NewRouter()
	registerPojieDockEndpoints(router)
	for _, path := range []string{"/api.php", "/upstream.php"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 405 {
			t.Fatal(path, w.Code)
		}
	}
}

func TestPojiePHPTicketContentPreservesTextAndImageReferences(t *testing.T) {
	input := map[string]any{"title": "问题标题", "question": "原问题", "images": []any{"https://example.com/pojie/uploads/20261026/example.png"}, "request_id": "pj-ticket-" + strings.Repeat("a", 48)}
	content, err := pjPHPTicketContent(input, true)
	if err != nil || !strings.Contains(content, "原问题") || !strings.Contains(content, "https://example.com/") {
		t.Fatal(content, err)
	}
	first, err := pjPHPTicketRequest(1, "ticket_submit", 7, content, input)
	second, _ := pjPHPTicketRequest(1, "ticket_submit", 7, content, input)
	if err != nil || first != second {
		t.Fatal("unstable ticket request")
	}
	input["images"] = []any{"https://example.com/image.png\nforged"}
	if _, err := pjPHPTicketContent(input, true); err == nil {
		t.Fatal("malformed image accepted")
	}
	data := pjPHPTicketData(pjTicket{ID: 8, OrderID: 7, Content: "first", State: "confirmed"}, []pjTicketMessage{{ID: 2, Content: "supplier reply", IsSource: true, State: "confirmed"}, {ID: 3, Content: "pending private message", State: "pending"}})
	raw, _ := json.Marshal(data)
	if gjson.GetBytes(raw, "messages.1.dir").String() != "up" || strings.Contains(string(raw), "pending private") {
		t.Fatal(string(raw))
	}
}

// The transport seam redirects only the already-constructed example endpoint.
// PHP's production address normalizer, request envelope and decoder still run.
func TestPojiePHPToGoHTTPContract(t *testing.T) {
	php, pack := os.Getenv("PHP_BINARY"), os.Getenv("POJIE_PHP_PACKAGE")
	if php == "" || pack == "" {
		t.Skip("set PHP_BINARY and POJIE_PHP_PACKAGE for the PHP HTTP contract test")
	}
	if _, err := os.Stat(filepath.Join(pack, "pojie", "config.php")); err != nil {
		t.Fatal(err)
	}
	mock := xtTestDB(t)
	pjTestConfigCaches(t)
	oldAuth := DockAuthCache
	DockAuthCache = NewRedisJSONCache[string, *DockAuthInfo](-1, "pj-http-auth", time.Minute)
	t.Cleanup(func() { DockAuthCache = oldAuth })
	for i := 0; i < 2; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("agent_backend_open").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("1"))
		mock.ExpectQuery("SELECT uid, dock_key, ip_address FROM lc_study_user WHERE dock_uid").WithArgs(sha256Hex("fixture-uid")).WillReturnRows(sqlmock.NewRows([]string{"uid", "dock_key", "ip_address"}).AddRow(2, sha256Hex("fixture-key"), "127.0.0.1"))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(active,1) FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"active"}).AddRow(1))
		if i == 0 {
			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_pojie").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"sportworld","price":"1.25","enabled":true}]}`))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("0.2"))
			for j := 0; j < 2; j++ {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("4"))
			}
		}
	}
	router := chi.NewRouter()
	router.Route("/api/v1/pojie", registerPojieDockEndpoints)
	// Simulate the ingress proxy supplying the visitor IP for the PHP client.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Visitor-IP", "127.0.0.1")
		router.ServeHTTP(w, r)
	}))
	defer server.Close()
	script := `<?php
function pojie_cfg_raw() { return ['url'=>'https://example.com/api/v1/','admin'=>'fixture-uid','token'=>'fixture-key']; }
function pojie_http($method,$url,$headers,$raw,$timeout=40) {
    if ($url !== 'https://example.com/api/v1/pojie/upstream.php') throw new RuntimeException('Incorrect production endpoint: '.$url);
    $target=getenv('POJIE_TEST_TRANSPORT').parse_url($url,PHP_URL_PATH);
    $context=stream_context_create(['http'=>['method'=>$method,'header'=>implode("\r\n",$headers),'content'=>$raw,'timeout'=>10,'ignore_errors'=>true]]);
    $body=file_get_contents($target,false,$context);
    return pojie_docking_decode($body,200,$body!==false);
}
require getenv('POJIE_PHP_PACKAGE').'/pojie/config.php';
require getenv('POJIE_PHP_PACKAGE').'/pojie/core.php';
echo json_encode([pojie_parent('quote',['platform'=>'sportworld','run_times'=>3]),pojie_parent('unsupported')],JSON_UNESCAPED_UNICODE);
`
	path := filepath.Join(t.TempDir(), "contract.php")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, php, "-n", path)
	cmd.Env = append(os.Environ(), "POJIE_TEST_TRANSPORT="+server.URL)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PHP HTTP contract failed: %v: %s", err, output)
	}
	result := gjson.ParseBytes(output)
	if result.Get("0.code").Int() != 1 || result.Get("0.unit").String() != "0.25" || result.Get("0.money").String() != "0.75" || result.Get("1.code").Int() == 1 || result.Get("1.msg").String() != "不支持此操作" {
		t.Fatalf("PHP could not consume Go response: %s", output)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
