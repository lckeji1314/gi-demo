package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetClientIPUsesOnlyVisitorHeader(t *testing.T) {
	for _, tc := range []struct {
		name, header, value, want string
	}{
		{name: "IPv4", header: "X-Visitor-IP", value: "192.0.2.10", want: "192.0.2.10"},
		{name: "IPv6", header: "X-Visitor-IP", value: "2001:db8::10", want: "2001:db8::10"},
		{name: "case insensitive name", header: "x-visitor-ip", value: "192.0.2.10", want: "192.0.2.10"},
		{name: "missing header"},
		{name: "empty header", header: "X-Visitor-IP"},
		{name: "value is not trimmed", header: "X-Visitor-IP", value: " 192.0.2.10 ", want: " 192.0.2.10 "},
		{name: "value is not parsed as proxy chain", header: "X-Visitor-IP", value: "192.0.2.10, 198.51.100.20", want: "192.0.2.10, 198.51.100.20"},
		{name: "invalid value does not trigger fallback", header: "X-Visitor-IP", value: "invalid", want: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "203.0.113.30:1234"
			for _, name := range []string{"X-Real-IP", "X-Forwarded-For", "CF-Connecting-IP", "True-Client-IP", "Client-IP"} {
				r.Header.Set(name, "198.51.100.20")
			}
			r.Header.Set("Forwarded", "for=198.51.100.20")
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			if got := getClientIP(r); got != tc.want {
				t.Fatalf("getClientIP() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGetClientIPIgnoresTrustedProxyCount(t *testing.T) {
	for _, proxyCount := range []string{"0", "1", "10", "invalid"} {
		t.Run(proxyCount, func(t *testing.T) {
			t.Setenv("TRUSTED_PROXY_COUNT", proxyCount)
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "203.0.113.30:1234"
			r.Header.Set("X-Forwarded-For", "192.0.2.40, 198.51.100.20")
			r.Header.Set("X-Visitor-IP", "192.0.2.10")
			if got := getClientIP(r); got != "192.0.2.10" {
				t.Fatalf("getClientIP() = %q, want visitor header", got)
			}
			r.Header.Del("X-Visitor-IP")
			if got := getClientIP(r); got != "" {
				t.Fatalf("missing visitor header returned %q", got)
			}
		})
	}
}

func TestDockAuthRejectsMissingVisitorIPWithEmptyWhitelistEntry(t *testing.T) {
	for _, headerPresent := range []bool{false, true} {
		name := "missing header"
		if headerPresent {
			name = "empty header"
		}
		t.Run(name, func(t *testing.T) {
			xtPHPAuthFixture(t, "test-key", "192.0.2.10,")
			called := false
			handler := apiKeyAuthMiddlewareWithError(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				called = true
			}), func(w http.ResponseWriter, message string, status int) {
				http.Error(w, message, status)
			})
			r := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader("uid=Abc_123&key=test-key"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("X-Real-IP", "192.0.2.10")
			r.Header.Set("X-Forwarded-For", "192.0.2.10")
			r.RemoteAddr = "192.0.2.10:1234"
			if headerPresent {
				r.Header.Set("X-Visitor-IP", "")
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if called || w.Code != http.StatusForbidden {
				t.Fatalf("missing visitor IP passed whitelist: called=%v status=%d body=%s", called, w.Code, w.Body.String())
			}
		})
	}
}
