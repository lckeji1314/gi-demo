package main

import (
	"database/sql"
	"encoding/base32"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

const adminUserColumns = "`uid`,`uuid`,`user`,`pass`,`name`,`avatar`,`money`,`money2`,`addprice`,`dock_uid`,`dock_key`,`ip_address`,`yqm`,`yqprice`,`notice`,`endtime`,`active`,`kuahu`,`tuisongtoken`,`tongzhi`,`2fayz`,`storedomain`,`paydata`,`touristdata`,`login_errors`,`last_error_time`,`google2fa_secret`,`roles`,`permissions`,`zxcz_json`"

func getUserDetailHandler(w http.ResponseWriter, r *http.Request) {
	uid, err := strconv.ParseInt(r.URL.Query().Get("uid"), 10, 64)
	if err != nil || uid <= 0 {
		sendError(w, "UID无效", 400)
		return
	}

	row := make(map[string]interface{})
	err = db.QueryRowxContext(r.Context(), "SELECT "+adminUserColumns+" FROM lc_study_user WHERE uid = ?", uid).MapScan(row)
	if err == sql.ErrNoRows {
		sendError(w, "用户不存在", 404)
		return
	}
	if err != nil {
		sendError(w, "查询用户失败", 500)
		return
	}

	detail := make(map[string]string, len(row))
	for field, value := range row {
		if bytes, ok := value.([]byte); ok {
			detail[field] = string(bytes)
		} else if value == nil {
			detail[field] = ""
		} else {
			detail[field] = fmt.Sprint(value)
		}
	}
	sendSuccess(w, detail, "查询成功")
}

// Validate only submitted fields; omitted values remain unchanged.
func validateAdminUserField(field, value string, uid int64) error {
	if !strings.Contains(","+adminUserColumns+",", ",`"+field+"`,") || field == "uid" || field == "pass" || field == "dock_uid" || field == "dock_key" || field == "kuahu" {
		return fmt.Errorf("不允许修改字段: %s", field)
	}
	maxLength := 255
	switch field {
	case "roles":
		maxLength = 50
	case "notice", "permissions", "paydata", "touristdata":
		maxLength = 1000
	case "last_error_time":
		maxLength = 512
	case "zxcz_json":
		maxLength = 5000
	}
	if utf8.RuneCountInString(value) > maxLength {
		return fmt.Errorf("%s不能超过%d个字符", field, maxLength)
	}
	switch field {
	case "user":
		if value == "" {
			return fmt.Errorf("账号不能为空")
		}
	case "uuid", "login_errors":
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n < 0 || (field == "uuid" && n == uid) {
			return fmt.Errorf("%s必须是非负整数，上级不能是自己", field)
		}
	case "money", "money2", "addprice", "yqprice":
		if field == "yqprice" && value == "" {
			break
		}
		precision := int32(4)
		if field == "addprice" || field == "yqprice" {
			precision = 3
		}
		n, err := decimal.NewFromString(value)
		if err != nil || n.IsNegative() || !n.Equal(n.Truncate(precision)) || n.GreaterThanOrEqual(decimal.New(1, 10-precision)) {
			return fmt.Errorf("%s须为有效非负数，最多%d位小数", field, precision)
		}
	case "active":
		if value != "0" && value != "1" {
			return fmt.Errorf("账号状态只能是0或1")
		}
	case "tongzhi", "paydata", "touristdata", "zxcz_json":
		var object map[string]interface{}
		if value != "" && (json.Unmarshal([]byte(value), &object) != nil || object == nil) {
			return fmt.Errorf("%s必须是JSON对象，或留空清除", field)
		}
	case "2fayz":
		parts := strings.Split(value, "|")
		if len(parts) != 4 || parts[0] != "1" {
			return fmt.Errorf("二次验证设置格式错误")
		}
		for _, part := range parts {
			if part != "0" && part != "1" {
				return fmt.Errorf("二次验证设置只能是0或1")
			}
		}
	case "endtime", "last_error_time":
		if _, err := time.Parse("2006-01-02 15:04:05", value); value != "" && err != nil {
			return fmt.Errorf("时间格式须为 YYYY-MM-DD HH:mm:ss，或留空清除")
		}
	case "google2fa_secret":
		if decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.TrimRight(value, "=")); value != "" && (err != nil || len(decoded) == 0) {
			return fmt.Errorf("二次验证密钥须为Base32格式")
		}
	}
	return nil
}

// 余额沿用 money 的 6 位整数、4 位小数限制，请求和入账均不经过浮点数。
type adminBalanceAdjustment struct {
	Mode            string `json:"mode"`
	Amount          string `json:"amount"`
	ExpectedBalance string `json:"expectedBalance"`
}

var adminBalancePattern = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,4})?$`)

func (a adminBalanceAdjustment) parse() (decimal.Decimal, decimal.Decimal, error) {
	if a.Mode != "add" && a.Mode != "subtract" && a.Mode != "set" {
		return decimal.Zero, decimal.Zero, fmt.Errorf("请选择加款、扣款或设置余额")
	}
	if !adminBalancePattern.MatchString(a.Amount) || !adminBalancePattern.MatchString(a.ExpectedBalance) {
		return decimal.Zero, decimal.Zero, fmt.Errorf("余额和调整金额须为非负数，最多6位整数、4位小数")
	}
	amount, _ := decimal.NewFromString(a.Amount)
	before, _ := decimal.NewFromString(a.ExpectedBalance)
	if amount.IsZero() && a.Mode != "set" {
		return decimal.Zero, decimal.Zero, fmt.Errorf("加款或扣款金额必须大于0")
	}
	return amount, before, nil
}

func updateUserHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UID               int64                   `json:"uid"`
		Fields            map[string]string       `json:"fields"`
		Password          string                  `json:"password"`
		DockAction        string                  `json:"dockAction"`
		BalanceAdjustment *adminBalanceAdjustment `json:"balanceAdjustment"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil || req.UID <= 0 {
		sendError(w, "参数错误，请指定有效UID", 400)
		return
	}
	adjustment := req.BalanceAdjustment
	var amount, expectedBalance decimal.Decimal
	if adjustment != nil {
		if _, conflict := req.Fields["money"]; conflict {
			sendError(w, "不能同时指定余额和调整金额", http.StatusBadRequest)
			return
		}
		var err error
		amount, expectedBalance, err = adjustment.parse()
		if err != nil {
			sendError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	columns := make([]string, 0, len(req.Fields)+3)
	for field, value := range req.Fields {
		value = strings.TrimSpace(value)
		if err := validateAdminUserField(field, value, req.UID); err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		req.Fields[field] = value
		columns = append(columns, field)
	}
	sort.Strings(columns)
	updates, args := make([]string, 0, len(columns)+3), make([]interface{}, 0, len(columns)+4)
	for _, field := range columns {
		updates = append(updates, "`"+field+"` = ?")
		args = append(args, req.Fields[field])
	}
	if req.Password != "" {
		if ok, message := validatePasswordStrength(req.Password); !ok {
			sendError(w, message, 400)
			return
		}
		hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost)
		if err != nil {
			sendError(w, "密码加密失败", 400)
			return
		}
		updates, args = append(updates, "pass = ?"), append(args, string(hashed))
	}
	var result map[string]string
	switch req.DockAction {
	case "":
	case "enable", "reset":
		plainUID, plainKey := generateDockUid(), generateDockKey()
		updates = append(updates, "dock_uid = ?", "dock_key = ?")
		args = append(args, hashSHA256(plainUID), hashSHA256(plainKey))
		result = map[string]string{"dockUid": plainUID, "dockKey": plainKey}
	case "disable":
		updates = append(updates, "dock_uid = ''", "dock_key = '0'")
	default:
		sendError(w, "未知对接操作", 400)
		return
	}
	if len(updates) == 0 && adjustment == nil {
		sendSuccess(w, nil, "没有需要更新的字段")
		return
	}
	var current struct {
		Money  decimal.Decimal `db:"money"`
		Roles  string          `db:"roles"`
		Active string          `db:"active"`
		IP     string          `db:"ip_address"`
	}
	status := 500
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		if err := tx.GetContext(r.Context(), &current, "SELECT money, roles, active, ip_address FROM lc_study_user WHERE uid = ? FOR UPDATE", req.UID); err != nil {
			return err
		}
		roles, active := current.Roles, current.Active
		if value, ok := req.Fields["roles"]; ok {
			roles = value
		}
		if value, ok := req.Fields["active"]; ok {
			active = value
		}
		if active == "0" && hasRole(roles, "role_admin") {
			status = 400
			return fmt.Errorf("禁止封禁管理员")
		}
		if parentUID, ok := req.Fields["uuid"]; ok && parentUID != "0" {
			var count int
			if err := tx.GetContext(r.Context(), &count, "SELECT COUNT(*) FROM lc_study_user WHERE uid = ?", parentUID); err != nil {
				return err
			}
			if count == 0 {
				status = 400
				return fmt.Errorf("上级用户不存在")
			}
		}
		for _, field := range []string{"user", "yqm", "storedomain"} {
			if value := req.Fields[field]; value != "" {
				var count int
				if err := tx.GetContext(r.Context(), &count, "SELECT COUNT(*) FROM lc_study_user WHERE `"+field+"` = ? AND uid <> ?", value, req.UID); err != nil {
					return err
				}
				if count > 0 {
					status = 400
					return fmt.Errorf("%s已被其他用户使用", field)
				}
			}
		}
		// 锁内校验管理员打开编辑框时看到的余额，避免并发下单、退款或重试导致误调账。
		balance := current.Money
		if adjustment != nil {
			if !current.Money.Equal(expectedBalance) {
				status = http.StatusConflict
				return fmt.Errorf("余额已变化，请重新打开用户详情核对后再保存")
			}
			switch adjustment.Mode {
			case "add":
				balance = current.Money.Add(amount)
			case "subtract":
				balance = current.Money.Sub(amount)
			case "set":
				balance = amount
			}
			if balance.IsNegative() {
				status = http.StatusBadRequest
				return fmt.Errorf("扣款金额不能超过当前余额")
			}
			if balance.GreaterThanOrEqual(decimal.NewFromInt(1000000)) {
				status = http.StatusBadRequest
				return fmt.Errorf("调整后余额不能超过999999.9999")
			}
			if result == nil {
				result = make(map[string]string)
			}
			result["money"] = balance.StringFixed(4)
			updates = append(updates, "`money` = ?")
			args = append(args, result["money"])
		} else if value, ok := req.Fields["money"]; ok {
			// 兼容旧管理端的直接设置余额请求。
			balance, _ = decimal.NewFromString(value)
		}
		updated, err := tx.ExecContext(r.Context(), "UPDATE lc_study_user SET "+strings.Join(updates, ", ")+" WHERE uid = ?", append(args, req.UID)...)
		if err != nil {
			return err
		}
		if change := balance.Sub(current.Money); !change.IsZero() {
			if n, err := updated.RowsAffected(); err != nil || n != 1 {
				return fmt.Errorf("余额更新失败")
			}
			title := "加款"
			if change.IsNegative() {
				title = "扣款"
			}
			content := fmt.Sprintf("管理员%d调整余额：%s → %s", mustGetUID(r), current.Money.StringFixed(4), balance.StringFixed(4))
			_, err := tx.ExecContext(r.Context(), "INSERT INTO lc_study_logs (uid, title, content, consume_amount, remaining_amount, operation_time) VALUES (?, ?, ?, ?, ?, NOW())", req.UID, title, content, change.StringFixed(4), balance.StringFixed(4))
			return err
		}
		return nil
	})
	if err != nil {
		switch {
		case err == sql.ErrNoRows:
			sendError(w, "用户不存在", 404)
		case status == http.StatusBadRequest || status == http.StatusConflict:
			sendError(w, err.Error(), status)
		default:
			sendError(w, "更新失败", 500)
		}
		return
	}
	invalidateUserCache(req.UID)
	if _, ok := req.Fields["addprice"]; ok {
		UserAddpriceCache.Delete(req.UID)
	}
	if ip, ok := req.Fields["ip_address"]; ok {
		enqueueCfIPSync(req.UID, current.IP, ip)
	}
	if _, ok := req.Fields["ip_address"]; ok || req.DockAction != "" {
		invalidateDockAuthCache(req.UID)
	}
	for _, field := range []string{"storedomain", "paydata", "touristdata"} {
		if _, ok := req.Fields[field]; ok {
			invalidateMallConfigCache(req.UID)
			break
		}
	}
	if req.Fields["active"] == "0" || req.Password != "" {
		revokeUserRefreshTokens(req.UID)
	}
	sendSuccess(w, result, "更新成功")
}
