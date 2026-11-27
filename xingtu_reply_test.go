package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

const xtReplyTestRequestID = "00000000-0000-4000-8000-000000000002"

func xtReplyTestSource(t *testing.T, mock sqlmock.Sqlmock, server *httptest.Server) string {
	t.Helper()
	_ = xtTestEncryptedForm(t)
	previousCache, previousHTTP := HuoyuanCache, xtHTTPClient
	HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](-1, "xingtu-reply-test", time.Minute)
	xtHTTPClient = server.Client()
	t.Cleanup(func() { HuoyuanCache, xtHTTPClient = previousCache, previousHTTP })
	address, _ := huoyuanEncrypt(server.URL)
	uid, _ := huoyuanEncrypt("7")
	key, _ := huoyuanEncrypt("test-key")
	mock.ExpectQuery("SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan").WithArgs("星途").WillReturnRows(sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"}).AddRow("test-source", "星途", "星途", address, uid, key, 1))
	return xtDigest([]string{"test-source", server.URL, "7"})
}

func xtReplyTestTicket(mock sqlmock.Sqlmock, content string) {
	mock.ExpectQuery("SELECT t\\.\\*,o\\.account,o\\.project_name FROM xl_study_xt_ticket .* WHERE t\\.id=\\? AND t\\.uid=\\? AND o\\.uid=\\?").WithArgs(int64(8), int64(2), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id", "uid", "yid", "content", "status"}).AddRow(8, 12, 2, "88", content, 1))
}

func xtReplyTestOrder(mock sqlmock.Sqlmock, sourceID string) {
	mock.ExpectQuery("SELECT o\\.\\*, .* FROM xl_study_xt_order o WHERE o\\.id=\\? AND o\\.uid=\\?").WithArgs(int64(12), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "source_id", "yid"}).AddRow(12, 2, sourceID, "100"))
}

func xtReplyTestLock(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT GET_LOCK").WithArgs("xingtu:ticket:8").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
}

func xtReplyTestUnlock(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT RELEASE_LOCK").WithArgs("xingtu:ticket:8").WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
}

type xtReplyContentArgument struct {
	state   string
	content *string
}

func (a xtReplyContentArgument) Match(value driver.Value) bool {
	content, ok := value.(string)
	if !ok || gjson.Get(content, "content").String() != "测试" || gjson.Get(content, "replies.0.content").String() != "测试2" || gjson.Get(content, "replies.0.state").String() != a.state {
		return false
	}
	if a.content != nil {
		*a.content = content
	}
	return true
}

func xtReplyTestRequest() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/xingtu/ticket/reply", strings.NewReader(`{"id":8,"content":"测试2","request_id":"`+xtReplyTestRequestID+`"}`))
	return r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
}

func TestXingtuTicketReplyPersistsInExistingTicket(t *testing.T) {
	for _, tc := range []struct {
		name, body, state string
		reserveFailed     bool
		ackFailed         bool
	}{
		{"accepted", `{"code":200,"data":{}}`, "confirmed", false, false},
		{"uncertain response", `<html>timeout</html>`, "pending", false, false},
		{"rejected", `{"code":400,"message":"回复被拒绝"}`, "rejected", false, false},
		{"ack save failed", `{"code":200,"data":{}}`, "pending", false, true},
		{"save failed", `{"code":200,"data":{}}`, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			stored, upstreamCalls := "", 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				if stored == "" || r.URL.Query().Get("act") != "ticket_reply" || r.PostForm.Get("id") != "88" || r.PostForm.Get("content") != "测试2" {
					t.Error("测试2必须先保存在原工单，再发给上游")
				}
				upstreamCalls++
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			xtReplyTestLock(mock)
			xtReplyTestTicket(mock, "测试")
			sourceID := xtReplyTestSource(t, mock, server)
			xtReplyTestOrder(mock, sourceID)
			reserve := mock.ExpectExec("UPDATE xl_study_xt_ticket SET content=\\?,status=\\?,updated_at=NOW\\(\\) WHERE id=\\? AND uid=\\?").WithArgs(xtReplyContentArgument{"pending", &stored}, 1, int64(8), int64(2))
			if tc.reserveFailed {
				reserve.WillReturnError(errors.New("local database unavailable"))
			} else {
				reserve.WillReturnResult(sqlmock.NewResult(0, 1))
				if tc.body != `<html>timeout</html>` {
					state := tc.state
					if tc.ackFailed {
						state = "confirmed"
					}
					ack := mock.ExpectExec("UPDATE xl_study_xt_ticket SET content=").WithArgs(xtReplyContentArgument{state, nil}, 1, int64(8), int64(2))
					if tc.ackFailed {
						ack.WillReturnError(errors.New("ack save failed"))
					} else {
						ack.WillReturnResult(sqlmock.NewResult(0, 1))
					}
				}
			}
			xtReplyTestUnlock(mock)
			w := httptest.NewRecorder()
			xtTicketReplyHandler(w, xtReplyTestRequest())
			if tc.reserveFailed {
				if w.Code != http.StatusBadRequest || upstreamCalls != 0 {
					t.Fatalf("保存失败仍发给上游: %s", w.Body.String())
				}
			} else if w.Code != http.StatusOK || upstreamCalls != 1 || gjson.Get(w.Body.String(), "data.state").String() != tc.state {
				t.Fatalf("回复场景不符: %s", w.Body.String())
			}
		})
	}
}

func TestXingtuTicketReplyRetryNeverResends(t *testing.T) {
	for _, state := range []string{"pending", "confirmed", "rejected"} {
		t.Run(state, func(t *testing.T) {
			mock := xtTestDB(t)
			content, _ := xtEncodeTicket(xtTicket{Content: "测试", Replies: []xtReply{{ID: xtReplyTestRequestID, RequestID: xtReplyTestRequestID, Content: "测试2", State: state}}})
			xtReplyTestLock(mock)
			xtReplyTestTicket(mock, content)
			xtReplyTestUnlock(mock)
			w := httptest.NewRecorder()
			xtTicketReplyHandler(w, xtReplyTestRequest())
			if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.state").String() != state {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestXingtuTicketDetailKeepsRepliesWhenUpstreamUnavailable(t *testing.T) {
	mock := xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	content, _ := xtEncodeTicket(xtTicket{Content: "测试", Replies: []xtReply{{Content: "测试2", State: "confirmed"}}})
	xtReplyTestLock(mock)
	xtReplyTestTicket(mock, content)
	sourceID := xtReplyTestSource(t, mock, server)
	xtReplyTestOrder(mock, sourceID)
	xtReplyTestUnlock(mock)
	r := httptest.NewRequest(http.MethodGet, "/xingtu/ticket/detail?id=8&order_id=12", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtTicketDetailHandler(w, r)
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.messages.0.content").String() != "测试" || !gjson.Get(w.Body.String(), "data.messages.0.is_initial").Bool() || gjson.Get(w.Body.String(), "data.messages.1.content").String() != "测试2" || !gjson.Get(w.Body.String(), "data.sync_failed").Bool() {
		t.Fatal(w.Body.String())
	}
}

func TestXingtuChatIncludesQuestionOnceAndPreservesRepeatedMessages(t *testing.T) {
	ticket := xtDecodeTicket(xtTicket{ID: 8, Content: "测试", Status: 1, CreatedAt: "2026-10-14 00:00:00"})
	// 上游创建略晚于本地，并可能以管理员身份转发原问题；后来发同样的内容仍是另一条消息。
	data := gjson.Parse(`{"created_at":"2026-10-14 00:00:02","replies":[
		{"id":"1","content":"测试","is_admin":1,"created_at":"2026-10-14 00:00:02"},
		{"id":"2","content":"测试","is_admin":0,"created_at":"2026-10-14 00:01:00"},
		{"id":"3","content":"平台已处理","is_admin":0,"created_at":"2026-10-14 00:02:00"}
	]}`)
	remote, err := xtRemoteReplies(data)
	if err != nil {
		t.Fatal(err)
	}
	ticket.Replies = xtMergeReplies(ticket.Replies, remote)
	xtMarkInitialReply(&ticket, data)
	for i := 0; i < 2; i++ {
		messages := xtTicketMessages(ticket)
		if len(messages) != 3 || !messages[0].IsInitial || messages[0].Content != "测试" || messages[0].IsAdmin != 0 || messages[0].CreatedAt != ticket.CreatedAt || messages[1].Content != "测试" || messages[2].IsSource != 1 {
			t.Fatalf("首问重复、后续相同内容丢失或平台身份不正确：%+v", messages)
		}
		encoded, err := xtEncodeTicket(ticket)
		if err != nil {
			t.Fatal(err)
		}
		ticket.Content = encoded
		ticket = xtDecodeTicket(ticket)
		ticket.Replies = xtMergeReplies(ticket.Replies, remote)
		xtMarkInitialReply(&ticket, data)
	}
}

func TestXingtuChatDoesNotMistakeSupplementForInitialQuestion(t *testing.T) {
	ticket := xtTicket{ID: 8, Content: "测试", Status: 1, CreatedAt: "2026-10-14 00:00:00"}
	remote, err := xtRemoteReplies(gjson.Parse(`{"replies":[{"id":"2","content":"测试","is_admin":1,"created_at":"2026-10-14 00:01:00"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ticket.Replies = xtMergeReplies(ticket.Replies, remote)
	xtMarkInitialReply(&ticket, gjson.Parse(`{}`))
	if messages := xtTicketMessages(ticket); len(messages) != 2 || messages[1].IsInitial {
		t.Fatalf("没有首问回显时，相同内容的后续反馈被吞掉：%+v", messages)
	}
	// 用户补充的上游回显即使与首问同一秒，也依然保留用户身份和独立记录。
	ticket.Replies = []xtReply{{ID: "local", RequestID: "request", Content: "测试", CreatedAt: ticket.CreatedAt, State: "pending"}}
	remote[0].CreatedAt = ticket.CreatedAt
	ticket.Replies = xtMergeReplies(ticket.Replies, remote)
	xtMarkInitialReply(&ticket, gjson.Parse(`{}`))
	if messages := xtTicketMessages(ticket); len(messages) != 2 || messages[1].IsInitial || messages[1].IsAdmin != 0 || messages[1].IsSource != 0 {
		t.Fatalf("本地补充被当成首问或平台消息：%+v", messages)
	}
}

func TestXingtuChatKeepsInsertionOrderWithinSameSecond(t *testing.T) {
	ticket := xtTicket{ID: 8, Content: "问题", Status: 1, CreatedAt: "2026-10-14 00:00:00"}
	remote, err := xtRemoteReplies(gjson.Parse(`{"replies":[
		{"id":"99","content":"较晚消息","is_admin":1,"created_at":"2026-10-14 00:02:00"},
		{"id":"90","content":"先保存","is_admin":0,"created_at":"2026-10-14 00:01:00"},
		{"id":"12","content":"后保存","is_admin":1,"created_at":"2026-10-14 00:01:00"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	ticket.Replies = xtMergeReplies(ticket.Replies, remote)
	ticket.Replies = xtMergeReplies(ticket.Replies, remote)
	messages := xtTicketMessages(ticket)
	if len(messages) != 4 || messages[1].Content != "先保存" || messages[2].Content != "后保存" || messages[3].Content != "较晚消息" {
		t.Fatalf("时间顺序或同秒保存顺序不稳定：%+v", messages)
	}
}

func TestXingtuRefreshDoesNotMatchInitialEchoToRepeatedSupplement(t *testing.T) {
	mock := xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":{"id":"88","order_id":"100","status":1,"created_at":"2026-10-14 00:00:00","replies":[
			{"id":"1","content":"测试","is_admin":1,"created_at":"2026-10-14 00:00:00"},
			{"id":"2","content":"测试","is_admin":1,"created_at":"2026-10-14 00:01:00"}
		]}}`))
	}))
	defer server.Close()
	c := &xtClient{base: server.URL, uid: "7", key: "test-key", sourceID: "test-source", http: server.Client()}
	ticket := xtTicket{ID: 8, OrderID: 12, UID: 2, YID: "88", Content: "测试", Status: 1, CreatedAt: "2026-10-14 00:00:00", Replies: []xtReply{{ID: "local", RequestID: "request", Content: "测试", State: "pending", CreatedAt: "2026-10-14 00:01:00"}}}
	for i := 0; i < 2; i++ {
		xtReplyTestOrder(mock, c.sourceID)
		if i == 0 {
			mock.ExpectExec("UPDATE xl_study_xt_ticket SET content=").WithArgs(sqlmock.AnyArg(), 1, int64(8), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		var err error
		ticket, err = xtRefreshTicket(context.Background(), c, ticket)
		if err != nil {
			t.Fatal(err)
		}
		messages := xtTicketMessages(ticket)
		if len(messages) != 2 || !messages[0].IsInitial || messages[1].ID != "local" || messages[1].IsAdmin != 0 || messages[1].IsSource != 0 || messages[1].State != "confirmed" || messages[1].UpstreamKey != xtDigest([]string{"id", "2"}) {
			t.Fatalf("原问题回显错误匹配到重复补充：%+v", messages)
		}
	}
}

func TestXingtuLegacyTicketAndConversationRoundTrip(t *testing.T) {
	for _, content := range []string{"测试", `{"question":"这是一段用户输入的JSON"}`} {
		legacy := xtDecodeTicket(xtTicket{Content: content})
		if legacy.Content != content || legacy.Replies == nil || len(legacy.Replies) != 0 {
			t.Fatal("旧工单问题被覆盖")
		}
		legacy.Replies = []xtReply{{ID: "local-1", Content: "测试2", State: "confirmed"}}
		encoded, err := xtEncodeTicket(legacy)
		if err != nil {
			t.Fatal(err)
		}
		decoded := xtDecodeTicket(xtTicket{Content: encoded})
		if decoded.Content != content || len(decoded.Replies) != 1 || decoded.Replies[0].Content != "测试2" {
			t.Fatal("原工单内容或补充丢失")
		}
	}
}

func TestXingtuTicketRefreshSavesRepliesOnExistingRecordOnce(t *testing.T) {
	mock := xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Query().Get("act") != "ticket_detail" || r.PostForm.Get("id") != "88" {
			t.Error("unexpected upstream lookup")
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"id":"88","order_id":"100","status":1,"replies":[{"id":"r2","content":"测试2","is_admin":0,"created_at":"2026-10-14 00:05:00"}]}}`))
	}))
	defer server.Close()
	c := &xtClient{base: server.URL, uid: "7", key: "test-key", sourceID: "test-source", http: server.Client()}
	ticket := xtDecodeTicket(xtTicket{ID: 8, OrderID: 12, UID: 2, YID: "88", Status: 1, Content: "测试"})
	for i := 0; i < 2; i++ {
		xtReplyTestOrder(mock, c.sourceID)
		if i == 0 {
			mock.ExpectExec("UPDATE xl_study_xt_ticket SET content=").WithArgs(xtReplyContentArgument{"confirmed", nil}, 1, int64(8), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		var err error
		ticket, err = xtRefreshTicket(context.Background(), c, ticket)
		if err != nil || ticket.Content != "测试" || len(ticket.Replies) != 1 || ticket.Replies[0].Content != "测试2" {
			t.Fatalf("original ticket or supplement lost: %+v %v", ticket, err)
		}
	}
}

func TestXingtuRemoteReplyMergeIsIdempotent(t *testing.T) {
	remote, err := xtRemoteReplies(gjson.Parse(`{"replies":[{"id":"r2","content":"测试2","is_admin":0,"created_at":"2026-10-14T00:05:00+08:00"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	local := xtMergeReplies([]xtReply{}, remote)
	local = xtMergeReplies(local, remote)
	if len(local) != 1 || local[0].Content != "测试2" {
		t.Fatal("上游已有回复未补回或重复添加")
	}
	local = []xtReply{{ID: "local", Content: "测试2", RequestID: "request", State: "pending", CreatedAt: remote[0].CreatedAt}}
	remote[0].IsAdmin = 1
	local = xtMergeReplies(local, remote)
	if len(local) != 1 || local[0].State != "confirmed" || local[0].IsAdmin != 0 || local[0].ID != "local" {
		t.Fatal("用户补充被上游回显重复添加或标成客服回复")
	}
	local = append(local, xtReply{ID: "local-2", Content: "测试2", RequestID: "request-2", State: "pending", CreatedAt: remote[0].CreatedAt})
	remote[0].ID, remote[0].UpstreamKey = "remote-2", "remote-2"
	local = xtMergeReplies(local, remote)
	if len(local) != 2 || local[1].State != "confirmed" {
		t.Fatal("分次发送相同内容被合并")
	}
}
