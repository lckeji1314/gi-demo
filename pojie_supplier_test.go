package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/redis/go-redis/v9"
	"github.com/tidwall/gjson"
)

const pjSupplierSelectSQL = "SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2"

// Exercise the real cache serialization and invalidation without dialing Redis.
func pjSupplierTestCache(t *testing.T) {
	t.Helper()
	values := map[string]string{}
	client := redis.NewClient(&redis.Options{Addr: "unused:0", MaxRetries: -1})
	client.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
		args := cmd.Args()
		switch cmd.Name() {
		case "get":
			value, ok := values[args[1].(string)]
			if !ok {
				return redis.Nil
			}
			cmd.(*redis.StringCmd).SetVal(value)
		case "set":
			var value string
			switch v := args[2].(type) {
			case []byte:
				value = string(v)
			case string:
				value = v
			default:
				t.Fatalf("unexpected cache value type %T", v)
			}
			values[args[1].(string)] = value
			cmd.(*redis.StatusCmd).SetVal("OK")
		case "del":
			var removed int64
			for _, arg := range args[1:] {
				key := arg.(string)
				if _, ok := values[key]; ok {
					delete(values, key)
					removed++
				}
			}
			cmd.(*redis.IntCmd).SetVal(removed)
		default:
			t.Errorf("unexpected Redis command %q", cmd.Name())
			return fmt.Errorf("unsupported test cache command")
		}
		return nil
	}})
	previousCache := HuoyuanCache
	redisClientsMu.Lock()
	previousClient, hadClient := redisClients[RedisDBConfigTpl]
	redisClients[RedisDBConfigTpl] = client
	redisClientsMu.Unlock()
	HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](RedisDBConfigTpl, "pojie-supplier-test", time.Minute)
	t.Cleanup(func() {
		HuoyuanCache = previousCache
		redisClientsMu.Lock()
		if hadClient {
			redisClients[RedisDBConfigTpl] = previousClient
		} else {
			delete(redisClients, RedisDBConfigTpl)
		}
		redisClientsMu.Unlock()
		_ = client.Close()
	})
}

func pjSupplierTestRow(t *testing.T, base, uid, key string) HuoyuanRow {
	t.Helper()
	row := HuoyuanRow{Hid: "17", Pt: "独立模板平台", Name: "破界", URL: base, User: uid, Pass: key, Status: 1}
	if err := EncryptHuoyuanFields(&row); err != nil {
		t.Fatal(err)
	}
	return row
}

func pjSupplierRows(rows ...HuoyuanRow) *sqlmock.Rows {
	result := sqlmock.NewRows([]string{"hid", "pt", "name", "url", "user", "pass", "status"})
	for _, row := range rows {
		result.AddRow(row.Hid, row.Pt, row.Name, row.URL, row.User, row.Pass, row.Status)
	}
	return result
}

func pjExpectSupplierQuery(mock sqlmock.Sqlmock) *sqlmock.ExpectedQuery {
	return mock.ExpectQuery("^" + regexp.QuoteMeta(pjSupplierSelectSQL) + "$").WithArgs("破界")
}

func TestPojieSupplierLoadsEncryptedFieldsByNameAndReusesCache(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	pjSupplierTestCache(t)
	mock := xtTestDB(t)
	row := pjSupplierTestRow(t, " https://supplier.example/pojie/upstream.php/ ", " supplier-account ", "supplier-secret")
	pjExpectSupplierQuery(mock).WillReturnRows(pjSupplierRows(row))

	// Only the supplier query is expected; any legacy sports-config lookup fails.
	first, err := pjNewClient(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.base != "https://supplier.example/pojie/upstream.php" || first.uid != "supplier-account" || first.key != "supplier-secret" || !first.isPack {
		t.Fatal("supplier fields were not decrypted and normalized")
	}
	if cached := HuoyuanCache.Get(pjHuoyuanCacheKey); cached == nil || cached.Value().Hid != "17" || cached.Value().Pt != "独立模板平台" {
		t.Fatal("name-based supplier cache was not populated")
	}
	second, err := pjNewClient(context.Background())
	if err != nil || second == nil || second.base != first.base || second.uid != first.uid || second.key != first.key || second.sourceID != first.sourceID {
		t.Fatalf("cached supplier did not preserve the client configuration: %v", err)
	}
}

func TestPojieSupplierRejectsMissingDuplicateAndDatabaseFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows int
		fail bool
		want string
	}{
		{"missing enabled supplier", 0, false, "保留一个已启用且名称为破界"},
		{"duplicate enabled names", 2, false, "保留一个已启用且名称为破界"},
		{"database unavailable", 0, true, "读取破界货源失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = xtTestEncryptedForm(t)
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			expected := pjExpectSupplierQuery(mock)
			if tc.fail {
				expected.WillReturnError(errors.New("private database connection details"))
			} else {
				rows := make([]HuoyuanRow, tc.rows)
				for i := range rows {
					rows[i] = pjSupplierTestRow(t, "https://supplier.example/pojie/upstream.php", "account", "secret")
					rows[i].Hid = fmt.Sprint(17 + i)
				}
				expected.WillReturnRows(pjSupplierRows(rows...))
			}
			client, err := pjNewClient(context.Background())
			if client != nil || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("unsafe supplier configuration was accepted or diagnostic leaked: %v", err)
			}
			if HuoyuanCache.Get(pjHuoyuanCacheKey) != nil {
				t.Fatal("failed supplier lookup was cached")
			}
		})
	}
}

func TestPojieSupplierRejectsCorruptEncryptedCredentials(t *testing.T) {
	for _, field := range []string{"url", "user", "pass"} {
		t.Run(field, func(t *testing.T) {
			_ = xtTestEncryptedForm(t)
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			row := pjSupplierTestRow(t, "https://supplier.example/pojie/upstream.php", "private-account", "private-secret")
			switch field {
			case "url":
				row.URL = "invalid-ciphertext"
			case "user":
				row.User = "invalid-ciphertext"
			case "pass":
				row.Pass = "invalid-ciphertext"
			}
			pjExpectSupplierQuery(mock).WillReturnRows(pjSupplierRows(row))
			client, err := pjNewClient(context.Background())
			if client != nil || err == nil || err.Error() != "破界货源凭据读取失败" {
				t.Fatalf("corrupt %s was accepted or exposed: %v", field, err)
			}
			if HuoyuanCache.Get(pjHuoyuanCacheKey) != nil {
				t.Fatal("partially decrypted supplier was cached")
			}
		})
	}
}

func TestPojieSupplierRejectsIncompleteOrInvalidSettings(t *testing.T) {
	for _, tc := range []struct {
		name, base, uid, key, want string
	}{
		{"missing UID", "https://supplier.example/pojie/upstream.php", "", "secret", "填写UID和KEY"},
		{"whitespace UID", "https://supplier.example/pojie/upstream.php", " ", "secret", "填写UID和KEY"},
		{"missing KEY", "https://supplier.example/pojie/upstream.php", "account", "", "填写UID和KEY"},
		{"missing address", "", "account", "secret", "接口地址无效"},
		{"invalid scheme", "file:///private/config", "account", "secret", "接口地址无效"},
		{"embedded credentials", "https://account:secret@supplier.example", "account", "secret", "接口地址无效"},
		{"query string", "https://supplier.example?key=secret", "account", "secret", "接口地址无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = xtTestEncryptedForm(t)
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			pjExpectSupplierQuery(mock).WillReturnRows(pjSupplierRows(pjSupplierTestRow(t, tc.base, tc.uid, tc.key)))
			client, err := pjNewClient(context.Background())
			if client != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("invalid supplier settings were accepted: %v", err)
			}
		})
	}
}

func TestPojieSupplierHonorsCanceledContextBeforeCacheOrDatabase(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprint("cached=", cached), func(t *testing.T) {
			pjSupplierTestCache(t)
			_ = xtTestDB(t)
			if cached {
				HuoyuanCache.Set(pjHuoyuanCacheKey, &HuoyuanRow{URL: "https://supplier.example/pojie/upstream.php", User: "account", Pass: "secret", Status: 1}, CacheDefaultTTL)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			client, err := pjNewClient(ctx)
			if client != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled context was ignored: %v", err)
			}
		})
	}
}

func TestPojieSupplierPreservesHistoricalSourceIdentity(t *testing.T) {
	_ = xtTestEncryptedForm(t)
	pjSupplierTestCache(t)
	mock := xtTestDB(t)
	// This is the original address + UID identity persisted on existing orders.
	historicalHash := sha256.Sum256([]byte(`["https://supplier.example/pojie/upstream.php","supplier-account"]`))
	historicalID := hex.EncodeToString(historicalHash[:])
	for _, tc := range []struct {
		name, base, uid, key string
		same                 bool
	}{
		{"same supplier", "https://supplier.example/pojie/upstream.php", "supplier-account", "original-key", true},
		{"normalized address and UID", " https://supplier.example/pojie/upstream.php/ ", " supplier-account ", "original-key", true},
		{"rotated key", "https://supplier.example/pojie/upstream.php", "supplier-account", "replacement-key", true},
		{"changed account", "https://supplier.example/pojie/upstream.php", "another-account", "original-key", false},
		{"changed address", "https://other.example/pojie/upstream.php", "supplier-account", "original-key", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			HuoyuanCache.Delete(pjHuoyuanCacheKey)
			pjExpectSupplierQuery(mock).WillReturnRows(pjSupplierRows(pjSupplierTestRow(t, tc.base, tc.uid, tc.key)))
			client, err := pjNewClient(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if (client.sourceID == historicalID) != tc.same {
				t.Fatalf("supplier migration changed the historical identity contract: same=%v", tc.same)
			}
		})
	}
}

func TestPojieSupplierChangesInvalidateNameCache(t *testing.T) {
	for _, operation := range []string{"add", "rename", "disable", "change key", "unchanged update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			_ = xtTestEncryptedForm(t)
			pjSupplierTestCache(t)
			mock := xtTestDB(t)
			row := &HuoyuanRow{Hid: "17", Pt: "独立模板平台", Name: "破界", URL: "https://supplier.example/pojie/upstream.php", User: "account", Pass: "old-key", Status: 1}
			HuoyuanCache.Set(pjHuoyuanCacheKey, row, CacheDefaultTTL)
			HuoyuanCache.Set(row.Hid, row, CacheDefaultTTL)
			if HuoyuanCache.Get(pjHuoyuanCacheKey) == nil {
				t.Fatal("test cache was not seeded")
			}
			var body string
			handler := updateInterfaceHandler
			switch operation {
			case "add":
				body = `{"pt":"独立模板平台","name":"破界","url":"https://supplier.example/pojie/upstream.php","user":"account","pass":"new-key","status":1}`
				handler = addInterfaceHandler
				mock.ExpectExec("INSERT INTO lc_study_huoyuan").WithArgs("独立模板平台", "破界", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), int64(1)).WillReturnResult(sqlmock.NewResult(18, 1))
			case "rename":
				body = `{"hid":"17","name":"停用旧破界"}`
				mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_huoyuan SET name = ? WHERE hid = ?")).WithArgs("停用旧破界", int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
			case "disable":
				body = `{"hid":"17","status":0}`
				mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_huoyuan SET status = ? WHERE hid = ?")).WithArgs(int64(0), int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
			case "change key":
				body = `{"hid":"17","pass":"new-key"}`
				mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_huoyuan SET `pass` = ? WHERE hid = ?")).WithArgs(sqlmock.AnyArg(), int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
			case "unchanged update":
				body = `{"hid":"17"}`
			case "delete":
				body = `{"ids":["17"]}`
				handler = deleteInterfaceHandler
				mock.ExpectQuery(regexp.QuoteMeta("SELECT pt FROM lc_study_huoyuan WHERE hid IN (?)")).WithArgs("17").WillReturnRows(sqlmock.NewRows([]string{"pt"}).AddRow(row.Pt))
				mock.ExpectExec(regexp.QuoteMeta("DELETE FROM lc_study_huoyuan WHERE hid IN (?)")).WithArgs(int64(17)).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			r := httptest.NewRequest(http.MethodPost, "/interface/test", strings.NewReader(body))
			w := httptest.NewRecorder()
			handler(w, r)
			if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatalf("supplier mutation failed: %s", w.Body.String())
			}
			if HuoyuanCache.Get(pjHuoyuanCacheKey) != nil {
				t.Fatalf("%s left the old named supplier cached", operation)
			}
			// The next request must read the current supplier table again.
			pjExpectSupplierQuery(mock).WillReturnRows(pjSupplierRows())
			if client, err := pjNewClient(context.Background()); client != nil || err == nil {
				t.Fatal("old credentials remained usable after supplier invalidation")
			}
		})
	}
}
