package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

const noCourseAutoSchool = "自动识别"

func normalizeNoCourseSchool(school string) string {
	school = CleanStr(school)
	if school == "" {
		return noCourseAutoSchool
	}
	return school
}

type dynamicRemarkField struct {
	Type           string `json:"type"`
	Value          string `json:"value"`
	Label          string `json:"label"`
	Required       bool   `json:"required"`
	SubmitTemplate string `json:"submit_template"`
	RemarkMode     string `json:"remark_mode"`
	Delimiter      string `json:"delimiter"`
}

// validateRequiredDynamicRemarks enforces the required fields declared by the
// product's remarks schema. The browser performs the same check for immediate
// feedback, while this check prevents requests that bypass the form.
func validateRequiredDynamicRemarks(schemaJSON string, values map[string]interface{}) error {
	if strings.TrimSpace(schemaJSON) == "" {
		return nil
	}

	var fields []dynamicRemarkField
	if err := json.Unmarshal([]byte(schemaJSON), &fields); err != nil || fields == nil {
		// Invalid legacy schemas do not render a dynamic form in the browser, so
		// retain the existing behaviour rather than rejecting every order.
		return nil
	}

	for _, field := range fields {
		if !field.Required || strings.TrimSpace(field.Value) == "" {
			continue
		}

		value, exists := values[field.Value]
		if !exists || isEmptyDynamicRemarkValue(value) {
			label := strings.TrimSpace(field.Label)
			if label == "" {
				label = field.Value
			}
			return fmt.Errorf("请填写必填项：%s", label)
		}
	}

	return nil
}

func isEmptyDynamicRemarkValue(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []interface{}:
		return len(v) == 0
	default:
		return false
	}
}

// applyTemplateRemark assembles the single remark string required by the
// template-style upstream. It is enabled only by an explicit remark_mode
// marker on the product schema, so legacy products keep their existing data.
func applyTemplateRemark(schemaJSON string, values map[string]interface{}) {
	var fields []dynamicRemarkField
	if err := json.Unmarshal([]byte(schemaJSON), &fields); err != nil || len(fields) == 0 {
		return
	}

	delimiter := ""
	templateMode := false
	for _, field := range fields {
		if field.Value == "remark" && strings.EqualFold(strings.TrimSpace(field.RemarkMode), "template") {
			templateMode = true
			delimiter = field.Delimiter
			break
		}
	}
	if !templateMode {
		return
	}
	if delimiter == "" {
		delimiter = "|"
	}

	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		key := strings.TrimSpace(field.Value)
		if key == "" || key == "proxyIp" {
			continue
		}
		value, exists := values[key]
		if !exists || isEmptyDynamicRemarkValue(value) {
			continue
		}

		if key == "remark" {
			for _, item := range dynamicRemarkItems(value) {
				if item == "" {
					continue
				}
				text := field.SubmitTemplate
				if text == "" {
					text = "{value}"
				}
				parts = append(parts, strings.ReplaceAll(text, "{value}", item))
			}
			continue
		}

		if field.Type == "boolean" && !isTruthyDynamicRemark(value) {
			continue
		}
		if field.SubmitTemplate == "" {
			continue
		}
		parts = append(parts, strings.ReplaceAll(field.SubmitTemplate, "{value}", formatDynamicRemarkValue(value)))
	}

	if len(parts) > 0 {
		values["remark"] = strings.Join(parts, delimiter)
	}
}

func dynamicRemarkItems(value interface{}) []string {
	switch v := value.(type) {
	case []interface{}:
		items := make([]string, 0, len(v))
		for _, item := range v {
			items = append(items, formatDynamicRemarkValue(item))
		}
		return items
	case []string:
		return v
	default:
		return []string{formatDynamicRemarkValue(value)}
	}
}

func formatDynamicRemarkValue(value interface{}) string {
	switch v := value.(type) {
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", value))
	}
}

func isTruthyDynamicRemark(value interface{}) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true") || strings.TrimSpace(v) == "1"
	case float64:
		return v != 0
	case int:
		return v != 0
	default:
		return false
	}
}

func postOrderCreateHandler(w http.ResponseWriter, r *http.Request) {
	var rawPayload map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&rawPayload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}

	cidRaw, ok := rawPayload["cid"]
	if !ok || cidRaw == nil || fmt.Sprintf("%v", cidRaw) == "" {
		sendError(w, "商品cid不能为空", 400)
		return
	}
	cidVal, _ := strconv.ParseInt(fmt.Sprintf("%v", cidRaw), 10, 64)

	accountsRaw, ok := rawPayload["accounts"].([]interface{})
	if !ok {
		sendError(w, "账号信息格式错误", 400)
		return
	}

	dynamicRemarks := make(map[string]interface{})
	for key, value := range rawPayload {
		if key != "cid" && key != "accounts" {
			// Preserve the original JSON value (including arrays and nested
			// objects) so downstream templates can consume the declared type.
			dynamicRemarks[key] = value
		}
	}

	classInfo, classExists := GetClassByCid(cidVal)
	if classExists {
		if err := validateRequiredDynamicRemarks(classInfo.Remarks, dynamicRemarks); err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		applyTemplateRemark(classInfo.Remarks, dynamicRemarks)
	}

	ddremarkStr := ""
	if len(dynamicRemarks) > 0 {
		if b, err := json.Marshal(dynamicRemarks); err == nil {
			ddremarkStr = string(b)
		}
	}

	uid := mustGetUID(r)

	debounceKey := "order_create:" + strconv.FormatInt(uid, 10)
	result, shared, err := DoWithDebounce(debounceKey, func() (interface{}, error) {
		classInfo, ok := GetClassByCid(cidVal)
		if !ok {
			return nil, fmt.Errorf("商品不存在")
		}
		// 统一使用封装的终极算价函数，自动处理等级与质押的覆盖逻辑
		unitPrice, err := GetFinalProductPrice(r.Context(), uid, cidVal) // 注意 cidVal 的类型转换，如果是 match 接口可能是 int64(payload.Cid)
		if err != nil || unitPrice.IsZero() {
			return nil, fmt.Errorf("商品价格获取失败: %v", err)
		}

		type CourseItem struct{ Kcid, Name string }
		type AccountEntry struct {
			Userinfo string
			Courses  []CourseItem
		}
		accounts := make([]AccountEntry, 0, len(accountsRaw))
		totalCourses := 0
		for _, a := range accountsRaw {
			m, ok := a.(map[string]interface{})
			if !ok {
				continue
			}
			ui := ""
			if s, ok := m["userinfo"].(string); ok {
				ui = s
			}
			courses := []CourseItem{}
			if arr, ok := m["courses"].([]interface{}); ok {
				for _, ci := range arr {
					if cm, ok := ci.(map[string]interface{}); ok {
						k := CleanStr(cm["kcid"])
						n := CleanStr(cm["name"])
						courses = append(courses, CourseItem{Kcid: k, Name: n})
						totalCourses++
					}
				}
			}
			accounts = append(accounts, AccountEntry{Userinfo: ui, Courses: courses})
		}

		if len(accounts) == 0 {
			return nil, fmt.Errorf("账号信息不能为空")
		}

		totalCost := unitPrice.Mul(decimal.NewFromInt(int64(totalCourses)))

		var userInfo struct {
			Money *string `db:"money"`
		}
		if err := db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
			return nil, fmt.Errorf("查询用户余额失败: %w", err)
		}
		curMoney, _ := DecimalFromString(SafeStr(userInfo.Money))
		if curMoney.LessThan(totalCost) {
			return nil, fmt.Errorf("余额不足")
		}

		ctx := r.Context()
		// 资金日志延迟到事务提交成功后再投递。insertLog 是异步写独立日志表、
		// 不在本事务内，若在循环中途直接投递、随后事务因某账号余额不足回滚，
		// 就会残留"已扣款"流水但余额其实没动，造成账实不符。
		type pendingLog struct {
			content string
			consume decimal.Decimal
			remain  decimal.Decimal
		}
		var pendingLogs []pendingLog
		txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			checkStmt, err := tx.Prepare("SELECT oid FROM lc_study_order WHERE noun = ? AND school = ? AND `user` = ? AND `pass` = ? AND kcid = ? AND kcname = ? AND hid = ?" + orderDuplicateActiveSQL + " LIMIT 1")
			if err != nil {
				return fmt.Errorf("预编译查询失败: %w", err)
			}
			defer func() { _ = checkStmt.Close() }()

			insertStmt, err := tx.Prepare(`INSERT INTO lc_study_order (oid, uid, cid, fenlei, hid, ptname, school, ` + "`user`" + `, ` + "`pass`" + `, kcid, kcname, cost, noun, addtime, dockstatus, remarks, ddremark) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
			if err != nil {
				return fmt.Errorf("预编译插入失败: %w", err)
			}
			defer func() { _ = insertStmt.Close() }()

			nowStr := time.Now().Format("2006-01-02 15:04:05")
			dockVal := int64(0)
			if classInfo.Docking != "" {
				dockVal, _ = strconv.ParseInt(classInfo.Docking, 10, 64)
			}
			dockstatus := "0"
			if dockVal == 0 {
				dockstatus = "99"
			}
			nounStr := classInfo.Noun
			ptnameStr := classInfo.Name
			fenleiVal := int64(0)
			if classInfo.Fenlei != "" {
				fenleiVal, _ = strconv.ParseInt(classInfo.Fenlei, 10, 64)
			}
			cidVal := classInfo.Cid

			unit := getPriceUnit()

			for _, acc := range accounts {
				tokens := strings.Fields(acc.Userinfo)
				var school, user, pass string
				if len(tokens) > 2 {
					school = CleanStr(tokens[0])
					user = CleanStr(tokens[1])
					pass = CleanStr(tokens[2])
				} else if len(tokens) == 2 {
					school = "自动识别"
					user = CleanStr(tokens[0])
					pass = CleanStr(tokens[1])
				} else {
					continue
				}

				for _, c := range acc.Courses {
					var existingOidRow OrderOIDRow
					err := checkStmt.QueryRow(nounStr, school, user, pass, c.Kcid, c.Name, dockVal).Scan(&existingOidRow.OID)
					if err == nil && existingOidRow.OID != nil && *existingOidRow.OID != "" {
						return fmt.Errorf("此信息已被你或他人下过，请修改信息或删除上个订单后在下!")
					}

					feeStr := DecimalToString(unitPrice)
					oid := GenerateOrderID()

					kcname := cleanKcname(c.Name)
					_, err = insertStmt.Exec(oid, uid, cidVal, fenleiVal, dockVal, ptnameStr, school, user, pass, c.Kcid, CleanStr(kcname), feeStr, nounStr, nowStr, dockstatus, "", ddremarkStr)
					if err != nil {
						return fmt.Errorf("插入订单失败: %w", err)
					}

					res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", feeStr, uid, feeStr)
					if err != nil {
						return fmt.Errorf("扣款失败: %w", err)
					}
					affected, _ := res.RowsAffected()
					if affected == 0 {
						return fmt.Errorf("余额不足")
					}

					// 查询扣款后的最新余额
					var newMoney string
					if err := tx.QueryRow("SELECT money FROM lc_study_user WHERE uid = ?", uid).Scan(&newMoney); err == nil {
						curMoney, _ = DecimalFromString(newMoney)
					}

					pendingLogs = append(pendingLogs, pendingLog{
						content: fmt.Sprintf("%s %s %s %s 扣除 -%s%s", ptnameStr, school, user, c.Name, feeStr, unit),
						consume: unitPrice.Neg(),
						remain:  curMoney,
					})
				}
			}

			return nil
		})

		if txErr != nil {
			return nil, fmt.Errorf("%s", txErr)
		}

		// 事务已提交成功，此时才投递资金日志，保证账实一致。
		for _, pl := range pendingLogs {
			_ = insertLog("添加任务", pl.content, pl.consume, pl.remain, uid)
		}

		return "下单成功", nil
	})

	if err != nil {
		if shared {
			sendError(w, "请求处理中，请勿重复点击", 429)
			return
		}
		errMsg := fmt.Sprintf("%v", err)
		if strings.Contains(errMsg, "余额不足") {
			sendError(w, errMsg, 402)
			return
		}
		if strings.Contains(errMsg, "不存在") {
			sendError(w, errMsg, 400)
			return
		}
		sendError(w, errMsg, 500)
		return
	}

	sendSuccess(w, nil, result.(string))
}

func postOrderCreateNoCourseHandler(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Cid      interface{}   `json:"cid"`
		Accounts []interface{} `json:"accounts"`
		Userinfo []string      `json:"userinfo"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		sendError(w, "参数解析失败", 400)
		return
	}
	if payload.Cid == nil || fmt.Sprintf("%v", payload.Cid) == "" {
		sendError(w, "商品cid不能为空", 400)
		return
	}
	cidVal, _ := strconv.ParseInt(fmt.Sprintf("%v", payload.Cid), 10, 64)

	uid := mustGetUID(r)

	debounceKey := "order_create_nocourse:" + strconv.FormatInt(uid, 10)
	result, shared, err := DoWithDebounce(debounceKey, func() (interface{}, error) {
		classInfo, ok := GetClassByCid(cidVal)
		if !ok {
			return nil, fmt.Errorf("商品不存在")
		}
		// 统一使用封装的终极算价函数，自动处理等级与质押的覆盖逻辑
		unitPrice, err := GetFinalProductPrice(r.Context(), uid, cidVal) // 注意 cidVal 的类型转换，如果是 match 接口可能是 int64(payload.Cid)
		if err != nil || unitPrice.IsZero() {
			return nil, fmt.Errorf("商品价格获取失败: %v", err)
		}

		type CourseItem struct{ Name string }
		type AccountEntry struct {
			School  string
			User    string
			Pass    string
			Courses []CourseItem
		}
		accounts := make([]AccountEntry, 0)

		if len(payload.Accounts) > 0 {
			for _, a := range payload.Accounts {
				m, ok := a.(map[string]interface{})
				if !ok {
					continue
				}
				ui := ""
				if s, ok := m["userinfo"].(string); ok {
					ui = s
				}
				parts := strings.Fields(ui)
				var school, userVal, passVal string
				if len(parts) >= 4 {
					school = CleanStr(parts[0])
					userVal = CleanStr(parts[1])
					passVal = CleanStr(parts[2])
				} else if len(parts) >= 3 {
					school = CleanStr(parts[0])
					userVal = CleanStr(parts[1])
					passVal = CleanStr(parts[2])
				} else if len(parts) == 2 {
					userVal = CleanStr(parts[0])
					passVal = CleanStr(parts[1])
				} else if len(parts) == 1 {
					userVal = CleanStr(parts[0])
				}
				courses := []CourseItem{}
				if arr, ok := m["courses"].([]interface{}); ok {
					for _, ci := range arr {
						if cm, ok := ci.(map[string]interface{}); ok {
							n := CleanStr(cm["name"])
							if n != "" {
								courses = append(courses, CourseItem{Name: n})
							}
						}
					}
				}
				school = normalizeNoCourseSchool(school)
				if userVal == "" || passVal == "" || len(courses) == 0 {
					continue
				}
				accounts = append(accounts, AccountEntry{School: school, User: userVal, Pass: passVal, Courses: courses})
			}
		} else if len(payload.Userinfo) > 0 {
			for _, line := range payload.Userinfo {
				parts := strings.Fields(line)
				if len(parts) < 3 {
					continue
				}
				var school, userVal, passVal, courseName string
				if len(parts) >= 4 {
					school = CleanStr(parts[0])
					userVal = CleanStr(parts[1])
					passVal = CleanStr(parts[2])
					courseName = strings.Join(parts[3:], " ")
				} else if len(parts) == 3 {
					school = noCourseAutoSchool
					userVal = CleanStr(parts[0])
					passVal = CleanStr(parts[1])
					courseName = CleanStr(parts[2])
				}
				courses := []CourseItem{}
				if courseName != "" {
					courses = append(courses, CourseItem{Name: courseName})
				}
				school = normalizeNoCourseSchool(school)
				if userVal == "" || passVal == "" || len(courses) == 0 {
					continue
				}
				accounts = append(accounts, AccountEntry{School: school, User: userVal, Pass: passVal, Courses: courses})
			}
		}

		if len(accounts) == 0 {
			return nil, fmt.Errorf("没有可下单的账户信息")
		}

		totalCourses := 0
		for _, acc := range accounts {
			totalCourses += len(acc.Courses)
		}
		totalCost := unitPrice.Mul(decimal.NewFromInt(int64(totalCourses)))

		var userInfo struct {
			Money *string `db:"money"`
		}
		if err := db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
			return nil, fmt.Errorf("查询用户余额失败: %w", err)
		}
		curMoney, _ := DecimalFromString(SafeStr(userInfo.Money))
		if curMoney.LessThan(totalCost) {
			return nil, fmt.Errorf("余额不足")
		}

		ctx := r.Context()
		var inserted int
		var exists int
		// 资金日志延迟到事务提交成功后再投递，避免事务回滚后残留虚假扣款流水。
		type pendingLog struct {
			content string
			consume decimal.Decimal
			remain  decimal.Decimal
		}
		var pendingLogs []pendingLog
		txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			checkStmt, err := tx.Prepare("SELECT oid FROM lc_study_order WHERE noun = ? AND school = ? AND `user` = ? AND `pass` = ? AND kcname = ? AND hid = ?" + orderDuplicateActiveSQL + " LIMIT 1")
			if err != nil {
				return fmt.Errorf("预编译查询失败: %w", err)
			}
			defer func() { _ = checkStmt.Close() }()

			insertStmt, err := tx.Prepare(`INSERT INTO lc_study_order (oid, uid, cid, fenlei, hid, ptname, school, ` + "`user`" + `, ` + "`pass`" + `, kcname, cost, noun, addtime, dockstatus, remarks) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
			if err != nil {
				return fmt.Errorf("预编译插入失败: %w", err)
			}
			defer func() { _ = insertStmt.Close() }()

			nowStr := time.Now().Format("2006-01-02 15:04:05")
			dockVal := int64(0)
			if classInfo.Docking != "" {
				dockVal, _ = strconv.ParseInt(classInfo.Docking, 10, 64)
			}
			dockstatus := "0"
			if dockVal == 0 {
				dockstatus = "99"
			}
			nounStr := classInfo.Noun
			ptnameStr := classInfo.Name
			fenleiVal := int64(0)
			if classInfo.Fenlei != "" {
				fenleiVal, _ = strconv.ParseInt(classInfo.Fenlei, 10, 64)
			}
			cidVal := classInfo.Cid

			unit := getPriceUnit()

			for _, acc := range accounts {
				for _, c := range acc.Courses {
					var existingOidRow OrderOIDRow
					err := checkStmt.QueryRow(nounStr, acc.School, acc.User, acc.Pass, c.Name, dockVal).Scan(&existingOidRow.OID)
					if err == nil && existingOidRow.OID != nil && *existingOidRow.OID != "" {
						exists++
						continue
					}

					feeStr := DecimalToString(unitPrice)
					oid := GenerateOrderID()

					kcname := cleanKcname(c.Name)
					_, err = insertStmt.Exec(oid, uid, cidVal, fenleiVal, dockVal, ptnameStr, acc.School, acc.User, acc.Pass, CleanStr(kcname), feeStr, nounStr, nowStr, dockstatus, "")
					if err != nil {
						return fmt.Errorf("插入订单失败: %w", err)
					}

					res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", feeStr, uid, feeStr)
					if err != nil {
						return fmt.Errorf("扣款失败: %w", err)
					}
					affected, _ := res.RowsAffected()
					if affected == 0 {
						return fmt.Errorf("余额不足")
					}

					pendingLogs = append(pendingLogs, pendingLog{
						content: fmt.Sprintf("%s %s %s %s 扣除 -%s%s", ptnameStr, acc.School, acc.User, c.Name, feeStr, unit),
						consume: unitPrice.Neg(),
						remain:  curMoney,
					})
					inserted++
				}
			}

			return nil
		})

		if txErr != nil {
			return nil, fmt.Errorf("%s", txErr)
		}

		// 事务提交成功后才投递资金日志，保证账实一致。
		for _, pl := range pendingLogs {
			_ = insertLog("添加任务", pl.content, pl.consume, pl.remain, uid)
		}

		return fmt.Sprintf("下单完成，成功 %d，已存在 %d", inserted, exists), nil
	})

	if err != nil {
		if shared {
			sendError(w, "请求处理中，请勿重复点击", 429)
			return
		}
		errMsg := fmt.Sprintf("%v", err)
		if strings.Contains(errMsg, "余额不足") {
			sendError(w, errMsg, 402)
			return
		}
		if strings.Contains(errMsg, "不存在") {
			sendError(w, errMsg, 400)
			return
		}
		sendError(w, errMsg, 500)
		return
	}

	sendSuccess(w, nil, result.(string))
}
