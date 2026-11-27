package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tidwall/gjson"
)

func TestJuziClientAcceptsOfficialAndUnifiedReceiptEnvelopes(t *testing.T) {
	for _, tc := range []struct{ name, raw, path, expected string }{
		{"official", `{"code":1,"schools":["测试大学"]}`, "schools.0", "测试大学"},
		{"PHP info", `{"success":true,"code":200,"message":"获取成功","data":{"service":"ttts","schools":["测试大学"]}}`, "schools.0", "测试大学"},
		{"Go sync", `{"success":true,"code":200,"message":"获取成功","data":{"data":{"id":7,"quantity":5}}}`, "data.id", "7"},
		{"rejected", `{"success":false,"code":400,"message":"价格已变化","data":{"operationState":"not_submitted","requestId":"original","code":1}}`, "code", "-1"},
		{"receipt", `{"success":true,"code":200,"message":"成功","data":{"id":7,"requestId":"original","operationKind":"refund","operationState":"success","receipt":{"orderId":7,"refundedTimes":2}}}`, "receipt.refundedTimes", "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/juzi_sport/api.php" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				_, _ = fmt.Fprint(w, tc.raw)
			}))
			defer server.Close()
			client, err := jzNewHTTPClient(server.URL+"/api/v1/", "uid", "test-key", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.call(context.Background(), "ttts", "info", nil)
			if err != nil || result.Get(tc.path).String() != tc.expected {
				t.Fatalf("result=%s err=%v", result.Raw, err)
			}
		})
	}
}

func TestJuziClientRejectsInconsistentUnifiedEnvelopes(t *testing.T) {
	for _, raw := range []string{`{"success":"true","code":200,"data":{}}`, `{"success":true,"code":400,"data":{}}`, `{"success":false,"code":200,"data":{}}`, `{"success":true,"code":200,"data":[]}`} {
		if _, err := jzNormalizeResponse(gjson.Parse(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestJuziRelayPreservesBusinessMessageWithoutExposingSecrets(t *testing.T) {
	c := &jzClient{key: "private-secret"}
	for _, raw := range []string{`{"code":-1,"message":"学校暂未开放，请明日重试","msg":"旧提示"}`, `{"code":-1,"message":" ","msg":"学校暂未开放，请明日重试"}`} {
		if got := jzFailureMessage(gjson.Parse(raw), c); got != "学校暂未开放，请明日重试" {
			t.Fatalf("lost business message: %s", got)
		}
	}
	for _, raw := range []string{`{"code":-1,"message":"SQLSTATE failed"}`, `{"code":-1,"message":"private-secret"}`} {
		if got := jzFailureMessage(gjson.Parse(raw), c); got != "橘子接口暂未返回有效结果，请稍后核对" {
			t.Fatalf("exposed sensitive diagnostic: %s", got)
		}
	}
}
