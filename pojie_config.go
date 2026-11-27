package main

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
)

const pjHuoyuanCacheKey = "name:破界"

type pjPrice struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Price        string `json:"price"`
	Announcement string `json:"announcement"`
	Enabled      bool   `json:"enabled"`
}
type pjConfig struct {
	Projects []pjPrice `json:"projects"`
}

var pjPlatforms = []struct{ ID, Name string }{
	{"sportworld", "运动世界"}, {"xiaobu", "小步点"}, {"sd", "闪动校园"},
	{"youma", "宥马运动"}, {"joyrunworld", "悦跑世界"}, {"yzyun", "云运动"}, {"hqt", "红蜻蜓"},
}
var pjPricePattern = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,6})?$`)

func pjPlatformName(id string) string {
	for _, p := range pjPlatforms {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

func pjLoadConfig() (pjConfig, error) {
	c := pjConfig{Projects: []pjPrice{}}
	raw, err := GetConfigFromDB("sports_config_pojie")
	if err != nil {
		return c, fmt.Errorf("读取破界运动配置失败")
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return c, fmt.Errorf("破界运动配置格式无效")
		}
	}
	return c, nil
}

// 运动配置只保存项目设置，兼容旧页面时也不再写入接口凭据。
func pjPrepareConfig(raw []byte) ([]byte, error) {
	var c pjConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("破界配置格式无效")
	}
	if len(c.Projects) > 7 {
		return nil, fmt.Errorf("破界项目数量无效")
	}
	seen := map[string]bool{}
	for i := range c.Projects {
		p := &c.Projects[i]
		if pjPlatformName(p.ID) == "" || seen[p.ID] {
			return nil, fmt.Errorf("破界项目不存在或重复")
		}
		seen[p.ID] = true
		p.Name = pjPlatformName(p.ID)
		if len([]rune(p.Announcement)) > 2000 {
			return nil, fmt.Errorf("项目公告最多2000字")
		}
		if p.Price != "" {
			n, e := decimal.NewFromString(p.Price)
			if e != nil || !pjPricePattern.MatchString(p.Price) || n.IsNegative() {
				return nil, fmt.Errorf("破界价格须为非负数，最多6位小数")
			}
		}
	}
	return json.Marshal(c)
}

// 旧配置或缓存中可能仍有接口凭据，只向页面返回项目设置。
func pjRedactSportsConfig(result SportsConfigResponse) SportsConfigResponse {
	copyResult := make(SportsConfigResponse, len(result))
	for k, v := range result {
		copyResult[k] = v
	}
	if raw, ok := result["pojie"]; ok {
		var c pjConfig
		if json.Unmarshal(raw, &c) != nil {
			delete(copyResult, "pojie")
			return copyResult
		}
		value, e := json.Marshal(c)
		if e == nil {
			copyResult["pojie"] = value
		} else {
			delete(copyResult, "pojie")
		}
	}
	return copyResult
}

func pjNewClient(ctx context.Context) (*pjClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var row *HuoyuanRow
	if cached := HuoyuanCache.Get(pjHuoyuanCacheKey); cached != nil {
		row = cached.Value()
	}
	if row == nil {
		var rows []HuoyuanRow
		if err := db.SelectContext(ctx, &rows, "SELECT hid,pt,name,url,user,pass,status FROM lc_study_huoyuan WHERE name=? AND status=1 ORDER BY hid LIMIT 2", "破界"); err != nil {
			return nil, fmt.Errorf("读取破界货源失败")
		}
		if len(rows) != 1 {
			return nil, fmt.Errorf("请在货源管理保留一个已启用且名称为破界的货源")
		}
		row = &rows[0]
		if err := DecryptHuoyuanFields(row); err != nil {
			return nil, fmt.Errorf("破界货源凭据读取失败")
		}
		HuoyuanCache.Set(pjHuoyuanCacheKey, row, CacheDefaultTTL)
	}
	// 保持原地址 + UID 的来源标识，迁移相同接口后历史订单仍可同步、退款。
	return pjNewHTTPClient(row.URL, row.User, row.Pass, nil)
}

func pjUnitPrice(ctx context.Context, uid int64, platform string) (decimal.Decimal, error) {
	cfg, err := pjLoadConfig()
	if err != nil {
		return decimal.Zero, err
	}
	for _, p := range cfg.Projects {
		if p.ID == platform {
			base, e := decimal.NewFromString(p.Price)
			if e != nil || !p.Enabled || !base.IsPositive() {
				return decimal.Zero, fmt.Errorf("该破界项目暂未开放，请联系管理员配置价格")
			}
			rate, e := GetUserAddpriceCached(ctx, uid)
			if e != nil || rate <= 0 {
				return decimal.Zero, fmt.Errorf("用户费率不可用")
			}
			price := base.Mul(decimal.NewFromFloat(rate)).Round(int32(GetPriceScale(ctx)))
			if !price.IsPositive() {
				return decimal.Zero, fmt.Errorf("该项目售价精度不足，请联系管理员")
			}
			return price, nil
		}
	}
	return decimal.Zero, fmt.Errorf("请先配置破界项目价格")
}

func pjProjectsHandler(w http.ResponseWriter, r *http.Request) {
	cfg, err := pjLoadConfig()
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	type project struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Price        string `json:"price"`
		Announcement string `json:"announcement"`
		Enabled      bool   `json:"enabled"`
		NeedsFace    bool   `json:"needs_face"`
	}
	list := make([]project, 0, len(pjPlatforms))
	for _, p := range pjPlatforms {
		row := project{ID: p.ID, Name: p.Name, Price: "0", NeedsFace: p.ID == "sd" || p.ID == "yzyun"}
		for _, setting := range cfg.Projects {
			if setting.ID == p.ID {
				row.Announcement = setting.Announcement
			}
		}
		if price, e := pjUnitPrice(r.Context(), mustGetUID(r), p.ID); e == nil {
			row.Price = FormatPrice(price, r.Context())
			row.Enabled = true
		}
		list = append(list, row)
	}
	sendSuccess(w, list, "获取成功")
}

func pjSettingsHandler(w http.ResponseWriter, r *http.Request) {
	cfg, err := pjLoadConfig()
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	projects := make([]map[string]any, 0, len(cfg.Projects))
	for _, p := range cfg.Projects {
		projects = append(projects, map[string]any{"id": p.ID, "name": p.Name, "announcement": p.Announcement, "enabled": p.Enabled})
	}
	sendSuccess(w, map[string]any{"projects": projects}, "获取成功")
}
