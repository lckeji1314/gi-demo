package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetClientIPBestEffortCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name    string
		visitor string
		present bool
	}{
		{name: "IPv4", visitor: "192.0.2.10", present: true},
		{name: "IPv6", visitor: "2001:db8::10", present: true},
		{name: "missing header"},
		{name: "empty header", present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "203.0.113.30:1234"
			r.Header.Set("X-Real-IP", "198.51.100.20")
			r.Header.Set("X-Forwarded-For", "198.51.100.20")
			if tc.present {
				r.Header.Set("X-Visitor-IP", tc.visitor)
			}
			if got := getClientIPBestEffort(r); got != tc.visitor {
				t.Fatalf("legacy IP accessor returned %q, want %q", got, tc.visitor)
			}
		})
	}
}
