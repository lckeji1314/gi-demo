package main

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"
)

func ensureUserBalanceBeforeUpstream(ctx context.Context, uid int64, amount decimal.Decimal) error {
	if amount.Cmp(decimal.Zero) <= 0 {
		return nil
	}

	userMoney, err := getUserMoneyDecimal(ctx, uid)
	if err != nil {
		return fmt.Errorf("查询用户余额失败")
	}
	if userMoney.LessThan(amount) {
		return fmt.Errorf("余额不足，需要 %s %s", FormatPrice(amount, ctx), GetCurrencyName(ctx))
	}
	return nil
}