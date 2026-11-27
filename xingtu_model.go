package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type xtForm struct {
	ProjectID     string          `json:"project_id" validate:"required,numeric,max=10"`
	Account       string          `json:"account" validate:"required,max=100"`
	Password      string          `json:"password" validate:"required,max=100"`
	School        string          `json:"school" validate:"max=100"`
	IdentityInfo  string          `json:"identity_info" validate:"max=18"`
	DeviceInfo    string          `json:"device_info" validate:"max=255"`
	PlanName      string          `json:"plan_name" validate:"max=100"`
	Distance      decimal.Decimal `json:"distance"`
	Count         int             `json:"count" validate:"min=1,max=100000"`
	Pace          decimal.Decimal `json:"pace"`
	StartDate     string          `json:"start_date" validate:"required,datetime=2006-01-02"`
	RunDays       []int           `json:"run_days" validate:"required,min=1,max=7,unique,dive,min=1,max=7"`
	RunTimeSlot   string          `json:"run_time_slot" validate:"max=11"`
	TemplateID    string          `json:"template_id" validate:"max=255"`
	TemplateName  string          `json:"template_name,omitempty" validate:"max=255"`
	Calories      decimal.Decimal `json:"calories"`
	Cadence       int             `json:"cadence" validate:"min=0,max=9999"`
	HeartRate     int             `json:"heart_rate" validate:"min=0,max=9999"`
	ElevationGain decimal.Decimal `json:"elevation_gain"`
}

type xtProject struct {
	ID                      string  `json:"id"`
	Name                    string  `json:"name"`
	Price                   string  `json:"price"`
	BillingMethod           int     `json:"billing_method"`
	VerificationMethod      int     `json:"verification_method"`
	IsSchool                int     `json:"is_school"`
	IsIdentity              int     `json:"is_identity"`
	IsDevice                int     `json:"is_device"`
	IsRunning               int     `json:"is_running"`
	IsActivation            int     `json:"is_activation"`
	ActivationFee           *string `json:"activation_fee"`
	ActivationFeeConfigured bool    `json:"activation_fee_configured"`
	PlanName                int     `json:"plan_name"`
	APIURL                  string  `json:"api_url"`
	Announcement            string  `json:"announcement"`
}

type xtOrderRow struct {
	ID            int64           `db:"id"`
	UID           int64           `db:"uid"`
	YID           string          `db:"yid"`
	SourceID      string          `db:"source_id"`
	RequestID     string          `db:"request_id"`
	PayloadHash   string          `db:"payload_hash"`
	Payload       string          `db:"payload"`
	Receipt       string          `db:"receipt"`
	ProjectID     string          `db:"project_id"`
	ProjectName   string          `db:"project_name"`
	Account       string          `db:"account"`
	School        string          `db:"school"`
	BillingMethod int             `db:"billing_method"`
	Amount        decimal.Decimal `db:"amount"`
	RefundAmount  decimal.Decimal `db:"refund_amount"`
	State         string          `db:"state"`
	Status        int             `db:"status"`
	CompleteCount int             `db:"complete_count"`
	Remarks       string          `db:"remarks"`
	CreatedAt     string          `db:"created_at"`
	UpdatedAt     string          `db:"updated_at"`
	TicketCount   int             `db:"ticket_count"`
	EditPending   bool            `db:"edit_pending"`
}

type xtOrderView struct {
	xtForm
	ID            int64  `json:"id"`
	UID           int64  `json:"uid"`
	ProjectName   string `json:"project_name"`
	BillingMethod int    `json:"billing_method"`
	Amount        string `json:"amount"`
	RefundAmount  string `json:"refund_amount"`
	State         string `json:"state"`
	Status        int    `json:"status"`
	CompleteCount int    `json:"complete_count"`
	Remarks       string `json:"remarks"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
	TicketCount   int    `json:"ticket_count"`
	EditPending   bool   `json:"edit_pending"`
}

type xtReceipt struct {
	ID      int64  `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
}
type xtIDRequest struct {
	ID int64 `json:"id" validate:"gt=0"`
}

func xtDecodeForm(row xtOrderRow) (xtForm, error) {
	var form xtForm
	raw, err := huoyuanDecrypt(row.Payload)
	if err != nil {
		return form, fmt.Errorf("订单资料读取失败")
	}
	if err = json.Unmarshal([]byte(raw), &form); err != nil {
		return form, fmt.Errorf("订单资料读取失败")
	}
	return form, nil
}

func xtView(row xtOrderRow) (xtOrderView, error) {
	form, err := xtDecodeForm(row)
	if err != nil {
		return xtOrderView{}, err
	}
	form.Password = ""
	return xtOrderView{xtForm: form, ID: row.ID, UID: row.UID, ProjectName: row.ProjectName, BillingMethod: row.BillingMethod, Amount: row.Amount.String(), RefundAmount: row.RefundAmount.String(), State: row.State, Status: row.Status, CompleteCount: row.CompleteCount, Remarks: row.Remarks, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, TicketCount: row.TicketCount, EditPending: row.EditPending}, nil
}

func xtFormValues(form xtForm) url.Values {
	v := url.Values{"project_id": {form.ProjectID}, "account": {form.Account}, "password": {form.Password}, "school": {form.School}, "identity_info": {form.IdentityInfo}, "device_info": {form.DeviceInfo}, "plan_name": {form.PlanName}, "distance": {form.Distance.String()}, "count": {strconv.Itoa(form.Count)}, "pace": {form.Pace.String()}, "start_date": {form.StartDate}, "run_days": {xtDays(form.RunDays)}, "run_time_slot": {form.RunTimeSlot}, "template_id": {form.TemplateID}, "calories": {form.Calories.String()}, "cadence": {strconv.Itoa(form.Cadence)}, "heart_rate": {strconv.Itoa(form.HeartRate)}, "elevation_gain": {form.ElevationGain.String()}}
	return v
}
func xtDays(days []int) string {
	parts := make([]string, len(days))
	for i, d := range days {
		parts[i] = strconv.Itoa(d)
	}
	return strings.Join(parts, ",")
}
func xtNested(v url.Values) url.Values {
	result := url.Values{}
	for key, values := range v {
		result["form["+key+"]"] = values
	}
	return result
}

var xtIdentityPattern = regexp.MustCompile(`^(?:[0-9]{1,18}|[0-9]{17}[A-Za-z])$`)

func xtValidateForm(form xtForm, p xtProject) error {
	if err := validate.Struct(form); err != nil {
		return fmt.Errorf("请检查必填资料、次数、日期和跑步周期")
	}
	if strings.TrimSpace(form.Account) == "" || strings.TrimSpace(form.Password) == "" {
		return fmt.Errorf("账号和密码或学号不能为空")
	}
	if p.IsSchool == 1 && strings.TrimSpace(form.School) == "" {
		return fmt.Errorf("请选择学校")
	}
	if p.IsIdentity == 1 && !xtIdentityPattern.MatchString(form.IdentityInfo) {
		return fmt.Errorf("请填写有效身份号码")
	}
	if p.IsDevice == 1 && strings.TrimSpace(form.DeviceInfo) == "" {
		return fmt.Errorf("请填写设备信息")
	}
	if p.IsRunning == 1 && form.TemplateID == "" {
		return fmt.Errorf("请选择跑步轨迹")
	}
	if p.PlanName != 1 && form.PlanName != "" {
		return fmt.Errorf("该项目不支持计划名称")
	}
	if p.BillingMethod < 1 || p.BillingMethod > 3 {
		return fmt.Errorf("项目计费方式无效")
	}
	if form.Distance.IsNegative() || form.Distance.GreaterThan(decimal.NewFromInt(1000)) || (p.BillingMethod == 1 && !form.Distance.IsPositive()) {
		return fmt.Errorf("跑步距离不正确")
	}
	if form.Pace.IsNegative() || form.Pace.GreaterThan(decimal.NewFromInt(60)) {
		return fmt.Errorf("配速不正确")
	}
	for _, n := range []decimal.Decimal{form.Calories, form.ElevationGain} {
		if n.IsNegative() || n.GreaterThan(decimal.NewFromInt(9999)) {
			return fmt.Errorf("运动数据超出范围")
		}
	}
	if form.RunTimeSlot != "" {
		parts := strings.Split(form.RunTimeSlot, "-")
		if len(parts) != 2 {
			return fmt.Errorf("跑步时段格式不正确")
		}
		start, e1 := time.Parse("15:04", parts[0])
		end, e2 := time.Parse("15:04", parts[1])
		if e1 != nil || e2 != nil || end.Sub(start) != time.Hour || start.Hour() < 6 || end.Hour() > 23 || end.Hour() == 23 && end.Minute() > 0 {
			return fmt.Errorf("跑步时段须在06:00至23:00之间，时长一小时")
		}
	}
	return nil
}

func xtCalculateFee(unit decimal.Decimal, method, count int, distance decimal.Decimal, scale int32) (decimal.Decimal, error) {
	if !unit.IsPositive() || count < 1 || count > 100000 || method < 1 || method > 3 {
		return decimal.Zero, fmt.Errorf("项目价格或计费参数无效")
	}
	fee := unit
	if method != 3 {
		fee = fee.Mul(decimal.NewFromInt(int64(count)))
	}
	if method == 1 {
		if !distance.IsPositive() {
			return decimal.Zero, fmt.Errorf("公里数必须大于0")
		}
		fee = fee.Mul(distance)
	}
	fee = fee.Round(scale)
	if !fee.IsPositive() || fee.GreaterThan(decimal.RequireFromString("99999999.99")) {
		return decimal.Zero, fmt.Errorf("订单金额超出范围")
	}
	return fee, nil
}

func xtProjects(ctx context.Context, c *xtClient) ([]xtProject, error) {
	data, err := c.call(ctx, "projects", url.Values{})
	if err != nil {
		return nil, err
	}
	if !data.IsArray() {
		return nil, fmt.Errorf("星途项目列表格式不正确")
	}
	list := make([]xtProject, 0)
	for _, v := range data.Array() {
		if !v.IsObject() {
			return nil, fmt.Errorf("星途项目资料格式不正确")
		}
		p := xtProject{ID: v.Get("id").String(), Name: firstNonEmpty(v.Get("name").String(), v.Get("title").String()), Price: v.Get("price").String(), BillingMethod: int(v.Get("billing_method").Int()), VerificationMethod: int(v.Get("verification_method").Int()), IsSchool: xtFlag(v.Get("is_school")), IsIdentity: xtFlag(v.Get("is_identity")), IsDevice: xtFlag(v.Get("is_device")), IsRunning: xtFlag(v.Get("is_running")), IsActivation: xtFlag(v.Get("is_activation")), PlanName: xtFlag(v.Get("plan_name"))}
		if fee, err := decimal.NewFromString(v.Get("activation_fee").String()); err == nil && !fee.IsNegative() && v.Get("activation_fee_configured").Type != gjson.False {
			value := v.Get("activation_fee").String()
			p.ActivationFee, p.ActivationFeeConfigured = &value, true
		}
		if v.Get("api_url").String() != "" {
			p.APIURL = "configured"
		}
		if p.ID != "" && p.Name != "" {
			list = append(list, p)
		}
	}
	return list, nil
}
func xtFlag(v gjson.Result) int {
	if v.Int() == 1 || v.Type == gjson.True {
		return 1
	}
	return 0
}

var xtIntegerPattern = regexp.MustCompile(`^[0-9]{1,6}$`)

func xtInteger(value gjson.Result, maximum int) (int, bool) {
	if (value.Type != gjson.Number && value.Type != gjson.String) || !xtIntegerPattern.MatchString(value.String()) {
		return 0, false
	}
	n, err := strconv.Atoi(value.String())
	return n, err == nil && n <= maximum
}
func xtFindProject(ctx context.Context, c *xtClient, id string) (xtProject, error) {
	list, err := xtProjects(ctx, c)
	if err != nil {
		return xtProject{}, err
	}
	for _, p := range list {
		if p.ID == id {
			return p, nil
		}
	}
	return xtProject{}, fmt.Errorf("项目不存在或已停用")
}
