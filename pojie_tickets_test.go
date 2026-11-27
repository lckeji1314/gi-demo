package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

const pjTicketTestRequestID = "00000000-0000-4000-8000-000000000008"

func pjTicketTestCaches(t *testing.T) {
	t.Helper()
	pjTestConfigCaches(t)
	old := UserCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "pojie-ticket-users", time.Minute)
	t.Cleanup(func() { UserCache = old })
}

func pjTicketTestRole(mock sqlmock.Sqlmock, admin bool) {
	role := "role_user"
	if admin {
		role = "role_admin"
	}
	mock.ExpectQuery("SELECT name, avatar, roles, permissions, active,").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(role))
}

func pjTicketTestLock(mock sqlmock.Sqlmock, key string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
}

func pjTicketTestUnlock(mock sqlmock.Sqlmock, key string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(key).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
}

func pjTicketTestRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	return r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
}

func pjTicketTestConfig(t *testing.T, mock sqlmock.Sqlmock, base string) string {
	t.Helper()
	_ = xtTestEncryptedForm(t)
	row := HuoyuanRow{Hid: "pojie-test-source", Pt: "other-platform", Name: "破界", URL: base, User: "dummy-account", Pass: "dummy-test-key", Status: 1}
	if err := EncryptHuoyuanFields(&row); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2")).WithArgs("破界").WillReturnRows(sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"}).AddRow(row.Hid, row.Pt, row.Name, row.URL, row.User, row.Pass, row.Status))
	return pjDigest([]string{base, "dummy-account"})
}

func pjTicketTestOrder(mock sqlmock.Sqlmock, source string, admin bool) {
	pjTicketTestRole(mock, admin)
	query := pjOrderSelect + " WHERE id=? AND uid=?"
	args := []any{int64(12), int64(2)}
	rows := sqlmock.NewRows([]string{"id", "uid", "yid", "source_id", "state"}).AddRow(12, 2, "remote-order", source, "confirmed")
	if admin {
		mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect + " WHERE id=?")).WithArgs(int64(12)).WillReturnRows(rows)
	} else {
		mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(args[0], args[1]).WillReturnRows(rows)
	}
}

func pjTicketTestTicket(mock sqlmock.Sqlmock, state string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket WHERE id=?")).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id", "uid", "up_id", "request_id", "content", "state", "status"}).AddRow(8, 12, 2, "80", pjTicketTestRequestID, "初始问题", state, 0))
}

func pjTicketTestFinishRefresh(mock sqlmock.Sqlmock, status int, latest *sqlmock.Rows) {
	if status != 2 {
		if latest == nil {
			latest = sqlmock.NewRows([]string{"id", "is_admin", "is_source"})
		}
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND state='confirmed' ORDER BY created_at DESC,id DESC LIMIT 1")).WithArgs(int64(8)).WillReturnRows(latest)
	}
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket SET status=? WHERE id=?")).WithArgs(status, int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

func pjTicketTestDetail(status int, messages string) string {
	return fmt.Sprintf(`{"code":1,"data":{"gid":80,"yid":"remote-order","status":%d,"messages":%s}}`, status, messages)
}

func TestPojieTicketOwnershipRejectsForeignOrder(t *testing.T) {
	pjTicketTestCaches(t)
	mock := xtTestDB(t)
	pjTicketTestTicket(mock, "confirmed")
	pjTicketTestRole(mock, false)
	mock.ExpectQuery(regexp.QuoteMeta(pjOrderSelect+" WHERE id=? AND uid=?")).WithArgs(int64(12), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	r := pjTicketTestRequest(http.MethodGet, "/ticket/detail?id=8&order_id=12", "")
	if _, _, err := pjTicketForRequest(r.Context(), r, 8); err == nil {
		t.Fatal("ticket could be read without access to its order")
	}
}

func TestPojieTicketCreateRetryNeverResends(t *testing.T) {
	for _, state := range []string{"pending", "confirmed", "rejected"} {
		t.Run(state, func(t *testing.T) {
			pjTicketTestCaches(t)
			mock := xtTestDB(t)
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
			defer server.Close()
			base := server.URL + "/pojie/upstream.php"
			source := pjDigest([]string{base, "dummy-account"})
			pjTicketTestOrder(mock, source, false)
			pjTicketTestConfig(t, mock, base)
			pjTicketTestLock(mock, "pojie:ticket-order:12")
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket WHERE uid=? AND request_id=?")).WithArgs(int64(2), pjTicketTestRequestID).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id", "uid", "content", "state"}).AddRow(8, 12, 2, "初始问题", state))
			pjTicketTestUnlock(mock, "pojie:ticket-order:12")
			w := httptest.NewRecorder()
			pjTicketAddHandler(w, pjTicketTestRequest(http.MethodPost, "/ticket/add", `{"order_id":12,"content":"初始问题","request_id":"`+pjTicketTestRequestID+`"}`))
			if w.Code != 200 || gjson.Get(w.Body.String(), "data.state").String() != state || hits.Load() != 0 {
				t.Fatalf("retry changed or resent ticket: %s (calls %d)", w.Body.String(), hits.Load())
			}
		})
	}
}

func TestPojieTicketCreatePersistsBeforeSendAndKeepsUncertainty(t *testing.T) {
	for _, tc := range []struct {
		name, response, state string
		reserveFails          bool
	}{
		{"accepted", `{"code":1,"gid":80}`, "confirmed", false},
		{"lost response", `<html>timeout</html>`, "pending", false},
		{"explicit rejection", `{"code":0,"msg":"反馈被拒绝"}`, "rejected", false},
		{"database failure", `{"code":1,"gid":80}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pjTicketTestCaches(t)
			mock := xtTestDB(t)
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				raw, _ := io.ReadAll(r.Body)
				if gjson.GetBytes(raw, "act").String() != "ticket_submit" || gjson.GetBytes(raw, "yid").String() != "remote-order" || gjson.GetBytes(raw, "title").String() != pjTicketTitle("remote-order", pjTicketTestRequestID) {
					t.Error("ticket submission lost order or recovery identity")
				}
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			base := server.URL + "/pojie/upstream.php"
			pjTicketTestOrder(mock, pjDigest([]string{base, "dummy-account"}), false)
			pjTicketTestConfig(t, mock, base)
			pjTicketTestLock(mock, "pojie:ticket-order:12")
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket WHERE uid=? AND request_id=?")).WithArgs(int64(2), pjTicketTestRequestID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_ticket WHERE order_id=? AND state<>'rejected' AND status<>2")).WithArgs(int64(12)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			reserve := mock.ExpectExec(regexp.QuoteMeta("INSERT INTO xl_study_pj_ticket(order_id,uid,request_id,content) VALUES(?,?,?,?)")).WithArgs(int64(12), int64(2), pjTicketTestRequestID, "初始问题")
			if tc.reserveFails {
				reserve.WillReturnError(errors.New("simulated storage failure"))
			} else {
				reserve.WillReturnResult(sqlmock.NewResult(8, 1))
				if tc.state == "confirmed" {
					mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket SET up_id=?,state='confirmed' WHERE id=?")).WithArgs("80", int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
				} else if tc.state == "rejected" {
					mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket SET state='rejected',status=2 WHERE id=?")).WithArgs(int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
				}
			}
			pjTicketTestUnlock(mock, "pojie:ticket-order:12")
			w := httptest.NewRecorder()
			pjTicketAddHandler(w, pjTicketTestRequest(http.MethodPost, "/ticket/add", `{"order_id":12,"content":"初始问题","request_id":"`+pjTicketTestRequestID+`"}`))
			if tc.reserveFails {
				if w.Code != 500 || hits.Load() != 0 {
					t.Fatalf("unsaved request was sent: %s", w.Body.String())
				}
			} else if w.Code != 200 || gjson.Get(w.Body.String(), "data.state").String() != tc.state || hits.Load() != 1 {
				t.Fatalf("unexpected ticket result: %s, calls=%d", w.Body.String(), hits.Load())
			}
		})
	}
}

func TestPojieTicketLostCreationRecoversOnlyUniqueMatchingRequest(t *testing.T) {
	for _, ambiguous := range []bool{false, true} {
		t.Run(fmt.Sprintf("ambiguous=%v", ambiguous), func(t *testing.T) {
			mock := xtTestDB(t)
			var writes atomic.Int32
			ticket := pjTicket{ID: 8, OrderID: 12, UID: 2, RequestID: pjTicketTestRequestID, Content: "初始问题", State: "pending"}
			order := pjOrderRow{ID: 12, YID: "remote-order", UID: 2}
			title := pjTicketTitle(order.YID, ticket.RequestID)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				switch gjson.GetBytes(raw, "act").String() {
				case "ticket_list":
					if gjson.GetBytes(raw, "yid").String() != order.YID {
						t.Error("recovery fetched all account tickets without order scope")
					}
					rows := []map[string]any{{"gid": 70, "yid": order.YID, "title": "historical ticket"}, {"gid": 80, "yid": order.YID, "title": title}}
					if ambiguous {
						rows = append(rows, map[string]any{"gid": 81, "yid": order.YID, "title": title})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "data": rows})
				case "ticket_detail":
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 1, "data": map[string]any{"gid": 80, "yid": order.YID, "title": title, "status": 0, "messages": []map[string]any{{"id": 1, "dir": "user", "body": ticket.Content, "sent_at": "2026-10-25 10:00:00"}}}})
				default:
					writes.Add(1)
				}
			}))
			defer server.Close()
			client, _ := pjNewHTTPClient(server.URL+"/pojie/upstream.php", "dummy-account", "dummy-test-key", server.Client())
			if !ambiguous {
				mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket SET up_id=?,state='confirmed' WHERE id=? AND state='pending'")).WithArgs("80", int64(8)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectBegin()
				pjTicketTestFinishRefresh(mock, 0, nil)
			}
			got, err := pjRefreshTicket(context.Background(), client, ticket, order)
			if ambiguous && err == nil || !ambiguous && (err != nil || got.State != "confirmed" || got.UpID != "80") || writes.Load() != 0 {
				t.Fatalf("invalid creation recovery: %+v, %v, writes %d", got, err, writes.Load())
			}
		})
	}
}

func TestPojieTicketRefreshMergesNullableReplyAndDeduplicatesSource(t *testing.T) {
	mock := xtTestDB(t)
	longID := strings.Repeat("a", 80)
	body := pjTicketTestDetail(0, fmt.Sprintf(`[{"id":1,"dir":"user","body":"初始问题","sent_at":"2026-10-25 10:00:00"},{"id":2,"dir":"user","body":"我的补充","sent_at":"2026-10-25 10:02:00"},{"id":"%s","dir":"up","body":"已处理","sent_at":"2026-10-25 10:03:00"}]`, longID))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
	defer server.Close()
	client, _ := pjNewHTTPClient(server.URL+"/pojie/upstream.php", "dummy-account", "dummy-test-key", server.Client())
	ticket := pjTicket{ID: 8, UpID: "80", Content: "初始问题", State: "confirmed"}
	order := pjOrderRow{YID: "remote-order"}
	for attempt := 0; attempt < 2; attempt++ {
		mock.ExpectBegin()
		for _, id := range []string{"2", longID} {
			exists := attempt
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND remote_id=?")).WithArgs(int64(8), id).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(exists))
			if attempt == 0 && id == "2" {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND content=? AND is_admin=0 AND remote_id IS NULL AND state IN ('pending','confirmed') AND created_at<=? ORDER BY id LIMIT 1 FOR UPDATE")).WithArgs(int64(8), "我的补充", "2026-10-25 10:02:00").WillReturnRows(sqlmock.NewRows([]string{"id", "remote_id", "content", "state"}).AddRow(9, nil, "我的补充", "pending"))
				mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket_message SET remote_id=?,state='confirmed',created_at=? WHERE id=?")).WithArgs("2", "2026-10-25 10:02:00", int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if attempt == 0 && id == longID {
				requestID := "remote-" + pjDigest([]string{"80", longID})[:48]
				mock.ExpectExec(regexp.QuoteMeta("INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,remote_id,content,is_admin,is_source,state,created_at) VALUES(?,?,?,?,?,?,'confirmed',?)")).WithArgs(int64(8), requestID, longID, "已处理", false, true, "2026-10-25 10:03:00").WillReturnResult(sqlmock.NewResult(10, 1))
			}
		}
		pjTicketTestFinishRefresh(mock, 1, sqlmock.NewRows([]string{"id", "remote_id", "is_admin", "is_source"}).AddRow(10, longID, false, true))
		got, err := pjRefreshTicket(context.Background(), client, ticket, order)
		if err != nil || got.Status != 1 {
			t.Fatalf("merge attempt %d: %+v %v", attempt, got, err)
		}
	}
}

func TestPojieTicketOldEchoCannotConfirmNewPendingReply(t *testing.T) {
	mock := xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, pjTicketTestDetail(0, `[{"id":1,"dir":"user","body":"初始问题","sent_at":"2026-10-25 10:00:00"},{"id":2,"dir":"user","body":"相同补充","sent_at":"2026-10-25 10:01:00"}]`))
	}))
	defer server.Close()
	client, _ := pjNewHTTPClient(server.URL+"/pojie/upstream.php", "dummy-account", "dummy-test-key", server.Client())
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND remote_id=?")).WithArgs(int64(8), "2").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	// The older echo must not select a pending local message created at 10:05.
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND content=? AND is_admin=0 AND remote_id IS NULL AND state IN ('pending','confirmed') AND created_at<=? ORDER BY id LIMIT 1 FOR UPDATE")).WithArgs(int64(8), "相同补充", "2026-10-25 10:01:00").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,remote_id,content,is_admin,is_source,state,created_at) VALUES(?,?,?,?,?,?,'confirmed',?)")).WithArgs(int64(8), "remote-"+pjDigest([]string{"80", "2"})[:48], "2", "相同补充", false, false, "2026-10-25 10:01:00").WillReturnResult(sqlmock.NewResult(10, 1))
	pjTicketTestFinishRefresh(mock, 0, sqlmock.NewRows([]string{"id", "is_admin", "is_source"}).AddRow(10, false, false))
	if _, err := pjRefreshTicket(context.Background(), client, pjTicket{ID: 8, UpID: "80", Content: "初始问题"}, pjOrderRow{YID: "remote-order"}); err != nil {
		t.Fatal(err)
	}
}

func TestPojieTicketReplyRetryNeverResendsNullableLocalMessage(t *testing.T) {
	pjTicketTestCaches(t)
	mock := xtTestDB(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer server.Close()
	base := server.URL + "/pojie/upstream.php"
	pjTicketTestLock(mock, "pojie:ticket:8")
	pjTicketTestTicket(mock, "confirmed")
	pjTicketTestOrder(mock, pjDigest([]string{base, "dummy-account"}), false)
	pjTicketTestConfig(t, mock, base)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND request_id=?")).WithArgs(int64(8), pjTicketTestRequestID).WillReturnRows(sqlmock.NewRows([]string{"id", "remote_id", "content", "state"}).AddRow(9, nil, "我的补充", "pending"))
	pjTicketTestUnlock(mock, "pojie:ticket:8")
	w := httptest.NewRecorder()
	pjTicketReplyHandler(w, pjTicketTestRequest(http.MethodPost, "/ticket/reply", `{"id":8,"content":"我的补充","request_id":"`+pjTicketTestRequestID+`"}`))
	if w.Code != 200 || hits.Load() != 0 || gjson.Get(w.Body.String(), "data.state").String() != "pending" {
		t.Fatalf("existing pending reply was resent: %s, calls=%d", w.Body.String(), hits.Load())
	}
}

func TestPojieTicketReplySynchronizesBeforeSendingAndPreservesTimeout(t *testing.T) {
	pjTicketTestCaches(t)
	mock := xtTestDB(t)
	var detailHits, replyHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch gjson.GetBytes(raw, "act").String() {
		case "ticket_detail":
			detailHits.Add(1)
			fmt.Fprint(w, pjTicketTestDetail(0, `[{"id":1,"dir":"user","body":"初始问题","sent_at":"2026-10-25 10:00:00"}]`))
		case "ticket_reply":
			replyHits.Add(1)
			if detailHits.Load() != 1 {
				t.Error("reply sent before importing old echoes")
			}
			w.WriteHeader(http.StatusGatewayTimeout)
		}
	}))
	defer server.Close()
	base := server.URL + "/pojie/upstream.php"
	pjTicketTestLock(mock, "pojie:ticket:8")
	pjTicketTestTicket(mock, "confirmed")
	pjTicketTestOrder(mock, pjDigest([]string{base, "dummy-account"}), false)
	pjTicketTestConfig(t, mock, base)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND request_id=?")).WithArgs(int64(8), pjTicketTestRequestID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	pjTicketTestRole(mock, false)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND state='pending'")).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectBegin()
	pjTicketTestFinishRefresh(mock, 0, nil)
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,content,is_admin,state) VALUES(?,?,?,0,'pending')")).WithArgs(int64(8), pjTicketTestRequestID, "我的补充").WillReturnResult(sqlmock.NewResult(9, 1))
	pjTicketTestUnlock(mock, "pojie:ticket:8")
	w := httptest.NewRecorder()
	pjTicketReplyHandler(w, pjTicketTestRequest(http.MethodPost, "/ticket/reply", `{"id":8,"content":"我的补充","request_id":"`+pjTicketTestRequestID+`"}`))
	if w.Code != 200 || gjson.Get(w.Body.String(), "data.state").String() != "pending" || replyHits.Load() != 1 {
		t.Fatalf("uncertain reply not preserved: %s, calls=%d", w.Body.String(), replyHits.Load())
	}
}

func TestPojieTicketDirectAdminReplyRollsBackAtomically(t *testing.T) {
	pjTicketTestCaches(t)
	mock := xtTestDB(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer server.Close()
	base := server.URL
	pjTicketTestLock(mock, "pojie:ticket:8")
	pjTicketTestTicket(mock, "confirmed")
	pjTicketTestOrder(mock, pjDigest([]string{base, "dummy-account"}), true)
	pjTicketTestConfig(t, mock, base)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND request_id=?")).WithArgs(int64(8), pjTicketTestRequestID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	pjTicketTestRole(mock, true)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND state='pending'")).WithArgs(int64(8)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,content,is_admin,state) VALUES(?,?,?,1,'confirmed')")).WithArgs(int64(8), pjTicketTestRequestID, "我的补充").WillReturnResult(sqlmock.NewResult(9, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_pj_ticket SET status=1 WHERE id=?")).WithArgs(int64(8)).WillReturnError(errors.New("simulated write failure"))
	mock.ExpectRollback()
	pjTicketTestUnlock(mock, "pojie:ticket:8")
	w := httptest.NewRecorder()
	pjTicketReplyHandler(w, pjTicketTestRequest(http.MethodPost, "/ticket/reply", `{"id":8,"content":"我的补充","request_id":"`+pjTicketTestRequestID+`"}`))
	if w.Code != 500 || hits.Load() != 0 {
		t.Fatalf("failed local admin reply was sent or committed: %s", w.Body.String())
	}
}

func TestPojieTicketRejectsMalformedRemoteDetails(t *testing.T) {
	for _, body := range []string{
		`{"code":1,"data":{"gid":80,"yid":"foreign-order","status":0,"messages":[]}}`,
		`{"code":1,"data":{"gid":true,"yid":"remote-order","status":0,"messages":[]}}`,
		`{"code":1,"data":{"gid":80,"yid":"remote-order","status":0}}`,
		`{"code":1,"data":{"gid":80,"yid":"remote-order","status":"closed","messages":[]}}`,
	} {
		t.Run(body, func(t *testing.T) {
			_ = xtTestDB(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			defer server.Close()
			client, _ := pjNewHTTPClient(server.URL+"/pojie/upstream.php", "dummy-account", "dummy-test-key", server.Client())
			if _, err := pjRefreshTicket(context.Background(), client, pjTicket{ID: 8, UpID: "80"}, pjOrderRow{YID: "remote-order"}); err == nil {
				t.Fatal("malformed response updated ticket")
			}
		})
	}
}

func TestPojieTicketNullableRemoteIDCanScan(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT remote_id FROM").WillReturnRows(sqlmock.NewRows([]string{"remote_id"}).AddRow(nil))
	var message pjTicketMessage
	if err := db.Get(&message, "SELECT remote_id FROM xl_study_pj_ticket_message LIMIT 1"); err != nil || message.RemoteID != (sql.NullString{}) {
		t.Fatalf("unsent local reply cannot be read: %+v %v", message, err)
	}
}
