package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// 独立临时 MySQL/MariaDB 的真实事务验收。默认跳过，绝不使用项目 .env。
// MATCH_JOB_INTEGRATION_DSN 必须指向本机隔离实例，数据库由测试单独创建。
func matchJobIntegrationDB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("MATCH_JOB_INTEGRATION_DSN")
	if dsn == "" {
		t.Skip("set MATCH_JOB_INTEGRATION_DSN for isolated MariaDB integration checks")
	}
	if !strings.Contains(dsn, "tcp(127.0.0.1:33318)") && !strings.Contains(dsn, "tcp(127.0.0.1:33319)") {
		t.Fatal("integration DSN must use the isolated localhost port 33318 or 33319")
	}
	conn, err := sqlx.Connect("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	var dataDir string
	if err := conn.Get(&dataDir, "SELECT @@datadir"); err != nil {
		t.Fatal(err)
	}
	normalizedDir := strings.ReplaceAll(dataDir, "\\", "/")
	if !strings.Contains(normalizedDir, "codex-match-async-integration-20261124/data") && !strings.Contains(normalizedDir, "codex-match-mysql57-diagnosis/data") {
		t.Fatal("unexpected database instance")
	}
	databaseName := "match_job_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := conn.Exec("CREATE DATABASE " + databaseName + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	baseDSN := strings.SplitN(dsn, "/?", 2)[0]
	if strings.Contains(baseDSN, "?") || !strings.HasSuffix(baseDSN, ")") {
		t.Fatal("integration DSN must omit database and use /?parseTime=true")
	}
	testConn, err := sqlx.Connect("mysql", baseDSN+"/"+databaseName+"?parseTime=true&loc=Local")
	if err != nil {
		t.Fatal(err)
	}
	previousDB, previousKey := db, huoyuanAesKey
	db = &loggedDB{DB: testConn}
	_ = InitHuoyuanAesKey("match-job-integration-fixture-key")
	t.Cleanup(func() {
		db = previousDB
		huoyuanAesKey = previousKey
		_ = testConn.Close()
		_, _ = conn.Exec("DROP DATABASE " + databaseName)
		_ = conn.Close()
	})
	if err := ensureMatchJobSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE lc_study_user(uid BIGINT PRIMARY KEY,money DECIMAL(16,4) NOT NULL)",
		"INSERT INTO lc_study_user VALUES(42,10000),(43,10000)",
		"CREATE TABLE lc_study_order(oid CHAR(20) PRIMARY KEY,uid BIGINT,cid BIGINT,fenlei BIGINT,hid BIGINT,ptname VARCHAR(255),school VARCHAR(255),`user` VARCHAR(255),`pass` VARCHAR(255),kcid TEXT,kcname VARCHAR(255),cost DECIMAL(10,4),noun VARCHAR(255),addtime DATETIME,dockstatus VARCHAR(10),remarks TEXT NOT NULL,ddremark VARCHAR(1000) NOT NULL DEFAULT '') ENGINE=InnoDB DEFAULT CHARSET=utf8mb4",
		"CREATE TABLE lc_study_logs(id BIGINT AUTO_INCREMENT PRIMARY KEY,title VARCHAR(255),content TEXT,operation_time DATETIME,consume_amount DECIMAL(16,4),remaining_amount DECIMAL(16,4),uid BIGINT) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4",
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMatchJobIntegrationConcurrentEmptyQueueDoesNotDeadlock(t *testing.T) {
	matchJobIntegrationDB(t)
	for round := 0; round < 3; round++ {
		start := make(chan struct{})
		errors := make(chan error, 10)
		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				claim, err := claimNextMatchJobAccount(ctx)
				if err != nil {
					errors <- err
				} else if claim != nil {
					errors <- fmt.Errorf("empty queue unexpectedly claimed work")
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errors)
		for err := range errors {
			t.Errorf("empty queue round %d: %v", round+1, err)
		}
	}
}

func matchJobIntegrationCreate(t *testing.T, count int, uid int64, accountPrefix string) (matchJobRow, matchJobRequest, matchJobProduct) {
	t.Helper()
	req := matchJobRequest{CID: 6546, RequestID: uuid.NewString()}
	for i := 0; i < count; i++ {
		req.Inputs = append(req.Inputs, matchJobInput{School: "自动识别", Account: fmt.Sprintf("%s-%d", accountPrefix, i), Password: "fixture-password", Course: "fixture course"})
	}
	groups, hash, err := prepareMatchJobRequest(&req)
	if err != nil {
		t.Fatal(err)
	}
	for i := range groups {
		raw, _ := json.Marshal(groups[i].Payload)
		groups[i].EncryptedPayload, err = huoyuanEncrypt(string(raw))
		if err != nil {
			t.Fatal(err)
		}
	}
	product := matchJobProduct{Class: ClassCacheItem{Cid: 6546, Status: 1, Name: "fixture product", Queryplat: "28", Docking: "28", Noun: "4715", Getnoun: "4715"}, UnitPrice: decimal.RequireFromString("0.8752")}
	job, err := createMatchJob(context.Background(), uid, req, product, groups, hash)
	if err != nil {
		t.Fatal(err)
	}
	return job, req, product
}

func matchJobIntegrationClaim(t *testing.T) *matchJobClaim {
	t.Helper()
	c, err := claimNextMatchJobAccount(context.Background())
	if err != nil || c == nil {
		t.Fatalf("claim: %v / %#v", err, c)
	}
	return c
}

func matchJobIntegrationPayload(t *testing.T, c *matchJobClaim) matchAccountPayload {
	t.Helper()
	raw, err := huoyuanDecrypt(c.Account.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var p matchAccountPayload
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMatchJobIntegrationBulkAcceptanceAndIdempotency(t *testing.T) {
	matchJobIntegrationDB(t)
	started := time.Now()
	job, req, product := matchJobIntegrationCreate(t, 2001, 42, "bulk")
	t.Logf("2001 rows accepted and persisted in %s", time.Since(started))
	if job.Total != 2001 || job.Processed != 0 || job.Status != "queued" {
		t.Fatalf("unexpected job %#v", job)
	}
	var orders, logs, groups int
	_ = db.Get(&orders, "SELECT COUNT(*) FROM lc_study_order")
	_ = db.Get(&logs, "SELECT COUNT(*) FROM lc_study_logs")
	_ = db.Get(&groups, "SELECT COUNT(*) FROM lc_study_match_account")
	if orders != 0 || logs != 0 || groups != 2001 {
		t.Fatalf("submit performed work or lost groups: %d %d %d", orders, logs, groups)
	}
	again, err := createMatchJob(context.Background(), 42, req, product, nil, job.PayloadHash)
	if err != nil || again.ID != job.ID {
		t.Fatalf("idempotent retry %v %#v", err, again)
	}
	_, err = createMatchJob(context.Background(), 42, req, product, nil, "different")
	if !errors.Is(err, errMatchJobRequestConflict) {
		t.Fatalf("changed payload accepted: %v", err)
	}
	if _, err := getMatchJob(context.Background(), 43, job.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("ownership: %v", err)
	}
	items, total, err := getMatchJobItems(context.Background(), 42, job.ID, 2, 50, "")
	if err != nil || total != 2001 || len(items) != 50 || items[0].Index != 50 {
		t.Fatalf("pagination: %v %#v", err, items)
	}
}

func TestMatchJobIntegrationFailedFilterAcrossOriginalPages(t *testing.T) {
	matchJobIntegrationDB(t)
	job, _, _ := matchJobIntegrationCreate(t, 120, 42, "failed-filter")
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_match_item SET status='success' WHERE job_id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_match_item SET status='failed',message='fixture failure' WHERE job_id=? AND row_index IN (53,87,119)", job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_match_job SET status='completed',processed=120,success_count=117,failed_count=3 WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		page int
		want []int
	}{{1, []int{53, 87}}, {2, []int{119}}, {3, []int{}}} {
		w := httptest.NewRecorder()
		getMatchJobHandler(w, matchJobTestRouteRequest(t, http.MethodGet, fmt.Sprintf("/api/order/match_jobs/%s?status=failed&page=%d&pageSize=2", job.ID, tc.page), job.ID, 42))
		response := gjson.Parse(w.Body.String())
		if w.Code != http.StatusOK || response.Get("data.total").Int() != 3 || response.Get("data.job.total").Int() != 120 || response.Get("data.job.successCnt").Int() != 117 || response.Get("data.job.failedCnt").Int() != 3 {
			t.Fatalf("wrong filtered detail: %s", w.Body.String())
		}
		items := response.Get("data.results").Array()
		if len(items) != len(tc.want) {
			t.Fatalf("page %d returned wrong item count: %s", tc.page, w.Body.String())
		}
		for i, item := range items {
			if item.Get("index").Int() != int64(tc.want[i]) || item.Get("status").String() != "failed" {
				t.Fatalf("filter occurred after pagination: %s", w.Body.String())
			}
		}
	}
	items, total, err := getMatchJobItems(ctx, 42, job.ID, 1, 50, "")
	if err != nil || total != 120 || len(items) != 50 || items[0].Index != 0 || items[0].Status != "success" {
		t.Fatalf("unfiltered list changed: total=%d count=%d err=%v", total, len(items), err)
	}
	if _, _, err := getMatchJobItems(ctx, 43, job.ID, 1, 50, "failed"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("filtered list leaked other user's task: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE lc_study_match_item SET status='success' WHERE job_id=? AND status='failed'", job.ID); err != nil {
		t.Fatal(err)
	}
	items, total, err = getMatchJobItems(ctx, 42, job.ID, 1, 50, "failed")
	if err != nil || total != 0 || len(items) != 0 {
		t.Fatalf("empty failure list fell back to all rows: total=%d count=%d err=%v", total, len(items), err)
	}
}

func TestMatchJobIntegrationGlobalSlotsFairnessAndLeaseRecovery(t *testing.T) {
	matchJobIntegrationDB(t)
	one, _, _ := matchJobIntegrationCreate(t, 15, 42, "one")
	two, _, _ := matchJobIntegrationCreate(t, 15, 43, "two")
	var wg sync.WaitGroup
	claims := make(chan *matchJobClaim, 15)
	errs := make(chan error, 15)
	for i := 0; i < 15; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := claimNextMatchJobAccount(context.Background())
			if err != nil {
				errs <- err
			}
			if c != nil {
				claims <- c
			}
		}()
	}
	wg.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(claims) != 10 {
		t.Fatalf("global claims=%d want 10", len(claims))
	}
	counts := map[string]int{}
	var expired *matchJobClaim
	for c := range claims {
		counts[c.Job.ID]++
		expired = c
	}
	if counts[one.ID] < 4 || counts[two.ID] < 4 {
		t.Fatalf("jobs not fairly interleaved: %v", counts)
	}
	if _, err := db.Exec("UPDATE lc_study_match_slot SET lease_until=DATE_SUB(NOW(6),INTERVAL 1 SECOND) WHERE id=?", expired.Slot); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE lc_study_match_account SET lease_until=DATE_SUB(NOW(6),INTERVAL 1 SECOND) WHERE id=?", expired.Account.ID); err != nil {
		t.Fatal(err)
	}
	// 无论新的领取落在哪个账号，过期 token 均不可提交。
	_ = matchJobIntegrationClaim(t)
	err := saveMatchJobOutcome(context.Background(), expired, matchAccountOutcome{})
	if !errors.Is(err, errMatchJobLeaseLost) {
		t.Fatalf("stale lease accepted: %v", err)
	}
}

func TestMatchJobIntegrationAtomicChargeAndResume(t *testing.T) {
	matchJobIntegrationDB(t)
	job, _, product := matchJobIntegrationCreate(t, 1, 42, "atomic")
	claim := matchJobIntegrationClaim(t)
	payload := matchJobIntegrationPayload(t, claim)
	item := matchJobItem{Index: 0, Status: "matched", MatchedCourse: "fixture course", MatchedKcid: "", Similarity: 100}
	// 资金日志写失败必须把订单、扣款、进度全部回滚。
	if _, err := db.Exec("CREATE TRIGGER fail_match_ledger BEFORE INSERT ON lc_study_logs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture ledger failure'"); err != nil {
		t.Fatal(err)
	}
	if err := commitMatchJobItem(context.Background(), claim, product, payload, item); err == nil {
		t.Fatal("ledger failure ignored")
	}
	var count int
	_ = db.Get(&count, "SELECT COUNT(*) FROM lc_study_order")
	if count != 0 {
		t.Fatal("order survived ledger rollback")
	}
	var money string
	_ = db.Get(&money, "SELECT money FROM lc_study_user WHERE uid=42")
	if money != "10000.0000" {
		t.Fatalf("balance changed %s", money)
	}
	if _, err := db.Exec("DROP TRIGGER fail_match_ledger"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE lc_study_user SET money=0 WHERE uid=42"); err != nil {
		t.Fatal(err)
	}
	if err := commitMatchJobItem(context.Background(), claim, product, payload, item); !errors.Is(err, errMatchJobPaused) {
		t.Fatalf("no balance did not pause: %v", err)
	}
	paused, _ := getMatchJob(context.Background(), 42, job.ID)
	if paused.Status != "paused" || paused.Processed != 0 {
		t.Fatalf("bad pause %#v", paused)
	}
	if _, err := db.Exec("UPDATE lc_study_user SET money=10 WHERE uid=42"); err != nil {
		t.Fatal(err)
	}
	if err := retryMatchJob(context.Background(), 42, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := commitMatchJobItem(context.Background(), claim, product, payload, item); err != nil {
		t.Fatal(err)
	}
	// 模拟结果丢失后重复交付，同一明细只能有一次扣款。
	if err := commitMatchJobItem(context.Background(), claim, product, payload, item); err != nil {
		t.Fatal(err)
	}
	_ = db.Get(&count, "SELECT COUNT(*) FROM lc_study_order WHERE remarks=''")
	if count != 1 {
		t.Fatalf("created %d orders", count)
	}
	_ = db.Get(&money, "SELECT money FROM lc_study_user WHERE uid=42")
	if money != "9.1248" {
		t.Fatalf("wrong debit %s", money)
	}
	finished, _ := getMatchJob(context.Background(), 42, job.ID)
	if finished.SuccessCnt != 1 || finished.Processed != 1 || finished.Status != "completed" || finished.TotalCost.String() != "0.8752" {
		t.Fatalf("bad completion %#v", finished)
	}
}

func TestMatchJobIntegrationStoredOutcomeResumesInChunks(t *testing.T) {
	matchJobIntegrationDB(t)
	job, _, _ := matchJobIntegrationCreate(t, 1, 42, "resume")
	// 使用同账号 30 门课程，验证重启后的已保存结果分段处理。
	claim := matchJobIntegrationClaim(t)
	payload := matchJobIntegrationPayload(t, claim)
	payload.Courses = nil
	outcome := matchAccountOutcome{}
	if _, err := db.Exec("DELETE FROM lc_study_match_item WHERE job_id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		course := fmt.Sprintf("fixture course %02d", i)
		payload.Courses = append(payload.Courses, matchAccountCourse{Index: i, Course: course})
		outcome.Items = append(outcome.Items, matchJobItem{Index: i, Status: "matched", MatchedCourse: course, Similarity: 100})
		if _, err := db.Exec("INSERT INTO lc_study_match_item(job_id,account_id,row_index,school,account,input_course,matched_kcid) VALUES(?,?,?,?,?,?,?)", job.ID, claim.Account.ID, i, payload.School, payload.Account, course, ""); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(payload)
	encrypted, err := huoyuanEncrypt(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE lc_study_match_account SET payload=? WHERE id=?", encrypted, claim.Account.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE lc_study_match_job SET total=30 WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	if err := saveMatchJobOutcome(context.Background(), claim, normalizeMatchJobOutcome(payload, outcome)); err != nil {
		t.Fatal(err)
	}
	// 模拟进程退出，数据库租约过期后另一实例领取，不能重查或重扣。
	if _, err := db.Exec("UPDATE lc_study_match_slot SET lease_until=DATE_SUB(NOW(6),INTERVAL 1 SECOND) WHERE id=?", claim.Slot); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE lc_study_match_account SET lease_until=DATE_SUB(NOW(6),INTERVAL 1 SECOND) WHERE id=?", claim.Account.ID); err != nil {
		t.Fatal(err)
	}
	recovered := matchJobIntegrationClaim(t)
	if recovered.CanQuery || recovered.OutcomeJSON == "" {
		t.Fatal("stored outcome did not survive recovery")
	}
	processMatchJobClaim(context.Background(), recovered)
	partial, err := getMatchJob(context.Background(), 42, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if partial.SuccessCnt != 25 || partial.Processed != 25 {
		t.Fatalf("chunk did not stop at 25: %#v", partial)
	}
	next := matchJobIntegrationClaim(t)
	if next.CanQuery {
		t.Fatal("second chunk queried again")
	}
	processMatchJobClaim(context.Background(), next)
	finished, err := getMatchJob(context.Background(), 42, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.SuccessCnt != 30 || finished.Status != "completed" || finished.TotalCost.String() != "26.256" {
		t.Fatalf("wrong resumed totals %#v", finished)
	}
	var count int
	_ = db.Get(&count, "SELECT COUNT(*) FROM lc_study_logs")
	if count != 30 {
		t.Fatalf("ledger count=%d", count)
	}
}

func TestMatchJobIntegrationRetryOnlyFailedItemsAndAttemptLimit(t *testing.T) {
	matchJobIntegrationDB(t)
	job, _, product := matchJobIntegrationCreate(t, 2, 42, "retry")
	first := matchJobIntegrationClaim(t)
	payload := matchJobIntegrationPayload(t, first)
	index := payload.Courses[0].Index
	if err := commitMatchJobItem(context.Background(), first, product, payload, matchJobItem{Index: index, Status: "matched", MatchedCourse: "fixture course", Similarity: 100}); err != nil {
		t.Fatal(err)
	}
	if err := finishMatchJobAccount(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	second := matchJobIntegrationClaim(t)
	if err := retryMatchJobAccount(context.Background(), second, "查课超时"); err != nil {
		t.Fatal(err)
	}
	if c, err := claimNextMatchJobAccount(context.Background()); err != nil || c != nil {
		t.Fatalf("retry was not delayed: %v %#v", err, c)
	}
	// 模拟第四次调用进程崩溃，恢复时不得发出第五次查课。
	if _, err := db.Exec("UPDATE lc_study_match_account SET attempts=4,next_attempt_at=NOW(6) WHERE id=?", second.Account.ID); err != nil {
		t.Fatal(err)
	}
	exhausted := matchJobIntegrationClaim(t)
	if exhausted.CanQuery {
		t.Fatal("fifth attempt permitted")
	}
	processMatchJobClaim(context.Background(), exhausted)
	finished, _ := getMatchJob(context.Background(), 42, job.ID)
	if finished.SuccessCnt != 1 || finished.FailedCnt != 1 || finished.Processed != 2 {
		t.Fatalf("unexpected totals %#v", finished)
	}
	if err := retryMatchJob(context.Background(), 42, job.ID); err != nil {
		t.Fatal(err)
	}
	retrying, _ := getMatchJob(context.Background(), 42, job.ID)
	if retrying.SuccessCnt != 1 || retrying.Processed != 1 || retrying.FailedCnt != 0 {
		t.Fatalf("retry changed successes %#v", retrying)
	}
	manual := matchJobIntegrationClaim(t)
	if manual.Account.ID != second.Account.ID || manual.Account.Attempts != 1 || !manual.CanQuery {
		t.Fatalf("wrong manual retry %#v", manual)
	}
	var count int
	_ = db.Get(&count, "SELECT COUNT(*) FROM lc_study_order")
	if count != 1 {
		t.Fatal("retry duplicated committed order")
	}
}

func TestMatchJobIntegrationSchedulerContinuesAfterSubmitDisconnects(t *testing.T) {
	matchJobIntegrationDB(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"code":1,"data":[{"id":"course-1","name":"管理英语1"}]}`))
	}))
	defer upstream.Close()
	matchJobTestCaches(t, upstream.URL, 1000)
	inputs := make([]matchJobInput, 25)
	for i := range inputs {
		inputs[i] = matchJobInput{School: "自动识别", Account: fmt.Sprintf("background-%d", i), Password: "fixture-password", Course: "管理英语1"}
	}
	r := matchJobTestRequest(t, http.MethodPost, "/api/order/match_create", 42, matchJobRequest{CID: 6546, RequestID: "disconnect-fixture", Inputs: inputs})
	ctx, cancel := context.WithCancel(r.Context())
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	postMatchOrderHandler(w, r)
	cancel()
	id := gjson.Get(w.Body.String(), "data.jobId").String()
	if w.Code != 200 || id == "" || calls.Load() != 0 {
		t.Fatalf("submit was not asynchronous: status=%d calls=%d", w.Code, calls.Load())
	}
	StartMatchJobScheduler()
	defer StopMatchJobScheduler()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		job, err := getMatchJob(context.Background(), 42, id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Processed == 25 {
			if job.SuccessCnt != 25 || job.TotalCost.String() != "21.88" || calls.Load() != 25 {
				t.Fatalf("incorrect finished task %#v calls=%d", job, calls.Load())
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("background task did not finish after request context was cancelled")
}

func TestMatchJobIntegrationManualRetryReleasesOldSlot(t *testing.T) {
	matchJobIntegrationDB(t)
	job, _, product := matchJobIntegrationCreate(t, 1, 42, "slot")
	claim := matchJobIntegrationClaim(t)
	payload := matchJobIntegrationPayload(t, claim)
	if err := commitMatchJobItem(context.Background(), claim, product, payload, matchJobItem{Index: 0, Status: "failed", Msg: "fixture query failure"}); err != nil {
		t.Fatal(err)
	}
	// 最后一条已提交，旧 worker 尚未来得及释放其槽位。
	if err := retryMatchJob(context.Background(), 42, job.ID); err != nil {
		t.Fatal(err)
	}
	var slots int
	if err := db.Get(&slots, "SELECT COUNT(*) FROM lc_study_match_slot WHERE lease_until>NOW(6)"); err != nil {
		t.Fatal(err)
	}
	if slots != 0 {
		t.Fatalf("manual retry leaked %d old slots", slots)
	}
	if err := finishMatchJobAccount(context.Background(), claim); !errors.Is(err, errMatchJobLeaseLost) {
		t.Fatalf("old worker retained ownership: %v", err)
	}
	newClaim := matchJobIntegrationClaim(t)
	if newClaim.Token == claim.Token {
		t.Fatal("retry reused expired ownership")
	}
}
