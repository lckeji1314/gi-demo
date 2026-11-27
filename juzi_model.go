package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
)

type jzForm struct {
	Service        string          `json:"service"`
	School         string          `json:"school"`
	User           string          `json:"user"`
	Pass           string          `json:"pass,omitempty"`
	SportNum       int             `json:"sportNum"`
	StartDate      string          `json:"startDate"`
	Distance       decimal.Decimal `json:"distance"`
	WorkMode       string          `json:"workMode"`
	Fence          string          `json:"fence"`
	NorunWeekDay   []string        `json:"norunWeekDay"`
	RunWeekDay     []string        `json:"runWeekDay"`
	RunWeekTimes   int             `json:"runWeekTimes"`
	SpeedRange     []int           `json:"speedRange"`
	StartTimeRange string          `json:"startTimeRange"`
	DrillPlan      jzDrillPlan     `json:"drillPlan,omitempty"`
}

func jzServiceName(service string) string {
	switch service {
	case "ttts":
		return "天天跳绳"
	case "tsn":
		return "隐藏体适能"
	case "tsn2":
		return "体适能新"
	case "yyd":
		return "云运动"
	case "hqt":
		return "红蜻蜓"
	}
	return ""
}

var jzLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func jzToday() string { return time.Now().In(jzLocation).Format("2006-01-02") }

func jzValidateText(value string, max int) bool {
	if strings.TrimSpace(value) == "" || len(value) > max || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func jzValidateDays(days []string, min, max int) bool {
	if len(days) < min || len(days) > max {
		return false
	}
	seen := [8]bool{}
	for _, day := range days {
		if len(day) != 1 || day[0] < '1' || day[0] > '7' || seen[day[0]-'0'] {
			return false
		}
		seen[day[0]-'0'] = true
	}
	return true
}

func jzValidateDate(f jzForm, today string) error {
	date, err := time.Parse("2006-01-02", f.StartDate)
	now, todayErr := time.Parse("2006-01-02", today)
	if err != nil || todayErr != nil || date.Format("2006-01-02") != f.StartDate || date.After(now.AddDate(0, 0, 365)) {
		return fmt.Errorf("开始日期不正确，最晚可选择一年内")
	}
	switch f.Service {
	case "ttts":
		if date.Before(now.AddDate(0, 0, -7)) || f.WorkMode == "run" && date.Before(now) {
			return fmt.Errorf("开始日期不正确；补作业最多往前7天，跑步模式不能选择历史日期")
		}
	case "hqt":
		if f.StartDate < "2026-02-01" || strings.TrimSpace(f.School) == "西南林业大学" && date.Before(now) {
			return fmt.Errorf("红蜻蜓最早可选择2026-02-01，西南林业大学不支持历史日期补跑")
		}
	default:
		if date.Before(now) {
			return fmt.Errorf("当前项目不能选择历史日期")
		}
	}
	return nil
}

func jzValidateDistance(f jzForm) error {
	if f.Service == "yyd" || f.Service == "ttts" && f.WorkMode == "homework" {
		return nil
	}
	max := int64(1000)
	if f.Service == "ttts" {
		max = 5
	}
	if f.Distance.LessThan(decimal.RequireFromString("0.1")) || f.Distance.GreaterThan(decimal.NewFromInt(max)) || !f.Distance.Equal(f.Distance.Truncate(1)) {
		return fmt.Errorf("公里数须为0.1至%d，最多一位小数", max)
	}
	return nil
}

func jzValidateForm(f jzForm) error { return jzValidateFormAt(f, jzToday()) }

func jzValidateFormAt(f jzForm, today string) error {
	if jzServiceName(f.Service) == "" {
		return fmt.Errorf("请选择支持的橘子运动项目")
	}
	if !(f.Service == "ttts" && strings.TrimSpace(f.School) == "") && !jzValidateText(strings.TrimSpace(f.School), 200) || !jzValidateText(strings.TrimSpace(f.User), 120) || !jzValidateText(f.Pass, 200) {
		return fmt.Errorf("请检查学校、运动账号和密码")
	}
	if err := jzValidatePlanShape(f.DrillPlan); err != nil {
		return err
	}
	if f.Service != "ttts" && len(f.DrillPlan) > 0 {
		return fmt.Errorf("当前项目不支持自选体育作业")
	}
	if f.SportNum < 1 || f.SportNum > 999 {
		return fmt.Errorf("购买次数须为1至999")
	}
	if f.Service == "ttts" && f.WorkMode != "run" && f.WorkMode != "run_homework" && f.WorkMode != "homework" {
		return fmt.Errorf("请选择天天跳绳服务模式")
	}
	if err := jzValidateDate(f, today); err != nil {
		return err
	}
	if err := jzValidateDistance(f); err != nil {
		return err
	}
	if (f.Service == "tsn2" || f.Service == "hqt") && !jzValidateText(f.Fence, 200) {
		return fmt.Errorf("请选择学校支持的校区或跑区")
	}
	if f.Service == "tsn" || f.Service == "tsn2" {
		if !jzValidateDays(f.RunWeekDay, 1, 7) {
			return fmt.Errorf("请选择不重复的执行星期")
		}
	} else {
		if !jzValidateDays(f.NorunWeekDay, 0, 6) {
			return fmt.Errorf("休息日不能重复，且每周至少保留一天执行")
		}
		if f.Service != "ttts" && (f.RunWeekTimes < 1 || f.RunWeekTimes > 7-len(f.NorunWeekDay)) {
			return fmt.Errorf("每周执行次数不能超过可执行天数")
		}
	}
	if len(f.SpeedRange) != 2 || f.SpeedRange[0] < 3 || f.SpeedRange[1] > 20 || f.SpeedRange[0] > f.SpeedRange[1] {
		return fmt.Errorf("配速范围须为3至20，最低配速不能超过最高配速")
	}
	parts := strings.Split(f.StartTimeRange, "~")
	if len(parts) != 2 || len(parts[0]) != 5 || len(parts[1]) != 5 {
		return fmt.Errorf("执行时段格式应为HH:mm~HH:mm")
	}
	start, e1 := time.Parse("15:04", parts[0])
	end, e2 := time.Parse("15:04", parts[1])
	if e1 != nil || e2 != nil || !end.After(start) {
		return fmt.Errorf("执行结束时间须晚于开始时间")
	}
	return nil
}

func jzPayload(f jzForm) map[string]any {
	p := map[string]any{
		"service": f.Service, "school": strings.TrimSpace(f.School), "user": strings.TrimSpace(f.User), "pass": f.Pass,
		"sportNum": f.SportNum, "startDate": f.StartDate, "speedRange": append([]int{}, f.SpeedRange...), "startTimeRange": f.StartTimeRange,
	}
	if f.Service != "yyd" {
		p["distance"] = f.Distance.String()
	}
	if f.Service == "ttts" {
		p["workMode"] = f.WorkMode
		if f.WorkMode != "run" && len(f.DrillPlan) > 0 {
			p["drillPlan"] = append(jzDrillPlan{}, f.DrillPlan...)
		}
		if f.WorkMode == "homework" {
			p["distance"] = 0
		}
	}
	if f.Service == "tsn2" || f.Service == "hqt" {
		p["fence"] = f.Fence
	}
	if f.Service == "tsn" || f.Service == "tsn2" {
		p["runWeekDay"] = append([]string{}, f.RunWeekDay...)
	} else {
		p["norunWeekDay"] = append([]string{}, f.NorunWeekDay...)
		p["runWeekTimes"] = f.RunWeekTimes
		if f.Service == "ttts" {
			p["runWeekTimes"] = 7 - len(f.NorunWeekDay)
		}
	}
	return p
}

func jzCalculateFee(unit decimal.Decimal, f jzForm, scale int32) (decimal.Decimal, error) {
	return jzCalculateFeeAt(unit, f, scale, jzToday())
}

func jzCalculateFeeAt(unit decimal.Decimal, f jzForm, scale int32, today string) (decimal.Decimal, error) {
	if jzServiceName(f.Service) == "" || !unit.IsPositive() || f.SportNum < 1 || f.SportNum > 999 || scale < 0 || scale > 8 {
		return decimal.Zero, fmt.Errorf("价格或次数无效")
	}
	if err := jzValidateDate(f, today); err != nil {
		return decimal.Zero, err
	}
	amount := unit.Mul(decimal.NewFromInt(int64(f.SportNum)))
	if f.Service == "tsn" || f.Service == "tsn2" {
		if err := jzValidateDistance(f); err != nil {
			return decimal.Zero, err
		}
		amount = amount.Mul(f.Distance)
	}
	if (f.Service == "ttts" || f.Service == "hqt") && f.StartDate < today {
		amount = amount.Mul(decimal.RequireFromString("1.5"))
	}
	amount = amount.Round(scale)
	if !amount.IsPositive() || amount.GreaterThan(decimal.RequireFromString("99999999.99")) {
		return decimal.Zero, fmt.Errorf("订单金额超出范围")
	}
	return amount, nil
}

func jzDigest(value any) string {
	body, _ := json.Marshal(value)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
