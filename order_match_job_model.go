package main

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

const matchJobConcurrency = 10
const matchJobMaxRows = 20000

// lc_study_order.cost 为 DECIMAL(10,4)，报价必须能原样结算，不能被数据库悄然舍入。
func matchJobPriceValid(price decimal.Decimal) bool {
	return price.IsPositive() && price.Equal(price.Round(4)) && price.LessThan(decimal.NewFromInt(1000000))
}

var (
	errMatchJobRequestConflict = errors.New("请求标识已用于其他下单内容，请重新提交")
	errMatchJobNotRetryable    = errors.New("任务仍在执行或没有可重试的明细")
)

type matchJobInput struct {
	School   string `json:"school"`
	Account  string `json:"account"`
	Password string `json:"password"`
	Course   string `json:"course"`
}

type matchJobRequest struct {
	CID       int64           `json:"cid"`
	RequestID string          `json:"requestId"`
	Inputs    []matchJobInput `json:"inputs"`
}

type matchJobProduct struct {
	Class     ClassCacheItem  `json:"class"`
	UnitPrice decimal.Decimal `json:"unitPrice"`
}

type matchJobRow struct {
	ID               string          `db:"id" json:"jobId"`
	UID              int64           `db:"uid" json:"-"`
	CID              int64           `db:"cid" json:"cid"`
	RequestID        string          `db:"request_id" json:"-"`
	PayloadHash      string          `db:"payload_hash" json:"-"`
	ProductJSON      string          `db:"product_json" json:"-"`
	Status           string          `db:"status" json:"status"`
	Total            int             `db:"total" json:"total"`
	Processed        int             `db:"processed" json:"processed"`
	SuccessCnt       int             `db:"success_count" json:"successCnt"`
	FailedCnt        int             `db:"failed_count" json:"failedCnt"`
	TotalCost        decimal.Decimal `db:"total_cost" json:"totalCost"`
	Message          string          `db:"message" json:"message"`
	CreatedAt        time.Time       `db:"created_at" json:"createdAt"`
	UpdatedAt        time.Time       `db:"updated_at" json:"updatedAt"`
	LastDispatchedAt time.Time       `db:"last_dispatched_at" json:"-"`
}

type matchAccountCourse struct {
	Index  int    `json:"index"`
	Course string `json:"course"`
}

type matchAccountPayload struct {
	School   string               `json:"school"`
	Account  string               `json:"account"`
	Password string               `json:"password"`
	Courses  []matchAccountCourse `json:"courses"`
}

type matchJobGroup struct {
	Key              string
	Payload          matchAccountPayload
	EncryptedPayload string
}

type matchAccountRow struct {
	ID         int64  `db:"id"`
	JobID      string `db:"job_id"`
	Payload    string `db:"payload"`
	Attempts   int    `db:"attempts"`
	LeaseToken string `db:"lease_token"`
}

type matchJobItem struct {
	Index         int    `db:"row_index" json:"index"`
	School        string `db:"school" json:"school"`
	Account       string `db:"account" json:"account"`
	InputCourse   string `db:"input_course" json:"inputCourse"`
	Status        string `db:"status" json:"status"`
	MatchedCourse string `db:"matched_course" json:"matchedCourse"`
	MatchedKcid   string `db:"matched_kcid" json:"matchedKcid"`
	Similarity    int    `db:"similarity" json:"similarity"`
	Msg           string `db:"message" json:"msg"`
	OID           string `db:"oid" json:"oid"`
}

// 一次查课尝试的结果；调度器负责持久化重试时间，等待期间释放并发槽。
type matchAccountOutcome struct {
	Items     []matchJobItem
	Message   string
	Retryable bool
}
