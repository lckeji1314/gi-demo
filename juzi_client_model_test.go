package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func jzClientModelForm(service string) jzForm {
	return jzForm{Service: service, School: "测试大学", User: "student", Pass: "student-password", SportNum: 10, StartDate: "2026-10-25", Distance: decimal.RequireFromString("2.5"), WorkMode: "run", Fence: "东校区", NorunWeekDay: []string{"6", "7"}, RunWeekDay: []string{"1", "3", "5"}, RunWeekTimes: 3, SpeedRange: []int{5, 8}, StartTimeRange: "08:00~10:00"}
}

func TestJuziFormMatchesOfficialServiceRules(t *testing.T) {
	for _, service := range []string{"ttts", "tsn", "tsn2", "yyd", "hqt"} {
		f := jzClientModelForm(service)
		if err := jzValidateFormAt(f, "2026-10-25"); err != nil {
			t.Fatalf("%s: %v", service, err)
		}
	}
	cases := []struct {
		name    string
		service string
		change  func(*jzForm)
		valid   bool
	}{
		{"unknown service", "invalid", func(*jzForm) {}, false},
		{"automatic school", "ttts", func(f *jzForm) { f.School = " " }, true},
		{"empty password", "ttts", func(f *jzForm) { f.Pass = "" }, false},
		{"control character", "ttts", func(f *jzForm) { f.Pass = "pass\nword" }, false},
		{"invalid utf8", "ttts", func(f *jzForm) { f.User = string([]byte{0xff}) }, false},
		{"byte length limit", "ttts", func(f *jzForm) { f.School = strings.Repeat("中", 67) }, false},
		{"zero count", "ttts", func(f *jzForm) { f.SportNum = 0 }, false},
		{"count limit", "ttts", func(f *jzForm) { f.SportNum = 1000 }, false},
		{"date strict format", "ttts", func(f *jzForm) { f.StartDate = "2026-1-1" }, false},
		{"date invalid calendar", "ttts", func(f *jzForm) { f.StartDate = "2026-11-31" }, false},
		{"future limit", "ttts", func(f *jzForm) { f.StartDate = "2027-10-26" }, false},
		{"ttts run past forbidden", "ttts", func(f *jzForm) { f.StartDate = "2026-10-24" }, false},
		{"ttts backfill boundary", "ttts", func(f *jzForm) { f.WorkMode = "run_homework"; f.StartDate = "2026-10-18" }, true},
		{"ttts backfill too old", "ttts", func(f *jzForm) { f.WorkMode = "run_homework"; f.StartDate = "2026-10-17" }, false},
		{"ttts homework no distance", "ttts", func(f *jzForm) { f.WorkMode = "homework"; f.Distance = decimal.Zero }, true},
		{"ttts wrong mode", "ttts", func(f *jzForm) { f.WorkMode = "invalid" }, false},
		{"ttts distance limit", "ttts", func(f *jzForm) { f.Distance = decimal.RequireFromString("5.1") }, false},
		{"distance precision", "tsn", func(f *jzForm) { f.Distance = decimal.RequireFromString("2.55") }, false},
		{"distance lower bound", "tsn", func(f *jzForm) { f.Distance = decimal.Zero }, false},
		{"tsn historical date", "tsn", func(f *jzForm) { f.StartDate = "2026-10-24" }, false},
		{"hqt historical date", "hqt", func(f *jzForm) { f.StartDate = "2026-02-01" }, true},
		{"hqt oldest date", "hqt", func(f *jzForm) { f.StartDate = "2026-01-31" }, false},
		{"hqt school exception", "hqt", func(f *jzForm) { f.School = " 西南林业大学 "; f.StartDate = "2026-10-24" }, false},
		{"tsn2 fence required", "tsn2", func(f *jzForm) { f.Fence = "" }, false},
		{"hqt fence required", "hqt", func(f *jzForm) { f.Fence = "" }, false},
		{"run weekday required", "tsn", func(f *jzForm) { f.RunWeekDay = nil }, false},
		{"run weekday duplicate", "tsn2", func(f *jzForm) { f.RunWeekDay = []string{"1", "1"} }, false},
		{"weekday invalid", "yyd", func(f *jzForm) { f.NorunWeekDay = []string{"0"} }, false},
		{"weekday leading zero", "ttts", func(f *jzForm) { f.NorunWeekDay = []string{"01"} }, false},
		{"rest every day", "ttts", func(f *jzForm) { f.NorunWeekDay = []string{"1", "2", "3", "4", "5", "6", "7"} }, false},
		{"weekly count exceeds available days", "yyd", func(f *jzForm) { f.RunWeekTimes = 6 }, false},
		{"weekly count zero", "hqt", func(f *jzForm) { f.RunWeekTimes = 0 }, false},
		{"ttts weekly count derived", "ttts", func(f *jzForm) { f.RunWeekTimes = 0 }, true},
		{"cloud no distance", "yyd", func(f *jzForm) { f.Distance = decimal.Zero }, true},
		{"speed incomplete", "ttts", func(f *jzForm) { f.SpeedRange = []int{5} }, false},
		{"speed too slow", "ttts", func(f *jzForm) { f.SpeedRange = []int{2, 8} }, false},
		{"speed too high", "ttts", func(f *jzForm) { f.SpeedRange = []int{5, 21} }, false},
		{"speed reverse", "ttts", func(f *jzForm) { f.SpeedRange = []int{8, 5} }, false},
		{"time malformed", "ttts", func(f *jzForm) { f.StartTimeRange = "8:00~10:00" }, false},
		{"time reverse", "ttts", func(f *jzForm) { f.StartTimeRange = "10:00~08:00" }, false},
		{"time invalid", "ttts", func(f *jzForm) { f.StartTimeRange = "08:00~24:00" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := jzClientModelForm(tc.service)
			tc.change(&f)
			err := jzValidateFormAt(f, "2026-10-25")
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

func TestJuziPayloadUsesOfficialFieldsWithoutMutatingForm(t *testing.T) {
	f := jzClientModelForm("ttts")
	f.User, f.School, f.WorkMode = " student ", " 测试大学 ", "homework"
	p := jzPayload(f)
	if p["distance"] != 0 || p["runWeekTimes"] != 5 || p["user"] != "student" || p["school"] != "测试大学" {
		t.Fatalf("incorrect daily-jump payload: %#v", p)
	}
	if _, ok := p["runWeekDay"]; ok {
		t.Fatal("unrelated run-week field included")
	}
	p["norunWeekDay"].([]string)[0] = "1"
	p["speedRange"].([]int)[0] = 3
	if f.NorunWeekDay[0] != "6" || f.SpeedRange[0] != 5 || f.User != " student " {
		t.Fatal("payload construction mutated form")
	}
	p = jzPayload(jzClientModelForm("tsn2"))
	if p["distance"] != "2.5" || p["fence"] != "东校区" || len(p["runWeekDay"].([]string)) != 3 {
		t.Fatalf("incorrect fitness payload: %#v", p)
	}
	for _, key := range []string{"norunWeekDay", "runWeekTimes", "workMode"} {
		if _, ok := p[key]; ok {
			t.Fatalf("unrelated field: %s", key)
		}
	}
	p = jzPayload(jzClientModelForm("yyd"))
	if _, ok := p["distance"]; ok {
		t.Fatal("cloud sport should not send a distance")
	}
}

func TestJuziFeeRespectsDistanceBackfillAndRounding(t *testing.T) {
	for _, tc := range []struct{ service, date, want string }{
		{"ttts", "2026-10-25", "12.3457"}, {"ttts", "2026-10-24", "18.5185"},
		{"tsn", "2026-10-25", "30.8642"}, {"tsn2", "2026-10-25", "30.8642"},
		{"yyd", "2026-10-25", "12.3457"}, {"hqt", "2026-10-25", "12.3457"}, {"hqt", "2026-10-24", "18.5185"},
	} {
		f := jzClientModelForm(tc.service)
		f.StartDate, f.WorkMode = tc.date, "run_homework"
		fee, err := jzCalculateFeeAt(decimal.RequireFromString("1.234567"), f, 4, "2026-10-25")
		if err != nil || fee.String() != tc.want {
			t.Fatalf("%s/%s: amount=%s want=%s err=%v", tc.service, tc.date, fee, tc.want, err)
		}
	}
	f := jzClientModelForm("ttts")
	for _, unit := range []string{"0", "-1", "999999999", "0.000000001"} {
		if _, err := jzCalculateFeeAt(decimal.RequireFromString(unit), f, 4, "2026-10-25"); err == nil {
			t.Fatalf("invalid resulting amount accepted: %s", unit)
		}
	}
}

func TestJuziAPIURLNormalizesOfficialPaths(t *testing.T) {
	for _, raw := range []string{" https://supplier.example/ ", "https://supplier.example/juzi_sport/", "https://supplier.example/juzi_sport/api.php/"} {
		got, err := jzAPIURL(raw)
		if err != nil || got != "https://supplier.example/juzi_sport/api.php" {
			t.Fatalf("%s => %s, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "supplier.example", "ftp://supplier.example", "https://uid:key@supplier.example", "https://supplier.example?key=secret", "https://supplier.example?", "https://supplier.example/#fragment", "https://supplier.example:65536", "https://supplier.example/a/../b", "https://supplier.example/%2e%2e/", "https://supplier.example/%5cprivate", "https://supplier.example/%0a", "https://supplier.example/api.php"} {
		if _, err := jzAPIURL(raw); err == nil {
			t.Errorf("unsafe URL accepted: %s", raw)
		}
	}
}

func TestJuziClientUsesFormProtocolAndReturnsRejectionReceipt(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/juzi_sport/api.php" || r.URL.RawQuery != "" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.PostForm.Get("login_uid") != "supplier-uid" || r.PostForm.Get("login_key") != "supplier-secret" || r.PostForm.Get("act") != "order" || len(r.PostForm) != 4 {
			t.Error("incorrect POST credentials or action")
		}
		p := gjson.Parse(r.PostForm.Get("payload"))
		if p.Get("service").String() != "tsn2" || p.Get("requestId").String() != "request-1" || p.Get("runWeekDay.#").Int() != 2 {
			t.Error("nested JSON payload changed")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"code":-1,"operationState":"rejected","requestId":"request-1","msg":"余额不足"}`)
	}))
	defer server.Close()
	client, err := jzNewHTTPClient(server.URL, " supplier-uid ", "supplier-secret", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"requestId": "request-1", "runWeekDay": []string{"1", "3"}}
	result, err := client.call(context.Background(), "tsn2", "order", p)
	if err != nil || result.Get("code").Int() != -1 || result.Get("operationState").String() != "rejected" || calls != 1 {
		t.Fatalf("decoded business receipt was not preserved: %s %v", result.Raw, err)
	}
	if _, changed := p["service"]; changed {
		t.Fatal("client mutated caller payload")
	}
	for _, tc := range []struct {
		service, act string
		payload      map[string]any
	}{
		{"invalid", "order", nil}, {"tsn2", "settings_save", nil}, {"tsn2", "order", map[string]any{"service": "ttts"}}, {"tsn2", "order", map[string]any{"value": make(chan int)}},
	} {
		if _, err := client.call(context.Background(), tc.service, tc.act, tc.payload); err == nil {
			t.Error("invalid request accepted")
		}
	}
	if calls != 1 {
		t.Fatal("invalid operation reached upstream")
	}
}

func TestJuziClientRejectsUnconfirmedResponsesWithoutRetry(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"http", `{"code":1}`, 500}, {"invalid JSON", `broken`, 200}, {"array", `[1]`, 200}, {"missing code", `{}`, 200}, {"oversize", strings.Repeat(" ", jzResponseLimit+1), 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := jzNewHTTPClient(server.URL, "uid", "secret", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.call(context.Background(), "ttts", "order", nil); err == nil || calls != 1 {
				t.Fatalf("error=%v calls=%d", err, calls)
			}
		})
	}
}

func TestJuziClientNeverForwardsCredentialsThroughRedirect(t *testing.T) {
	forwarded := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	injected := server.Client()
	injected.Timeout = time.Minute
	client, err := jzNewHTTPClient(server.URL, "uid", "secret", injected)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.call(context.Background(), "ttts", "order", nil); err == nil || forwarded != 0 {
		t.Fatalf("redirect result=%v forwarded=%d", err, forwarded)
	}
	if injected.CheckRedirect != nil || injected.Timeout != time.Minute {
		t.Fatal("injected HTTP client was mutated")
	}
}

func TestJuziClientSanitizesUpstreamMessages(t *testing.T) {
	client := &jzClient{uid: "supplier-uid", key: "supplier-secret"}
	for _, msg := range []string{"key=supplier-secret", "supplier-uid", "https://supplier.example", "SQLSTATE failure", "192.168.1.1", "failed\ntrace"} {
		raw, _ := json.Marshal(msg)
		if got := client.safeMessage(gjson.ParseBytes(raw), "操作未确认"); got != "操作未确认" {
			t.Errorf("message exposed: %s", got)
		}
	}
	if got := client.safeMessage(gjson.Parse(`"<b>余额不足</b>"`), "操作未确认"); got != "余额不足" {
		t.Fatalf("safe message lost: %s", got)
	}
	if got := client.safeMessage(gjson.Parse(`123456`), ""); got != "123456" {
		t.Fatalf("numeric record field lost: %s", got)
	}
}

func TestJuziSupplierUsesUniqueEnabledNameAndEncryptedCredentials(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	pjSupplierTestCache(t)
	mock := xtTestDB(t)
	row := HuoyuanRow{Hid: "88", Pt: "独立模板", Name: "橘子", URL: "https://supplier.example", User: "supplier-uid", Pass: "supplier-secret", Status: 1}
	if err := EncryptHuoyuanFields(&row); err != nil {
		t.Fatal(err)
	}
	query := regexp.QuoteMeta("SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2")
	mock.ExpectQuery("^" + query + "$").WithArgs("橘子").WillReturnRows(pjSupplierRows(row))
	first, err := jzNewClient(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := jzNewClient(context.Background())
	if err != nil || first.uid != "supplier-uid" || first.key != "supplier-secret" || first.sourceID != second.sourceID || first.base != "https://supplier.example/juzi_sport/api.php" {
		t.Fatalf("supplier cache/decryption failed: %v", err)
	}
	if cached := HuoyuanCache.Get(jzHuoyuanCacheKey); cached == nil || cached.Value().Name != "橘子" {
		t.Fatal("name-based supplier cache missing")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestJuziSupplierRejectsMissingDuplicateAndDatabaseFailure(t *testing.T) {
	for _, count := range []int{0, 2, -1} {
		t.Run(fmt.Sprintf("rows-%d", count), func(t *testing.T) {
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			expect := mock.ExpectQuery(regexp.QuoteMeta("SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2")).WithArgs("橘子")
			if count < 0 {
				expect.WillReturnError(fmt.Errorf("database unavailable"))
			} else {
				rows := sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"})
				for i := 0; i < count; i++ {
					rows.AddRow(fmt.Sprint(i+1), "独立", "橘子", "https://supplier.example", "uid", "key", 1)
				}
				expect.WillReturnRows(rows)
			}
			if _, err := jzNewClient(context.Background()); err == nil {
				t.Fatal("missing/ambiguous supplier accepted")
			}
		})
	}
}
