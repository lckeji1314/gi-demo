package main

import (
	"fmt"
	"github.com/shopspring/decimal"
	"log"
	"net/http"
	"time"
)

// 统计数据缓存（5分钟TTL）
var statisticsCache = NewRedisJSONCache[string, interface{}](RedisDBMiscRuntime, "statistics", 5*time.Minute)

// DailyStats 每日统计数据
type DailyStats struct {
	Date   string `json:"date"`
	Count  int    `json:"count"`
	Amount string `json:"amount"`
}

// OrderStats 订单统计响应
type OrderStats struct {
	TableName string       `json:"tableName"`
	Label     string       `json:"label"`
	Data      []DailyStats `json:"data"`
}

// getStatisticsHandler 获取近7天订单统计
func getStatisticsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	requestUID := mustGetUID(r)
	userInfo, err := queryUserInfoByUID(requestUID)
	if err != nil {
		sendError(w, "查询用户信息失败", 500)
		return
	}
	isAdmin := hasRole(userInfo["roles"], "role_admin")
	priceScale := int32(GetPriceScale(ctx))

	// 使用新版缓存key避免返回已移除的统计类型，并区分管理员和普通用户
	cacheKey := fmt.Sprintf("order_statistics_7days_v3_scale_%d", priceScale)
	if !isAdmin {
		cacheKey = fmt.Sprintf("%s_uid_%d", cacheKey, requestUID)
	}

	// 尝试从缓存获取
	if item := statisticsCache.Get(cacheKey); item != nil {
		sendSuccess(w, item.Value(), "获取成功")
		return
	}

	// 定义需要统计的表（管理员查全部，普通用户只查自己的订单）
	type tableQuery struct {
		name  string
		label string
		query string
	}
	tables := []tableQuery{
		{"lc_study_cop_order", "COP打卡", buildStatsQuery("lc_study_cop_order", "create_time", "fee", "uid", requestUID, isAdmin)},
		{"lc_study_killer_order", "杀手运动", buildStatsQuery("lc_study_killer_order", "addtime", "fees", "uid", requestUID, isAdmin)},
		{"xl_study_xt_order", "星途运动", buildStatsQuery("xl_study_xt_order", "created_at", "amount", "uid", requestUID, isAdmin)},
		{"lc_study_order", "网课订单", buildStatsQuery("lc_study_order", "addtime", "cost", "uid", requestUID, isAdmin)},
		{"lc_study_whale_orders", "鲸鱼订单", buildStatsQuery("lc_study_whale_orders", "addtime", "price", "uid", requestUID, isAdmin)},
		{"lc_study_zw_order", "智文订单", buildStatsQuery("lc_study_zw_order", "create_time", "price", "uid", requestUID, isAdmin)},
		{"lx_study_thunder_order", "雷电运动", buildStatsQuery("lx_study_thunder_order", "create_time", "order_amount", "user_id", requestUID, isAdmin)},
		{"lc_study_yy_order", "优优论文", buildStatsQuery("lc_study_yy_order", "create_time", "final_price", "uid", requestUID, isAdmin)},
	}

	// 先定义类型
	type queryResult struct {
		index int
		stats OrderStats
		err   error
	}

	// 再创建管道
	resultChan := make(chan queryResult, len(tables))

	for i, table := range tables {
		go func(idx int, tbl struct {
			name  string
			label string
			query string
		}) {
			stats := OrderStats{
				TableName: tbl.name,
				Label:     tbl.label,
				Data:      make([]DailyStats, 0),
			}

			// 假设你的 db 全局变量已经定义
			rows, err := db.QueryContext(ctx, tbl.query)
			if err != nil {
				resultChan <- queryResult{index: idx, stats: stats, err: err}
				return
			}
			defer rows.Close()

			for rows.Next() {
				// 1. 使用更安全的类型接收
				var rawDate []byte
				var count int64 // COUNT(*) 返回的是 bigint，必须用 int64
				var amount interface{}

				if err := rows.Scan(&rawDate, &count, &amount); err != nil {
					// 🔴 打印出究竟是哪一行 Scan 报错了，方便以后排查
					log.Printf("[OrderStats] 表 %s 行数据解析失败: %v\n", tbl.name, err)
					continue
				}

				// 2. 格式化日期，确保只有 "YYYY-MM-DD"
				dateStr := string(rawDate)
				if len(dateStr) >= 10 {
					dateStr = dateStr[:10]
				}

				// 3. 格式化金额
				amountStr := decimal.Zero.StringFixed(priceScale)
				switch v := amount.(type) {
				case []byte:
					if dec, err := decimal.NewFromString(string(v)); err == nil {
						amountStr = dec.StringFixed(priceScale)
					}
				case string:
					if dec, err := decimal.NewFromString(v); err == nil {
						amountStr = dec.StringFixed(priceScale)
					}
				case float64:
					amountStr = decimal.NewFromFloat(v).StringFixed(priceScale)
				}

				stats.Data = append(stats.Data, DailyStats{
					Date:   dateStr,
					Count:  int(count), // 转回 int 给结构体
					Amount: amountStr,
				})
			}

			resultChan <- queryResult{index: idx, stats: stats, err: nil}
		}(i, table)
	}

	// 收集结果
	results := make([]OrderStats, len(tables))
	for i := 0; i < len(tables); i++ {
		res := <-resultChan
		if res.err != nil {
			// 🔴 打印 SQL 执行级别的错误（比如表不存在、字段名写错）
			log.Printf("[OrderStats] 查询表 %s 失败: %v\n", res.stats.TableName, res.err)
		}
		results[res.index] = res.stats
	}
	close(resultChan)

	// 填充缺失日期
	for i := range results {
		results[i].Data = fillMissingDates(results[i].Data, decimal.Zero.StringFixed(priceScale))
	}

	// 缓存结果
	statisticsCache.Set(cacheKey, results, CacheDefaultTTL)

	// 假设你的 sendSuccess 已经定义
	sendSuccess(w, results, "获取成功")
}

// fillMissingDates 填充缺失的日期（确保返回完整的7天数据）
func fillMissingDates(data []DailyStats, zeroAmount string) []DailyStats {
	dateMap := make(map[string]DailyStats)
	for _, d := range data {
		dateMap[d.Date] = d
	}

	result := make([]DailyStats, 7)
	for i := 0; i < 7; i++ {
		// 生成近7天的日期字符串，格式 YYYY-MM-DD
		date := time.Now().AddDate(0, 0, -6+i).Format("2006-01-02")
		if stats, exists := dateMap[date]; exists {
			result[i] = stats
		} else {
			result[i] = DailyStats{
				Date:   date,
				Count:  0,
				Amount: zeroAmount,
			}
		}
	}
	return result
}

// buildStatsQuery 构建统计SQL，管理员查全部，普通用户按uid过滤
func buildStatsQuery(tableName, timeCol, amountCol, uidCol string, uid int64, isAdmin bool) string {
	base := fmt.Sprintf(`SELECT DATE(%s) as date, COUNT(*) as count, COALESCE(SUM(%s), 0) as amount FROM %s WHERE %s >= DATE_SUB(CURDATE(), INTERVAL 6 DAY)`,
		timeCol, amountCol, tableName, timeCol)
	if !isAdmin {
		base += fmt.Sprintf(" AND %s = %d", uidCol, uid)
	}
	base += " GROUP BY DATE(" + timeCol + ")"
	return base
}
