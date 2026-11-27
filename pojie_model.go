package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
)

var pjPlatformNames = map[string]string{"sportworld": "运动世界", "xiaobu": "小步点", "sd": "闪动校园", "youma": "宥马", "joyrunworld": "悦跑世界", "yzyun": "云运动", "hqt": "红蜻蜓"}

type pjForm struct {
	Platform   string          `json:"platform" validate:"required,max=40"`
	User       string          `json:"user" validate:"required,max=80"`
	Pass       string          `json:"pass,omitempty" validate:"required,max=200"`
	School     string          `json:"school" validate:"max=128"`
	SchoolID   string          `json:"school_id" validate:"max=64"`
	SchoolNo   string          `json:"schoolno" validate:"max=32"`
	CampusID   string          `json:"campus_id" validate:"max=64"`
	Fence      string          `json:"fence" validate:"max=128"`
	Distance   decimal.Decimal `json:"distance"`
	RunTimes   int             `json:"run_times" validate:"min=1,max=200"`
	StartDate  string          `json:"start_date" validate:"required,datetime=2006-01-02"`
	StartTime  string          `json:"start_time" validate:"required,max=5"`
	EndTime    string          `json:"end_time" validate:"required,max=5"`
	RunDays    []int           `json:"run_days" validate:"required,min=1,max=7,unique,dive,min=1,max=7"`
	Rule       string          `json:"rule" validate:"max=32"`
	Pace       string          `json:"pace" validate:"max=32"`
	RAID       string          `json:"ra_id" validate:"max=64"`
	PlanCode   string          `json:"plan_code" validate:"max=128"`
	FenceCode  string          `json:"fence_code" validate:"max=128"`
	OriginLat  string          `json:"origin_lat" validate:"max=32"`
	OriginLng  string          `json:"origin_lng" validate:"max=32"`
	RunType    string          `json:"run_type" validate:"max=32"`
	UseFace    bool            `json:"use_face"`
	RunsPerDay int             `json:"runs_per_day" validate:"min=0,max=1"`
}
type pjOrderRow struct {
	ID            int64           `db:"id"`
	UID           int64           `db:"uid"`
	YID           string          `db:"yid"`
	SourceID      string          `db:"source_id"`
	StationRef    string          `db:"station_ref"`
	RequestID     string          `db:"request_id"`
	PayloadHash   string          `db:"payload_hash"`
	Payload       string          `db:"payload"`
	Receipt       string          `db:"receipt"`
	Platform      string          `db:"platform"`
	ProjectName   string          `db:"project_name"`
	User          string          `db:"user"`
	School        string          `db:"school"`
	RunTimes      int             `db:"run_times"`
	DoneTimes     int             `db:"done_times"`
	Amount        decimal.Decimal `db:"amount"`
	UnitPrice     decimal.Decimal `db:"unit_price"`
	SourceCost    decimal.Decimal `db:"source_cost"`
	SourceAmount  decimal.Decimal `db:"source_amount"`
	RefundAmount  decimal.Decimal `db:"refund_amount"`
	RefundState   string          `db:"refund_state"`
	RefundReceipt string          `db:"refund_receipt"`
	State         string          `db:"state"`
	Status        string          `db:"status"`
	Info          string          `db:"info"`
	CreatedAt     string          `db:"created_at"`
	UpdatedAt     string          `db:"updated_at"`
}
type pjOrderView struct {
	pjForm
	ID           int64  `json:"id"`
	UID          int64  `json:"uid"`
	ProjectName  string `json:"project_name"`
	DoneTimes    int    `json:"done_times"`
	Amount       string `json:"amount"`
	UnitPrice    string `json:"unit_price"`
	RefundAmount string `json:"refund_amount"`
	RefundState  string `json:"refund_state"`
	State        string `json:"state"`
	Status       string `json:"status"`
	Info         string `json:"info"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	NeedsFace    bool   `json:"needs_face"`
}
type pjIDRequest struct {
	ID int64 `json:"id" validate:"gt=0"`
}
type pjReceipt struct {
	ID      int64  `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
}
type pjQuote struct {
	Amount     string `json:"amount"`
	UnitPrice  string `json:"unit_price"`
	QuoteToken string `json:"quote_token"`
}
type pjAddRequest struct {
	pjForm
	RequestID  string `json:"request_id" validate:"required,uuid"`
	QuoteToken string `json:"quote_token" validate:"required,max=200"`
}

func pjNeedsFace(platform string) bool { return platform == "sd" || platform == "yzyun" }
func pjValidateForm(f pjForm) error {
	if err := validate.Struct(f); err != nil {
		return fmt.Errorf("请检查账号、密码、次数、日期和跑步周期")
	}
	if _, ok := pjPlatformNames[f.Platform]; !ok {
		return fmt.Errorf("请选择有效运动项目")
	}
	if strings.TrimSpace(f.User) == "" || strings.TrimSpace(f.Pass) == "" {
		return fmt.Errorf("账号和密码不能为空")
	}
	if f.User != strings.TrimSpace(f.User) {
		return fmt.Errorf("账号首尾不能包含空格")
	}
	if f.Distance.LessThan(decimal.RequireFromString("0.1")) || f.Distance.GreaterThan(decimal.NewFromInt(50)) || !f.Distance.Equal(f.Distance.Round(2)) {
		return fmt.Errorf("距离须为0.1至50公里，最多两位小数")
	}
	start, e1 := time.Parse("15:04", f.StartTime)
	end, e2 := time.Parse("15:04", f.EndTime)
	if e1 != nil || e2 != nil || !end.After(start) {
		return fmt.Errorf("结束时间须晚于开始时间")
	}
	if f.Platform == "yzyun" && f.SchoolID == "" {
		return fmt.Errorf("请先选择学校并查询账号")
	}
	if f.Platform == "joyrunworld" && strings.TrimSpace(f.PlanCode) == "" {
		return fmt.Errorf("悦跑世界请选择跑步计划")
	}
	if f.Platform == "hqt" {
		n := firstNonEmpty(f.SchoolNo, f.CampusID, f.School)
		if n == "" || len(n) > 32 || strings.Trim(n, "0123456789") != "" {
			return fmt.Errorf("红蜻蜓请填写数字学校代码")
		}
	}
	for _, v := range []struct {
		value string
		limit int64
	}{{f.OriginLat, 90}, {f.OriginLng, 180}} {
		if v.value != "" {
			n, e := decimal.NewFromString(v.value)
			if e != nil || n.Abs().GreaterThan(decimal.NewFromInt(v.limit)) {
				return fmt.Errorf("起点经纬度无效")
			}
		}
	}
	return nil
}
func pjPayload(f pjForm, stationRef string) map[string]any {
	data := map[string]any{"platform": f.Platform, "user": strings.TrimSpace(f.User), "pass": f.Pass, "school": f.School, "distance": f.Distance.String(), "run_times": f.RunTimes, "start_date": f.StartDate, "start_time": f.StartTime, "end_time": f.EndTime, "run_days": xtDays(f.RunDays), "rule": f.Rule, "fence": f.Fence, "pace": f.Pace, "station_ref": stationRef, "runs_per_day": 1}
	for k, v := range map[string]string{"campus_id": f.CampusID, "schoolno": f.SchoolNo, "school_id": f.SchoolID, "ra_id": f.RAID, "plan_code": f.PlanCode, "fence_code": f.FenceCode, "origin_lat": f.OriginLat, "origin_lng": f.OriginLng, "run_type": f.RunType} {
		if v != "" {
			data[k] = v
		}
	}
	if f.UseFace {
		data["use_face"] = 1
	} else {
		data["use_face"] = 0
	}
	if f.Platform == "hqt" {
		data["studentno"] = f.User
		data["schoolno"] = firstNonEmpty(f.SchoolNo, f.CampusID, f.School)
		if f.Pace != "" {
			data["speed"] = f.Pace
		}
	}
	if f.Platform == "youma" && f.RunType == "" {
		if t := map[string]string{"晨跑": "1", "长跑": "5", "重修": "3", "自由跑": "2"}[f.Rule]; t != "" {
			data["run_type"] = t
		}
	}
	if f.Platform == "joyrunworld" && f.School == "" {
		data["school"] = "悦跑世界"
	}
	if f.Platform == "yzyun" {
		data["password"] = f.Pass
	}
	return data
}
func pjDecodeForm(row pjOrderRow) (pjForm, error) {
	var f pjForm
	raw, e := huoyuanDecrypt(row.Payload)
	if e != nil {
		return f, fmt.Errorf("订单资料读取失败")
	}
	if e = json.Unmarshal([]byte(raw), &f); e != nil {
		return f, fmt.Errorf("订单资料读取失败")
	}
	return f, nil
}
func pjView(row pjOrderRow) (pjOrderView, error) {
	f, e := pjDecodeForm(row)
	if e != nil {
		return pjOrderView{}, e
	}
	f.Pass = ""
	return pjOrderView{pjForm: f, ID: row.ID, UID: row.UID, ProjectName: row.ProjectName, DoneTimes: row.DoneTimes, Amount: row.Amount.String(), UnitPrice: row.UnitPrice.String(), RefundAmount: row.RefundAmount.String(), RefundState: row.RefundState, State: row.State, Status: row.Status, Info: row.Info, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, NeedsFace: pjNeedsFace(row.Platform)}, nil
}
func pjCalculateFee(unit decimal.Decimal, count int, scale int32) (decimal.Decimal, error) {
	if !unit.IsPositive() || count < 1 || count > 200 {
		return decimal.Zero, fmt.Errorf("价格或次数无效")
	}
	amount := unit.Mul(decimal.NewFromInt(int64(count))).Round(scale)
	if !amount.IsPositive() || amount.GreaterThan(decimal.RequireFromString("99999999.99")) {
		return decimal.Zero, fmt.Errorf("订单金额超出范围")
	}
	return amount, nil
}
func pjQuoteSignature(source string, uid int64, f pjForm, amount, expires string) string {
	body, _ := json.Marshal([]any{source, uid, f, amount, expires})
	m := hmac.New(sha256.New, huoyuanAesKey)
	_, _ = m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}
func pjMakeQuote(source string, uid int64, f pjForm, amount string) string {
	expires := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
	return expires + "." + pjQuoteSignature(source, uid, f, amount, expires)
}
func pjCheckQuote(source string, uid int64, f pjForm, amount, token string) error {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return fmt.Errorf("请重新确认费用")
	}
	expires, e := strconv.ParseInt(parts[0], 10, 64)
	if e != nil || expires < time.Now().Unix() || !hmac.Equal([]byte(parts[1]), []byte(pjQuoteSignature(source, uid, f, amount, parts[0]))) {
		return fmt.Errorf("报价已变化或过期，请重新确认费用")
	}
	return nil
}
