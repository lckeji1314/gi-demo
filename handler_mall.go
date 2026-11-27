package main

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
)

// ================================
// 商城配置缓存（永久缓存，更新时手动失效）
// ================================

// mallConfigCache 商城配置永久缓存
// Key 格式："mall_config:{uid}"，每个用户独立缓存
var mallConfigCache = NewRedisJSONCache[string, []byte](RedisDBQueryMall, "mall:config", CacheNoTTL)

// getCachedMallConfig 获取指定用户的缓存配置 JSON
func getCachedMallConfig(uid int64) ([]byte, bool) {
	cacheKey := "mall_config:" + strconv.FormatInt(uid, 10)
	if item := mallConfigCache.Get(cacheKey); item != nil {
		return item.Value(), true
	}
	return nil, false
}

// setCachedMallConfig 设置指定用户的配置缓存（永久）
func setCachedMallConfig(uid int64, data []byte) {
	cacheKey := "mall_config:" + strconv.FormatInt(uid, 10)
	mallConfigCache.Set(cacheKey, data, 0) // 0 = 永久
}

// invalidateMallConfigCache 使指定用户的商城配置缓存失效
func invalidateMallConfigCache(uid int64) {
	cacheKey := "mall_config:" + strconv.FormatInt(uid, 10)
	mallConfigCache.Delete(cacheKey)
}

// ================================
// 工具函数
// ================================

// parseDomainSuffixes 将逗号分隔的域名后缀字符串解析为数组
//
//	输入示例："*.wkxuexi.com,*.wkxuexi.top"
//	输出示例：["*.wkxuexi.com", "*.wkxuexi.top"]
func parseDomainSuffixes(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// ================================
// 商城配置 GET 接口
// ================================

// mallConfigGetHandler 获取商城配置 [GET] /api/mall/config/get
//
//	返回值：
//	  - basic：基本信息（商城名称、公告），存储于 lc_study_user.touristdata JSON
//	  - pay：易支付配置 + 支付通道，存储于 lc_study_user.paydata JSON
//	  - mall_domains：接单商城可用的泛解析域名后缀列表（从配置表 mall_domains 读取，GetConfigFromDB 自带缓存）
//	  - store_domain：当前商城完整域名
func mallConfigGetHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	uid := mustGetUID(r)

	// 优先从永久缓存返回
	if cachedData, ok := getCachedMallConfig(uid); ok {
		w.Header().Set("Content-Type", "application/json;charset=UTF-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"success":true,"data":`))
		w.Write(cachedData)
		w.Write([]byte(`,"message":"success","code":200}`))
		return
	}

	// 缓存未命中，使用 Singleflight 防击穿从数据库查询
	cacheKey := "mall_config:" + strconv.FormatInt(uid, 10)
	v, err, _ := globalSfg.Do(cacheKey, func() (interface{}, error) {
		// 双重检查缓存
		if cachedData, ok := getCachedMallConfig(uid); ok {
			return cachedData, nil
		}

		type userDataRow struct {
			Touristdata string  `db:"touristdata"`
			Paydata     string  `db:"paydata"`
			Storedomain *string `db:"storedomain"`
		}
		var row userDataRow
		err := db.GetContext(ctx, &row,
			"SELECT touristdata, paydata, storedomain FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}

		// 解析 touristdata（基本信息）
		basic := MallBasicInfo{}
		if row.Touristdata != "" {
			if err := json.Unmarshal([]byte(row.Touristdata), &basic); err != nil {
				basic = MallBasicInfo{}
			}
		}

		// 解析 paydata（支付配置）
		pay := MallPayConfig{}
		if row.Paydata != "" {
			if err := json.Unmarshal([]byte(row.Paydata), &pay); err != nil {
				pay = MallPayConfig{}
			}
		}

		// 从配置表读取 mall_domains（GetConfigFromDB 自带缓存，永久有效）
		mallDomainsStr, err := GetConfigFromDB("mall_domains")
		if err != nil || mallDomainsStr == "" {
			mallDomainsStr = ""
		}
		mallDomains := parseDomainSuffixes(mallDomainsStr)

		// 构建响应结构
		storeDomain := ""
		if row.Storedomain != nil {
			storeDomain = *row.Storedomain
		}
		resp := map[string]interface{}{
			"basic":        basic,
			"pay":          pay,
			"mall_domains": mallDomains,
			"store_domain": storeDomain,
		}

		data, err := json.Marshal(resp)
		if err != nil {
			return nil, err
		}
		setCachedMallConfig(uid, data)
		return data, nil
	})

	if err != nil {
		sendError(w, "获取商城配置失败", 500)
		return
	}

	w.Header().Set("Content-Type", "application/json;charset=UTF-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"success":true,"data":`))
	w.Write(v.([]byte))
	w.Write([]byte(`,"message":"success","code":200}`))
}

// ================================
// 商城配置 SAVE 接口
// ================================

// mallConfigSaveHandler 保存商城配置 [POST] /api/mall/config/save
//
//	请求体：
//	  - basic: 基本信息（商城名称、域名、公告），将覆盖 lc_study_user.touristdata JSON
//	  - pay: 易支付配置 + 支付通道，将覆盖 lc_study_user.paydata JSON
//	  - store_domain: 商城完整域名（可选，修改时需检测是否被占用）
func mallConfigSaveHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	uid := mustGetUID(r)

	var req struct {
		Basic       *MallBasicInfo `json:"basic"`
		Pay         *MallPayConfig `json:"pay"`
		StoreDomain string         `json:"store_domain"`
	}

	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		sendError(w, "请求体解析失败", 400)
		return
	}

	// 安全获取默认值
	if req.Basic == nil {
		req.Basic = &MallBasicInfo{}
	}
	if req.Pay == nil {
		req.Pay = &MallPayConfig{}
	}

	// 若修改 store_domain，先检测是否已被其他用户占用
	if req.StoreDomain != "" {
		occupied, err := checkStoreDomainOccupied(ctx, req.StoreDomain, uid)
		if err != nil {
			sendError(w, "域名检测失败", 500)
			return
		}
		if occupied {
			sendError(w, "该商城域名已被其他用户使用，请换一个", 400)
			return
		}
	}

	// 开启事务，原子性更新 touristdata + paydata + storedomain
	err := RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		// 序列化 touristdata
		touristJSON, err := json.Marshal(req.Basic)
		if err != nil {
			return err
		}

		// 序列化 paydata
		payJSON, err := json.Marshal(req.Pay)
		if err != nil {
			return err
		}

		// 更新 touristdata + paydata
		_, err = tx.ExecContext(ctx,
			"UPDATE lc_study_user SET touristdata = ?, paydata = ? WHERE uid = ?",
			string(touristJSON), string(payJSON), uid)
		if err != nil {
			return err
		}

		// 若传入了 store_domain，一并更新；空字符串则清空
		_, err = tx.ExecContext(ctx,
			"UPDATE lc_study_user SET storedomain = ? WHERE uid = ?",
			req.StoreDomain, uid)
		if err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		sendError(w, "保存商城配置失败", 500)
		return
	}

	// 失效当前用户的商城配置缓存（下次 GET 时重新从 DB 读取）
	invalidateMallConfigCache(uid)

	sendSuccess(w, nil, "保存成功")
}

// ================================
// 域名占用检测
// ================================

// checkStoreDomainOccupied 检测商城域名是否被其他用户占用
//
//	excludeUID 参数用于排除自身（更新时不把自己算作"被占用"）
//	返回 true 表示已被占用，false 表示可用
func checkStoreDomainOccupied(ctx context.Context, storeDomain string, excludeUID int64) (bool, error) {
	if storeDomain == "" {
		return false, nil
	}
	var count int
	err := db.GetContext(ctx, &count,
		"SELECT COUNT(*) FROM lc_study_user WHERE storedomain = ? AND uid != ? LIMIT 1",
		storeDomain, excludeUID)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
