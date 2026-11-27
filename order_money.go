package main

import (
	"context"
	"fmt"
	"github.com/shopspring/decimal"
	"strconv"
	"strings"
)

func cleanKcname(s string) string {
	return strings.ReplaceAll(s, ",", "_")
}

func getConfiguredPriceScale() int {
	priceScale := 2
	priceScaleStr, err := GetConfigFromDB("jg_price_scale")
	if err == nil && priceScaleStr != "" {
		if scale, parseErr := strconv.Atoi(priceScaleStr); parseErr == nil && scale > 0 {
			priceScale = scale
		}
	}
	return priceScale
}

func calculateClassPrice(classInfo *ClassCacheItem, addprice decimal.Decimal, priceScale int) (decimal.Decimal, error) {
	basePrice, err := decimal.NewFromString(strings.TrimSpace(classInfo.Price))
	if err != nil {
		return decimal.Zero, fmt.Errorf("invalid base price: %s", classInfo.Price)
	}

	var result decimal.Decimal
	switch strings.TrimSpace(classInfo.Yunsuan) {
	case "+":
		result = basePrice.Add(addprice)
	default:
		result = basePrice.Mul(addprice)
	}
	return result.Round(int32(priceScale)), nil
}

// GetFinalProductPrice 统一计算商品的最终下单价格（优先质押价，其次等级计算价）

func GetFinalProductPrice(ctx context.Context, uid int64, cid int64) (decimal.Decimal, error) {
	// 1. 从缓存获取商品基础配置
	classInfo, ok := GetClassByCid(cid)
	if !ok {
		return decimal.Zero, fmt.Errorf("商品信息不存在")
	}

	// 2. 尝试从缓存中获取有效的质押价格（O(1) 光速查找）
	pledgePrices := GetUserPledgePricesCached(ctx, uid)
	if pledgePrice, exists := pledgePrices[cid]; exists {
		return pledgePrice, nil // 命中了未过期的质押价格，直接拦截返回！
	}

	// 3. 解析基础价格
	basePrice, err := decimal.NewFromString(strings.TrimSpace(classInfo.Price))
	if err != nil {
		return decimal.Zero, fmt.Errorf("基础价格格式无效: %s", classInfo.Price)
	}

	// 4. 获取用户加价倍率（走缓存兜底）
	addpriceVal, _ := GetUserAddpriceCached(ctx, uid)
	addprice := decimal.NewFromFloat(addpriceVal)

	// 5. 判断运算规则并执行运算
	yun := strings.TrimSpace(classInfo.Yunsuan)
	var result decimal.Decimal
	switch yun {
	case "+":
		result = basePrice.Add(addprice)
	default:
		// 默认以及 "*" 都是乘法
		result = basePrice.Mul(addprice)
	}

	// 6. 获取全局价格精度配置（默认 2 位小数）
	priceScale := 2
	priceScaleStr, err := GetConfigFromDB("jg_price_scale")
	if err == nil && priceScaleStr != "" {
		if scale, parseErr := strconv.Atoi(priceScaleStr); parseErr == nil && scale > 0 {
			priceScale = scale
		}
	}

	// 7. 按精度截断（保留 N 位小数）
	result = result.Round(int32(priceScale))

	return result, nil
}
