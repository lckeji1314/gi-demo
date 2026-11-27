package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func TestPriceScaleMatchesConfiguration(t *testing.T) {
	previous := configCache
	configCache = NewRedisJSONCache[string, string](-1, "xingtu-money-scale-test", time.Minute)
	t.Cleanup(func() { configCache = previous })
	for _, tc := range []struct {
		value string
		scale int
	}{{"", 2}, {"0", 0}, {"2", 2}, {"3", 3}, {"4", 4}, {"6", 6}, {"invalid", 2}, {"7", 2}, {"-1", 2}} {
		t.Run(tc.value, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(tc.value))
			if actual := GetPriceScale(context.Background()); actual != tc.scale {
				t.Fatalf("configured %q: got %d, want %d", tc.value, actual, tc.scale)
			}
		})
	}
}

func TestXingtuConfiguredMoneyPrecision(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	form := xtTestForm()
	form.Count = 3
	body, _ := json.Marshal(form)
	payload, _ := huoyuanEncrypt(string(body))
	for _, tc := range []struct {
		scale                  int32
		unit, amount, refunded string
	}{{0, "2", "6", "4"}, {2, "2.35", "7.05", "4.70"}, {3, "2.346", "7.038", "4.692"}, {4, "2.3457", "7.0371", "4.6914"}, {6, "2.345679", "7.037037", "4.691358"}} {
		unit := decimal.RequireFromString("2.3456789").Round(tc.scale)
		amount, err := xtCalculateFee(unit, 2, 3, decimal.Zero, tc.scale)
		if err != nil || amount.StringFixed(tc.scale) != tc.amount {
			t.Fatalf("scale %d: quote %v, %v", tc.scale, amount, err)
		}
		row := xtOrderRow{Amount: amount, BillingMethod: 2, Payload: payload}
		additional, err := xtEditFee(row, 3, 4, tc.scale)
		if err != nil || additional.StringFixed(tc.scale) != tc.unit {
			t.Fatalf("scale %d: additional charge %v, %v", tc.scale, additional, err)
		}
		refund, err := xtRefundFromReceipt(row, gjson.Parse(`{"count":3,"complete_count":1}`), tc.scale)
		if err != nil || refund.StringFixed(tc.scale) != tc.refunded {
			t.Fatalf("scale %d: refund %v, %v", tc.scale, refund, err)
		}
	}
	// MySQL 扩容后返回六位尾零，实际两位扣款仍按配置两位退款。
	row := xtOrderRow{Amount: decimal.RequireFromString("10.000000"), BillingMethod: 2, Payload: payload}
	refund, err := xtRefundFromReceipt(row, gjson.Parse(`{"count":3,"complete_count":1}`), 2)
	if err != nil || refund.String() != "6.66" {
		t.Fatalf("database scale changed refund rounding: %v, %v", refund, err)
	}
	row.Amount = decimal.RequireFromString("7.037037")
	refund, err = xtRefundFromReceipt(row, gjson.Parse(`{"count":3,"complete_count":1}`), 2)
	if err != nil || refund.String() != "4.691358" {
		t.Fatalf("configuration change lost historical paid precision: %v, %v", refund, err)
	}
}

func TestXingtuSixDecimalDebitMatchesOrderAndLedger(t *testing.T) {
	mock := xtTestDB(t)
	_ = xtTestEncryptedForm(t)
	form := xtTestForm()
	form.Count = 3
	amount := decimal.RequireFromString("7.037037")
	req := xtAddRequest{xtForm: form, RequestID: "money-test-request"}
	p := xtProject{ID: "1", Name: "星途运动", BillingMethod: 2}
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO xl_study_xt_order").WithArgs(int64(2), "source", req.RequestID, xtDigest(form), sqlmock.AnyArg(), "1", p.Name, form.Account, form.School, 2, "7.037037").WillReturnResult(sqlmock.NewResult(9, 1))
	mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("-7.037037", int64(2), "-7.037037").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("12.962963"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(int64(2), "星途下单预扣", sqlmock.AnyArg(), "-7.037037", "12.962963").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if id, err := xtReserveOrder(context.Background(), 2, &xtClient{sourceID: "source"}, req, p, amount); err != nil || id != 9 {
		t.Fatalf("precision lost while committing debit: %d, %v", id, err)
	}
}

func TestXingtuActivationUsesConfiguredPriceAndExactUpstreamQuote(t *testing.T) {
	mock := xtTestDB(t)
	mock.MatchExpectationsInOrder(false)
	previousConfig, previousRate := configCache, UserAddpriceCache
	configCache = NewRedisJSONCache[string, string](-1, "xingtu-activation-precision-test", time.Minute)
	UserAddpriceCache = NewRedisJSONCache[int64, float64](-1, "xingtu-activation-rate-test", time.Minute)
	t.Cleanup(func() { configCache, UserAddpriceCache = previousConfig, previousRate })
	for i := 0; i < 3; i++ {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("6"))
	}
	mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("sports_config_xingtu").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(`{"projects":[{"id":"1","price":"0.123456","activationPrice":"0.123456"}]}`))
	mock.ExpectQuery("SELECT addprice FROM lc_study_user").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"addprice"}).AddRow("1.234"))
	mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation").WithArgs("source", xtDigest(xtIdentity(xtTestForm()))).WillReturnRows(sqlmock.NewRows([]string{"id", "uid", "state", "amount"}))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":{"required":true,"activated":false,"amount":"3.987654","quote_token":"upstream-token"}}`))
	}))
	defer server.Close()
	c := &xtClient{base: server.URL, uid: "7", key: "test-key", sourceID: "source", http: server.Client()}
	result, _, err := xtCheckActivation(context.Background(), c, 2, xtTestForm(), xtProject{ID: "1", IsActivation: 1})
	if err != nil || result.Amount != "0.152345" || result.QuoteToken == "" {
		t.Fatalf("activation price rounded to two places: %+v, %v", result, err)
	}
	if err := c.checkQuote(2, "activation", xtTestForm(), "0.152345:3.987654", result.QuoteToken); err != nil {
		t.Fatal("activation quote lost upstream precision", err)
	}
}

func TestXingtuMoneySchemaExpandsWithoutNarrowingIntegerRange(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT TABLE_NAME AS table_name").WillReturnRows(sqlmock.NewRows([]string{"table_name", "column_name", "numeric_precision", "numeric_scale"}).
		AddRow("xl_study_xt_order", "amount", 20, 2).
		AddRow("xl_study_xt_order", "refund_amount", 12, 2).
		AddRow("xl_study_xt_activation", "amount", 18, 6).
		AddRow("xl_study_xt_edit", "amount", 12, 2))
	for _, query := range []string{
		"ALTER TABLE `xl_study_xt_order` MODIFY COLUMN `amount` DECIMAL(24,6) NOT NULL",
		"ALTER TABLE `xl_study_xt_order` MODIFY COLUMN `refund_amount` DECIMAL(18,6) NOT NULL DEFAULT 0",
		"ALTER TABLE `xl_study_xt_edit` MODIFY COLUMN `amount` DECIMAL(18,6) NOT NULL DEFAULT 0",
	} {
		mock.ExpectExec(regexp.QuoteMeta(query)).WillReturnResult(sqlmock.NewResult(0, 0))
	}
	if err := ensureXingtuMoneyPrecision(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStatisticsIncludesXingtuWithOwnerScope(t *testing.T) {
	previousConfig, previousStats, previousUsers := configCache, statisticsCache, UserCache
	configCache = NewRedisJSONCache[string, string](-1, "xingtu-stats-config-test", time.Minute)
	statisticsCache = NewRedisJSONCache[string, interface{}](-1, "xingtu-statistics-test", time.Minute)
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "xingtu-stats-user-test", time.Minute)
	t.Cleanup(func() { configCache, statisticsCache, UserCache = previousConfig, previousStats, previousUsers })
	for _, role := range []string{"role_admin", "role_agent"} {
		t.Run(role, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.MatchExpectationsInOrder(false)
			mock.ExpectQuery("SELECT name, avatar, roles").WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(role))
			mock.ExpectQuery("SELECT config_value FROM lc_study_config").WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("6"))
			for _, table := range []string{"lc_study_cop_order", "lc_study_killer_order", "lc_study_order", "lc_study_whale_orders", "lc_study_zw_order", "lx_study_thunder_order", "lc_study_yy_order"} {
				mock.ExpectQuery("FROM " + table + " WHERE").WillReturnRows(sqlmock.NewRows([]string{"date", "count", "amount"}))
			}
			query := "SELECT DATE(created_at) as date, COUNT(*) as count, COALESCE(SUM(amount), 0) as amount FROM xl_study_xt_order WHERE created_at >= DATE_SUB(CURDATE(), INTERVAL 6 DAY)"
			if role != "role_admin" {
				query += " AND uid = 2"
			}
			query += " GROUP BY DATE(created_at)"
			mock.ExpectQuery(regexp.QuoteMeta(query) + "$").WillReturnRows(sqlmock.NewRows([]string{"date", "count", "amount"}).AddRow(time.Now().Format("2006-01-02"), 2, "7.037037"))
			r := httptest.NewRequest(http.MethodGet, "/statistics/orders", nil)
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			w := httptest.NewRecorder()
			getStatisticsHandler(w, r)
			if w.Code != http.StatusOK {
				t.Fatal(w.Body.String())
			}
			var found bool
			for _, item := range gjson.Get(w.Body.String(), "data").Array() {
				if item.Get("tableName").String() == "xl_study_xt_order" {
					found = true
					if item.Get("label").String() != "星途运动" || len(item.Get("data").Array()) != 7 || item.Get("data.6.count").Int() != 2 || item.Get("data.6.amount").String() != "7.037037" || item.Get("data.0.amount").String() != "0.000000" {
						t.Fatalf("xingtu statistics or precision missing: %s", item.Raw)
					}
				}
			}
			if !found {
				t.Fatal("星途统计未返回")
			}
		})
	}
}
