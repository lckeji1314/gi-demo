package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

// UnpaidOrderRow 未支付订单结构
type UnpaidOrderRow struct {
	OID          *string `db:"oid"`
	UID          *int64  `db:"uid"`
	CID          *int64  `db:"cid"`
	Ptname       *string `db:"ptname"`
	School       *string `db:"school"`
	User         *string `db:"user"`
	Pass         *string `db:"pass"`
	KCname       *string `db:"kcname"`
	Sellingprice *string `db:"selling_price"`
	Addtime      *string `db:"addtime"`
	Status       *string `db:"status"`
}

// unpaidOrderListHandler 获取未支付订单列表（type=1 且 dockstatus!=1）
func unpaidOrderListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)

	requestUID := mustGetUID(r)
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")

	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))

	var whereBuilder strings.Builder
	whereBuilder.WriteString("1=1 AND type = 1 AND dockstatus != '1' AND dockstatus != '0'")
	args := make([]interface{}, 0, 10)

	if keyword != "" {
		whereBuilder.WriteString(" AND (school LIKE ? OR `user` LIKE ? OR kcname LIKE ?)")
		args = append(args, "%"+keyword+"%", "%"+keyword+"%", "%"+keyword+"%")
	}

	if !isAdmin {
		whereBuilder.WriteString(" AND uid = ?")
		args = append(args, requestUID)
	}

	whereClause := whereBuilder.String()

	// 统计总数
	var total int
	countQuery := "SELECT COUNT(*) FROM lc_study_order WHERE " + whereClause
	if err := db.Get(&total, countQuery, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	// 查询列表
	var rows []UnpaidOrderRow
	query := "SELECT oid, uid, cid, ptname, school, " + "`user`" + ", " + "`pass`" + ", kcname, selling_price, " +
		"DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') as addtime, status " +
		"FROM lc_study_order WHERE " + whereClause + " ORDER BY oid DESC LIMIT ?, ?"
	args = append(args, offset, pageSize)
	if err := db.Select(&rows, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	records := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		item := map[string]interface{}{}
		item["oid"] = SafeStr(row.OID)
		item["uid"] = SafeInt64(row.UID)
		item["ptname"] = SafeStr(row.Ptname)
		item["school"] = SafeStr(row.School)
		item["account"] = SafeStr(row.User)
		item["password"] = SafeStr(row.Pass)
		item["subject"] = SafeStr(row.KCname)
		item["price"] = SafeStr(row.Sellingprice)
		item["create_time"] = SafeStr(row.Addtime)
		item["status"] = SafeStr(row.Status)
		// 非管理员隐藏 uid
		if !isAdmin {
			item["uid"] = nil
		}
		records = append(records, item)
	}

	sendSuccess(w, map[string]interface{}{
		"records": records,
		"total":   total,
	}, "查询成功")
}

// unpaidOrderAuditRequest 审核订单请求结构（仅传 oids）
type unpaidOrderAuditRequest struct {
	Oids []string `json:"oids"`
}

// unpaidOrderAuditHandler 审核未支付订单（参考 processOrderHandler：模板下单+扣成本）
func unpaidOrderAuditHandler(w http.ResponseWriter, r *http.Request) {
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	var body unpaidOrderAuditRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}

	if len(body.Oids) == 0 {
		sendError(w, "请选择要审核的订单", 400)
		return
	}

	for _, oid := range body.Oids {
		if err := auditSingleUnpaidOrder(r.Context(), oid, requestUID, isAdmin); err != nil {
			sendClientSafeError(w, err, "操作失败", 400)
			return
		}
	}

	sendSuccess(w, map[string]interface{}{
		"audited": len(body.Oids),
	}, "审核成功")
}

// auditSingleUnpaidOrder 单个未支付订单审核：模板下单+扣成本
func auditSingleUnpaidOrder(ctx context.Context, oid string, requestUID int64, isAdmin bool) error {
	if strings.TrimSpace(oid) == "" {
		return fmt.Errorf("订单ID无效")
	}

	// ── 原子抢占 ──────────────────────────────────────────────────────────
	// 单实例部署下，用一次条件 UPDATE 把待审核订单（dockstatus='8'）抢占为
	// 处理中（dockstatus='3'）。affected=0 表示订单不存在/无权限/已被其他并发
	// 请求抢走，直接返回，避免同一订单被并发审核导致重复上游下单 + 重复扣款。
	claimQuery := "UPDATE lc_study_order SET dockstatus = '3' WHERE oid = ? AND type = 1 AND dockstatus = '8'"
	claimArgs := []interface{}{oid}
	if !isAdmin {
		claimQuery += " AND uid = ?"
		claimArgs = append(claimArgs, requestUID)
	}
	claimRes, err := db.Exec(claimQuery, claimArgs...)
	if err != nil {
		return fmt.Errorf("订单抢占失败")
	}
	if affected, _ := claimRes.RowsAffected(); affected == 0 {
		return fmt.Errorf("订单不存在、无权限或正在处理中: %s", oid)
	}

	// 抢占成功后：任何后续失败都必须把状态回滚到 '8'，让订单可被重新审核，
	// 否则订单会永久卡在 '3'（既不下单也不可再审）。
	rollbackClaim := func() {
		db.Exec("UPDATE lc_study_order SET dockstatus = '8' WHERE oid = ? AND dockstatus = '3'", oid)
	}

	var order OrderRow
	query := "SELECT cid, uid, user, pass, school, kcname, noun, kcid, cost, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1"
	if err := db.Get(&order, query, oid); err != nil || order.CID == 0 {
		rollbackClaim()
		return fmt.Errorf("未找到可审核的订单: %s", oid)
	}

	classInfo, ok := GetClassByCid(order.CID)
	if !ok || classInfo.Docking == "" {
		rollbackClaim()
		return fmt.Errorf("未找到商品的下单渠道配置")
	}

	tplPtr, err := GetTemplateCached(classInfo.Docking, "create_order")
	if err != nil {
		rollbackClaim()
		return fmt.Errorf("查询模板失败")
	}
	if tplPtr == nil {
		rollbackClaim()
		return fmt.Errorf("未找到下单模板")
	}
	tpl := *tplPtr

	huoyuanRow, err := GetHuoyuanByHidCached(ctx, classInfo.Docking)
	if err != nil {
		rollbackClaim()
		return fmt.Errorf("查询货源失败")
	}
	if huoyuanRow == nil {
		rollbackClaim()
		return fmt.Errorf("未找到有效的货源配置")
	}

	huoyuan := map[string]interface{}{
		"pt":   huoyuanRow.Pt,
		"name": huoyuanRow.Name,
		"user": huoyuanRow.User,
		"pass": huoyuanRow.Pass,
		"hid":  strconv.FormatInt(huoyuanRow.ID, 10),
	}
	baseURL := huoyuanRow.URL

	var ddremarkMap map[string]interface{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkMap)
	}
	// =========================================================================
	// 【核心修复 1】：解决空备注时，占位符原样泄漏发给上游 API 的 Bug
	// =========================================================================
	if ddremarkMap == nil {
		ddremarkMap = make(map[string]interface{})
	}

	tplBytes, _ := json.Marshal(tpl)
	re := regexp.MustCompile(`@Ddremark\.([a-zA-Z0-9_.]+)`)
	matches := re.FindAllStringSubmatch(string(tplBytes), -1)
	for _, match := range matches {
		if len(match) > 1 {
			fullKey := match[1]
			if _, exists := ddremarkMap[fullKey]; !exists {
				ddremarkMap[fullKey] = ""
			}
		}
	}
	// =========================================================================
	cb := &ContextBundle{
		Huoyuan: huoyuan,
		Order: map[string]interface{}{
			"oid":    oid,
			"noun":   order.Noun,
			"user":   order.User,
			"pass":   order.Pass,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	var uid int64
	if order.UID != 0 {
		uid = order.UID
	}

	costDec := decimal.Zero
	if order.Cost != nil {
		costDec = *order.Cost
	}

	// ── 步骤 1：先扣款 ────────────────────────────────────────────────────
	// 必须先扣款、再调上游。若像原来那样"先上游下单、后扣款"，一旦扣款因余额
	// 不足回滚，上游订单已经产生（平台已付成本）而本地一分没扣、yid 被丢弃，
	// 成本无人买单且订单还能被再次审核。改为先扣款：扣不动直接结束、不调上游；
	// 上游失败再把这笔钱原额退回。
	if costDec.GreaterThan(decimal.Zero) {
		deductErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			res, err := tx.Exec(
				"UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				FormatPrice(costDec, ctx), uid, FormatPrice(costDec, ctx),
			)
			if err != nil {
				return fmt.Errorf("扣除用户余额失败: %w", err)
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("用户余额不足，无法审核")
			}

			var remRow struct {
				Money *string `db:"money"`
			}
			if err := tx.Get(&remRow, "SELECT money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err == nil && remRow.Money != nil {
				remDec, _ := decimal.NewFromString(*remRow.Money)
				unit := getPriceUnit()
				logContent := fmt.Sprintf("审核未支付订单 %s，扣除成本 -%s%s", oid, FormatPrice(costDec, ctx), unit)
				_ = insertLog("订单审核", logContent, costDec.Neg(), remDec, uid)
			}
			return nil
		})
		if deductErr != nil {
			// 扣款失败：没调上游、没产生成本，直接把订单放回待审核。
			rollbackClaim()
			return deductErr
		}
	}

	// refundOnFailure 上游下单失败时的补偿：把已扣的成本原额退回。
	refundOnFailure := func() {
		if costDec.LessThanOrEqual(decimal.Zero) {
			return
		}
		_ = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			if _, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?",
				FormatPrice(costDec, ctx), uid); err != nil {
				return err
			}
			var remRow struct {
				Money *string `db:"money"`
			}
			if err := tx.Get(&remRow, "SELECT money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err == nil && remRow.Money != nil {
				remDec, _ := decimal.NewFromString(*remRow.Money)
				unit := getPriceUnit()
				_ = insertLog("订单审核", fmt.Sprintf("审核未支付订单 %s 上游下单失败，退回成本 +%s%s", oid, FormatPrice(costDec, ctx), unit), costDec, remDec, uid)
			}
			return nil
		})
	}

	// ── 步骤 2：调上游下单 ────────────────────────────────────────────────
	result, err := ExecTemplate(ctx, &tpl, baseURL, cb)
	if err != nil {
		refundOnFailure()
		db.Exec("UPDATE lc_study_order SET dockstatus = '2' WHERE oid = ?", oid)
		return &upstreamMessageError{cause: fmt.Errorf("下单执行失败"), diagnostic: err}
	}

	respStr := result["raw"].(string)
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, apiMessage, extData := ParseAPIResponse(respStr, respMapCfg, cb)
	yid := extData["yid"]

	if !isSuccess {
		refundOnFailure()
		db.Exec("UPDATE lc_study_order SET dockstatus = '2' WHERE oid = ?", oid)
		return fmt.Errorf("%s", firstNonEmpty(apiMessage, "第三方平台下单失败"))
	}

	// ── 步骤 3：上游成功，落定最终状态 ────────────────────────────────────
	if _, err := db.Exec(
		"UPDATE lc_study_order SET dockstatus = '1', status = '待处理', yid = ? WHERE oid = ?",
		yid, oid,
	); err != nil {
		// 极端情况：上游已成功、款已扣，但本地写状态失败。此时不能退款（上游订单
		// 真实存在），保留告警日志供人工核对，订单停在 '3' 由人工介入。
		SyncLog.Errorf("[未支付审核] 订单 %s 上游下单成功但本地状态落库失败，需人工核对 yid=%v: %v", oid, yid, err)
		return fmt.Errorf("订单状态更新失败，请联系管理员核对")
	}
	return nil
}

// unpaidOrderDeleteRequest 删除订单请求结构
type unpaidOrderDeleteRequest struct {
	Oids []string `json:"oids"`
}

// unpaidOrderDeleteHandler 删除未支付订单
func unpaidOrderDeleteHandler(w http.ResponseWriter, r *http.Request) {
	requestUID := mustGetUID(r)
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	var body unpaidOrderDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		sendError(w, "请求参数错误", 400)
		return
	}

	if len(body.Oids) == 0 {
		sendError(w, "请选择要删除的订单", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(body.Oids))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_order WHERE oid IN (" + placeholders + ") AND dockstatus = '8'"

	args := make([]interface{}, 0, len(body.Oids))
	for _, oid := range body.Oids {
		args = append(args, oid)
	}
	if !isAdmin {
		query += " AND uid = ?"
		args = append(args, requestUID)
	}

	result, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "删除失败", 500)
		return
	}

	rowsAffected, _ := result.RowsAffected()

	// 从 Redis 传送带中移除已删除的订单（虽然 dockstatus='8' 未支付订单不入队，但保持一致性）
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := syncBatchRemoveOrdersFromRedis(ctx, body.Oids); err != nil {
		SyncLog.With("task_type", "unpaid_delete").Warnf("清理 Redis 失败，订单:%v，错误:%v", body.Oids, err)
		// 不中断删除流程
	}

	sendSuccess(w, map[string]interface{}{
		"deleted": rowsAffected,
	}, "删除成功")
}
