package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

func TestPojieNormalizeURL(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		pack        bool
	}{
		{" https://example.com/ ", "https://example.com", false},
		{"https://example.com/api.php/", "https://example.com", false},
		{"https://example.com/base/api.php", "https://example.com/base", false},
		{"https://example.com/pojie/upstream.php/", "https://example.com/pojie/upstream.php", true},
		{"https://example.com/api/v1/", "https://example.com/api/v1/pojie/api.php", true},
		{"https://example.com/base/api/v1", "https://example.com/base/api/v1/pojie/api.php", true},
		{"https://example.com/api/v1/pojie/api.php/", "https://example.com/api/v1/pojie/api.php", true},
		{"https://example.com/pojie/api.php", "https://example.com/pojie/api.php", true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, pack, err := pjNormalizeURL(tc.input)
			if err != nil || got != tc.want || pack != tc.pack {
				t.Fatalf("normalize = %q, %v, %v", got, pack, err)
			}
		})
	}
	for _, input := range []string{"", "example.com", "ftp://example.com", "https://u:p@example.com", "https://example.com?key=x", "https://example.com?", "https://example.com/#fragment", "https://example.com:65536", "https://example.com/a/../api.php", "https://example.com/%0a", "https://example.com/a\\b", "https://example.com/a b"} {
		t.Run("reject "+input, func(t *testing.T) {
			if _, _, err := pjNormalizeURL(input); err == nil {
				t.Fatalf("accepted unsafe URL %q", input)
			}
		})
	}
}

func TestPojieGoGatewayUsesNormalizedPathAndPreservesResponse(t *testing.T) {
	for _, suffix := range []string{"/api/v1", "/api/v1/", "/api/v1/pojie/api.php"} {
		t.Run(suffix, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/pojie/api.php" || r.URL.RawQuery != "" {
					t.Errorf("unexpected gateway request %s %s", r.Method, r.URL)
				}
				raw, _ := io.ReadAll(r.Body)
				body := gjson.ParseBytes(raw)
				if body.Get("act").String() != "order" || body.Get("uid").String() != "account" || body.Get("key").String() != "secret" || body.Get("request_id").String() != "original-request" {
					t.Error("gateway request lost translated action or envelope credentials")
				}
				fmt.Fprint(w, `{"success":true,"code":200,"message":"提交成功","yid":"pj-17","money":"2.5000","unit":"1.2500","data":{"id":"17","done_times":0}}`)
			}))
			defer server.Close()
			client, err := pjNewHTTPClient(server.URL+suffix, "account", "secret", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.call(context.Background(), "add", map[string]any{"station_ref": "original-request"})
			if err != nil || result.Get("yid").String() != "pj-17" || result.Get("money").String() != "2.5000" || result.Get("unit").String() != "1.2500" || result.Get("data.id").String() != "17" {
				t.Fatalf("standard response lost business envelope: %s %v", result.Raw, err)
			}
		})
	}
}

func TestPojieStandardResponseAndFailureCertainty(t *testing.T) {
	for _, tc := range []struct {
		name, body, message string
		status              int
		ok, certain         bool
	}{
		{"success", `{"success":true,"code":200,"data":{}}`, "", 200, true, false},
		{"string code", `{"success":true,"code":"200"}`, "", 200, true, false},
		{"business error", `{"success":false,"code":400,"message":"余额不足","msg":"旧提示"}`, "余额不足", 200, false, true},
		{"HTTP business error", `{"success":false,"code":403,"message":"当前请求未获授权"}`, "当前请求未获授权", 403, false, true},
		{"fallback old message", `{"success":false,"code":400,"message":" ","msg":"账号密码错误"}`, "账号密码错误", 400, false, true},
		{"pending error", `{"success":false,"code":400,"pending":true,"message":"余额不足"}`, "余额不足", 400, false, false},
		{"pending success", `{"success":true,"code":200,"data":{"pending":1},"message":"已受理"}`, "已受理", 200, false, false},
		{"uncertain flag", `{"success":false,"code":400,"uncertain":true,"message":"提交失败"}`, "提交失败", 400, false, false},
		{"uncertain wording", `{"success":false,"code":400,"message":"订单尚未确认"}`, "订单尚未确认", 400, false, false},
		{"conflicting success", `{"success":true,"code":400,"message":"余额不足"}`, "余额不足", 400, false, false},
		{"conflicting failure", `{"success":false,"code":200,"message":"余额不足"}`, "余额不足", 200, false, false},
		{"boolean string", `{"success":"false","code":400,"message":"余额不足"}`, "余额不足", 400, false, false},
		{"boolean number", `{"success":1,"code":200}`, "", 200, false, false},
		{"null flag", `{"success":null,"code":400,"message":"余额不足"}`, "余额不足", 400, false, false},
		{"missing flag success", `{"code":200,"message":"提交成功"}`, "提交成功", 200, false, false},
		{"missing flag failure", `{"code":400,"message":"余额不足"}`, "余额不足", 200, false, false},
		{"decimal code", `{"success":false,"code":400.0,"message":"余额不足"}`, "余额不足", 400, false, false},
		{"legacy code with flag", `{"success":false,"code":0,"message":"余额不足"}`, "余额不足", 200, false, false},
		{"server code", `{"success":false,"code":500,"message":"服务不可用"}`, "服务不可用", 200, false, false},
		{"HTTP server error", `{"success":false,"code":400,"message":"余额不足"}`, "", 500, false, false},
		{"success on HTTP error", `{"success":true,"code":200}`, "", 400, false, false},
		{"legacy HTTP error", `{"code":-1,"msg":"余额不足"}`, "余额不足", 400, false, false},
		{"missing message", `{"success":false,"code":400}`, "", 400, false, false},
		{"malformed body", `{"success":false,"code":400`, "", 400, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, _ := pjNewHTTPClient(server.URL+"/api/v1", "account", "secret", server.Client())
			_, err := client.call(context.Background(), "add", nil)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var upstreamErr *pjUpstreamError
			if !errors.As(err, &upstreamErr) || upstreamErr.certain != tc.certain {
				t.Fatalf("error = %#v, want certain=%v", err, tc.certain)
			}
			if tc.message != "" && upstreamErr.message != tc.message {
				t.Fatalf("message = %q, want %q", upstreamErr.message, tc.message)
			}
		})
	}
}

func TestPojieSourceProtocolKeepsCredentialsInBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/base/api.php" || r.URL.RawQuery != "act=add" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.PostForm.Get("uid") != "admin-account" || r.PostForm.Get("key") != "secret+&key" || r.PostForm.Get("pass") != "student&pass" || r.PostForm.Get("use_face") != "1" {
			t.Errorf("unexpected form encoding")
		}
		fmt.Fprint(w, `{"code":0,"id":"supplier-7","amount":"2.5000"}`)
	}))
	defer server.Close()
	client, err := pjNewHTTPClient(server.URL+"/base/api.php", "admin-account", "secret+&key", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"uid": "must-overwrite", "key": "must-overwrite", "pass": "student&pass", "use_face": true}
	result, err := client.call(context.Background(), "add", body)
	if err != nil || result.Get("id").String() != "supplier-7" || result.Get("amount").String() != "2.5000" {
		t.Fatalf("response lost envelope: %s %v", result.Raw, err)
	}
	if body["uid"] != "must-overwrite" {
		t.Fatal("call mutated caller payload")
	}
}

func TestPojieGatewayActionTranslation(t *testing.T) {
	for _, tc := range []struct {
		action string
		body   map[string]any
		want   map[string]string
	}{
		{"add", map[string]any{"station_ref": "local-order", "user": "student"}, map[string]string{"act": "order", "request_id": "local-order"}},
		{"get", map[string]any{"platform": "sportworld"}, map[string]string{"act": "query", "platform": "sportworld"}},
		{"jdtb", map[string]any{"id": "supplier-1"}, map[string]string{"act": "sync", "yid": "supplier-1"}},
		{"jdtb", map[string]any{"station_ref": "local-order"}, map[string]string{"act": "list", "keyword": "local-order", "limit": "50"}},
		{"tk", map[string]any{"id": "supplier-1"}, map[string]string{"act": "refund", "yid": "supplier-1"}},
		{"orderlog", map[string]any{"id": "supplier-1"}, map[string]string{"act": "logs", "yid": "supplier-1"}},
	} {
		t.Run(tc.action+tc.want["act"], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/pojie/upstream.php" || r.URL.RawQuery != "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
					t.Errorf("unexpected gateway URL or content type")
				}
				raw, _ := io.ReadAll(r.Body)
				payload := gjson.ParseBytes(raw)
				for key, want := range tc.want {
					if payload.Get(key).String() != want {
						t.Errorf("%s = %q, want %q", key, payload.Get(key).String(), want)
					}
				}
				if payload.Get("uid").String() != "account" || payload.Get("key").String() != "secret" || payload.Get("station_ref").Exists() || payload.Get("id").Exists() {
					t.Error("gateway body has wrong credentials or legacy fields")
				}
				fmt.Fprint(w, `{"code":1,"yid":"supplier-1"}`)
			}))
			defer server.Close()
			client, err := pjNewHTTPClient(server.URL+"/pojie/upstream.php", "account", "secret", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.call(context.Background(), tc.action, tc.body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPojieStrictResponseAndUncertainty(t *testing.T) {
	for _, tc := range []struct {
		name, body, action string
		pack, ok, certain  bool
	}{
		{"read success", `{"code":1,"data":{}}`, "get", false, true, false},
		{"string success", `{"code":"1"}`, "get", false, true, false},
		{"direct add zero", `{"code":0,"id":"1"}`, "add", false, true, false},
		{"direct refund zero", `{"code":0,"amount":"1"}`, "tk", false, true, false},
		{"direct read zero", `{"code":0,"msg":"账号密码错误"}`, "get", false, false, true},
		{"gateway add zero", `{"code":0,"msg":"余额不足"}`, "add", true, false, true},
		{"pending success", `{"code":1,"pending":true,"msg":"已受理"}`, "add", true, false, false},
		{"nested pending", `{"code":1,"data":{"pending":1}}`, "add", true, false, false},
		{"unknown pending", `{"code":1,"pending":"processing"}`, "add", true, false, false},
		{"uncertain zero", `{"code":0,"_uncertain":true,"msg":"失败"}`, "add", false, false, false},
		{"missing message", `{"code":-1}`, "add", false, false, false},
		{"missing code", `{"msg":"余额不足"}`, "add", false, false, false},
		{"boolean code", `{"code":true,"msg":"错误"}`, "add", false, false, false},
		{"decimal code", `{"code":1.0,"msg":"错误"}`, "add", false, false, false},
		{"malformed code", `{"code":"1foo","msg":"错误"}`, "add", false, false, false},
		{"conflicting success", `{"code":1,"success":false,"msg":"错误"}`, "add", false, false, false},
		{"uncertain wording", `{"code":-1,"msg":"订单尚未确认"}`, "add", false, false, false},
		{"array body", `[1,2,3]`, "add", false, false, false},
		{"trailing json", `{"code":1} {"code":1}`, "add", false, false, false},
		{"HTML response", `<html>failed</html>`, "add", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, tc.body) }))
			defer server.Close()
			base := server.URL
			if tc.pack {
				base += "/pojie/upstream.php"
			}
			client, _ := pjNewHTTPClient(base, "account", "secret", server.Client())
			_, err := client.call(context.Background(), tc.action, nil)
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var upstreamErr *pjUpstreamError
			if !errors.As(err, &upstreamErr) || upstreamErr.certain != tc.certain {
				t.Fatalf("error = %#v, want certain=%v", err, tc.certain)
			}
		})
	}
}

func TestPojieRejectsRedirectsAndOversizedResponses(t *testing.T) {
	var destinationHits atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationHits.Add(1)
		fmt.Fprint(w, `{"code":1}`)
	}))
	defer destination.Close()
	for _, mode := range []string{"redirect", "oversized", "HTTP failure"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "redirect":
					http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
				case "oversized":
					fmt.Fprint(w, `{"code":1,"data":"`+strings.Repeat("a", pjResponseLimit)+`"}`)
				default:
					w.WriteHeader(http.StatusInternalServerError)
					fmt.Fprint(w, `{"code":0,"msg":"余额不足"}`)
				}
			}))
			defer server.Close()
			client, _ := pjNewHTTPClient(server.URL, "account", "secret", server.Client())
			_, err := client.call(context.Background(), "add", nil)
			var upstreamErr *pjUpstreamError
			if !errors.As(err, &upstreamErr) || upstreamErr.certain {
				t.Fatalf("must remain uncertain: %v", err)
			}
		})
	}
	if destinationHits.Load() != 0 {
		t.Fatal("credentials could be forwarded by redirect")
	}
}

func TestPojieCancellationDoesNotRetry(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer server.Close()
	client, _ := pjNewHTTPClient(server.URL, "account", "secret", server.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, err := client.call(ctx, "add", nil)
	var upstreamErr *pjUpstreamError
	if !errors.As(err, &upstreamErr) || upstreamErr.certain || hits.Load() > 1 {
		t.Fatalf("cancellation retried or became certain: %v (hits %d)", err, hits.Load())
	}
}

func TestPojieYzyunRESTAndNormalization(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/yzyun/schools":
			if r.Method != http.MethodGet || r.URL.Query().Get("q") != "学校" {
				t.Error("unexpected schools request")
			}
			fmt.Fprint(w, `{"code":1,"data":[{"id":17,"name":"学校"}]}`)
		case "/api/yzyun/query":
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["school_id"] != float64(17) || payload["password"] != "password" || payload["user"] != "student" {
				t.Errorf("wrong cloud query payload")
			}
			if _, ok := payload["key"]; ok {
				t.Error("documented public lookup should not leak supplier API key")
			}
			fmt.Fprint(w, `{"code":1,"data":{"snapshot":{"student":{"realName":"学生","className":"一班"},"school":{"id":17,"name":"学校"},"face":{"need_photo":true},"progress":{"sumNumber":3,"sumKm":6},"tasks":[{"raId":23,"mileMin":2,"dayStart":"06:00","dayEnd":"22:00"}]}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client, _ := pjNewHTTPClient(server.URL, "account", "secret", server.Client())
	if _, err := client.schools(context.Background(), "学校"); err != nil {
		t.Fatal(err)
	}
	result, err := client.query(context.Background(), map[string]any{"platform": "yzyun", "school_id": "17", "user": "student", "pass": "password"})
	if err != nil || result.Get("data.name").String() != "学生" || result.Get("data.ra_id").String() != "23" || result.Get("data.rule_time").String() != "06:00-22:00" || result.Get("data.face_registered").Int() != 0 || result.Get("data.tasks.#").Int() != 1 {
		t.Fatalf("invalid flattened lookup: %s %v", result.Raw, err)
	}
}

func TestPojieJoyrunNormalizationPreservesPlanAndFence(t *testing.T) {
	data := gjson.Parse(`{"plan_list":[{"plan_code":"p-1","planName":"晨跑","timeFragment":[{"startTime":"06:00","endTime":"08:00"}]}],"fences":[{"fenceCode":"f-1","fenceName":"操场","suggest_origin":{"lat":30.5,"lng":120.4}},"校内"],"faceRegistered":true,"school":"学校"}`)
	out := pjNormalizeJoyrun(data)
	raw, _ := json.Marshal(out)
	result := gjson.ParseBytes(raw)
	if result.Get("plans.0.code").String() != "p-1" || result.Get("plans.0.start_time").String() != "06:00" || result.Get("fences.0.fence_code").String() != "f-1" || result.Get("fences.0.lat").String() != "30.5" || result.Get("fences.1.name").String() != "校内" || result.Get("face_registered").Int() != 1 || result.Get("school").String() != "学校" {
		t.Fatalf("invalid normalized lookup %s", raw)
	}
}

func TestPojieSanitizesSensitiveFailureMessages(t *testing.T) {
	client, _ := pjNewHTTPClient("https://example.com", "private-admin", "sensitive-key", nil)
	for _, message := range []string{"key=sensitive-key", "request failed https://internal.example/api.php", "private-admin failed", "server 10.0.0.1 failed", "SQLSTATE database failure", "bad\nresponse"} {
		raw, _ := json.Marshal(message)
		if got := client.safeMessage(gjson.ParseBytes(raw), "fallback"); got != "fallback" {
			t.Fatalf("unsafe upstream message survived: %q", got)
		}
	}
	if got := client.safeMessage(gjson.Parse(`"<b>账号密码错误</b>"`), "fallback"); got != "账号密码错误" {
		t.Fatalf("useful rejection lost: %q", got)
	}
}

func TestPojieQueryRemovesNestedSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":1,"data":{"name":"学生","pass":"secret","password":"secret","source_cost":"0.2","cost_price":"0.1","cookie":"secret","school":{"id":"17","auth":"secret"},"fences":[{"name":"操场","api_key":"secret","headers":{"Authorization":"secret"}}]}}`)
	}))
	defer server.Close()
	client, _ := pjNewHTTPClient(server.URL, "account", "secret", server.Client())
	result, err := client.query(context.Background(), map[string]any{"platform": "sportworld"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Get("data").Raw, "secret") || result.Get("data.source_cost").Exists() || result.Get("data.cost_price").Exists() {
		t.Fatalf("query exposed private upstream fields: %s", result.Get("data").Raw)
	}
	if result.Get("data.name").String() != "学生" || result.Get("data.school.id").String() != "17" || result.Get("data.fences.0.name").String() != "操场" {
		t.Fatal("public query data was removed")
	}
}

func TestPojieFaceLinkRejectsPrivateDestinations(t *testing.T) {
	for _, link := range []string{"http://8.8.8.8/face", "https://127.0.0.1/face", "https://192.168.1.1/face", "https://100.64.0.1/face", "https://[::1]/face", "https://[::ffff:8.8.8.8]/face", "https://[64:ff9b::0808:0808]/face", "https://example.local/face", "https://user:pass@example.com/face", "javascript:alert(1)"} {
		t.Run(link, func(t *testing.T) {
			if pjValidFaceURL(context.Background(), link) {
				t.Fatal("accepted unsafe face URL")
			}
		})
	}
	for _, pack := range []bool{false, true} {
		t.Run(fmt.Sprintf("pack=%v", pack), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if pack {
					raw, _ := io.ReadAll(r.Body)
					if gjson.GetBytes(raw, "yid").String() != "order-or-phone" || gjson.GetBytes(raw, "act").String() != "faceLink" {
						t.Error("gateway face request did not use yid")
					}
				} else {
					_ = r.ParseForm()
					if r.URL.Path != "/api/my/face/link" || r.PostForm.Get("phone") != "order-or-phone" {
						t.Error("source face request did not use phone")
					}
				}
				fmt.Fprint(w, `{"code":1,"data":{"url":"https://8.8.8.8/face?token=one-time-token"}}`)
			}))
			defer server.Close()
			base := server.URL
			if pack {
				base += "/pojie/upstream.php"
			}
			client, _ := pjNewHTTPClient(base, "account", "secret", server.Client())
			result, err := client.faceLink(context.Background(), "order-or-phone")
			if err != nil || result.Get("data.url").String() != "https://8.8.8.8/face?token=one-time-token" {
				t.Fatalf("valid public face URL rejected: %v", err)
			}
		})
	}
}
