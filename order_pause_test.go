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
	"github.com/tidwall/gjson"
)

func TestPauseOrderLogIncludesAccountAndCourse(t *testing.T) {
	orderSyncTestCaches(t)
	mock := xtTestDB(t)
	previousLogs, previousOrderLogs := logQueue, orderLogQueue
	logQueue = make(chan LogEntry, 1)
	orderLogQueue = make(chan OrderLogEntry, 1)
	t.Cleanup(func() { logQueue, orderLogQueue = previousLogs, previousOrderLogs })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostForm.Get("oid") != "up-42" {
			t.Errorf("incorrect pause request: %v, form=%v", err, r.PostForm)
		}
		fmt.Fprint(w, `{"code":1,"msg":"暂停成功"}`)
	}))
	defer server.Close()

	mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow("role_user"))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT yid, hid, uid, user, kcname FROM lc_study_order WHERE oid = ? LIMIT 1")).WithArgs("42").
		WillReturnRows(sqlmock.NewRows([]string{"yid", "hid", "uid", "user", "kcname"}).AddRow("up-42", "7", 3, "student-42", "大学英语"))
	encryptedURL, err := huoyuanEncrypt(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT hid, pt, name, url").WithArgs("7").
		WillReturnRows(sqlmock.NewRows([]string{"hid", "url"}).AddRow("7", encryptedURL))
	mock.ExpectQuery("SELECT id, hid, action, method, path, encode").WithArgs("7", "pause_service").
		WillReturnRows(sqlmock.NewRows([]string{"method", "path", "encode", "params_json", "resp_map_json"}).
			AddRow("POST", "/pause", "form", `{"oid":"@Order.yid"}`, `{"success_path":"code","success_value":1,"map":{"msg":"msg"}}`))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_order SET status = '已暂停' WHERE oid = ?")).WithArgs("42").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT COALESCE\\(money,0\\) as money FROM lc_study_user").WithArgs(int64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("25.50"))

	r := httptest.NewRequest(http.MethodPost, "/api/order/list/pause", strings.NewReader(`{"oid":"42"}`))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(3)))
	w := httptest.NewRecorder()
	pauseOrderHandler(w, r)
	if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() {
		t.Fatalf("pause failed: status=%d body=%s", w.Code, w.Body.String())
	}
	select {
	case entry := <-logQueue:
		if entry.Title != "订单暂停" || entry.Content != "用户暂停了订单：student-42 大学英语" || entry.UID != 3 {
			t.Errorf("pause log missing order details: %+v", entry)
		}
	default:
		t.Error("pause did not enqueue a log")
	}
	select {
	case entry := <-orderLogQueue:
		if entry.OID != "42" || entry.UID != 3 {
			t.Errorf("operation log belongs to wrong order: %+v", entry)
		}
	default:
		t.Error("pause did not enqueue an order operation log")
	}
}
