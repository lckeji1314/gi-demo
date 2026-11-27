package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

const xtPHPFlowRequestID = "00000000-0000-4000-8000-000000000217"

func xtPHPFlowCall(action string, input url.Values) *httptest.ResponseRecorder {
	if input == nil {
		input = url.Values{}
	}
	// A supplied owner never replaces the authenticated dock account.
	input.Set("uid", "999")
	r := httptest.NewRequest(http.MethodPost, "/api/v1/xt/api.php?act="+action, strings.NewReader(input.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtPHPHandler(w, r)
	return w
}

func xtPHPFlowOrder(t *testing.T, source, state string) xtOrderRow {
	t.Helper()
	body, _ := json.Marshal(xtTestForm())
	payload, err := huoyuanEncrypt(string(body))
	if err != nil {
		t.Fatal(err)
	}
	return xtOrderRow{ID: 17, UID: 2, YID: "91001", SourceID: source, RequestID: xtPHPFlowRequestID, PayloadHash: xtDigest(xtTestForm()), Payload: payload, ProjectID: "1", ProjectName: "校园跑", Account: "student", School: "示例大学", BillingMethod: 2, Amount: decimal.NewFromInt(25), State: state, Status: 3, CompleteCount: 4, CreatedAt: "2026-10-23 12:00:00", UpdatedAt: "2026-10-23 12:10:00"}
}

func xtPHPFlowRows(orders ...xtOrderRow) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "uid", "yid", "source_id", "request_id", "payload_hash", "payload", "receipt", "project_id", "project_name", "account", "school", "billing_method", "amount", "refund_amount", "state", "status", "complete_count", "remarks", "created_at", "updated_at", "edit_pending"})
	for _, row := range orders {
		rows.AddRow(row.ID, row.UID, row.YID, row.SourceID, row.RequestID, row.PayloadHash, row.Payload, row.Receipt, row.ProjectID, row.ProjectName, row.Account, row.School, row.BillingMethod, row.Amount.String(), row.RefundAmount.String(), row.State, row.Status, row.CompleteCount, row.Remarks, row.CreatedAt, row.UpdatedAt, row.EditPending)
	}
	return rows
}

func xtPHPFlowExpectOrder(mock sqlmock.Sqlmock, row xtOrderRow) {
	mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(row.ID, int64(2)).WillReturnRows(xtPHPFlowRows(row))
}

func xtPHPFlowPriceQueries(mock sqlmock.Sqlmock, configReads, rateReads, scaleReads int, scale string) {
	for i := 0; i < configReads; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("sports_config_xingtu").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"1","name":"校园跑","price":"2.50","activationPrice":"5.00","announcement":"本站项目公告"}]}`))
	}
	for i := 0; i < rateReads; i++ {
		mock.ExpectQuery("SELECT addprice FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
	}
	for i := 0; i < scaleReads; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(scale))
	}
}

func xtPHPFlowAssertLocalOrder(t *testing.T, response string, id string) {
	t.Helper()
	data := gjson.Get(response, "data")
	if data.Get("id").String() != "17" || data.Get("local_id").String() != "17" || data.Get("order_id").String() != id || strings.Contains(response, "91001") || strings.Contains(response, "source_id") || strings.Contains(response, "login_key") {
		t.Fatalf("receipt lost the current site's owner/id boundary: %s", response)
	}
}

func TestXingtuPHPFlowActivationHistoryStaysPending(t *testing.T) {
	for _, action := range []string{"checkActivation", "activateAccount"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("act") {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
				case "checkActivation":
					_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"source-token"}}`))
				default:
					t.Errorf("historical pending activation sent a mutation: %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			c := xtActivationTestRuntime(t, mock, server)
			form := xtTestForm()
			xtPHPFlowPriceQueries(mock, 0, 0, 1, "2")
			mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
			values := xtIdentity(form)
			values.Set("confirmed", "1")
			values.Set("expected_amount", "5.00")
			values.Set("quote_token", "prior-token")
			w := xtPHPFlowCall(action, values)
			if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "success").Bool() || xtFlag(gjson.Get(w.Body.String(), "data.pending")) != 1 || gjson.Get(w.Body.String(), "activation_submitted").Type == gjson.False || gjson.Get(w.Body.String(), "data.charged_amount").Exists() {
				t.Fatalf("historical pending was presented as an unsubmitted activation: %s", w.Body.String())
			}
		})
	}
}

func TestXingtuPHPFlowCatalogUsesRealHandlers(t *testing.T) {
	for _, action := range []string{"projects", "schools", "fetch_account", "running_pick"} {
		t.Run(action, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				if r.URL.Query().Get("act") != action || r.PostForm.Get("login_uid") != "7" || r.PostForm.Get("login_key") != "test-key" {
					t.Error("catalog did not use this site's configured upstream identity")
				}
				switch action {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","billing_method":2,"price":"99.00","is_activation":1,"activation_fee":"88.00","activation_fee_configured":true}]}`))
				case "schools":
					if r.PostForm.Get("project_id") != "1" {
						t.Error("school project was not forwarded")
					}
					_, _ = w.Write([]byte(`{"code":200,"data":["示例大学",{"school_name":"第二大学"}]}`))
				case "fetch_account":
					if r.PostForm.Get("account") != "student" || r.PostForm.Get("password") != "child-password" {
						t.Error("verification identity was lost")
					}
					_, _ = w.Write([]byte(`{"code":200,"data":{"school":"示例大学","password":"upstream-private-password","records":[{"id":"track-1","route_name":"操场","distance":2.5,"password":"upstream-private-password"}]}}`))
				case "running_pick":
					if r.PostForm.Get("keyword") != "操场" {
						t.Error("track keyword was lost")
					}
					_, _ = w.Write([]byte(`{"code":200,"data":{"history":[{"id":"history-1","route_name":"操场历史","distance":2}],"templates":[{"template_id":"template-1","template_name":"操场模板","distance":3}]}}`))
				}
			}))
			defer server.Close()
			xtActivationTestRuntime(t, mock, server)
			if action == "projects" {
				xtPHPFlowPriceQueries(mock, 3, 2, 4, "6")
			}
			w := xtPHPFlowCall(action, url.Values{"project_id": {"1"}, "configuration": {"1"}, "account": {"student"}, "password": {"child-password"}, "keyword": {"操场"}})
			if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "code").Int() != 200 || strings.Contains(w.Body.String(), "upstream-private-password") || strings.Contains(w.Body.String(), "child-password") || strings.Contains(w.Body.String(), "login_key") {
				t.Fatalf("catalog response/ownership contract failed: %s", w.Body.String())
			}
			switch action {
			case "projects":
				if gjson.Get(w.Body.String(), "data.0.price").String() != "2.500000" || gjson.Get(w.Body.String(), "data.0.activation_fee").String() != "5.000000" || gjson.Get(w.Body.String(), "data.0.announcement").String() != "本站项目公告" {
					t.Fatal("source prices replaced local retail prices", w.Body.String())
				}
			case "schools":
				if gjson.Get(w.Body.String(), "data.0").String() != "示例大学" || gjson.Get(w.Body.String(), "data.1").String() != "第二大学" {
					t.Fatal(w.Body.String())
				}
			case "fetch_account":
				if gjson.Get(w.Body.String(), "data.records.0.id").String() != "track-1" || gjson.Get(w.Body.String(), "data.school").String() != "示例大学" {
					t.Fatal(w.Body.String())
				}
			case "running_pick":
				if gjson.Get(w.Body.String(), "data.templates.0.id").String() != "history-1" || gjson.Get(w.Body.String(), "data.templates.1.id").String() != "template-1" {
					t.Fatal("track selection payload lost one source", w.Body.String())
				}
			}
		})
	}
}

func TestXingtuPHPFlowAddChargesAndMapsReceipt(t *testing.T) {
	for _, state := range []string{"confirmed", "pending", "rejected"} {
		t.Run(state, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			mutations := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				switch r.URL.Query().Get("act") {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","billing_method":2}]}`))
				case "add":
					mutations++
					if r.PostForm.Get("form[account]") != "student" || r.PostForm.Get("form[count]") != "10" || r.PostForm.Get("login_uid") != "7" {
						t.Error("add did not forward the intended form with upstream credentials")
					}
					switch state {
					case "confirmed":
						_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"91001"}}`))
					case "pending":
						_, _ = w.Write([]byte(`{"code":409,"message":"提交结果待核对","data":{"order_id":"-91001","local_id":"91001","pending":1}}`))
					case "rejected":
						_, _ = w.Write([]byte(`{"code":400,"message":"源台未受理","order_submitted":false}`))
					}
				default:
					t.Errorf("unexpected add action: %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			c := xtActivationTestRuntime(t, mock, server)
			xtReplyTestSource(t, mock, server)
			form := xtTestForm()
			pending := xtPHPFlowOrder(t, c.sourceID, "pending")
			pending.YID, pending.CompleteCount, pending.Status = "", 0, 1
			for i := 0; i < 2; i++ {
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE uid=\\? AND request_id=\\?").WithArgs(int64(2), xtPHPFlowRequestID).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			}
			xtPHPFlowPriceQueries(mock, 2, 2, 9, "2")
			mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}))
			mock.ExpectBegin()
			mock.ExpectExec("INSERT INTO xl_study_xt_order").WithArgs(int64(2), c.sourceID, xtPHPFlowRequestID, xtDigest(form), sqlmock.AnyArg(), "1", "校园跑", "student", "示例大学", 2, "25").WillReturnResult(sqlmock.NewResult(17, 1))
			xtActivationTestBalance(mock, "-25.0000", "星途下单预扣", "75.0000")
			mock.ExpectCommit()
			final := pending
			final.State = state
			if state != "rejected" {
				mock.ExpectExec("UPDATE xl_study_xt_order SET receipt").WithArgs(sqlmock.AnyArg(), int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if state == "confirmed" {
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT hid FROM lc_study_huoyuan").WillReturnRows(sqlmock.NewRows([]string{"hid"}).AddRow("test-source"))
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(17)).WillReturnRows(xtPHPFlowRows(pending))
				mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_order WHERE source_id=\\? AND yid=\\? AND id<>").WithArgs(c.sourceID, "91001", int64(17)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				mock.ExpectExec("UPDATE xl_study_xt_order SET yid=\\?,state='confirmed'").WithArgs("91001", int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
				final.YID = "91001"
			}
			if state == "rejected" {
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(17)).WillReturnRows(xtPHPFlowRows(pending))
				xtActivationTestBalance(mock, "25.0000", "星途下单退回", "100.0000")
				mock.ExpectExec("UPDATE xl_study_xt_order SET state='rejected'").WithArgs("源台未受理", int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
				final.RefundAmount, final.Remarks = decimal.NewFromInt(25), "源台未受理"
			}
			xtPHPFlowExpectOrder(mock, final)
			values := xtNested(xtFormValues(form))
			values.Set("request_id", xtPHPFlowRequestID)
			w := xtPHPFlowCall("add", values)
			id := "17"
			if state != "confirmed" {
				id = "-17"
			}
			xtPHPFlowAssertLocalOrder(t, w.Body.String(), id)
			pendingFlag := 0
			if state == "pending" {
				pendingFlag = 1
			}
			if w.Code != http.StatusOK || mutations != 1 || gjson.Get(w.Body.String(), "success").Bool() != (state != "rejected") || xtFlag(gjson.Get(w.Body.String(), "data.pending")) != pendingFlag {
				t.Fatal("wrong add settlement or certainty", w.Body.String())
			}
			if state == "pending" && gjson.Get(w.Body.String(), "order_submitted").Exists() || state == "rejected" && gjson.Get(w.Body.String(), "order_submitted").Type != gjson.False {
				t.Fatal("submission certainty does not match actual settlement", w.Body.String())
			}
		})
	}
}

func TestXingtuPHPFlowOperationResultRecoversLocalIdentity(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Query().Get("act") {
		case "operation_result":
			if r.PostForm.Get("order_id") != "-91002" || r.PostForm.Get("local_id") != "91002" {
				t.Error("source recovery did not use its own saved receipt namespace")
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"id":"91002","order_id":"91001","account":"student","project_id":"1","school":"示例大学","count":10,"complete_count":4,"status":3,"pending":0}}`))
		case "order_detail":
			if r.PostForm.Get("order_id") != "91001" {
				t.Error("local child id was sent directly to the upstream")
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"91001","account":"student","project_id":"1","school":"示例大学","count":10,"complete_count":4,"status":3,"remarks":""}}`))
		default:
			t.Errorf("read-only recovery sent %s", r.URL.Query().Get("act"))
		}
	}))
	defer server.Close()
	c := xtActivationTestRuntime(t, mock, server)
	row := xtPHPFlowOrder(t, c.sourceID, "pending")
	row.YID, row.Status, row.CompleteCount = "", 1, 0
	row.Receipt = `{"id":"-91002","local_id":"91002"}`
	xtPHPFlowExpectOrder(mock, row)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT hid FROM lc_study_huoyuan").WillReturnRows(sqlmock.NewRows([]string{"hid"}).AddRow("test-source"))
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? FOR UPDATE").WithArgs(int64(17)).WillReturnRows(xtPHPFlowRows(row))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_order WHERE source_id=\\? AND yid=\\? AND id<>").WithArgs(c.sourceID, "91001", int64(17)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec("UPDATE xl_study_xt_order SET yid=\\?,state='confirmed'").WithArgs("91001", int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	confirmed := row
	confirmed.State, confirmed.YID, confirmed.Status, confirmed.CompleteCount = "confirmed", "91001", 3, 4
	xtPHPFlowExpectOrder(mock, confirmed)
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id=\\? AND state='pending'").WithArgs(int64(17)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id"}))
	xtPHPFlowExpectOrder(mock, confirmed)
	w := xtPHPFlowCall("operation_result", url.Values{"order_id": {"-17"}, "local_id": {"17"}})
	xtPHPFlowAssertLocalOrder(t, w.Body.String(), "17")
	if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.pending").Int() != 0 || gjson.Get(w.Body.String(), "data.complete_count").Int() != 4 || strings.Contains(w.Body.String(), "91002") {
		t.Fatalf("confirmed recovery did not retain this site's stable local id: %s", w.Body.String())
	}
}

func TestXingtuPHPFlowRejectedResultIsReadOnly(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	row := xtPHPFlowOrder(t, "private-source", "rejected")
	row.RefundAmount = row.Amount
	xtPHPFlowExpectOrder(mock, row)
	w := xtPHPFlowCall("operation_result", url.Values{"order_id": {"-17"}, "local_id": {"17"}})
	xtPHPFlowAssertLocalOrder(t, w.Body.String(), "-17")
	if !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.submission_state").String() != "failed_refunded" || gjson.Get(w.Body.String(), "data.status").Int() != 8 || gjson.Get(w.Body.String(), "data.complete_count").Int() != 0 || gjson.Get(w.Body.String(), "data.pending").Int() != 0 {
		t.Fatal("read-only refund receipt no longer supports lower-layer recovery", w.Body.String())
	}
}

func TestXingtuPHPFlowSubmissionLookupKeepsOwnerScope(t *testing.T) {
	for _, count := range []int{1, 2} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			mock := xtTestDB(t)
			_ = xtTestEncryptedForm(t)
			row := xtPHPFlowOrder(t, "private-source", "confirmed")
			created := time.Date(2026, 10, 23, 12, 0, 0, 0, time.Local)
			rows := xtPHPFlowRows(row)
			if count == 2 {
				other := row
				other.ID = 18
				rows = xtPHPFlowRows(row, other)
			}
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE uid=\\? AND project_id=\\? AND account=\\? AND created_at BETWEEN").WithArgs(int64(2), "1", "student", created.Add(-15*time.Minute).Format("2006-01-02 15:04:05"), created.Add(15*time.Minute).Format("2006-01-02 15:04:05")).WillReturnRows(rows)
			values := xtNested(xtFormValues(xtTestForm()))
			values.Set("form[billing_method]", "2")
			values.Set("form[created_at]", strconv.FormatInt(created.Unix(), 10))
			w := xtPHPFlowCall("submission_lookup", values)
			want := "matched"
			if count == 2 {
				want = "ambiguous"
			}
			if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.state").String() != want || strings.Contains(w.Body.String(), "91001") {
				t.Fatal("lookup did not enforce unique local ownership", w.Body.String())
			}
			if count == 1 && gjson.Get(w.Body.String(), "data.order.order_id").String() != "17" {
				t.Fatal("lookup returned an upstream id", w.Body.String())
			}
		})
	}
}

func TestXingtuPHPFlowEditUsesOriginalPriceAndLocalReceipt(t *testing.T) {
	for _, outcome := range []string{"accepted", "pending"} {
		t.Run(outcome, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			mutations := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				switch r.URL.Query().Get("act") {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","billing_method":2,"price":"999.00"}]}`))
				case "edit":
					mutations++
					if r.PostForm.Get("order_id") != "91001" || r.PostForm.Get("count") != "12" || r.PostForm.Get("run_days") != "2,4" {
						t.Error("edit lost the mapped upstream order or submitted changes")
					}
					if outcome == "accepted" {
						_, _ = w.Write([]byte(`{"code":200,"data":{}}`))
					} else {
						_, _ = w.Write([]byte(`{"code":409,"message":"编辑结果待核对","data":{"pending":1}}`))
					}
				default:
					t.Errorf("unexpected edit action %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			c := xtActivationTestRuntime(t, mock, server)
			xtReplyTestSource(t, mock, server)
			row := xtPHPFlowOrder(t, c.sourceID, "confirmed")
			edit := xtEditForm{ID: 17, Count: 12, RunDays: []int{2, 4}}
			updatedForm := xtTestForm()
			updatedForm.Count, updatedForm.RunDays = 12, []int{2, 4}
			body, _ := json.Marshal(updatedForm)
			updatedPayload, _ := huoyuanEncrypt(string(body))
			op := xtEditRow{ID: 4, OrderID: 17, UID: 2, RequestID: xtPHPFlowRequestID, Payload: updatedPayload, PayloadHash: xtDigest(edit), BeforeHash: xtDigest(row.Payload), BeforeCount: 10, TargetCount: 12, Amount: decimal.NewFromInt(5), State: "pending", Outcome: outcome, Message: "订单修改成功"}
			for i := 0; i < 3; i++ {
				xtPHPFlowExpectOrder(mock, row)
			}
			for i := 0; i < 2; i++ {
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(int64(2), xtPHPFlowRequestID).WillReturnRows(sqlmock.NewRows([]string{"id", "uid"}))
			}
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id=\\? AND state='pending'").WithArgs(int64(17)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id"}))
			xtPHPFlowPriceQueries(mock, 0, 0, 4, "2")
			mock.ExpectQuery("SELECT GET_LOCK").WithArgs("xingtu:order:17").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
			mock.ExpectQuery("SELECT RELEASE_LOCK").WithArgs("xingtu:order:17").WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(17), int64(2)).WillReturnRows(xtPHPFlowRows(row))
			mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_edit WHERE order_id").WithArgs(int64(17)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectExec("INSERT INTO xl_study_xt_edit").WithArgs(int64(17), int64(2), xtPHPFlowRequestID, xtDigest(edit), sqlmock.AnyArg(), xtDigest(row.Payload), 10, 12, "5").WillReturnResult(sqlmock.NewResult(4, 1))
			xtActivationTestBalance(mock, "-5.0000", "星途追加预扣", "70.0000")
			mock.ExpectExec("UPDATE xl_study_xt_order SET remarks='编辑结果待核对'").WithArgs(int64(17), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			if outcome == "accepted" {
				mock.ExpectExec("UPDATE xl_study_xt_edit SET outcome=\\?,message=\\?").WithArgs("accepted", "订单修改成功", int64(4)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(17), int64(2)).WillReturnRows(xtPHPFlowRows(row))
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE id=\\? AND order_id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(4), int64(17), int64(2)).WillReturnRows(xtEditRows(op))
				mock.ExpectExec("UPDATE xl_study_xt_order SET payload=\\?,amount=amount\\+\\?,remarks=''").WithArgs(updatedPayload, "5", int64(17), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE xl_study_xt_edit SET state=\\? WHERE id=\\? AND state='pending'").WithArgs("confirmed", int64(4)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
				op.State = "confirmed"
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(int64(2), xtPHPFlowRequestID).WillReturnRows(xtEditRows(op))
				updated := row
				updated.Payload, updated.Amount = updatedPayload, decimal.NewFromInt(30)
				xtPHPFlowExpectOrder(mock, updated)
			}
			w := xtPHPFlowCall("edit", url.Values{"order_id": {"17"}, "count": {"12"}, "run_days": {"2,4"}, "expected_extra_fee": {"5.00"}, "request_id": {xtPHPFlowRequestID}})
			if w.Code != http.StatusOK || mutations != 1 {
				t.Fatal(w.Body.String())
			}
			if outcome == "accepted" {
				xtPHPFlowAssertLocalOrder(t, w.Body.String(), "17")
				if !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.count").Int() != 12 || gjson.Get(w.Body.String(), "data.amount").String() != "30" {
					t.Fatal("append did not preserve the original paid unit price", w.Body.String())
				}
			} else if gjson.Get(w.Body.String(), "success").Bool() || xtFlag(gjson.Get(w.Body.String(), "data.pending")) != 1 || gjson.Get(w.Body.String(), "operation_state").String() != "pending" || gjson.Get(w.Body.String(), "edit_submitted").Exists() || strings.Contains(w.Body.String(), "91001") {
				t.Fatal("uncertain append was falsely rejected or exposed the source id", w.Body.String())
			}
		})
	}
}

func TestXingtuPHPFlowDeleteRefundsOnceAndKeepsLocalID(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	mutations := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("order_id") != "91001" || r.PostForm.Get("login_uid") != "7" {
			t.Error("delete/read bypassed the local mapping or source account")
		}
		status := 3
		switch r.URL.Query().Get("act") {
		case "order_detail":
			if mutations > 0 {
				status = 8
			}
		case "delete":
			mutations++
			status = 8
		default:
			t.Errorf("unexpected deletion action %s", r.URL.Query().Get("act"))
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"order_id":"91001","count":10,"complete_count":4,"status":` + strconv.Itoa(status) + `}}`))
	}))
	defer server.Close()
	c := xtActivationTestRuntime(t, mock, server)
	xtReplyTestSource(t, mock, server)
	xtPHPFlowPriceQueries(mock, 0, 0, 2, "2")
	row := xtPHPFlowOrder(t, c.sourceID, "confirmed")
	for i := 0; i < 2; i++ {
		xtPHPFlowExpectOrder(mock, row)
		xtPHPFlowExpectOrder(mock, row)
		mock.ExpectQuery("SELECT GET_LOCK").WithArgs("xingtu:order:17").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
		mock.ExpectQuery("SELECT RELEASE_LOCK").WithArgs("xingtu:order:17").WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
		mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id=\\? AND state='pending'").WithArgs(int64(17)).WillReturnRows(sqlmock.NewRows([]string{"id", "order_id"}))
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(17), int64(2)).WillReturnRows(xtPHPFlowRows(row))
		if i == 0 {
			xtActivationTestBalance(mock, "15.0000", "星途删除退款", "90.0000")
		}
		mock.ExpectExec("UPDATE xl_study_xt_order SET status=8,refund_amount=GREATEST").WithArgs("15", int64(4), int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()
		row.Status, row.RefundAmount, row.Remarks = 8, decimal.NewFromInt(15), "订单已删除"
		xtPHPFlowExpectOrder(mock, row)
	}
	for i := 0; i < 2; i++ {
		w := xtPHPFlowCall("delete", url.Values{"order_id": {"17"}})
		xtPHPFlowAssertLocalOrder(t, w.Body.String(), "17")
		if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.status").Int() != 8 || gjson.Get(w.Body.String(), "data.refund_amount").String() != "15" {
			t.Fatal("deletion refund/local receipt failed", w.Body.String())
		}
	}
	if mutations != 1 {
		t.Fatalf("repeated deletion resent %d paid upstream mutations", mutations)
	}
}
