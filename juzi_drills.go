package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

type jzDrillItem struct {
	Key   string `json:"key"`
	Grade string `json:"grade"`
	Name  string `json:"name,omitempty"`
}

type jzDrillPlan []jzDrillItem

var jzDrillKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var jzDrillGradePattern = regexp.MustCompile(`^[A-Z][A-Z0-9+_-]{0,7}$`)

// Some PHP clients send the selection as a JSON string inside the payload.
func (p *jzDrillPlan) UnmarshalJSON(raw []byte) error {
	if len(raw) > 40000 || !json.Valid(raw) {
		return fmt.Errorf("作业组合格式不正确")
	}
	value := gjson.ParseBytes(raw)
	if value.Type == gjson.String {
		text := value.String()
		if len(text) > 10000 || !json.Valid([]byte(text)) {
			return fmt.Errorf("作业组合格式不正确")
		}
		value = gjson.Parse(text)
	}
	if !value.IsArray() || len(value.Array()) > 100 {
		return fmt.Errorf("作业组合格式不正确")
	}
	plan := make(jzDrillPlan, 0, len(value.Array()))
	for _, row := range value.Array() {
		if !row.IsObject() || row.Get("key").Type != gjson.String {
			return fmt.Errorf("作业项目不正确")
		}
		item := jzDrillItem{Key: row.Get("key").String(), Grade: "S"}
		if grade := row.Get("grade"); grade.Exists() {
			if grade.Type != gjson.String {
				return fmt.Errorf("作业等级不正确")
			}
			item.Grade = grade.String()
		}
		if name := row.Get("name"); name.Exists() {
			if name.Type != gjson.String {
				return fmt.Errorf("作业名称不正确")
			}
			item.Name = name.String()
		}
		plan = append(plan, item)
	}
	if err := jzValidatePlanShape(plan); err != nil {
		return err
	}
	*p = plan
	return nil
}

func jzValidatePlanShape(plan jzDrillPlan) error {
	if len(plan) > 100 {
		return fmt.Errorf("作业组合最多选择100项")
	}
	seen := make(map[string]bool, len(plan))
	for _, item := range plan {
		if !jzDrillKeyPattern.MatchString(item.Key) || seen[item.Key] || !jzDrillGradePattern.MatchString(item.Grade) {
			return fmt.Errorf("作业项目重复或等级不正确")
		}
		if item.Name != "" && !jzValidateText(item.Name, 200) {
			return fmt.Errorf("作业名称不正确")
		}
		seen[item.Key] = true
	}
	return nil
}

type jzDrillDictionaryItem struct {
	DrillKey     string   `json:"drillKey"`
	Name         string   `json:"name"`
	GradeOptions []string `json:"gradeOptions"`
	DefaultGrade string   `json:"defaultGrade"`
	Enabled      bool     `json:"enabled"`
	FreePractice *bool    `json:"freePractice"`
	KindText     string   `json:"kindText"`
}

func jzDrillBool(value gjson.Result) (bool, bool) {
	switch value.Type {
	case gjson.True:
		return true, true
	case gjson.False:
		return false, true
	case gjson.String, gjson.Number:
		if value.String() == "1" {
			return true, true
		}
		if value.String() == "0" {
			return false, true
		}
	}
	return false, false
}

func jzReadDrills(ctx context.Context, c *jzClient) ([]jzDrillDictionaryItem, error) {
	response, err := c.call(ctx, "ttts", "drill", map[string]any{"enabledOnly": 1})
	if _, err = jzChecked(c, response, err); err != nil {
		return nil, err
	}
	data := response.Get("data")
	if !data.IsArray() || len(data.Array()) > 1000 {
		return nil, fmt.Errorf("作业清单返回异常")
	}
	items := make([]jzDrillDictionaryItem, 0, len(data.Array()))
	seen := map[string]bool{}
	for _, row := range data.Array() {
		enabled, valid := jzDrillBool(row.Get("enabled"))
		if !row.IsObject() || !valid || !enabled {
			continue
		}
		key := row.Get("drillKey")
		name := c.safeMessage(row.Get("name"), "")
		if key.Type != gjson.String || !jzDrillKeyPattern.MatchString(key.String()) || seen[key.String()] || !jzValidateText(name, 200) {
			return nil, fmt.Errorf("作业清单返回异常")
		}
		grades := []string{}
		rawGrades := row.Get("gradeOptions")
		if rawGrades.Type == gjson.String {
			for _, grade := range strings.Split(rawGrades.String(), ",") {
				grades = append(grades, strings.TrimSpace(grade))
			}
		} else if rawGrades.IsArray() {
			for _, grade := range rawGrades.Array() {
				if grade.Type != gjson.String {
					return nil, fmt.Errorf("作业等级返回异常")
				}
				grades = append(grades, grade.String())
			}
		}
		if len(grades) == 0 || len(grades) > 20 {
			return nil, fmt.Errorf("作业等级返回异常")
		}
		allowed := map[string]bool{}
		for _, grade := range grades {
			if !jzDrillGradePattern.MatchString(grade) || allowed[grade] {
				return nil, fmt.Errorf("作业等级返回异常")
			}
			allowed[grade] = true
		}
		defaultGrade := "S"
		if rawDefault := row.Get("defaultGrade"); rawDefault.Exists() {
			if rawDefault.Type != gjson.String {
				return nil, fmt.Errorf("默认作业等级返回异常")
			}
			defaultGrade = rawDefault.String()
		}
		if !allowed[defaultGrade] {
			return nil, fmt.Errorf("默认作业等级返回异常")
		}
		var freePractice *bool
		if free := row.Get("freePractice"); free.Exists() && free.Type != gjson.Null {
			parsed, ok := jzDrillBool(free)
			if !ok {
				return nil, fmt.Errorf("作业类型返回异常")
			}
			freePractice = &parsed
		}
		kind := row.Get("kindText")
		if kind.Exists() && kind.Type != gjson.String {
			return nil, fmt.Errorf("作业说明返回异常")
		}
		kindText := c.safeMessage(kind, "")
		if len(kindText) > 500 {
			return nil, fmt.Errorf("作业说明返回异常")
		}
		seen[key.String()] = true
		items = append(items, jzDrillDictionaryItem{key.String(), name, grades, defaultGrade, true, freePractice, kindText})
	}
	return items, nil
}

func jzValidateDrillPlan(ctx context.Context, c *jzClient, f jzForm) error {
	_, err := jzResolveDrillPlan(ctx, c, f)
	return err
}

// Names are a display snapshot. Keep them out of the caller's order intent so
// a dictionary rename cannot change its quote signature or replay identity.
func jzResolveDrillPlan(ctx context.Context, c *jzClient, f jzForm) (jzDrillPlan, error) {
	if len(f.DrillPlan) == 0 {
		return nil, nil
	}
	if f.Service != "ttts" {
		return nil, fmt.Errorf("当前项目不支持自选体育作业")
	}
	if f.WorkMode == "run" {
		return nil, nil
	}
	if err := jzValidatePlanShape(f.DrillPlan); err != nil {
		return nil, err
	}
	items, err := jzReadDrills(ctx, c)
	if err != nil {
		return nil, err
	}
	available := make(map[string]jzDrillDictionaryItem, len(items))
	for _, item := range items {
		available[item.DrillKey] = item
	}
	snapshot := make(jzDrillPlan, 0, len(f.DrillPlan))
	for _, selected := range f.DrillPlan {
		item, found := available[selected.Key]
		gradeAllowed := false
		for _, grade := range item.GradeOptions {
			if grade == selected.Grade {
				gradeAllowed = true
			}
		}
		if !found || !gradeAllowed {
			return nil, fmt.Errorf("所选作业或等级已变化，请重新加载作业清单")
		}
		snapshot = append(snapshot, jzDrillItem{Key: selected.Key, Grade: selected.Grade, Name: item.Name})
	}
	return snapshot, nil
}

func jzDrillHandler(w http.ResponseWriter, r *http.Request) {
	service, err := jzQueryService(r)
	if err != nil || service != "ttts" {
		sendError(w, "当前项目不支持自选体育作业", 400)
		return
	}
	c, err := jzNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	items, err := jzReadDrills(r.Context(), c)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, items, "获取成功")
}

func jzSchoolMatches(service, expected string, actual gjson.Result) bool {
	if actual.Type != gjson.String {
		return false
	}
	value := actual.String()
	if value == "" {
		return service == "ttts" && expected == ""
	}
	if !jzValidateText(value, 200) {
		return false
	}
	return value == expected || service == "ttts" && expected == ""
}
