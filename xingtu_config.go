package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

type xtPrice struct {
	ID              string `json:"id" validate:"required,numeric,max=10"`
	Name            string `json:"name" validate:"required,max=100"`
	Price           string `json:"price" validate:"max=20"`
	ActivationPrice string `json:"activationPrice" validate:"max=20"`
	Announcement    string `json:"announcement" validate:"max=2000"`
}
type xtConfig struct {
	Projects []xtPrice `json:"projects" validate:"max=1000,dive"`
}

var xtPricePattern = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,6})?$`)

func xtValidateConfig(raw []byte) error {
	var config xtConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return fmt.Errorf("星途配置格式无效")
	}
	if err := validate.Struct(config); err != nil {
		return fmt.Errorf("星途项目或公告格式无效")
	}
	ids := map[string]bool{}
	for _, p := range config.Projects {
		if ids[p.ID] {
			return fmt.Errorf("星途项目ID不能重复")
		}
		ids[p.ID] = true
		for _, value := range []string{p.Price, p.ActivationPrice} {
			if value != "" {
				n, err := decimal.NewFromString(value)
				if err != nil || !xtPricePattern.MatchString(value) || !n.IsPositive() {
					return fmt.Errorf("星途价格须大于0，最多6位小数")
				}
			}
		}
	}
	return nil
}
func xtLoadConfig() (xtConfig, error) {
	config := xtConfig{Projects: []xtPrice{}}
	raw, err := GetConfigFromDB("sports_config_xingtu")
	if err != nil {
		return config, fmt.Errorf("读取星途运动配置失败")
	}
	if raw == "" {
		return config, nil
	}
	if err = json.Unmarshal([]byte(raw), &config); err != nil {
		return config, fmt.Errorf("星途运动配置格式无效")
	}
	return config, nil
}
func xtUnitPrice(ctx context.Context, uid int64, projectID string, activation bool) (decimal.Decimal, error) {
	config, err := xtLoadConfig()
	if err != nil {
		return decimal.Zero, err
	}
	for _, p := range config.Projects {
		if p.ID == projectID {
			value := p.Price
			if activation {
				value = p.ActivationPrice
			}
			base, err := decimal.NewFromString(value)
			if err != nil || !base.IsPositive() {
				return decimal.Zero, fmt.Errorf("请在运动配置中设置该星途项目的有效价格")
			}
			rate, err := GetUserAddpriceCached(ctx, uid)
			if err != nil || rate <= 0 {
				return decimal.Zero, fmt.Errorf("用户费率不可用")
			}
			return base.Mul(decimal.NewFromFloat(rate)).Round(int32(GetPriceScale(ctx))), nil
		}
	}
	return decimal.Zero, fmt.Errorf("请先在运动配置中设置星途项目价格")
}
func xtIsAdmin(r *http.Request) bool {
	info, err := queryUserInfoByUID(mustGetUID(r))
	return err == nil && hasRole(info["roles"], "role_admin")
}
func xtSettingsHandler(w http.ResponseWriter, r *http.Request) {
	config, err := xtLoadConfig()
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	type projectNotice struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Announcement string `json:"announcement"`
	}
	projects := make([]projectNotice, 0, len(config.Projects))
	for _, project := range config.Projects {
		projects = append(projects, projectNotice{project.ID, project.Name, project.Announcement})
	}
	sendSuccess(w, struct {
		Projects []projectNotice `json:"projects"`
	}{projects}, "获取成功")
}
func xtProjectsHandler(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("configuration") == "1"
	if raw && !xtIsAdmin(r) {
		sendError(w, "无权读取上游配置", 403)
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	list, err := xtProjects(r.Context(), c)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	config, err := xtLoadConfig()
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	notices := make(map[string]string, len(config.Projects))
	for _, project := range config.Projects {
		notices[project.ID] = project.Announcement
	}
	for i := range list {
		list[i].Announcement = notices[list[i].ID]
		if !raw {
			price, e := xtUnitPrice(r.Context(), mustGetUID(r), list[i].ID, false)
			if e != nil {
				list[i].Price = "0"
			} else {
				list[i].Price = FormatPrice(price, r.Context())
			}
			// 目录预览使用本站售价和当前用户费率，不能透传上游开通价。
			list[i].ActivationFee, list[i].ActivationFeeConfigured = nil, false
			fee := decimal.Zero
			var feeErr error
			if list[i].IsActivation == 1 {
				fee, feeErr = xtUnitPrice(r.Context(), mustGetUID(r), list[i].ID, true)
			}
			if feeErr == nil && (list[i].IsActivation != 1 || fee.IsPositive()) {
				value := FormatPrice(fee, r.Context())
				list[i].ActivationFee, list[i].ActivationFeeConfigured = &value, true
			}
		}
	}
	sendSuccess(w, list, "获取成功")
}
func xtSchoolsHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("project_id")
	if !regexp.MustCompile(`^[1-9][0-9]{0,9}$`).MatchString(id) {
		sendError(w, "项目ID无效", 400)
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	data, err := c.call(r.Context(), "schools", url.Values{"project_id": {id}})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	if !data.IsArray() {
		sendError(w, "学校列表格式不正确", 400)
		return
	}
	schools := []string{}
	for _, row := range data.Array() {
		name := row.String()
		if row.IsObject() {
			name = firstNonEmpty(row.Get("title").String(), row.Get("name").String(), row.Get("school_name").String(), row.Get("school").String())
		}
		if name != "" {
			schools = append(schools, name)
		}
	}
	sendSuccess(w, schools, "获取成功")
}
func xtTracksHandler(w http.ResponseWriter, r *http.Request) {
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	data, err := c.call(r.Context(), "running_pick", url.Values{"project_id": {r.URL.Query().Get("project_id")}, "keyword": {r.URL.Query().Get("keyword")}})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, xtTrackOptions(data.Get("history"), data.Get("templates")), "获取成功")
}

type xtTrack struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Distance string `json:"distance,omitempty"`
}

// 两个轨迹来源共用展示结构，只保留选取轨迹所需字段。
func xtTrackOptions(groups ...gjson.Result) []xtTrack {
	tracks := []xtTrack{}
	seen := map[string]bool{}
	for _, group := range groups {
		for _, row := range group.Array() {
			if !row.IsObject() {
				continue
			}
			id := firstNonEmpty(row.Get("id").String(), row.Get("template_id").String(), row.Get("track_id").String())
			if id == "" || seen[id] {
				continue
			}
			name := firstNonEmpty(row.Get("route_name").String(), row.Get("title").String(), row.Get("name").String(), row.Get("label").String(), row.Get("track_name").String(), row.Get("template_name").String())
			distance := ""
			if value, err := decimal.NewFromString(row.Get("distance").String()); err == nil && !value.IsNegative() {
				distance = value.String()
			}
			if name == "" && distance != "" {
				parts := []string{firstNonEmpty(row.Get("time").String(), row.Get("created_at").String()), distance + "km"}
				if duration := row.Get("duration").String(); duration != "" {
					parts = append(parts, "耗时"+duration+"分钟")
				}
				name = strings.TrimSpace(strings.Join(parts, " "))
			}
			tracks = append(tracks, xtTrack{ID: id, Name: xtLimitText(firstNonEmpty(name, id), 255), Distance: distance})
			seen[id] = true
		}
	}
	return tracks
}

func xtVerifyHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID string `json:"project_id" validate:"required,numeric,max=10"`
		Account   string `json:"account" validate:"required,max=100"`
		Password  string `json:"password" validate:"required,max=100"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	c, err := xtNewClient(r.Context())
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	data, err := c.call(r.Context(), "fetch_account", url.Values{"project_id": {req.ProjectID}, "account": {req.Account}, "password": {req.Password}})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, struct {
		School  string    `json:"school"`
		Records []xtTrack `json:"records"`
	}{strings.TrimSpace(data.Get("school").String()), xtTrackOptions(data.Get("records"))}, "账号验证成功")
}
