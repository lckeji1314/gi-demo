package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

func pjTestConfigCaches(t *testing.T) {
	t.Helper()
	previousConfig, previousRate, previousSource := configCache, UserAddpriceCache, HuoyuanCache
	configCache = NewRedisJSONCache[string, string](-1, "pojie-test-config", time.Minute)
	UserAddpriceCache = NewRedisJSONCache[int64, float64](-1, "pojie-test-rate", time.Minute)
	HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](-1, "pojie-test-supplier", time.Minute)
	t.Cleanup(func() { configCache, UserAddpriceCache, HuoyuanCache = previousConfig, previousRate, previousSource })
}

func TestPojieConfigOnlyStoresProjects(t *testing.T) {
	raw, err := pjPrepareConfig([]byte(`{"baseUrl":"https://example.com/pojie/upstream.php","uid":"supplier-account","key":"supplier-secret","projects":[{"id":"sportworld","name":"untrusted","price":"1.25","announcement":"项目公告","enabled":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var stored pjConfig
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"baseUrl", "uid", "key", "hasKey"} {
		if gjson.GetBytes(raw, field).Exists() {
			t.Fatalf("obsolete connection field persisted: %s", field)
		}
	}
	if len(stored.Projects) != 1 || stored.Projects[0].Name != "运动世界" || stored.Projects[0].Price != "1.25" || stored.Projects[0].Announcement != "项目公告" || !stored.Projects[0].Enabled {
		t.Fatal("project settings changed while removing connection fields")
	}
	// Saving prices no longer needs to read or decrypt old connection settings.
	_ = xtTestDB(t)
	if _, err := pjPrepareConfig([]byte(`{"projects":[]}`)); err != nil {
		t.Fatal(err)
	}
}

func TestPojieSportsConfigStripsLegacyConnectionFields(t *testing.T) {
	raw := []byte(`{"baseUrl":"https://legacy.example/pojie/upstream.php","uid":"supplier-account","key":"encrypted-old-secret","hasKey":true,"projects":[{"id":"sportworld","price":"1.25","announcement":"项目公告","enabled":true}]}`)
	shared := SportsConfigResponse{"pojie": raw, "xingtu": []byte(`{"projects":[]}`)}
	before := string(shared["pojie"])
	for i := 0; i < 2; i++ {
		result := pjRedactSportsConfig(shared)
		data := gjson.ParseBytes(result["pojie"])
		for _, field := range []string{"baseUrl", "uid", "key", "hasKey"} {
			if data.Get(field).Exists() {
				t.Fatalf("obsolete connection field exposed: %s", field)
			}
		}
		if strings.Contains(data.Raw, "encrypted-old-secret") || strings.Contains(data.Raw, "supplier-account") {
			t.Fatal("configuration response exposed legacy credentials")
		}
		if data.Get("projects.0.announcement").String() != "项目公告" || string(shared["pojie"]) != before || string(result["xingtu"]) != string(shared["xingtu"]) {
			t.Fatal("redaction modified shared cached configuration or announcements")
		}
	}
	if _, ok := pjRedactSportsConfig(SportsConfigResponse{"pojie": []byte(`invalid-json`)})["pojie"]; ok {
		t.Fatal("invalid legacy configuration was exposed")
	}
}

func TestPojieLoadConfigRetainsLegacyProjectSettings(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	raw := `{"baseUrl":"legacy-invalid-address","uid":"old-account","key":"old-key","projects":[{"id":"sportworld","price":"2.5","announcement":"原项目公告","enabled":true}]}`
	mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_pojie").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(raw))
	config, err := pjLoadConfig()
	if err != nil || len(config.Projects) != 1 || config.Projects[0].Price != "2.5" || config.Projects[0].Announcement != "原项目公告" {
		t.Fatalf("legacy project settings failed to load: %v", err)
	}
}

func TestPojieConfigRejectsInvalidProjectsAndPrices(t *testing.T) {
	for _, fragment := range []string{
		`"projects":[{"id":"unknown","price":"1"}]`,
		`"projects":[{"id":"sportworld","price":"1"},{"id":"sportworld","price":"2"}]`,
		`"projects":[{"id":"sportworld","price":"-1"}]`,
		`"projects":[{"id":"sportworld","price":"1.0000001"}]`,
		`"projects":[{"id":"sportworld","price":"1e2"}]`,
		`"projects":[{"id":"sportworld","price":"NaN"}]`,
		`"projects":[{"id":"sportworld","price":"999999999"}]`,
		`"projects":[{"id":"sportworld","price":"1","announcement":"` + strings.Repeat("字", 2001) + `"}]`,
	} {
		t.Run(fragment[:min(len(fragment), 80)], func(t *testing.T) {
			if _, err := pjPrepareConfig([]byte(`{"uid":"account","key":"secret",` + fragment + `}`)); err == nil {
				t.Fatalf("invalid configuration was accepted: %s", fragment)
			}
		})
	}
}

func TestPojieUnitPriceUsesCurrentUserRate(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	config := `{"projects":[{"id":"sportworld","price":"1.25","enabled":true}]}`
	for _, tc := range []struct {
		uid   int64
		rate  string
		price string
	}{{2, "0.2", "0.25"}, {3, "1.5", "1.875"}} {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_pojie").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(config))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(tc.uid).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow(tc.rate))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("4"))
		price, err := pjUnitPrice(context.Background(), tc.uid, "sportworld")
		if err != nil || price.String() != tc.price {
			t.Fatalf("uid %d: price %s, error %v", tc.uid, price, err)
		}
	}
}

func TestPojieProjectCatalogPublishesPriceAndOwnAnnouncement(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	config := `{"baseUrl":"https://private.example/pojie/upstream.php","uid":"private-account","key":"private-ciphertext","projects":[{"id":"sportworld","price":"1.25","announcement":"运动世界公告","enabled":true},{"id":"xiaobu","price":"2","announcement":"小步点公告","enabled":false}]}`
	for i := 0; i < 8; i++ {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_pojie").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(config))
	}
	mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("2.5"))
	for i := 0; i < 2; i++ {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("3"))
	}
	r := httptest.NewRequest(http.MethodGet, "/campus-sports/pojie/projects", nil)
	r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
	w := httptest.NewRecorder()
	pjProjectsHandler(w, r)
	result := gjson.Parse(w.Body.String())
	if w.Code != http.StatusOK || result.Get("data.#").Int() != 7 || result.Get("data.0.price").String() != "3.125" || !result.Get("data.0.enabled").Bool() || result.Get("data.1.enabled").Bool() {
		t.Fatalf("invalid project pricing: %s", w.Body.String())
	}
	if result.Get("data.0.announcement").String() != "运动世界公告" || result.Get("data.1.announcement").String() != "小步点公告" || result.Get("data.2.announcement").String() != "" {
		t.Fatal("project announcements leaked into another project")
	}
	if strings.Contains(w.Body.String(), "private-") || !result.Get("data.2.needs_face").Bool() || !result.Get("data.5.needs_face").Bool() {
		t.Fatal("catalog exposed connection settings or lost face capabilities")
	}
}
