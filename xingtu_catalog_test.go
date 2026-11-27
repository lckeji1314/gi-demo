package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/tidwall/gjson"
)

func TestXingtuProjectsPreviewUsesLocalActivationPrice(t *testing.T) {
	for _, tc := range []struct {
		name, activationPrice, expected string
		required, configured            bool
	}{
		{"priced", "0.654321", "0.807432", true, true},
		{"unconfigured", "", "", true, false},
		{"not-required", "", "0.000000", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			previousConfig, previousRate := configCache, UserAddpriceCache
			configCache = NewRedisJSONCache[string, string](-1, "xingtu-preview-test", time.Minute)
			UserAddpriceCache = NewRedisJSONCache[int64, float64](-1, "xingtu-preview-rate-test", time.Minute)
			t.Cleanup(func() { configCache, UserAddpriceCache = previousConfig, previousRate })
			activationFlag := "0"
			if tc.required {
				activationFlag = "1"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("act") != "projects" {
					t.Errorf("catalog preview unexpectedly called %s", r.URL.Query().Get("act"))
				}
				_, _ = w.Write([]byte(`{"code":200,"data":[{"id":"1","name":"示例项目","billing_method":1,"price":"99.00","is_activation":` + activationFlag + `,"activation_fee":"88.00","activation_fee_configured":true}]}`))
			}))
			defer server.Close()
			xtReplyTestSource(t, mock, server)
			configReads, rateReads, scaleReads := 2, 1, 3
			if tc.required {
				configReads++
				if tc.configured {
					rateReads++
					scaleReads++
				} else {
					scaleReads--
				}
			}
			for i := 0; i < configReads; i++ {
				mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("sports_config_xingtu").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"1","price":"0.123456","activationPrice":"` + tc.activationPrice + `","announcement":"项目公告"}]}`))
			}
			for i := 0; i < rateReads; i++ {
				mock.ExpectQuery("SELECT addprice FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1.234"))
			}
			for i := 0; i < scaleReads; i++ {
				mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("6"))
			}
			r := httptest.NewRequest(http.MethodGet, "/xingtu/projects", nil)
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			w := httptest.NewRecorder()
			xtProjectsHandler(w, r)
			project := gjson.Get(w.Body.String(), "data.0")
			if w.Code != http.StatusOK || project.Get("price").String() != "0.152345" || project.Get("announcement").String() != "项目公告" {
				t.Fatalf("unexpected project: %s", w.Body.String())
			}
			fee, configured := project.Get("activation_fee"), project.Get("activation_fee_configured")
			if !configured.Exists() || configured.Bool() != tc.configured || fee.String() != tc.expected {
				t.Fatalf("preview must use current user's local price, not source price: %s", w.Body.String())
			}
			if !tc.configured && fee.Type != gjson.Null {
				t.Fatal("missing activation price must be null")
			}
		})
	}
}

func TestXingtuVerifyReturnsSafePersonalTracks(t *testing.T) {
	mock := xtTestDB(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Query().Get("act") != "fetch_account" || r.PostForm.Get("account") != "student" || r.PostForm.Get("password") != "test-password" {
			t.Error("account verification did not use submitted identity")
		}
		_, _ = w.Write([]byte(`{"code":200,"data":{"school":" 示例大学 ","password":"secret","records":[{"id":123,"time":"2026-10-21 07:30","distance":2.5,"duration":15,"password":"secret"},{"track_id":"abc","track_name":"操场","distance":"3.00"},{"template_id":"template-1","template_name":"校园模板"},{"id":123,"name":"duplicate"},{"name":"missing-id"},null]}}`))
	}))
	defer server.Close()
	xtReplyTestSource(t, mock, server)
	r := httptest.NewRequest(http.MethodPost, "/xingtu/account/verify", strings.NewReader(`{"project_id":"1","account":"student","password":"test-password"}`))
	w := httptest.NewRecorder()
	xtVerifyHandler(w, r)
	data := gjson.Get(w.Body.String(), "data")
	if w.Code != http.StatusOK || data.Get("school").String() != "示例大学" || len(data.Get("records").Array()) != 3 {
		t.Fatalf("personal tracks missing: %s", w.Body.String())
	}
	if data.Get("records.0.id").String() != "123" || data.Get("records.0.distance").String() != "2.5" || !strings.Contains(data.Get("records.0.name").String(), "2.5km") || !strings.Contains(data.Get("records.0.name").String(), "2026-10-21") || data.Get("records.1.name").String() != "操场" || data.Get("records.2.name").String() != "校园模板" {
		t.Fatalf("personal track labels or identifiers were lost: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "password") {
		t.Fatal("raw account details leaked into track response")
	}
}
