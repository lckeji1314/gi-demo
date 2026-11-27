package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func jzRunPHPChain(t *testing.T, fixture map[string]any) gjson.Result {
	t.Helper()
	binary, pkg := os.Getenv("PHP_BINARY"), os.Getenv("JUZI_PHP_PACKAGE")
	if binary == "" || pkg == "" {
		t.Skip("set PHP_BINARY and JUZI_PHP_PACKAGE for PHP/Go contract checks")
	}
	input, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-n", filepath.Join("tests", "juzi_php_chain_contract.php"))
	cmd.Stdin = bytes.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil || !gjson.ValidBytes(output) {
		t.Fatalf("PHP chain contract: %v\n%s", err, output)
	}
	return gjson.ParseBytes(output)
}

func TestJuziPHPChainUpdatedPackageProtocol(t *testing.T) {
	r := jzRunPHPChain(t, map[string]any{"mode": "protocol"})
	for i, expected := range []string{"https://example.com/juzi_sport/api.php", "https://example.com/juzi_sport/api.php", "https://example.com/api/v1/juzi_sport/api.php", "https://example.com/api/v1/juzi_sport/api.php"} {
		if r.Get(fmt.Sprintf("urls.%d", i)).String() != expected {
			t.Fatal(r.Raw)
		}
	}
	errReply, err := jzNormalizeResponse(r.Get("error"))
	if err != nil || jzSuccess(errReply) || errReply.Get("operationState").String() != "not_submitted" || errReply.Get("msg").String() != "项目等级已变化" {
		t.Fatalf("%s %v", r.Raw, err)
	}
}

func TestJuziPHPChainUpdatedPackageReceivesGoDictionary(t *testing.T) {
	if os.Getenv("PHP_BINARY") == "" || os.Getenv("JUZI_PHP_PACKAGE") == "" {
		t.Skip("PHP contract environment not configured")
	}
	pjSupplierTestCache(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("act") != "drill" {
			t.Error("unexpected upstream action")
		}
		fmt.Fprint(w, `{"code":1,"data":[{"drillKey":"rope","name":"跳绳","gradeOptions":["S","A"],"defaultGrade":"S","enabled":true,"freePractice":true},{"drillKey":"situp","name":"仰卧起坐","gradeOptions":["S"],"enabled":true}]}`)
	}))
	defer server.Close()
	HuoyuanCache.Set(jzHuoyuanCacheKey, &HuoyuanRow{Hid: "88", Name: "橘子", URL: server.URL, User: "fixture-uid", Pass: "fixture-key", Status: 1}, CacheDefaultTTL)
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, 2, "drill", map[string]any{}))
	php := jzRunPHPChain(t, map[string]any{"mode": "drill", "wire": w.Body.String()})
	back, err := jzNormalizeResponse(php)
	if err != nil || !jzSuccess(back) || back.Get("data.0.drillKey").String() != "rope" || !back.Get("data.0.freePractice").Bool() || back.Get("data.1.freePractice").Type != gjson.Null {
		t.Fatalf("%s %v", php.Raw, err)
	}
}

func TestJuziPHPChainUpdatedPackageReceivesGoRefund(t *testing.T) {
	if os.Getenv("PHP_BINARY") == "" || os.Getenv("JUZI_PHP_PACKAGE") == "" {
		t.Skip("PHP contract environment not configured")
	}
	mock := xtTestDB(t)
	row := jzCoreRow(t)
	row.Status = "已退款"
	row.RefundAmount = decimal.RequireFromString("4.123456")
	op := jzOperation{ID: 8, UID: row.UID, OrderID: row.ID, RequestID: strings.Repeat("a", 32), Kind: "refund", State: "success", BeforeQuantity: 10, Receipt: `{"orderId":31,"refundedTimes":8}`}
	jzCoreGet(mock, row)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM xl_study_jz_operation WHERE order_id=? AND uid=? AND kind='refund' AND state='success' ORDER BY id DESC LIMIT 2")).WithArgs(row.ID, row.UID).WillReturnRows(jzCoreOpRows(op))
	w := httptest.NewRecorder()
	jzPHPHandler(w, jzPHPTestRequest(t, row.UID, "refund_receipt", map[string]any{"id": row.ID}))
	php := jzRunPHPChain(t, map[string]any{"mode": "refund", "wire": w.Body.String()})
	back, err := jzNormalizeResponse(php)
	if err != nil || !jzSuccess(back) || back.Get("receipt.refundedAmount").String() != "4.123456" || back.Get("receipt.orderId").Int() != row.ID || back.Get("receipt.totalQuantity").Int() != 10 {
		t.Fatalf("%s %v", php.Raw, err)
	}
}

func TestJuziPHPChainUpdatedPackageSendsPlanToGo(t *testing.T) {
	r := jzRunPHPChain(t, map[string]any{"mode": "order"})
	var input map[string]any
	if err := json.Unmarshal([]byte(r.Raw), &input); err != nil {
		t.Fatal(err)
	}
	f, err := jzPHPForm(input)
	if err != nil || f.School != "" || f.Service != "ttts" || len(f.DrillPlan) != 1 || f.DrillPlan[0].Key != "rope" || f.DrillPlan[0].Grade != "A" {
		t.Fatalf("form=%+v err=%v", f, err)
	}
}
