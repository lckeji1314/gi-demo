package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
	"github.com/tidwall/gjson"
)

func TestXingtuPHPInputProtectsEnvelopeAndConvertsForm(t *testing.T) {
	for _, tc := range []struct{ content, body string }{
		{"application/x-www-form-urlencoded", "login_uid=real&login_key=secret&form%5Blogin_uid%5D=other&form%5Bact%5D=delete&form%5Bproject_id%5D=1&form%5Baccount%5D=student&form%5Bpassword%5D=a%27b&form%5Bcount%5D=10&form%5Brun_days%5D=1%2C3%2C5"},
		{"application/json", `{"login_uid":"real","login_key":"secret","form":{"login_uid":"other","act":"delete","project_id":1,"account":"student","password":"a'b","count":10,"run_days":[1,3,5]}}`},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/xt/api.php?act=add", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.content)
		input, err := xtPHPInput(r)
		if err != nil {
			t.Fatal(err)
		}
		if input["login_uid"] != "real" || input["act"] != "add" {
			t.Fatal("nested credentials/action replaced envelope", input)
		}
		form, err := xtPHPForm(input)
		if err != nil || form.Password != "a'b" || form.Count != 10 || xtDays(form.RunDays) != "1,3,5" {
			t.Fatalf("form conversion failed: %+v %v", form, err)
		}
	}
}

func TestXingtuPHPReceiptsUseLocalIDs(t *testing.T) {
	payload := xtTestEncryptedForm(t)
	for _, state := range []string{"confirmed", "pending", "rejected"} {
		row := xtOrderRow{ID: 17, UID: 2, YID: "999999", SourceID: "private-source", State: state, Payload: payload, Status: 1}
		data, err := xtPHPOrderData(row)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(data)
		if strings.Contains(string(body), "999999") || strings.Contains(string(body), "private-source") {
			t.Fatal("source identifiers leaked")
		}
		want := "17"
		if state != "confirmed" {
			want = "-17"
		}
		if data["order_id"] != want || data["local_id"] != "17" {
			t.Fatalf("bad local mapping: %#v", data)
		}
		if state == "rejected" && (data["submission_state"] != "failed_refunded" || data["status"] != 8 || data["pending"] != 0) {
			t.Fatal("rejection recovery contract lost")
		}
	}
	if _, err := xtPHPOrderID(map[string]any{"order_id": "-17", "local_id": "18"}); err == nil {
		t.Fatal("conflicting local receipt accepted")
	}
}

func TestXingtuPHPForeignOrderNeverReachesUpstream(t *testing.T) {
	for _, action := range []string{"order_detail", "operation_result", "edit", "delete", "submit_ticket"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectQuery("SELECT o\\.\\*, .* WHERE o\\.id=\\? AND o\\.uid=\\?").WithArgs(int64(17), int64(3)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			r := httptest.NewRequest(http.MethodPost, "/api/v1/xt/api.php?act="+action, strings.NewReader("order_id=17"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(3)))
			w := httptest.NewRecorder()
			xtPHPHandler(w, r)
			if w.Code != 200 || gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestXingtuPHPPendingRetryDoesNotQuoteOrSubmit(t *testing.T) {
	mock := xtTestDB(t)
	payload := xtTestEncryptedForm(t)
	form := xtTestForm()
	id := "00000000-0000-4000-8000-000000000123"
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE uid=\\? AND request_id=\\?").WithArgs(int64(2), id).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "payload", "payload_hash"}).AddRow(17, 2, "pending", payload, xtDigest(form)))
	values := xtNested(xtFormValues(form))
	values.Set("request_id", id)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/xt/api.php?act=add", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtPHPHandler(w, r)
	if !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.order_id").String() != "-17" || gjson.Get(w.Body.String(), "order_submitted").Exists() {
		t.Fatal(w.Body.String())
	}
}

func xtPHPAuthFixture(t *testing.T, key, ip string) {
	t.Helper()
	mock := xtTestDB(t)
	oldConfig, oldAuth := configCache, DockAuthCache
	configCache = NewRedisJSONCache[string, string](-1, "xt-dock-test", time.Minute)
	DockAuthCache = NewRedisJSONCache[string, *DockAuthInfo](-1, "xt-dock-auth-test", time.Minute)
	t.Cleanup(func() { configCache, DockAuthCache = oldConfig, oldAuth })
	mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("agent_backend_open").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("1"))
	mock.ExpectQuery("SELECT uid, dock_key, ip_address FROM lc_study_user WHERE dock_uid").WithArgs(sha256Hex("Abc_123")).WillReturnRows(sqlmock.NewRows([]string{"uid", "dock_key", "ip_address"}).AddRow(2, sha256Hex(key), ip))
}

func TestXingtuPHPDockAuthAndIPPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, key, ip string
		ok            bool
	}{{"valid", "test-key", "192.0.2.10", true}, {"bad-key", "different", "192.0.2.10", false}, {"bad-ip", "test-key", "192.0.2.11", false}} {
		t.Run(tc.name, func(t *testing.T) {
			xtPHPAuthFixture(t, tc.key, tc.ip)
			called := false
			handler := xtPHPAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if mustGetUID(r) != 2 {
					t.Error("auth did not set owner")
				}
				xtPHPWrite(w, true, 200, "ok", nil, nil)
			}))
			r := httptest.NewRequest(http.MethodPost, "/api/v1/xt/api.php?act=add", strings.NewReader("login_uid=Abc_123&login_key=test-key&form%5Buid%5D=1"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Visitor-IP", "192.0.2.10")
			r.RemoteAddr = "198.51.100.20:1234"
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called != tc.ok || w.Code != 200 || gjson.Get(w.Body.String(), "success").Bool() != tc.ok {
				t.Fatal(w.Body.String())
			}
			if !tc.ok && gjson.Get(w.Body.String(), "order_submitted").Type != gjson.False {
				t.Fatal("auth refusal lost safe not-submitted flag")
			}
		})
	}
}

func TestXingtuPHPClientCallsGoDock(t *testing.T) {
	php := os.Getenv("PHP_BINARY")
	pkg := os.Getenv("XINGTU_PHP_PACKAGE")
	if php == "" || pkg == "" {
		t.Skip("set PHP_BINARY and XINGTU_PHP_PACKAGE for local PHP transport contract")
	}
	xtPHPAuthFixture(t, "test-key", "127.0.0.1")
	router := chi.NewRouter()
	router.Post("/api/v1/xt/api.php", xtPHPAuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mustGetUID(r) != 2 || r.URL.Query().Get("act") != "projects" {
			t.Error("wrong account/action")
		}
		xtPHPWrite(w, true, 200, "获取成功", []map[string]any{{"id": "1", "name": "模拟项目", "price": "0.123456"}}, nil)
	})).ServeHTTP)
	// Simulate the ingress proxy supplying the visitor IP for the PHP client.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Visitor-IP", "127.0.0.1")
		router.ServeHTTP(w, r)
	}))
	defer server.Close()
	script := `<?php
require $argv[1].'/xt/ApiService.php';
class LocalContractClient extends XtApiService {
 public $target;
 function __construct($target){$this->target=$target;$this->baseUrl='https://example.com/api/v1';$this->uid='Abc_123';$this->key='test-key';}
 protected function request($url,array $payload){$path=parse_url($url,PHP_URL_PATH).'?'.parse_url($url,PHP_URL_QUERY);$this->lastHttp=200;return json_decode(file_get_contents($this->target.$path,false,stream_context_create(['http'=>['method'=>'POST','header'=>'Content-Type: application/x-www-form-urlencoded','content'=>http_build_query($payload)]])),true);}
}
$api=new LocalContractClient($argv[2]);echo json_encode($api->getProjects());`
	path := filepath.Join(t.TempDir(), "client.php")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command(php, path, pkg, server.URL).CombinedOutput()
	if err != nil || gjson.GetBytes(output, "0.price").String() != "0.123456" {
		t.Fatalf("PHP to Go contract: %s %v", output, err)
	}
}

func TestXingtuUpperRequestIDIsolation(t *testing.T) {
	original := huoyuanAesKey
	defer func() { huoyuanAesKey = original }()
	huoyuanAesKey = []byte("site-one")
	client := &xtClient{sourceID: "source"}
	id := client.upperRequestID(2, "add", "same-request")
	if id != client.upperRequestID(2, "add", "same-request") || len(id) != 36 {
		t.Fatal("unstable request ID")
	}
	if id == client.upperRequestID(3, "add", "same-request") || id == client.upperRequestID(2, "edit", "same-request") {
		t.Fatal("request ID not isolated by owner/action")
	}
	huoyuanAesKey = []byte("site-two")
	if id == client.upperRequestID(2, "add", "same-request") {
		t.Fatal("request ID not isolated by installation")
	}
}
