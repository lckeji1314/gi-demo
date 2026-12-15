package main

import (
	"context"
	"fmt"
	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
	"golang.org/x/sync/singleflight"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ================================
// 第三方 API 对接接口
// 所有接口通过 apiKeyAuthMiddleware 鉴权（POST uid + key）
// 鉴权通过后 mustGetUID(r) 可获取用户真实 uid
// 返回格式统一：成功 {"code": 1, "msg": "xxx", ...}  失败 {"code": 0, "msg": "xxx"}
// ================================

// orderProgressSfg 单订单拉进度 singleflight，防止同一 oid 并发同时拉API
var orderProgressSfg singleflight.Group

// dbOrderCache 数据库结果短缓存，保护DB防刷（TTL 1秒），key=oid
var dbOrderCache = NewRedisJSONCache[string, map[string]interface{}](RedisDBOrderAPI, "api:order", 1*time.Second)

// apiPullCooldownCache API拉取冷却锁（TTL 60秒），key=oid
var apiPullCooldownCache = NewRedisJSONCache[string, bool](RedisDBOrderAPI, "api:pull_cooldown", 60*time.Second)

// apiBatchOrderSyncRateCache 批量查单限流，key=uid
var apiBatchOrderSyncRateCache = NewRedisJSONCache[string, int](RedisDBOrderAPI, "api:batch_order_sync_rate", time.Second)

const (
	apiBatchOrderSyncMaxLimit        = 1000
	apiBatchOrderSyncRateLimit int64 = 1
	apiBatchOrderSyncWindow          = time.Second
	apiBatchOrderSyncIndexName       = "idx_uid_oid"
)

func ensureBatchOrderSyncIndex() error {
	var count int
	if err := db.Get(&count, `
		SELECT COUNT(1)
		FROM information_schema.statistics
		WHERE table_schema = DATABASE()
		  AND table_name = 'lc_study_order'
		  AND index_name = ?
	`, apiBatchOrderSyncIndexName); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err := db.Exec(`ALTER TABLE lc_study_order ADD INDEX idx_uid_oid (uid, oid)`)
	return err
}

// apiGetBalanceHandler 对接余额查询接口
// POST /api/v1/getBalance  (uid + key 由中间件校验)
func apiGetBalanceHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	var money string
	err := db.Get(&money, "SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	if err != nil {
		sendDockError(w, "查询失败", http.StatusOK)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code":  1,
		"msg":   "查询成功",
		"money": money,
	})
}

// apiQueryCourseHandler 对接查课接口
// POST /api/v1/queryCourse
// 参数：uid, key（中间件校验）, platform(商品ID/cid), school, user, pass
func apiQueryCourseHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)
	ctx := r.Context()

	// 从 POST 读取业务参数
	platform := strings.TrimSpace(r.FormValue("platform"))
	school := strings.TrimSpace(r.FormValue("school"))
	user := strings.TrimSpace(r.FormValue("user"))
	pass := strings.TrimSpace(r.FormValue("pass"))
	courseType := strings.TrimSpace(r.FormValue("type"))

	if platform == "" {
		sendDockError(w, "platform 不能为空", http.StatusOK)
		return
	}
	if user == "" || pass == "" {
		sendDockError(w, "账号或密码不能为空", http.StatusOK)
		return
	}

	// 检查余额是否满足最低查课余额要求
	minBalanceStr, _ := GetConfigFromDB("api_ck")
	if minBalanceStr != "" {
		minBalance, _ := decimal.NewFromString(minBalanceStr)
		if minBalance.GreaterThan(decimal.Zero) {
			var currentMoney string
			_ = db.Get(&currentMoney, "SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ? LIMIT 1", opUid)
			userBalance, _ := decimal.NewFromString(currentMoney)
			if userBalance.LessThan(minBalance) {
				sendDockError(w, fmt.Sprintf("API查课最低余额需要%s", minBalanceStr), http.StatusOK)
				return
			}
		}
	}

	// 通过 platform(cid) 获取商品信息
	cidInt, err := strconv.ParseInt(platform, 10, 64)
	if err != nil || cidInt <= 0 {
		sendDockError(w, "platform 参数无效", http.StatusOK)
		return
	}

	classInfo, ok := GetClassByCid(cidInt)
	if !ok || classInfo.Queryplat == "" {
		sendDockError(w, "未找到对应的商品信息", http.StatusOK)
		return
	}

	// 获取查课模板
	tplPtr, err := GetTemplateCached(classInfo.Queryplat, "query_course")
	if err != nil || tplPtr == nil {
		sendDockError(w, "该商品暂不支持查课", http.StatusOK)
		return
	}
	tpl := *tplPtr

	// 获取货源信息
	huoyuanRow, err := GetHuoyuanByHidCached(ctx, classInfo.Queryplat)
	if err != nil || huoyuanRow == nil {
		sendDockError(w, "接口配置异常", http.StatusOK)
		return
	}

	huoyuan := map[string]interface{}{
		"pt":     huoyuanRow.Pt,
		"name":   huoyuanRow.Name,
		"user":   huoyuanRow.User,
		"pass":   huoyuanRow.Pass,
		"status": huoyuanRow.Status,
		"hid":    strconv.FormatInt(huoyuanRow.ID, 10),
	}
	baseURL := huoyuanRow.URL

	// 如果未传 school，默认"自动识别"
	if school == "" {
		school = "自动识别"
	}

	// 构建模板上下文
	cb := &ContextBundle{
		Huoyuan:  huoyuan,
		Order:    map[string]interface{}{},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}
	cb.Input["school"] = school
	cb.Input["account"] = user
	cb.Input["password"] = pass
	cb.Input["noun"] = classInfo.Getnoun

	// 执行查课模板
	res, err := ExecTemplate(ctx, &tpl, baseURL, cb)
	if err != nil {
		sendDockError(w, upstreamErrorMessage(err, "查课请求失败"), http.StatusOK)
		return
	}

	respStr := res["raw"].(string)

	// 解析响应
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	_, extMsg, extData := ParseAPIResponse(respStr, respMapCfg, cb)
	msg := sanitizeMessage(extMsg)

	// 提取 code
	code := 0
	if codeStr, ok := extData["code"]; ok && codeStr != "" {
		if parsed, err := strconv.Atoi(codeStr); err == nil {
			code = parsed
		}
	}

	// 提取 data
	var mappedData interface{}
	if respMapCfg != nil && respMapCfg.Map != nil {
		if dataPath, ok := respMapCfg.Map["data"]; ok {
			mappedData = gjsonGet(respStr, dataPath)
		}
	}

	// 判断是否成功：data 有值即成功
	isSuccess := mappedData != nil && !isEmptyData(mappedData)

	// 记录查课日志
	var userMoney struct {
		Money *string `db:"money"`
	}
	_ = db.Get(&userMoney, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", opUid)
	rem := decimal.NewFromFloat(SafeStringToFloat(userMoney.Money))
	logInfo := fmt.Sprintf("%s-API查课：%s %s %s", classInfo.Name, school, user, pass)
	_ = insertLog("查课", logInfo, decimal.Zero, rem, opUid)

	// 返回结果
	if isSuccess {
		// type=xiaochu 时：提取所有课程 name 拼接，返回固定数组格式
		if courseType == "xiaochu" {
			writeJSON(w, http.StatusOK, buildXiaochuResponse(code, msg, mappedData, classInfo.Name, user, pass, school))
		} else {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"code": 1,
				"msg":  msg,
				"data": mappedData,
			})
		}
	} else {
		if msg == "" {
			msg = "查课失败"
		}
		sendDockError(w, msg, http.StatusOK)
	}
}

// buildXiaochuResponse 构建 type=xiaochu 的特殊返回格式
// data 数组：[商品名, 账号, 密码, 学校, 课程名逗号拼接]
func buildXiaochuResponse(code int, msg string, data interface{}, className, user, pass, school string) map[string]interface{} {
	// 从 data 中提取所有课程的 name 字段，用逗号拼接
	var names []string
	if dataArr, ok := data.([]interface{}); ok {
		for _, item := range dataArr {
			if m, ok := item.(map[string]interface{}); ok {
				if name, ok := m["name"].(string); ok && name != "" {
					names = append(names, name)
				}
			}
		}
	}

	return map[string]interface{}{
		"code": code,
		"msg":  msg,
		"data": []string{className, user, pass, school, strings.Join(names, ",")},
	}
}

// apiCreateOrderHandler 对接下单接口
// POST /api/v1/createOrder
// 参数：platform(cid), school, user, pass, kcid(可选), kcname, 及其他备注参数（Form Data 单独发送）
func apiCreateOrderHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)
	ctx := r.Context()

	// 必须先解析表单数据
	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	// 从 POST 表单读取业务参数
	platform := strings.TrimSpace(r.FormValue("platform"))
	school := strings.TrimSpace(r.FormValue("school"))
	user := strings.TrimSpace(r.FormValue("user"))
	pass := strings.TrimSpace(r.FormValue("pass"))
	kcid := strings.TrimSpace(r.FormValue("kcid"))
	kcname := strings.TrimSpace(r.FormValue("kcname"))
	// config：API 直接发送的 JSON 备注参数，直接覆盖 ddremark
	configStr := strings.TrimSpace(r.FormValue("config"))
	if platform == "" {
		sendDockError(w, "platform 不能为空", http.StatusOK)
		return
	}
	if user == "" || pass == "" {
		sendDockError(w, "账号或密码不能为空", http.StatusOK)
		return
	}
	if kcname == "" {
		sendDockError(w, "课程名不能为空", http.StatusOK)
		return
	}

	// 支持 kcname 和 kcid 以逗号分隔，拆分为多课程
	kcnameList := strings.Split(kcname, ",")
	kcidList := strings.Split(kcid, ",")

	// 通过 platform(cid) 获取商品信息
	cidInt, err := strconv.ParseInt(platform, 10, 64)
	if err != nil || cidInt <= 0 {
		sendDockError(w, "platform 参数无效", http.StatusOK)
		return
	}

	classInfo, ok := GetClassByCid(cidInt)
	if !ok {
		sendDockError(w, "商品不存在", http.StatusOK)
		return
	}

	// 统一使用封装的终极算价函数
	unitPrice, err := GetFinalProductPrice(ctx, opUid, cidInt)
	if err != nil || unitPrice.IsZero() {
		sendDockError(w, "商品价格获取失败", http.StatusOK)
		return
	}

	// kcname 支持逗号分隔的多门课程，每门课各建一条订单，扣款必须按课程数计总额，
	// 否则传 kcname=a,b,c 会插入 3 单却只扣 1 份单价（1 份钱买 3 单）。
	courseCount := len(kcnameList)
	if courseCount <= 0 {
		courseCount = 1
	}
	totalPrice := unitPrice.Mul(decimal.NewFromInt(int64(courseCount)))

	// 检查余额是否满足最低下单余额要求
	minXdStr, _ := GetConfigFromDB("api_xd")
	if minXdStr != "" {
		minXd, _ := decimal.NewFromString(minXdStr)
		if minXd.GreaterThan(decimal.Zero) {
			var currentMoney string
			_ = db.Get(&currentMoney, "SELECT COALESCE(money, '0') FROM lc_study_user WHERE uid = ? LIMIT 1", opUid)
			userBalance, _ := decimal.NewFromString(currentMoney)
			if userBalance.LessThan(minXd) {
				sendDockError(w, fmt.Sprintf("API下单最低余额需要%s", minXdStr), http.StatusOK)
				return
			}
		}
	}

	// 防抖 + 事务下单
	var createdOid string
	debounceKey := "api_order_create:" + strconv.FormatInt(opUid, 10)
	result, shared, err := DoWithDebounce(debounceKey, func() (interface{}, error) {
		// 检查余额
		var userInfo struct {
			Money *string `db:"money"`
		}
		if err := db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", opUid); err != nil {
			return nil, fmt.Errorf("查询用户余额失败: %w", err)
		}
		curMoney, _ := DecimalFromString(SafeStr(userInfo.Money))
		if curMoney.LessThan(totalPrice) {
			return nil, fmt.Errorf("余额不足")
		}

		// 开启事务
		txErr := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			feeStr := DecimalToString(unitPrice)       // 单门课程价格，写入每条订单的 cost
			totalFeeStr := DecimalToString(totalPrice) // 多门课程总价，用于扣款
			nowStr := time.Now().Format("2006-01-02 15:04:05")

			dockVal := int64(0)
			if classInfo.Docking != "" {
				dockVal, _ = strconv.ParseInt(classInfo.Docking, 10, 64)
			}

			dockstatus := "0"
			if dockVal == 0 {
				dockstatus = "99"
			}

			fenleiVal := int64(0)
			if classInfo.Fenlei != "" {
				fenleiVal, _ = strconv.ParseInt(classInfo.Fenlei, 10, 64)
			}

			// 遍历每个课程，分别为其创建一条订单记录
			for i := 0; i < len(kcnameList); i++ {
				singleKcname := cleanKcname(strings.TrimSpace(kcnameList[i]))
				singleKcid := ""
				if i < len(kcidList) {
					singleKcid = strings.TrimSpace(kcidList[i])
				}

				// 检查是否重复下单（针对单个课程）
				var existingOid string
				checkErr := tx.Get(&existingOid, "SELECT oid FROM lc_study_order WHERE noun = ? AND school = ? AND `user` = ? AND `pass` = ? AND kcid = ? AND kcname = ? AND hid = ?"+orderDuplicateActiveSQL+" LIMIT 1",
					classInfo.Noun, school, user, pass, singleKcid, singleKcname, dockVal)
				if checkErr == nil && existingOid != "" {
					return fmt.Errorf("此信息已被你或他人下过，请修改信息或删除上个订单后在下!")
				}

				oid := GenerateOrderID()
				createdOid = oid

				// 与网站下单一致，显式初始化无默认值的 remarks；config 仍写入 ddremark。
				_, err := tx.Exec(`INSERT INTO lc_study_order (oid, uid, cid, fenlei, hid, ptname, school, `+"`user`"+`, `+"`pass`"+`, kcid, kcname, cost, noun, addtime, dockstatus, remarks, ddremark) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					oid, opUid, classInfo.Cid, fenleiVal, dockVal, classInfo.Name, school, user, pass, singleKcid, singleKcname, feeStr, classInfo.Noun, nowStr, dockstatus, "", configStr)
				if err != nil {
					return fmt.Errorf("插入订单失败: %w", err)
				}
			}

			// 扣款：按多门课程总价扣除（totalFeeStr = 单价 × 课程数）
			res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", totalFeeStr, opUid, totalFeeStr)
			if err != nil {
				return fmt.Errorf("扣款失败: %w", err)
			}
			affected, _ := res.RowsAffected()
			if affected == 0 {
				return fmt.Errorf("余额不足")
			}

			// 查询扣款后的最新余额
			var newMoney string
			if err := tx.QueryRow("SELECT money FROM lc_study_user WHERE uid = ?", opUid).Scan(&newMoney); err == nil {
				curMoney, _ = DecimalFromString(newMoney)
			}

			unit := getPriceUnit()
			_ = insertLog("API下单", fmt.Sprintf("%s %s %s %s 扣除 -%s%s", classInfo.Name, school, user, kcname, totalFeeStr, unit), totalPrice.Neg(), curMoney, opUid)

			return nil
		})

		if txErr != nil {
			return nil, fmt.Errorf("%s", txErr)
		}

		return "下单成功", nil
	})

	if err != nil {
		if shared {
			sendDockError(w, "请求处理中，请勿重复点击", http.StatusOK)
			return
		}
		errMsg := fmt.Sprintf("%v", err)
		if strings.Contains(errMsg, "余额不足") {
			sendDockError(w, errMsg, http.StatusOK)
			return
		}
		sendDockError(w, errMsg, http.StatusOK)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  result.(string),
		"id":   createdOid,
	})
}

// apiQueryOrderHandler 对接查单接口
// POST /api/v1/queryOrder
// 参数：username（账号）或 oid（二选一，至少传一个）
// oid 查询时：单flight 防击穿 + 1分钟Redis缓存，确保进度及时且不过频调用API
// username 查询时：返回所有匹配订单（不拉进度，避免放大）
func apiQueryOrderHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)
	ctx := r.Context()

	// 必须先解析表单数据
	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	oid := strings.TrimSpace(r.FormValue("oid"))

	// 两者都为空，报错
	if username == "" && oid == "" {
		sendDockError(w, "username 或 oid 至少传一个", http.StatusOK)
		return
	}

	if oid != "" {
		var finalData map[string]interface{}

		// ==================== 防线 1：极短 DB 缓存 (3秒) ====================
		if item := dbOrderCache.Get(oid); item != nil {
			finalData = item.Value()
		} else {
			// ==================== 防线 2：查询数据库最新状态 ====================
			var dbOrder struct {
				OID           string  `db:"oid"`
				Ptname        string  `db:"ptname"`
				School        string  `db:"school"`
				User          string  `db:"user"`
				Pass          string  `db:"pass"`
				KCname        string  `db:"kcname"`
				Addtime       string  `db:"addtime"`
				ExamStartTime *string `db:"examStartTime"`
				ExamEndTime   *string `db:"examEndTime"`
				Status        string  `db:"status"`
				Process       string  `db:"process"`
				Remarks       string  `db:"remarks"`
			}

			querySQL := "SELECT oid, ptname, school, `user`, `pass`, kcname, addtime, examStartTime, examEndTime, status, process, remarks FROM lc_study_order WHERE oid = ? AND uid = ? LIMIT 1"
			err := db.Get(&dbOrder, querySQL, oid, opUid)
			if err != nil {
				sendDockError(w, "订单不存在或无权访问", http.StatusOK)
				return
			}

			examStart, examEnd := "", ""
			if dbOrder.ExamStartTime != nil {
				examStart = *dbOrder.ExamStartTime
			}
			if dbOrder.ExamEndTime != nil {
				examEnd = *dbOrder.ExamEndTime
			}

			finalData = map[string]interface{}{
				"id":            dbOrder.OID,
				"ptname":        dbOrder.Ptname,
				"school":        dbOrder.School,
				"user":          dbOrder.User,
				"pass":          dbOrder.Pass,
				"kcname":        dbOrder.KCname,
				"addtime":       dbOrder.Addtime,
				"examStartTime": examStart,
				"examEndTime":   examEnd,
				"status":        dbOrder.Status,
				"process":       dbOrder.Process,
				"remarks":       dbOrder.Remarks,
			}

			dbOrderCache.Set(oid, finalData, CacheDefaultTTL)
		}

		// ==================== 防线 3：判断 API 是否在冷却期 ====================
		if apiPullCooldownCache.Has(oid) {
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"code": 1,
				"msg":  "查询成功",
				"data": []map[string]interface{}{finalData},
			})
			return
		}

		// ==================== 触发拉取上游 API ====================
		result, err, shared := orderProgressSfg.Do(oid, func() (interface{}, error) {
			data, fetchErr := fetchAndCacheProgress(ctx, opUid, oid)
			return templateProgressMessage{Data: data, Message: upstreamLastMessage(ctx, "查询成功")}, fetchErr
		})

		if err != nil {
			if shared {
				sendDockError(w, "请求处理中，请勿重复点击", http.StatusOK)
				return
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"code": 1,
				"msg":  "拉取进度延迟，显示当前最新记录",
				"data": []map[string]interface{}{finalData},
			})
			return
		}

		apiPullCooldownCache.Set(oid, true, CacheDefaultTTL)

		progress := result.(templateProgressMessage)
		newData := progress.Data

		dbOrderCache.Set(oid, newData, CacheDefaultTTL)

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 1,
			"msg":  progress.Message,
			"data": []map[string]interface{}{newData},
		})
		return
	}

	// ==================== username 查询：返回所有匹配订单（不拉进度） ====================
	querySQL := "SELECT oid, ptname, school, `user`, `pass`, kcname, addtime, examStartTime, examEndTime, status, process, remarks FROM lc_study_order WHERE uid = ? AND `user` = ?"

	var rows []struct {
		OID           string  `db:"oid"`
		Ptname        string  `db:"ptname"`
		School        string  `db:"school"`
		User          string  `db:"user"`
		Pass          string  `db:"pass"`
		KCname        string  `db:"kcname"`
		Addtime       string  `db:"addtime"`
		ExamStartTime *string `db:"examStartTime"`
		ExamEndTime   *string `db:"examEndTime"`
		Status        string  `db:"status"`
		Process       string  `db:"process"`
		Remarks       string  `db:"remarks"`
	}
	args := []interface{}{opUid, username}
	if err := db.Select(&rows, querySQL, args...); err != nil || len(rows) == 0 {
		sendDockError(w, "未查询到订单信息", http.StatusOK)
		return
	}

	dataList := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		examStart := ""
		if row.ExamStartTime != nil {
			examStart = *row.ExamStartTime
		}
		examEnd := ""
		if row.ExamEndTime != nil {
			examEnd = *row.ExamEndTime
		}
		dataList = append(dataList, map[string]interface{}{
			"id":            row.OID,
			"ptname":        row.Ptname,
			"school":        row.School,
			"user":          row.User,
			"pass":          row.Pass,
			"kcname":        row.KCname,
			"addtime":       row.Addtime,
			"examStartTime": examStart,
			"examEndTime":   examEnd,
			"status":        row.Status,
			"process":       row.Process,
			"remarks":       row.Remarks,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  "查询成功",
		"data": dataList,
	})
}

type templateProgressMessage struct {
	Data    map[string]interface{}
	Message string
}

type apiBatchOrderSyncRow struct {
	OID           string `db:"oid"`
	Ptname        string `db:"ptname"`
	School        string `db:"school"`
	User          string `db:"user"`
	Pass          string `db:"pass"`
	KCname        string `db:"kcname"`
	Addtime       string `db:"addtime"`
	ExamStartTime string `db:"examStartTime"`
	ExamEndTime   string `db:"examEndTime"`
	Status        string `db:"status"`
	Process       string `db:"process"`
	Remarks       string `db:"remarks"`
}

// apiQueryOrderBatchHandler 批量查单同步接口
// POST /api/v1/queryOrderBatch
// 参数：cursor 可选，上一页返回的 next_cursor（最后一条 oid）；固定最多返回 1000 条
func apiQueryOrderBatchHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	limit := apiBatchOrderSyncMaxLimit

	rateKey := strconv.FormatInt(opUid, 10)
	allowed, _, err := redisAtomicFixedWindowAllow(apiBatchOrderSyncRateCache, rateKey, apiBatchOrderSyncRateLimit, apiBatchOrderSyncWindow)
	if err == nil && !allowed {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code":        0,
			"msg":         "请求过于频繁，请1秒后再试",
			"retry_after": int(apiBatchOrderSyncWindow / time.Second),
			"limit":       apiBatchOrderSyncMaxLimit,
		})
		return
	}

	lockKey := fmt.Sprintf("api:query_order_batch:%d", opUid)
	releaseLock, locked := acquireRedisLock(r.Context(), lockKey, 30*time.Second)
	if !locked {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code":        0,
			"msg":         "批量同步处理中，请稍后继续请求",
			"retry_after": 1,
			"limit":       apiBatchOrderSyncMaxLimit,
		})
		return
	}
	defer releaseLock()

	cursor := strings.TrimSpace(r.FormValue("cursor"))
	args := []interface{}{opUid}
	whereSQL := "WHERE uid = ?"
	if cursor != "" {
		whereSQL += " AND oid < ?"
		args = append(args, cursor)
	}

	querySQL := "SELECT oid, ptname, school, `user`, `pass`, kcname, " +
		"DATE_FORMAT(addtime, '%Y-%m-%d %H:%i:%s') AS addtime, " +
		"IFNULL(examStartTime, '') AS examStartTime, IFNULL(examEndTime, '') AS examEndTime, " +
		"IFNULL(status, '') AS status, IFNULL(process, '') AS process, IFNULL(remarks, '') AS remarks " +
		"FROM lc_study_order " + whereSQL + " ORDER BY oid DESC LIMIT ?"
	args = append(args, limit+1)

	var rows []apiBatchOrderSyncRow
	if err := db.Select(&rows, querySQL, args...); err != nil {
		sendDockError(w, "查询失败", http.StatusOK)
		return
	}

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}

	dataList := make([]map[string]interface{}, 0, len(rows))
	nextCursor := ""
	for _, row := range rows {
		nextCursor = row.OID
		dataList = append(dataList, map[string]interface{}{
			"id":            row.OID,
			"ptname":        row.Ptname,
			"school":        row.School,
			"user":          row.User,
			"pass":          row.Pass,
			"kcname":        row.KCname,
			"addtime":       row.Addtime,
			"examStartTime": row.ExamStartTime,
			"examEndTime":   row.ExamEndTime,
			"status":        row.Status,
			"process":       row.Process,
			"remarks":       row.Remarks,
		})
	}
	if !hasMore {
		nextCursor = ""
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code":        1,
		"msg":         "查询成功",
		"data":        dataList,
		"count":       len(dataList),
		"limit":       limit,
		"has_more":    hasMore,
		"next_cursor": nextCursor,
	})
}

// fetchAndCacheProgress 查询单个订单信息，拉取上游最新进度，更新数据库，并写入本地缓存
// 逻辑与 updateProgressHandler 完全一致，由 singleflight 保证同一 oid 同时只有一条协程执行
func fetchAndCacheProgress(ctx context.Context, opUid int64, oid string) (map[string]interface{}, error) {
	// 1. 查本地订单
	var orderQuery struct {
		Yid           string `db:"yid"`
		Hid           string `db:"hid"`
		User          string `db:"user"`
		Pass          string `db:"pass"`
		School        string `db:"school"`
		Noun          string `db:"noun"`
		KCname        string `db:"kcname"`
		KCID          string `db:"kcid"`
		Ddremark      string `db:"ddremark"`
		Status        string `db:"status"`
		Remarks       string `db:"remarks"`
		Process       string `db:"process"`
		ExamStartTime string `db:"examStartTime"`
		ExamEndTime   string `db:"examEndTime"`
	}
	err := db.Get(&orderQuery, "SELECT yid, hid, user, pass, school, noun, kcname, kcid, ddremark, status, remarks, process, examStartTime, examEndTime FROM lc_study_order WHERE oid = ? AND uid = ? LIMIT 1", oid, opUid)
	if err != nil || orderQuery.Hid == "" {
		return nil, fmt.Errorf("订单不存在")
	}

	hidStr := orderQuery.Hid

	huoyuanRow, err := GetHuoyuanByHidCached(ctx, hidStr)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		return nil, fmt.Errorf("货源配置异常")
	}

	tplPtr, err := GetTemplateCached(hidStr, "query_order")
	if err != nil || tplPtr == nil {
		return nil, fmt.Errorf("查询模板不存在")
	}
	tpl := *tplPtr

	var ddremarkMap map[string]interface{}
	if orderQuery.Ddremark != "" {
		_ = json.Unmarshal([]byte(orderQuery.Ddremark), &ddremarkMap)
	}

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"hid":  hidStr,
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"oid":    oid,
			"yid":    orderQuery.Yid,
			"user":   orderQuery.User,
			"pass":   orderQuery.Pass,
			"school": orderQuery.School,
			"noun":   orderQuery.Noun,
			"kcname": orderQuery.KCname,
			"kcid":   orderQuery.KCID,
		},
		Ddremark: ddremarkMap,
	}

	result, _ := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)

	respStr := ""
	if raw, ok := result["raw"].(string); ok {
		respStr = raw
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	_, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)

	respYid := extData["yid"]
	respKcname := extData["kcname"]
	statusText := extData["status_text"]
	remarks := extData["remarks"]
	process := extData["process"]
	ksks := extData["ksks"]
	ksjs := extData["ksjs"]

	// 智能合并 Remarks 与 Process（与 updateProgressHandler 一致）
	cleanRemarks := strings.TrimSpace(remarks)
	cleanProcess := strings.TrimSpace(process)
	if cleanRemarks == "" && cleanProcess != "" {
		remarks = cleanProcess
	} else if cleanRemarks != "" && cleanProcess != "" && cleanRemarks != cleanProcess {
		remarks = cleanProcess + " " + cleanRemarks
	}

	orderYidVal := orderQuery.Yid
	orderKcnameVal := orderQuery.KCname
	if orderYidVal != "" {
		if respYid != "" && respYid != orderYidVal {
			return buildOrderData(orderQuery, oid), nil
		}
		if orderQuery.Status == statusText && orderQuery.Remarks == remarks && orderQuery.Process == process && orderQuery.ExamStartTime == ksks && orderQuery.ExamEndTime == ksjs {
			return buildOrderData(orderQuery, oid), nil
		}
		_, _ = db.Exec("UPDATE lc_study_order SET yid=?, status=?, remarks=?, process=?, examStartTime=?, examEndTime=? WHERE oid=? AND yid=?",
			respYid, statusText, remarks, process, ksks, ksjs, oid, respYid)
	} else {
		if respKcname != "" && respKcname != orderKcnameVal {
			return buildOrderData(orderQuery, oid), nil
		}
		if orderQuery.Status == statusText && orderQuery.Remarks == remarks && orderQuery.Process == process && orderQuery.ExamStartTime == ksks && orderQuery.ExamEndTime == ksjs {
			return buildOrderData(orderQuery, oid), nil
		}
		_, _ = db.Exec("UPDATE lc_study_order SET yid=?, status=?, remarks=?, process=?, examStartTime=?, examEndTime=? WHERE oid=? AND kcname=?",
			respYid, statusText, remarks, process, ksks, ksjs, oid, respKcname)
	}

	// 查询更新后的最新订单数据
	var updated struct {
		OID           string `db:"oid"`
		Ptname        string `db:"ptname"`
		School        string `db:"school"`
		User          string `db:"user"`
		Pass          string `db:"pass"`
		KCname        string `db:"kcname"`
		Addtime       string `db:"addtime"`
		ExamStartTime string `db:"examStartTime"`
		ExamEndTime   string `db:"examEndTime"`
		Status        string `db:"status"`
		Process       string `db:"process"`
		Remarks       string `db:"remarks"`
	}
	_ = db.Get(&updated, "SELECT oid, ptname, school, `user`, `pass`, kcname, addtime, examStartTime, examEndTime, status, process, remarks FROM lc_study_order WHERE oid = ? LIMIT 1", oid)

	data := map[string]interface{}{
		"id":            updated.OID,
		"ptname":        updated.Ptname,
		"school":        updated.School,
		"user":          updated.User,
		"pass":          updated.Pass,
		"kcname":        updated.KCname,
		"addtime":       updated.Addtime,
		"examStartTime": updated.ExamStartTime,
		"examEndTime":   updated.ExamEndTime,
		"status":        updated.Status,
		"process":       updated.Process,
		"remarks":       updated.Remarks,
	}

	return data, nil
}

// buildOrderData 从最新数据库数据构建返回 data（用于无需更新时快速返回）
func buildOrderData(orderQuery struct {
	Yid           string `db:"yid"`
	Hid           string `db:"hid"`
	User          string `db:"user"`
	Pass          string `db:"pass"`
	School        string `db:"school"`
	Noun          string `db:"noun"`
	KCname        string `db:"kcname"`
	KCID          string `db:"kcid"`
	Ddremark      string `db:"ddremark"`
	Status        string `db:"status"`
	Remarks       string `db:"remarks"`
	Process       string `db:"process"`
	ExamStartTime string `db:"examStartTime"`
	ExamEndTime   string `db:"examEndTime"`
}, oid string) map[string]interface{} {
	return map[string]interface{}{
		"id":            oid,
		"ptname":        "",
		"school":        orderQuery.School,
		"user":          orderQuery.User,
		"pass":          orderQuery.Pass,
		"kcname":        orderQuery.KCname,
		"addtime":       "",
		"examStartTime": orderQuery.ExamStartTime,
		"examEndTime":   orderQuery.ExamEndTime,
		"status":        orderQuery.Status,
		"process":       orderQuery.Process,
		"remarks":       orderQuery.Remarks,
	}
}

// apiRefreshOrderHandler 对接补单接口
// POST /api/v1/refreshOrder
// 参数：oid（订单ID）
func apiRefreshOrderHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	if oid == "" {
		sendDockError(w, "订单ID不能为空", http.StatusOK)
		return
	}

	type OrderFullRow struct {
		OID        string `db:"oid"`
		HID        string `db:"hid"`
		UID        int64  `db:"uid"`
		User       string `db:"user"`
		School     string `db:"school"`
		KCname     string `db:"kcname"`
		Noun       string `db:"noun"`
		KCID       string `db:"kcid"`
		Yid        string `db:"yid"`
		Dockstatus string `db:"dockstatus"`
		Bsnum      string `db:"bsnum"`
		Ddremark   string `db:"ddremark"`
	}
	var order OrderFullRow
	err := db.Get(&order, "SELECT oid, hid, uid, user, school, kcname, noun, kcid, yid, dockstatus, bsnum, ddremark FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.HID == "" {
		sendDockError(w, "未找到订单", http.StatusOK)
		return
	}

	if order.UID != opUid {
		sendDockError(w, "无权操作此订单", http.StatusOK)
		return
	}

	dockstatus := order.Dockstatus
	if dockstatus == "0" {
		sendDockError(w, "该订单尚未处理", http.StatusOK)
		return
	}
	if dockstatus == "8" {
		sendDockError(w, "该订单未支付", http.StatusOK)
		return
	}

	currentBsnum := int64(0)
	if order.Bsnum != "" {
		v, _ := strconv.ParseInt(order.Bsnum, 10, 64)
		currentBsnum = v
	}
	newBsnum := currentBsnum + 1
	var userInfo struct {
		Money *string `db:"money"`
	}
	_ = db.Get(&userInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", order.UID)
	rem := decimal.NewFromFloat(SafeStringToFloat(userInfo.Money))
	if dockstatus == "99" {
		if err := markOrderRefreshStarted(oid, newBsnum, false); err != nil {
			sendDockError(w, "更新订单状态失败", http.StatusOK)
			return
		}
		logContent := fmt.Sprintf("用户补刷了订单：%s %s", order.User, order.KCname)
		_ = insertLog("API补刷", logContent, decimal.Zero, rem, order.UID)
		insertOrderOpLog(order.UID, oid, "用户补刷了该订单，已进行补刷")
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 1,
			"msg":  "补刷成功",
		})
		return
	}

	hidStr := order.HID
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), hidStr)
	if err != nil || huoyuanRow == nil {
		sendDockError(w, "未找到货源配置", http.StatusOK)
		return
	}

	var ddremarkMap map[string]interface{}
	if order.Ddremark != "" {
		_ = json.Unmarshal([]byte(order.Ddremark), &ddremarkMap)
	}

	tplPtr, err := GetTemplateCached(hidStr, "refresh_order")
	if err != nil || tplPtr == nil {
		sendDockError(w, "未找到补单模板", http.StatusOK)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"pt":   huoyuanRow.Pt,
			"name": huoyuanRow.Name,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
			"hid":  hidStr,
		},
		Order: map[string]interface{}{
			"noun":   order.Noun,
			"user":   order.User,
			"school": order.School,
			"kcname": order.KCname,
			"kcid":   order.KCID,
			"yid":    order.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: ddremarkMap,
	}

	timeoutDuration := 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendDockError(w, upstreamErrorMessage(err, "补刷执行失败"), http.StatusOK)
		return
	}

	rawVal, ok := result["raw"]
	if !ok || rawVal == nil {
		sendDockError(w, "接口返回数据为空或异常", http.StatusOK)
		return
	}
	respStr, ok := rawVal.(string)
	if !ok {
		sendDockError(w, "接口返回类型异常(非字符串格式)", http.StatusOK)
		return
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)
	if !isSuccess {
		if respMsg == "" {
			respMsg = "补刷失败"
		}
		sendDockError(w, respMsg, http.StatusOK)
		return
	}

	if err := markOrderRefreshStarted(oid, newBsnum, dockstatus == "1"); err != nil {
		sendDockError(w, "更新订单状态失败", http.StatusOK)
		return
	}

	// 记录补刷日志（标题为"订单补刷"，与后台补刷区分）
	logContent := fmt.Sprintf("用户补刷了订单：%s %s", order.User, order.KCname)
	_ = insertLog("API补刷", logContent, decimal.Zero, rem, order.UID)
	insertOrderOpLog(order.UID, oid, "用户补刷了该订单，已进行补刷")

	if respMsg == "" {
		respMsg = "补刷成功"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  respMsg,
	})
}

// apiGetClassListHandler 获取商品列表接口
// POST /api/v1/getClassList
// 参数：fenlei（可选，分类筛选）
func apiGetClassListHandler(w http.ResponseWriter, r *http.Request) {
	opUid := mustGetUID(r)

	_ = r.ParseForm()
	fenlei := strings.TrimSpace(r.FormValue("fenlei"))

	// 从缓存获取商品，status=1 只取上架的
	var allClasses []*ClassCacheItem
	if fenlei != "" {
		allClasses = QueryClassesFromCache(0, "", 1, fenlei, "", "")
	} else {
		allClasses = QueryClassesFromCache(0, "", 1, "", "", "")
	}

	if len(allClasses) == 0 {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"code": 1,
			"msg":  "查询成功",
			"data": []map[string]interface{}{},
		})
		return
	}

	// 获取用户加价倍率
	userAddprice, err := GetUserAddpriceCached(r.Context(), opUid)
	if err != nil || userAddprice <= 0 {
		userAddprice = 1.0
	}
	userAddpriceDec := decimal.NewFromFloat(userAddprice)

	result := make([]map[string]interface{}, 0, len(allClasses))
	for _, c := range allClasses {
		// 计算实际价格：basePrice * addprice
		var actualPrice float64
		if basePriceDec, err := decimal.NewFromString(c.Price); err == nil {
			actualPrice, _ = basePriceDec.Mul(userAddpriceDec).Float64()
			actualPrice = float64(int(actualPrice*100)) / 100 // 保留两位小数
		}

		result = append(result, map[string]interface{}{
			"sort":    c.Sort,
			"cid":     c.Cid,
			"name":    c.Name,
			"price":   actualPrice,
			"content": c.Content,
			"fenlei":  c.Fenlei,
			"remarks": c.Remarks,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  "查询成功",
		"data": result,
	})
}

// apiGetRemarksHandler 获取项目备注接口
// POST /api/v1/getRemarks
// 参数：cid（商品ID）
func apiGetRemarksHandler(w http.ResponseWriter, r *http.Request) {
	_ = mustGetUID(r)

	_ = r.ParseForm()
	cidStr := strings.TrimSpace(r.FormValue("cid"))
	if cidStr == "" {
		sendDockError(w, "cid 不能为空", http.StatusOK)
		return
	}

	cid, err := strconv.ParseInt(cidStr, 10, 64)
	if err != nil {
		sendDockError(w, "cid 格式错误", http.StatusOK)
		return
	}

	// 从缓存获取商品
	class, ok := GetClassByCid(cid)
	if !ok || class == nil {
		sendDockError(w, "商品不存在", http.StatusOK)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code":    1,
		"msg":     "查询成功",
		"remarks": class.Remarks,
	})
}

// apiGetFenleiListHandler 获取分类列表接口
// POST /api/v1/getFenleiList
// 返回所有上架商品中使用的分类（id, name）
func apiGetFenleiListHandler(w http.ResponseWriter, r *http.Request) {
	type fenleiRow struct {
		ID            string `db:"id"`
		Name          string `db:"name"`
		CanModifyPwd  int    `db:"can_modify_pwd"`
		CanViewLog    int    `db:"can_view_log"`
		CanPauseOrder int    `db:"can_pause_order"`
		SetCycle      int    `db:"set_cycle"`
		SetScore      int    `db:"set_score"`
		SetDuration   int    `db:"set_duration"`
	}
	var rows []fenleiRow
	err := db.Select(&rows, `
		SELECT id, name, can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration
		FROM lc_study_category WHERE status = 1 ORDER BY id`)
	if err != nil {
		sendDockError(w, "查询失败", http.StatusOK)
		return
	}

	result := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		result = append(result, map[string]interface{}{
			"id":              row.ID,
			"name":            row.Name,
			"can_modify_pwd":  row.CanModifyPwd,
			"can_view_log":    row.CanViewLog,
			"can_pause_order": row.CanPauseOrder,
			"set_cycle":       row.SetCycle,
			"set_score":       row.SetScore,
			"set_duration":    row.SetDuration,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  "查询成功",
		"data": result,
	})
}

// apiPauseOrderHandler API暂停订单接口
// POST /api/v1/pauseOrder
// 参数：oid（订单ID）
func apiPauseOrderHandler(w http.ResponseWriter, r *http.Request) {
	opUID := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	if oid == "" {
		sendDockError(w, "订单号不能为空", http.StatusOK)
		return
	}

	// 查询订单信息
	var orderInfo struct {
		Yid    string `db:"yid"`
		Hid    string `db:"hid"`
		UID    int64  `db:"uid"`
		User   string `db:"user"`
		KCname string `db:"kcname"`
	}
	err := db.Get(&orderInfo, "SELECT yid, hid, uid, user, kcname FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	// 权限校验：仅订单所属者可暂停
	if orderInfo.UID != opUID {
		sendDockError(w, "权限不足，无法暂停他人的订单", http.StatusOK)
		return
	}

	// 获取货源配置
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), orderInfo.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendDockError(w, "该订单不支持暂停", http.StatusOK)
		return
	}

	// 获取暂停服务模板
	tplPtr, err := GetTemplateCached(orderInfo.Hid, "pause_service")
	if err != nil || tplPtr == nil {
		sendDockError(w, "该订单不支持暂停", http.StatusOK)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": orderInfo.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}

	timeoutDuration := 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendDockError(w, upstreamErrorMessage(err, "操作失败"), http.StatusOK)
		return
	}

	rawVal, ok := result["raw"]
	if !ok || rawVal == nil {
		sendDockError(w, "接口返回数据为空或异常", http.StatusOK)
		return
	}
	respStr, ok := rawVal.(string)
	if !ok {
		sendDockError(w, "接口返回类型异常", http.StatusOK)
		return
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)
	if respMsg == "" {
		respMsg = "暂停失败"
	}

	if !isSuccess {
		sendDockError(w, respMsg, http.StatusOK)
		return
	}

	// 更新订单状态为已暂停
	_, err = db.Exec("UPDATE lc_study_order SET status = '已暂停' WHERE oid = ?", oid)
	if err != nil {
		sendDockError(w, "暂停成功，但更新数据库失败", http.StatusOK)
		return
	}

	insertOrderOpLog(opUID, oid, "用户暂停了该订单")
	// 记录资金日志
	logContent := fmt.Sprintf("用户暂停单：%s %s", orderInfo.User, orderInfo.KCname)
	var userMoneyInfo struct {
		Money *string `db:"money"`
	}
	_ = db.Get(&userMoneyInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", opUID)
	rem := decimal.NewFromFloat(SafeStringToFloat(userMoneyInfo.Money))
	_ = insertLog("API暂停", logContent, decimal.Zero, rem, opUID)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  respMsg,
	})
}

// apiUpdatePasswordHandler API修改密码接口
// POST /api/v1/updatePassword
// 参数：oid, password（Form Data）
func apiUpdatePasswordHandler(w http.ResponseWriter, r *http.Request) {
	opUID := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	password := strings.TrimSpace(r.FormValue("password"))

	if oid == "" {
		sendDockError(w, "订单号不能为空", http.StatusOK)
		return
	}
	if password == "" {
		sendDockError(w, "密码不能为空", http.StatusOK)
		return
	}

	// 查询订单信息
	type OrderPassRow struct {
		Yid  string `db:"yid"`
		Hid  string `db:"hid"`
		UID  int64  `db:"uid"`
		Pass string `db:"pass"`
		User string `db:"user"`
	}
	var order OrderPassRow
	err := db.Get(&order, "SELECT yid, hid, uid, pass, user FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.Yid == "" {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	// 权限校验：仅订单所属者可修改
	if order.UID != opUID {
		sendDockError(w, "权限不足，无法修改他人的订单", http.StatusOK)
		return
	}

	// 新密码不能与原密码相同
	if order.Pass != "" && password == order.Pass {
		sendDockError(w, "新密码不能与原密码相同", http.StatusOK)
		return
	}

	// 获取货源配置
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), order.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendDockError(w, "该订单不支持修改密码", http.StatusOK)
		return
	}

	// 获取修改密码模板
	tplPtr, err := GetTemplateCached(order.Hid, "modify_password")
	if err != nil || tplPtr == nil {
		sendDockError(w, "该订单不支持修改密码", http.StatusOK)
		return
	}
	tpl := *tplPtr

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": order.Yid,
		},
		Input: map[string]interface{}{
			"password": password,
		},
		Ddremark: nil,
	}

	timeoutDuration := 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendDockError(w, upstreamErrorMessage(err, "操作失败"), http.StatusOK)
		return
	}

	rawVal, ok := result["raw"]
	if !ok || rawVal == nil {
		sendDockError(w, "接口返回数据为空或异常", http.StatusOK)
		return
	}
	respStr, ok := rawVal.(string)
	if !ok {
		sendDockError(w, "接口返回类型异常", http.StatusOK)
		return
	}

	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
	isSuccess, respMsg, _ := ParseAPIResponse(respStr, respMapCfg, cb)
	if respMsg == "" {
		respMsg = "操作完成"
	}

	if !isSuccess {
		sendDockError(w, respMsg, http.StatusOK)
		return
	}

	// 更新订单密码
	_, err = db.Exec("UPDATE lc_study_order SET pass = ? WHERE oid = ?", CleanStr(password), oid)
	if err != nil {
		sendDockError(w, "密码修改成功，但更新数据库失败", http.StatusOK)
		return
	}

	insertOrderOpLog(opUID, oid, fmt.Sprintf("用户修改了该订单的密码为%s", password))
	// 记录资金日志
	var orderDetail struct {
		KCname string `db:"kcname"`
	}
	_ = db.Get(&orderDetail, "SELECT kcname FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	logContent := fmt.Sprintf("API修改密码：%s %s，新密码：%s", order.User, orderDetail.KCname, password)
	var userMoneyInfo struct {
		Money *string `db:"money"`
	}
	_ = db.Get(&userMoneyInfo, "SELECT COALESCE(money,0) as money FROM lc_study_user WHERE uid = ? LIMIT 1", opUID)
	rem := decimal.NewFromFloat(SafeStringToFloat(userMoneyInfo.Money))
	_ = insertLog("API改密", logContent, decimal.Zero, rem, opUID)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  respMsg,
	})
}

// apiQueryLogStreamHandler API流式查询日志接口
// POST /api/v1/queryLogStream
// 参数：oid（Form Data）
func apiQueryLogStreamHandler(w http.ResponseWriter, r *http.Request) {
	oid := strings.TrimSpace(r.URL.Query().Get("oid"))
	if oid == "" {
		sendDockError(w, "订单ID不能为空", http.StatusOK)
		return
	}

	// 查询订单信息
	var order struct {
		Yid  string `db:"yid"`
		Hid  string `db:"hid"`
		UID  int64  `db:"uid"`
		User string `db:"user"`
		Pass string `db:"pass"`
	}
	err := db.Get(&order, "SELECT yid, hid, uid, user, pass FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.Yid == "" {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	// 获取货源配置
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), order.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendDockError(w, "货源配置不存在", http.StatusOK)
		return
	}

	// 获取日志查询模板
	tplPtr, err := GetTemplateCached(order.Hid, "query_log")
	if err != nil || tplPtr == nil {
		sendDockError(w, "该订单不支持查询日志", http.StatusOK)
		return
	}
	tpl := *tplPtr
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	_ = proxyTemplateOrderLogSSE(r.Context(), w, huoyuanRow, tpl, respMapCfg, TemplateLogOrderContext{
		Yid:  order.Yid,
		User: order.User,
		Pass: order.Pass,
	})
}

// apiQueryLocalLogStreamHandler 查询本站已保存的订单日志。
// GET /api/v1/queryLocalLogStream?uid=<对接UID>&key=<对接KEY>&oid=<订单号>
// 对接凭证由 apiKeyAuthMiddleware 校验；普通账号只能查看自己的订单，管理员可查看所有订单。
func apiQueryLocalLogStreamHandler(w http.ResponseWriter, r *http.Request) {
	oid := strings.TrimSpace(r.URL.Query().Get("oid"))
	if oid == "" {
		sendDockError(w, "订单ID不能为空", http.StatusOK)
		return
	}

	operatorUID := mustGetUID(r)
	var orderOwner int64
	if err := db.Get(&orderOwner, "SELECT uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid); err != nil {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	userInfo, err := queryUserInfoByUID(operatorUID)
	if err != nil || userInfo == nil {
		sendDockError(w, "用户不存在", http.StatusOK)
		return
	}
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	if !isAdmin && orderOwner != operatorUID {
		sendDockError(w, "权限不足，无法查看他人的订单日志", http.StatusOK)
		return
	}

	// 复用本站订单日志 SSE；不会调用龙龙货源或 query_log 模板。
	streamOrderLogs(w, r, fmt.Sprintf("%d", operatorUID), oid, isAdmin)
}

// apiQueryLogHandler API查询日志接口（非流式）
// POST /api/v1/queryLog
// 参数：oid（JSON Body）
func apiQueryLogHandler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	if oid == "" {
		sendDockError(w, "订单ID不能为空", http.StatusOK)
		return
	}

	opUID := mustGetUID(r)

	// 查询订单信息
	var order struct {
		Yid string `db:"yid"`
		Hid string `db:"hid"`
		UID int64  `db:"uid"`
	}
	err := db.Get(&order, "SELECT yid, hid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.Yid == "" {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	// 权限校验：仅订单所属者
	if order.UID != opUID {
		sendDockError(w, "权限不足", http.StatusOK)
		return
	}

	// 获取货源配置
	huoyuanRow, err := GetHuoyuanByHidCached(r.Context(), order.Hid)
	if err != nil || huoyuanRow == nil || huoyuanRow.URL == "" {
		sendDockError(w, "货源配置不存在", http.StatusOK)
		return
	}

	// 获取日志查询模板
	tplPtr, err := GetTemplateCached(order.Hid, "query_log")
	if err != nil || tplPtr == nil {
		sendDockError(w, "该订单不支持查询日志", http.StatusOK)
		return
	}
	tpl := *tplPtr
	respMapCfg := parseRespMapConfig(tpl.RespMapJSON)

	cb := &ContextBundle{
		Huoyuan: map[string]interface{}{
			"url":  huoyuanRow.URL,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		},
		Order: map[string]interface{}{
			"yid": order.Yid,
		},
		Input:    map[string]interface{}{},
		Ddremark: nil,
	}

	timeoutDuration := 30 * time.Second
	if tpl.TimeoutMs != nil {
		timeoutDuration = time.Duration(*tpl.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeoutDuration)
	defer cancel()

	result, err := ExecTemplate(ctx, &tpl, huoyuanRow.URL, cb)
	if err != nil {
		sendDockError(w, upstreamErrorMessage(err, "操作失败"), http.StatusOK)
		return
	}

	respStr, _ := result["raw"].(string)
	formattedLogs := make([]map[string]interface{}, 0)

	if respMapCfg != nil && respMapCfg.Map != nil {
		if logsPath, ok := respMapCfg.Map["logs"]; ok && logsPath != "" {
			logsResult := gjson.Get(respStr, logsPath)
			if logsResult.IsArray() {
				for _, item := range logsResult.Array() {
					if logObj, ok := item.Value().(map[string]interface{}); ok {
						formattedLogs = append(formattedLogs, formatLogItem(logObj, respMapCfg))
					}
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  preferUpstreamMessage(respStr, "查询成功"),
		"data": formattedLogs,
	})
}

// apiFeedbackHandler API工单反馈接口
// POST /api/v1/feedback
// 参数：oid, content（Form Data），type（可选，默认空查订单ptname）
func apiFeedbackHandler(w http.ResponseWriter, r *http.Request) {
	opUID := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	content := strings.TrimSpace(r.FormValue("content"))
	ticketType := strings.TrimSpace(r.FormValue("type"))

	if oid == "" {
		sendDockError(w, "订单ID不能为空", http.StatusOK)
		return
	}
	if content == "" {
		sendDockError(w, "反馈内容不能为空", http.StatusOK)
		return
	}
	// 反馈内容字数限制 5~300 字
	contentLen := len([]rune(content))
	if contentLen < 5 || contentLen > 300 {
		sendDockError(w, "反馈内容需为 5~300 字", http.StatusOK)
		return
	}

	// 查询订单信息
	var order struct {
		Ptname string `db:"ptname"`
		Hid    string `db:"hid"`
		Yid    string `db:"yid"`
		UID    int64  `db:"uid"`
	}
	err := db.Get(&order, "SELECT IFNULL(ptname, '') AS ptname, IFNULL(hid, '') AS hid, IFNULL(yid, '') AS yid, uid FROM lc_study_order WHERE oid = ? LIMIT 1", oid)
	if err != nil || order.Hid == "" {
		sendDockError(w, "订单不存在", http.StatusOK)
		return
	}

	// 权限校验：仅订单所属者
	if order.UID != opUID {
		sendDockError(w, "权限不足", http.StatusOK)
		return
	}

	// 下单 1 小时内不允许反馈
	var orderRecent int
	_ = db.Get(&orderRecent, "SELECT COUNT(*) FROM lc_study_order WHERE oid = ? AND addtime > DATE_SUB(NOW(), INTERVAL 1 HOUR)", oid)
	if orderRecent > 0 {
		sendDockError(w, "下单未满 1 小时，暂时无法反馈，请稍后再试", http.StatusOK)
		return
	}

	pending, err := hasPendingOrderFeedback(oid)
	if err != nil {
		sendDockError(w, "检查未回复工单失败，请稍后重试", http.StatusOK)
		return
	}
	if pending {
		sendDockError(w, "当前账号存在未回复工单，请等待回复后再提交", http.StatusOK)
		return
	}

	// 确定 title：type 为空时取订单的 ptname，否则直接用 type
	title := ticketType
	if title == "" {
		title = order.Ptname
	}

	// 生成工单ID
	ticketID := GenerateOrderID()

	_, err = db.Exec("INSERT INTO lc_study_tickets (id, uid, order_id, title, content, answer, status, platform, super_order_id, created_at) VALUES (?, ?, ?, ?, ?, '', 0, ?, ?, ?)",
		ticketID, opUID, oid, CleanStr(title), CleanStr(content),
		order.Hid, order.Yid,
		time.Now().Format("2006-01-02 15:04:05"),
	)
	if err != nil {
		sendDockError(w, "提交工单失败", http.StatusOK)
		return
	}

	// 异步调用远程工单API
	go func() {
		gCtx := context.Background()
		tplPtr, _ := GetTemplateCached(order.Hid, "gongdan")
		if tplPtr == nil {
			return
		}
		tpl := *tplPtr

		huoyuanRow, err := GetHuoyuanByHidCached(gCtx, order.Hid)
		if err != nil || huoyuanRow == nil {
			return
		}

		huoyuan := map[string]interface{}{
			"pt":   huoyuanRow.Pt,
			"name": huoyuanRow.Name,
			"user": huoyuanRow.User,
			"pass": huoyuanRow.Pass,
		}

		cb := &ContextBundle{
			Huoyuan: huoyuan,
			Orderform: map[string]interface{}{
				"super_order_id": order.Yid,
				"content":        CleanStr(content),
			},
		}

		baseURL := huoyuanRow.URL
		result, err := ExecTemplate(gCtx, &tpl, baseURL, cb)
		if err != nil {
			return
		}

		respStr, _ := result["raw"].(string)
		respMapCfg := parseRespMapConfig(tpl.RespMapJSON)
		isSuccess, _, extData := ParseAPIResponse(respStr, respMapCfg, cb)
		if !isSuccess {
			return
		}

		supergid := extData["supergid"]
		if supergid != "" {
			db.ExecContext(gCtx, "UPDATE lc_study_tickets SET super_gid = ? WHERE id = ?", supergid, ticketID)
		}
	}()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  "提交成功",
		"gid":  ticketID,
	})
}

// apiGetFeedbackHandler API获取工单详情接口
// POST /api/v1/getFeedback
// 参数：gid（工单ID，Form Data）
func apiGetFeedbackHandler(w http.ResponseWriter, r *http.Request) {
	opUID := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	gid := strings.TrimSpace(r.FormValue("gid"))
	if gid == "" {
		sendDockError(w, "工单ID不能为空", http.StatusOK)
		return
	}

	// 查询工单
	var ticket struct {
		UID     int64  `db:"uid"`
		Content string `db:"content"`
		Answer  string `db:"answer"`
		Status  int    `db:"status"`
	}
	err := db.Get(&ticket, "SELECT uid, content, answer, status FROM lc_study_tickets WHERE id = ? LIMIT 1", gid)
	if err != nil {
		sendDockError(w, "工单不存在", http.StatusOK)
		return
	}

	// 权限校验：仅工单所属者可查看
	if ticket.UID != opUID {
		sendDockError(w, "权限不足", http.StatusOK)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"code": 1,
		"msg":  "查询成功",
		"data": map[string]interface{}{
			"content": ticket.Content,
			"answer":  ticket.Answer,
			"status":  ticket.Status,
		},
	})
}

// POST /api/v1/editOrder
// 参数（Form Data）：oid（必填）、remarks、city、config、password、autoReorder
// 三态语义：字段不传=不修改；传空串=清空。password 非空才修改。autoReorder=true/1 时上游补单。
func apiEditOrderHandler(w http.ResponseWriter, r *http.Request) {
	opUID := mustGetUID(r)

	if err := r.ParseForm(); err != nil {
		sendDockError(w, "表单解析失败", http.StatusOK)
		return
	}

	oid := strings.TrimSpace(r.FormValue("oid"))
	if oid == "" {
		sendDockError(w, "订单号不能为空", http.StatusOK)
		return
	}

	// 三态：只有 Form 中出现该字段才参与修改（不出现=不改，空串=清空）
	req := editOrderReq{Oid: oid}
	if r.Form.Has("remarks") {
		v := r.FormValue("remarks")
		req.Remarks = &v
	}
	if r.Form.Has("city") {
		v := r.FormValue("city")
		req.City = &v
	}
	if r.Form.Has("config") {
		v := r.FormValue("config")
		req.Config = &v
	}
	req.Password = strings.TrimSpace(r.FormValue("password"))
	if ar := strings.TrimSpace(r.FormValue("autoReorder")); ar != "" {
		req.AutoReorder, _ = strconv.ParseBool(ar)
	}

	// 对接方只能修改自己的订单（isAdmin=false）
	msg, err := execEditOrder(r.Context(), req, opUID, false)
	if err != nil {
		sendDockError(w, err.Error(), http.StatusOK)
		return
	}
	sendDockSuccess(w, msg, nil, nil)
}
