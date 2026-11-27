package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

// ================================
// 用户管理处理器
// ================================

func getUserListHandler(w http.ResponseWriter, r *http.Request) {
	// 分页参数解析
	_, pageSize, offset := getPageParams(r)

	requestUID := mustGetUID(r)

	// 查询用户角色，判断是否为管理员
	userInfo, _ := queryUserInfoByUID(requestUID)
	isAdmin := hasRole(userInfo["roles"], "role_admin")

	// 支持搜索类型: uid, parentUid, username, nickname
	uidFilter := strings.TrimSpace(r.URL.Query().Get("uid"))
	parentUidFilter := strings.TrimSpace(r.URL.Query().Get("parentUid"))
	usernameFilter := strings.TrimSpace(r.URL.Query().Get("username"))
	nicknameFilter := strings.TrimSpace(r.URL.Query().Get("nickname"))

	// 使用 strings.Builder 构建查询条件，防止 SQL 注入
	var queryBuilder strings.Builder
	queryBuilder.WriteString("1=1")
	args := []interface{}{}

	// UID搜索（精确匹配）
	if uidFilter != "" {
		queryBuilder.WriteString(" AND uid = ?")
		args = append(args, uidFilter)
	}
	// 上级UID搜索
	if parentUidFilter != "" {
		queryBuilder.WriteString(" AND uuid = ?")
		args = append(args, parentUidFilter)
	}
	// 账号搜索（模糊匹配）
	if usernameFilter != "" {
		queryBuilder.WriteString(" AND user LIKE ?")
		args = append(args, "%"+usernameFilter+"%")
	}
	// 昵称搜索（模糊匹配）
	if nicknameFilter != "" {
		queryBuilder.WriteString(" AND name LIKE ?")
		args = append(args, "%"+nicknameFilter+"%")
	}

	// 权限控制：
	// 管理员可以查看所有用户；普通用户只能查看“上级UID是自己UID”的用户（即自己的代理，uuid = 自己的 uid）
	if !isAdmin {
		queryBuilder.WriteString(" AND uuid = ?")
		args = append(args, requestUID)
	}

	where := queryBuilder.String()

	var totalPtr *int
	db.Get(&totalPtr, "SELECT COUNT(*) FROM lc_study_user WHERE "+where, args...)

	columns := "uid, user, name, avatar, addprice, money"
	if isAdmin {
		columns += ", uuid"
	}
	query := `SELECT ` + columns + `,
		 (SELECT COUNT(*) FROM lc_study_order o WHERE o.uid = lc_study_user.uid) as order_count
		FROM lc_study_user WHERE ` + where + ` ORDER BY uid DESC LIMIT ?, ?`
	args = append(args, offset, pageSize)

	// 使用 sqlx 结构体映射
	type UserListRow struct {
		UID        int64  `db:"uid"`
		User       string `db:"user"`
		Name       string `db:"name"`
		Avatar     string `db:"avatar"`
		UUID       *int64 `db:"uuid"`
		Addprice   string `db:"addprice"`
		Money      string `db:"money"`
		OrderCount int    `db:"order_count"`
	}

	var userRows []UserListRow
	if err := db.Select(&userRows, query, args...); err != nil {
		sendError(w, "查询失败", 500)
		return
	}

	var users []map[string]interface{}
	for _, row := range userRows {
		user := map[string]interface{}{
			"id":         row.UID,
			"username":   row.User,
			"nickname":   row.Name,
			"avatar":     row.Avatar,
			"level":      row.Addprice,
			"balance":    row.Money,
			"orderCount": row.OrderCount,
		}

		if isAdmin {
			user["parentUid"] = ""
			if row.UUID != nil {
				user["parentUid"] = strconv.FormatInt(*row.UUID, 10)
			}
		}
		users = append(users, user)
	}
	var total int
	if totalPtr != nil {
		total = *totalPtr
	}
	sendSuccess(w, map[string]interface{}{"records": users, "total": total}, "查询成功")
}

func addUserHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// 1. 检查后台开户开关 agent_backend_open（0=关闭，1=开启）
	backendOpen, err := GetConfigFromDB("agent_backend_open")
	if err != nil {
		sendError(w, "获取配置失败", 500)
		return
	}
	if strings.TrimSpace(backendOpen) == "0" {
		sendError(w, "后台开户暂未开通", 400)
		return
	}

	// 2. 获取当前操作用户 UID（开通者）
	operatorUID := mustGetUID(r)

	// 3. 解析前端请求参数并校验
	// 前端传的是等级表的 id 到 addprice 字段，这里将其视为等级 ID
	var req struct {
		Username string `json:"username" validate:"required"`
		Password string `json:"password" validate:"required"`
		Nickname string `json:"nickname" validate:"required"`
		GradeID  int64  `json:"addprice" validate:"required,gt=0"` // 等级表 id
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)
	password := strings.TrimSpace(req.Password)

	// 使用 CleanStr 再次清洗，防止前端传入 "null"、<nil> 等脏数据
	username := CleanStr(req.Username)
	nickname := CleanStr(req.Nickname)

	if username == "" || nickname == "" || password == "" || req.GradeID <= 0 {
		sendError(w, "参数不完整", 400)
		return
	}

	// 4. 检查账号是否已存在
	var existsCount int
	if err := db.Get(&existsCount, "SELECT COUNT(*) FROM lc_study_user WHERE user = ? LIMIT 1", req.Username); err != nil {
		sendError(w, "检查账号失败", 500)
		return
	}
	if existsCount > 0 {
		sendError(w, "账号已存在", 400)
		return
	}

	// 5. 查询等级信息（仅允许 status = 1 的等级）
	var grade GradeRow
	if err := db.Get(&grade, "SELECT addprice, money, addkf FROM lc_study_grade WHERE id = ? AND status = 1 LIMIT 1", req.GradeID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "等级不存在", 400)
			return
		}
		sendError(w, "查询等级失败", 500)
		return
	}
	if grade.Addprice == nil {
		sendError(w, "等级配置异常", 400)
		return
	}

	newLevelDec := decimal.Zero
	if grade.Addprice != nil {
		newLevelDec = *grade.Addprice
	}
	gradeMoneyDec := decimal.Zero
	if grade.Money != nil {
		gradeMoneyDec = *grade.Money
	}
	addkf := grade.Addkf != nil && *grade.Addkf != 0

	// 6. 查询开通者信息：等级、余额
	var operator struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
	}
	if err := db.Get(&operator, "SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询开通者信息失败", 500)
		return
	}
	opLevelDec, _ := decimal.NewFromString(operator.Addprice)
	opMoneyDec, _ := decimal.NewFromString(operator.Money)

	// 等级限制：被开户等级不能高于当前用户（数值越小等级越高）
	if opLevelDec.GreaterThan(decimal.Zero) && newLevelDec.LessThan(opLevelDec) {
		sendError(w, "被开户用户等级不能高于当前用户等级", 400)
		return
	}

	// 7. 查询手续费 agent_price（使用缓存）
	ktFeeStr, err := GetConfigFromDB("agent_price")
	if err != nil {
		sendError(w, "查询手续费配置失败", 500)
		return
	}
	ktFeeDec := decimal.Zero
	if ktFeeStr != "" {
		ktFeeDec, _ = decimal.NewFromString(strings.TrimSpace(ktFeeStr))
	}

	// 8. 使用 decimal 计算扣费
	commissionDec := decimal.Zero
	newUserInitialMoneyDec := decimal.Zero
	if addkf && gradeMoneyDec.GreaterThan(decimal.Zero) {
		if newLevelDec.LessThanOrEqual(decimal.Zero) {
			sendError(w, "等级配置错误：addprice 必须大于 0", 400)
			return
		}
		// commission = (opLevel / newLevel) * gradeMoney
		commissionDec = opLevelDec.Div(newLevelDec).Mul(gradeMoneyDec)
		if commissionDec.LessThan(decimal.Zero) {
			commissionDec = decimal.Zero
		}
		newUserInitialMoneyDec = gradeMoneyDec
	}

	totalCostDec := ktFeeDec.Add(commissionDec)
	if opMoneyDec.LessThan(totalCostDec) {
		sendError(w, "余额不足，无法开通该等级", 400)
		return
	}

	// 9. 开始事务：插入新用户 & 扣款/加款（使用 RunInTransactionCtx）
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
		if err != nil {
			return fmt.Errorf("密码加密失败: %w", err)
		}

		emptyStr := ""
		// 插入新用户：user, pass, name, roles(默认空), active=1, uuid=开通者uid, addprice=等级值, money=初始余额
		// 使用 CleanStr 清洗所有字符串字段，防止 null、"null"、<nil> 等脏数据
		// newLevelDec.StringFixed(2) 转为字符串存储
		res, err := tx.Exec(
			"INSERT INTO lc_study_user (user, pass, name, active, uuid, addprice, money, permissions) VALUES (?, ?, ?, 1, ?, ?, ?, ?)",
			username, string(hashed), nickname, operatorUID, newLevelDec.StringFixed(2), newUserInitialMoneyDec.StringFixed(2), &emptyStr,
		)
		if err != nil {
			return fmt.Errorf("添加用户失败: %w", err)
		}
		newUID, _ := res.LastInsertId()

		// 扣除开通者等级费用（commission）—— addkf 开启时才生效
		if commissionDec.GreaterThan(decimal.Zero) {
			if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1", FormatPrice(commissionDec, ctx), operatorUID); err != nil {
				return fmt.Errorf("扣除等级费用失败: %w", err)
			}
		}

		// 扣除开通手续费（仅从开通者扣除，不进入被开户余额）
		if ktFeeDec.GreaterThan(decimal.Zero) {
			if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1", FormatPrice(ktFeeDec, ctx), operatorUID); err != nil {
				return fmt.Errorf("扣除开户手续费失败: %w", err)
			}
		}

		// 10. 查询最新余额并记录日志（开通者 & 被开通者）
		unit := getPriceUnit()

		// 查询开通者余额
		var opRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&opRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil {
			opRemDec, _ := decimal.NewFromString(opRemRow.Money)
			logContent := fmt.Sprintf("后台开户：为用户 %s(%d) 开通等级 %s，扣除 -%s%s",
				req.Username, newUID, FormatPrice(newLevelDec, ctx), FormatPrice(totalCostDec, ctx), unit)
			_ = insertLog("后台开户-开通者", logContent, totalCostDec.Neg(), opRemDec, operatorUID)
		}

		// 查询被开通者余额
		var newUserRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&newUserRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", newUID); err == nil {
			newRemDec, _ := decimal.NewFromString(newUserRemRow.Money)
			// 无论新用户初始余额是否为 0 都记录开户日志
			logContent := fmt.Sprintf("后台开户：由上级 %d 为其开通等级 %s，初始余额：%s%s",
				operatorUID, FormatPrice(newLevelDec, ctx), FormatPrice(newRemDec, ctx), unit)
			_ = insertLog("后台开户-被开通者", logContent, newRemDec, newRemDec, newUID)
		}

		return nil
	})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	// 重新获取新用户 UID（在事务提交后通过查询获取）
	var newUID int64
	_ = db.Get(&newUID, "SELECT uid FROM lc_study_user WHERE user = ? LIMIT 1", username)

	sendSuccess(w, map[string]interface{}{
		"id":        newUID,
		"username":  req.Username,
		"nickname":  req.Nickname,
		"addprice":  newLevelDec.StringFixed(2),
		"parentUid": operatorUID,
	}, "添加成功")
}

// agentRechargeHandler 代理给下级用户充值余额
// 业务规则：
// 1. 非管理员充值时，金额必须 >= 配置表 pay_min，未达到时返回 pay_min
// 2. 非管理员只能给自己的下级充值，且不能给自己充值；管理员不受此限制
// 3. 扣费金额 = (充值人 addprice / 被充值人 addprice) * 充值金额
// 4. 若充值人余额不足以支付扣费金额，则返回"余额不足"
// 5. 成功后给两个人都记录一条"加款"日志
func agentRechargeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// 1. 获取当前操作人 uid
	operatorUID := mustGetUID(r)

	// 2. 解析参数并校验：uid(被充值人)、amount(充值金额)
	var payload struct {
		UID    int64  `json:"uid" validate:"required,gt=0"`
		Amount string `json:"amount" validate:"required"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	// 转换金额为 decimal
	amountDec, err := decimal.NewFromString(strings.TrimSpace(payload.Amount))
	if err != nil || amountDec.LessThanOrEqual(decimal.Zero) {
		sendError(w, "充值金额格式错误", 400)
		return
	}

	// 3. 查询当前操作人是否为管理员
	isAdmin := false
	var userRow struct {
		Roles *string `db:"roles"`
	}
	if err := db.Get(&userRow, "SELECT roles FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil && userRow.Roles != nil {
		for _, r := range parseList(*userRow.Roles) {
			if strings.TrimSpace(r) == "role_admin" {
				isAdmin = true
				break
			}
		}
	}

	// 4. 非管理员校验最小充值金额 pay_min（使用缓存）
	if !isAdmin {
		payMinStr, err := GetConfigFromDB("pay_min")
		if err == nil && payMinStr != "" {
			payMinDec, err := decimal.NewFromString(strings.TrimSpace(payMinStr))
			if err == nil && payMinDec.GreaterThan(decimal.Zero) {
				if amountDec.LessThan(payMinDec) {
					sendError(w, fmt.Sprintf("最低充值金额为 %s", FormatPrice(payMinDec, ctx)), 400)
					return
				}
			}
		}
	}

	// 5. 自己不能给自己充值（管理员除外）
	if !isAdmin && operatorUID == payload.UID {
		sendError(w, "不能给自己充值", 400)
		return
	}

	// 6. 查询被充值用户的上级 uuid，校验是否为当前操作人的下级（管理员不校验）
	if !isAdmin {
		var parentRow struct {
			UUID int64 `db:"uuid"`
		}
		if err := db.Get(&parentRow, "SELECT uuid FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
			if err == sql.ErrNoRows {
				sendError(w, "被充值用户不存在", 400)
				return
			}
			sendError(w, "查询被充值用户失败", 500)
			return
		}
		if parentRow.UUID != operatorUID {
			sendError(w, "该用户不是你的代理", 400)
			return
		}
	}

	// 7. 查询两边等级和余额（使用 string 接收，decimal 处理）
	var operatorInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
	}
	if err := db.Get(&operatorInfo, "SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询充值人信息失败", 500)
		return
	}

	var childInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
		Name     string `db:"name"`
		User     string `db:"user"`
	}
	if err := db.Get(&childInfo, "SELECT addprice, COALESCE(money,'0') as money, name, user FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "被充值用户不存在", 400)
			return
		}
		sendError(w, "查询被充值用户信息失败", 500)
		return
	}

	opLevelDec, _ := decimal.NewFromString(operatorInfo.Addprice)
	childLevelDec, _ := decimal.NewFromString(childInfo.Addprice)

	if childLevelDec.LessThanOrEqual(decimal.Zero) {
		sendError(w, "被充值用户等级配置异常", 400)
		return
	}

	// 8. 使用 decimal 计算扣费金额
	// commission = (opLevel / childLevel) * amount
	commissionDec := opLevelDec.Div(childLevelDec).Mul(amountDec)
	if commissionDec.LessThan(decimal.Zero) {
		commissionDec = decimal.Zero
	}

	opMoneyDec, _ := decimal.NewFromString(operatorInfo.Money)
	if opMoneyDec.LessThan(commissionDec) {
		sendError(w, "余额不足", 402)
		return
	}

	// 9. 开始事务：扣除上级余额、增加下级余额（使用 RunInTransactionCtx）
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		// 扣除上级余额
		commissionStr := FormatPrice(commissionDec, ctx)
		if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1", commissionStr, operatorUID); err != nil {
			return fmt.Errorf("扣除余额失败: %w", err)
		}

		// 给下级加钱
		amountStr := FormatPrice(amountDec, ctx)
		if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') + ? WHERE uid = ? LIMIT 1", amountStr, payload.UID); err != nil {
			return fmt.Errorf("充值失败: %w", err)
		}

		// 10. 查询最新余额并记录日志
		unit := getPriceUnit()

		// 查询并记录操作人日志
		var opRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&opRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil {
			opRemDec, _ := decimal.NewFromString(opRemRow.Money)
			logContent := fmt.Sprintf("给下级用户 %d 加款 %s%s，按等级比例扣除 -%s%s",
				payload.UID, amountStr, unit, commissionStr, unit)
			_ = insertLog("加款", logContent, commissionDec.Neg(), opRemDec, operatorUID)
		}

		// 查询并记录被充值人日志
		var childRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&childRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err == nil {
			childRemDec, _ := decimal.NewFromString(childRemRow.Money)
			logContent := fmt.Sprintf("上级 %d 为您加款 +%s%s",
				operatorUID, amountStr, unit)
			amountDec, _ := decimal.NewFromString(amountStr)
			_ = insertLog("加款", logContent, amountDec, childRemDec, payload.UID)
		}

		return nil
	})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	sendSuccess(w, nil, "充值成功")
}

// agentUpgradeHandler 代理给下级用户升级等级
// 业务规则：
// 1. 非管理员只能给自己的下级升级，且不能给自己升级；管理员不受此限制
// 2. 改的等级不能高于当前操作用户的等级（数值越小等级越高）
// 3. 不能下调等级（新等级必须大于当前等级，即新addprice必须小于当前addprice）
// 4. 如果 money 为 0 或 xgkf 关闭：更新用户等级，重新计算余额（当前余额/当前等级*新等级），记录两条日志
// 5. 如果 money 不为 0 且 xgkf 开启：扣除操作用户余额（当前等级/新等级*money），给被升级者加上money，如果user_gjmoney不为0也要扣除手续费，更新用户等级，记录两条日志
func agentUpgradeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// 1. 获取当前操作人 uid
	operatorUID := mustGetUID(r)

	// 2. 解析参数并校验：uid(被升级人)、gradeId(等级ID)
	var payload struct {
		UID     int64 `json:"uid" validate:"required,gt=0"`
		GradeID int64 `json:"gradeId" validate:"required,gt=0"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	// 3. 查询当前操作人是否为管理员
	isAdmin := false
	var userRow struct {
		Roles *string `db:"roles"`
	}
	if err := db.Get(&userRow, "SELECT roles FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil && userRow.Roles != nil {
		for _, r := range parseList(*userRow.Roles) {
			if strings.TrimSpace(r) == "role_admin" {
				isAdmin = true
				break
			}
		}
	}

	// 4. 自己不能给自己升级（管理员除外）
	if !isAdmin && operatorUID == payload.UID {
		sendError(w, "不能给自己升级", 400)
		return
	}

	// 5. 查询被升级用户的上级 uuid，校验是否为当前操作人的下级（管理员不校验）
	if !isAdmin {
		var parentRow struct {
			UUID int64 `db:"uuid"`
		}
		if err := db.Get(&parentRow, "SELECT uuid FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
			if err == sql.ErrNoRows {
				sendError(w, "被升级用户不存在", 400)
				return
			}
			sendError(w, "查询被升级用户失败", 500)
			return
		}
		if parentRow.UUID != operatorUID {
			sendError(w, "该用户不是你的代理", 400)
			return
		}
	}

	// 6. 查询等级信息（仅允许 status = 1 的等级）
	var newGrade GradeRow
	if err := db.Get(&newGrade, "SELECT addprice, money, xgkf, status FROM lc_study_grade WHERE id = ? LIMIT 1", payload.GradeID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "等级不存在", 400)
			return
		}
		sendError(w, "查询等级失败", 500)
		return
	}
	if newGrade.Addprice == nil {
		sendError(w, "等级配置异常", 400)
		return
	}

	// 检查等级是否启用
	if newGrade.Status == nil || *newGrade.Status != 1 {
		sendError(w, "该等级未启用", 400)
		return
	}

	newLevelDec := decimal.Zero
	if newGrade.Addprice != nil {
		newLevelDec = *newGrade.Addprice
	}
	gradeMoneyDec := decimal.Zero
	if newGrade.Money != nil {
		gradeMoneyDec = *newGrade.Money
	}
	xgkf := newGrade.Xgkf != nil && *newGrade.Xgkf != 0

	// 7. 查询操作人和被升级人的等级和余额（使用 string 接收）
	var operatorInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
	}
	if err := db.Get(&operatorInfo, "SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询操作人信息失败", 500)
		return
	}

	var targetInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
		Name     string `db:"name"`
		User     string `db:"user"`
	}
	if err := db.Get(&targetInfo, "SELECT addprice, COALESCE(money,'0') as money, name, user FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "被升级用户不存在", 400)
			return
		}
		sendError(w, "查询被升级用户信息失败", 500)
		return
	}

	opLevelDec, _ := decimal.NewFromString(operatorInfo.Addprice)
	opMoneyDec, _ := decimal.NewFromString(operatorInfo.Money)

	targetLevelDec, _ := decimal.NewFromString(targetInfo.Addprice)
	targetMoneyDec, _ := decimal.NewFromString(targetInfo.Money)

	// 8. 验证等级限制
	// 8.1 改的等级不能高于当前操作用户的等级（数值越小等级越高）
	if opLevelDec.GreaterThan(decimal.Zero) && newLevelDec.LessThan(opLevelDec) {
		sendError(w, "被升级用户等级不能高于当前用户等级", 400)
		return
	}

	// 8.2 不能下调等级（新等级必须大于当前等级，即新addprice必须小于当前addprice）
	if targetLevelDec.GreaterThan(decimal.Zero) && newLevelDec.GreaterThanOrEqual(targetLevelDec) {
		sendError(w, "不能下调等级，只能向上升级", 400)
		return
	}

	// 8.3 判断当前是否已经是这个等级
	if targetLevelDec.GreaterThan(decimal.Zero) && newLevelDec.Equal(targetLevelDec) {
		sendError(w, "该用户已经是这个等级", 400)
		return
	}

	// 9. 查询改价手续费 user_gjmoney（使用缓存）
	gjFeeDec := decimal.Zero
	gjFeeStr, err := GetConfigFromDB("user_gjmoney")
	if err == nil && gjFeeStr != "" {
		gjFeeDec, _ = decimal.NewFromString(strings.TrimSpace(gjFeeStr))
	}

	// 10. 根据 xgkf 和 money 判断处理逻辑
	needDeductMoney := xgkf && gradeMoneyDec.GreaterThan(decimal.Zero)

	// 11. 如果需要扣费，计算扣费金额并检查余额
	commissionDec := decimal.Zero
	totalCostDec := gjFeeDec
	if needDeductMoney {
		if newLevelDec.LessThanOrEqual(decimal.Zero) {
			sendError(w, "等级配置错误：addprice 必须大于 0", 400)
			return
		}
		// commission = (opLevel / newLevel) * gradeMoney
		commissionDec = opLevelDec.Div(newLevelDec).Mul(gradeMoneyDec)
		if commissionDec.LessThan(decimal.Zero) {
			commissionDec = decimal.Zero
		}
		totalCostDec = totalCostDec.Add(commissionDec)
	}

	if opMoneyDec.LessThan(totalCostDec) {
		sendError(w, "余额不足，无法升级该等级", 400)
		return
	}

	// 12. 开始事务（使用 RunInTransactionCtx）
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		// 13. 计算新余额
		var newMoneyDec decimal.Decimal
		if needDeductMoney {
			// 如果 money 不为 0 且 xgkf 开启：给被升级者加上 money
			newMoneyDec = targetMoneyDec.Add(gradeMoneyDec)
		} else {
			// 如果 money 为 0 或 xgkf 关闭：重新计算余额（当前余额/当前等级*新等级）
			if targetLevelDec.GreaterThan(decimal.Zero) {
				newMoneyDec = targetMoneyDec.Div(targetLevelDec).Mul(newLevelDec)
			} else {
				newMoneyDec = targetMoneyDec
			}
		}

		// 14. 比较原快照后更新，避免覆盖并发下单、退款或充值已提交的余额。
		updated, updateErr := tx.ExecContext(ctx, "UPDATE lc_study_user SET addprice = ?, money = ? WHERE uid = ? AND addprice = ? AND COALESCE(money,'0') = ? LIMIT 1",
			newLevelDec.StringFixed(2), newMoneyDec.StringFixed(2), payload.UID, targetInfo.Addprice, targetInfo.Money)
		if updateErr != nil {
			return fmt.Errorf("更新用户等级失败: %w", updateErr)
		}
		if affected, err := updated.RowsAffected(); err != nil {
			return fmt.Errorf("更新用户等级失败: %w", err)
		} else if affected != 1 {
			return fmt.Errorf("用户余额或等级已变化，请刷新后重试")
		}

		// 15. 如果需要扣费，扣除操作人余额
		if needDeductMoney && commissionDec.GreaterThan(decimal.Zero) {
			if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1",
				FormatPrice(commissionDec, ctx), operatorUID); err != nil {
				return fmt.Errorf("扣除等级费用失败: %w", err)
			}
		}

		// 16. 扣除改价手续费（如果存在）
		if gjFeeDec.GreaterThan(decimal.Zero) {
			if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1",
				FormatPrice(gjFeeDec, ctx), operatorUID); err != nil {
				return fmt.Errorf("扣除改价手续费失败: %w", err)
			}
		}

		// 17. 查询最新余额并记录日志
		unit := getPriceUnit()

		// 17.1 记录操作人日志
		var opRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&opRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil {
			opRemDec, _ := decimal.NewFromString(opRemRow.Money)
			var logContent string
			if needDeductMoney {
				logContent = fmt.Sprintf("给下级用户 %d 升级等级 %s，扣除等级费用 -%s%s",
					payload.UID, FormatPrice(newLevelDec, ctx), FormatPrice(commissionDec, ctx), unit)
				if gjFeeDec.GreaterThan(decimal.Zero) {
					logContent += fmt.Sprintf("，扣除改价手续费 -%s%s", FormatPrice(gjFeeDec, ctx), unit)
				}
			} else {
				logContent = fmt.Sprintf("给下级用户 %d 升级等级 %s", payload.UID, FormatPrice(newLevelDec, ctx))
			}
			_ = insertLog("修改等级", logContent, totalCostDec.Neg(), opRemDec, operatorUID)
		}

		// 17.2 记录被升级人日志
		var targetRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&targetRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err == nil {
			targetRemDec, _ := decimal.NewFromString(targetRemRow.Money)
			var logContent string
			if needDeductMoney {
				logContent = fmt.Sprintf("由上级 %d 为其升级等级 %s，获得余额 +%s%s（账号：%s，昵称：%s）",
					operatorUID, FormatPrice(newLevelDec, ctx), FormatPrice(gradeMoneyDec, ctx), unit, targetInfo.User, targetInfo.Name)
			} else {
				logContent = fmt.Sprintf("由上级 %d 为其升级等级 %s（账号：%s，昵称：%s）",
					operatorUID, FormatPrice(newLevelDec, ctx), targetInfo.User, targetInfo.Name)
			}
			moneyChange := targetRemDec.Sub(targetMoneyDec)
			_ = insertLog("修改等级", logContent, moneyChange, targetRemDec, payload.UID)
		}

		return nil
	})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	UserAddpriceCache.Delete(payload.UID)
	sendSuccess(w, nil, "升级成功")
}

func deleteUserHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids" validate:"required,min=1"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}
	if len(req.IDs) == 0 {
		sendError(w, "ids不能为空", 400)
		return
	}

	placeholders := strings.Repeat("?,", len(req.IDs))
	placeholders = placeholders[:len(placeholders)-1]
	query := "DELETE FROM lc_study_user WHERE uid IN (" + placeholders + ")"

	args := make([]interface{}, len(req.IDs))
	for i, v := range req.IDs {
		args[i] = v
	}
	_, err := db.Exec(query, args...)
	if err != nil {
		sendError(w, "删除失败", 500)
		return
	}
	for _, uid := range req.IDs {
		revokeUserRefreshTokens(uid)
	}
	sendSuccess(w, nil, "删除成功")
}

// ================================
// 跨户权限与充值处理器
// ================================

// kuahuPermissionCheckHandler 查询当前用户是否拥有跨户充值权限
// 条件：等级 addprice = 0.150（精确匹配），且日志表中存在"加款"或"在线充值"金额 >= 5000 的记录
func kuahuPermissionCheckHandler(w http.ResponseWriter, r *http.Request) {
	operatorUID := mustGetUID(r)

	// 查询用户等级
	var addpriceStr *string
	if err := db.Get(&addpriceStr, "SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}

	// 精确匹配等级 = 0.150
	if addpriceStr == nil || *addpriceStr == "" {
		sendSuccess(w, false, "无权限")
		return
	}
	if strings.TrimSpace(*addpriceStr) != "0.150" {
		sendSuccess(w, false, "无权限")
		return
	}

	// 查询日志表：title IN ("加款", "在线充值") AND uid = ? AND consume_amount >= 5000
	var cnt int
	err := db.Get(&cnt, `
		SELECT COUNT(*) FROM lc_study_logs
		WHERE uid = ? AND title IN ('加款', '在线充值') AND consume_amount >= '5000'
		LIMIT 1`, operatorUID)
	if err != nil {
		sendError(w, "查询日志失败", 500)
		return
	}

	if cnt > 0 {
		sendSuccess(w, true, "有权限")
	} else {
		sendSuccess(w, false, "无权限")
	}
}

// kuahuRechargePayload 跨户充值请求体
type kuahuRechargePayload struct {
	UID    int64  `json:"uid" validate:"required,gt=0"`
	Amount string `json:"amount" validate:"required"`
}

// kuahuRechargeHandler 跨户充值处理器
// 权限条件：等级 addprice = 0.150（精确匹配），且日志表中存在"加款"或"在线充值"金额 >= 5000 的记录
// 业务规则：
// 1. 不能给自己充值
// 2. 不能给下级用户充值（网站正常只能给下级充值，跨户则反向限制）
// 3. 根据等级比例扣费：commission = (opLevel / childLevel) * amount
// 4. 事务保证：扣款 -> 加款 -> 日志，全部原子操作
func kuahuRechargeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	operatorUID := mustGetUID(r)

	// 1. 权限校验：等级 = 0.150 + 日志中有 >= 5000 的"加款"或"在线充值"
	var addpriceStr *string
	if err := db.Get(&addpriceStr, "SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	if addpriceStr == nil || strings.TrimSpace(*addpriceStr) != "0.150" {
		sendError(w, "无跨户充值权限", 403)
		return
	}

	var logCnt int
	_ = db.Get(&logCnt, `
		SELECT COUNT(*) FROM lc_study_logs
		WHERE uid = ? AND title IN ('加款', '在线充值') AND consume_amount >= '5000'
		LIMIT 1`, operatorUID)
	if logCnt == 0 {
		sendError(w, "无跨户充值权限", 403)
		return
	}

	// 2. 解析参数
	var payload kuahuRechargePayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if err := validate.Struct(&payload); err != nil {
		sendError(w, "参数校验失败", 400)
		return
	}

	amountDec, err := decimal.NewFromString(strings.TrimSpace(payload.Amount))
	if err != nil || amountDec.LessThanOrEqual(decimal.Zero) {
		sendError(w, "充值金额格式错误", 400)
		return
	}

	// 3. 不能给自己充值
	if operatorUID == payload.UID {
		sendError(w, "不能给自己充值", 400)
		return
	}

	// 4. 不能给下级充值（uuid = operatorUID 表示是操作人的下级）
	var parentRow struct {
		UUID int64 `db:"uuid"`
	}
	if err := db.Get(&parentRow, "SELECT uuid FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "目标用户不存在", 400)
			return
		}
		sendError(w, "查询目标用户失败", 500)
		return
	}
	if parentRow.UUID == operatorUID {
		sendError(w, "不能给下级用户充值（请使用普通充值功能）", 400)
		return
	}

	// 5. 查询两边等级和余额
	var operatorInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
	}
	if err := db.Get(&operatorInfo, "SELECT addprice, COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err != nil {
		sendError(w, "查询充值人信息失败", 500)
		return
	}

	var childInfo struct {
		Addprice string `db:"addprice"`
		Money    string `db:"money"`
		Name     string `db:"name"`
		User     string `db:"user"`
	}
	if err := db.Get(&childInfo, "SELECT addprice, COALESCE(money,'0') as money, name, user FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "目标用户不存在", 400)
			return
		}
		sendError(w, "查询目标用户信息失败", 500)
		return
	}

	opLevelDec, _ := decimal.NewFromString(operatorInfo.Addprice)
	childLevelDec, _ := decimal.NewFromString(childInfo.Addprice)
	if childLevelDec.LessThanOrEqual(decimal.Zero) {
		sendError(w, "目标用户等级配置异常", 400)
		return
	}

	// 6. 按等级比例计算扣费
	commissionDec := opLevelDec.Div(childLevelDec).Mul(amountDec)
	if commissionDec.LessThan(decimal.Zero) {
		commissionDec = decimal.Zero
	}

	opMoneyDec, _ := decimal.NewFromString(operatorInfo.Money)
	if opMoneyDec.LessThan(commissionDec) {
		sendError(w, "余额不足", 402)
		return
	}

	// 7. 事务：扣款 -> 加款 -> 日志
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		commissionStr := FormatPrice(commissionDec, ctx)
		if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') - ? WHERE uid = ? LIMIT 1", commissionStr, operatorUID); err != nil {
			return fmt.Errorf("扣除余额失败: %w", err)
		}

		amountStr := FormatPrice(amountDec, ctx)
		if _, err = tx.Exec("UPDATE lc_study_user SET money = COALESCE(money,'0') + ? WHERE uid = ? LIMIT 1", amountStr, payload.UID); err != nil {
			return fmt.Errorf("充值失败: %w", err)
		}

		unit := getPriceUnit()

		var opRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&opRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", operatorUID); err == nil {
			opRemDec, _ := decimal.NewFromString(opRemRow.Money)
			logContent := fmt.Sprintf("跨户充值：给用户 %d 加款 %s%s，按等级比例扣除 -%s%s",
				payload.UID, amountStr, unit, commissionStr, unit)
			_ = insertLog("跨户加款", logContent, commissionDec.Neg(), opRemDec, operatorUID)
		}

		var childRemRow struct {
			Money string `db:"money"`
		}
		if err := tx.Get(&childRemRow, "SELECT COALESCE(money,'0') as money FROM lc_study_user WHERE uid = ? LIMIT 1", payload.UID); err == nil {
			childRemDec, _ := decimal.NewFromString(childRemRow.Money)
			logContent := fmt.Sprintf("跨户充值：用户 %d 为您加款 +%s%s",
				operatorUID, amountStr, unit)
			amountDec, _ := decimal.NewFromString(amountStr)
			_ = insertLog("跨户加款", logContent, amountDec, childRemDec, payload.UID)
		}

		return nil
	})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	sendSuccess(w, nil, "跨户充值成功")
}
