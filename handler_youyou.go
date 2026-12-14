package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
)

// ================================
// 优优 价格配置与测算（全部使用 decimal.Decimal，禁止 float64）
// ================================

// YouyouPriceConfig 优优价格配置结构
type YouyouPriceConfig struct {
	Paper                       decimal.Decimal
	TaskBook                    decimal.Decimal
	Proposal                    decimal.Decimal
	ReduceAIGC                  decimal.Decimal
	RewriteText                 decimal.Decimal
	RewriteDocument             decimal.Decimal
	PolishText                  decimal.Decimal
	PolishDocument              decimal.Decimal
	InternshipLog               decimal.Decimal
	InternshipWeekly            decimal.Decimal
	InternshipReport3000        decimal.Decimal
	InternshipReport5000        decimal.Decimal
	Format                      decimal.Decimal
	LiteratureReview            decimal.Decimal
	PPT                         decimal.Decimal
	GraduationProject           decimal.Decimal
	GraduationProjectConfigured bool
}

func parseYouyouGraduationProjectPrice(raw json.RawMessage) (decimal.Decimal, bool, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return decimal.Zero, false, nil
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err != nil || number < 0 {
		return decimal.Zero, false, errors.New("毕业设计价格必须为非负数或留空")
	}
	price, err := decimal.NewFromString(value)
	if err != nil || price.IsNegative() {
		return decimal.Zero, false, errors.New("毕业设计价格格式错误")
	}
	return price, true, nil
}

// parseYouyouPriceConfig 解析优优定价配置 JSON 字符串。
// 先将 JSON 数值解析为 float64，再用 decimal.NewFromFloat 转换，防止精度丢失。
func parseYouyouPriceConfig(cfgStr string) (*YouyouPriceConfig, error) {
	if cfgStr == "" {
		return nil, errors.New("优优定价配置为空")
	}
	var raw struct {
		Paper                float64         `json:"paper"`
		TaskBook             float64         `json:"taskbook"`
		Proposal             float64         `json:"proposal"`
		ReduceAIGC           float64         `json:"reduce_aigc"`
		RewriteText          float64         `json:"rewrite_text"`
		RewriteDocument      float64         `json:"rewrite_document"`
		PolishText           float64         `json:"polish_text"`
		PolishDocument       float64         `json:"polish_document"`
		InternshipLog        float64         `json:"internship_log"`
		InternshipWeekly     float64         `json:"internship_weekly"`
		InternshipReport3000 float64         `json:"internship_report_3000"`
		InternshipReport5000 float64         `json:"internship_report_5000"`
		Format               float64         `json:"format"`
		LiteratureReview     float64         `json:"literature_review"`
		PPT                  float64         `json:"ppt"`
		GraduationProject    json.RawMessage `json:"graduation_project"`
	}
	if err := json.Unmarshal([]byte(cfgStr), &raw); err != nil {
		return nil, errors.New("优优定价配置解析错误")
	}
	graduationProject, graduationProjectConfigured, err := parseYouyouGraduationProjectPrice(raw.GraduationProject)
	if err != nil {
		return nil, err
	}
	return &YouyouPriceConfig{
		Paper:                       decimal.NewFromFloat(raw.Paper),
		TaskBook:                    decimal.NewFromFloat(raw.TaskBook),
		Proposal:                    decimal.NewFromFloat(raw.Proposal),
		ReduceAIGC:                  decimal.NewFromFloat(raw.ReduceAIGC),
		RewriteText:                 decimal.NewFromFloat(raw.RewriteText),
		RewriteDocument:             decimal.NewFromFloat(raw.RewriteDocument),
		PolishText:                  decimal.NewFromFloat(raw.PolishText),
		PolishDocument:              decimal.NewFromFloat(raw.PolishDocument),
		InternshipLog:               decimal.NewFromFloat(raw.InternshipLog),
		InternshipWeekly:            decimal.NewFromFloat(raw.InternshipWeekly),
		InternshipReport3000:        decimal.NewFromFloat(raw.InternshipReport3000),
		InternshipReport5000:        decimal.NewFromFloat(raw.InternshipReport5000),
		Format:                      decimal.NewFromFloat(raw.Format),
		LiteratureReview:            decimal.NewFromFloat(raw.LiteratureReview),
		PPT:                         decimal.NewFromFloat(raw.PPT),
		GraduationProject:           graduationProject,
		GraduationProjectConfigured: graduationProjectConfigured,
	}, nil
}

// getYouyouPriceConfig 从数据库读取优优定价配置（走缓存）。
func getYouyouPriceConfig() (*YouyouPriceConfig, error) {
	cfgStr, err := GetConfigFromDB("youyou_config")
	if err != nil || cfgStr == "" {
		return nil, errors.New("获取优优定价配置失败")
	}
	return parseYouyouPriceConfig(cfgStr)
}

// YouyouPriceReq 优优价格测算请求参数
type YouyouPriceReq struct {
	Service     string
	WordCount   int
	Count       int
	FineMode    bool
	GenTaskbook bool
	GenProposal bool
	ReduceAIGC  bool
}

// computeYouyouPrice 按服务类型计算优优价格。
// 基础价按字数/数量等计费规则计算后，乘以加价倍率 rate，负数归零。
// 不在此处固定小数位——最终金额由扣费时按全局价格精度(jg_price_scale)取整。
func computeYouyouPrice(cfg *YouyouPriceConfig, req YouyouPriceReq, rate decimal.Decimal) decimal.Decimal {
	thousand := decimal.NewFromInt(1000)
	wc := decimal.NewFromInt(int64(req.WordCount))
	count := decimal.NewFromInt(int64(req.Count))

	var base decimal.Decimal
	switch req.Service {
	case "paper":
		base = wc.Div(thousand).Mul(cfg.Paper)
		if req.GenTaskbook {
			base = base.Add(cfg.TaskBook)
		}
		if req.GenProposal {
			base = base.Add(cfg.Proposal)
		}
		if req.ReduceAIGC {
			base = base.Add(cfg.ReduceAIGC)
		}
	case "rewrite_text":
		base = wc.Div(thousand).Mul(cfg.RewriteText)
		if req.FineMode {
			base = base.Mul(decimal.NewFromInt(2))
		}
	case "rewrite_document":
		base = wc.Div(thousand).Mul(cfg.RewriteDocument)
		if req.FineMode {
			base = base.Mul(decimal.NewFromInt(2))
		}
	case "polish_text":
		base = wc.Div(thousand).Mul(cfg.PolishText)
	case "polish_document":
		base = wc.Div(thousand).Mul(cfg.PolishDocument)
	case "taskbook":
		base = cfg.TaskBook
	case "proposal":
		base = cfg.Proposal
	case "internship_log":
		base = count.Mul(cfg.InternshipLog)
	case "internship_weekly":
		base = count.Mul(cfg.InternshipWeekly)
	case "internship_report":
		if req.WordCount >= 5000 {
			base = cfg.InternshipReport5000
		} else {
			base = cfg.InternshipReport3000
		}
	case "format":
		base = cfg.Format
	case "literature":
		base = wc.Div(thousand).Mul(cfg.LiteratureReview)
	case "ppt":
		base = cfg.PPT
	case "graduation_project":
		if !cfg.GraduationProjectConfigured {
			return decimal.Zero
		}
		base = cfg.GraduationProject
	default:
		base = decimal.Zero
	}

	res := base.Mul(rate)
	if res.IsNegative() {
		return decimal.Zero
	}
	return res
}

// ================================
// 优优 上游 token 登录 + 请求(Cookie: auth_token,401 自动重登重试)
// ================================

var (
	youyouToken      string
	youyouTokenMutex sync.RWMutex
	youyouSfg        singleflight.Group
	youyouAuthRe     = regexp.MustCompile(`auth_token=([^;]+)`)
)

// getYouyouHuoyuan 取「优优」货源(url/user/pass)
func getYouyouHuoyuan() (*HuoyuanRow, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hy, err := GetHuoyuanCached(ctx, "优优")
	if err != nil || hy == nil {
		return nil, fmt.Errorf("未找到有效的优优货源配置")
	}
	if hy.URL == "" || hy.User == "" || hy.Pass == "" {
		return nil, fmt.Errorf("优优货源配置信息不完整")
	}
	return hy, nil
}

// getYouyouToken 登录换 token,缓存;forceRefresh 强制重登
func getYouyouToken(ctx context.Context, forceRefresh bool) (string, error) {
	if !forceRefresh {
		youyouTokenMutex.RLock()
		t := youyouToken
		youyouTokenMutex.RUnlock()
		if t != "" {
			return t, nil
		}
	}
	v, err, _ := youyouSfg.Do("youyou_login", func() (interface{}, error) {
		hy, err := getYouyouHuoyuan()
		if err != nil {
			return "", err
		}
		loginURL := strings.TrimRight(hy.URL, "/") + "/api/user/login"
		payload := map[string]string{"username": hy.User, "password": hy.Pass}
		bs, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, "POST", loginURL, bytes.NewReader(bs))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := DoUpstreamHTTPRequest(req)
		if err != nil {
			return "", normalizeUpstreamRequestError(err)
		}
		defer resp.Body.Close()
		loginBody, readErr := io.ReadAll(resp.Body)
		observeUpstreamResponse(ctx, loginURL, resp.StatusCode, string(loginBody))
		if readErr != nil {
			logUpstreamFailure(ctx, loginURL, readErr, string(loginBody))
		}
		// token 在 Set-Cookie: auth_token=...
		var token string
		for _, c := range resp.Header.Values("Set-Cookie") {
			if m := youyouAuthRe.FindStringSubmatch(c); len(m) == 2 {
				token = m[1]
				break
			}
		}
		if token == "" {
			loginErr := &upstreamAPIError{Kind: "invalid_response", HTTPStatus: resp.StatusCode, Message: "优优登录未返回 auth_token", Raw: string(loginBody)}
			logUpstreamFailure(ctx, loginURL, loginErr, string(loginBody))
			return "", loginErr
		}
		youyouTokenMutex.Lock()
		youyouToken = token
		youyouTokenMutex.Unlock()
		return token, nil
	})
	if err != nil {
		return "", err
	}
	return v.(string), nil
}

// doYouyouRequest 普通请求:带 Cookie: auth_token;401 自动重登重试一次
func doYouyouRequest(ctx context.Context, method, path string, body []byte, isRetry bool) (responseRaw []byte, responseStatus int, responseErr error) {
	defer func() {
		if responseErr != nil {
			logUpstreamFailure(ctx, path, responseErr, string(responseRaw))
		}
	}()
	token, err := getYouyouToken(ctx, false)
	if err != nil {
		return nil, 500, err
	}
	hy, err := getYouyouHuoyuan()
	if err != nil {
		return nil, 500, err
	}
	url := strings.TrimRight(hy.URL, "/") + path
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, 500, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "auth_token="+token)
	resp, err := DoUpstreamHTTPRequest(req)
	if err != nil {
		return nil, 502, normalizeUpstreamRequestError(err)
	}
	defer resp.Body.Close()
	respBody, readErr := io.ReadAll(resp.Body)
	observeYouyouResponse(ctx, path, resp.StatusCode, respBody)
	if readErr != nil {
		if method == http.MethodGet {
			return respBody, resp.StatusCode, readErr
		}
		logUpstreamFailure(ctx, path, readErr, string(respBody))
	}
	if resp.StatusCode == http.StatusUnauthorized && !isRetry {
		if _, lerr := getYouyouToken(ctx, true); lerr == nil {
			return doYouyouRequest(ctx, method, path, body, true)
		}
	}
	return respBody, resp.StatusCode, nil
}

// observeYouyouResponse 只记录响应诊断，不参与状态判断、计费或文件透传。
func observeYouyouResponse(ctx context.Context, operation string, status int, body []byte) {
	raw := string(body)
	observeUpstreamResponse(ctx, operation, status, raw)
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		logUpstreamFailure(ctx, operation, &upstreamAPIError{Kind: "http", HTTPStatus: status, Message: upstreamMessageFromRaw(raw, "优优上游HTTP响应异常"), Raw: raw}, raw)
		return
	}
	// 下载的 ZIP/DOCX、PDF 和案例图片保留原有二进制处理。
	if bytes.HasPrefix(body, []byte("PK")) || bytes.HasPrefix(body, []byte("%PDF-")) || strings.HasPrefix(http.DetectContentType(body), "image/") {
		return
	}
	if !gjson.Valid(raw) {
		logUpstreamFailure(ctx, operation, &upstreamAPIError{Kind: "invalid_response", HTTPStatus: status, Message: "优优上游返回非JSON响应", Raw: raw}, raw)
	}
}

// sendPaperUpstreamResponseError 保留调用点的状态码及兜底文案，同时关联上游诊断。
func sendPaperUpstreamResponseError(w http.ResponseWriter, raw, fallback string, code int) {
	err := &upstreamAPIError{Kind: "business", HTTPStatus: code, Message: upstreamMessageFromRaw(raw, fallback), Raw: raw}
	sendUpstreamError(w, err, fallback, code)
}

// ================================
// 优优 扣费 + 自动退款 helper
// ================================

// getYouyouUserRate 取用户 addprice(>0 否则 1)
func getYouyouUserRate(ctx context.Context, uid int64) decimal.Decimal {
	ap, err := GetUserAddpriceCached(ctx, uid)
	if err != nil || ap <= 0 {
		return decimal.NewFromInt(1)
	}
	return decimal.NewFromFloat(ap)
}

// chargeYouyouAfterSuccess 上游成功后:扣款 + 落单(同一事务,原子)+ 账务日志。priceDec==0 跳过扣款仍落单。
// 返回新增订单 id。扣款与落单放进同一事务:任一失败则整体回滚,避免"扣了钱却没有订单记录"。
func chargeYouyouAfterSuccess(ctx context.Context, uid int64, serviceType, taskID, title string,
	wordCount int, base, rate, priceDec decimal.Decimal, extJSON string, isCharged bool, logName string) (int64, error) {
	scale := int32(GetPriceScale(ctx))
	priceStr := priceDec.Round(scale).String()
	var extArg interface{}
	if extJSON == "" {
		extArg = nil
	} else {
		extArg = extJSON
	}
	const insertSQL = `INSERT INTO lc_study_yy_order
		(uid, service_type, task_id, title, word_count, base_price, user_rate, final_price, status, ext_json)
		VALUES (?,?,?,?,?,?,?,?, 'processing', ?)`
	insertArgs := []interface{}{uid, serviceType, taskID, title, wordCount, base.Round(scale).String(), rate.String(), priceStr, extArg}

	_ = isCharged // is_charged 由 ppt 在 ext_json 内自管,这里占位保持签名稳定

	// 无需扣费(价格为 0):直接落单,无事务可回滚。
	if !priceDec.GreaterThan(decimal.Zero) {
		r, e := db.ExecContext(ctx, insertSQL, insertArgs...)
		if e != nil {
			return 0, fmt.Errorf("落单失败")
		}
		id, _ := r.LastInsertId()
		return id, nil
	}

	// 需扣费:扣款与落单放进同一事务,任一失败整体回滚(宁可不扣费,也不留下扣了钱没订单的状态)。
	var orderID int64
	txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		res, e := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
			priceStr, uid, priceStr)
		if e != nil {
			return fmt.Errorf("扣费失败")
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			return fmt.Errorf("余额不足")
		}
		r, e := tx.Exec(insertSQL, insertArgs...)
		if e != nil {
			return fmt.Errorf("落单失败")
		}
		orderID, _ = r.LastInsertId()
		return nil
	})
	if txErr != nil {
		return 0, txErr
	}

	// 账务日志(账本,事务外):失败仅影响日志,不破坏扣款/订单一致性。
	var newBal float64
	_ = db.QueryRowContext(ctx, "SELECT COALESCE(money,0) FROM lc_study_user WHERE uid = ?", uid).Scan(&newBal)
	newBalDec, _ := decimal.NewFromString(strconv.FormatFloat(newBal, 'f', -1, 64))
	_ = insertLog(logName, fmt.Sprintf("%s,花费 -%s 元", logName, priceStr), priceDec.Neg(), newBalDec, uid)
	return orderID, nil
}

func youyouLedger(ctx context.Context, tx *sqlx.Tx, uid int64, amount decimal.Decimal, title, content string) error {
	var balance decimal.Decimal
	if err := tx.GetContext(ctx, &balance, "SELECT COALESCE(money, 0) FROM lc_study_user WHERE uid = ?", uid); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_logs
		(title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)`,
		title, content, time.Now().Format("2006-01-02 15:04:05"), amount.String(), balance.String(), uid)
	return err
}

// 文献综述和答辩 PPT 仅对已扣费订单退款。先锁订单，再在同一事务内记账，
// 避免页面、列表和后台同时收到 failed 时重复加款或覆盖已完成的订单。
func refundYouyouByTask(ctx context.Context, taskID, serviceType, reason, logName string) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var row struct {
			ID         int64           `db:"id"`
			UID        int64           `db:"uid"`
			FinalPrice decimal.Decimal `db:"final_price"`
			Refunded   int             `db:"refunded"`
			Status     string          `db:"status"`
		}
		err := tx.GetContext(ctx, &row, `SELECT id, uid, final_price, refunded, status FROM lc_study_yy_order
			WHERE task_id = ? AND service_type = ? LIMIT 1 FOR UPDATE`, taskID, serviceType)
		// PPT 上传生成大纲时还没有计费订单。
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if row.Refunded != 0 || youyouTerminal(row.Status) {
			return nil
		}
		paid := row.FinalPrice.IsPositive()
		claim, err := tx.ExecContext(ctx, "UPDATE lc_study_yy_order SET status = 'failed', refunded = ? WHERE id = ?", paid, row.ID)
		if err != nil {
			return err
		}
		if n, err := claim.RowsAffected(); err != nil || n != 1 {
			return errors.New("优优失败订单更新失败")
		}
		if !paid {
			return nil
		}
		result, err := tx.ExecContext(ctx, "UPDATE lc_study_user SET money = money + ? WHERE uid = ?", row.FinalPrice.String(), row.UID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.New("优优退款账户更新失败")
		}
		content := fmt.Sprintf("%s 失败退款 +%s 元,原因:%.150s", logName, row.FinalPrice.String(), reason)
		return youyouLedger(ctx, tx, row.UID, row.FinalPrice, logName+"失败退款", content)
	})
}
