package main

import (
	"context"
	"fmt"
)

// 仅创建本模块表，不迁移或覆盖原有运动模块数据。
func ensureXingtuSchema(ctx context.Context) error {
	for _, query := range []string{
		`CREATE TABLE IF NOT EXISTS xl_study_xt_order (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY, uid BIGINT NOT NULL, yid VARCHAR(64) NOT NULL DEFAULT '',
 source_id VARCHAR(64) NOT NULL, request_id VARCHAR(64) NOT NULL, payload_hash CHAR(64) NOT NULL,
 payload MEDIUMTEXT NOT NULL, receipt VARCHAR(255) NOT NULL DEFAULT '', project_id VARCHAR(20) NOT NULL, project_name VARCHAR(100) NOT NULL,
 account VARCHAR(100) NOT NULL, school VARCHAR(100) NOT NULL DEFAULT '', billing_method INT NOT NULL,
 amount DECIMAL(18,6) NOT NULL, refund_amount DECIMAL(18,6) NOT NULL DEFAULT 0,
 state VARCHAR(20) NOT NULL DEFAULT 'pending', status INT NOT NULL DEFAULT 1, complete_count INT NOT NULL DEFAULT 0,
 remarks VARCHAR(1000) NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY xt_request(uid,request_id), KEY xt_owner(uid,id), KEY xt_upstream(source_id,yid)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS xl_study_xt_ticket (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY, order_id BIGINT NOT NULL, uid BIGINT NOT NULL,
 yid VARCHAR(64) NOT NULL DEFAULT '', request_id VARCHAR(64) NOT NULL, content TEXT NOT NULL,
 status INT NOT NULL DEFAULT 0, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY xt_ticket_request(uid,request_id), KEY xt_ticket_order(order_id,status), KEY xt_ticket_owner(uid,id)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS xl_study_xt_activation (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY, identity_hash CHAR(64) NOT NULL, uid BIGINT NOT NULL,
 source_id VARCHAR(64) NOT NULL, state VARCHAR(20) NOT NULL DEFAULT 'pending',
 amount DECIMAL(18,6) NOT NULL, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY xt_identity(source_id,identity_hash)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS xl_study_xt_edit (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY, order_id BIGINT NOT NULL, uid BIGINT NOT NULL,
 request_id VARCHAR(64) NOT NULL, payload_hash CHAR(64) NOT NULL, payload MEDIUMTEXT NOT NULL,
 before_hash CHAR(64) NOT NULL, before_count INT NOT NULL, target_count INT NOT NULL,
 amount DECIMAL(18,6) NOT NULL DEFAULT 0, state VARCHAR(20) NOT NULL DEFAULT 'pending',
 outcome VARCHAR(20) NOT NULL DEFAULT '', message VARCHAR(1000) NOT NULL DEFAULT '',
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY xt_edit_request(uid,request_id), KEY xt_edit_order(order_id,state)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return ensureXingtuMoneyPrecision(ctx)
}

// 旧表的两位金额必须扩容，否则报价和扣款正确，订单/退款记录仍会被数据库舍入。
func ensureXingtuMoneyPrecision(ctx context.Context) error {
	var columns []struct {
		Table     string `db:"table_name"`
		Name      string `db:"column_name"`
		Precision int    `db:"numeric_precision"`
		Scale     int    `db:"numeric_scale"`
	}
	err := db.SelectContext(ctx, &columns, `SELECT TABLE_NAME AS table_name,COLUMN_NAME AS column_name,NUMERIC_PRECISION AS numeric_precision,NUMERIC_SCALE AS numeric_scale
 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND COLUMN_NAME IN ('amount','refund_amount')
 AND TABLE_NAME IN ('xl_study_xt_order','xl_study_xt_activation','xl_study_xt_edit')`)
	if err != nil {
		return err
	}
	for _, column := range columns {
		if column.Scale >= 6 {
			continue
		}
		defaultValue := ""
		if column.Name == "refund_amount" || column.Table == "xl_study_xt_edit" {
			defaultValue = " DEFAULT 0"
		}
		precision := max(18, column.Precision-column.Scale+6)
		query := fmt.Sprintf("ALTER TABLE `%s` MODIFY COLUMN `%s` DECIMAL(%d,6) NOT NULL%s", column.Table, column.Name, precision, defaultValue)
		if _, err := db.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("星途金额精度升级失败: %w", err)
		}
	}
	return nil
}
