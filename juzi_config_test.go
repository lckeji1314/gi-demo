package main

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
)

func TestJuziConfigOnlyPersistsProjectSettings(t *testing.T) {
	value, err := jzPrepareConfig([]byte(`{"url":"https://example.com","key":"secret","projects":[{"id":"tsn","name":"wrong","price":"0.123456","enabled":true,"announcement":"公告"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(value), "secret") || strings.Contains(string(value), "example.com") {
		t.Fatalf("credentials persisted: %s", value)
	}
	var cfg jzConfig
	if err := json.Unmarshal(value, &cfg); err != nil || cfg.Projects[0].Name != "隐藏体适能" {
		t.Fatalf("project identity not normalized: %s", value)
	}
}

func TestJuziConfigRejectsInvalidProjectsAndPrices(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`  null  `,
		`{"projects":[{"id":"unknown"}]}`,
		`{"projects":[{"id":"ttts"},{"id":"ttts"}]}`,
		`{"projects":[{"id":"ttts","price":"-1"}]}`,
		`{"projects":[{"id":"ttts","price":"1e2"}]}`,
		`{"projects":[{"id":"ttts","price":"0.1234567"}]}`,
		`{"projects":[{"id":"ttts","price":"100000000"}]}`,
	} {
		if _, err := jzPrepareConfig([]byte(raw)); err == nil {
			t.Errorf("accepted invalid config: %s", raw)
		}
	}
}

func TestJuziSportsConfigRedactsStoredCredentials(t *testing.T) {
	shared := SportsConfigResponse{"juzi": []byte(`{"uid":"1","key":"secret","projects":[]}`)}
	result := jzRedactSportsConfig(shared)
	if strings.Contains(string(result["juzi"]), "secret") {
		t.Fatal("stored credentials exposed")
	}
	if !strings.Contains(string(shared["juzi"]), "secret") {
		t.Fatal("redaction changed the shared configuration")
	}
	if !isSupportedSportsConfigCode("juzi") {
		t.Fatal("juzi config is not registered")
	}
}

func TestJuziUnitPriceUsesUserRateAndConfiguredScale(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	for _, tc := range []struct {
		service, rate, price string
	}{{"ttts", "0.2", "0.25"}, {"tsn", "1.5", "1.875"}} {
		config := `{"projects":[{"id":"` + tc.service + `","price":"1.25","enabled":true}]}`
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(config))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1")).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow(tc.rate))
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("4"))
		price, err := jzUnitPrice(context.Background(), 2, tc.service)
		if err != nil || price.String() != tc.price {
			t.Fatalf("service %s: got %s, %v", tc.service, price, err)
		}
	}
}

func TestJuziDisabledProjectNeverProducesCharge(t *testing.T) {
	pjTestConfigCaches(t)
	mock := xtTestDB(t)
	for _, value := range []string{
		`{"projects":[]}`,
		`{"projects":[{"id":"ttts","price":"0","enabled":true}]}`,
		`{"projects":[{"id":"ttts","price":"1","enabled":false}]}`,
	} {
		mock.ExpectQuery(regexp.QuoteMeta("SELECT config_value FROM lc_study_config WHERE config_key = ?")).WithArgs("sports_config_juzi").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(value))
		if price, err := jzUnitPrice(context.Background(), 2, "ttts"); err == nil || !price.IsZero() {
			t.Fatalf("unavailable project produced a charge: %s, %v", price, err)
		}
	}
}
