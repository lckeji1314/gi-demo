package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"golang.org/x/sync/singleflight"
)

// ================================
// 质押模块公共缓存（全局单例，生命周期跟随 main）
// ================================
// ================================
// 用户质押价格全局缓存模块
// ================================

// ActivePledgeItem 存储单条有效的质押价格与真实的过期时间
type ActivePledgeItem struct {
	Price      decimal.Decimal
	ExpireTime time.Time
}

type AddPledgeSingleOrderReq struct {
	UID   int64   `json:"uid" validate:"required,gt=0"`
	CID   int64   `json:"cid" validate:"required,gt=0"`
	Days  int     `json:"days" validate:"required,gt=0"`
	Price float64 `json:"price" validate:"required,gte=0"`
}

var requiredUserPledgeAddprice = decimal.RequireFromString("0.15")

func requireUserPledgeLevel(ctx context.Context, uid int64) error {
	if uid <= 0 {
		return fmt.Errorf("无法获取用户身份")
	}

	var addprice string
	if err := db.GetContext(ctx, &addprice, "SELECT COALESCE(addprice,'') FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		return fmt.Errorf("查询用户等级失败")
	}
	addpriceDec, err := decimal.NewFromString(strings.TrimSpace(addprice))
	if err != nil {
		return fmt.Errorf("用户等级异常")
	}
	if !addpriceDec.Equal(requiredUserPledgeAddprice) {
		return fmt.Errorf("仅等级为 0.15 的用户可开通密价")
	}
	return nil
}

// UserPledgeCache 用户维度的有效质押缓存 (2小时不活跃自动清理，防内存泄漏)
var UserPledgeCache = NewRedisJSONCache[int64, map[int64]ActivePledgeItem](RedisDBPledge, "pledge:user", 2*time.Hour)

// InvalidateUserPledgeCache 主动失效用户质押缓存（增、删、改时调用）
func InvalidateUserPledgeCache(uid int64) {
	UserPledgeCache.Delete(uid)
}

func getPledgeUserIDsByConfigIDs(ctx context.Context, configIDs []int64) []int64 {
	if len(configIDs) == 0 {
		return nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(configIDs)), ",")
	args := make([]interface{}, len(configIDs))
	for i, id := range configIDs {
		args[i] = id
	}
	var uids []int64
	_ = db.SelectContext(ctx, &uids,
		"SELECT DISTINCT uid FROM lc_study_pledge_order WHERE config_id IN ("+placeholders+")", args...)
	return uids
}

func invalidatePledgeUserCaches(uids []int64) {
	for _, uid := range uids {
		InvalidateUserPledgeCache(uid)
	}
}

// GetUserPledgePricesCached 获取指定用户当前所有【绝对未过期】的质押商品字典
func GetUserPledgePricesCached(ctx context.Context, uid int64) map[int64]decimal.Decimal {
	if uid <= 0 {
		return make(map[int64]decimal.Decimal)
	}

	// singleflight 防高并发击穿数据库
	sfgKey := fmt.Sprintf("user_pledges:%d", uid)
	data, err, _ := pledgeSfg.Do(sfgKey, func() (interface{}, error) {
		if item := UserPledgeCache.Get(uid); item != nil {
			return item.Value(), nil
		}

		type pledgeRow struct {
			Cid        int64           `db:"cid"`
			Price      decimal.Decimal `db:"price"`
			ExpireTime sql.NullTime    `db:"expire_time"`
		}
		var rows []pledgeRow

		// 配置型密价仅在配置启用时生效；config_id=0 的单商品手动密价不受配置状态影响。
		err := db.SelectContext(ctx, &rows,
			`SELECT po.cid, po.price, po.expire_time
			 FROM lc_study_pledge_order po
			 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
			 WHERE po.uid = ? AND po.expire_time > NOW()
			   AND (po.config_id = 0 OR pc.status = 1)`, uid)
		if err != nil {
			return nil, err
		}

		pledgeMap := make(map[int64]ActivePledgeItem)
		for _, row := range rows {
			if row.ExpireTime.Valid {
				pledgeMap[row.Cid] = ActivePledgeItem{
					Price:      row.Price,
					ExpireTime: row.ExpireTime.Time,
				}
			}
		}

		UserPledgeCache.Set(uid, pledgeMap, CacheDefaultTTL)
		return pledgeMap, nil
	})

	if err != nil || data == nil {
		return make(map[int64]decimal.Decimal)
	}

	// 【核心安全防线】：拿到缓存数据后，做实时的二次时间校验！
	// 即使数据在 2 小时的缓存期内，只要此时此刻已经超过了真实的 ExpireTime，直接丢弃！
	pledgeMap := data.(map[int64]ActivePledgeItem)
	result := make(map[int64]decimal.Decimal)
	now := time.Now()
	for cid, item := range pledgeMap {
		if item.ExpireTime.After(now) {
			result[cid] = item.Price
		}
	}
	return result
}

// PledgeFenleiOptionsCache 父级分类选项缓存（全量缓存，变更不频繁）
var PledgeFenleiOptionsCache = NewRedisJSONCache[string, []*FenleiOptionCacheItem](RedisDBPledge, "pledge:fenlei_options", 5*time.Minute)

// 全局 singleflight group（防缓存击穿）
var pledgeSfg singleflight.Group

// ================================
// 缓存数据结构
// ================================

// FenleiOptionCacheItem 分类选项缓存项
type FenleiOptionCacheItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// invalidateFenleiOptions 使父级分类选项缓存失效
func invalidateFenleiOptions() {
	PledgeFenleiOptionsCache.DeleteAll()
}

// ================================
// 质押价格公式计算器
// ================================

// evaluateFormula 对给定公式进行求值，返回 decimal.Decimal 结果。
// 支持 + - * / 和 () 括号（括号内优先计算），price 为 class 表的 price 字段值。
// 示例公式：
//
//	"(price-10)*2"
//	"price*0.8+5"
//	"price*2-20"
//	"price/(1+0.1)"
//
// 精度控制由 priceScale 决定：计算结果按 priceScale 指定小数位数向上取整。
// price 参数为 class.price 字段字符串值。
func evaluateFormula(formula string, price string, priceScale int) (decimal.Decimal, error) {
	// 解析 price
	p, err := decimal.NewFromString(strings.TrimSpace(price))
	if err != nil {
		return decimal.Zero, fmt.Errorf("price无效: %s", price)
	}

	// 将公式中的 price 占位符替换为实际价格
	expr := strings.ReplaceAll(formula, "price", p.String())

	// 预处理：去除所有空格
	expr = strings.ReplaceAll(expr, " ", "")
	if expr == "" {
		return decimal.Zero, fmt.Errorf("公式为空")
	}

	// 解析并求值（使用递归下降解析器）
	result, _, err := parseExpr(expr, 0)
	if err != nil {
		return decimal.Zero, fmt.Errorf("公式解析失败: %w", err)
	}

	// 向上取整到 priceScale 位小数
	if priceScale <= 0 {
		priceScale = 2
	}
	scale := int32(priceScale)
	multiplier := pow10(scale)
	ceil := decimal.NewFromFloat(math.Ceil(result.InexactFloat64()*multiplier) / multiplier)
	ceil = ceil.Round(scale)
	return ceil, nil
}

func pow10(n int32) float64 {
	if n <= 0 {
		return 1.0
	}
	res := 1.0
	for i := int32(0); i < n; i++ {
		res *= 10
	}
	return res
}

// parseExpr 递归下降解析器：expr = term (('+'|'-') term)*
// term = factor (('*'|'/') factor)*
// factor = number | '(' expr ')'
func parseExpr(s string, pos int) (decimal.Decimal, int, error) {
	val, p, err := parseTerm(s, pos)
	if err != nil {
		return decimal.Zero, 0, err
	}
	for p < len(s) && (s[p] == '+' || s[p] == '-') {
		op := s[p]
		p++
		next, np, err := parseTerm(s, p)
		if err != nil {
			return decimal.Zero, 0, err
		}
		if op == '+' {
			val = val.Add(next)
		} else {
			val = val.Sub(next)
		}
		p = np
	}
	return val, p, nil
}

func parseTerm(s string, pos int) (decimal.Decimal, int, error) {
	val, p, err := parseFactor(s, pos)
	if err != nil {
		return decimal.Zero, 0, err
	}
	for p < len(s) && (s[p] == '*' || s[p] == '/') {
		op := s[p]
		p++
		next, np, err := parseFactor(s, p)
		if err != nil {
			return decimal.Zero, 0, err
		}
		if op == '*' {
			val = val.Mul(next)
		} else {
			if next.IsZero() {
				return decimal.Zero, 0, fmt.Errorf("除数不能为零")
			}
			val = val.Div(next)
		}
		p = np
	}
	return val, p, nil
}

func addPledgeSingleOrderHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req AddPledgeSingleOrderReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	ctx := r.Context()

	sfgKey := fmt.Sprintf("add_pledge_single:%d:%d", req.UID, req.CID)
	_, err, _ = pledgeSfg.Do(sfgKey, func() (interface{}, error) {
		txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			// 1. 验证用户存在
			var userCount int
			if err := tx.GetContext(ctx, &userCount,
				"SELECT COUNT(*) FROM lc_study_user WHERE uid = ?", req.UID); err != nil {
				return fmt.Errorf("查询用户失败")
			}
			if userCount == 0 {
				return fmt.Errorf("用户不存在")
			}

			// 2. 验证商品存在
			if _, ok := GetClassByCid(req.CID); !ok {
				return fmt.Errorf("商品不存在")
			}

			// 3. 检查用户是否已有该商品的质押订单（config_id 为空或匹配）
			var existCount int
			if err := tx.GetContext(ctx, &existCount,
				`SELECT COUNT(*) FROM lc_study_pledge_order po
				 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
				 WHERE po.uid = ? AND po.cid = ? AND po.expire_time >= ?
				   AND (po.config_id = 0 OR pc.status = 1)`,
				req.UID, req.CID, time.Now().Format("2006-01-02 15:04:05")); err != nil {
				return fmt.Errorf("查询质押失败")
			}
			if existCount > 0 {
				return fmt.Errorf("该用户已有该商品的有效质押订单")
			}

			// 4. 计算到期时间
			now := time.Now()
			expireTime := now.AddDate(0, 0, req.Days)
			startTime := now.Format("2006-01-02 15:04:05")
			expireTimeStr := expireTime.Format("2006-01-02 15:04:05")
			createdAt := now.Format("2006-01-02 15:04:05")

			// 5. 写入订单（config_id 留空，is_manual = 1，价格使用前端传入值）
			priceStr := strconv.FormatFloat(req.Price, 'f', 2, 64)
			_, err := tx.ExecContext(ctx,
				`INSERT INTO lc_study_pledge_order (uid, cid, config_id, price, start_time, expire_time, is_manual, created_at)
				 VALUES (?, ?, 0, ?, ?, ?, 1, ?)`,
				req.UID, req.CID, priceStr, startTime, expireTimeStr, createdAt)
			if err != nil {
				return fmt.Errorf("写入订单失败")
			}

			return nil
		})
		return nil, txErr
	})

	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	InvalidateUserPledgeCache(req.UID)
	sendSuccess(w, nil, "添加成功")
}

func parseFactor(s string, pos int) (decimal.Decimal, int, error) {
	if pos >= len(s) {
		return decimal.Zero, pos, fmt.Errorf("意外的表达式结尾")
	}
	if s[pos] == '(' {
		pos++
		val, p, err := parseExpr(s, pos)
		if err != nil {
			return decimal.Zero, 0, err
		}
		if p >= len(s) || s[p] != ')' {
			return decimal.Zero, 0, fmt.Errorf("括号不匹配")
		}
		return val, p + 1, nil
	}
	// 解析数字（支持整数和小数）
	start := pos
	if s[pos] == '-' {
		pos++
	}
	for pos < len(s) && (s[pos] >= '0' && s[pos] <= '9' || s[pos] == '.') {
		pos++
	}
	if start == pos {
		return decimal.Zero, 0, fmt.Errorf("期望数字在位置 %d", pos)
	}
	numStr := s[start:pos]
	val, err := decimal.NewFromString(numStr)
	if err != nil {
		return decimal.Zero, 0, fmt.Errorf("无效数字: %s", numStr)
	}
	return val, pos, nil
}

// ================================
// 请求结构体
// ================================

// PledgeRule 单条质押规则：充值窗口期内充值阈值 或 单量窗口期内单量阈值 满足其一即授予 GrantDays 天密价。
// RechargeDays/RechargeAmount：统计最近 N 天内充值总额是否≥阈值，0 表示不启用该门槛
// OrderDays/OrderCount：统计最近 M 天内订单数是否≥阈值，0 表示不启用该门槛
// GrantDays：满足其一时授予的密价天数（必填 > 0）
// 每条至少一对门槛有效（充值或单量的窗口+阈值都>0）
type PledgeRule struct {
	RechargeDays   int    `json:"recharge_days"`
	RechargeAmount string `json:"recharge_amount"`
	OrderDays      int    `json:"order_days"`
	OrderCount     int    `json:"order_count"`
	GrantDays      int    `json:"grant_days"`
}

// PledgePurchaseOption is an independently priced direct-purchase duration.
type PledgePurchaseOption struct {
	Price string `json:"price"`
	Days  int    `json:"days"`
}

const (
	pledgeSourceAutomatic = 0
	pledgeSourceAdmin     = 1
	pledgeSourcePurchase  = 2
)

func ensurePledgePurchaseSchema(ctx context.Context) error {
	columns := []struct {
		name       string
		definition string
	}{
		{name: "allow_direct_purchase", definition: "TINYINT(1) NOT NULL DEFAULT 0 COMMENT '是否允许余额直购密价'"},
		{name: "purchase_options", definition: "LONGTEXT NULL COMMENT '直购套餐JSON'"},
	}
	for _, column := range columns {
		var count int
		if err := db.GetContext(ctx, &count, `
			SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'lc_study_pledge_config' AND COLUMN_NAME = ?
		`, column.name); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := db.ExecContext(ctx, "ALTER TABLE lc_study_pledge_config ADD COLUMN "+column.name+" "+column.definition); err != nil {
			return fmt.Errorf("add pledge config column %s: %w", column.name, err)
		}
	}
	return nil
}

func validatePledgePurchaseOptions(enabled bool, options []PledgePurchaseOption) ([]PledgePurchaseOption, error) {
	if len(options) > 20 {
		return nil, fmt.Errorf("直购套餐最多配置20种")
	}
	if enabled && len(options) == 0 {
		return nil, fmt.Errorf("开启直接购买后至少需要一个套餐")
	}
	normalized := make([]PledgePurchaseOption, 0, len(options))
	for i, option := range options {
		price, err := decimal.NewFromString(strings.TrimSpace(option.Price))
		if err != nil || !price.GreaterThan(decimal.Zero) {
			return nil, fmt.Errorf("第%d个直购套餐的价格必须大于0", i+1)
		}
		price = price.Round(2)
		if !price.GreaterThan(decimal.Zero) {
			return nil, fmt.Errorf("第%d个直购套餐的价格精度不足", i+1)
		}
		if option.Days <= 0 || option.Days > 3650 {
			return nil, fmt.Errorf("第%d个直购套餐的天数需在1到3650天之间", i+1)
		}
		normalized = append(normalized, PledgePurchaseOption{
			Price: price.StringFixed(2),
			Days:  option.Days,
		})
	}
	return normalized, nil
}

func calculatePledgePurchaseExpiry(now time.Time, currentExpiries []time.Time, days int) time.Time {
	baseExpire := now
	for _, expireTime := range currentExpiries {
		if expireTime.After(baseExpire) {
			baseExpire = expireTime
		}
	}
	return baseExpire.AddDate(0, 0, days)
}

// validatePledgeRules 校验规则数组：非空、逐条合法（金额可解析、至少一对门槛、grant_days>0），
// 并返回规范化后的规则（金额统一成两位小数字符串）。
func validatePledgeRules(rules []PledgeRule) ([]PledgeRule, error) {
	if len(rules) == 0 {
		return nil, fmt.Errorf("至少需要一条规则")
	}
	normalized := make([]PledgeRule, 0, len(rules))
	for i, rule := range rules {
		if rule.GrantDays <= 0 {
			return nil, fmt.Errorf("第%d条规则的授予天数必须大于0", i+1)
		}

		// 校验充值门槛
		rechargeStr := strings.TrimSpace(rule.RechargeAmount)
		rechargeDec := decimal.Zero
		hasRecharge := false
		if rechargeStr != "" {
			d, err := decimal.NewFromString(rechargeStr)
			if err != nil || d.IsNegative() {
				return nil, fmt.Errorf("第%d条规则的充值阈值无效", i+1)
			}
			rechargeDec = d
			if !d.IsZero() && rule.RechargeDays > 0 {
				hasRecharge = true
			}
		}

		// 校验单量门槛
		if rule.OrderCount < 0 {
			return nil, fmt.Errorf("第%d条规则的单量阈值不能为负", i+1)
		}
		if rule.OrderDays < 0 {
			return nil, fmt.Errorf("第%d条规则的单量窗口期不能为负", i+1)
		}
		hasOrder := rule.OrderCount > 0 && rule.OrderDays > 0

		// 至少一对门槛有效
		if !hasRecharge && !hasOrder {
			return nil, fmt.Errorf("第%d条规则需至少填写一对有效门槛（充值窗口期+阈值 或 单量窗口期+阈值）", i+1)
		}

		normalized = append(normalized, PledgeRule{
			RechargeDays:   rule.RechargeDays,
			RechargeAmount: rechargeDec.StringFixed(2),
			OrderDays:      rule.OrderDays,
			OrderCount:     rule.OrderCount,
			GrantDays:      rule.GrantDays,
		})
	}
	return normalized, nil
}

type AddPledgeConfigReq struct {
	Name                string                 `json:"name" validate:"required,max=100"`
	Fenlei              int64                  `json:"fenlei" validate:"required,gte=0"`
	DiscountFormula     string                 `json:"discount_formula" validate:"required,max=500"`
	Status              int                    `json:"status" validate:"oneof=0 1"`
	Rules               []PledgeRule           `json:"rules" validate:"required,min=1"`
	AllowDirectPurchase bool                   `json:"allow_direct_purchase"`
	PurchaseOptions     []PledgePurchaseOption `json:"purchase_options"`
}

type UpdatePledgeConfigReq struct {
	ID                  int64                  `json:"id" validate:"required,gt=0"`
	Name                string                 `json:"name" validate:"required,max=100"`
	Fenlei              int64                  `json:"fenlei" validate:"required,gte=0"`
	DiscountFormula     string                 `json:"discount_formula" validate:"required,max=500"`
	Status              int                    `json:"status" validate:"oneof=0 1"`
	Rules               []PledgeRule           `json:"rules" validate:"required,min=1"`
	AllowDirectPurchase bool                   `json:"allow_direct_purchase"`
	PurchaseOptions     []PledgePurchaseOption `json:"purchase_options"`
}

type DeletePledgeConfigReq struct {
	IDs []int64 `json:"ids" validate:"required,min=1"`
}

type AddPledgeOrderReq struct {
	UID       int64 `json:"uid" validate:"required,gt=0"`
	ConfigID  int64 `json:"config_id" validate:"required,gt=0"`
	RuleIndex int   `json:"rule_index" validate:"gte=0"` // 选中该配置 rules 数组的第几条，决定到期天数
}

type DeletePledgeOrderReq struct {
	IDs []int64 `json:"ids" validate:"required,min=1"`
}

// ================================
// 质押配置列表（列表页不使用缓存，直接查库 + 分页）
// ================================

func getPledgeConfigListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, pageSize, offset := getPageParams(r)

	name := r.URL.Query().Get("name")
	fenleiStr := r.URL.Query().Get("fenlei")
	statusStr := r.URL.Query().Get("status")

	var fenlei int64 = 0
	if fenleiStr != "" {
		if v, err := strconv.ParseInt(fenleiStr, 10, 64); err == nil {
			fenlei = v
		}
	}
	var status int = -1
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			status = v
		}
	}

	whereSQL := "WHERE 1=1"
	args := []interface{}{}
	if name != "" {
		whereSQL += " AND pc.name LIKE ?"
		args = append(args, "%"+name+"%")
	}
	if fenlei > 0 {
		whereSQL += " AND pc.fenlei = ?"
		args = append(args, fenlei)
	}
	if status != -1 {
		whereSQL += " AND pc.status = ?"
		args = append(args, status)
	}

	var total int
	if err := db.GetContext(ctx, &total,
		"SELECT COUNT(*) FROM lc_study_pledge_config pc "+whereSQL, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	query := `
		SELECT pc.id, pc.name, pc.fenlei, pc.days, pc.amount, pc.rules, pc.discount_formula,
		       pc.allow_direct_purchase, pc.purchase_options, pc.status, pc.created_at,
		       c.name as fenlei_name
		FROM lc_study_pledge_config pc
		LEFT JOIN lc_study_category c ON pc.fenlei = c.id
		` + whereSQL + `
		ORDER BY pc.id DESC
		LIMIT ? OFFSET ?`

	args = append(args, pageSize, offset)

	type rowType struct {
		ID                  int64           `db:"id"`
		Name                sql.NullString  `db:"name"`
		Fenlei              int64           `db:"fenlei"`
		Days                int             `db:"days"`
		Amount              decimal.Decimal `db:"amount"`
		Rules               sql.NullString  `db:"rules"`
		DiscountFormula     sql.NullString  `db:"discount_formula"`
		AllowDirectPurchase bool            `db:"allow_direct_purchase"`
		PurchaseOptions     sql.NullString  `db:"purchase_options"`
		Status              int             `db:"status"`
		CreatedAt           sql.NullTime    `db:"created_at"`
		FenleiName          sql.NullString  `db:"fenlei_name"`
	}

	var rows []rowType
	if err := db.SelectContext(ctx, &rows, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		createdAt := ""
		if row.CreatedAt.Valid {
			createdAt = row.CreatedAt.Time.Format("2006-01-02 15:04:05")
		}
		// 解析 rules JSON，NULL/空/非法一律兜底为空数组
		rules := make([]PledgeRule, 0)
		if row.Rules.Valid && strings.TrimSpace(row.Rules.String) != "" {
			_ = json.Unmarshal([]byte(row.Rules.String), &rules)
		}
		purchaseOptions := make([]PledgePurchaseOption, 0)
		if row.PurchaseOptions.Valid && strings.TrimSpace(row.PurchaseOptions.String) != "" {
			_ = json.Unmarshal([]byte(row.PurchaseOptions.String), &purchaseOptions)
		}
		records = append(records, map[string]interface{}{
			"id":                    row.ID,
			"name":                  toStr(row.Name),
			"fenlei":                row.Fenlei,
			"days":                  row.Days,
			"amount":                row.Amount,
			"rules":                 rules,
			"discount_formula":      toStr(row.DiscountFormula),
			"allow_direct_purchase": row.AllowDirectPurchase,
			"purchase_options":      purchaseOptions,
			"status":                row.Status,
			"created_at":            createdAt,
			"fenlei_name":           toStr(row.FenleiName),
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "ok")
}

// ================================
// 新增质押配置
// ================================

func addPledgeConfigHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req AddPledgeConfigReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	// 校验并规范化规则，同时派生旧列 days/amount（取首条规则，保运行时/调度器兼容）
	rules, err := validatePledgeRules(req.Rules)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	rulesJSON, err := json.Marshal(rules)
	if err != nil {
		sendError(w, "规则序列化失败", 500)
		return
	}
	legacyDays := rules[0].GrantDays
	legacyAmount := rules[0].RechargeAmount
	purchaseOptions, err := validatePledgePurchaseOptions(req.AllowDirectPurchase, req.PurchaseOptions)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	purchaseOptionsJSON, err := json.Marshal(purchaseOptions)
	if err != nil {
		sendError(w, "直购套餐序列化失败", 500)
		return
	}

	ctx := r.Context()

	// 检查该分类是否已有配置
	var existCount int
	db.GetContext(ctx, &existCount,
		"SELECT COUNT(*) FROM lc_study_pledge_config WHERE fenlei = ?", req.Fenlei)
	if existCount > 0 {
		sendError(w, "该分类已存在质押配置，请编辑现有配置或选择其他分类", 400)
		return
	}

	now := time.Now().Format("2006-01-02 15:04:05")
	query := `INSERT INTO lc_study_pledge_config
		(name, fenlei, days, amount, rules, discount_formula, allow_direct_purchase, purchase_options, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	result, err := db.ExecContext(ctx, query,
		req.Name, req.Fenlei, legacyDays, legacyAmount, string(rulesJSON), req.DiscountFormula,
		req.AllowDirectPurchase, string(purchaseOptionsJSON), req.Status, now)
	if err != nil {
		sendError(w, "新增失败", 500)
		return
	}

	lastId, _ := result.LastInsertId()
	sendSuccess(w, map[string]interface{}{"id": lastId}, "新增成功")
}

// ================================
// 更新质押配置
// ================================

func updatePledgeConfigHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req UpdatePledgeConfigReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	// 校验并规范化规则，同时派生旧列 days/amount（取首条规则，保运行时/调度器兼容）
	rules, err := validatePledgeRules(req.Rules)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	rulesJSON, err := json.Marshal(rules)
	if err != nil {
		sendError(w, "规则序列化失败", 500)
		return
	}
	legacyDays := rules[0].GrantDays
	legacyAmount := rules[0].RechargeAmount
	purchaseOptions, err := validatePledgePurchaseOptions(req.AllowDirectPurchase, req.PurchaseOptions)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	purchaseOptionsJSON, err := json.Marshal(purchaseOptions)
	if err != nil {
		sendError(w, "直购套餐序列化失败", 500)
		return
	}

	// 获取旧状态，检测配置是否刚被禁用。
	var oldStatus int
	_ = db.GetContext(r.Context(), &oldStatus,
		"SELECT status FROM lc_study_pledge_config WHERE id = ?", req.ID)

	ctx := r.Context()
	affectedUIDs := getPledgeUserIDsByConfigIDs(ctx, []int64{req.ID})
	query := `UPDATE lc_study_pledge_config
		SET name=?, fenlei=?, days=?, amount=?, rules=?, discount_formula=?, allow_direct_purchase=?, purchase_options=?, status=?
		WHERE id=?`
	err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, query,
			req.Name, req.Fenlei, legacyDays, legacyAmount, string(rulesJSON), req.DiscountFormula,
			req.AllowDirectPurchase, string(purchaseOptionsJSON), req.Status, req.ID); err != nil {
			return err
		}
		if req.Status == 0 && oldStatus == 1 {
			// 禁用是永久失效：把现有订单立即结束，重新启用配置也不会复活旧密价。
			if _, err := tx.ExecContext(ctx,
				"UPDATE lc_study_pledge_order SET expire_time = NOW() WHERE config_id = ? AND expire_time > NOW()",
				req.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		sendError(w, "更新失败", 500)
		return
	}

	// 配置状态会参与最终密价查询；及时清缓存可让停用立即生效。
	invalidatePledgeUserCaches(affectedUIDs)

	sendSuccess(w, nil, "更新成功")
}

// ================================
// 删除质押配置
// ================================

func deletePledgeConfigHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req DeletePledgeConfigReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.IDs))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_pledge_config WHERE id IN (" + placeholders + ")"

	ctx := r.Context()
	args := make([]interface{}, len(req.IDs))
	for i, id := range req.IDs {
		args[i] = id
	}
	affectedUIDs := getPledgeUserIDsByConfigIDs(ctx, req.IDs)
	if _, err := db.ExecContext(ctx,
		"UPDATE lc_study_pledge_order SET expire_time = NOW() WHERE config_id IN ("+placeholders+") AND expire_time > NOW()",
		args...); err != nil {
		sendError(w, "删除失败，现有密价失效处理失败", 500)
		return
	}
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "删除失败", 500)
		return
	}

	invalidatePledgeUserCaches(affectedUIDs)

	sendSuccess(w, nil, "删除成功")
}

// ================================
// 质押订单列表
// ================================

func getPledgeOrderListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, pageSize, offset := getPageParams(r)

	uidStr := r.URL.Query().Get("uid")
	configIdStr := r.URL.Query().Get("config_id")
	statusStr := r.URL.Query().Get("status")
	isManualStr := r.URL.Query().Get("is_manual")

	var uid int64 = 0
	if uidStr != "" {
		if v, err := strconv.ParseInt(uidStr, 10, 64); err == nil {
			uid = v
		}
	}
	var configId int64 = 0
	if configIdStr != "" {
		if v, err := strconv.ParseInt(configIdStr, 10, 64); err == nil {
			configId = v
		}
	}
	var isManual int = -1
	if isManualStr != "" {
		if v, err := strconv.Atoi(isManualStr); err == nil {
			isManual = v
		}
	}

	whereSQL := "WHERE 1=1"
	args := []interface{}{}
	if uid > 0 {
		whereSQL += " AND po.uid = ?"
		args = append(args, uid)
	}
	if configId > 0 {
		whereSQL += " AND po.config_id = ?"
		args = append(args, configId)
	}
	if isManual != -1 {
		whereSQL += " AND po.is_manual = ?"
		args = append(args, isManual)
	}

	// 状态过滤（按过期时间）
	if statusStr != "" {
		status, _ := strconv.Atoi(statusStr)
		now := time.Now().Format("2006-01-02 15:04:05")
		if status == -2 {
			whereSQL += " AND po.config_id != 0 AND (pc.id IS NULL OR pc.status != 1)"
		} else if status == -1 {
			whereSQL += " AND po.expire_time < ? AND (po.config_id = 0 OR pc.status = 1)"
		} else {
			whereSQL += " AND po.expire_time >= ? AND (po.config_id = 0 OR pc.status = 1)"
		}
		if status != -2 {
			args = append(args, now)
		}
	}

	var total int
	if err := db.GetContext(ctx, &total,
		`SELECT COUNT(*) FROM lc_study_pledge_order po
		 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id `+whereSQL, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	query := `
		SELECT po.id, po.uid, po.cid, po.config_id, po.price,
		       po.start_time, po.expire_time, po.is_manual, po.created_at,
		       pc.status AS config_status
		FROM lc_study_pledge_order po
		LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
		` + whereSQL + `
		ORDER BY po.created_at DESC
		LIMIT ? OFFSET ?`

	args = append(args, pageSize, offset)

	type rowType struct {
		ID           int64           `db:"id"`
		UID          int64           `db:"uid"`
		Cid          int64           `db:"cid"`
		ConfigID     int64           `db:"config_id"`
		Price        decimal.Decimal `db:"price"`
		StartTime    sql.NullTime    `db:"start_time"`
		ExpireTime   sql.NullTime    `db:"expire_time"`
		IsManual     int64           `db:"is_manual"`
		CreatedAt    sql.NullTime    `db:"created_at"`
		ConfigStatus sql.NullInt64   `db:"config_status"`
	}

	var rows []rowType
	if err := db.SelectContext(ctx, &rows, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	now := time.Now()
	for _, row := range rows {
		status := 0
		var expireTimeStr string
		if row.ExpireTime.Valid {
			expireTimeStr = row.ExpireTime.Time.Format("2006-01-02 15:04:05")
			if row.ExpireTime.Time.Before(now) {
				status = -1
			}
		}
		if row.ConfigID != 0 && (!row.ConfigStatus.Valid || row.ConfigStatus.Int64 != 1) {
			status = -2
		}
		startTimeStr := ""
		if row.StartTime.Valid {
			startTimeStr = row.StartTime.Time.Format("2006-01-02 15:04:05")
		}
		createdAtStr := ""
		if row.CreatedAt.Valid {
			createdAtStr = row.CreatedAt.Time.Format("2006-01-02 15:04:05")
		}
		records = append(records, map[string]interface{}{
			"id":          row.ID,
			"uid":         row.UID,
			"cid":         row.Cid,
			"config_id":   row.ConfigID,
			"price":       row.Price,
			"start_time":  startTimeStr,
			"expire_time": expireTimeStr,
			"is_manual":   row.IsManual,
			"created_at":  createdAtStr,
			"status":      status,
		})
	}

	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "ok")
}

// ================================
// 手动添加质押订单（强事务 + singleflight 防抖 + 缓存）
// ================================

func addPledgeOrderHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req AddPledgeOrderReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	ctx := r.Context()

	// singleflight 防抖：uid+config_id 组合作为 key，防止前端连点
	sfgKey := fmt.Sprintf("add_pledge:%d:%d", req.UID, req.ConfigID)
	_, err, _ = pledgeSfg.Do(sfgKey, func() (interface{}, error) {
		// 使用强事务封装：原子性保证
		txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			// 1. 验证用户（FOR UPDATE 行锁，防止并发创建）
			var userCount int
			if err := tx.GetContext(ctx, &userCount,
				"SELECT COUNT(*) FROM lc_study_user WHERE uid = ?", req.UID); err != nil {
				return fmt.Errorf("查询用户失败")
			}
			if userCount == 0 {
				return fmt.Errorf("用户不存在")
			}

			// 2. 获取质押配置（FOR UPDATE 行锁）
			type configRow struct {
				ID              int64           `db:"id"`
				Name            sql.NullString  `db:"name"`
				Fenlei          int64           `db:"fenlei"`
				Days            int             `db:"days"`
				Amount          decimal.Decimal `db:"amount"`
				Rules           sql.NullString  `db:"rules"`
				DiscountFormula sql.NullString  `db:"discount_formula"`
			}
			var config configRow
			if err := tx.GetContext(ctx, &config,
				"SELECT id, name, fenlei, days, amount, rules, discount_formula FROM lc_study_pledge_config WHERE id = ? AND status = 1 FOR UPDATE", req.ConfigID); err != nil {
				if err == sql.ErrNoRows {
					return fmt.Errorf("质押配置不存在或已停用")
				}
				return fmt.Errorf("查询配置失败")
			}

			// 2.1 解析 rules，按 RuleIndex 选中规则的天数作为到期天数；rules 为空则回退旧列 config.Days
			pledgeDays := config.Days
			if config.Rules.Valid && strings.TrimSpace(config.Rules.String) != "" {
				var rules []PledgeRule
				if uErr := json.Unmarshal([]byte(config.Rules.String), &rules); uErr == nil && len(rules) > 0 {
					if req.RuleIndex < 0 || req.RuleIndex >= len(rules) {
						return fmt.Errorf("选中的规则不存在")
					}
					pledgeDays = rules[req.RuleIndex].GrantDays
				}
			}
			if pledgeDays <= 0 {
				return fmt.Errorf("质押天数异常")
			}

			// 3. 根据 fenlei 从缓存查询 class 表中 fenlei 字段等于该分类的所有商品
			fenlei := config.Fenlei
			classItems := QueryClassesFromCache(0, "", -1, strconv.FormatInt(fenlei, 10), "", "")
			if len(classItems) == 0 {
				return fmt.Errorf("该分类下暂无商品，无法计算价格")
			}

			// 4. 获取价格精度配置 jg_price_scale
			priceScale := 2
			priceScaleStr, _ := GetConfigFromDB("jg_price_scale")
			if priceScaleStr != "" {
				if ps, pErr := strconv.Atoi(priceScaleStr); pErr == nil && ps > 0 {
					priceScale = ps
				}
			}

			// 5. 遍历所有商品，分别为每个商品计算价格并创建质押订单
			formula := toStr(config.DiscountFormula)
			now := time.Now()
			startTime := now.Format("2006-01-02 15:04:05")
			expireTime := now.AddDate(0, 0, pledgeDays).Format("2006-01-02 15:04:05")
			createdAt := now.Format("2006-01-02 15:04:05")
			nowStr := now.Format("2006-01-02 15:04:05")
			insertQuery := `INSERT INTO lc_study_pledge_order (uid, cid, config_id, price, start_time, expire_time, is_manual, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

			createdOrders := make([]map[string]interface{}, 0, len(classItems))
			for _, classItem := range classItems {
				// 检查该用户该商品(cid)是否已有未过期质押（统一 uid+cid 口径，与单独添加一致）
				var existCount int
				if err := tx.GetContext(ctx, &existCount,
					`SELECT COUNT(*) FROM lc_study_pledge_order po
					 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
					 WHERE po.uid = ? AND po.cid = ? AND po.expire_time >= ?
					   AND (po.config_id = 0 OR pc.status = 1) FOR UPDATE`,
					req.UID, classItem.Cid, nowStr); err != nil {
					return fmt.Errorf("查询质押失败")
				}
				if existCount > 0 {
					continue // 已有则跳过，不阻断其他商品
				}

				// 计算价格
				var calculatedPrice decimal.Decimal
				if formula == "" {
					calculatedPrice = config.Amount
				} else {
					cp, calcErr := evaluateFormula(formula, classItem.Price, priceScale)
					if calcErr != nil {
						return fmt.Errorf("商品[%s]价格公式计算失败: %w", classItem.Name, calcErr)
					}
					calculatedPrice = cp
				}

				// 写入订单
				result, err := tx.ExecContext(ctx, insertQuery,
					req.UID, classItem.Cid, req.ConfigID, calculatedPrice.String(), startTime, expireTime, 1, createdAt)
				if err != nil {
					return fmt.Errorf("写入订单失败")
				}
				id, _ := result.LastInsertId()
				createdOrders = append(createdOrders, map[string]interface{}{
					"id":    id,
					"cid":   classItem.Cid,
					"name":  classItem.Name,
					"price": calculatedPrice.String(),
				})
			}

			if len(createdOrders) == 0 {
				return fmt.Errorf("该用户已有该配置下所有商品的质押订单")
			}

			return nil
		})
		return nil, txErr
	})

	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	InvalidateUserPledgeCache(req.UID)
	sendSuccess(w, nil, "手动添加成功")
}

// ================================
// 删除质押订单
// ================================

func deletePledgeOrderHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req DeletePledgeOrderReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.IDs))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_pledge_order WHERE id IN (" + placeholders + ")"

	ctx := r.Context()
	args := make([]interface{}, len(req.IDs))
	for i, id := range req.IDs {
		args[i] = id
	}
	var targetUids []int64
	db.SelectContext(ctx, &targetUids, "SELECT DISTINCT uid FROM lc_study_pledge_order WHERE id IN ("+placeholders+")", args...)
	if _, err := db.ExecContext(ctx, query, args...); err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	for _, u := range targetUids {
		InvalidateUserPledgeCache(u)
	}
	sendSuccess(w, nil, "删除成功")
}

// ================================
// 用户自动补全
// ================================

func getUserAutoCompleteHandler(w http.ResponseWriter, r *http.Request) {
	keyword := r.URL.Query().Get("keyword")
	if keyword == "" {
		sendSuccess(w, []interface{}{}, "ok")
		return
	}

	ctx := r.Context()
	query := "SELECT uid, user FROM lc_study_user WHERE user LIKE ? LIMIT 20"
	var rows []struct {
		UID      int64          `db:"uid"`
		Username sql.NullString `db:"user"`
	}
	if err := db.SelectContext(ctx, &rows, query, "%"+keyword+"%"); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		records = append(records, map[string]interface{}{
			"uid":      row.UID,
			"username": toStr(row.Username),
		})
	}
	sendSuccess(w, records, "ok")
}

// ================================
// 质押配置下拉列表（用于订单添加，带缓存）
// ================================

// ================================
// 按UID精确搜索用户（用于手动添加订单）
// ================================

// ================================
// 获取父级分类列表（用于配置选择，带缓存）
// ================================

func getFenleiOptionsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// singleflight
	data, err, _ := pledgeSfg.Do("pledge_fenlei_options", func() (interface{}, error) {
		if item := PledgeFenleiOptionsCache.Get("all"); item != nil {
			return item.Value(), nil
		}
		query := `SELECT id, name FROM lc_study_category WHERE status = 1 ORDER BY sort DESC, id DESC`
		type rowType struct {
			ID   int64          `db:"id"`
			Name sql.NullString `db:"name"`
		}
		var rows []rowType
		if err := db.SelectContext(ctx, &rows, query); err != nil {
			return nil, fmt.Errorf("查询分类失败: %w", err)
		}
		items := make([]*FenleiOptionCacheItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, &FenleiOptionCacheItem{
				ID:   row.ID,
				Name: toStr(row.Name),
			})
		}
		PledgeFenleiOptionsCache.Set("all", items, CacheDefaultTTL)
		return items, nil
	})
	if err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	items, ok := data.([]*FenleiOptionCacheItem)
	if !ok {
		sendError(w, "数据格式错误", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		records = append(records, map[string]interface{}{
			"id":   item.ID,
			"name": item.Name,
		})
	}
	sendSuccess(w, records, "ok")
}

// ================================
// 检查质押是否有效
// ================================

func checkPledgeValidHandler(w http.ResponseWriter, r *http.Request) {
	uidStr := r.URL.Query().Get("uid")
	cidStr := r.URL.Query().Get("cid")

	if uidStr == "" || cidStr == "" {
		sendError(w, "缺少参数", 400)
		return
	}

	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil {
		sendError(w, "uid参数错误", 400)
		return
	}
	cid, err := strconv.ParseInt(cidStr, 10, 64)
	if err != nil {
		sendError(w, "cid参数错误", 400)
		return
	}

	type pledgeRow struct {
		ID         int64           `db:"id"`
		ExpireTime sql.NullTime    `db:"expire_time"`
		Price      sql.NullFloat64 `db:"price"`
	}

	var pledge pledgeRow
	ctx := r.Context()
	if err := db.GetContext(ctx, &pledge,
		`SELECT po.id, po.expire_time, po.price
		 FROM lc_study_pledge_order po
		 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
		 WHERE po.uid = ? AND po.cid = ? AND (po.config_id = 0 OR pc.status = 1)
		 ORDER BY po.expire_time DESC LIMIT 1`,
		uid, cid); err != nil {
		if err == sql.ErrNoRows {
			sendSuccess(w, map[string]interface{}{"valid": false, "reason": "暂无质押"}, "ok")
			return
		}
		sendError(w, "查询失败", 500)
		return
	}

	now := time.Now()
	var expireTimeStr string
	var expireTime time.Time
	if pledge.ExpireTime.Valid {
		expireTime = pledge.ExpireTime.Time
		expireTimeStr = expireTime.Format("2006-01-02 15:04:05")
	}

	isValid := expireTimeStr != "" && expireTime.After(now)
	result := map[string]interface{}{
		"valid":  isValid,
		"id":     pledge.ID,
		"reason": "质押有效",
	}
	if !isValid && expireTimeStr != "" {
		result["reason"] = "质押已过期"
	}
	if isValid {
		result["expire_time"] = expireTimeStr
		if pledge.Price.Valid {
			result["price"] = pledge.Price.Float64
		}
	}

	sendSuccess(w, result, "ok")
}

// ================================
// 用户端 - 质押配置列表（实时返回规则资格与当前生效状态）
// ================================

func getPledgeClassListHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := mustGetUID(r)

	// 1. 查询配置列表（不再走缓存，因为需要实时计算 eligible）
	query := `SELECT id, name, fenlei, rules, discount_formula, allow_direct_purchase, purchase_options
		FROM lc_study_pledge_config WHERE status = 1 ORDER BY id ASC`
	type configRow struct {
		ID                  int64          `db:"id"`
		Name                sql.NullString `db:"name"`
		Fenlei              int64          `db:"fenlei"`
		Rules               sql.NullString `db:"rules"`
		DiscountFormula     sql.NullString `db:"discount_formula"`
		AllowDirectPurchase bool           `db:"allow_direct_purchase"`
		PurchaseOptions     sql.NullString `db:"purchase_options"`
	}
	var configRows []configRow
	if err := db.SelectContext(ctx, &configRows, query); err != nil {
		sendError(w, "查询配置失败", 500)
		return
	}

	type ConfigWithRules struct {
		ID                  int64
		Name                string
		Fenlei              int64
		Rules               []PledgeRule
		DiscountFormula     string
		AllowDirectPurchase bool
		PurchaseOptions     []PledgePurchaseOption
	}
	configs := make([]ConfigWithRules, 0, len(configRows))
	for _, row := range configRows {
		var rules []PledgeRule
		if row.Rules.Valid && row.Rules.String != "" {
			if err := json.Unmarshal([]byte(row.Rules.String), &rules); err != nil {
				log.Printf("解析配置 %d 的 rules 失败: %v", row.ID, err)
				rules = []PledgeRule{}
			}
		}
		purchaseOptions := make([]PledgePurchaseOption, 0)
		if row.PurchaseOptions.Valid && strings.TrimSpace(row.PurchaseOptions.String) != "" {
			if err := json.Unmarshal([]byte(row.PurchaseOptions.String), &purchaseOptions); err != nil {
				log.Printf("解析配置 %d 的 purchase_options 失败: %v", row.ID, err)
				purchaseOptions = []PledgePurchaseOption{}
			}
		}
		configs = append(configs, ConfigWithRules{
			ID:                  row.ID,
			Name:                toStr(row.Name),
			Fenlei:              row.Fenlei,
			Rules:               rules,
			DiscountFormula:     toStr(row.DiscountFormula),
			AllowDirectPurchase: row.AllowDirectPurchase,
			PurchaseOptions:     purchaseOptions,
		})
	}

	// 2. 按每条规则各自的窗口期统计用户充值/单量（窗口期去重，各查一次并缓存）
	//    key: 窗口天数 ->
	//      maxRechargeByDays: 该窗口内【单笔最大】充值到账金额（充值是"单笔达标"而非累计）
	//      orderCountByDays:  该窗口内订单条数
	// 充值从资金日志 lc_study_logs 查，覆盖在线充值/代理加款/跨户加款三种来源；
	// consume_amount 为正表示到账（"加款" title 同时用于扣款侧的负数，须过滤 > 0）。
	maxRechargeByDays := make(map[int]decimal.Decimal)
	orderCountByDays := make(map[int]int)

	if uid > 0 && len(configs) > 0 {
		rechargeDaysSet := make(map[int]struct{})
		orderDaysSet := make(map[int]struct{})
		for _, cfg := range configs {
			for _, rule := range cfg.Rules {
				if rule.RechargeDays > 0 {
					rechargeDaysSet[rule.RechargeDays] = struct{}{}
				}
				if rule.OrderDays > 0 {
					orderDaysSet[rule.OrderDays] = struct{}{}
				}
			}
		}

		// 每个不同的充值窗口期查一次：取窗口内单笔最大到账金额
		for days := range rechargeDaysSet {
			var maxMoney sql.NullString
			rechargeQuery := `SELECT COALESCE(MAX(CAST(consume_amount AS DECIMAL(20,4))), 0) as max_amount
				FROM lc_study_logs
				WHERE uid = ?
				  AND title IN ('在线充值', '加款', '跨户加款')
				  AND CAST(consume_amount AS DECIMAL(20,4)) > 0
				  AND operation_time >= DATE_SUB(NOW(), INTERVAL ? DAY)`
			if err := db.GetContext(ctx, &maxMoney, rechargeQuery, uid, days); err != nil {
				log.Printf("查询用户充值失败(窗口%d天): %v", days, err)
				maxRechargeByDays[days] = decimal.Zero
			} else if maxMoney.Valid {
				maxRechargeByDays[days], _ = decimal.NewFromString(maxMoney.String)
			}
		}

		// 每个不同的单量窗口期查一次
		for days := range orderDaysSet {
			var cnt int
			orderQuery := `SELECT COUNT(*) as count
				FROM lc_study_order
				WHERE uid = ? AND addtime >= DATE_SUB(NOW(), INTERVAL ? DAY)`
			if err := db.GetContext(ctx, &cnt, orderQuery, uid, days); err != nil {
				log.Printf("查询用户订单数失败(窗口%d天): %v", days, err)
			}
			orderCountByDays[days] = cnt
		}
	}

	// 3. 批量查询当前用户对这些配置的有效质押（只查未过期的，取每个 config_id 的最新 expire_time）
	type pledgeStatus struct {
		ConfigID   int64        `db:"config_id"`
		ExpireTime sql.NullTime `db:"expire_time"`
		Source     int          `db:"source"`
	}
	var pledgeRows []pledgeStatus
	now := time.Now()
	autoReviewDeadline := now.Add(pledgeAutoExtensionWindow)
	if uid > 0 && len(configs) > 0 {
		placeholders := make([]string, len(configs))
		args := make([]interface{}, 0, len(configs)+2)
		args = append(args, uid)
		for i, cfg := range configs {
			placeholders[i] = "?"
			args = append(args, cfg.ID) // 第 2~N 个参数：config_ids
		}
		args = append(args, now.Format("2006-01-02 15:04:05")) // 最后一个参数：now

		// 同一配置按最早到期时间进入自动复核，确保整组商品不会部分提前失效。
		pledgeQuery := fmt.Sprintf(
			`SELECT config_id, MIN(expire_time) as expire_time, MAX(is_manual) as source FROM lc_study_pledge_order
		 WHERE uid = ? AND config_id IN (%s) AND expire_time >= ?
		 GROUP BY config_id`,
			strings.Join(placeholders, ","))

		if err := db.SelectContext(ctx, &pledgeRows, pledgeQuery, args...); err != nil {
			log.Printf("查询用户质押状态失败: %v", err)
		}
	}
	// map[configID] -> expire_time（仅含有效质押）
	type activePledgeStatus struct {
		ExpireTime time.Time
		Source     int
	}
	pledgeMap := make(map[int64]activePledgeStatus, len(pledgeRows))
	for _, row := range pledgeRows {
		if row.ExpireTime.Valid {
			pledgeMap[row.ConfigID] = activePledgeStatus{ExpireTime: row.ExpireTime.Time, Source: row.Source}
		}
	}

	// 4. 组装返回数据
	records := make([]map[string]interface{}, 0, len(configs))
	for _, cfg := range configs {
		pledgeStatus, isPledged := pledgeMap[cfg.ID]
		expireTime := pledgeStatus.ExpireTime
		canAutoExtend := isPledged && pledgeStatus.Source == pledgeSourceAutomatic

		// 为每条规则计算 eligible
		type RuleWithEligibility struct {
			RechargeDays   int    `json:"recharge_days"`
			RechargeAmount string `json:"recharge_amount"`
			OrderDays      int    `json:"order_days"`
			OrderCount     int    `json:"order_count"`
			GrantDays      int    `json:"grant_days"`
			Eligible       bool   `json:"eligible"`
		}
		rulesWithEligibility := make([]RuleWithEligibility, 0, len(cfg.Rules))

		for _, rule := range cfg.Rules {
			// 检查充值条件（该规则窗口内是否有【单笔】充值到账 >= 阈值）
			rechargeOK := false
			if rule.RechargeDays > 0 {
				ruleAmount, err := decimal.NewFromString(rule.RechargeAmount)
				if err == nil && ruleAmount.GreaterThan(decimal.Zero) {
					rechargeOK = maxRechargeByDays[rule.RechargeDays].GreaterThanOrEqual(ruleAmount)
				}
			}

			// 检查订单条件（用该规则自己的窗口期统计值）
			orderOK := false
			if rule.OrderDays > 0 && rule.OrderCount > 0 {
				orderOK = orderCountByDays[rule.OrderDays] >= rule.OrderCount
			}

			// 满足其一即可
			eligible := rechargeOK || orderOK

			rulesWithEligibility = append(rulesWithEligibility, RuleWithEligibility{
				RechargeDays:   rule.RechargeDays,
				RechargeAmount: rule.RechargeAmount,
				OrderDays:      rule.OrderDays,
				OrderCount:     rule.OrderCount,
				GrantDays:      rule.GrantDays,
				Eligible:       eligible,
			})
		}

		record := map[string]interface{}{
			"id":                    cfg.ID,
			"name":                  cfg.Name,
			"fenlei":                cfg.Fenlei,
			"rules":                 rulesWithEligibility,
			"is_pledged":            isPledged,
			"expiring_soon":         false,
			"expire_time":           "",
			"allow_direct_purchase": cfg.AllowDirectPurchase,
			"purchase_options":      cfg.PurchaseOptions,
			"entitlement_source":    pledgeStatus.Source,
			"can_auto_extend":       canAutoExtend,
		}

		if isPledged {
			record["expire_time"] = expireTime.Format("2006-01-02 15:04:05")
			// 进入自动复核窗口后由到期检查任务决定是否延期。
			if canAutoExtend && expireTime.After(now) && !expireTime.After(autoReviewDeadline) {
				record["expiring_soon"] = true
			}
		}
		// 【修复3】删除了 else 分支里错误给“未质押商品”添加 expiring_soon 的迷惑行为

		records = append(records, record)
	}
	sendSuccess(w, records, "ok")
}

// ================================
// 用户端 - 发起质押（开通）
// ================================

type PledgeClassReq struct {
	ConfigID  int64 `json:"config_id" validate:"required,gt=0"`
	RuleIndex int   `json:"rule_index" validate:"gte=0"` // 选中该配置 rules 数组的第几条
}

type PurchasePledgeClassReq struct {
	ConfigID      int64  `json:"config_id" validate:"required,gt=0"`
	OptionIndex   int    `json:"option_index" validate:"gte=0"`
	ExpectedPrice string `json:"expected_price" validate:"required"`
	ExpectedDays  int    `json:"expected_days" validate:"required,gt=0"`
}

type pledgePurchaseResult struct {
	ExpireTime string `json:"expire_time"`
	PaidAmount string `json:"paid_amount"`
	Balance    string `json:"balance"`
	Days       int    `json:"days"`
}

// checkPledgeRuleEligible 校验用户是否满足指定规则（单笔充值达标 或 窗口内单量达标，满足其一）。
// 与列表接口 getPledgeClassListHandler 口径一致：充值查 lc_study_logs 单笔到账，单量查 lc_study_order。
func checkPledgeRuleEligible(ctx context.Context, uid int64, rule PledgeRule) bool {
	// 充值：窗口内是否有单笔到账 >= 阈值
	if rule.RechargeDays > 0 {
		if ruleAmount, err := decimal.NewFromString(rule.RechargeAmount); err == nil && ruleAmount.GreaterThan(decimal.Zero) {
			var maxMoney sql.NullString
			q := `SELECT COALESCE(MAX(CAST(consume_amount AS DECIMAL(20,4))), 0)
				FROM lc_study_logs
				WHERE uid = ? AND title IN ('在线充值', '加款', '跨户加款')
				  AND CAST(consume_amount AS DECIMAL(20,4)) > 0
				  AND operation_time >= DATE_SUB(NOW(), INTERVAL ? DAY)`
			if err := db.GetContext(ctx, &maxMoney, q, uid, rule.RechargeDays); err == nil && maxMoney.Valid {
				if maxDec, e := decimal.NewFromString(maxMoney.String); e == nil && maxDec.GreaterThanOrEqual(ruleAmount) {
					return true
				}
			}
		}
	}
	// 单量：窗口内订单数是否 >= 阈值
	if rule.OrderDays > 0 && rule.OrderCount > 0 {
		var cnt int
		q := `SELECT COUNT(*) FROM lc_study_order WHERE uid = ? AND addtime >= DATE_SUB(NOW(), INTERVAL ? DAY)`
		if err := db.GetContext(ctx, &cnt, q, uid, rule.OrderDays); err == nil && cnt >= rule.OrderCount {
			return true
		}
	}
	return false
}

func addPledgeClassHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}

	var req PledgeClassReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "无法获取用户身份", 401)
		return
	}
	if err := requireUserPledgeLevel(r.Context(), uid); err != nil {
		sendError(w, err.Error(), 403)
		return
	}

	sfgKey := fmt.Sprintf("add_pledge:%d:%d", uid, req.ConfigID)
	_, err, _ = pledgeSfg.Do(sfgKey, func() (interface{}, error) {
		txErr := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
			// 1. 验证配置存在且启用（FOR UPDATE 行锁）
			type configRow struct {
				ID              int64          `db:"id"`
				Name            sql.NullString `db:"name"`
				Fenlei          int64          `db:"fenlei"`
				Rules           sql.NullString `db:"rules"`
				DiscountFormula sql.NullString `db:"discount_formula"`
			}
			var config configRow
			if err := tx.GetContext(r.Context(), &config,
				"SELECT id, name, fenlei, rules, discount_formula FROM lc_study_pledge_config WHERE id = ? AND status = 1 FOR UPDATE",
				req.ConfigID); err != nil {
				if err == sql.ErrNoRows {
					return fmt.Errorf("质押配置不存在或已停用")
				}
				return fmt.Errorf("查询配置失败")
			}

			// 2. 解析规则，取选中的那条
			var rules []PledgeRule
			if config.Rules.Valid && config.Rules.String != "" {
				_ = json.Unmarshal([]byte(config.Rules.String), &rules)
			}
			if len(rules) == 0 {
				return fmt.Errorf("该配置暂无规则")
			}
			if req.RuleIndex < 0 || req.RuleIndex >= len(rules) {
				return fmt.Errorf("选中的规则不存在")
			}
			selectedRule := rules[req.RuleIndex]
			if selectedRule.GrantDays <= 0 {
				return fmt.Errorf("规则天数异常")
			}

			// 3. 后端重新校验该规则条件（防前端篡改）
			if !checkPledgeRuleEligible(r.Context(), uid, selectedRule) {
				return fmt.Errorf("您暂不满足该规则的开通条件")
			}

			// 4. 查询 fenlei 下所有商品
			fenlei := config.Fenlei
			classItems := QueryClassesFromCache(0, "", -1, strconv.FormatInt(fenlei, 10), "", "")
			if len(classItems) == 0 {
				return fmt.Errorf("该分类下暂无商品，无法开通")
			}

			// 5. 价格精度
			priceScale := 2
			priceScaleStr, _ := GetConfigFromDB("jg_price_scale")
			if priceScaleStr != "" {
				if ps, pErr := strconv.Atoi(priceScaleStr); pErr == nil && ps > 0 {
					priceScale = ps
				}
			}

			// 6. 遍历写入订单（is_manual = 0 表示用户自主开通；免费开通，不扣费）
			//    到期时间按选中规则的 GrantDays 计算
			formula := toStr(config.DiscountFormula)
			now := time.Now()
			startTime := now.Format("2006-01-02 15:04:05")
			expireTime := now.AddDate(0, 0, selectedRule.GrantDays).Format("2006-01-02 15:04:05")
			createdAt := now.Format("2006-01-02 15:04:05")
			nowStr := now.Format("2006-01-02 15:04:05")
			insertQuery := `INSERT INTO lc_study_pledge_order (uid, cid, config_id, price, start_time, expire_time, is_manual, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

			createdCount := 0
			for _, classItem := range classItems {
				// 统一 uid+cid 未过期口径，避免同商品重复质押
				var existCount int
				if err := tx.GetContext(r.Context(), &existCount,
					`SELECT COUNT(*) FROM lc_study_pledge_order po
					 LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
					 WHERE po.uid = ? AND po.cid = ? AND po.expire_time >= ?
					   AND (po.config_id = 0 OR pc.status = 1) FOR UPDATE`,
					uid, classItem.Cid, nowStr); err != nil {
					return fmt.Errorf("查询质押失败")
				}
				if existCount > 0 {
					continue
				}

				var calculatedPrice decimal.Decimal
				if formula == "" {
					calculatedPrice = decimal.Zero
				} else {
					cp, calcErr := evaluateFormula(formula, classItem.Price, priceScale)
					if calcErr != nil {
						return fmt.Errorf("商品[%s]价格公式计算失败: %w", classItem.Name, calcErr)
					}
					calculatedPrice = cp
				}

				if _, err := tx.ExecContext(r.Context(), insertQuery,
					uid, classItem.Cid, req.ConfigID, calculatedPrice.String(),
					startTime, expireTime, 0, createdAt); err != nil {
					return fmt.Errorf("写入订单失败")
				}
				createdCount++
			}

			if createdCount == 0 {
				return fmt.Errorf("您已拥有该配置下所有商品的质押，无需重复操作")
			}

			// 7. 记录日志（免费开通，无金额变动）
			logContent := fmt.Sprintf("质押[%s]开通成功，授予 %d 天密价（免费）", toStr(config.Name), selectedRule.GrantDays)
			var userMoney string
			userMoneyDec := decimal.Zero
			if e := tx.QueryRow("SELECT COALESCE(money,'0') FROM lc_study_user WHERE uid = ?", uid).Scan(&userMoney); e == nil {
				userMoneyDec, _ = decimal.NewFromString(userMoney)
			}
			_ = insertLog("用户质押开通", logContent, decimal.Zero, userMoneyDec, uid)

			return nil
		})
		return nil, txErr
	})

	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	InvalidateUserPledgeCache(uid)
	sendSuccess(w, nil, "开通成功")
}

// purchasePledgeClassHandler purchases or extends a configuration entitlement with account balance.
// Purchased entitlements use source=2 and never enter the automatic eligibility extension scheduler.
func purchasePledgeClassHandler(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		sendError(w, "读取请求失败", 400)
		return
	}
	var req PurchasePledgeClassReq
	if err := json.Unmarshal(body, &req); err != nil {
		sendError(w, "参数格式错误", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "无法获取用户身份", 401)
		return
	}

	resultValue, err, _ := pledgeSfg.Do(fmt.Sprintf("purchase_pledge:%d:%d:%d", uid, req.ConfigID, req.OptionIndex), func() (interface{}, error) {
		var purchaseResult pledgePurchaseResult
		txErr := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
			type purchaseConfigRow struct {
				ID                  int64          `db:"id"`
				Name                sql.NullString `db:"name"`
				Fenlei              int64          `db:"fenlei"`
				DiscountFormula     sql.NullString `db:"discount_formula"`
				AllowDirectPurchase bool           `db:"allow_direct_purchase"`
				PurchaseOptions     sql.NullString `db:"purchase_options"`
			}
			var config purchaseConfigRow
			if err := tx.GetContext(r.Context(), &config, `
				SELECT id, name, fenlei, discount_formula, allow_direct_purchase, purchase_options
				FROM lc_study_pledge_config
				WHERE id = ? AND status = 1
				FOR UPDATE
			`, req.ConfigID); err != nil {
				if err == sql.ErrNoRows {
					return fmt.Errorf("密价配置不存在或已停用")
				}
				return fmt.Errorf("查询密价配置失败")
			}
			if !config.AllowDirectPurchase {
				return fmt.Errorf("该密价暂未开放直接购买")
			}

			var options []PledgePurchaseOption
			if config.PurchaseOptions.Valid {
				_ = json.Unmarshal([]byte(config.PurchaseOptions.String), &options)
			}
			normalizedOptions, optionsErr := validatePledgePurchaseOptions(true, options)
			if optionsErr != nil {
				return fmt.Errorf("直购套餐配置异常")
			}
			if req.OptionIndex < 0 || req.OptionIndex >= len(normalizedOptions) {
				return fmt.Errorf("所选直购套餐不存在")
			}
			selectedOption := normalizedOptions[req.OptionIndex]
			purchasePrice, _ := decimal.NewFromString(selectedOption.Price)
			expectedPrice, expectedPriceErr := decimal.NewFromString(strings.TrimSpace(req.ExpectedPrice))
			if expectedPriceErr != nil || !expectedPrice.Equal(purchasePrice) || req.ExpectedDays != selectedOption.Days {
				return fmt.Errorf("直购套餐已更新，请刷新页面后重新选择")
			}

			var balanceStr string
			if err := tx.GetContext(r.Context(), &balanceStr,
				"SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ? FOR UPDATE", uid); err != nil {
				return fmt.Errorf("用户余额查询失败")
			}
			balance, err := decimal.NewFromString(balanceStr)
			if err != nil {
				return fmt.Errorf("用户余额异常")
			}
			if balance.LessThan(purchasePrice) {
				return fmt.Errorf("余额不足，需要 %s%s", FormatPrice(purchasePrice, r.Context()), GetCurrencyName(r.Context()))
			}

			type activeOrderRow struct {
				CID        int64     `db:"cid"`
				ConfigID   int64     `db:"config_id"`
				ExpireTime time.Time `db:"expire_time"`
			}
			var activeOrders []activeOrderRow
			if err := tx.SelectContext(r.Context(), &activeOrders, `
				SELECT po.cid, po.config_id, po.expire_time
				FROM lc_study_pledge_order po
				LEFT JOIN lc_study_pledge_config pc ON po.config_id = pc.id
				WHERE po.uid = ? AND po.expire_time > NOW()
				  AND (po.config_id = 0 OR pc.status = 1)
				FOR UPDATE
			`, uid); err != nil {
				return fmt.Errorf("查询现有密价失败")
			}
			classItems := QueryClassesFromCache(0, "", 1, strconv.FormatInt(config.Fenlei, 10), "", "")
			targetCIDMap := make(map[int64]bool, len(classItems))
			for _, classItem := range classItems {
				targetCIDMap[classItem.Cid] = true
			}

			now := time.Now()
			activeCIDMap := make(map[int64]bool, len(activeOrders))
			hasCurrentConfig := false
			currentConfigExpiries := make([]time.Time, 0, len(activeOrders))
			for _, order := range activeOrders {
				if targetCIDMap[order.CID] && order.ConfigID != req.ConfigID {
					return fmt.Errorf("当前分类存在其他有效密价，请在其到期后再购买")
				}
				activeCIDMap[order.CID] = true
				if order.ConfigID == req.ConfigID {
					hasCurrentConfig = true
					currentConfigExpiries = append(currentConfigExpiries, order.ExpireTime)
				}
			}
			newExpire := calculatePledgePurchaseExpiry(now, currentConfigExpiries, selectedOption.Days)

			updatedCount := int64(0)
			if hasCurrentConfig {
				updateResult, err := tx.ExecContext(r.Context(), `
					UPDATE lc_study_pledge_order
					SET expire_time = ?, is_manual = ?
					WHERE uid = ? AND config_id = ? AND expire_time > NOW()
				`, newExpire, pledgeSourcePurchase, uid, req.ConfigID)
				if err != nil {
					return fmt.Errorf("延期密价失败")
				}
				updatedCount, _ = updateResult.RowsAffected()
			}

			formula := toStr(config.DiscountFormula)
			priceScale := getConfiguredPriceScale()
			createdCount := 0
			for _, classItem := range classItems {
				if activeCIDMap[classItem.Cid] {
					continue
				}
				calculatedPrice, calcErr := evaluateFormula(formula, classItem.Price, priceScale)
				if calcErr != nil {
					return fmt.Errorf("商品[%s]密价计算失败: %w", classItem.Name, calcErr)
				}
				if _, err := tx.ExecContext(r.Context(), `
					INSERT INTO lc_study_pledge_order
					(uid, cid, config_id, price, start_time, expire_time, is_manual, created_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				`, uid, classItem.Cid, req.ConfigID, calculatedPrice.StringFixed(int32(priceScale)),
					now, newExpire, pledgeSourcePurchase, now); err != nil {
					return fmt.Errorf("创建直购密价失败")
				}
				createdCount++
			}
			if updatedCount == 0 && createdCount == 0 {
				return fmt.Errorf("当前已有其他有效密价覆盖该配置，暂无法购买")
			}

			newBalance := balance.Sub(purchasePrice)
			debitResult, err := tx.ExecContext(r.Context(),
				"UPDATE lc_study_user SET money = ? WHERE uid = ? AND money >= ?",
				newBalance.StringFixed(2), uid, purchasePrice.StringFixed(2))
			if err != nil {
				return fmt.Errorf("余额扣款失败")
			}
			debitRows, _ := debitResult.RowsAffected()
			if debitRows == 0 {
				return fmt.Errorf("余额不足")
			}

			logContent := fmt.Sprintf("购买密价[%s]，套餐：%d天，扣除：-%s%s，到期时间：%s",
				toStr(config.Name), selectedOption.Days, FormatPrice(purchasePrice, r.Context()),
				GetCurrencyName(r.Context()), newExpire.Format("2006-01-02 15:04:05"))
			if _, err := tx.ExecContext(r.Context(), `
				INSERT INTO lc_study_logs
				(title, content, operation_time, consume_amount, remaining_amount, uid)
				VALUES (?, ?, ?, ?, ?, ?)
			`, "密价直接购买", logContent, now, purchasePrice.Neg().StringFixed(2), newBalance.StringFixed(2), uid); err != nil {
				return fmt.Errorf("购买日志写入失败")
			}

			purchaseResult = pledgePurchaseResult{
				ExpireTime: newExpire.Format("2006-01-02 15:04:05"),
				PaidAmount: purchasePrice.StringFixed(2),
				Balance:    newBalance.StringFixed(2),
				Days:       selectedOption.Days,
			}
			return nil
		})
		if txErr != nil {
			return nil, txErr
		}
		return purchaseResult, nil
	})
	if err != nil {
		code := 400
		if strings.Contains(err.Error(), "余额不足") {
			code = 402
		}
		sendClientSafeError(w, err, "购买失败", code)
		return
	}

	InvalidateUserPledgeCache(uid)
	invalidateUserCache(uid)
	purchaseResult, ok := resultValue.(pledgePurchaseResult)
	if !ok {
		sendError(w, "购买结果异常", 500)
		return
	}
	sendSuccess(w, purchaseResult, "购买成功")
}

// ================================
// 公共辅助函数
// ================================

// toStr 安全地将 sql.NullString 转为 string
func toStr(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}
