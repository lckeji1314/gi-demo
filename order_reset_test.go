package main

import (
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

var resetOrderTestCases = []struct {
	name, action, field, parameter, value string
	handler                               http.HandlerFunc
}{
	{"resetCycle", "reset_cycle", "cycle", "newcycle", "7", resetCycleHandler},
	{"resetScore", "reset_score", "score", "newscore", "96", resetScoreHandler},
	{"resetDuration", "reset_duration", "duration", "newduration", "120", resetDurationHandler},
}

func TestResetOrderHandlersSendYID(t *testing.T) {
	const yid = "upstream+order/42=="
	for _, tc := range resetOrderTestCases {
		t.Run(tc.name, func(t *testing.T) {
			orderSyncTestCaches(t)
			mock := xtTestDB(t)
			previousQueue := orderLogQueue
			orderLogQueue = make(chan OrderLogEntry, 1)
			t.Cleanup(func() { orderLogQueue = previousQueue })

			received := make(chan url.Values, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api.php" || r.URL.Query().Get("act") != tc.name {
					t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
				}
				if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
					t.Errorf("unexpected Content-Type: %q", got)
				}
				if err := r.ParseForm(); err != nil {
					t.Errorf("parse upstream form: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				received <- r.PostForm
				if r.PostForm.Get("oid") != yid {
					fmt.Fprint(w, `{"code":0,"msg":"订单格式错误"}`)
					return
				}
				fmt.Fprint(w, `{"code":1,"msg":"设置成功"}`)
			}))
			defer server.Close()

			mock.ExpectQuery("SELECT yid, hid, uid FROM lc_study_order WHERE oid").WithArgs("42").
				WillReturnRows(sqlmock.NewRows([]string{"yid", "hid", "uid"}).AddRow(yid, "7", 3))
			source := HuoyuanRow{URL: server.URL, User: "demo-uid", Pass: "demo-key"}
			if err := EncryptHuoyuanFields(&source); err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery("SELECT hid, pt, name, url").WithArgs("7").
				WillReturnRows(sqlmock.NewRows([]string{"hid", "url", "user", "pass"}).AddRow("7", source.URL, source.User, source.Pass))
			params := fmt.Sprintf(`{"uid":"@Huoyuan.user","key":"@Huoyuan.pass","oid":"@Order.yid","%s":"@Input.%s"}`, tc.parameter, tc.field)
			mock.ExpectQuery("SELECT id, hid, action, method, path, encode").WithArgs("7", tc.action).
				WillReturnRows(sqlmock.NewRows([]string{"method", "path", "encode", "params_json", "resp_map_json"}).
					AddRow("POST", "/api.php?act="+tc.name, "form", params, `{"success_path":"code","success_value":1,"map":{"msg":"msg"}}`))

			body := fmt.Sprintf(`{"oid":"42","%s":" %s "}`, tc.field, tc.value)
			r := httptest.NewRequest(http.MethodPost, "/api/order/list/"+tc.name, strings.NewReader(body))
			w := httptest.NewRecorder()
			tc.handler(w, r)

			want := url.Values{"uid": {"demo-uid"}, "key": {"demo-key"}, "oid": {yid}, tc.parameter: {tc.value}}
			select {
			case got := <-received:
				if !reflect.DeepEqual(got, want) {
					t.Errorf("upstream form = %v, want %v", got, want)
				}
			default:
				t.Error("no upstream request received")
			}
			if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "message").String() != "设置成功" {
				t.Fatalf("reset failed: status=%d body=%s", w.Code, w.Body.String())
			}
			select {
			case entry := <-orderLogQueue:
				if entry.OID != "42" || entry.UID != 3 {
					t.Errorf("operation logged against wrong order: %+v", entry)
				}
			default:
				t.Error("successful reset did not enqueue an operation log")
			}
		})
	}
}

func TestResetOrderHandlersRejectMissingIdentifiers(t *testing.T) {
	for _, handler := range resetOrderTestCases {
		for _, tc := range []struct {
			name     string
			yid, hid driver.Value
			status   int
			message  string
		}{
			{"null_yid", nil, "7", http.StatusBadRequest, "订单缺少上游订单号"},
			{"empty_yid", "", "7", http.StatusBadRequest, "订单缺少上游订单号"},
			{"blank_yid", " \t ", "7", http.StatusBadRequest, "订单缺少上游订单号"},
			{"null_hid", "upstream-42", nil, http.StatusNotFound, "货源配置不存在"},
			{"empty_hid", "upstream-42", "", http.StatusNotFound, "货源配置不存在"},
			{"blank_hid", "upstream-42", " \t ", http.StatusNotFound, "货源配置不存在"},
		} {
			t.Run(handler.name+"/"+tc.name, func(t *testing.T) {
				orderSyncTestCaches(t)
				mock := xtTestDB(t)
				mock.ExpectQuery("SELECT yid, hid, uid FROM lc_study_order WHERE oid").WithArgs("42").
					WillReturnRows(sqlmock.NewRows([]string{"yid", "hid", "uid"}).AddRow(tc.yid, tc.hid, 3))

				body := fmt.Sprintf(`{"oid":"42","%s":"%s"}`, handler.field, handler.value)
				r := httptest.NewRequest(http.MethodPost, "/api/order/list/"+handler.name, strings.NewReader(body))
				w := httptest.NewRecorder()
				handler.handler(w, r)
				if w.Code != tc.status || gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "message").String() != tc.message {
					t.Fatalf("unexpected missing identifier response: status=%d body=%s", w.Code, w.Body.String())
				}
			})
		}
	}
}
