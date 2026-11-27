package main

import (
	"context"
	"database/sql/driver"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type jzSnapshotArgument func(driver.Value) bool

func (f jzSnapshotArgument) Match(value driver.Value) bool { return f(value) }

func TestJuziDrillPlanWireFormsAndLegacyIdentity(t *testing.T) {
	base := jzClientModelForm("ttts")
	base.WorkMode = "homework"
	legacy, err := json.Marshal(base)
	if err != nil || strings.Contains(string(legacy), "drillPlan") {
		t.Fatalf("legacy JSON changed: %s %v", legacy, err)
	}
	for _, encoded := range []string{`[{"key":"jump"}]`, `"[{\"key\":\"jump\"}]"`} {
		var form jzForm
		if err := json.Unmarshal([]byte(`{"drillPlan":`+encoded+`}`), &form); err != nil {
			t.Fatal(err)
		}
		if len(form.DrillPlan) != 1 || form.DrillPlan[0].Key != "jump" || form.DrillPlan[0].Grade != "S" {
			t.Fatalf("unexpected plan: %#v", form.DrillPlan)
		}
	}
	for _, encoded := range []string{`null`, `{}`, `"broken"`, `[{"key":"jump","grade":null}]`, `[{"key":"jump","grade":""}]`, `[{"key":"jump"},{"key":"jump"}]`, `[{"key":"bad key"}]`, `[{"key":"jump","grade":"s"}]`, `[{"key":"jump","name":42}]`} {
		var plan jzDrillPlan
		if err := json.Unmarshal([]byte(encoded), &plan); err == nil {
			t.Fatalf("accepted invalid plan %s", encoded)
		}
	}
	empty := base
	if err := json.Unmarshal([]byte(`{"drillPlan":[]}`), &empty); err != nil || jzDigest(empty) != jzDigest(base) {
		t.Fatal("empty selection changed original request identity")
	}
	selected := base
	selected.DrillPlan = jzDrillPlan{{Key: "jump", Grade: "S"}}
	quote := jzMakeQuote("source", 2, "order", selected, "10")
	changed := selected
	changed.DrillPlan = jzDrillPlan{{Key: "jump", Grade: "A"}}
	if jzDigest(changed) == jzDigest(selected) || jzCheckQuote("source", 2, "order", changed, "10", quote) == nil {
		t.Fatal("changed target grade reused the original quote or request identity")
	}
	changed.DrillPlan = jzDrillPlan{{Key: "squat", Grade: "S"}}
	if jzCheckQuote("source", 2, "order", changed, "10", quote) == nil {
		t.Fatal("changed selection reused the original quote")
	}
	selected.WorkMode = "run"
	jzNormalizeForm(&selected)
	if len(selected.DrillPlan) != 0 || jzPayload(selected)["drillPlan"] != nil {
		t.Fatal("running-only request retained homework")
	}
	for _, service := range []string{"tsn", "tsn2", "yyd", "hqt"} {
		form := jzClientModelForm(service)
		form.DrillPlan = jzDrillPlan{{Key: "jump", Grade: "S"}}
		if jzValidateFormAt(form, "2026-10-25") == nil {
			t.Fatalf("%s accepted homework selection", service)
		}
	}
}

func TestJuziDrillsUseLiveDictionaryAndPreserveUnknownClassification(t *testing.T) {
	reply := `{"code":1,"data":[{"drillKey":"free","name":"自由练习","gradeOptions":["S","A"],"enabled":true,"freePractice":true,"kindText":"自由练习"},{"drillKey":"school","name":"学校作业","gradeOptions":"S, A","enabled":"1","freePractice":0},{"drillKey":"legacy","name":"历史项目","gradeOptions":["S"],"enabled":1},{"drillKey":"disabled","enabled":false}]}`
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = r.ParseForm()
		if r.Form.Get("act") != "drill" || gjson.Get(r.Form.Get("payload"), "service").String() != "ttts" || gjson.Get(r.Form.Get("payload"), "enabledOnly").Int() != 1 {
			t.Errorf("unexpected dictionary request %v", r.Form)
		}
		fmt.Fprint(w, reply)
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "test-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	items, err := jzReadDrills(context.Background(), c)
	if err != nil || len(items) != 3 || items[0].FreePractice == nil || !*items[0].FreePractice || items[1].FreePractice == nil || *items[1].FreePractice || items[2].FreePractice != nil {
		t.Fatalf("classification changed: %+v %v", items, err)
	}
	form := jzClientModelForm("ttts")
	form.WorkMode = "homework"
	form.DrillPlan = jzDrillPlan{{Key: "school", Grade: "A"}}
	if err := jzValidateDrillPlan(context.Background(), c, form); err != nil {
		t.Fatal(err)
	}
	for _, plan := range []jzDrillPlan{{{Key: "disabled", Grade: "S"}}, {{Key: "school", Grade: "B"}}, {{Key: "missing", Grade: "S"}}} {
		form.DrillPlan = plan
		if jzValidateDrillPlan(context.Background(), c, form) == nil {
			t.Fatalf("accepted unavailable project or grade: %#v", plan)
		}
	}
	before := calls
	form.DrillPlan = nil
	if err := jzValidateDrillPlan(context.Background(), c, form); err != nil || calls != before {
		t.Fatal("default all-homework mode unnecessarily required the dictionary")
	}
	for _, bad := range []string{`{"drillKey":"x","name":"作业","enabled":true,"gradeOptions":["A"]}`, `{"drillKey":"x","name":"作业","enabled":true,"gradeOptions":["S","S"]}`, `{"drillKey":"x","name":"作业","enabled":true,"gradeOptions":["S"],"freePractice":"unknown"}`} {
		reply = `{"code":1,"data":[` + bad + `]}`
		if _, err := jzReadDrills(context.Background(), c); err == nil {
			t.Fatalf("accepted malformed dictionary %s", reply)
		}
	}
}

func TestJuziAutomaticSchoolOnlyAppliesToDailyJump(t *testing.T) {
	for _, service := range []string{"ttts", "tsn", "tsn2", "yyd", "hqt"} {
		form := jzClientModelForm(service)
		form.School = ""
		if err := jzValidateFormAt(form, "2026-10-25"); (err == nil) != (service == "ttts") {
			t.Fatalf("%s empty school: %v", service, err)
		}
	}
	for _, tc := range []struct {
		service, expected, raw string
		valid                  bool
	}{
		{"ttts", "", `"测试大学"`, true}, {"ttts", "", `""`, true},
		{"ttts", "测试大学", `"测试大学"`, true}, {"ttts", "测试大学", `"其他学校"`, false},
		{"hqt", "", `"测试大学"`, false}, {"ttts", "", `null`, false},
		{"ttts", "", `123`, false}, {"ttts", "", `"bad\nschool"`, false},
	} {
		if jzSchoolMatches(tc.service, tc.expected, gjson.Parse(tc.raw)) != tc.valid {
			t.Fatalf("unexpected school match: %+v", tc)
		}
	}
	if jzAccountLockKey("source", "ttts", "", "student") != jzAccountLockKey("source", "ttts", "测试大学", "student") {
		t.Fatal("school discovery changed the daily-jump account lock")
	}
	if jzAccountLockKey("source", "hqt", "甲大学", "student") == jzAccountLockKey("source", "hqt", "乙大学", "student") {
		t.Fatal("other sport account locks lost their school scope")
	}
}

func TestJuziRecoveryKeepsOriginalDrillsAndSavesDiscoveredSchool(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	form, err := jzDecodeForm(row)
	if err != nil {
		t.Fatal(err)
	}
	form.School, form.WorkMode = "", "homework"
	form.DrillPlan = jzDrillPlan{{Key: "retired-after-submission", Grade: "A"}}
	jzNormalizeForm(&form)
	row.Payload, err = jzEncode(form)
	if err != nil {
		t.Fatal(err)
	}
	row.State, row.School, row.YID, row.Finished = "pending", "", 0, 0
	rid := strings.Repeat("d", 32)
	intent := jzPayload(form)
	intent["_billingDay"] = jzToday()
	payload, err := jzEncode(intent)
	if err != nil {
		t.Fatal(err)
	}
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		act := r.Form.Get("act")
		calls = append(calls, act)
		wire := gjson.Parse(r.Form.Get("payload"))
		if wire.Get("requestId").String() != rid {
			t.Error("recovery changed original request ID")
		}
		switch act {
		case "operation":
			fmt.Fprintf(w, `{"code":1,"requestId":%q,"operationState":"not_found"}`, rid)
		case "quote", "order":
			if wire.Get("drillPlan.0.key").String() != "retired-after-submission" || wire.Get("drillPlan.0.grade").String() != "A" || wire.Get("school").String() != "" || wire.Get("_billingDay").Exists() {
				t.Errorf("recovery changed stored selection: %s", wire.Raw)
			}
			if act == "quote" {
				fmt.Fprint(w, `{"code":1,"amount":"10.0000"}`)
			} else {
				fmt.Fprintf(w, `{"code":1,"id":31,"requestId":%q,"operationState":"success","operationKind":"order","receipt":{"orderId":31,"service":"ttts","school":"识别大学","account":"student","quantity":10}}`, rid)
			}
		default:
			t.Errorf("recovery must not reload the current dictionary: %s", act)
			fmt.Fprint(w, `{"code":-1}`)
		}
	}))
	defer server.Close()
	c, err := jzNewHTTPClient(server.URL, "1", "test-key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	row.SourceID = c.sourceID
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, Kind: "order", State: "prepared", SourceRequest: rid, Quantity: 10, Payload: payload}
	jzCoreGet(mock, row)
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='unknown'").WithArgs(op.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='acknowledged'").WithArgs(sqlmock.AnyArg(), op.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	ack := op
	ack.State, ack.Receipt = "acknowledged", `{"orderId":31,"quantity":10,"school":"识别大学"}`
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=? FOR UPDATE")).WithArgs(op.ID).WillReturnRows(jzCoreOpRows(ack))
	mock.ExpectQuery(regexp.QuoteMeta(jzOrderBaseSelect + " WHERE o.id=? FOR UPDATE")).WithArgs(row.ID).WillReturnRows(jzCoreOrderRows(row))
	mock.ExpectExec("UPDATE xl_study_jz_order SET yid=").WithArgs(int64(31), row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE xl_study_jz_order SET school=? WHERE id=? AND school=''")).WithArgs("识别大学", row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE xl_study_jz_operation SET state='success'").WithArgs(op.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	row.YID, row.State, row.School = 31, "confirmed", "识别大学"
	jzCoreGet(mock, row)
	got, err := jzRunOperation(context.Background(), c, op)
	if err != nil || got.School != "识别大学" || strings.Join(calls, ",") != "operation,quote,order" {
		t.Fatalf("recovery=%+v actions=%v err=%v", got, calls, err)
	}
	view, err := jzView(got, row.UID)
	if err != nil || view.School != "识别大学" || len(view.DrillPlan) != 1 || view.DrillPlan[0].Grade != "A" {
		t.Fatalf("school or selection absent from order view: %+v %v", view, err)
	}
	original, err := jzDecodeForm(got)
	if err != nil || original.School != "" {
		t.Fatal("school discovery rewrote the original request")
	}
}

func TestJuziPasswordWaitsForSchoolAndChecksUnidentifiedForeignOrders(t *testing.T) {
	for _, school := range []string{"", "识别大学"} {
		t.Run(firstNonEmpty(school, "pending school"), func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			row.School = school
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				fmt.Fprint(w, `{"code":1}`)
			}))
			defer server.Close()
			pjSupplierTestCache(t)
			source := HuoyuanRow{Hid: "88", Name: "橘子", URL: server.URL, User: "1", Pass: "test-key", Status: 1}
			HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
			client, err := jzNewHTTPClient(source.URL, source.User, source.Pass, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			row.SourceID = client.sourceID
			jzCoreGet(mock, row)
			lock := jzAccountLockKey(row.SourceID, row.Service, row.School, row.User)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT GET_LOCK(?,0)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
			jzCoreGet(mock, row)
			mock.ExpectQuery(`SELECT COUNT\(\*\) FROM xl_study_jz_operation p JOIN xl_study_jz_order o ON o.id=p.order_id WHERE o.source_id=\? AND o.service=\? AND \(o.school=\? OR o.school='' OR \?=''\) AND o.user=\?`).WithArgs(row.SourceID, "ttts", school, school, row.User).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			if school != "" {
				mock.ExpectQuery(`SELECT COUNT\(\*\) FROM xl_study_jz_order WHERE source_id=\? AND service=\? AND \(school=\? OR school='' OR \?=''\) AND user=\? AND uid<>\?`).WithArgs(row.SourceID, "ttts", school, school, row.User, row.UID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			}
			mock.ExpectQuery(regexp.QuoteMeta("SELECT RELEASE_LOCK(?)")).WithArgs(lock).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
			request := httptest.NewRequest(http.MethodPost, "/api/juzi/order/password", nil)
			request = request.WithContext(context.WithValue(request.Context(), "userID", row.UID))
			response := httptest.NewRecorder()
			jzUpdateSimple(response, request, row.ID, "pass", "new-password")
			want := "学校尚在自动识别"
			if school != "" {
				want = "该账号存在其他用户订单"
			}
			if response.Code != 400 || !strings.Contains(response.Body.String(), want) || calls != 0 {
				t.Fatalf("unsafe password request: %d %s upstream calls=%d", response.Code, response.Body.String(), calls)
			}
		})
	}
}

func TestJuziDrillNamesSnapshotWithoutChangingQuoteOrRecoveryIntent(t *testing.T) {
	for _, clientName := range []string{"", "调用方提供的名称"} {
		t.Run(firstNonEmpty(clientName, "Vue key and grade"), func(t *testing.T) {
			pjTestConfigCaches(t)
			mock := xtTestDB(t)
			_ = xtTestEncryptedForm(t)
			form := jzClientModelForm("ttts")
			form.School, form.WorkMode, form.StartDate = "", "homework", jzToday()
			form.DrillPlan = jzDrillPlan{{Key: "jump", Grade: "A", Name: clientName}}
			jzNormalizeForm(&form)
			originalHash := jzDigest(form)
			name := "跳绳作业"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				switch r.Form.Get("act") {
				case "info":
					fmt.Fprint(w, `{"code":1,"service":"ttts","schools":[],"canOrder":true}`)
				case "drill":
					fmt.Fprintf(w, `{"code":1,"data":[{"drillKey":"jump","name":%q,"gradeOptions":["S","A"],"enabled":true}]}`, name)
				case "quote":
					if got := gjson.Get(r.Form.Get("payload"), "drillPlan.0.name").String(); got != clientName {
						t.Errorf("dictionary name modified upstream intent: %q", got)
					}
					fmt.Fprint(w, `{"code":1,"amount":"10.0000"}`)
				default:
					t.Errorf("unexpected action %s", r.Form.Get("act"))
				}
			}))
			defer server.Close()
			c, err := jzNewHTTPClient(server.URL, "1", "test-key", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.WithValue(context.Background(), jzPHPContextKey{}, true)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"ttts","price":"1","enabled":true}]}`))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
			first, err := jzOrderQuote(ctx, c, 2, form)
			if err != nil || len(first.DrillPlan) != 1 || first.DrillPlan[0].Name != "跳绳作业" {
				t.Fatalf("quote did not capture dictionary name: %+v %v", first, err)
			}
			name = "更名后的跳绳作业"
			mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"ttts","price":"1","enabled":true}]}`))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid=?")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1"))
			second, err := jzOrderQuote(ctx, c, 2, form)
			if err != nil || second.DrillPlan[0].Name != name || first.DrillPlan[0].Name != "跳绳作业" || jzDigest(form) != originalHash {
				t.Fatalf("dictionary rename changed saved selection: %+v %+v %v", first, second, err)
			}
			if err := jzCheckQuote(c.sourceID, 2, "order", []any{form, second.ChargeRate.String()}, second.Amount, first.QuoteToken); err != nil {
				t.Fatalf("dictionary rename invalidated existing quote: %v", err)
			}
			encodedQuote, err := json.Marshal(first)
			if err != nil || gjson.GetBytes(encodedQuote, "drillPlan").Exists() {
				t.Fatal("display snapshot escaped as a client quote field")
			}
			var savedPayload string
			display := jzSnapshotArgument(func(value driver.Value) bool {
				cipher, ok := value.(string)
				if !ok {
					return false
				}
				plain, err := huoyuanDecrypt(cipher)
				if err != nil {
					return false
				}
				savedPayload = cipher
				return gjson.Get(plain, "drillPlan.0.name").String() == "跳绳作业" && gjson.Get(plain, "drillPlan.0.grade").String() == "A"
			})
			original := jzSnapshotArgument(func(value driver.Value) bool {
				cipher, ok := value.(string)
				if !ok {
					return false
				}
				plain, err := huoyuanDecrypt(cipher)
				return err == nil && gjson.Get(plain, "drillPlan.0.key").String() == "jump" && gjson.Get(plain, "drillPlan.0.name").String() == clientName && gjson.Get(plain, "drillPlan.0.grade").String() == "A"
			})
			req := jzAddRequest{jzForm: form, RequestID: strings.Repeat("e", 32)}
			mock.ExpectBegin()
			jzCoreRate(mock, 2, "1")
			mock.ExpectExec("INSERT INTO xl_study_jz_order").WithArgs(int64(2), c.sourceID, "ttts", "", form.User, display, 10, "10", "1", "1").WillReturnResult(sqlmock.NewResult(7, 1))
			mock.ExpectExec("INSERT INTO xl_study_jz_operation").WithArgs(int64(2), int64(7), req.RequestID, sqlmock.AnyArg(), "order", originalHash, original, "10", "1", "1", 10, 0).WillReturnResult(sqlmock.NewResult(8, 1))
			jzCoreBalance(mock, 2, "-10.0000", "90.0000", "橘子运动下单预扣")
			mock.ExpectCommit()
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE id=?")).WithArgs(int64(8)).WillReturnRows(jzCoreOpRows(jzOperation{ID: 8, OrderID: 7, UID: 2, Kind: "order", State: "prepared"}))
			if _, err := jzReserveOrder(ctx, c, 2, req, first); err != nil {
				t.Fatal(err)
			}
			view, err := jzView(jzOrderRow{ID: 7, UID: 2, Service: "ttts", Payload: savedPayload, Quantity: 10, Amount: decimal.NewFromInt(10)}, 2)
			if err != nil || view.DrillPlan[0].Name != "跳绳作业" || jzDigest(form) != originalHash {
				t.Fatalf("stored names did not survive order view: %+v %v", view, err)
			}
		})
	}
}
