package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

const matchJobColumns = "id,uid,cid,request_id,payload_hash,product_json,status,total,processed,success_count,failed_count,total_cost,message,created_at,updated_at,last_dispatched_at"
const matchJobItemColumns = "row_index,school,account,input_course,status,matched_course,matched_kcid,similarity,message,oid"

// 此模块不打印数据库原始错误，避免错误内容带出导入的账号资料。
func matchJobTransaction(ctx context.Context, fn func(*sqlx.Tx) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func findMatchJobRequest(ctx context.Context, uid int64, requestID string) (matchJobRow, error) {
	var job matchJobRow
	err := db.GetContext(ctx, &job, "SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND request_id=?", uid, requestID)
	return job, err
}

func getMatchJob(ctx context.Context, uid int64, id string) (matchJobRow, error) {
	var job matchJobRow
	err := db.GetContext(ctx, &job, "SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=?", uid, id)
	return job, err
}

func listMatchJobs(ctx context.Context, uid int64) ([]matchJobRow, error) {
	jobs := make([]matchJobRow, 0)
	err := db.SelectContext(ctx, &jobs, "SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? ORDER BY created_at DESC,id DESC LIMIT 20", uid)
	return jobs, err
}

func getMatchJobItems(ctx context.Context, uid int64, id string, page, pageSize int, status string) ([]matchJobItem, int, error) {
	if _, err := getMatchJob(ctx, uid, id); err != nil {
		return nil, 0, err
	}
	where := " WHERE job_id=?"
	switch status {
	case "":
	case "failed":
		where += " AND status='failed'"
	default:
		return nil, 0, fmt.Errorf("不支持的任务明细状态")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 100
	}
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_match_item"+where, id); err != nil {
		return nil, 0, err
	}
	items := make([]matchJobItem, 0)
	err := db.SelectContext(ctx, &items, "SELECT "+matchJobItemColumns+" FROM lc_study_match_item"+where+" ORDER BY row_index LIMIT ? OFFSET ?", id, pageSize, (page-1)*pageSize)
	return items, total, err
}

func createMatchJob(ctx context.Context, uid int64, req matchJobRequest, product matchJobProduct, groups []matchJobGroup, hash string) (matchJobRow, error) {
	if existing, err := findMatchJobRequest(ctx, uid, req.RequestID); err == nil {
		if existing.PayloadHash != hash {
			return matchJobRow{}, errMatchJobRequestConflict
		}
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return matchJobRow{}, err
	}
	if uid <= 0 || req.RequestID == "" || len(req.Inputs) == 0 || len(req.Inputs) > matchJobMaxRows || len(groups) == 0 || !matchJobPriceValid(product.UnitPrice) {
		return matchJobRow{}, fmt.Errorf("任务参数无效")
	}
	productJSON, err := json.Marshal(product)
	if err != nil {
		return matchJobRow{}, err
	}
	id := uuid.NewString()
	err = matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO lc_study_match_job(id,uid,cid,request_id,payload_hash,product_json,total) VALUES(?,?,?,?,?,?,?)`, id, uid, req.CID, req.RequestID, hash, string(productJSON), len(req.Inputs)); err != nil {
			return err
		}
		// 分块写入资料，避免 2000 个账号需要 2000 次单独网络往返。
		accountValues, accountArgs := []string{}, []interface{}{}
		itemValues, itemArgs := []string{}, []interface{}{}
		seen := make(map[int]bool, len(req.Inputs))
		flushAccounts := func() error {
			if len(accountValues) == 0 {
				return nil
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO lc_study_match_account(id,job_id,group_key,payload,outcome_json) VALUES "+strings.Join(accountValues, ","), accountArgs...)
			accountValues, accountArgs = nil, nil
			return err
		}
		flushItems := func() error {
			if len(itemValues) == 0 {
				return nil
			}
			_, err := tx.ExecContext(ctx, "INSERT INTO lc_study_match_item(job_id,account_id,row_index,school,account,input_course,matched_kcid) VALUES "+strings.Join(itemValues, ","), itemArgs...)
			itemValues, itemArgs = nil, nil
			return err
		}
		for _, group := range groups {
			if group.EncryptedPayload == "" || len(group.Payload.Courses) == 0 {
				return fmt.Errorf("任务账号资料无效")
			}
			randomID := uuid.New()
			accountID := int64(binary.BigEndian.Uint64(randomID[8:]) & 0x7fffffffffffffff)
			accountValues = append(accountValues, "(?,?,?,?,?)")
			accountArgs = append(accountArgs, accountID, id, group.Key, group.EncryptedPayload, "")
			if len(accountValues) == 100 {
				if err := flushAccounts(); err != nil {
					return err
				}
			}
			for _, course := range group.Payload.Courses {
				if course.Index < 0 || course.Index >= len(req.Inputs) || seen[course.Index] {
					return fmt.Errorf("任务明细序号无效")
				}
				seen[course.Index] = true
				itemValues = append(itemValues, "(?,?,?,?,?,?,?)")
				itemArgs = append(itemArgs, id, accountID, course.Index, group.Payload.School, group.Payload.Account, course.Course, "")
				if len(itemValues) == 100 {
					if err := flushItems(); err != nil {
						return err
					}
				}
			}
		}
		if len(seen) != len(req.Inputs) {
			return fmt.Errorf("任务明细不完整")
		}
		if err := flushAccounts(); err != nil {
			return err
		}
		return flushItems()
	})
	if err != nil {
		var duplicate *mysql.MySQLError
		// 提交结果不确定时也用原幂等键核对，绝不凭错误创建第二个任务。
		if existing, lookupErr := findMatchJobRequest(ctx, uid, req.RequestID); lookupErr == nil {
			if existing.PayloadHash != hash {
				return matchJobRow{}, errMatchJobRequestConflict
			}
			return existing, nil
		} else if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return matchJobRow{}, fmt.Errorf("任务提交冲突，请使用原请求重试")
		}
		return matchJobRow{}, err
	}
	return getMatchJob(ctx, uid, id)
}

func retryMatchJob(ctx context.Context, uid int64, id string) error {
	return matchJobTransaction(ctx, func(tx *sqlx.Tx) error {
		// 与领取、落单共用门闩，重置旧 token 时一并释放对应槽。
		if err := lockMatchJobDispatch(ctx, tx); err != nil {
			return err
		}
		var job matchJobRow
		if err := tx.GetContext(ctx, &job, "SELECT "+matchJobColumns+" FROM lc_study_match_job WHERE uid=? AND id=? FOR UPDATE", uid, id); err != nil {
			return err
		}
		if job.Status == "paused" {
			_, err := tx.ExecContext(ctx, "UPDATE lc_study_match_job SET status='queued',message='' WHERE id=?", id)
			return err
		}
		if (job.Status != "completed" && job.Status != "failed") || job.FailedCnt == 0 || job.Processed != job.Total {
			return errMatchJobNotRetryable
		}
		// 最后一条已提交、旧 worker 尚未 finish 的窗口，也不能遗留 120 秒空占槽。
		if _, err := tx.ExecContext(ctx, `UPDATE lc_study_match_slot s JOIN lc_study_match_account a ON s.lease_token=a.lease_token SET s.lease_token='',s.lease_until=NULL WHERE a.job_id=? AND a.lease_token<>'' AND EXISTS (SELECT 1 FROM lc_study_match_item i WHERE i.account_id=a.id AND i.status='failed')`, id); err != nil {
			return err
		}
		// 先选择失败明细所属账号，再重置明细；已成功的明细不改动。
		if _, err := tx.ExecContext(ctx, `UPDATE lc_study_match_account a SET a.status='pending',a.attempts=0,a.outcome_json='',a.message='',a.next_attempt_at=NOW(6),a.lease_token='',a.lease_until=NULL WHERE a.job_id=? AND EXISTS (SELECT 1 FROM lc_study_match_item i WHERE i.account_id=a.id AND i.status='failed')`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE lc_study_match_item SET status='pending',message='',matched_course='',matched_kcid='',similarity=0 WHERE job_id=? AND status='failed'", id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE lc_study_match_job SET status='queued',processed=processed-failed_count,failed_count=0,message='' WHERE id=?", id)
		return err
	})
}
