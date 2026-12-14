package main

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
	"github.com/tidwall/gjson"
)

// Use the real upstream client, handlers and settlement code, without a live user, Redis or supplier.
func youyouTestSource(t *testing.T, mock sqlmock.Sqlmock, path, body string, code int) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != path {
			t.Errorf("unexpected upstream %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	prevKey, prevToken, prevCache, prevClient := huoyuanAesKey, youyouToken, HuoyuanCache, globalHttpClient
	t.Cleanup(func() {
		huoyuanAesKey, youyouToken, HuoyuanCache, globalHttpClient = prevKey, prevToken, prevCache, prevClient
	})
	HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](-1, "youyou-test", time.Minute)
	globalHttpClient = server.Client()
	youyouToken = "fixture"
	if err := InitHuoyuanAesKey(t.Name()); err != nil {
		t.Fatal(err)
	}
	row := &HuoyuanRow{URL: server.URL, User: "fixture", Pass: "fixture"}
	if err := EncryptHuoyuanFields(row); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT .* FROM lc_study_huoyuan WHERE pt = \?`).WithArgs("优优").WillReturnRows(sqlmock.NewRows([]string{"url", "user", "pass"}).AddRow(row.URL, row.User, row.Pass))
}

func TestYouyouFailedDocumentPersistsWithoutRefund(t *testing.T) {
	mock := xtTestDB(t)
	youyouTestSource(t, mock, "/api/rewrite/status/sample", `{"status":"failed","message":"generation failed"}`, 200)
	mock.ExpectExec(`UPDATE lc_study_yy_order SET status = 'failed' WHERE task_id = \? AND service_type = \?.*status NOT IN`).WithArgs("sample", "rewrite_document").WillReturnResult(sqlmock.NewResult(0, 1))
	router := chi.NewRouter()
	router.Get("/dedup/status/{taskId}", youyouRewriteStatusHandler)
	req := httptest.NewRequest("GET", "/dedup/status/sample", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req.WithContext(context.WithValue(req.Context(), "userID", int64(42))))
	if rec.Code != 200 || gjson.Get(rec.Body.String(), "data.status").String() != "failed" {
		t.Fatal(rec.Body.String())
	}
}

func TestYouyouBackgroundReconcilesWithoutPageOrUser(t *testing.T) {
	for _, tc := range []struct{ service, path, body, want string }{
		{"paper", "/api/paper/status/abc", `{"status":"completed","filepath":"paper.docx"}`, "paper.docx"},
		{"rewrite_document", "/api/rewrite/status/abc", `{"status":"completed","filepath":"rewrite.docx"}`, "rewrite.docx"},
		{"polish_document", "/api/polish/status/abc", `{"status":"completed","filepath":"polish.docx"}`, "polish.docx"},
		{"taskbook", "/api/taskbook/status/abc", `{"status":"completed","filename":"taskbook.docx"}`, "taskbook.docx"},
		{"proposal", "/api/proposal/status/abc", `{"status":"completed","filename":"proposal.docx"}`, "proposal.docx"},
		{"format", "/api/format/status/abc", `{"status":"completed","filepath":"format.docx"}`, "format.docx"},
		{"internship_log", "/api/internship/log/status/abc", `{"status":"completed","filename":"log.docx"}`, "log.docx"},
		{"internship_weekly", "/api/internship/weekly/status/abc", `{"status":"completed","filename":"week.docx"}`, "week.docx"},
		{"internship_report", "/api/internship/report/status/abc", `{"status":"completed","filename":"report.docx"}`, "report.docx"},
		{"literature", "/api/literature-review/status/abc", `{"status":"completed","filepath":"lit.docx"}`, "lit.docx"},
		{"ppt", "/api/ppt/status/abc", `{"status":"completed","download_url":"final.pptx","filepath":"old.pptx"}`, "final.pptx"},
		{"paper_taskbook", "/api/paper-management/abc/taskbook-status", `{"has_task_book":true}`, ""},
		{"paper_proposal", "/api/paper-management/abc/proposal-status", `{"has_proposal":true}`, ""},
	} {
		t.Run(tc.service, func(t *testing.T) {
			mock := xtTestDB(t)
			rows := sqlmock.NewRows([]string{"id", "uid", "task_id", "service_type"}).AddRow(73, 42, "abc", tc.service)
			mock.ExpectQuery(`SELECT id, uid, task_id, service_type FROM lc_study_yy_order WHERE status NOT IN \('completed','failed'\) AND refunded = 0 .*service_type IN .*ORDER BY id DESC LIMIT`).WillReturnRows(rows)
			youyouTestSource(t, mock, tc.path, tc.body, 200)
			mock.ExpectExec(`UPDATE lc_study_yy_order SET status = 'completed', download_url = .*WHERE task_id = \? AND service_type = \? AND status NOT IN .* AND refunded = 0`).WithArgs(tc.want, "abc", tc.service).WillReturnResult(sqlmock.NewResult(0, 1))
			if next, err := syncYouyouBatch(t.Context(), 0, syncYouyouOrder); err != nil || next != 0 {
				t.Fatalf("next=%d err=%v", next, err)
			}
		})
	}
}

func TestYouyouTransientResponsesNeverSettle(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		code       int
		err        bool
	}{
		{"network", `{"status":"failed"}`, 503, true},
		{"malformed", `{"status":"failed"`, 200, true},
		{"empty", `{}`, 200, true},
		{"waiting", `{"status":"queued"}`, 200, false},
		{"outline", `{"status":"outline_ready"}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			youyouTestSource(t, mock, "/api/ppt/status/sample", tc.body, tc.code)
			got, err := syncYouyouTask(t.Context(), "ppt", "sample")
			if (err != nil) != tc.err || youyouTerminal(got.State) {
				t.Fatalf("unexpected result %+v, %v", got, err)
			}
		})
	}
	doc, err := parseYouyouTaskStatus(youyouStatusSpecs["paper_taskbook"], []byte(`{"status":"completed","has_task_book":false,"generating":true}`))
	if err != nil || doc.State != "processing" {
		t.Fatalf("parent completion applied to unfinished attachment: %+v", doc)
	}
}

func TestYouyouRefundOnlyOnceAndOnlyOnExplicitFailure(t *testing.T) {
	for _, service := range []string{"ppt", "literature"} {
		t.Run(service, func(t *testing.T) {
			mock := xtTestDB(t)
			for _, tc := range []struct {
				status, price string
				refunded      int
				claim, credit bool
			}{
				{"processing", "2.75", 0, true, true},
				{"failed", "2.75", 1, false, false},
				{"completed", "2.75", 0, false, false},
				{"processing", "0.00", 0, true, false},
			} {
				mock.ExpectBegin()
				mock.ExpectQuery(`SELECT id, uid, final_price, refunded, status FROM lc_study_yy_order WHERE task_id = \? AND service_type = \? LIMIT 1 FOR UPDATE`).WithArgs("abc", service).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "final_price", "refunded", "status"}).AddRow(9, 42, tc.price, tc.refunded, tc.status))
				if tc.claim {
					mock.ExpectExec(`UPDATE lc_study_yy_order SET status = 'failed', refunded = \? WHERE id = \?`).WithArgs(tc.credit, int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
				}
				if tc.credit {
					mock.ExpectExec(`UPDATE lc_study_user SET money = money \+ \? WHERE uid = \?`).WithArgs("2.75", int64(42)).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectQuery(`SELECT COALESCE\(money, 0\) FROM lc_study_user WHERE uid = \?`).WithArgs(int64(42)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("100"))
					mock.ExpectExec(`INSERT INTO lc_study_logs`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "2.75", "100", int64(42)).WillReturnResult(sqlmock.NewResult(1, 1))
				}
				mock.ExpectCommit()
				if err := settleYouyouStatus(t.Context(), service, "abc", youyouTaskStatus{State: "failed"}); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestYouyouRefundRollsBackIfAccountMissing(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM lc_study_yy_order .* FOR UPDATE`).WithArgs("abc", "ppt").WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "final_price", "refunded", "status"}).AddRow(9, 42, "1.20", 0, "processing"))
	mock.ExpectExec(`UPDATE lc_study_yy_order SET status = 'failed'`).WithArgs(true, int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lc_study_user SET money = money \+`).WithArgs("1.2", int64(42)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	if err := settleYouyouStatus(t.Context(), "ppt", "abc", youyouTaskStatus{State: "failed"}); err == nil {
		t.Fatal("missing account must not commit a refund")
	}
}

func TestYouyouGraduationUsesOwnedDraft(t *testing.T) {
	mock := xtTestDB(t)
	const draftID = "b7a2397a-cb02-4041-8016-9df6645e5bba"
	const readDraft = `SELECT .* FROM lc_study_yy_grad_draft WHERE id = \? AND uid = \?`
	draft := func(state string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "uid", "order_id", "upstream_task_id", "state"}).AddRow(draftID, 42, 83, "remote1", state)
	}
	mock.ExpectQuery(readDraft).WithArgs(draftID, 42).WillReturnRows(draft("processing"))
	youyouTestSource(t, mock, "/api/gradproject/status/remote1", `{"stage":"done","paper_done":true}`, 200)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT state FROM lc_study_yy_grad_draft .*FOR UPDATE`).WithArgs(draftID, 42).WillReturnRows(sqlmock.NewRows([]string{"state"}).AddRow("processing"))
	mock.ExpectExec(`UPDATE lc_study_yy_grad_draft SET state`).WithArgs("completed", sqlmock.AnyArg(), draftID, 42).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE lc_study_yy_order SET status`).WithArgs("completed", sqlmock.AnyArg(), 83, 42, "graduation_project").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(readDraft).WithArgs(draftID, 42).WillReturnRows(draft("completed"))
	if err := syncYouyouOrder(t.Context(), youyouPendingOrder{ID: 83, UID: 42, TaskID: draftID, Service: youyouGraduationService}); err != nil {
		t.Fatal(err)
	}
}

func TestYouyouBatchBoundsConcurrencyAndReachesOlderOrders(t *testing.T) {
	mock := xtTestDB(t)
	columns := []string{"id", "uid", "task_id", "service_type"}
	rows := sqlmock.NewRows(columns)
	const count = youyouBatchSize + 1
	for id := count; id >= 1; id-- {
		rows.AddRow(id, 42, fmt.Sprint(id), "paper")
	}
	args := make([]driver.Value, 0, len(youyouAsyncServices))
	for _, service := range youyouAsyncServices {
		args = append(args, service)
	}
	mock.ExpectQuery(`SELECT .* FROM lc_study_yy_order .* ORDER BY id DESC LIMIT \?`).WithArgs(append(args, count)...).WillReturnRows(rows)
	mock.ExpectQuery(`SELECT .* FROM lc_study_yy_order .* AND id < \? ORDER BY id DESC LIMIT \?`).WithArgs(append(args, 2, count)...).WillReturnRows(sqlmock.NewRows(columns).AddRow(1, 42, "1", "paper"))

	var seen [count + 1]atomic.Int32
	var active, peak atomic.Int32
	gate := make(chan struct{})
	syncOrder := func(ctx context.Context, order youyouPendingOrder) error {
		seen[order.ID].Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		if order.ID > count-youyouWorkers {
			if n == youyouWorkers {
				close(gate)
			}
			select {
			case <-gate:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cursor, err := syncYouyouBatch(ctx, 0, syncOrder)
	if err != nil || cursor != 2 || peak.Load() != youyouWorkers || seen[1].Load() != 0 {
		t.Fatalf("first pass: cursor=%d peak=%d err=%v", cursor, peak.Load(), err)
	}
	cursor, err = syncYouyouBatch(ctx, cursor, syncOrder)
	if err != nil || cursor != 0 {
		t.Fatalf("last page: cursor=%d err=%v", cursor, err)
	}
	for id := 1; id <= count; id++ {
		if seen[id].Load() != 1 {
			t.Fatalf("order %d: %d attempts", id, seen[id].Load())
		}
	}
}
