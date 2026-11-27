package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func xtTestEdit(t *testing.T, outcome string) (xtOrderRow, xtEditRow) {
	t.Helper()
	payload := xtTestEncryptedForm(t)
	form := xtTestForm()
	form.Count = 12
	body, _ := json.Marshal(form)
	updated, err := huoyuanEncrypt(string(body))
	if err != nil {
		t.Fatal(err)
	}
	row := xtOrderRow{ID: 9, UID: 2, YID: "100", SourceID: "test-source", State: "confirmed", Status: 3, ProjectID: "1", Account: "student", School: "示例大学", Payload: payload, Amount: decimal.NewFromInt(10), BillingMethod: 1}
	op := xtEditRow{ID: 4, OrderID: 9, UID: 2, Payload: updated, BeforeHash: xtDigest(payload), BeforeCount: 10, TargetCount: 12, Amount: decimal.NewFromInt(2), State: "pending", Outcome: outcome, Message: "测试回执"}
	return row, op
}

func xtEditOrderRows(row xtOrderRow) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uid", "yid", "source_id", "state", "status", "payload", "amount", "billing_method"}).AddRow(row.ID, row.UID, row.YID, row.SourceID, row.State, row.Status, row.Payload, row.Amount.String(), row.BillingMethod)
}

func xtEditRows(op xtEditRow) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "order_id", "uid", "payload", "payload_hash", "before_hash", "before_count", "target_count", "amount", "state", "outcome", "message"}).AddRow(op.ID, op.OrderID, op.UID, op.Payload, op.PayloadHash, op.BeforeHash, op.BeforeCount, op.TargetCount, op.Amount.String(), op.State, op.Outcome, op.Message)
}

func TestXingtuEditFieldsAndSemesterPolicy(t *testing.T) {
	row, _ := xtTestEdit(t, "")
	p := xtProject{VerificationMethod: 2}
	req := xtEditForm{ID: 9, Count: 12, RunDays: []int{2, 4}, Password: "new-student"}
	form, fee, err := xtPrepareEdit(row, p, req, 2)
	if err != nil || form.Count != 12 || form.Password != "new-student" || fee.StringFixed(2) != "2.00" {
		t.Fatalf("edit: %+v %v %v", form, fee, err)
	}
	identity, device := "12345678901234567X", " device-id "
	req.IdentityInfo, req.DeviceInfo = &identity, &device
	p.IsIdentity, p.IsDevice = 1, 1
	form, _, err = xtPrepareEdit(row, p, req, 2)
	if err != nil || form.IdentityInfo != identity || form.DeviceInfo != "device-id" {
		t.Fatalf("optional fields lost: %+v %v", form, err)
	}
	for _, change := range []func(*xtEditForm){
		func(r *xtEditForm) { r.Count = 9 },
		func(r *xtEditForm) { r.Count = 100001 },
		func(r *xtEditForm) { r.RunDays = []int{1, 1} },
		func(r *xtEditForm) { invalid := "bad-id"; r.IdentityInfo = &invalid },
		func(r *xtEditForm) { empty := " "; r.DeviceInfo = &empty },
	} {
		invalid := req
		change(&invalid)
		if _, _, e := xtPrepareEdit(row, p, invalid, 2); e == nil {
			t.Fatal("invalid edit accepted")
		}
	}
	row.BillingMethod = 3
	if _, _, e := xtPrepareEdit(row, p, req, 2); e == nil {
		t.Fatal("semester count changed")
	}
	req.Count = 10
	if _, _, e := xtPrepareEdit(row, p, req, 2); e == nil {
		t.Fatal("semester identity changed")
	}
	req.IdentityInfo, req.DeviceInfo = nil, nil
	if _, fee, e := xtPrepareEdit(row, p, req, 2); e != nil || !fee.IsZero() {
		t.Fatalf("semester student/run days rejected: %v", e)
	}
	p.VerificationMethod = 1
	if _, _, e := xtPrepareEdit(row, p, req, 2); e == nil {
		t.Fatal("semester password changed")
	}
}

func TestXingtuEditSettlesOnce(t *testing.T) {
	for _, outcome := range []string{"accepted", "rejected"} {
		t.Run(outcome, func(t *testing.T) {
			mock := xtTestDB(t)
			row, op := xtTestEdit(t, outcome)
			for i := 0; i < 2; i++ {
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(9), int64(2)).WillReturnRows(xtEditOrderRows(row))
				mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE id=\\? AND order_id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(4), int64(9), int64(2)).WillReturnRows(xtEditRows(op))
				if i == 0 {
					state := "confirmed"
					if outcome == "accepted" {
						mock.ExpectExec("UPDATE xl_study_xt_order SET payload=\\?,amount=amount\\+\\?").WithArgs(op.Payload, "2", int64(9), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
						row.Payload, row.Amount = op.Payload, decimal.NewFromInt(12)
					} else {
						state = "rejected"
						mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("2.0000", int64(2), "2.0000").WillReturnResult(sqlmock.NewResult(0, 1))
						mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("20"))
						mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), "星途追加退回", sqlmock.AnyArg(), "2.0000", "20.0000").WillReturnResult(sqlmock.NewResult(1, 1))
						mock.ExpectExec("UPDATE xl_study_xt_order SET remarks=\\?").WithArgs(op.Message, int64(9), int64(2)).WillReturnResult(sqlmock.NewResult(0, 1))
					}
					mock.ExpectExec("UPDATE xl_study_xt_edit SET state=\\?").WithArgs(state, int64(4)).WillReturnResult(sqlmock.NewResult(0, 1))
				}
				mock.ExpectCommit()
				if e := xtFinishEdit(context.Background(), op); e != nil {
					t.Fatal(e)
				}
				op.State = "confirmed"
				if outcome == "rejected" {
					op.State = "rejected"
				}
			}
		})
	}
}

func TestXingtuEditPendingRetryNeverChargesOrResends(t *testing.T) {
	mock := xtTestDB(t)
	row, op := xtTestEdit(t, "")
	req := xtEditRequest{xtEditForm: xtEditForm{ID: 9, Count: 12, RunDays: []int{1, 3, 5}}, RequestID: "00000000-0000-4000-8000-000000000001", QuoteToken: "expired-token"}
	op.PayloadHash = xtDigest(req.xtEditForm)
	mock.ExpectQuery("SELECT GET_LOCK").WithArgs("xingtu:order:9").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery("SELECT o\\.\\*, .* WHERE o\\.id=\\? AND o\\.uid=\\?").WithArgs(int64(9), int64(2)).WillReturnRows(xtEditOrderRows(row))
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(int64(2), req.RequestID).WillReturnRows(xtEditRows(op))
	mock.ExpectQuery("SELECT RELEASE_LOCK").WithArgs("xingtu:order:9").WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
	body, _ := json.Marshal(req)
	r := httptest.NewRequest(http.MethodPost, "/xingtu/order/edit", strings.NewReader(string(body)))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtEditHandler(w, r)
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.state").String() != "pending" {
		t.Fatal(w.Body.String())
	}
}

func TestXingtuEditReservationRollsBackWithLedger(t *testing.T) {
	mock := xtTestDB(t)
	row, _ := xtTestEdit(t, "")
	req := xtEditRequest{xtEditForm: xtEditForm{ID: 9, Count: 12, RunDays: []int{1, 3, 5}}, RequestID: "00000000-0000-4000-8000-000000000001"}
	form := xtTestForm()
	form.Count = 12
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(int64(9), int64(2)).WillReturnRows(xtEditOrderRows(row))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_edit").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec("INSERT INTO xl_study_xt_edit").WillReturnResult(sqlmock.NewResult(4, 1))
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("-2.0000", int64(2), "-2.0000").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("18"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WillReturnError(errors.New("ledger unavailable"))
	mock.ExpectRollback()
	if _, err := xtReserveEdit(context.Background(), row, req, form, decimal.NewFromInt(2)); err == nil {
		t.Fatal("charge committed without ledger")
	}
}

func TestXingtuEditRecoveryRequiresMatchingReceipt(t *testing.T) {
	row, op := xtTestEdit(t, "")
	valid := `{"order_id":"100","project_id":"1","account":"student","school":"示例大学","count":12,"status":3}`
	if !xtEditResultMatches(row, op, gjson.Parse(valid)) {
		t.Fatal("valid increase receipt rejected")
	}
	for _, raw := range []string{
		strings.Replace(valid, `"100"`, `"101"`, 1),
		strings.Replace(valid, `"student"`, `"other"`, 1),
		strings.Replace(valid, `"count":12`, `"count":10`, 1),
		strings.Replace(valid, `"count":12`, `"count":true`, 1),
		strings.Replace(valid, `"status":3`, `"status":8`, 1),
		strings.Replace(valid, `"status":3`, `"pending":1,"status":3`, 1),
	} {
		if xtEditResultMatches(row, op, gjson.Parse(raw)) {
			t.Fatalf("unconfirmed edit accepted: %s", raw)
		}
	}
	form := xtTestForm()
	form.Password = "changed-password"
	body, _ := json.Marshal(form)
	op.Payload, _ = huoyuanEncrypt(string(body))
	op.TargetCount = 10
	if xtEditResultMatches(row, op, gjson.Parse(strings.Replace(valid, `"count":12`, `"count":10`, 1))) {
		t.Fatal("password change confirmed without an explicit receipt")
	}
}

func TestXingtuEditProtocolDistinguishesRejectionAndPending(t *testing.T) {
	for _, tc := range []struct {
		body    string
		certain bool
	}{
		{`{"code":-1,"msg":"次数不可下调"}`, true},
		{`{"code":-1,"msg":"结果待核对，请勿重复提交"}`, false},
		{`{"code":-1,"msg":"修改失败","data":{"pending":1}}`, false},
		{`{"code":-1,"msg":"修改失败","operation_state":"accepted"}`, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(tc.body)) }))
		c := &xtClient{base: server.URL, uid: "7", key: "test-key", http: server.Client()}
		_, err := c.call(context.Background(), "edit", nil)
		server.Close()
		var upstream *xtUpstreamError
		if !errors.As(err, &upstream) || upstream.certain != tc.certain {
			t.Fatalf("incorrect edit outcome: %s %v", tc.body, err)
		}
	}
}
