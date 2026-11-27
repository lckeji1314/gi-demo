package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func xtTestForm() xtForm {
	return xtForm{ProjectID: "1", Account: "student", Password: "123", School: "示例大学", Distance: decimal.NewFromInt(2), Count: 10, Pace: decimal.NewFromInt(6), StartDate: "2026-10-14", RunDays: []int{1, 3, 5}}
}

func TestXingtuTicketListsRequireOrderScope(t *testing.T) {
	for _, query := range []string{"", "?order_id=0", "?order_id=-1", "?order_id=invalid"} {
		r := httptest.NewRequest(http.MethodGet, "/xingtu/tickets"+query, nil)
		r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
		w := httptest.NewRecorder()
		xtTicketsHandler(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("unscoped list accepted: %s, status %d", query, w.Code)
		}
	}
}

func TestXingtuTicketListQueriesOnlyCurrentOrder(t *testing.T) {
	mock := xtTestDB(t)
	content, _ := xtEncodeTicket(xtTicket{Content: "订单12问题", Replies: []xtReply{{Content: "测试2", State: "confirmed"}}})
	mock.ExpectQuery("SELECT o\\.\\*, .* FROM xl_study_xt_order o WHERE o\\.id=\\? AND o\\.uid=\\?").WithArgs(int64(12), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}).AddRow(12, 2))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) AS total,COALESCE(SUM(t.status<>3),0) AS open_count FROM xl_study_xt_ticket t JOIN xl_study_xt_order o ON o.id=t.order_id WHERE t.uid=? AND o.uid=? AND t.order_id=?")).WithArgs(int64(2), int64(2), int64(12)).WillReturnRows(sqlmock.NewRows([]string{"total", "open_count"}).AddRow(1, 1))
	mock.ExpectQuery(regexp.QuoteMeta(xtTicketSelect+" WHERE t.uid=? AND o.uid=? AND t.order_id=? ORDER BY t.id DESC LIMIT ? OFFSET ?")).WithArgs(int64(2), int64(2), int64(12), 20, 0).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id", "uid", "content", "status"}).AddRow(8, 12, 2, content, 1))
	r := httptest.NewRequest(http.MethodGet, "/xingtu/tickets?order_id=12", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtTicketsHandler(w, r)
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.records.0.order_id").Int() != 12 || gjson.Get(w.Body.String(), "data.records.0.content").String() != "订单12问题" || !gjson.Get(w.Body.String(), "data.has_open_ticket").Bool() {
		t.Fatal(w.Body.String())
	}
}

func TestXingtuTicketDetailsRejectDifferentOrder(t *testing.T) {
	mock := xtTestDB(t)
	xtReplyTestLock(mock)
	mock.ExpectQuery(regexp.QuoteMeta(xtTicketSelect+" WHERE t.id=? AND t.uid=? AND o.uid=?")).WithArgs(int64(8), int64(2), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id", "uid"}).AddRow(8, 12, 2))
	xtReplyTestUnlock(mock)
	r := httptest.NewRequest(http.MethodGet, "/xingtu/ticket/detail?id=8&order_id=13", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtTicketDetailHandler(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatal("another order's ticket detail was returned")
	}
}

func TestXingtuAnnouncementsBelongToProjects(t *testing.T) {
	raw := []byte(`{"announcement":"旧全局公告","projects":[{"id":"1","name":"校园跑","price":"1.0000","activationPrice":"","announcement":"校园跑公告"},{"id":"2","name":"课外跑","price":"2.0000","activationPrice":"","announcement":"课外跑公告"}]}`)
	if err := xtValidateConfig(raw); err != nil {
		t.Fatal(err)
	}
	var config xtConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	result, err := json.Marshal(config)
	if err != nil || gjson.GetBytes(result, "announcement").Exists() || gjson.GetBytes(result, "projects.0.announcement").String() != "校园跑公告" || gjson.GetBytes(result, "projects.1.announcement").String() != "课外跑公告" {
		t.Fatalf("project announcements lost or globally broadcast: %s", result)
	}
	config.Projects[0].Announcement = strings.Repeat("字", 2001)
	result, _ = json.Marshal(config)
	if xtValidateConfig(result) == nil {
		t.Fatal("oversized project announcement accepted")
	}
}
func TestXingtuPriceAndValidation(t *testing.T) {
	for _, tc := range []struct {
		method   int
		expected string
	}{{1, "12.60"}, {2, "6.30"}, {3, "0.63"}} {
		amount, err := xtCalculateFee(decimal.RequireFromString("0.63"), tc.method, 10, decimal.NewFromInt(2), 2)
		if err != nil || amount.StringFixed(2) != tc.expected {
			t.Fatalf("method %d: %v %v", tc.method, amount, err)
		}
	}
	if _, err := xtCalculateFee(decimal.NewFromInt(1), 1, 10, decimal.NewFromInt(-1), 2); err == nil {
		t.Fatal("negative distance accepted")
	}
	for _, change := range []func(*xtForm){func(f *xtForm) { f.Count = 0 }, func(f *xtForm) { f.RunDays = []int{1, 1} }, func(f *xtForm) { f.StartDate = "2026-02-30" }, func(f *xtForm) { f.RunTimeSlot = "22:30-23:30" }, func(f *xtForm) { f.Distance = decimal.NewFromInt(-1) }} {
		form := xtTestForm()
		change(&form)
		if xtValidateForm(form, xtProject{BillingMethod: 1}) == nil {
			t.Fatal("invalid form accepted")
		}
	}
	form := xtTestForm()
	form.RunTimeSlot = "22:00-23:00"
	if err := xtValidateForm(form, xtProject{BillingMethod: 1}); err != nil {
		t.Fatal(err)
	}
}
func TestXingtuQuoteBindsUserPriceAndPayload(t *testing.T) {
	c := &xtClient{base: "https://example.com", uid: "8", key: "test-key"}
	form := xtTestForm()
	token := c.quote(10, "order", form, "12.60")
	if err := c.checkQuote(10, "order", form, "12.60", token); err != nil {
		t.Fatal(err)
	}
	if c.checkQuote(11, "order", form, "12.60", token) == nil {
		t.Fatal("quote reused across users")
	}
	if c.checkQuote(10, "order", form, "0.01", token) == nil {
		t.Fatal("changed price accepted")
	}
	form.Count = 20
	if c.checkQuote(10, "order", form, "12.60", token) == nil {
		t.Fatal("changed count accepted")
	}
}
func TestXingtuURL(t *testing.T) {
	for _, base := range []string{"https://example.com", "https://example.com/", "https://example.com/api/v1", "https://example.com/xt/api.php"} {
		endpoint, err := xtAPIURL(base, "add")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(endpoint, "/xt/api.php") != 1 || !strings.HasSuffix(endpoint, "?act=add") {
			t.Fatal(endpoint)
		}
		if strings.Contains(base, "/api/v1") && !strings.Contains(endpoint, "/api/v1/xt/api.php") {
			t.Fatal(endpoint)
		}
	}
	for _, base := range []string{"ftp://example.com", "https://user:key@example.com", "https://example.com/?key=x"} {
		if _, err := xtAPIURL(base, "add"); err == nil {
			t.Fatal(base)
		}
	}
}
func TestXingtuUpstreamProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, body       string
		success, certain bool
	}{
		{"legacy", `{"code":0,"data":{"id":"9007199254740993"}}`, true, false},
		{"unified", `{"success":true,"code":200,"data":{"id":"1"}}`, true, false},
		{"explicit rejection", `{"code":-1,"msg":"余额不足","order_submitted":false}`, false, true},
		{"ambiguous", `{"code":-1,"msg":"暂无法确认"}`, false, false},
		{"pending success", `{"code":0,"data":{"pending":1,"id":1}}`, false, false},
		{"invalid", `<html>error</html>`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_ = r.ParseForm()
				if r.URL.Path != "/xt/api.php" || r.URL.Query().Get("act") != "add" || r.PostForm.Get("login_uid") != "7" || r.PostForm.Get("form[account]") != "student" {
					t.Error("unexpected upstream request")
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			c := &xtClient{base: server.URL, uid: "7", key: "test-key", http: server.Client()}
			_, err := c.call(context.Background(), "add", xtNested(xtFormValues(xtTestForm())))
			if (err == nil) != tc.success {
				t.Fatalf("unexpected error: %v", err)
			}
			if err != nil {
				var upstream *xtUpstreamError
				if !errors.As(err, &upstream) || upstream.certain != tc.certain {
					t.Fatal(err)
				}
			}
			if calls != 1 {
				t.Fatal("write was retried")
			}
		})
	}
}
func xtTestDB(t *testing.T) sqlmock.Sqlmock {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	previous := db
	db = &loggedDB{DB: sqlx.NewDb(conn, "mysql")}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = conn.Close()
		db = previous
	})
	return mock
}
func xtTestEncryptedForm(t *testing.T) string {
	t.Helper()
	previous := huoyuanAesKey
	_ = InitHuoyuanAesKey("xingtu-test-key")
	t.Cleanup(func() { huoyuanAesKey = previous })
	raw, _ := json.Marshal(xtTestForm())
	encrypted, err := huoyuanEncrypt(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return encrypted
}
func TestXingtuOrderOwnership(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT o\\.\\*, .* FROM xl_study_xt_order o WHERE o\\.id=\\? AND o\\.uid=\\?").WithArgs(int64(9), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
	if _, err := xtGetOrder(context.Background(), 9, 2); err == nil {
		t.Fatal("foreign order was accessible")
	}
}
func TestXingtuRefundIsIdempotent(t *testing.T) {
	mock := xtTestDB(t)
	payload := xtTestEncryptedForm(t)
	row := xtOrderRow{ID: 9, UID: 2, BillingMethod: 1, Payload: payload, Amount: decimal.NewFromInt(10), CompleteCount: 4}
	receipt := gjson.Parse(`{"count":10,"complete_count":4}`)
	for i := 0; i < 2; i++ {
		refunded := "0"
		if i == 1 {
			refunded = "6"
		}
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(9), int64(2)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "billing_method", "payload", "amount", "refund_amount", "complete_count"}).AddRow(9, 2, 1, payload, "10", refunded, 4))
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}))
		if i == 0 {
			mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("6.0000", int64(2), "6.0000").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("26"))
			mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), "星途删除退款", sqlmock.AnyArg(), "6.0000", "26.0000").WillReturnResult(sqlmock.NewResult(1, 1))
		}
		mock.ExpectExec("UPDATE xl_study_xt_order SET status=8").WithArgs("6", int64(4), int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		amount, err := xtSettleDeletion(context.Background(), row, receipt)
		if err != nil || amount.StringFixed(2) != "6.00" {
			t.Fatalf("refund: %v %v", amount, err)
		}
	}
	row.BillingMethod = 3
	amount, err := xtRefundFromReceipt(row, receipt, 2)
	if err != nil || !amount.IsZero() {
		t.Fatal("semester order refunded")
	}
}
func TestXingtuRejectRollsBackWhenLedgerFails(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "10"))
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("10.0000", int64(2), "10.0000").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("20"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WillReturnError(errors.New("simulated ledger failure"))
	mock.ExpectRollback()
	if xtRejectOrder(context.Background(), 9, "未受理") == nil {
		t.Fatal("partial refund committed")
	}
}
func TestXingtuOwnedOrderPreservesEditDataWithoutPassword(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	form := xtTestForm()
	form.IdentityInfo, form.DeviceInfo = "12345678901234567X", "test-device"
	form.TemplateID, form.TemplateName = "route-1", "校园环线"
	form.Calories, form.Cadence, form.HeartRate, form.ElevationGain = decimal.NewFromInt(120), 165, 130, decimal.NewFromInt(8)
	body, _ := json.Marshal(form)
	payload, err := huoyuanEncrypt(string(body))
	if err != nil {
		t.Fatal(err)
	}
	view, err := xtView(xtOrderRow{Payload: payload, EditPending: true})
	if err != nil {
		t.Fatal(err)
	}
	if view.Password != "" || view.IdentityInfo != form.IdentityInfo || view.DeviceInfo != form.DeviceInfo || !view.EditPending {
		t.Fatal("password exposed or owned edit data lost")
	}
	if view.TemplateName != form.TemplateName || view.TemplateID != form.TemplateID || !view.Calories.Equal(form.Calories) || view.Cadence != form.Cadence || view.HeartRate != form.HeartRate || !view.ElevationGain.Equal(form.ElevationGain) {
		t.Fatal("track or activity details lost")
	}
	values := xtNested(xtFormValues(xtTestForm()))
	if values.Get("form[run_days]") != "1,3,5" {
		t.Fatal(values)
	}
}

func TestXingtuRefundRequiresConfirmedCounts(t *testing.T) {
	row := xtOrderRow{Payload: xtTestEncryptedForm(t), BillingMethod: 1, Amount: decimal.NewFromInt(10)}
	for _, raw := range []string{`{"count":10}`, `{"count":10,"complete_count":null}`, `{"count":10,"complete_count":false}`, `{"count":10,"complete_count":1.5}`, `{"count":11,"complete_count":2}`} {
		if _, err := xtRefundFromReceipt(row, gjson.Parse(raw), 2); err == nil {
			t.Fatalf("unconfirmed refund accepted: %s", raw)
		}
	}
}

func TestXingtuRecoveredOrderCannotReuseUpstreamID(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT hid FROM lc_study_huoyuan").WillReturnRows(sqlmock.NewRows([]string{"hid"}).AddRow("4"))
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "source_id", "state", "yid"}).AddRow(9, 2, "test-source", "pending", ""))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_order WHERE source_id=\\? AND yid=\\? AND id<>\\?").WithArgs("test-source", "100", int64(9)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()
	if xtBindOrder(context.Background(), 9, "test-source", "100", true) == nil {
		t.Fatal("upstream order mapped twice")
	}
}

func TestXingtuRecoveredOrderRequiresUniqueLocalCandidate(t *testing.T) {
	mock := xtTestDB(t)
	created := "2026-10-13 10:00:00"
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT hid FROM lc_study_huoyuan").WillReturnRows(sqlmock.NewRows([]string{"hid"}).AddRow("4"))
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "source_id", "state", "yid", "payload_hash", "receipt", "created_at"}).AddRow(9, 2, "test-source", "pending", "", "same-form", "", created))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_order WHERE source_id=\\? AND yid=\\?").WithArgs("test-source", "100", int64(9)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_order WHERE source_id=\\? AND payload_hash=\\?").WithArgs("test-source", "same-form", int64(9), created, created).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()
	if xtBindOrder(context.Background(), 9, "test-source", "100", true) == nil {
		t.Fatal("ambiguous local submissions matched")
	}
}
