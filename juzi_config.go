package main

import (
	"context"
	"fmt"
	"strings"

	json "github.com/goccy/go-json"
	"github.com/shopspring/decimal"
)

type jzProjectConfig struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Price        string `json:"price"`
	Announcement string `json:"announcement"`
	Enabled      bool   `json:"enabled"`
}

type jzConfig struct {
	Projects []jzProjectConfig `json:"projects"`
}

var jzConfigServices = []struct{ ID, Name, Billing string }{
	{"ttts", "天天跳绳", "times"},
	{"tsn", "隐藏体适能", "distance"},
	{"tsn2", "体适能新", "distance"},
	{"yyd", "云运动", "times"},
	{"hqt", "红蜻蜓", "times"},
}

func jzLoadConfig() (jzConfig, error) {
	c := jzConfig{Projects: []jzProjectConfig{}}
	raw, err := GetConfigFromDB("sports_config_juzi")
	if err != nil {
		return c, fmt.Errorf("读取橘子运动配置失败")
	}
	if raw != "" && json.Unmarshal([]byte(raw), &c) != nil {
		return c, fmt.Errorf("橘子运动配置格式无效")
	}
	return c, nil
}

func jzPrepareConfig(raw []byte) ([]byte, error) {
	var c jzConfig
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") || json.Unmarshal(raw, &c) != nil {
		return nil, fmt.Errorf("橘子配置格式无效")
	}
	if len(c.Projects) > len(jzConfigServices) {
		return nil, fmt.Errorf("橘子项目数量无效")
	}
	names := make(map[string]string, len(jzConfigServices))
	for _, s := range jzConfigServices {
		names[s.ID] = s.Name
	}
	seen := make(map[string]bool, len(c.Projects))
	for i := range c.Projects {
		p := &c.Projects[i]
		if names[p.ID] == "" || seen[p.ID] {
			return nil, fmt.Errorf("橘子项目不存在或重复")
		}
		seen[p.ID] = true
		p.Name = names[p.ID]
		if len([]rune(p.Announcement)) > 2000 {
			return nil, fmt.Errorf("项目公告最多2000字")
		}
		if p.Price != "" && !xtPricePattern.MatchString(p.Price) {
			return nil, fmt.Errorf("橘子价格须为非负数，最多8位整数及6位小数")
		}
	}
	return json.Marshal(c)
}

func jzRedactSportsConfig(result SportsConfigResponse) SportsConfigResponse {
	copyResult := make(SportsConfigResponse, len(result))
	for k, v := range result {
		copyResult[k] = v
	}
	if raw, ok := result["juzi"]; ok {
		var c jzConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			delete(copyResult, "juzi")
		} else if value, err := json.Marshal(c); err == nil {
			copyResult["juzi"] = value
		} else {
			delete(copyResult, "juzi")
		}
	}
	return copyResult
}

func jzUnitPrice(ctx context.Context, uid int64, service string) (decimal.Decimal, error) {
	cfg, err := jzLoadConfig()
	if err != nil {
		return decimal.Zero, err
	}
	for _, p := range cfg.Projects {
		if p.ID != service {
			continue
		}
		base, err := decimal.NewFromString(p.Price)
		if err != nil || !p.Enabled || !base.IsPositive() {
			return decimal.Zero, fmt.Errorf("该橘子项目暂未开放，请联系管理员配置价格")
		}
		rate, err := GetUserAddpriceCached(ctx, uid)
		if err != nil || rate <= 0 {
			return decimal.Zero, fmt.Errorf("用户费率不可用")
		}
		price := base.Mul(decimal.NewFromFloat(rate)).Round(jzMoneyScale(ctx))
		if !price.IsPositive() {
			return decimal.Zero, fmt.Errorf("该项目售价精度不足，请联系管理员")
		}
		return price, nil
	}
	return decimal.Zero, fmt.Errorf("请先配置橘子项目价格")
}

func jzNotice(ctx context.Context, service string) string {
	if ctx.Err() != nil {
		return ""
	}
	cfg, err := jzLoadConfig()
	if err != nil {
		return ""
	}
	for _, p := range cfg.Projects {
		if p.ID == service {
			return p.Announcement
		}
	}
	return ""
}
