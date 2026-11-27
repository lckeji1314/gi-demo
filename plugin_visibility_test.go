package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPluginListDisclosesDownloadOnlyWhenEligible(t *testing.T) {
	for _, tc := range []struct {
		name    string
		roles   string
		balance string
		allowed bool
	}{
		{name: "administrator without balance", roles: "role_admin", balance: "0", allowed: true},
		{name: "administrator in multiple roles", roles: `["role_user","role_admin"]`, balance: "0", allowed: true},
		{name: "ordinary user above threshold", roles: "role_user", balance: "100.000001", allowed: true},
		{name: "ordinary user at threshold", roles: "role_user", balance: "100"},
		{name: "ordinary user below threshold", roles: "role_user", balance: "99.999999"},
		{name: "similar administrator role", roles: "role_admin_readonly", balance: "0"},
		{name: "invalid balance", roles: "role_user", balance: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectQuery("SELECT roles, COALESCE\\(money, '0'\\) AS money FROM lc_study_user").
				WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles", "money"}).AddRow(tc.roles, tc.balance))
			const fileName = "1792382400000000000_123456789abcdef0123456789abcdef0.zip"
			mock.ExpectQuery("SELECT id, name, COALESCE\\(description, ''\\) AS description, update_time,").
				WillReturnRows(sqlmock.NewRows([]string{
					"id", "name", "description", "update_time", "original_name", "file_name", "file_size", "updated_at",
				}).AddRow(7, "Example", "Plugin description", "2026-10-20 12:00:00", "example.zip", fileName, 128, "2026-10-20 12:00:00"))
			r := httptest.NewRequest(http.MethodGet, "/api/extras/plugins/list", nil)
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			w := httptest.NewRecorder()
			getAvailablePluginListHandler(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("list failed: status=%d body=%s", w.Code, w.Body.String())
			}
			var response struct {
				Data struct {
					Records         []map[string]interface{} `json:"records"`
					CanDownload     bool                     `json:"canDownload"`
					DownloadMessage string                   `json:"downloadMessage"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Data.CanDownload != tc.allowed || len(response.Data.Records) != 1 {
				t.Fatalf("wrong list eligibility: %s", w.Body.String())
			}
			record := response.Data.Records[0]
			if record["name"] != "Example" || record["description"] != "Plugin description" {
				t.Fatalf("plugin introduction missing: %v", record)
			}
			for _, field := range []string{"originalName", "fileName", "fileSize", "downloadUrl"} {
				if _, exists := record[field]; exists != tc.allowed {
					t.Fatalf("download field %s exposure does not match eligibility: %v", field, record)
				}
			}
			if tc.allowed && record["downloadUrl"] != "/api/extras/plugins/download/"+fileName {
				t.Fatalf("download must use random filename: %v", record)
			}
			if !tc.allowed && response.Data.DownloadMessage == "" {
				t.Fatal("denied downloads need a user-facing reason")
			}
			if w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("personalized list may be cached: %v", w.Header())
			}
		})
	}
}

func TestPluginListDoesNotDiscloseFilesWhenUserLookupFails(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT roles, COALESCE\\(money, '0'\\) AS money FROM lc_study_user").
		WithArgs(int64(2)).WillReturnError(errors.New("user lookup unavailable"))
	r := httptest.NewRequest(http.MethodGet, "/api/extras/plugins/list", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	getAvailablePluginListHandler(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("failed eligibility lookup returned data: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestAdminPluginListReturnsPublicDownloadLink(t *testing.T) {
	mock := xtTestDB(t)
	const fileName = "1792382400000000000_123456789abcdef0123456789abcdef0.zip"
	mock.ExpectQuery("SELECT id, name, COALESCE\\(description, ''\\) AS description, update_time,").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "description", "update_time", "original_name", "file_name", "file_path", "file_size", "created_at", "updated_at",
		}).AddRow(7, "Example", "Description", "2026-10-20 12:00:00", "example.zip", fileName, "/uploads/plugins/"+fileName, 128, "2026-10-20 12:00:00", "2026-10-20 12:00:00"))
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM lc_study_plugins").
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(1))
	w := httptest.NewRecorder()
	getPluginListHandler(w, httptest.NewRequest(http.MethodGet, "/api/system/plugin/getList", nil))
	var response struct {
		Data struct {
			Records []map[string]interface{} `json:"records"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || len(response.Data.Records) != 1 || response.Data.Records[0]["downloadUrl"] != "/api/system/plugin/download/"+fileName {
		t.Fatalf("administrator download link missing: status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin list may be shared in cache: %v", w.Header())
	}
}
