package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
// 全局防抖组
// ================================
var killerSfg singleflight.Group

var killerSportsMinUsableBalance = decimal.NewFromInt(100)

// ensureKillerSportsSchema keeps the rate used for each order immutable after
// a user changes level pricing. Existing rows remain nullable for safe rollout.
func ensureKillerSportsSchema(ctx context.Context) error {
	var exists int
	if err := db.GetContext(ctx, &exists, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'lc_study_killer_order' AND COLUMN_NAME = 'addprice'`); err != nil {
		return err
	}
	if exists == 0 {
		if _, err := db.ExecContext(ctx, "ALTER TABLE lc_study_killer_order ADD COLUMN addprice DECIMAL(10,4) NULL COMMENT '下单时费率快照'"); err != nil {
			return fmt.Errorf("add killer order rate snapshot: %w", err)
		}
	}
	if err := db.GetContext(ctx, &exists, `SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'lc_study_killer_order' AND COLUMN_NAME = 'refund_money'`); err != nil {
		return err
	}
	if exists == 0 {
		if _, err := db.ExecContext(ctx, "ALTER TABLE lc_study_killer_order ADD COLUMN refund_money DECIMAL(10,4) NULL COMMENT '本层实际退款金额'"); err != nil {
			return fmt.Errorf("add killer refund amount: %w", err)
		}
	}
	for _, column := range [][2]string{
		{"remote_status", "VARCHAR(100) NOT NULL DEFAULT ''"},
		{"progress_updated_at", "DATETIME NULL"},
		{"progress_checked_at", "DATETIME NULL"},
		{"upstream_order_status", "VARCHAR(32) NOT NULL DEFAULT ''"},
		{"status_content", "VARCHAR(1000) NOT NULL DEFAULT ''"},
		{"status_updated_at", "DATETIME NULL"},
		{"refund_batch", "VARCHAR(64) NOT NULL DEFAULT ''"},
	} {
		if err := db.GetContext(ctx, &exists, "SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='lc_study_killer_order' AND COLUMN_NAME=?", column[0]); err != nil {
			return err
		}
		if exists == 0 {
			if _, err := db.ExecContext(ctx, "ALTER TABLE lc_study_killer_order ADD COLUMN "+column[0]+" "+column[1]); err != nil {
				return fmt.Errorf("add killer state snapshot: %w", err)
			}
		}
	}
	return nil
}

func requireKillerSportsBalance(ctx context.Context, uid int64) error {
	if uid <= 0 {
		return fmt.Errorf("无法获取用户身份")
	}

	if apiRequest, _ := ctx.Value(apiDockRequestContextKey{}).(bool); !apiRequest {
		userInfo, _ := queryUserInfoByUID(uid)
		if hasRole(userInfo["roles"], "role_admin") {
			return nil
		}
	}

	userMoney, err := getUserMoneyDecimal(ctx, uid)
	if err != nil {
		return fmt.Errorf("查询用户余额失败")
	}
	if userMoney.LessThan(killerSportsMinUsableBalance) {
		return fmt.Errorf("用户余额低于100，无法使用杀手运动功能")
	}
	return nil
}

// =============================================================================
// 杀手运动订单结构体
// =============================================================================

// KillerOrderRow 杀手运动订单行结构体（与 lc_study_killer_order 和前端 YdsjOrderItem 对齐）
type KillerOrderRow struct {
	ID                  int64   `json:"id"           db:"id"`
	UID                 int64   `json:"uid"          db:"uid"`
	Yid                 string  `json:"yid"          db:"yid"`
	School              string  `json:"school"       db:"school"`
	User                string  `json:"user"         db:"user"`
	Pass                string  `json:"pass"         db:"pass"`
	Distance            string  `json:"distance"     db:"distance"`
	IsRun               int     `json:"is_run"       db:"is_run"`
	RunType             int     `json:"run_type"     db:"run_type"`
	StartHour           string  `json:"start_hour"   db:"start_hour"`
	StartMin            string  `json:"start_minute" db:"start_minute"`
	EndHour             string  `json:"end_hour"     db:"end_hour"`
	EndMin              string  `json:"end_minute"   db:"end_minute"`
	RunWeekRaw          string  `json:"-"          db:"run_week"`
	RunWeek             []int   `json:"run_week"   db:"-"`
	Status              int     `json:"status"       db:"status"`
	Remarks             string  `json:"remarks"      db:"remarks"`
	Fees                string  `json:"fees"         db:"fees"`
	RealFees            string  `json:"real_fees"    db:"real_fees"`
	RefundMoney         string  `json:"refund_money,omitempty" db:"refund_money"`
	AddTime             string  `json:"addtime"      db:"addtime"`
	Info                string  `json:"info"         db:"info"`
	TmpInfo             string  `json:"tmp_info"     db:"tmp_info"`
	Addprice            *string `json:"-"              db:"addprice"`
	RemoteStatus        string  `json:"remote_status" db:"remote_status"`
	ProgressUpdatedAt   string  `json:"progress_updated_at" db:"progress_updated_at"`
	UpstreamOrderStatus string  `json:"upstream_order_status" db:"upstream_order_status"`
	StatusContent       string  `json:"status_content" db:"status_content"`
	StatusUpdatedAt     string  `json:"status_updated_at" db:"status_updated_at"`
	StatusText          string  `json:"status_text" db:"-"`
}

// SchoolData 学校价格数据结构
type SchoolData struct {
	SchoolName string `json:"school_name"`
	Price1     string `json:"price1"`
	Price2     string `json:"price2"`
	Price3     string `json:"price3"`
	Price4     string `json:"price4"`
}

// SchoolJSONResponse 杀手运动上游学校价格响应结构
type SchoolJSONResponse struct {
	Message string       `json:"-"`
	Data    []SchoolData `json:"data"`
}

var killerRemoteSchoolCache struct {
	sync.RWMutex
	At   time.Time
	Data *SchoolJSONResponse
}

func getKillerSchoolDataRequired(ctx context.Context) (*SchoolJSONResponse, error) {
	killerRemoteSchoolCache.RLock()
	if killerRemoteSchoolCache.Data != nil && time.Since(killerRemoteSchoolCache.At) < 10*time.Minute {
		data := killerRemoteSchoolCache.Data
		killerRemoteSchoolCache.RUnlock()
		return data, nil
	}
	killerRemoteSchoolCache.RUnlock()
	client, err := newKillerAPIClient(ctx)
	if err != nil {
		return nil, err
	}
	rows, message, err := client.schoolsWithMessage(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		data := &SchoolJSONResponse{Message: message, Data: make([]SchoolData, 0, len(rows))}
		for _, row := range rows {
			data.Data = append(data.Data, SchoolData{SchoolName: row.SchoolName, Price1: row.Price1.String(), Price2: row.Price2.String(), Price3: row.Price3.String(), Price4: row.Price4.String()})
		}
		killerRemoteSchoolCache.Lock()
		killerRemoteSchoolCache.Data, killerRemoteSchoolCache.At = data, time.Now()
		killerRemoteSchoolCache.Unlock()
		return data, nil
	}
	return nil, fmt.Errorf("杀手运动学校列表为空")
}

func killerPriceDecimal(raw string) decimal.Decimal {
	value, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return decimal.Zero
	}
	return value
}

// ================================
// 杀手运动配置结构体
// ================================

// KillerSportsConfig 杀手运动配置项
type KillerSportsConfig struct {
	Announcement    string  `json:"announcement"`
	BasePrice       float64 `json:"basePrice"`
	PriceMultiplier float64 `json:"priceMultiplier"`
	HighestLevel    float64 `json:"highestLevel"`
}

// ================================
// 杀手运动查价接口
// ================================

// RSA 公钥
const rsaPublicKey = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQCLmPQf72hhngbU4FvVEdzYUUm2
n1iFOzP6Y17NCJ7UZ7Gty90UdrO4YJ7YmYS+8wLt58AyP9kXV8zw20dexo7eJS/5
pXlUqNIiOM2JCQUvaFSGSReMXvXREEchZvHBhJZ4jfBM3eMfQskhioBR4I9nMb2N
kHSSh8ofK9/91GCtswIDAQAB
-----END PUBLIC KEY-----`

// encryptByRSA 使用 RSA PKCS#1 v1.5 加密字符串
func encryptByRSA(plaintext string) (string, error) {
	block, _ := pem.Decode([]byte(rsaPublicKey))
	if block == nil {
		return "", fmt.Errorf("PEM 解码失败")
	}
	pubKey, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("解析公钥失败: %w", err)
	}
	rsaPubKey, ok := pubKey.(*rsa.PublicKey)
	if !ok {
		return "", fmt.Errorf("公钥类型转换失败")
	}
	ciphertext, err := rsa.EncryptPKCS1v15(rand.Reader, rsaPubKey, []byte(plaintext))
	if err != nil {
		return "", fmt.Errorf("加密失败: %w", err)
	}
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// queryKillerPriceHandler 杀手运动查价接口
// GET /api/killer_sports/query_price?school=xxx
func queryKillerPriceHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if err := requireKillerSportsBalance(r.Context(), uid); err != nil {
		sendError(w, err.Error(), 403)
		return
	}
	schoolName := r.URL.Query().Get("school")
	if schoolName == "" {
		sendError(w, "参数 school 不能为空", 400)
		return
	}

	ctx := r.Context()

	// 使用 singleflight 防抖（Key: school_name）
	resultData, err, shared := killerSfg.Do("killer_price:"+schoolName, func() (interface{}, error) {
		// 1. 生成 token：'yumao-' + 时间戳，然后用 RSA 加密
		tokenPlain := fmt.Sprintf("yumao-%d", time.Now().UnixMilli())
		token, err := encryptByRSA(tokenPlain)
		if err != nil {
			return nil, fmt.Errorf("生成 token 失败: %w", err)
		}

		// 2. 构建表单数据
		formData := url.Values{}
		formData.Set("schoolName", schoolName)
		formData.Set("type", "1")
		formData.Set("token", token)

		// 3. 调用远程查价 API
		apiURL := "http://123.57.244.107:9999/getPrice.php"
		respBytes, err := CallExternalAPIRaw(ctx, "POST", apiURL, nil, strings.NewReader(formData.Encode()))
		if err != nil {
			return nil, fmt.Errorf("请求远程查价接口失败: %w", err)
		}

		respStr := string(respBytes)

		// 4. 解析响应
		code := upstreamJSONCode(respStr, "code")
		if code != 200 {
			msg := upstreamMessageFromRawOptional(respStr)
			return nil, killerDataError(ctx, "killer/response", respStr, fmt.Errorf("%s", upstreamMessageFromRaw(respStr, msg)))
		}

		// 5. 提取价格数据，返回数组格式适配前端
		price := gjson.Get(respStr, "data.0.price").String()
		priceMorning := gjson.Get(respStr, "data.0.priceMorning").String()

		return killerMessageResult{Message: upstreamMessageFromRaw(respStr, "获取成功"), Data: []map[string]interface{}{
			{
				"price":        price,
				"priceMorning": priceMorning,
			},
		}}, nil
	})

	if shared {
		sendError(w, "请求处理中请勿重复点击", 429)
		return
	}

	if err != nil {
		sendUpstreamAwareError(w, "查价失败：", err, 400)
		return
	}

	result := resultData.(killerMessageResult)
	sendSuccess(w, result.Data, result.Message)
}

// ================================
// 杀手运动配置接口
// ================================

// getKillerSportsConfigHandler 获取杀手运动配置（学校价格、公告）
// GET /api/killer_sports/config
func getKillerSportsConfigHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// 获取当前用户ID
	uid := mustGetUID(r)
	if err := requireKillerSportsBalance(ctx, uid); err != nil {
		sendError(w, err.Error(), 403)
		return
	}

	// 1. 获取上游学校价格（内存缓存10分钟）
	schoolResp, schoolErr := getKillerSchoolDataRequired(ctx)
	if schoolErr != nil {
		sendUpstreamError(w, schoolErr, "获取学校失败", 400)
		return
	}

	// 2. 强制使用缓存获取杀手运动系统配置
	configValue, err := GetConfigFromDB("sports_config_killer_sports")
	if err != nil || configValue == "" {
		sendError(w, "未获取到杀手运动价格配置", 400)
		return
	}

	var killerConfig KillerSportsConfig
	if err := json.Unmarshal([]byte(configValue), &killerConfig); err != nil {
		sendError(w, "配置解析失败", 500)
		return
	}

	// 3. 展示单价 = 上游学校价格 × BasePrice
	basePriceDec := decimal.NewFromFloat(killerConfig.BasePrice)
	if !basePriceDec.GreaterThan(decimal.Zero) {
		sendError(w, "杀手运动价格配置无效", 400)
		return
	}

	var resultList []map[string]interface{}
	for _, item := range schoolResp.Data {
		resultList = append(resultList, map[string]interface{}{
			"school_name": item.SchoolName,
			"price1":      killerPriceDecimal(item.Price1).Mul(basePriceDec).StringFixed(2),
			"price2":      killerPriceDecimal(item.Price2).Mul(basePriceDec).StringFixed(2),
			"price3":      killerPriceDecimal(item.Price3).Mul(basePriceDec).StringFixed(2),
			"price4":      killerPriceDecimal(item.Price4).Mul(basePriceDec).StringFixed(2),
		})
	}

	// 4. 返回结果
	sendSuccess(w, map[string]interface{}{
		"announcement": killerConfig.Announcement,
		"ydsj":         resultList,
	}, killerSuccessMessage(schoolResp.Message, "获取成功"))
}

// ================================
// 杀手运动下单 Handler
// ================================

// KillerOrderRequest 杀手运动下单请求
type KillerOrderRequest struct {
	User        string        `json:"user" validate:"required"`
	Pass        string        `json:"pass" validate:"required"`
	School      string        `json:"school" validate:"required"`
	RunType     int           `json:"run_type"`
	Distance    string        `json:"distance" validate:"required"`
	StartHour   string        `json:"start_hour" validate:"required"`
	StartMinute string        `json:"start_minute" validate:"required"`
	EndHour     string        `json:"end_hour" validate:"required"`
	EndMinute   string        `json:"end_minute" validate:"required"`
	RunWeek     []interface{} `json:"run_week" validate:"required"`
	Remarks     string        `json:"remarks"`
}

// getRunTypeLabel 根据 run_type 返回中文标签
func getRunTypeLabel(rt int) string {
	switch rt {
	case 0:
		return "运动世界晨跑"
	case 1:
		return "运动世界课外跑"
	case 2:
		return "小步点课外跑"
	case 3:
		return "小步点晨跑"
	default:
		return "未知类型"
	}
}

// addKillerOrderHandler 杀手运动下单
func addKillerOrderHandler(w http.ResponseWriter, r *http.Request) {
	// 获取操作用户UID
	operatorUID := mustGetUID(r)
	ctx := r.Context()
	if err := requireKillerSportsBalance(ctx, operatorUID); err != nil {
		sendError(w, err.Error(), 403)
		return
	}

	// 解析请求体
	var req KillerOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}

	// 参数校验
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数校验失败，请检查必填项", 400)
		return
	}
	if req.RunType < 0 || req.RunType > 3 {
		sendError(w, "跑步类型无效", 400)
		return
	}

	// 转换 run_week 为字符串
	var runWeekStrArr []string
	for _, v := range req.RunWeek {
		runWeekStrArr = append(runWeekStrArr, fmt.Sprintf("%v", v))
	}
	if len(runWeekStrArr) == 0 {
		sendError(w, "请选择跑步周天", 400)
		return
	}

	runWeekStr := strings.Join(runWeekStrArr, ",")

	// 使用 singleflight 防抖，Key: uid + user + school
	orderKey := fmt.Sprintf("killer_order:%d:%s:%s", operatorUID, req.User, req.School)

	resultData, err, shared := killerSfg.Do(orderKey, func() (interface{}, error) {
		release, lockErr := killerAccountLock(ctx, db.DB, req.User, req.RunType)
		if lockErr != nil {
			return nil, lockErr
		}
		defer release()
		var conflicts int
		if err := db.GetContext(ctx, &conflicts, "SELECT COUNT(*) FROM lc_study_killer_order WHERE user=? AND run_type=? AND (status IN (3,5) OR (status IN (1,2) AND uid<>?))", req.User, req.RunType, operatorUID); err != nil {
			return nil, fmt.Errorf("关联订单查询失败")
		}
		if conflicts > 0 {
			return nil, fmt.Errorf("该账号有待核验、退款中或其他用户的订单，请先核对")
		}
		// ========================
		// 1. 获取用户加价（缓存）
		// ========================
		userAddprice, err := GetUserAddpriceCached(ctx, operatorUID)
		if err != nil || userAddprice <= 0 {
			userAddprice = 1.0
		}

		// ========================
		// 2. 获取杀手运动货源配置（缓存）
		// ========================
		huoyuanRow, err := GetHuoyuanCached(ctx, "杀手")
		if err != nil || huoyuanRow.URL == "" {
			return nil, fmt.Errorf("未找到杀手运动货源配置")
		}
		huoyuanURL := huoyuanRow.URL
		huoyuanUser := SafeStr(huoyuanRow.User)
		huoyuanPass := SafeStr(huoyuanRow.Pass)

		// ========================
		// 3. 获取杀手运动系统配置（数据库）
		// ========================
		configValue, err := GetConfigFromDB("sports_config_killer_sports")
		if err != nil || configValue == "" {
			return nil, fmt.Errorf("未获取到杀手运动系统配置")
		}
		var killerConfig KillerSportsConfig
		if err := json.Unmarshal([]byte(configValue), &killerConfig); err != nil {
			return nil, fmt.Errorf("配置解析失败")
		}
		basePriceDec := decimal.NewFromFloat(killerConfig.BasePrice)

		// ========================
		// 4. 计算价格
		// ========================
		var unitPriceDec decimal.Decimal
		schoolResp, err := getKillerSchoolDataRequired(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range schoolResp.Data {
			if item.SchoolName == req.School {
				prices := [4]string{item.Price2, item.Price1, item.Price3, item.Price4}
				unitPriceDec = killerPriceDecimal(prices[req.RunType]).Mul(basePriceDec)
				break
			}
		}
		if !unitPriceDec.GreaterThan(decimal.Zero) {
			return nil, fmt.Errorf("该学校暂未配置此跑步类型价格")
		}

		// 计算总价 = 单价 * 公里数
		// 公里数必须为正数：负值会算出负总价，ensureUserBalanceBeforeUpstream 对
		// amount<=0 直接放行，最终 money = money - 负数 等于给用户加钱。
		distanceDec, distErr := decimal.NewFromString(req.Distance)
		if distErr != nil || distanceDec.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("公里数无效")
		}
		totalPriceDec := unitPriceDec.Mul(distanceDec)
		totalPriceStr := FormatPrice(totalPriceDec, ctx)

		if err := ensureUserBalanceBeforeUpstream(ctx, operatorUID, totalPriceDec); err != nil {
			return nil, err
		}

		// ========================
		// 5. 调用远程 API 预下单（发送 POST 表单数据，字段嵌套在 form 里面）
		// ========================
		postData := url.Values{}
		postData.Set("form[user]", req.User)
		postData.Set("form[pass]", req.Pass)
		postData.Set("form[school]", req.School)
		postData.Set("form[run_type]", fmt.Sprintf("%d", req.RunType))
		postData.Set("form[distance]", req.Distance)
		postData.Set("form[start_hour]", req.StartHour)
		postData.Set("form[start_minute]", req.StartMinute)
		postData.Set("form[end_hour]", req.EndHour)
		postData.Set("form[end_minute]", req.EndMinute)
		for _, day := range runWeekStrArr {
			postData.Add("form[run_week][]", day)
		}
		postData.Set("form[remarks]", req.Remarks)

		postData.Set("login_uid", huoyuanUser)
		postData.Set("login_key", huoyuanPass)
		respBytes, err := CallExternalAPIRaw(ctx, "POST", killerAPIURL(huoyuanURL, "add"), nil, strings.NewReader(postData.Encode()))
		if err != nil {
			var upstreamErr *upstreamAPIError
			if errors.As(err, &upstreamErr) && gjson.Valid(upstreamErr.Raw) {
				result := gjson.Parse(upstreamErr.Raw)
				code, validCode := killerJSONCode(result.Get("code"))
				if validCode && code != 1 && code != 200 {
					return nil, &killerRequestError{Message: killerResultMessage(result), Uncertain: result.Get("uncertain").Bool(), Raw: result.Raw}
				}
			}
			raw := ""
			if upstreamErr != nil {
				raw = upstreamErr.Raw
			}
			return nil, &killerRequestError{Message: "下单结果未确认，请联系管理员核对，勿重复下单", Uncertain: true, Raw: raw, Diagnostic: err.Error(), PublicMessage: upstreamErrorMessage(err, "操作失败")}
		}
		respStr := string(respBytes)
		if !killerUpstreamSucceeded(respStr) {
			result := gjson.Parse(respStr)
			_, validCode := killerJSONCode(result.Get("code"))
			return nil, &killerRequestError{Message: killerResultMessage(result), Uncertain: !validCode || result.Get("uncertain").Bool(), Raw: respStr, PublicMessage: upstreamInvalidMessage}
		}
		upstreamYid := strings.TrimSpace(gjson.Get(respStr, "data.id").String())
		if upstreamYid == "" {
			upstreamYid = strings.TrimSpace(gjson.Get(respStr, "data.yid").String())
		}
		if upstreamYid == "" {
			upstreamYid = strings.TrimSpace(gjson.Get(respStr, "data.order_id").String())
		}
		if upstreamYid != "" && !strings.HasPrefix(upstreamYid, "S2:") {
			upstreamYid = "S2:" + upstreamYid
		}

		// ========================
		// 6. 强一致性事务：扣余额 + 写入订单
		// ========================
		var newMoney decimal.Decimal
		var orderID int64
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			// 6.1 安全扣减余额（带条件判断）
			result, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?",
				totalPriceStr, operatorUID, totalPriceStr)
			if err != nil {
				return fmt.Errorf("扣除余额失败")
			}
			rowsAffected, _ := result.RowsAffected()
			if rowsAffected == 0 {
				return fmt.Errorf("余额不足")
			}

			// 6.2 查询扣款后余额
			var userMoneyRow UserMoneyRow
			if err := tx.Get(&userMoneyRow, "SELECT money FROM lc_study_user WHERE uid = ?", operatorUID); err != nil {
				newMoney = decimal.Zero
			} else {
				newMoney = userMoneyRow.Money
			}

			// 6.3 写入订单表
			now := time.Now().Format("2006-01-02 15:04:05")
			insertResult, err := tx.ExecContext(ctx, `INSERT INTO lc_study_killer_order
				(uid, yid, school, user, pass, distance, run_type, start_hour, start_minute, end_hour, end_minute, run_week, remarks, fees, addtime, addprice)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				operatorUID, upstreamYid, req.School, req.User, req.Pass, req.Distance, req.RunType,
				req.StartHour, req.StartMinute, req.EndHour, req.EndMinute,
				runWeekStr, req.Remarks, totalPriceStr, now, userAddprice)
			if err != nil {
				return fmt.Errorf("订单保存失败")
			}
			orderID, err = insertResult.LastInsertId()
			if err != nil || orderID <= 0 {
				return fmt.Errorf("订单保存失败")
			}

			return nil
		})

		if err != nil {
			return nil, &killerRequestError{Message: "上游已接收订单，本地保存未确认，请联系管理员核对，勿重复下单", Uncertain: true, Diagnostic: err.Error()}
		}

		// ========================
		// 7. 记录资金日志
		// ========================
		runTypeLabel := getRunTypeLabel(req.RunType)
		insertRequestLog(ctx, "杀手运动下单",
			fmt.Sprintf("杀手运动下单成功。账号：%s，学校：%s，跑步类型：%s，距离：%s，预扣金额：-%s元",
				req.User, req.School, runTypeLabel, req.Distance, totalPriceStr),
			totalPriceDec.Neg(), newMoney, operatorUID)

		return killerMessageResult{Message: killerMessageFromRaw(respStr, "下单成功"), Data: map[string]interface{}{
			"id":   orderID,
			"fees": totalPriceStr,
		}}, nil
	})

	if shared {
		writeJSON(w, 429, map[string]interface{}{"success": false, "code": 429, "message": "请求处理中，请勿重复下单", "uncertain": true})
		return
	}

	if err != nil {
		var requestErr *killerRequestError
		if errors.As(err, &requestErr) && requestErr.Uncertain {
			logUpstreamError(ctx, "upstream", err, requestErr.Raw)
			writeJSON(w, 400, map[string]interface{}{"success": false, "code": 400, "message": upstreamErrorMessage(requestErr, "操作失败"), "uncertain": true})
			return
		}
		sendUpstreamAwareError(w, "操作失败：", err, 400)
		return
	}

	result := resultData.(killerMessageResult)
	sendSuccess(w, result.Data, result.Message)
}

// ================================
// 杀手运动订单查询
// ================================

// getKillerOrderListHandler 获取杀手运动订单列表
// GET /api/killer_sports/order/list
func getKillerOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	userInfo, _ := queryUserInfoByUID(uid)
	roles := userInfo["roles"]
	isAdmin := hasRole(roles, "role_admin")
	if !isAdmin {
		if err := requireKillerSportsBalance(r.Context(), uid); err != nil {
			sendError(w, err.Error(), 403)
			return
		}
	}

	_, pageSize, offset := getPageParams(r)
	q := r.URL.Query()

	// 前端 type: 1=订单ID, 2=账号, 3=密码, 4=UID
	// 前端 keywords: 搜索关键词
	searchType := q.Get("type")
	keywords := q.Get("keywords")
	status := q.Get("status")

	args := []interface{}{}
	whereSQL := "WHERE 1=1"

	if uid > 0 && !isAdmin {
		whereSQL += " AND uid = ?"
		args = append(args, uid)
	}
	if searchType != "" && keywords != "" {
		switch searchType {
		case "1":
			whereSQL += " AND id = ?"
			args = append(args, keywords)
		case "2":
			whereSQL += " AND user LIKE ?"
			args = append(args, "%"+keywords+"%")
		case "3":
			whereSQL += " AND pass LIKE ?"
			args = append(args, "%"+keywords+"%")
		case "4":
			whereSQL += " AND uid = ?"
			args = append(args, keywords)
		}
	}
	if status != "" {
		whereSQL += " AND status = ?"
		args = append(args, status)
	}

	// 查询列表（字段与 lc_study_killer_order 完全对应）
	list := make([]KillerOrderRow, 0)
	args = append(args, pageSize, offset)
	err := db.Select(&list, "SELECT "+killerPHPColumns+" FROM lc_study_killer_order "+whereSQL+" ORDER BY id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		sendError(w, "查询出错", 500)
		return
	}
	if !isAdmin {
		for i := range list {
			list[i].Pass = ""
		}
	}
	for i := range list {
		list[i].RunWeek = parseKillerRunWeek(list[i].RunWeekRaw)
		view := killerLocalView(list[i])
		list[i].StatusText, list[i].StatusContent, list[i].IsRun = view.StatusText, view.StatusContent, view.IsRun
	}

	var total int
	countArgs := args[:len(args)-2]
	_ = db.Get(&total, "SELECT COUNT(*) FROM lc_study_killer_order "+whereSQL, countArgs...)

	sendSuccess(w, map[string]interface{}{
		"records": list,
		"total":   total,
	}, "获取成功")
}

// getKillerOrderDetailHandler returns the local order plus a bounded upstream snapshot.
// The upstream response is treated as untrusted text and is only exposed as detail fields.
func getKillerOrderDetailHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		sendError(w, "订单ID无效", 400)
		return
	}
	order, err := killerReadOrder(r, id)
	if err != nil {
		sendError(w, "订单不存在或无权查看", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client, _ := newKillerAPIClient(ctx)
	view := killerLoadDetail(ctx, order, client)
	sendSuccess(w, view, killerDetailMessage(view))
}

func parseKillerRunWeek(raw string) []int {
	var values []int
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '[' || r == ']' || r == ' ' }) {
		if n, err := strconv.Atoi(strings.Trim(part, "\"")); err == nil && n >= 1 && n <= 7 {
			values = append(values, n)
		}
	}
	return values
}

// ================================
// 杀手运动手动同步 Handler
// ================================

// killerSyncOrderHandler 杀手运动手动同步订单
// POST /api/killer_sports/order/sync
func killerSyncOrderHandler(w http.ResponseWriter, r *http.Request) {
	if err := requireKillerSportsBalance(r.Context(), mustGetUID(r)); err != nil {
		sendError(w, err.Error(), 403)
		return
	}
	var req struct {
		OrderID int64 `json:"order_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID <= 0 {
		sendError(w, "订单ID无效", 400)
		return
	}
	order, err := killerReadOrder(r, req.OrderID)
	if err != nil {
		sendError(w, "订单不存在或无权操作", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client, err := newKillerAPIClient(ctx)
	if err != nil {
		sendError(w, "上游暂不可用，请稍后重试", 400)
		return
	}
	if order.Status == 2 {
		release, err := killerAccountLock(ctx, db.DB, order.User, order.RunType)
		if err != nil {
			sendError(w, err.Error(), 400)
			return
		}
		defer release()
		var current int
		if err := db.GetContext(ctx, &current, "SELECT status FROM lc_study_killer_order WHERE id=? AND uid=?", order.ID, order.UID); err != nil || current != 2 {
			sendError(w, "订单状态已变化，请刷新后重试", 400)
			return
		}
		if _, err := client.Call(ctx, "sync_order", url.Values{"id": {strings.TrimPrefix(order.Yid, "S2:")}}); err != nil {
			sendUpstreamAwareError(w, "同步失败：", err, 400)
			return
		}
	}
	view := killerLoadDetail(ctx, order, client)
	message := killerDetailMessage(view)
	if order.Status == 2 && !view.ProgressFresh {
		message = "同步请求已提交，实时进度尚未确认；当前显示缓存记录"
	}
	sendSuccess(w, view, message)
}

// KillerOrderEditRequest 杀手运动订单编辑请求
type KillerOrderEditRequest struct {
	ID      int64         `json:"id" validate:"required"`
	Pass    string        `json:"pass"`
	RunWeek []interface{} `json:"run_week"`
	IsRun   *int          `json:"is_run"`
}

// editKillerOrderHandler 杀手运动订单编辑（透传给上游）
// POST /api/killer_sports/order/edit
func editKillerOrderHandler(w http.ResponseWriter, r *http.Request) {
	operatorUID := mustGetUID(r)
	ctx := r.Context()
	operatorInfo, _ := queryUserInfoByUID(operatorUID)
	isAdmin := hasRole(operatorInfo["roles"], "role_admin")
	if err := requireKillerSportsBalance(ctx, operatorUID); err != nil {
		sendError(w, err.Error(), 403)
		return
	}

	var req KillerOrderEditRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "JSON 解析失败", 400)
		return
	}
	if err := validate.Struct(req); err != nil {
		sendError(w, "参数校验失败，请检查输入内容", 400)
		return
	}
	if req.ID <= 0 {
		sendError(w, "订单ID无效", 400)
		return
	}
	// 至少要修改一个字段
	hasPass := req.Pass != ""
	hasWeek := len(req.RunWeek) > 0
	hasRun := req.IsRun != nil
	if !hasPass && !hasWeek && !hasRun {
		sendError(w, "请至少修改一个字段", 400)
		return
	}
	if !hasWeek {
		sendError(w, "请选择跑步周天", 400)
		return
	}

	resultData, err, shared := killerSfg.Do(fmt.Sprintf("killer_edit:%d", req.ID), func() (interface{}, error) {
		// 1. 查询本地订单，校验归属权并获取 yid
		var orderRow struct {
			ID      int64  `db:"id"`
			UID     int64  `db:"uid"`
			User    string `db:"user"`
			Pass    string `db:"pass"`
			Yid     string `db:"yid"`
			Status  int    `db:"status"`
			IsRun   int    `db:"is_run"`
			RunType int    `db:"run_type"`
		}
		err := db.GetContext(ctx, &orderRow,
			"SELECT id, uid, user, pass, yid, status, is_run, run_type FROM lc_study_killer_order WHERE id = ?", req.ID)
		if err != nil {
			return nil, fmt.Errorf("订单不存在")
		}
		// 归属权校验
		if !isAdmin && orderRow.UID != operatorUID {
			return nil, fmt.Errorf("无权操作此订单")
		}
		if orderRow.Status != 2 {
			return nil, fmt.Errorf("当前订单状态不支持修改")
		}
		release, lockErr := killerAccountLock(ctx, db.DB, orderRow.User, orderRow.RunType)
		if lockErr != nil {
			return nil, lockErr
		}
		defer release()
		var conflicts int
		if err := db.GetContext(ctx, &conflicts, "SELECT COUNT(*) FROM lc_study_killer_order WHERE user=? AND run_type=? AND status IN (3,5)", orderRow.User, orderRow.RunType); err != nil {
			return nil, fmt.Errorf("关联订单查询失败")
		}
		if conflicts > 0 {
			return nil, fmt.Errorf("该账号有待核验或退款中的订单，暂不支持修改")
		}
		if err := db.GetContext(ctx, &orderRow, "SELECT id, uid, user, pass, yid, status, is_run, run_type FROM lc_study_killer_order WHERE id = ?", req.ID); err != nil || orderRow.Status != 2 {
			return nil, fmt.Errorf("订单状态已变化，请刷新后重试")
		}

		// 2. 获取杀手运动货源配置
		huoyuanRow, err := GetHuoyuanCached(ctx, "杀手")
		if err != nil || huoyuanRow.URL == "" {
			return nil, fmt.Errorf("未找到杀手运动货源配置")
		}
		huoyuanURL := huoyuanRow.URL
		huoyuanUser := SafeStr(huoyuanRow.User)
		huoyuanPass := SafeStr(huoyuanRow.Pass)

		// 3. 透传给上游修改接口
		postData := url.Values{}
		postData.Set("login_uid", huoyuanUser)
		postData.Set("login_key", huoyuanPass)
		postData.Set("form[id]", strings.TrimPrefix(orderRow.Yid, "S2:"))
		postData.Set("form[user]", orderRow.User)
		postData.Set("form[run_type]", strconv.Itoa(orderRow.RunType))
		if hasPass {
			postData.Set("form[pass]", req.Pass)
		} else {
			postData.Set("form[pass]", orderRow.Pass)
		}
		// is_run 是可选字段，仅在用户显式传入时才透传给上游，避免 nil 解引用 panic
		if hasRun {
			postData.Set("form[is_run]", fmt.Sprintf("%d", *req.IsRun))
		} else {
			// 未传则维持订单当前值，避免上游把 is_run 误置为 0
			postData.Set("form[is_run]", fmt.Sprintf("%d", orderRow.IsRun))
		}
		for _, v := range req.RunWeek {
			postData.Add("form[run_week][]", fmt.Sprintf("%v", v))
		}

		apiURL := killerAPIURL(huoyuanURL, "edit")
		respBytes, err := CallExternalAPIRaw(ctx, "POST", apiURL, nil, strings.NewReader(postData.Encode()))
		if err != nil {
			return nil, err
		}
		respStr := string(respBytes)
		if !killerUpstreamSucceeded(respStr) {
			return nil, killerDataError(ctx, "killer/response", respStr, fmt.Errorf("%s", killerResultMessage(gjson.Parse(respStr))))
		}

		// 4. 上游修改成功后，更新本地 run_week / is_run / pass
		var updateFields []string
		var updateArgs []interface{}
		if hasWeek {
			var weekStrArr []string
			for _, v := range req.RunWeek {
				weekStrArr = append(weekStrArr, fmt.Sprintf("%v", v))
			}
			updateFields = append(updateFields, "run_week = ?")
			updateArgs = append(updateArgs, strings.Join(weekStrArr, ","))
		}
		if hasRun {
			updateFields = append(updateFields, "is_run = ?")
			updateArgs = append(updateArgs, *req.IsRun)
			updateFields = append(updateFields, "remote_status = ''", "progress_updated_at = NULL")
		}
		if hasPass {
			updateFields = append(updateFields, "pass = ?")
			updateArgs = append(updateArgs, req.Pass)
		}
		if len(updateFields) > 0 {
			updateArgs = append(updateArgs, req.ID)
			updateSQL := fmt.Sprintf("UPDATE lc_study_killer_order SET %s WHERE id = ?", strings.Join(updateFields, ", "))
			if _, err := db.ExecContext(ctx, updateSQL, updateArgs...); err != nil {
				return nil, fmt.Errorf("本地订单更新失败")
			}
		}

		return killerMessageResult{Message: killerMessageFromRaw(respStr, "修改成功"), Data: map[string]interface{}{"updated": true}}, nil
	})

	if shared {
		sendError(w, "请求处理中请勿重复点击", 429)
		return
	}
	if err != nil {
		sendUpstreamAwareError(w, "操作失败：", err, 400)
		return
	}

	result := resultData.(killerMessageResult)
	sendSuccess(w, result.Data, result.Message)
}

// ================================
// 杀手运动 YDSJ 订单退款
// ================================

// refundYdsjOrderHandler 杀手运动 YDSJ 订单退款
// POST /api/killer_sports/order/refund
func refundYdsjOrderHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	if err := requireKillerSportsBalance(r.Context(), uid); err != nil {
		sendError(w, err.Error(), 403)
		return
	}
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
		sendError(w, "订单ID无效", 400)
		return
	}
	order, err := findKillerPHPOrder(r.Context(), uid, req.ID)
	if err != nil {
		sendError(w, "订单不存在或无权操作", 403)
		return
	}
	client, err := newKillerAPIClient(r.Context())
	if err != nil {
		sendError(w, "上游暂不可用，请稍后重试", 400)
		return
	}
	result, err := killerRequestGroupRefund(r.Context(), db.DB, order, uid, client)
	if err != nil {
		sendUpstreamAwareError(w, "退款申请失败：", err, 400)
		return
	}
	sendSuccess(w, result.Data, result.Message)
}
