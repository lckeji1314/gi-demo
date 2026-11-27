package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

func killerPendingRefundHarness(t *testing.T, fields map[string]interface{}) (sqlmock.Sqlmock, *killerAPIClient, KillerStatusSyncRow) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := db
	oldQueue := logQueue
	// Use a closed cache client so these SQL/HTTP fixtures never dial Redis.
	cacheClient := redis.NewClient(&redis.Options{Addr: "unused"})
	cacheClient.Close()
	redisClientsMu.Lock()
	oldCacheClient := redisClients[RedisDBConfigTpl]
	redisClients[RedisDBConfigTpl] = cacheClient
	redisClientsMu.Unlock()
	logQueue = make(chan LogEntry, 10)
	db = &loggedDB{DB: sqlx.NewDb(sqlDB, "sqlmock")}
	t.Cleanup(func() {
		db = oldDB
		logQueue = oldQueue
		redisClientsMu.Lock()
		redisClients[RedisDBConfigTpl] = oldCacheClient
		redisClientsMu.Unlock()
		sqlDB.Close()
	})
	order := map[string]interface{}{"id": 99, "user": "student", "run_type": 1, "status": 4, "fees": "10.00", "run_week": []int{1, 3, 5}}
	for key, value := range fields {
		order[key] = value
	}
	body, _ := json.Marshal(map[string]interface{}{"code": 200, "data": []interface{}{order}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.URL.Query().Get("act") != "orders" || r.Form.Get("keywords") != "99" {
			t.Error("wrong upstream order queried")
		}
		w.Write(body)
	}))
	t.Cleanup(server.Close)
	client := &killerAPIClient{baseURL: server.URL, uid: "1", key: "test", httpClient: server.Client()}
	mock.ExpectExec(`UPDATE lc_study_killer_order SET is_run`).WillReturnResult(sqlmock.NewResult(0, 1))
	return mock, client, KillerStatusSyncRow{ID: 12, UID: 7, User: "student", Fees: "10.00", RunType: 1, Yid: "S2:99"}
}

func expectKillerRefundConfig(mock sqlmock.Sqlmock, config string, needsConfig bool) {
	if needsConfig {
		mock.ExpectQuery(`SELECT config_value FROM lc_study_config WHERE config_key = \?`).WithArgs("sports_config_killer_sports").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow(config))
	}
	mock.ExpectQuery(`SELECT config_value FROM lc_study_config WHERE config_key = \?`).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("2"))
}

func expectKillerRefundLock(mock sqlmock.Sqlmock, status int, fees string, rate interface{}, remoteID string) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM lc_study_killer_order WHERE id = \? FOR UPDATE`).WithArgs(int64(12)).WillReturnRows(
		sqlmock.NewRows([]string{"uid", "user", "run_type", "yid", "fees", "status", "addprice"}).AddRow(7, "student", 1, remoteID, fees, status, rate))
}

func TestKillerPendingRefundUsesNetConsumption(t *testing.T) {
	for _, tc := range []struct {
		name, actual, refund, prepaid, delta, paid, credit string
		noActual, noConfig, insufficient                   bool
		rate                                               interface{}
		config                                             string
	}{
		{name: "partial refund", actual: "8", refund: "3", prepaid: "10", delta: "5", paid: "10", credit: "5"},
		{name: "full refund", actual: "8", refund: "8", prepaid: "10", delta: "10", paid: "10", credit: "10", noConfig: true},
		{name: "unrecorded full refund", noActual: true, refund: "10", prepaid: "10", delta: "10", paid: "10", credit: "10", noConfig: true},
		{name: "explicit zero consumption", actual: "0", refund: "0", prepaid: "10", delta: "10", paid: "10", credit: "10", noConfig: true},
		{name: "zero upstream refund", actual: "8", refund: "0", prepaid: "10", delta: "2", paid: "10", credit: "2"},
		{name: "no wallet change", actual: "10", refund: "0", prepaid: "10", delta: "0", paid: "10", credit: "0"},
		{name: "round before comparing", actual: "9.996", refund: "0", prepaid: "10", delta: "0", paid: "10", credit: "0"},
		{name: "supplement", actual: "15", refund: "2", prepaid: "10", delta: "-3", paid: "13", credit: "0"},
		{name: "insufficient balance", actual: "15", refund: "2", prepaid: "10", delta: "-3", paid: "13", credit: "0", insufficient: true},
		{name: "locked fees", actual: "8", refund: "3", prepaid: "12", delta: "7", paid: "12", credit: "7"},
		{name: "locked rate and multiplier", actual: "8", refund: "3", prepaid: "10", delta: "2.5", paid: "10", credit: "2.5", rate: "2", config: `{"priceMultiplier":3,"highestLevel":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]interface{}{"refund_money": tc.refund}
			if !tc.noActual {
				fields["real_fees"] = tc.actual
			}
			mock, client, row := killerPendingRefundHarness(t, fields)
			config := tc.config
			if config == "" {
				config = `{"priceMultiplier":1}`
			}
			expectKillerRefundConfig(mock, config, !tc.noConfig)
			expectKillerRefundLock(mock, 1, tc.prepaid, tc.rate, "S2:99")
			delta := decimal.RequireFromString(tc.delta)
			if !delta.IsZero() {
				amount := delta.Abs().StringFixed(2)
				if delta.IsPositive() {
					mock.ExpectExec(`UPDATE lc_study_user SET money = money \+ \? WHERE uid = \?`).WithArgs(amount, int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
				} else {
					affected := int64(1)
					if tc.insufficient {
						affected = 0
					}
					mock.ExpectExec(`UPDATE lc_study_user SET money = money - \? WHERE uid = \? AND money >= \?`).WithArgs(amount, int64(7), amount).WillReturnResult(sqlmock.NewResult(0, affected))
				}
				mock.ExpectQuery(`SELECT money FROM lc_study_user`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("105.00"))
			}
			status := 4
			remark := ""
			if tc.insufficient {
				status = 3
				remark = "上游已退款，余额不足以补扣，还需要扣除3.00元；净应收13.00元，预扣10元"
			}
			mock.ExpectExec(`UPDATE lc_study_killer_order SET status = \?, real_fees = \?, refund_money = \?, is_run = 0, remote_status = '已退单', remarks = \? WHERE id = \? AND status = 1`).
				WithArgs(status, decimal.RequireFromString(tc.paid).StringFixed(2), decimal.RequireFromString(tc.credit).StringFixed(2), remark, int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			processKillerStatusSyncOrder(context.Background(), row, client)
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if delta.IsZero() {
				if len(logQueue) != 0 {
					t.Fatal("zero wallet change generated a funds log")
				}
			} else {
				select {
				case entry := <-logQueue:
					want := delta
					if tc.insufficient {
						want = decimal.Zero
					}
					if !entry.ConsumeAmount.Equal(want) {
						t.Fatalf("wrong funds log delta: got %s, want %s", entry.ConsumeAmount, want)
					}
				default:
					t.Fatal("missing committed funds log")
				}
			}
		})
	}
}

func TestKillerPendingRefundWaitsForConfirmedAmounts(t *testing.T) {
	for name, fields := range map[string]map[string]interface{}{
		"missing refund":                     {"real_fees": "8"},
		"null refund":                        {"real_fees": "8", "refund_money": nil},
		"missing actual with partial refund": {"refund_money": "3"},
		"missing actual with zero refund":    {"refund_money": "0"},
		"refund exceeds actual":              {"real_fees": "8", "refund_money": "9"},
	} {
		t.Run(name, func(t *testing.T) {
			mock, client, row := killerPendingRefundHarness(t, fields)
			processKillerStatusSyncOrder(context.Background(), row, client)
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if len(logQueue) != 0 {
				t.Fatal("unconfirmed refund generated a funds log")
			}
		})
	}
}

func TestKillerPendingRefundDoesNotCreditChangedOrders(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		remoteID string
	}{
		{"already refunded", 4, "S2:99"},
		{"already settled", 2, "S2:99"},
		{"refund in progress", 5, "S2:99"},
		{"changed upstream order", 1, "S2:100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock, client, row := killerPendingRefundHarness(t, map[string]interface{}{"real_fees": "8", "refund_money": "3"})
			expectKillerRefundConfig(mock, `{"priceMultiplier":1}`, true)
			expectKillerRefundLock(mock, tc.status, "10", nil, tc.remoteID)
			mock.ExpectRollback()
			processKillerStatusSyncOrder(context.Background(), row, client)
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if len(logQueue) != 0 {
				t.Fatal("changed order generated a funds log")
			}
		})
	}
}

func TestKillerPendingRefundRollbackDoesNotLogCredit(t *testing.T) {
	for _, commitFailure := range []bool{false, true} {
		t.Run(fmt.Sprint(commitFailure), func(t *testing.T) {
			mock, client, row := killerPendingRefundHarness(t, map[string]interface{}{"real_fees": "8", "refund_money": "3"})
			expectKillerRefundConfig(mock, `{"priceMultiplier":1}`, true)
			expectKillerRefundLock(mock, 1, "10", nil, "S2:99")
			mock.ExpectExec(`UPDATE lc_study_user SET money = money \+ \? WHERE uid = \?`).WithArgs("5.00", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`SELECT money FROM lc_study_user`).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("105.00"))
			update := mock.ExpectExec(`UPDATE lc_study_killer_order SET status = \?`)
			if commitFailure {
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit().WillReturnError(errors.New("commit failed"))
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectRollback()
			}
			processKillerStatusSyncOrder(context.Background(), row, client)
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if len(logQueue) != 0 {
				t.Fatal("uncommitted refund generated a funds log")
			}
		})
	}
}

func TestKillerPendingRefundPreservesHistoricalPrecision(t *testing.T) {
	mock, client, row := killerPendingRefundHarness(t, map[string]interface{}{"real_fees": "8", "refund_money": "8"})
	mock.ExpectQuery(`SELECT config_value FROM lc_study_config WHERE config_key = \?`).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}).AddRow("0"))
	expectKillerRefundLock(mock, 1, "100.49", nil, "S2:99")
	mock.ExpectExec(`UPDATE lc_study_user SET money = money \+ \? WHERE uid = \?`).WithArgs("100.49", int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT money FROM lc_study_user`).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("200.49"))
	mock.ExpectExec(`UPDATE lc_study_killer_order SET status = \?`).WithArgs(4, "100.49", "100.49", "", int64(12)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	processKillerStatusSyncOrder(context.Background(), row, client)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	select {
	case entry := <-logQueue:
		if entry.ConsumeAmount.String() != "100.49" {
			t.Fatalf("historical fraction lost: %s", entry.ConsumeAmount)
		}
	default:
		t.Fatal("missing committed funds log")
	}
}
