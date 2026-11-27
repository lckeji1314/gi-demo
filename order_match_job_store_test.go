package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/shopspring/decimal"
)

func matchStoreFixture() (*matchJobClaim, matchJobProduct, matchAccountPayload, matchJobItem) {
	claim := &matchJobClaim{Slot: 2, Token: "lease-2", Job: matchJobRow{ID: "job-1", UID: 7, CID: 23, Total: 2, Status: "running"}, Account: matchAccountRow{ID: 15, JobID: "job-1", Attempts: 1}, CanQuery: true}
	product := matchJobProduct{Class: ClassCacheItem{Cid: 23, Name: "测试商品", Docking: "28", Noun: "4715", Fenlei: "4"}, UnitPrice: decimal.RequireFromString("0.8752")}
	payload := matchAccountPayload{School: "自动识别", Account: "fixture-user", Password: "fixture-secret", Courses: []matchAccountCourse{{Index: 0, Course: "管理英语1"}}}
	item := matchJobItem{Index: 0, Status: "matched", MatchedCourse: "管理英语1", MatchedKcid: "course-1", Similarity: 100}
	return claim, product, payload, item
}

func matchStoreJobRows(job matchJobRow) *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uid", "cid", "status", "total", "processed", "success_count", "failed_count", "total_cost"}).AddRow(job.ID, job.UID, job.CID, job.Status, job.Total, job.Processed, job.SuccessCnt, job.FailedCnt, job.TotalCost.String())
}

func expectMatchStoreLease(mock sqlmock.Sqlmock, claim *matchJobClaim) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE")).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT lease_token FROM lc_study_match_slot WHERE id=? AND lease_token=? AND lease_until>NOW(6) FOR UPDATE")).WithArgs(claim.Slot, claim.Token).WillReturnRows(sqlmock.NewRows([]string{"lease_token"}).AddRow(claim.Token))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT " + matchJobColumns + " FROM lc_study_match_job WHERE id=? FOR UPDATE")).WithArgs(claim.Job.ID).WillReturnRows(matchStoreJobRows(claim.Job))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT lease_token FROM lc_study_match_account WHERE id=? AND job_id=? AND status='running' AND lease_token=? AND lease_until>NOW(6) FOR UPDATE")).WithArgs(claim.Account.ID, claim.Job.ID, claim.Token).WillReturnRows(sqlmock.NewRows([]string{"lease_token"}).AddRow(claim.Token))
}

func expectMatchStoreItem(mock sqlmock.Sqlmock, claim *matchJobClaim, state string) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobItemColumns+" FROM lc_study_match_item WHERE job_id=? AND account_id=? AND row_index=? FOR UPDATE")).WithArgs(claim.Job.ID, claim.Account.ID, 0).WillReturnRows(sqlmock.NewRows([]string{"row_index", "status"}).AddRow(0, state))
}

func expectMatchStoreNotDuplicate(mock sqlmock.Sqlmock, product matchJobProduct, payload matchAccountPayload, result matchJobItem) {
	mock.ExpectQuery(regexp.QuoteMeta("SELECT oid FROM lc_study_order WHERE noun=? AND school=? AND `user`=? AND `pass`=? AND kcid=? AND kcname=? AND hid=?"+orderDuplicateActiveSQL+" LIMIT 1")).WithArgs(product.Class.Noun, payload.School, payload.Account, payload.Password, result.MatchedKcid, result.MatchedCourse, int64(28)).WillReturnRows(sqlmock.NewRows([]string{"oid"}))
}

func expectMatchStoreOrderInsert(mock sqlmock.Sqlmock, claim *matchJobClaim, product matchJobProduct, payload matchAccountPayload, result matchJobItem) *sqlmock.ExpectedExec {
	return mock.ExpectExec(regexp.QuoteMeta("INSERT INTO lc_study_order (oid,uid,cid,fenlei,hid,ptname,school,`user`,`pass`,kcid,kcname,cost,noun,addtime,dockstatus,remarks,ddremark) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(),?,?,?)")).WithArgs(sqlmock.AnyArg(), claim.Job.UID, claim.Job.CID, int64(4), int64(28), product.Class.Name, payload.School, payload.Account, payload.Password, result.MatchedKcid, result.MatchedCourse, "0.8752", product.Class.Noun, "0", "", "")
}

func TestMatchStoreSuccessCommitsOrderDebitLedgerAndResultTogether(t *testing.T) {
	mock := xtTestDB(t)
	claim, product, payload, result := matchStoreFixture()
	mock.ExpectBegin()
	expectMatchStoreLease(mock, claim)
	expectMatchStoreItem(mock, claim, "pending")
	expectMatchStoreNotDuplicate(mock, product, payload, result)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(money,0) FROM lc_study_user WHERE uid=? FOR UPDATE")).WithArgs(claim.Job.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("10"))
	expectMatchStoreOrderInsert(mock, claim, product, payload, result).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_user SET money=money-? WHERE uid=? AND money>=?")).WithArgs("0.8752", claim.Job.UID, "0.8752").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(money,0) FROM lc_study_user WHERE uid=?")).WithArgs(claim.Job.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("9.1248"))
	mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs("匹配下单", sqlmock.AnyArg(), "-0.8752", "9.1248", claim.Job.UID).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE lc_study_match_item SET").WithArgs("success", result.MatchedCourse, result.MatchedKcid, 100, "下单成功", sqlmock.AnyArg(), claim.Job.ID, 0).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_job SET processed").WithArgs(1, 1, 0, "0.8752", "running", "", claim.Job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := commitMatchJobItem(context.Background(), claim, product, payload, result); err != nil {
		t.Fatal(err)
	}
}

func TestMatchStoreInfrastructureFailureRollsBackWithoutMarkingItemFailed(t *testing.T) {
	for _, boundary := range []string{"insert", "zero inserted", "debit", "zero debit", "ledger", "commit"} {
		t.Run(boundary, func(t *testing.T) {
			mock := xtTestDB(t)
			claim, product, payload, result := matchStoreFixture()
			mock.ExpectBegin()
			expectMatchStoreLease(mock, claim)
			expectMatchStoreItem(mock, claim, "pending")
			expectMatchStoreNotDuplicate(mock, product, payload, result)
			mock.ExpectQuery("SELECT COALESCE\\(money,0\\).*FOR UPDATE").WithArgs(claim.Job.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("10"))
			insert := expectMatchStoreOrderInsert(mock, claim, product, payload, result)
			if boundary == "insert" {
				insert.WillReturnError(errors.New("database unavailable"))
			} else if boundary == "zero inserted" {
				insert.WillReturnResult(sqlmock.NewResult(0, 0))
			} else {
				insert.WillReturnResult(sqlmock.NewResult(1, 1))
				debit := mock.ExpectExec("UPDATE lc_study_user SET money=money-").WithArgs("0.8752", claim.Job.UID, "0.8752")
				if boundary == "debit" {
					debit.WillReturnError(errors.New("write failed"))
				} else if boundary == "zero debit" {
					debit.WillReturnResult(sqlmock.NewResult(0, 0))
				} else {
					debit.WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectQuery("SELECT COALESCE\\(money,0\\)").WithArgs(claim.Job.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("9.1248"))
					ledger := mock.ExpectExec("INSERT INTO lc_study_logs")
					if boundary == "ledger" {
						ledger.WillReturnError(errors.New("ledger unavailable"))
					} else {
						ledger.WillReturnResult(sqlmock.NewResult(1, 1))
						mock.ExpectExec("UPDATE lc_study_match_item SET").WillReturnResult(sqlmock.NewResult(0, 1))
						mock.ExpectExec("UPDATE lc_study_match_job SET processed").WillReturnResult(sqlmock.NewResult(0, 1))
					}
				}
			}
			if boundary == "commit" {
				mock.ExpectCommit().WillReturnError(errors.New("commit reply lost"))
			} else {
				mock.ExpectRollback()
			}
			if err := commitMatchJobItem(context.Background(), claim, product, payload, result); err == nil {
				t.Fatal("infrastructure failure was reported as success")
			}
		})
	}
}

func TestMatchStoreReplayOfCommittedItemCannotChargeAgain(t *testing.T) {
	mock := xtTestDB(t)
	claim, product, payload, result := matchStoreFixture()
	mock.ExpectBegin()
	expectMatchStoreLease(mock, claim)
	expectMatchStoreItem(mock, claim, "success")
	mock.ExpectCommit()
	if err := commitMatchJobItem(context.Background(), claim, product, payload, result); err != nil {
		t.Fatal(err)
	}
}

func TestMatchStoreExpiredLeaseCannotInsertOrDebit(t *testing.T) {
	mock := xtTestDB(t)
	claim, product, payload, result := matchStoreFixture()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery("SELECT lease_token FROM lc_study_match_slot").WithArgs(claim.Slot, claim.Token).WillReturnRows(sqlmock.NewRows([]string{"lease_token"}))
	mock.ExpectRollback()
	if err := commitMatchJobItem(context.Background(), claim, product, payload, result); !errors.Is(err, errMatchJobLeaseLost) {
		t.Fatalf("expected fenced worker, got %v", err)
	}
}

func TestMatchStoreInsufficientBalancePausesWithoutConsumingPendingItem(t *testing.T) {
	mock := xtTestDB(t)
	claim, product, payload, result := matchStoreFixture()
	mock.ExpectBegin()
	expectMatchStoreLease(mock, claim)
	expectMatchStoreItem(mock, claim, "pending")
	expectMatchStoreNotDuplicate(mock, product, payload, result)
	mock.ExpectQuery("SELECT COALESCE\\(money,0\\).*FOR UPDATE").WithArgs(claim.Job.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("0.5"))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_match_job SET status='paused',message='余额不足，请充值后继续' WHERE id=?")).WithArgs(claim.Job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := commitMatchJobItem(context.Background(), claim, product, payload, result); !errors.Is(err, errMatchJobPaused) {
		t.Fatalf("expected paused job, got %v", err)
	}
}

func TestMatchStoreNormalizesMissingAndSensitiveOutcome(t *testing.T) {
	_, _, payload, _ := matchStoreFixture()
	outcome := normalizeMatchJobOutcome(payload, matchAccountOutcome{Message: "失败 " + payload.Password})
	if len(outcome.Items) != 1 || outcome.Items[0].Status != "failed" || strings.Contains(outcome.Items[0].Msg, payload.Password) {
		t.Fatal("unsafe or incomplete persisted outcome")
	}
	outcome = normalizeMatchJobOutcome(payload, matchAccountOutcome{})
	if len(outcome.Items) != 1 || outcome.Items[0].Msg != "查课结果不完整" {
		t.Fatal("missing course was not made terminal")
	}
}

func TestMatchStoreAllGlobalSlotsBusyDoesNotClaimAccount(t *testing.T) {
	mock := xtTestDB(t)
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT id FROM lc_study_match_slot WHERE id<=? AND (lease_until IS NULL OR lease_until<=NOW(6)) ORDER BY id LIMIT 1")).WithArgs(10).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()
	claim, err := claimNextMatchJobAccount(context.Background())
	if err != nil || claim != nil {
		t.Fatalf("busy global pool claimed work: %#v %v", claim, err)
	}
}

func TestMatchStoreClaimUsesOldestJobAndPreservesAttemptCap(t *testing.T) {
	for _, tc := range []struct {
		name         string
		attempts     int
		outcome      string
		wantAttempts int
		canQuery     bool
	}{
		{"first", 0, "", 1, true}, {"fourth", 3, "", 4, true}, {"expired fourth lease", 4, "", 4, false}, {"saved query result", 2, `{"Items":[]}`, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			fixture, _, _, _ := matchStoreFixture()
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
			mock.ExpectQuery("SELECT id FROM lc_study_match_slot WHERE id<=").WithArgs(10).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(2))
			mock.ExpectQuery("SELECT .* FROM lc_study_match_job j WHERE .* ORDER BY j.last_dispatched_at,j.id LIMIT 1 FOR UPDATE").WillReturnRows(matchStoreJobRows(fixture.Job))
			mock.ExpectQuery("SELECT id,job_id,payload,attempts,lease_token,outcome_json FROM lc_study_match_account").WithArgs(fixture.Job.ID).WillReturnRows(sqlmock.NewRows([]string{"id", "job_id", "payload", "attempts", "lease_token", "outcome_json"}).AddRow(15, fixture.Job.ID, "encrypted-fixture", tc.attempts, "old-token", tc.outcome))
			mock.ExpectExec("UPDATE lc_study_match_slot SET lease_token").WithArgs(sqlmock.AnyArg(), 2).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE lc_study_match_account SET status='running'").WithArgs(tc.wantAttempts, sqlmock.AnyArg(), int64(15)).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE lc_study_match_job SET status='running',message='',last_dispatched_at=NOW").WithArgs(fixture.Job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			claim, err := claimNextMatchJobAccount(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if claim.Account.Attempts != tc.wantAttempts || claim.CanQuery != tc.canQuery || claim.Token == "old-token" || claim.Slot != 2 {
				t.Fatalf("unexpected claim %#v", claim)
			}
		})
	}
}

func TestMatchStoreRetryReleasesSlotAndPersistsDelayedAttempt(t *testing.T) {
	mock := xtTestDB(t)
	claim, _, _, _ := matchStoreFixture()
	mock.ExpectBegin()
	expectMatchStoreLease(mock, claim)
	mock.ExpectExec("UPDATE lc_study_match_account SET status=").WithArgs("retry", "查询超时", sqlmock.AnyArg(), claim.Account.ID, claim.Token).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_job SET message=").WithArgs("查询超时", claim.Job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_slot SET lease_token='',lease_until=NULL").WithArgs(claim.Slot, claim.Token).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := retryMatchJobAccount(context.Background(), claim, "查询超时"); err != nil {
		t.Fatal(err)
	}
	for attempt, base := range []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second} {
		delay := matchJobRetryDelay(attempt + 1)
		if delay < base || delay > base+500*time.Millisecond {
			t.Fatalf("unexpected retry delay %v", delay)
		}
	}
}

func TestMatchStoreRetryTerminalJobReleasesOnlyResetAccountLeases(t *testing.T) {
	mock := xtTestDB(t)
	claim, _, _, _ := matchStoreFixture()
	job := claim.Job
	job.Status, job.Processed, job.SuccessCnt, job.FailedCnt = "completed", 2, 1, 1
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=? FOR UPDATE")).WithArgs(job.UID, job.ID).WillReturnRows(matchStoreJobRows(job))
	mock.ExpectExec(regexp.QuoteMeta("UPDATE lc_study_match_slot s JOIN lc_study_match_account a ON s.lease_token=a.lease_token SET s.lease_token='',s.lease_until=NULL WHERE a.job_id=? AND a.lease_token<>'' AND EXISTS (SELECT 1 FROM lc_study_match_item i WHERE i.account_id=a.id AND i.status='failed')")).WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_account a SET .*i.status='failed'").WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_item SET .*status='failed'").WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lc_study_match_job SET status='queued',processed=processed-failed_count").WithArgs(job.ID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := retryMatchJob(context.Background(), job.UID, job.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMatchStoreInvalidFrozenPriceCannotInsertOrDebit(t *testing.T) {
	for _, price := range []string{"0", "-1", "0.87521", "1000000"} {
		t.Run(price, func(t *testing.T) {
			mock := xtTestDB(t)
			claim, product, payload, result := matchStoreFixture()
			product.UnitPrice = decimal.RequireFromString(price)
			mock.ExpectBegin()
			expectMatchStoreLease(mock, claim)
			expectMatchStoreItem(mock, claim, "pending")
			mock.ExpectRollback()
			if err := commitMatchJobItem(context.Background(), claim, product, payload, result); err == nil {
				t.Fatal("invalid frozen price was accepted")
			}
		})
	}
}
