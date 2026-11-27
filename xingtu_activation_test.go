package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

func xtActivationTestRuntime(t *testing.T, mock sqlmock.Sqlmock, server *httptest.Server) *xtClient {
	t.Helper()
	sourceID := xtReplyTestSource(t, mock, server)
	previousConfig, previousRate := configCache, UserAddpriceCache
	configCache = NewRedisJSONCache[string, string](-1, "xingtu-activation-handler-config", time.Minute)
	UserAddpriceCache = NewRedisJSONCache[int64, float64](-1, "xingtu-activation-handler-rate", time.Minute)
	t.Cleanup(func() { configCache, UserAddpriceCache = previousConfig, previousRate })
	return &xtClient{base: server.URL, uid: "7", key: "test-key", sourceID: sourceID, http: server.Client()}
}

func xtActivationTestQuote(mock sqlmock.Sqlmock, c *xtClient, form xtForm, scales int) {
	for i := 0; i < scales; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
	}
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}))
	mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("sports_config_xingtu").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"1","price":"1","activationPrice":"5"}]}`))
	mock.ExpectQuery("SELECT addprice FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
}

func xtActivationTestBalance(mock sqlmock.Sqlmock, change, title, balance string) {
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs(change, int64(2), change).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow(balance))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), title, sqlmock.AnyArg(), change, balance).WillReturnResult(sqlmock.NewResult(1, 1))
}

func xtActivationTestReserve(mock sqlmock.Sqlmock, c *xtClient, form xtForm) {
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO xl_study_xt_activation").WithArgs(xtDigest(xtIdentity(form)), int64(2), c.sourceID, "5.00").WillReturnResult(sqlmock.NewResult(9, 1))
	xtActivationTestBalance(mock, "-5.0000", "星途开通预扣", "95.0000")
	mock.ExpectCommit()
}

func xtActivationTestRequest(t *testing.T, form xtForm, token string) *http.Request {
	t.Helper()
	body, err := json.Marshal(struct {
		xtForm
		QuoteToken string `json:"quote_token"`
	}{form, token})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/xingtu/activation/confirm", strings.NewReader(string(body)))
	return r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
}

func TestXingtuActivationDisabledDuringConfirmRefunds(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	activationCalls := 0
	activationRequired := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("act") {
		case "projects":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
		case "checkActivation":
			if activationRequired {
				_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
			} else {
				_, _ = w.Write([]byte(`{"code":200,"data":{"required":false,"activated":false,"amount":"0.00"}}`))
			}
		case "activateAccount":
			activationCalls++
			activationRequired = false
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":false,"activated":false,"amount":"0.00","charged_amount":"0.00"}}`))
		default:
			t.Errorf("unexpected upstream action %s", r.URL.Query().Get("act"))
		}
	}))
	defer server.Close()
	c := xtActivationTestRuntime(t, mock, server)
	form := xtTestForm()
	xtActivationTestQuote(mock, c, form, 4)
	xtActivationTestReserve(mock, c, form)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
	xtActivationTestBalance(mock, "5.0000", "星途开通退回", "100.0000")
	// A disabled, refunded attempt must not permanently occupy the unique identity.
	mock.ExpectExec("DELETE FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	w := httptest.NewRecorder()
	xtActivationConfirmHandler(w, xtActivationTestRequest(t, form, c.quote(2, "activation", form, "5.00:3")))
	data := gjson.Get(w.Body.String(), "data")
	if w.Code != http.StatusOK || data.Get("pending").Bool() || data.Get("required").Type != gjson.False || data.Get("activated").Type != gjson.False || data.Get("amount").String() != "0.00" || activationCalls != 1 {
		t.Fatalf("disabled activation must refund and finish without pending: %s (calls=%d)", w.Body.String(), activationCalls)
	}
	if data.Get("charged_amount").String() != "0.00" {
		t.Fatal("refunded activation reported a payment", w.Body.String())
	}
	// Retrying the same confirmation must not issue a second activation or refund.
	xtReplyTestSource(t, mock, server)
	mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}))
	w = httptest.NewRecorder()
	xtActivationConfirmHandler(w, xtActivationTestRequest(t, form, c.quote(2, "activation", form, "5.00:3")))
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.pending").Bool() || gjson.Get(w.Body.String(), "data.required").Bool() || activationCalls != 1 {
		t.Fatalf("repeated disabled confirmation charged or refunded again: %s", w.Body.String())
	}
}

func TestXingtuActivationCheckAcceptsIdentityWithoutOrderFields(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("act") {
		case "projects":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
		case "checkActivation":
			_ = r.ParseForm()
			if r.PostForm.Get("school") != "示例大学" || r.PostForm.Get("account") != "student" || r.PostForm.Get("password") != "123" {
				t.Error("activation identity was not forwarded")
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
		default:
			t.Errorf("read-only check called %s", r.URL.Query().Get("act"))
		}
	}))
	defer server.Close()
	c := xtActivationTestRuntime(t, mock, server)
	form := xtForm{ProjectID: "1", School: "示例大学", Account: "student", Password: "123"}
	xtActivationTestQuote(mock, c, form, 3)
	r := httptest.NewRequest(http.MethodPost, "/xingtu/activation/check", strings.NewReader(`{"project_id":"1","school":"示例大学","account":"student","password":"123"}`))
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	xtActivationCheckHandler(w, r)
	data := gjson.Get(w.Body.String(), "data")
	if w.Code != http.StatusOK || !data.Get("required").Bool() || data.Get("amount").String() != "5.00" || data.Get("quote_token").String() == "" {
		t.Fatalf("identity-only check was rejected: %s", w.Body.String())
	}
	if err := c.checkQuote(2, "activation", xtTestForm(), "5.00:3", data.Get("quote_token").String()); err == nil {
		t.Fatal("identity preview token authorized a different complete order form")
	}
	// Exercise confirmation itself: a preview token cannot debit a complete order.
	xtReplyTestSource(t, mock, server)
	xtActivationTestQuote(mock, c, xtTestForm(), 3)
	w = httptest.NewRecorder()
	xtActivationConfirmHandler(w, xtActivationTestRequest(t, xtTestForm(), data.Get("quote_token").String()))
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "报价已变化或过期") {
		t.Fatalf("preview quote reached paid activation: %s", w.Body.String())
	}
}

func TestXingtuActivationReceiptValidation(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		accepted, free bool
	}{
		{"paid", `{"code":200,"data":{"required":true,"activated":true,"amount":"0.00","charged_amount":"3.00"}}`, true, false},
		{"already activated", `{"code":200,"data":{"required":true,"activated":true,"amount":"0.00","charged_amount":"0.00"}}`, true, true},
		{"conflicting flags", `{"code":200,"data":{"required":false,"activated":true,"amount":"0.00","charged_amount":"0.00"}}`, false, false},
		{"missing required", `{"code":200,"data":{"activated":true,"amount":"0.00","charged_amount":"3.00"}}`, false, false},
		{"numeric flags", `{"code":200,"data":{"required":0,"activated":0,"amount":"0.00","charged_amount":"0.00"}}`, false, false},
		{"disabled but charged", `{"code":200,"data":{"required":false,"activated":false,"amount":"0.00","charged_amount":"3.00"}}`, false, false},
		{"nonzero remaining amount", `{"code":200,"data":{"required":false,"activated":false,"amount":"3.00","charged_amount":"0.00"}}`, false, false},
		{"missing remaining amount", `{"code":200,"data":{"required":false,"activated":false,"charged_amount":"0.00"}}`, false, false},
		{"charge differs from quote", `{"code":200,"data":{"required":true,"activated":true,"amount":"0.00","charged_amount":"2.00"}}`, false, false},
		{"error carries disabled data", `{"code":500,"data":{"required":false,"activated":false,"amount":"0.00","charged_amount":"0.00"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("act") {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
				case "checkActivation":
					_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
				case "activateAccount":
					_, _ = w.Write([]byte(tc.response))
				default:
					t.Errorf("unexpected upstream action %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			c := xtActivationTestRuntime(t, mock, server)
			form := xtTestForm()
			scales := 3
			if tc.accepted {
				scales++
			}
			xtActivationTestQuote(mock, c, form, scales)
			xtActivationTestReserve(mock, c, form)
			if tc.accepted {
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
				if tc.free {
					xtActivationTestBalance(mock, "5.0000", "星途开通退回", "100.0000")
				}
				mock.ExpectExec("UPDATE xl_study_xt_activation SET state='confirmed'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			w := httptest.NewRecorder()
			xtActivationConfirmHandler(w, xtActivationTestRequest(t, form, c.quote(2, "activation", form, "5.00:3")))
			data := gjson.Get(w.Body.String(), "data")
			if w.Code != http.StatusOK || data.Get("pending").Bool() == tc.accepted || data.Get("activated").Bool() != tc.accepted {
				t.Fatalf("incorrect activation receipt handling: %s", w.Body.String())
			}
			if tc.accepted {
				want := "5.00"
				if tc.free {
					want = "0.00"
				}
				if data.Get("charged_amount").String() != want {
					t.Fatalf("receipt must report actual local payment %s: %s", want, w.Body.String())
				}
			} else if data.Get("charged_amount").Exists() {
				t.Fatal("pending receipt invented a payment amount", w.Body.String())
			}
		})
	}
}

func TestXingtuActivationDisabledRefundFailureRemainsPending(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("act") {
		case "projects":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
		case "checkActivation":
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
		case "activateAccount":
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":false,"activated":false,"amount":"0.00","charged_amount":"0.00"}}`))
		}
	}))
	defer server.Close()
	c := xtActivationTestRuntime(t, mock, server)
	form := xtTestForm()
	xtActivationTestQuote(mock, c, form, 3)
	xtActivationTestReserve(mock, c, form)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("5.0000", int64(2), "5.0000").WillReturnError(errors.New("test refund failed"))
	mock.ExpectRollback()
	w := httptest.NewRecorder()
	xtActivationConfirmHandler(w, xtActivationTestRequest(t, form, c.quote(2, "activation", form, "5.00:3")))
	if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "data.pending").Bool() {
		t.Fatalf("failed refund was reported as settled: %s", w.Body.String())
	}
	if gjson.Get(w.Body.String(), "data.charged_amount").Exists() {
		t.Fatal("unsettled refund reported a definite payment", w.Body.String())
	}
}

func TestXingtuActivationPendingPreflightRemainsUncertain(t *testing.T) {
	for _, name := range []string{"enabled", "disabled", "read failure", "upstream uncertain"} {
		t.Run(name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("act") {
				case "projects":
					flag := "1"
					if name == "disabled" {
						flag = "0"
					}
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":` + flag + `}]}`))
				case "checkActivation":
					if name == "disabled" {
						t.Error("disabled feature should only check the saved local attempt")
					}
					if name == "upstream uncertain" {
						_, _ = w.Write([]byte(`not a confirmed receipt`))
					} else {
						_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
					}
				default:
					t.Errorf("pending attempt must not send %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			c := xtActivationTestRuntime(t, mock, server)
			form := xtTestForm()
			mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
			if name != "upstream uncertain" {
				query := mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form)))
				if name == "read failure" {
					query.WillReturnError(errors.New("test attempt unavailable"))
				} else {
					query.WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
				}
			}
			result, err := xtConfirmActivation(context.Background(), 2, form, "prior-token")
			var uncertain *xtUpstreamError
			if !errors.As(err, &uncertain) || uncertain.certain || result.ChargedAmount != "" {
				t.Fatalf("pending history or unreadable receipt became a safe rejection: result=%+v err=%v", result, err)
			}
		})
	}
}

func xtActivationTestWaitForSharedCall(t *testing.T) {
	t.Helper()
	// Keep the actual upstream request gated until the duplicate is waiting in Do.
	// This observes the synchronization boundary instead of relying on a sleep.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		buffer := make([]byte, 128<<10)
		n := runtime.Stack(buffer, true)
		if strings.Count(string(buffer[:n]), "singleflight.(*Group).Do(") >= 2 {
			return
		}
		runtime.Gosched()
	}
	t.Fatal("second activation did not reach the concurrent request boundary")
}

func TestXingtuActivationConcurrentReceiptsReportOnePayment(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("act") {
		case "projects":
			_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
		case "checkActivation":
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
		case "activateAccount":
			close(entered)
			<-release
			_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":true,"amount":"0.00","charged_amount":"3.00"}}`))
		}
	}))
	defer server.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	c := xtActivationTestRuntime(t, mock, server)
	form := xtTestForm()
	xtActivationTestQuote(mock, c, form, 4)
	xtActivationTestReserve(mock, c, form)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
	mock.ExpectExec("UPDATE xl_study_xt_activation SET state='confirmed'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	token := c.quote(2, "activation", form, "5.00:3")
	type outcome struct {
		result xtActivation
		err    error
	}
	leader, follower := make(chan outcome, 1), make(chan outcome, 1)
	call := func(target chan<- outcome) {
		result, err := xtConfirmActivation(context.Background(), 2, form, token)
		target <- outcome{result, err}
	}
	go call(leader)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first activation never reached the upstream write")
	}
	go call(follower)
	xtActivationTestWaitForSharedCall(t)
	close(release)
	one, two := <-leader, <-follower
	if one.err != nil || two.err != nil || one.result.Pending || two.result.Pending || one.result.ChargedAmount != "5.00" || two.result.ChargedAmount != "0.00" {
		t.Fatalf("one database debit must produce one paid receipt: leader=%+v/%v follower=%+v/%v", one.result, one.err, two.result, two.err)
	}
}

func TestXingtuActivationDifferentQuoteCannotShareSuccess(t *testing.T) {
	for _, name := range []string{"invalid quote", "different order form"} {
		t.Run(name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			entered, release := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("act") {
				case "projects":
					_, _ = w.Write([]byte(`{"code":200,"data":[{"id":1,"name":"校园跑","is_activation":1}]}`))
				case "checkActivation":
					_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.00","quote_token":"upstream-token"}}`))
				case "activateAccount":
					close(entered)
					<-release
					_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":true,"amount":"0.00","charged_amount":"3.00"}}`))
				}
			}))
			defer server.Close()
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			c := xtActivationTestRuntime(t, mock, server)
			xtReplyTestSource(t, mock, server)
			form := xtTestForm()
			xtActivationTestQuote(mock, c, form, 5)
			xtActivationTestReserve(mock, c, form)
			mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE source_id").WithArgs(c.sourceID, xtDigest(xtIdentity(form))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation WHERE id").WithArgs(int64(9)).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}).AddRow(9, 2, "pending", "5.00"))
			mock.ExpectExec("UPDATE xl_study_xt_activation SET state='confirmed'").WithArgs(int64(9)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			token := c.quote(2, "activation", form, "5.00:3")
			type outcome struct {
				result xtActivation
				err    error
			}
			leader, other := make(chan outcome, 1), make(chan outcome, 1)
			go func() {
				result, err := xtConfirmActivation(context.Background(), 2, form, token)
				leader <- outcome{result, err}
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("first activation never reached the upstream write")
			}
			otherForm, otherToken := form, "invalid-token"
			if name == "different order form" {
				otherForm.Count++
				otherToken = token
			}
			go func() {
				result, err := xtConfirmActivation(context.Background(), 2, otherForm, otherToken)
				other <- outcome{result, err}
			}()
			select {
			case actual := <-other:
				var uncertain *xtUpstreamError
				if !errors.As(actual.err, &uncertain) || uncertain.certain || actual.result.ChargedAmount != "" {
					t.Fatalf("different quote inherited another call's payment receipt: %+v/%v", actual.result, actual.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("different quote shared the in-flight paid activation")
			}
			close(release)
			actual := <-leader
			if actual.err != nil || actual.result.ChargedAmount != "5.00" {
				t.Fatalf("actual payer lost its receipt: %+v/%v", actual.result, actual.err)
			}
		})
	}
}

func TestXingtuActivationDisabledWithoutSchoolNeedsNoAttempt(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
	form := xtTestForm()
	form.School = ""
	result, _, err := xtCheckActivation(context.Background(), &xtClient{}, 2, form, xtProject{})
	if err != nil || result.Required || result.Activated || result.Amount != "0.00" {
		t.Fatalf("ordinary project started requiring activation identity fields: %+v/%v", result, err)
	}
}
