package main

import (
	"net/http"
	"time"
)

// Receipt lookup, quote and mutation may span several upstream requests.
// Keep the deadline scoped to Juzi instead of changing the server default.
func jzRequestDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(155 * time.Second))
		next.ServeHTTP(w, r)
	})
}
