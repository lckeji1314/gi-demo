package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func TestJuziPHPRefundReceiptIsReadOnlyStableAndLocallyScoped(t *testing.T) {
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.Status, row.RefundAmount = "已退款", decimal.RequireFromString("4.123456")
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: "4e9d732e-cf85-4a85-a9e9-5aef053b63a1", SourceRequest: strings.Repeat("b", 32), Kind: "refund", State: "success", BeforeQuantity: row.Quantity, Receipt: `{"orderId":31,"refundedTimes":8}`}
	var requestID string
	for i := 0; i < 2; i++ {
		jzCoreGet(mock, row)
		mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? AND kind='refund' AND state='success' ORDER BY id DESC LIMIT 2")).WithArgs(row.ID, row.UID).WillReturnRows(jzCoreOpRows(op))
		w := httptest.NewRecorder()
		jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "refund_receipt", map[string]any{"id": row.ID}))
		response := gjson.Parse(w.Body.String())
		data := response.Get("data")
		if !response.Get("success").Bool() || response.Get("code").Int() != 200 || data.Get("operationState").String() != "success" || data.Get("operationKind").String() != "refund" {
			t.Fatal(w.Body.String())
		}
		rid := data.Get("requestId").String()
		if !jzPHPRequestPattern.MatchString(rid) || i > 0 && rid != requestID {
			t.Fatalf("unstable PHP receipt ID: %q / %q", requestID, rid)
		}
		requestID = rid
		receipt := data.Get("receipt")
		if data.Get("id").Int() != row.ID || receipt.Get("orderId").Int() != row.ID || receipt.Get("totalQuantity").Int() != int64(row.Quantity) || receipt.Get("finished").Int() != int64(row.Finished) || receipt.Get("refundedTimes").Int() != 8 || receipt.Get("refundedAmount").String() != "4.123456" || receipt.Get("school").String() != row.School || receipt.Get("account").String() != row.User {
			t.Fatal(w.Body.String())
		}
		if strings.Contains(w.Body.String(), op.SourceRequest) || strings.Contains(w.Body.String(), "\"orderId\":31") {
			t.Fatal("supplier identity exposed", w.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJuziPHPRefundReceiptNeverTreatsStatusAloneAsSettlement(t *testing.T) {
	for _, scenario := range []string{"upstream only", "missing receipt", "duplicate receipt", "wrong order", "excess refund count", "changed total", "unsettled operation"} {
		t.Run(scenario, func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			row.Status, row.RefundAmount = "已退款", decimal.NewFromInt(8)
			op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: strings.Repeat("a", 32), Kind: "refund", State: "success", BeforeQuantity: row.Quantity, Receipt: `{"orderId":31,"refundedTimes":8}`}
			ops := []jzOperation{op}
			switch scenario {
			case "upstream only":
				row.Status = "上游已退款"
			case "missing receipt":
				ops = nil
			case "duplicate receipt":
				ops = append(ops, op)
			case "wrong order":
				ops[0].OrderID++
			case "excess refund count":
				ops[0].Receipt = `{"orderId":31,"refundedTimes":9}`
			case "changed total":
				ops[0].BeforeQuantity++
			case "unsettled operation":
				ops[0].State = "acknowledged"
			}
			jzCoreGet(mock, row)
			if scenario != "upstream only" {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? AND kind='refund' AND state='success' ORDER BY id DESC LIMIT 2")).WithArgs(row.ID, row.UID).WillReturnRows(jzCoreOpRows(ops...))
			}
			w := httptest.NewRecorder()
			jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "refund_receipt", map[string]any{"id": row.ID}))
			if gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "code").Int() != 409 || gjson.Get(w.Body.String(), "data.receipt").Exists() {
				t.Fatal(w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestJuziPHPUpstreamRefundStatusExplainsUnsettledBalance(t *testing.T) {
	row := jzCoreRow(t)
	row.Status = "上游已退款"
	data, err := jzPHPOrderData(row)
	if err != nil || data["status"] != "已退款" || data["refundSettled"] != false || data["refundWarning"] == nil || !strings.Contains(fmt.Sprint(data["todayStatus"]), "结算待核对") {
		t.Fatalf("unsettled refund was hidden: %+v %v", data, err)
	}
}

func TestJuziPHPDrillReturnsDictionaryInsideUnifiedEnvelope(t *testing.T) {
	pjSupplierTestCache(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls++
		if r.Form.Get("act") != "drill" || gjson.Get(r.Form.Get("payload"), "service").String() != "ttts" {
			t.Errorf("unexpected request: %s", r.Form.Encode())
		}
		fmt.Fprint(w, `{"code":1,"data":[{"drillKey":"rope","name":"跳绳","gradeOptions":["S","A"],"defaultGrade":"S","enabled":true,"freePractice":true,"kindText":"自由练习"},{"drillKey":"school","name":"学校项目","gradeOptions":"S,A","defaultGrade":"S","enabled":1}]}`)
	}))
	defer server.Close()
	source := HuoyuanRow{Hid: "88", Name: "橘子", URL: server.URL, User: "supplier-uid", Pass: "supplier-key", Status: 1}
	HuoyuanCache.Set(jzHuoyuanCacheKey, &source, CacheDefaultTTL)
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, 2, "drill", map[string]any{}))
	response := gjson.Parse(w.Body.String())
	if !response.Get("success").Bool() || response.Get("code").Int() != 200 || !response.Get("data.data").IsArray() || response.Get("data.data.0.drillKey").String() != "rope" || !response.Get("data.data.0.freePractice").Bool() || response.Get("data.data.1.freePractice").Type != gjson.Null || calls != 1 {
		t.Fatal(w.Body.String())
	}
}

func TestJuziPHPDrillPlanSurvivesArrayAndJSONStringInput(t *testing.T) {
	for _, plan := range []any{[]any{map[string]any{"key": "rope", "grade": "A"}}, `[{"key":"rope","grade":"A"}]`} {
		form, err := jzPHPForm(map[string]any{"service": "ttts", "school": "", "workMode": "homework", "drillPlan": plan})
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(form)
		if err != nil || gjson.GetBytes(body, "drillPlan.0.key").String() != "rope" || gjson.GetBytes(body, "drillPlan.0.grade").String() != "A" {
			t.Fatal("drill plan was discarded", string(body), err)
		}
	}
}

func TestJuziPHPOriginalRequestBindsDrillPlanWithoutReloadingDictionary(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			mock := xtTestDB(t)
			row := jzCoreRow(t)
			form, err := jzDecodeForm(row)
			if err != nil {
				t.Fatal(err)
			}
			form.WorkMode = "homework"
			form.DrillPlan = jzDrillPlan{{Key: "rope", Grade: "A"}}
			jzNormalizeForm(&form)
			rid := strings.Repeat("a", 32)
			op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: rid, Kind: "order", State: "success", Quantity: 10, PayloadHash: jzDigest(form), Receipt: `{"orderId":31,"quantity":10}`}
			if changed {
				form.DrillPlan[0].Grade = "S"
			}
			lock := jzPHPTestLock(mock, row.UID, rid)
			mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE uid=? AND request_id=?")).WithArgs(row.UID, rid).WillReturnRows(jzCoreOpRows(op))
			if !changed {
				jzCoreGet(mock, row)
			}
			jzPHPTestUnlock(mock, lock)
			body, _ := json.Marshal(form)
			var payload map[string]any
			_ = json.Unmarshal(body, &payload)
			payload["requestId"] = rid
			w := httptest.NewRecorder()
			jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "order", payload))
			if gjson.Get(w.Body.String(), "success").Bool() == changed {
				t.Fatal("request identity did not bind the selection", w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
