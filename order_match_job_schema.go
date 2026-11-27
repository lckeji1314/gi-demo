package main

import "context"

// 任务数据以 MySQL 为准；固定十个租约槽限制所有实例合计的查课并发。
func ensureMatchJobSchema(ctx context.Context) error {
	queries := []string{
		`CREATE TABLE IF NOT EXISTS lc_study_match_job (
 id VARCHAR(36) NOT NULL PRIMARY KEY, uid BIGINT NOT NULL, cid BIGINT NOT NULL,
 request_id VARCHAR(96) CHARACTER SET ascii COLLATE ascii_bin NOT NULL, payload_hash CHAR(64) NOT NULL, product_json MEDIUMTEXT NOT NULL,
 status VARCHAR(20) NOT NULL DEFAULT 'queued', total INT NOT NULL,
 processed INT NOT NULL DEFAULT 0, success_count INT NOT NULL DEFAULT 0, failed_count INT NOT NULL DEFAULT 0,
 total_cost DECIMAL(24,8) NOT NULL DEFAULT 0, message VARCHAR(1000) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
 last_dispatched_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 UNIQUE KEY match_job_request(uid,request_id), KEY match_job_owner(uid,created_at),
 KEY match_job_dispatch(status,last_dispatched_at)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS lc_study_match_account (
 id BIGINT NOT NULL PRIMARY KEY, job_id VARCHAR(36) NOT NULL, group_key CHAR(64) NOT NULL,
 payload MEDIUMTEXT NOT NULL, outcome_json MEDIUMTEXT NOT NULL,
 status VARCHAR(20) NOT NULL DEFAULT 'pending', attempts INT NOT NULL DEFAULT 0,
 message VARCHAR(1000) NOT NULL DEFAULT '', next_attempt_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
 lease_token VARCHAR(36) NOT NULL DEFAULT '', lease_until DATETIME(6) NULL,
 UNIQUE KEY match_account_group(job_id,group_key),
 KEY match_account_ready(job_id,status,next_attempt_at), KEY match_account_lease(status,lease_until)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS lc_study_match_item (
 job_id VARCHAR(36) NOT NULL, account_id BIGINT NOT NULL, row_index INT NOT NULL,
 school VARCHAR(255) NOT NULL, account VARCHAR(255) NOT NULL, input_course VARCHAR(255) NOT NULL,
 status VARCHAR(20) NOT NULL DEFAULT 'pending', matched_course VARCHAR(255) NOT NULL DEFAULT '',
 matched_kcid TEXT NOT NULL, similarity INT NOT NULL DEFAULT 0,
 message VARCHAR(1000) NOT NULL DEFAULT '', oid VARCHAR(64) NOT NULL DEFAULT '',
 PRIMARY KEY(job_id,row_index), KEY match_item_account(account_id,status,row_index)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS lc_study_match_slot (
 id INT NOT NULL PRIMARY KEY, lease_token VARCHAR(36) NOT NULL DEFAULT '', lease_until DATETIME(6) NULL
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}
	for _, query := range queries {
		if _, err := db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	for slot := 1; slot <= matchJobConcurrency; slot++ {
		if _, err := db.ExecContext(ctx, "INSERT IGNORE INTO lc_study_match_slot(id) VALUES(?)", slot); err != nil {
			return err
		}
	}
	return nil
}
