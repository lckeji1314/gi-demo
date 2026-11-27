package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/json-iterator/go"
	"github.com/redis/go-redis/v9"
)

type turnstileTestTransport func(*http.Request) (*http.Response, error)

func (f turnstileTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func turnstileTestHTTP(t *testing.T, transport turnstileTestTransport) {
	t.Helper()
	previous := turnstileHTTPClient
	client := *previous
	client.Transport = transport
	turnstileHTTPClient = &client
	t.Cleanup(func() { turnstileHTTPClient = previous })
}

func TestTurnstileSiteverifyContract(t *testing.T) {
	cfg := turnstileConfig{SecretKey: "test-secret", Hostnames: []string{"example.com"}}
	for _, tc := range []struct {
		name, body string
		status     int
		err        error
		valid      bool
	}{
		{"valid", `{"success":true,"action":"login","hostname":"example.com"}`, 200, nil, true},
		{"wrong action", `{"success":true,"action":"register","hostname":"example.com"}`, 200, nil, false},
		{"wrong host", `{"success":true,"action":"login","hostname":"evil.example.com"}`, 200, nil, false},
		{"missing host", `{"success":true,"action":"login"}`, 200, nil, false},
		{"expired or replay", `{"success":false,"error-codes":["timeout-or-duplicate"]}`, 200, nil, false},
		{"malformed", `{`, 200, nil, false},
		{"null", `null`, 200, nil, false},
		{"http failure", `{"success":true,"action":"login","hostname":"example.com"}`, 503, nil, false},
		{"network failure", "", 0, errors.New("network down"), false},
		{"timeout", "", 0, context.DeadlineExceeded, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turnstileTestHTTP(t, func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != turnstileVerifyURL || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
					t.Fatal("unexpected Siteverify request")
				}
				if err := r.ParseForm(); err != nil || r.Form.Get("secret") != cfg.SecretKey || r.Form.Get("response") != "fresh-token" || r.Form.Get("remoteip") != "192.0.2.1" {
					t.Fatal("Siteverify request does not contain the expected fields")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, tc.err
			})
			err := verifyTurnstileToken(context.Background(), cfg, "fresh-token", "login", "192.0.2.1")
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if err != nil && strings.Contains(err.Error(), cfg.SecretKey) {
				t.Fatal("secret exposed in error")
			}
		})
	}
	turnstileTestHTTP(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input must not reach Siteverify")
		return nil, nil
	})
	for _, token := range []string{"", strings.Repeat("x", 2049)} {
		if verifyTurnstileToken(context.Background(), cfg, token, "login", "") == nil {
			t.Fatal("accepted invalid token")
		}
	}
	if verifyTurnstileToken(context.Background(), turnstileConfig{SecretKey: "test-secret"}, "token", "login", "") == nil {
		t.Fatal("accepted missing hostname policy")
	}
}

func TestTurnstileDoesNotFollowRedirects(t *testing.T) {
	requests := 0
	turnstileTestHTTP(t, func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://other.example/siteverify"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	err := verifyTurnstileToken(context.Background(), turnstileConfig{SecretKey: "test-secret", Hostnames: []string{"example.com"}}, "token", "login", "")
	if err == nil || requests != 1 {
		t.Fatal("redirect was followed or accepted")
	}
}

// Run the production Redis serialization and GETDEL paths without a live Redis.
func turnstileTestCaches(t *testing.T) {
	t.Helper()
	for _, dbNum := range []int{RedisDBAuthSecurity, RedisDBConfigTpl} {
		values := make(map[string]string)
		client := redis.NewClient(&redis.Options{Addr: "unused:0", MaxRetries: -1})
		client.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
			args := cmd.Args()
			switch cmd.Name() {
			case "get", "getdel":
				key := args[1].(string)
				value, ok := values[key]
				if !ok {
					return redis.Nil
				}
				if cmd.Name() == "getdel" {
					delete(values, key)
				}
				cmd.(*redis.StringCmd).SetVal(value)
			case "set":
				values[args[1].(string)] = string(args[2].([]byte))
				cmd.(*redis.StatusCmd).SetVal("OK")
			case "del":
				delete(values, args[1].(string))
				cmd.(*redis.IntCmd).SetVal(1)
			case "eval":
				cmd.(*redis.Cmd).SetVal(int64(1))
			default:
				return fmt.Errorf("unexpected test Redis command %s", cmd.Name())
			}
			return nil
		}})
		previous, existed := redisClients[dbNum]
		redisClients[dbNum] = client
		t.Cleanup(func() {
			if existed {
				redisClients[dbNum] = previous
			} else {
				delete(redisClients, dbNum)
			}
			_ = client.Close()
		})
	}
	oldTicket, oldRate, oldChallenge := PuzzleCaptchaTicketCache, CaptchaRateCache, PuzzleCaptchaCache
	PuzzleCaptchaTicketCache = NewRedisJSONCache[string, *PuzzleCaptchaTicketRecord](RedisDBAuthSecurity, "turnstile-test-ticket", time.Minute)
	CaptchaRateCache = NewRedisJSONCache[string, int](RedisDBAuthSecurity, "turnstile-test-rate", time.Minute)
	PuzzleCaptchaCache = NewRedisJSONCache[string, *PuzzleCaptchaRecord](RedisDBAuthSecurity, "turnstile-test-challenge", time.Minute)
	t.Cleanup(func() {
		PuzzleCaptchaTicketCache, CaptchaRateCache, PuzzleCaptchaCache = oldTicket, oldRate, oldChallenge
	})
	for key, value := range map[string]string{"captcha_type": "turnstile", "turnstile_site_key": "test-sitekey", "turnstile_secret_key": "test-secret", "turnstile_hostnames": "example.com"} {
		setCachedConfig(key, value)
	}
}

func TestTurnstileProtectedFlowAndReplay(t *testing.T) {
	for _, scene := range []string{"login", "register", "forgotPassword"} {
		t.Run(scene, func(t *testing.T) {
			turnstileTestCaches(t)
			used := false
			turnstileTestHTTP(t, func(*http.Request) (*http.Response, error) {
				body := fmt.Sprintf(`{"success":%t,"action":%q,"hostname":"example.com"}`, !used, scene)
				used = true
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			payload := fmt.Sprintf(`{"captchaType":"turnstile","token":"fresh-token","scene":%q}`, scene)
			r := httptest.NewRequest("POST", "/api/user/puzzle-captcha/verify", strings.NewReader(payload))
			w := httptest.NewRecorder()
			puzzleCaptchaVerifyHandler(w, r)
			var body struct {
				Success bool
				Data    struct{ Ticket string }
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || !body.Success || body.Data.Ticket == "" {
				t.Fatalf("valid challenge rejected: %s", w.Body.String())
			}
			if err := consumeCaptchaTicket(body.Data.Ticket, scene, r); err != nil {
				t.Fatal(err)
			}
			if consumeCaptchaTicket(body.Data.Ticket, scene, r) == nil {
				t.Fatal("ticket replay accepted")
			}
			w = httptest.NewRecorder()
			puzzleCaptchaVerifyHandler(w, httptest.NewRequest("POST", r.URL.String(), strings.NewReader(payload)))
			if w.Code != http.StatusForbidden {
				t.Fatalf("Cloudflare token replay accepted: %s", w.Body.String())
			}
		})
	}
}

func TestTurnstileRejectsOldChallengesAndTickets(t *testing.T) {
	turnstileTestCaches(t)
	r := httptest.NewRequest("POST", "/", nil)
	for _, kind := range []string{"slide", "click", "rotate", ""} {
		w := httptest.NewRecorder()
		puzzleCaptchaVerifyHandler(w, httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"captchaType":%q,"token":"old","scene":"login"}`, kind))))
		if w.Code != 400 {
			t.Fatalf("old type %q accepted", kind)
		}
		PuzzleCaptchaTicketCache.Set("old", &PuzzleCaptchaTicketRecord{CaptchaType: kind, Scene: "login", RequestHash: captchaRequestHash(r)}, time.Minute)
		if consumeCaptchaTicket("old", "login", r) == nil {
			t.Fatalf("old ticket %q accepted", kind)
		}
	}
	for _, scene := range []string{"register", "forgotPassword"} {
		PuzzleCaptchaTicketCache.Set("wrong-scene", &PuzzleCaptchaTicketRecord{CaptchaType: "turnstile", Scene: scene, RequestHash: captchaRequestHash(r)}, time.Minute)
		if consumeCaptchaTicket("wrong-scene", "login", r) == nil {
			t.Fatal("wrong scene ticket accepted")
		}
	}
	PuzzleCaptchaTicketCache.Set("wrong-env", &PuzzleCaptchaTicketRecord{CaptchaType: "turnstile", Scene: "login", RequestHash: "different"}, time.Minute)
	if consumeCaptchaTicket("wrong-env", "login", r) == nil {
		t.Fatal("wrong environment ticket accepted")
	}
	setCachedConfig("captcha_type", "slide")
	PuzzleCaptchaCache.Set("wrong-type", &PuzzleCaptchaRecord{CaptchaType: "rotate", RequestHash: captchaRequestHash(r)}, time.Minute)
	w := httptest.NewRecorder()
	puzzleCaptchaVerifyHandler(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"captchaType":"slide","token":"wrong-type","scene":"login"}`)))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "类型已变化") {
		t.Fatal("accepted a rotate record as a slide")
	}
}

func TestTurnstilePublicAndAdminResponsesHideSecret(t *testing.T) {
	turnstileTestCaches(t)
	w := httptest.NewRecorder()
	puzzleCaptchaNewHandler(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "test-sitekey") || strings.Contains(w.Body.String(), "test-secret") {
		t.Fatalf("unsafe challenge response: %s", w.Body.String())
	}
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT config_key, config_value FROM lc_study_config").WillReturnRows(sqlmock.NewRows([]string{"config_key", "config_value"}).AddRow("turnstile_secret_key", "test-secret").AddRow("turnstile_site_key", "test-sitekey"))
	w = httptest.NewRecorder()
	getConfigListHandler(w, httptest.NewRequest("GET", "/", nil))
	if strings.Contains(w.Body.String(), "test-secret") || !strings.Contains(w.Body.String(), `"configured":true`) {
		t.Fatalf("unsafe admin response: %s", w.Body.String())
	}
	mock.ExpectQuery("SELECT config_key, config_value FROM lc_study_config").WillReturnRows(sqlmock.NewRows([]string{"config_key", "config_value"}).AddRow("turnstile_secret_key", "test-secret").AddRow("captcha_type", "turnstile"))
	dict, err := queryDictDataFromDBRaw()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := dict["turnstile_secret_key"]; exists {
		t.Fatal("public dictionary exposed the secret")
	}
	setCachedConfig("turnstile_secret_key", " ")
	w = httptest.NewRecorder()
	puzzleCaptchaNewHandler(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatal("incomplete config was exposed as usable")
	}
}

func TestTurnstileConfigurationReadFailureDoesNotFallback(t *testing.T) {
	turnstileTestCaches(t)
	deleteCachedConfig("captcha_type")
	mock := xtTestDB(t)
	for _, handler := range []http.HandlerFunc{puzzleCaptchaNewHandler, puzzleCaptchaVerifyHandler} {
		mock.ExpectQuery("SELECT config_value FROM lc_study_config WHERE config_key").WithArgs("captcha_type").WillReturnError(errors.New("database unavailable"))
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"captchaType":"slide","token":"old","scene":"login"}`)))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("configuration failure did not fail closed: %s", w.Body.String())
		}
	}
}

func TestTurnstileSaveCommitsBeforeInvalidatingSettings(t *testing.T) {
	turnstileTestCaches(t)
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT config_key, config_value FROM lc_study_config WHERE").WillReturnRows(sqlmock.NewRows([]string{"config_key", "config_value"}).AddRow("turnstile_site_key", "test-sitekey").AddRow("turnstile_secret_key", "test-secret").AddRow("turnstile_hostnames", "example.com"))
	statement := mock.ExpectPrepare("INSERT INTO lc_study_config")
	statement.ExpectExec().WithArgs("captcha_type", "turnstile", "turnstile").WillReturnResult(sqlmock.NewResult(1, 1))
	statement.ExpectExec().WithArgs("turnstile_hostnames", "example.com,www.example.com", "example.com,www.example.com").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	w := httptest.NewRecorder()
	updateConfigBatchHandler(w, httptest.NewRequest("POST", "/", strings.NewReader(`[{"configKey":"captcha_type","configValue":"turnstile"},{"configKey":"turnstile_secret_key","configValue":""},{"configKey":"turnstile_hostnames","configValue":"Example.COM\nwww.example.com"}]`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"success":true`) {
		t.Fatalf("config save failed: %s", w.Body.String())
	}
	if _, cached := getCachedConfig("captcha_type"); cached {
		t.Fatal("captcha mode was not invalidated after commit")
	}
	if secret, cached := getCachedConfig("turnstile_secret_key"); !cached || secret != "test-secret" {
		t.Fatal("blank secret replaced the saved value")
	}
}

func TestTurnstileConfigValidationAndSecretPreservation(t *testing.T) {
	for _, tc := range []struct {
		name, savedSecret string
		items             []ConfigRow
		valid             bool
	}{
		{"enable without secret", "", []ConfigRow{{ConfigKey: "captcha_type", ConfigValue: "turnstile"}}, false},
		{"preserve secret", "test-secret", []ConfigRow{{ConfigKey: "captcha_type", ConfigValue: "turnstile"}, {ConfigKey: "turnstile_secret_key", ConfigValue: ""}}, true},
		{"replace secret", "test-secret", []ConfigRow{{ConfigKey: "turnstile_secret_key", ConfigValue: "replacement-secret"}}, true},
		{"reject URL", "test-secret", []ConfigRow{{ConfigKey: "turnstile_hostnames", ConfigValue: "https://example.com/path"}}, false},
		{"reject wildcard", "test-secret", []ConfigRow{{ConfigKey: "turnstile_hostnames", ConfigValue: "*.example.com"}}, false},
		{"reject duplicates", "test-secret", []ConfigRow{{ConfigKey: "captcha_type", ConfigValue: "slide"}, {ConfigKey: "captcha_type", ConfigValue: "turnstile"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT config_key, config_value FROM lc_study_config WHERE").WillReturnRows(sqlmock.NewRows([]string{"config_key", "config_value"}).AddRow("turnstile_site_key", "test-sitekey").AddRow("turnstile_secret_key", tc.savedSecret).AddRow("turnstile_hostnames", "example.com"))
			mock.ExpectRollback()
			tx, err := db.BeginTxx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			items, err := prepareTurnstileConfigUpdate(context.Background(), tx, tc.items)
			_ = tx.Rollback()
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			for _, item := range items {
				if item.ConfigKey == "turnstile_secret_key" && item.ConfigValue == "" {
					t.Fatal("empty secret would overwrite saved credential")
				}
			}
		})
	}
	hosts, err := parseTurnstileHostnames("Example.COM, www.example.com\nexample.com")
	if err != nil || !reflect.DeepEqual(hosts, []string{"example.com", "www.example.com"}) {
		t.Fatalf("bad host normalization: %v %v", hosts, err)
	}
}
