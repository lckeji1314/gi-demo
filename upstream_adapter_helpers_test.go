package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendUpstreamAwareErrorPreservesBusinessMessage(t *testing.T) {
	const want = "该账号有待核验、退款中或其他用户的订单，请先核对"
	response := httptest.NewRecorder()

	sendUpstreamAwareError(response, "操作失败：", errors.New(want), http.StatusBadRequest)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
	var body struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Code    int    `json:"code"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Success {
		t.Fatal("success = true, want false")
	}
	if body.Message != want {
		t.Fatalf("message = %q, want %q", body.Message, want)
	}
	if body.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want %d", body.Code, http.StatusBadRequest)
	}
}
