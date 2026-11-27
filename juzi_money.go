package main

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"
)

func jzCurrentRate(ctx context.Context, uid int64) (decimal.Decimal, error) {
	var rate decimal.Decimal
	if e := db.GetContext(ctx, &rate, "SELECT addprice FROM lc_study_user WHERE uid=?", uid); e != nil || !rate.IsPositive() {
		return decimal.Zero, fmt.Errorf("用户费率读取失败")
	}
	return rate, nil
}
func jzLockedRate(ctx context.Context, tx *sqlx.Tx, uid int64) (decimal.Decimal, error) {
	var rate decimal.Decimal
	if e := tx.GetContext(ctx, &rate, "SELECT addprice FROM lc_study_user WHERE uid=? FOR UPDATE", uid); e != nil || !rate.IsPositive() {
		return decimal.Zero, fmt.Errorf("用户费率读取失败")
	}
	return rate, nil
}
func jzQuoteUnit(ctx context.Context, uid int64, service string) (decimal.Decimal, decimal.Decimal, error) {
	cfg, e := jzLoadConfig()
	if e != nil {
		return decimal.Zero, decimal.Zero, e
	}
	rate, e := jzCurrentRate(ctx, uid)
	if e != nil {
		return decimal.Zero, decimal.Zero, e
	}
	for _, p := range cfg.Projects {
		if p.ID != service {
			continue
		}
		base, e := decimal.NewFromString(p.Price)
		if e != nil || !base.IsPositive() || !p.Enabled {
			return decimal.Zero, decimal.Zero, fmt.Errorf("该橘子项目暂未开放，请联系管理员配置价格")
		}
		unit := base.Mul(rate).Round(jzMoneyScale(ctx))
		if !unit.IsPositive() {
			return decimal.Zero, decimal.Zero, fmt.Errorf("该项目售价精度不足")
		}
		return unit, rate, nil
	}
	return decimal.Zero, decimal.Zero, fmt.Errorf("请先配置橘子项目价格")
}
func jzRebase(amount, originalRate, currentRate decimal.Decimal) (decimal.Decimal, error) {
	if amount.IsNegative() || !originalRate.IsPositive() || !currentRate.IsPositive() {
		return decimal.Zero, fmt.Errorf("原扣款费率需核对")
	}
	return amount.Mul(currentRate).Div(originalRate).Truncate(6), nil
}
