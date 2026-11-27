package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

var errMatchJobLeaseLost = errors.New("任务处理租约已失效")
var errMatchJobPaused = errors.New("任务已暂停")

type matchJobClaim struct {
	Slot        int
	Token       string
	Job         matchJobRow
	Account     matchAccountRow
	OutcomeJSON string
	CanQuery    bool
}

type matchJobClaimAccount struct {
	matchAccountRow
	OutcomeJSON string `db:"outcome_json"`
}

var matchJobScheduler struct {
	sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func StartMatchJobScheduler() {
	matchJobScheduler.Lock()
	defer matchJobScheduler.Unlock()
	if matchJobScheduler.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	matchJobScheduler.cancel = cancel
	matchJobScheduler.done = make(chan struct{})
	done := matchJobScheduler.done
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		for i := 0; i < matchJobConcurrency; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); matchJobWorkerLoop(ctx) }()
		}
		wg.Wait()
	}()
}

func StopMatchJobScheduler() {
	matchJobScheduler.Lock()
	defer matchJobScheduler.Unlock()
	if matchJobScheduler.cancel == nil {
		return
	}
	matchJobScheduler.cancel()
	<-matchJobScheduler.done
	matchJobScheduler.cancel = nil
	matchJobScheduler.done = nil
}

func matchJobWorkerLoop(ctx context.Context) {
	for ctx.Err() == nil {
		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		claim, err := claimNextMatchJobAccount(claimCtx)
		cancel()
		if err != nil || claim == nil {
			if err != nil && ctx.Err() == nil {
				log.Print("[match-job] 领取任务失败，稍后自动恢复")
			}
			if !sleepWithContext(ctx, time.Second) {
				return
			}
			continue
		}
		processMatchJobClaim(ctx, claim)
	}
}

// 所有实例用槽 1 的行锁串行分配租约。门闩仅持有一个短事务，不跨上游请求。
func lockMatchJobDispatch(ctx context.Context, tx *sqlx.Tx) error {
	var id int
	return tx.GetContext(ctx, &id, "SELECT id FROM lc_study_match_slot WHERE id=1 FOR UPDATE")
}

func claimNextMatchJobAccount(ctx context.Context) (*matchJobClaim, error) {
	var claim *matchJobClaim
	err := matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		if err := lockMatchJobDispatch(ctx, tx); err != nil {
			return err
		}
		var slot int
		// 已持有统一调度锁；再次范围加锁会在 MySQL 5.7 上与排队线程形成锁升级死锁。
		if err := tx.GetContext(ctx, &slot, "SELECT id FROM lc_study_match_slot WHERE id<=? AND (lease_until IS NULL OR lease_until<=NOW(6)) ORDER BY id LIMIT 1", matchJobConcurrency); err != nil {
			return err
		}
		var job matchJobRow
		ready := `((a.status IN ('pending','retry','matched') AND a.next_attempt_at<=NOW(6)) OR (a.status='running' AND a.lease_until<=NOW(6)))`
		if err := tx.GetContext(ctx, &job, "SELECT "+matchJobColumns+` FROM lc_study_match_job j WHERE j.status IN ('queued','running') AND EXISTS (SELECT 1 FROM lc_study_match_account a WHERE a.job_id=j.id AND `+ready+`) ORDER BY j.last_dispatched_at,j.id LIMIT 1 FOR UPDATE`); err != nil {
			return err
		}
		var account matchJobClaimAccount
		if err := tx.GetContext(ctx, &account, `SELECT id,job_id,payload,attempts,lease_token,outcome_json FROM lc_study_match_account a WHERE a.job_id=? AND `+ready+` ORDER BY a.id LIMIT 1 FOR UPDATE`, job.ID); err != nil {
			return err
		}
		token := uuid.NewString()
		attempts := account.Attempts
		canQuery := account.OutcomeJSON == "" && attempts < 4
		if canQuery {
			attempts++
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_match_slot SET lease_token=?,lease_until=DATE_ADD(NOW(6),INTERVAL 120 SECOND) WHERE id=?", token, slot); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_match_account SET status='running',attempts=?,lease_token=?,lease_until=DATE_ADD(NOW(6),INTERVAL 120 SECOND) WHERE id=?", attempts, token, account.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_match_job SET status='running',message='',last_dispatched_at=NOW(6) WHERE id=?", job.ID); err != nil {
			return err
		}
		account.Attempts, account.LeaseToken = attempts, token
		claim = &matchJobClaim{Slot: slot, Token: token, Job: job, Account: account.matchAccountRow, OutcomeJSON: account.OutcomeJSON, CanQuery: canQuery}
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return claim, nil
}

// 锁顺序始终为分配门闩、实际槽、任务、账号；旧 token 或过期租约不能落单。
func lockMatchJobClaim(ctx context.Context, tx *sqlx.Tx, claim *matchJobClaim) (matchJobRow, error) {
	var job matchJobRow
	if err := lockMatchJobDispatch(ctx, tx); err != nil {
		return job, err
	}
	var token string
	err := tx.GetContext(ctx, &token, "SELECT lease_token FROM lc_study_match_slot WHERE id=? AND lease_token=? AND lease_until>NOW(6) FOR UPDATE", claim.Slot, claim.Token)
	if errors.Is(err, sql.ErrNoRows) {
		return job, errMatchJobLeaseLost
	}
	if err != nil {
		return job, err
	}
	if err = tx.GetContext(ctx, &job, "SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE id=? FOR UPDATE", claim.Job.ID); err != nil {
		return job, err
	}
	err = tx.GetContext(ctx, &token, "SELECT lease_token FROM lc_study_match_account WHERE id=? AND job_id=? AND status='running' AND lease_token=? AND lease_until>NOW(6) FOR UPDATE", claim.Account.ID, claim.Job.ID, claim.Token)
	if errors.Is(err, sql.ErrNoRows) {
		return job, errMatchJobLeaseLost
	}
	return job, err
}

func processMatchJobClaim(parent context.Context, claim *matchJobClaim) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
	defer cancel()
	defer func() {
		if recover() != nil {
			log.Printf("[match-job] 处理任务异常，等待租约恢复 job=%s", claim.Job.ID)
		}
	}()
	var product matchJobProduct
	var payload matchAccountPayload
	raw, err := huoyuanDecrypt(claim.Account.Payload)
	if err != nil || json.Unmarshal([]byte(claim.Job.ProductJSON), &product) != nil || json.Unmarshal([]byte(raw), &payload) != nil {
		deferMatchJobClaim(claim, "任务资料读取失败，等待后台恢复")
		return
	}
	var outcome matchAccountOutcome
	if claim.OutcomeJSON != "" {
		if json.Unmarshal([]byte(claim.OutcomeJSON), &outcome) != nil {
			deferMatchJobClaim(claim, "查课结果读取失败，等待后台恢复")
			return
		}
	} else {
		if claim.CanQuery {
			outcome = queryMatchJobAccount(ctx, product, payload)
		} else {
			outcome = matchAccountOutcome{Message: "查课尝试次数已达上限，请手动重试失败项"}
		}
		if ctx.Err() != nil {
			deferMatchJobClaim(claim, "请求中断，等待后台恢复")
			return
		}
		if outcome.Message != "" && outcome.Retryable && claim.Account.Attempts < 4 {
			if err := retryMatchJobAccount(ctx, claim, matchJobPublicMessage(outcome.Message, payload.Password)); err != nil {
				deferMatchJobClaim(claim, "任务状态保存失败，等待后台恢复")
			}
			return
		}
		// 只持久化展示结果；账号密码留在原加密 payload，不复制到 outcome。
		outcome = normalizeMatchJobOutcome(payload, outcome)
		if err := saveMatchJobOutcome(ctx, claim, outcome); err != nil {
			deferMatchJobClaim(claim, "查课结果保存失败，等待后台恢复")
			return
		}
	}
	byIndex := make(map[int]matchJobItem, len(outcome.Items))
	for _, item := range outcome.Items {
		byIndex[item.Index] = item
	}
	var indexes []int
	if err := db.SelectContext(ctx, &indexes, "SELECT row_index FROM lc_study_match_item WHERE job_id=? AND account_id=? AND status='pending' ORDER BY row_index LIMIT 25", claim.Job.ID, claim.Account.ID); err != nil {
		deferMatchJobClaim(claim, "订单资料读取失败，等待后台恢复")
		return
	}
	for _, index := range indexes {
		item, ok := byIndex[index]
		if !ok {
			item = matchJobItem{Index: index, Status: "failed", Msg: "查课结果不完整"}
		}
		if err := commitMatchJobItem(ctx, claim, product, payload, item); err != nil {
			if !errors.Is(err, errMatchJobLeaseLost) {
				deferMatchJobClaim(claim, "订单保存失败，等待后台恢复")
			}
			return
		}
	}
	if err := finishMatchJobAccount(ctx, claim); err != nil {
		deferMatchJobClaim(claim, "任务状态保存失败，等待后台恢复")
	}
}

func normalizeMatchJobOutcome(payload matchAccountPayload, outcome matchAccountOutcome) matchAccountOutcome {
	items := make(map[int]matchJobItem, len(outcome.Items))
	for _, item := range outcome.Items {
		items[item.Index] = item
	}
	result := matchAccountOutcome{Items: make([]matchJobItem, 0, len(payload.Courses))}
	for _, course := range payload.Courses {
		item, ok := items[course.Index]
		if outcome.Message != "" || !ok {
			item = matchJobItem{Index: course.Index, Status: "failed", Msg: firstNonEmpty(outcome.Message, "查课结果不完整")}
		}
		item.School, item.Account, item.InputCourse = payload.School, payload.Account, course.Course
		item.Msg = matchJobPublicMessage(item.Msg, payload.Password)
		result.Items = append(result.Items, item)
	}
	return result
}

func matchJobPublicMessage(message, password string) string {
	if password != "" {
		message = strings.ReplaceAll(message, password, "***")
	}
	runes := []rune(strings.TrimSpace(message))
	if len(runes) > 1000 {
		runes = runes[:1000]
	}
	return string(runes)
}

func saveMatchJobOutcome(ctx context.Context, claim *matchJobClaim, outcome matchAccountOutcome) error {
	raw, err := json.Marshal(outcome)
	if err != nil {
		return err
	}
	return matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		if _, err := lockMatchJobClaim(ctx, tx, claim); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE lc_study_match_account SET outcome_json=?,message='' WHERE id=? AND lease_token=?", string(raw), claim.Account.ID, claim.Token)
		return err
	})
}

func matchJobRetryDelay(attempt int) time.Duration {
	delays := []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}
	index := attempt - 1
	if index < 0 {
		index = 0
	}
	if index >= len(delays) {
		index = len(delays) - 1
	}
	return delays[index] + time.Duration(rand.IntN(501))*time.Millisecond
}

func retryMatchJobAccount(ctx context.Context, claim *matchJobClaim, message string) error {
	return releaseMatchJobAccount(ctx, claim, "retry", matchJobRetryDelay(claim.Account.Attempts), message)
}

func releaseMatchJobAccount(ctx context.Context, claim *matchJobClaim, status string, delay time.Duration, message string) error {
	return matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		job, err := lockMatchJobClaim(ctx, tx, claim)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE lc_study_match_account SET status=?,message=?,next_attempt_at=DATE_ADD(NOW(6),INTERVAL ? MICROSECOND),lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", status, matchJobPublicMessage(message, ""), delay.Microseconds(), claim.Account.ID, claim.Token); err != nil {
			return err
		}
		if message != "" && job.Status != "paused" {
			if _, err = tx.ExecContext(ctx, "UPDATE lc_study_match_job SET message=? WHERE id=?", matchJobPublicMessage(message, ""), job.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE lc_study_match_slot SET lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", claim.Slot, claim.Token)
		return err
	})
}

// 基础设施失败后不抹掉已保存结果；下一次领取逐条检查 pending，提交响应丢失也不会重复扣款。
func deferMatchJobClaim(claim *matchJobClaim, message string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		job, err := lockMatchJobClaim(ctx, tx, claim)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE lc_study_match_account SET status=CASE WHEN outcome_json='' THEN 'retry' ELSE 'matched' END,message=?,next_attempt_at=DATE_ADD(NOW(6),INTERVAL 5 SECOND),lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", message, claim.Account.ID, claim.Token); err != nil {
			return err
		}
		if job.Status != "paused" {
			if _, err = tx.ExecContext(ctx, "UPDATE lc_study_match_job SET message=? WHERE id=?", message, job.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE lc_study_match_slot SET lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", claim.Slot, claim.Token)
		return err
	})
	if err != nil && !errors.Is(err, errMatchJobLeaseLost) {
		log.Printf("[match-job] 暂存恢复状态失败，等待租约恢复 job=%s", claim.Job.ID)
	}
}

func finishMatchJobAccount(ctx context.Context, claim *matchJobClaim) error {
	return matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		if _, err := lockMatchJobClaim(ctx, tx, claim); err != nil {
			return err
		}
		var pending int
		if err := tx.GetContext(ctx, &pending, "SELECT COUNT(*) FROM lc_study_match_item WHERE account_id=? AND status='pending'", claim.Account.ID); err != nil {
			return err
		}
		status := "done"
		if pending > 0 {
			status = "matched"
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_match_account SET status=?,next_attempt_at=NOW(6),lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", status, claim.Account.ID, claim.Token); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE lc_study_match_slot SET lease_token='',lease_until=NULL WHERE id=? AND lease_token=?", claim.Slot, claim.Token)
		return err
	})
}

func commitMatchJobItem(ctx context.Context, claim *matchJobClaim, product matchJobProduct, payload matchAccountPayload, result matchJobItem) error {
	paused := false
	err := matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		job, err := lockMatchJobClaim(ctx, tx, claim)
		if err != nil {
			return err
		}
		if job.Status == "paused" {
			return errMatchJobPaused
		}
		var item matchJobItem
		if err = tx.GetContext(ctx, &item, "SELECT "+matchJobItemColumns+" FROM lc_study_match_item WHERE job_id=? AND account_id=? AND row_index=? FOR UPDATE", job.ID, claim.Account.ID, result.Index); err != nil {
			return err
		}
		if item.Status != "pending" {
			return nil
		}
		status, message, oid := "failed", firstNonEmpty(result.Msg, "课程匹配失败"), ""
		cost := decimal.Zero
		if result.Status == "matched" || result.Status == "success" {
			if !matchJobPriceValid(product.UnitPrice) {
				return fmt.Errorf("任务单价无效")
			}
			dockVal, _ := strconv.ParseInt(product.Class.Docking, 10, 64)
			fenlei, _ := strconv.ParseInt(product.Class.Fenlei, 10, 64)
			dockStatus := "0"
			if dockVal == 0 {
				dockStatus = "99"
			}
			courseName := CleanStr(cleanKcname(result.MatchedCourse))
			kcid := CleanStr(result.MatchedKcid)
			var existing string
			err = tx.GetContext(ctx, &existing, "SELECT oid FROM lc_study_order WHERE noun=? AND school=? AND `user`=? AND `pass`=? AND kcid=? AND kcname=? AND hid=?"+orderDuplicateActiveSQL+" LIMIT 1", product.Class.Noun, CleanStr(payload.School), CleanStr(payload.Account), CleanStr(payload.Password), kcid, courseName, dockVal)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && existing != "" {
				message = "此信息已有订单，请勿重复下单"
			} else {
				var balance decimal.Decimal
				if err = tx.GetContext(ctx, &balance, "SELECT COALESCE(money,0) FROM lc_study_user WHERE uid=? FOR UPDATE", job.UID); err != nil {
					return err
				}
				if balance.LessThan(product.UnitPrice) {
					paused = true
					_, err = tx.ExecContext(ctx, "UPDATE lc_study_match_job SET status='paused',message='余额不足，请充值后继续' WHERE id=?", job.ID)
					return err
				}
				oid = GenerateOrderID()
				inserted, insertErr := tx.ExecContext(ctx, "INSERT INTO lc_study_order (oid,uid,cid,fenlei,hid,ptname,school,`user`,`pass`,kcid,kcname,cost,noun,addtime,dockstatus,remarks,ddremark) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,NOW(),?,?,?)", oid, job.UID, job.CID, fenlei, dockVal, product.Class.Name, CleanStr(payload.School), CleanStr(payload.Account), CleanStr(payload.Password), kcid, courseName, product.UnitPrice.String(), product.Class.Noun, dockStatus, "", "")
				if insertErr != nil {
					return insertErr
				}
				if n, e := inserted.RowsAffected(); e != nil {
					return e
				} else if n != 1 {
					return fmt.Errorf("订单未写入")
				}
				charged, chargeErr := tx.ExecContext(ctx, "UPDATE lc_study_user SET money=money-? WHERE uid=? AND money>=?", product.UnitPrice.String(), job.UID, product.UnitPrice.String())
				if chargeErr != nil {
					return chargeErr
				}
				if n, e := charged.RowsAffected(); e != nil {
					return e
				} else if n != 1 {
					return fmt.Errorf("订单扣款失败")
				}
				if err = tx.GetContext(ctx, &balance, "SELECT COALESCE(money,0) FROM lc_study_user WHERE uid=?", job.UID); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO lc_study_logs(title,content,operation_time,consume_amount,remaining_amount,uid) VALUES(?,?,NOW(),?,?,?)", "匹配下单", fmt.Sprintf("%s-匹配下单，订单号 %s", product.Class.Name, oid), product.UnitPrice.Neg().String(), balance.String(), job.UID); err != nil {
					return err
				}
				status, message, cost = "success", "下单成功", product.UnitPrice
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE lc_study_match_item SET status=?,matched_course=?,matched_kcid=?,similarity=?,message=?,oid=? WHERE job_id=? AND row_index=? AND status='pending'", status, result.MatchedCourse, result.MatchedKcid, result.Similarity, matchJobPublicMessage(message, payload.Password), oid, job.ID, item.Index); err != nil {
			return err
		}
		job.Processed++
		if status == "success" {
			job.SuccessCnt++
			job.TotalCost = job.TotalCost.Add(cost)
		} else {
			job.FailedCnt++
		}
		job.Status, job.Message = "running", ""
		if job.Processed >= job.Total {
			job.Status = "completed"
			if job.SuccessCnt == 0 {
				job.Status = "failed"
			}
			job.Message = fmt.Sprintf("处理完成，成功 %d 个，失败 %d 个", job.SuccessCnt, job.FailedCnt)
		}
		_, err = tx.ExecContext(ctx, "UPDATE lc_study_match_job SET processed=?,success_count=?,failed_count=?,total_cost=?,status=?,message=? WHERE id=?", job.Processed, job.SuccessCnt, job.FailedCnt, job.TotalCost.String(), job.Status, job.Message, job.ID)
		return err
	})
	if err != nil {
		return err
	}
	if paused {
		return errMatchJobPaused
	}
	return nil
}
