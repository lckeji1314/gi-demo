package main

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

const matchJobTestUID int64 = 42
const matchJobTestPassword = "fixture-password-never-return"

func matchJobTestInput(account, course string) matchJobInput {
	return matchJobInput{School: "自动识别", Account: account, Password: matchJobTestPassword, Course: course}
}

// Redis hooks retain the real cache serialization but never dial a server.
func matchJobTestCaches(t *testing.T, upstreamURL string, timeoutMs int) matchJobProduct {
	t.Helper()
	product := matchJobProduct{Class: ClassCacheItem{Cid: 6546, Name: "测试商品", Queryplat: "fixture-source", Noun: "fixture-noun", Getnoun: "fixture-noun", Status: 1}, UnitPrice: decimal.RequireFromString("0.8752")}
	method, path, encode := "POST", "/courses", "form"
	params := `{"account":"@Input.account","password":"@Input.password"}`
	responseMapping := `{"success_path":"code","success_value":1,"map":{"data":"data","msg":"msg"}}`
	template := &ApiTemplate{Method: &method, Path: &path, Encode: &encode, ParamsJSON: &params, RespMapJSON: &responseMapping, TimeoutMs: &timeoutMs}
	fixtures := map[string]interface{}{
		ClassCache.redisKey("6546"):                      &product.Class,
		tplCache.redisKey("fixture-source_query_course"): template,
		HuoyuanCache.redisKey("fixture-source"):          &HuoyuanRow{Hid: "fixture-source", URL: upstreamURL, Status: 1},
		UserPledgeCache.redisKey(matchJobTestUID): map[int64]ActivePledgeItem{
			6546: {Price: product.UnitPrice, ExpireTime: time.Now().Add(time.Hour)},
		},
	}
	values := make(map[string]string, len(fixtures))
	for key, value := range fixtures {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		values[key] = string(raw)
	}
	client := redis.NewClient(&redis.Options{Addr: "unused:0", MaxRetries: -1})
	client.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
		if cmd.Name() != "get" {
			return fmt.Errorf("unexpected test Redis command %q", cmd.Name())
		}
		value, ok := values[cmd.Args()[1].(string)]
		if !ok {
			return redis.Nil
		}
		cmd.(*redis.StringCmd).SetVal(value)
		return nil
	}})
	redisClientsMu.Lock()
	previousClients := redisClients
	redisClients = make(map[int]*redis.Client)
	for dbNum := 0; dbNum <= 15; dbNum++ {
		redisClients[dbNum] = client
	}
	redisClientsMu.Unlock()
	previousKey := huoyuanAesKey
	if err := InitHuoyuanAesKey("fixture-match-job-key"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		huoyuanAesKey = previousKey
		redisClientsMu.Lock()
		redisClients = previousClients
		redisClientsMu.Unlock()
		_ = client.Close()
	})
	return product
}

func matchJobTestRequest(t *testing.T, method, target string, uid int64, body interface{}) *http.Request {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r := httptest.NewRequest(method, target, strings.NewReader(string(raw)))
	return r.WithContext(context.WithValue(r.Context(), "userID", uid))
}

func matchJobTestRouteRequest(t *testing.T, method, target, jobID string, uid int64) *http.Request {
	t.Helper()
	r := matchJobTestRequest(t, method, target, uid, nil)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("jobId", jobID)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, routeContext))
}

func matchJobTestAssertNoPassword(t *testing.T, raw string) {
	t.Helper()
	if strings.Contains(raw, matchJobTestPassword) || gjson.Get(raw, "data.password").Exists() {
		t.Error("response leaked fixture password")
	}
}

func TestMatchJobSubmissionRejectsInvalidInputsBeforeDatabaseAccess(t *testing.T) {
	valid := matchJobRequest{CID: 6546, RequestID: "fixture-request", Inputs: []matchJobInput{matchJobTestInput("fixture-account", "管理英语1")}}
	for _, tc := range []struct {
		name   string
		mutate func(*matchJobRequest)
	}{
		{"missing_product", func(r *matchJobRequest) { r.CID = 0 }},
		{"empty_inputs", func(r *matchJobRequest) { r.Inputs = nil }},
		{"over_row_limit", func(r *matchJobRequest) { r.Inputs = make([]matchJobInput, 20001) }},
		{"long_request_id", func(r *matchJobRequest) { r.RequestID = strings.Repeat("x", 97) }},
		{"non_ascii_request_id", func(r *matchJobRequest) { r.RequestID = "任务标识" }},
		{"control_request_id", func(r *matchJobRequest) { r.RequestID = "request\x00id" }},
		{"missing_account", func(r *matchJobRequest) { r.Inputs[0].Account = " " }},
		{"missing_password", func(r *matchJobRequest) { r.Inputs[0].Password = " " }},
		{"missing_course", func(r *matchJobRequest) { r.Inputs[0].Course = " " }},
		{"long_field", func(r *matchJobRequest) { r.Inputs[0].Course = strings.Repeat("课", 256) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = xtTestDB(t)
			req := valid
			req.Inputs = append([]matchJobInput(nil), valid.Inputs...)
			tc.mutate(&req)
			w := httptest.NewRecorder()
			postMatchOrderHandler(w, matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", matchJobTestUID, req))
			if w.Code != http.StatusBadRequest || gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatalf("invalid request accepted: status=%d body=%s", w.Code, w.Body.String())
			}
			matchJobTestAssertNoPassword(t, w.Body.String())
		})
	}
}

func TestMatchJobSubmissionRequiresAuthenticatedUser(t *testing.T) {
	_ = xtTestDB(t)
	w := httptest.NewRecorder()
	postMatchOrderHandler(w, matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", 0, matchJobRequest{}))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated submit status=%d", w.Code)
	}
}

func TestPrepareMatchJobLegacyRequestAndMaximumRows(t *testing.T) {
	req := matchJobRequest{CID: 6546, Inputs: make([]matchJobInput, 20000)}
	for i := range req.Inputs {
		req.Inputs[i] = matchJobTestInput("fixture-shared-account", fmt.Sprintf("课程%d", i))
	}
	groups, hash, err := prepareMatchJobRequest(&req)
	if err != nil || req.RequestID == "" || hash == "" || len(groups) != 1 || len(groups[0].Payload.Courses) != 20000 {
		t.Fatalf("maximum-size legacy request rejected/grouped incorrectly: err=%v groups=%d", err, len(groups))
	}
}

func matchJobTestRows(id, requestID, hash, status string, total int) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uid", "cid", "request_id", "payload_hash", "product_json", "status", "total", "processed", "success_count", "failed_count", "total_cost", "message", "created_at", "updated_at", "last_dispatched_at"}).
		AddRow(id, matchJobTestUID, 6546, requestID, hash, `{}`, status, total, 0, 0, 0, "0", "", time.Now(), time.Now(), time.Now())
}

type matchJobTestCapturedID struct{ value *string }

func (a matchJobTestCapturedID) Match(value driver.Value) bool {
	id, ok := value.(string)
	if ok {
		*a.value = id
	}
	return ok && id != ""
}

type matchJobTestIDReference struct{ value *string }

func (a matchJobTestIDReference) Match(value driver.Value) bool {
	return value == *a.value && *a.value != ""
}

type matchJobTestEncryptedPayload struct{ account string }

func (a matchJobTestEncryptedPayload) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok || raw == "" || strings.Contains(raw, matchJobTestPassword) {
		return false
	}
	plain, err := huoyuanDecrypt(raw)
	return err == nil && gjson.Get(plain, "account").String() == a.account && gjson.Get(plain, "password").String() == matchJobTestPassword
}

func TestMatchJobLargeSubmissionPersistsAndReturnsWithoutUpstreamOrDebit(t *testing.T) {
	mock := xtTestDB(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"code":0,"msg":"must not query during submission"}`)
	}))
	defer server.Close()
	product := matchJobTestCaches(t, server.URL, 1000)
	req := matchJobRequest{CID: 6546, RequestID: "fixture-large-submission", Inputs: make([]matchJobInput, 2001)}
	for i := range req.Inputs {
		req.Inputs[i] = matchJobTestInput(fmt.Sprintf("fixture-account-%04d", i), "管理英语1")
	}
	groups, hash, err := prepareMatchJobRequest(&req)
	if err != nil {
		t.Fatal(err)
	}
	lookupSQL := "SELECT " + matchJobColumns + " FROM lc_study_match_job WHERE uid=? AND request_id=?"
	for i := 0; i < 2; i++ {
		mock.ExpectQuery(regexp.QuoteMeta(lookupSQL)).WithArgs(matchJobTestUID, req.RequestID).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	}
	mock.ExpectBegin()
	var jobID string
	productJSON, _ := json.Marshal(product)
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO lc_study_match_job(id,uid,cid,request_id,payload_hash,product_json,total) VALUES(?,?,?,?,?,?,?)")).
		WithArgs(matchJobTestCapturedID{&jobID}, matchJobTestUID, req.CID, req.RequestID, hash, string(productJSON), len(req.Inputs)).WillReturnResult(sqlmock.NewResult(1, 1))
	for start := 0; start < len(groups); start += 100 {
		end := min(start+100, len(groups))
		accountArgs := make([]driver.Value, 0, (end-start)*5)
		itemArgs := make([]driver.Value, 0, (end-start)*7)
		for i := start; i < end; i++ {
			accountArgs = append(accountArgs, sqlmock.AnyArg(), matchJobTestIDReference{&jobID}, groups[i].Key, matchJobTestEncryptedPayload{groups[i].Payload.Account}, "")
			itemArgs = append(itemArgs, matchJobTestIDReference{&jobID}, sqlmock.AnyArg(), i, "自动识别", req.Inputs[i].Account, req.Inputs[i].Course, "")
		}
		mock.ExpectExec("INSERT INTO lc_study_match_account").WithArgs(accountArgs...).WillReturnResult(sqlmock.NewResult(1, int64(end-start)))
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO lc_study_match_item(job_id,account_id,row_index,school,account,input_course,matched_kcid) VALUES ")).WithArgs(itemArgs...).WillReturnResult(sqlmock.NewResult(1, int64(end-start)))
	}
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=?")).WithArgs(matchJobTestUID, matchJobTestIDReference{&jobID}).WillReturnRows(matchJobTestRows("fixture-job", req.RequestID, hash, "queued", len(req.Inputs)))
	w := httptest.NewRecorder()
	started := time.Now()
	postMatchOrderHandler(w, matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", matchJobTestUID, req))
	if w.Code != http.StatusOK || !gjson.Get(w.Body.String(), "success").Bool() || gjson.Get(w.Body.String(), "data.status").String() != "queued" || gjson.Get(w.Body.String(), "data.total").Int() != 2001 {
		t.Fatalf("submission failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("submission blocked for %s with local persistence", elapsed)
	}
	if calls.Load() != 0 {
		t.Errorf("submission made %d upstream calls", calls.Load())
	}
	matchJobTestAssertNoPassword(t, w.Body.String())
}

func TestMatchJobSubmissionIdempotencyAndContentConflict(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed_%t", changed), func(t *testing.T) {
			mock := xtTestDB(t)
			req := matchJobRequest{CID: 6546, RequestID: "fixture-stable-id", Inputs: []matchJobInput{matchJobTestInput("fixture-account", "管理英语1")}}
			_, hash, err := prepareMatchJobRequest(&req)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				req.Inputs[0].Course = "管理学基础"
			}
			for i := 0; i < 2; i++ {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND request_id=?")).WithArgs(matchJobTestUID, req.RequestID).WillReturnRows(matchJobTestRows("original-job", req.RequestID, hash, "queued", 1))
				w := httptest.NewRecorder()
				postMatchOrderHandler(w, matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", matchJobTestUID, req))
				if changed {
					if w.Code != http.StatusConflict {
						t.Errorf("changed request was accepted: %s", w.Body.String())
					}
				} else if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.jobId").String() != "original-job" {
					t.Errorf("same request did not return existing job: %s", w.Body.String())
				}
				matchJobTestAssertNoPassword(t, w.Body.String())
			}
		})
	}
}

func TestMatchJobReadAndRetryEnforceOwner(t *testing.T) {
	for _, operation := range []string{"get", "get_failed", "retry"} {
		t.Run(operation, func(t *testing.T) {
			mock := xtTestDB(t)
			query := "SELECT " + matchJobColumns + " FROM lc_study_match_job WHERE uid=? AND id=?"
			if operation == "retry" {
				mock.ExpectBegin()
				mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE")).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
				query += " FOR UPDATE"
			}
			mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(matchJobTestUID, "other-users-job").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			if operation == "retry" {
				mock.ExpectRollback()
			}
			w := httptest.NewRecorder()
			r := matchJobTestRouteRequest(t, http.MethodGet, "/api/order/match_jobs/other-users-job?uid=99", "other-users-job", matchJobTestUID)
			if operation == "get_failed" {
				r.URL.RawQuery += "&status=failed"
			}
			if operation == "retry" {
				retryMatchJobHandler(w, r)
			} else {
				getMatchJobHandler(w, r)
			}
			if w.Code != http.StatusNotFound || gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatalf("cross-user job access accepted: %s", w.Body.String())
			}
		})
	}
}

func TestMatchJobListUsesAuthenticatedOwnerAndBoundedLimit(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT " + matchJobColumns + " FROM lc_study_match_job WHERE uid=? ORDER BY created_at DESC,id DESC LIMIT 20")).WithArgs(matchJobTestUID).WillReturnRows(matchJobTestRows("own-job", "request", "hash", "queued", 1))
	w := httptest.NewRecorder()
	getMatchJobListHandler(w, matchJobTestRequest(t, http.MethodGet, "/api/order/match_jobs?uid=99&pageSize=999999", matchJobTestUID, nil))
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.0.jobId").String() != "own-job" {
		t.Fatalf("list response=%s", w.Body.String())
	}
	matchJobTestAssertNoPassword(t, w.Body.String())
}

func TestMatchJobDetailClampsPaginationAndOmitsCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, query string
		page, size  int
	}{
		{"defaults", "", 1, 50}, {"negative", "?page=-5&pageSize=-1", 1, 50}, {"upper_bound", "?page=99999999&pageSize=99999999", 20000, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			for i := 0; i < 2; i++ {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=?")).WithArgs(matchJobTestUID, "own-job").WillReturnRows(matchJobTestRows("own-job", "request", "hash", "queued", 20000))
			}
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM lc_study_match_item WHERE job_id=?")).WithArgs("own-job").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(20000))
			mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobItemColumns+" FROM lc_study_match_item WHERE job_id=? ORDER BY row_index LIMIT ? OFFSET ?")).WithArgs("own-job", tc.size, (tc.page-1)*tc.size).WillReturnRows(sqlmock.NewRows([]string{"row_index", "school", "account", "input_course", "status", "matched_course", "matched_kcid", "similarity", "message", "oid"}).AddRow(0, "自动识别", "fixture-account", "管理英语1", "pending", "", "", 0, "", ""))
			w := httptest.NewRecorder()
			getMatchJobHandler(w, matchJobTestRouteRequest(t, http.MethodGet, "/api/order/match_jobs/own-job"+tc.query, "own-job", matchJobTestUID))
			if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.page").Int() != int64(tc.page) || gjson.Get(w.Body.String(), "data.pageSize").Int() != int64(tc.size) || gjson.Get(w.Body.String(), "data.total").Int() != 20000 {
				t.Fatalf("bad pagination response=%s", w.Body.String())
			}
			if gjson.Get(w.Body.String(), "data.results.0.password").Exists() {
				t.Error("job item exposes a password field")
			}
			matchJobTestAssertNoPassword(t, w.Body.String())
		})
	}
}

func TestMatchJobDetailFiltersFailedBeforePagination(t *testing.T) {
	for _, tc := range []struct {
		name, query, filter, itemStatus string
		page, size, total, index        int
	}{
		{"all", "?page=2&pageSize=2", "", "success", 2, 2, 120, 2},
		{"empty_status_means_all", "?status=&page=2&pageSize=2", "", "pending", 2, 2, 120, 2},
		{"failed_after_original_page", "?status=failed&page=1&pageSize=2", "failed", "failed", 1, 2, 3, 53},
		{"second_failed_page", "?status=failed&page=2&pageSize=2", "failed", "failed", 2, 2, 3, 119},
		{"no_failures", "?status=failed", "failed", "", 1, 50, 0, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			for i := 0; i < 2; i++ {
				mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=?")).WithArgs(matchJobTestUID, "own-job").WillReturnRows(
					sqlmock.NewRows([]string{"id", "uid", "status", "total", "processed", "success_count", "failed_count", "total_cost"}).AddRow("own-job", matchJobTestUID, "running", 120, 100, 97, 3, "84.8944"))
			}
			where := " WHERE job_id=?"
			if tc.filter == "failed" {
				where += " AND status='failed'"
			}
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM lc_study_match_item" + where)).WithArgs("own-job").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.total))
			rows := sqlmock.NewRows([]string{"row_index", "school", "account", "input_course", "status", "matched_course", "matched_kcid", "similarity", "message", "oid"})
			if tc.index >= 0 {
				rows.AddRow(tc.index, "自动识别", "fixture-account", "测试课程", tc.itemStatus, "", "", 0, "", "")
			}
			mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobItemColumns+" FROM lc_study_match_item"+where+" ORDER BY row_index LIMIT ? OFFSET ?")).WithArgs("own-job", tc.size, (tc.page-1)*tc.size).WillReturnRows(rows)
			w := httptest.NewRecorder()
			getMatchJobHandler(w, matchJobTestRouteRequest(t, http.MethodGet, "/api/order/match_jobs/own-job"+tc.query, "own-job", matchJobTestUID))
			response := gjson.Parse(w.Body.String())
			if w.Code != http.StatusOK || !response.Get("success").Bool() || !response.Get("data.total").Exists() || response.Get("data.total").Int() != int64(tc.total) {
				t.Fatalf("wrong filtered response: %s", w.Body.String())
			}
			if response.Get("data.job.total").Int() != 120 || response.Get("data.job.processed").Int() != 100 || response.Get("data.job.successCnt").Int() != 97 || response.Get("data.job.failedCnt").Int() != 3 || response.Get("data.job.totalCost").String() != "84.8944" {
				t.Fatalf("filter changed global job statistics: %s", w.Body.String())
			}
			if tc.index < 0 {
				if response.Get("data.results").Raw != "[]" {
					t.Fatalf("empty failures fell back to all rows: %s", w.Body.String())
				}
			} else if response.Get("data.results.0.index").Int() != int64(tc.index) || response.Get("data.results.0.status").String() != tc.itemStatus {
				t.Fatalf("filter or offset selected wrong row: %s", w.Body.String())
			}
		})
	}
}

func TestMatchJobDetailRejectsUnsupportedStatusBeforeQuery(t *testing.T) {
	for _, status := range []string{"success", "pending", "all", "FAILED", "failed%27%20OR%201%3D1--"} {
		t.Run(status, func(t *testing.T) {
			_ = xtTestDB(t)
			w := httptest.NewRecorder()
			getMatchJobHandler(w, matchJobTestRouteRequest(t, http.MethodGet, "/api/order/match_jobs/own-job?status="+status, "own-job", matchJobTestUID))
			if w.Code != http.StatusBadRequest || gjson.Get(w.Body.String(), "success").Bool() {
				t.Fatalf("invalid status accepted: %s", w.Body.String())
			}
		})
	}
}

func TestMatchJobDatabaseErrorsDoNotLeakPayloadSecrets(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectQuery("SELECT .* FROM lc_study_match_job WHERE uid=").WithArgs(matchJobTestUID, "fixture-request").WillReturnError(errors.New("database detail " + matchJobTestPassword))
	req := matchJobRequest{CID: 6546, RequestID: "fixture-request", Inputs: []matchJobInput{matchJobTestInput("fixture-account", "管理英语1")}}
	w := httptest.NewRecorder()
	postMatchOrderHandler(w, matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", matchJobTestUID, req))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected status=%d", w.Code)
	}
	matchJobTestAssertNoPassword(t, w.Body.String())
}

func TestMatchJobRetryResumesOnlyOwnedPausedJob(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE")).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=? FOR UPDATE")).
		WithArgs(matchJobTestUID, "own-paused-job").WillReturnRows(matchJobTestRows("own-paused-job", "request", "hash", "paused", 2))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_match_job SET status='queued',message='' WHERE id=?")).WithArgs("own-paused-job").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=?")).
		WithArgs(matchJobTestUID, "own-paused-job").WillReturnRows(matchJobTestRows("own-paused-job", "request", "hash", "queued", 2))
	w := httptest.NewRecorder()
	retryMatchJobHandler(w, matchJobTestRouteRequest(t, http.MethodPost, "/api/order/match_jobs/own-paused-job/retry?uid=99", "own-paused-job", matchJobTestUID))
	if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.status").String() != "queued" {
		t.Fatalf("owned paused job was not resumed: %s", w.Body.String())
	}
	matchJobTestAssertNoPassword(t, w.Body.String())
}
