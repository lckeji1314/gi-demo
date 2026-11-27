package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// 高频业务缓存 (货源与加价)
// ================================

// HuoyuanCache 货源配置缓存 (5分钟)
var HuoyuanCache = NewRedisJSONCache[string, *HuoyuanRow](RedisDBConfigTpl, "huoyuan", 5*time.Minute)

// UserAddpriceCache 用户加价倍率缓存 (5分钟)
var UserAddpriceCache = NewRedisJSONCache[int64, float64](RedisDBUserRuntime, "user:addprice", 5*time.Minute)

// GetHuoyuanCached 获取货源配置（带缓存 + Singleflight 防缓存击穿）。
// pt: 平台名称，如 "闪电", "鲸鱼"
func GetHuoyuanCached(ctx context.Context, pt string) (*HuoyuanRow, error) {
	if item := HuoyuanCache.Get(pt); item != nil {
		return item.Value(), nil
	}

	v, err, _ := globalSfg.Do("huoyuan:"+pt, func() (interface{}, error) {
		// 双重检查缓存
		if item := HuoyuanCache.Get(pt); item != nil {
			return item.Value(), nil
		}
		var row HuoyuanRow
		err := db.GetContext(ctx, &row, "SELECT hid, pt, name, url, user, pass, status FROM lc_study_huoyuan WHERE pt = ? AND status = 1 LIMIT 1", pt)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}
		// 解密后再缓存
		if err := DecryptHuoyuanFields(&row); err != nil {
		}
		HuoyuanCache.Set(pt, &row, CacheDefaultTTL)
		if row.Hid != "" {
			HuoyuanCache.Set(row.Hid, &row, CacheDefaultTTL)
		}
		return &row, nil
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	result, ok := v.(*HuoyuanRow)
	if !ok {
		return nil, fmt.Errorf("huoyuan cache returned unexpected type %T", v)
	}
	return result, nil
}

// GetHuoyuanByHidCached 直接通过 hid 获取货源配置（带缓存 + Singleflight 防缓存击穿）。
// hid: 货源 ID，直接基于 hid 查询并缓存，一步到位，不再先查 pt 再查缓存
func GetHuoyuanByHidCached(ctx context.Context, hid string) (*HuoyuanRow, error) {
	if hid == "" {
		return nil, nil
	}
	if item := HuoyuanCache.Get(hid); item != nil {
		return item.Value(), nil
	}

	v, err, _ := globalSfg.Do("huoyuanbyhid:"+hid, func() (interface{}, error) {
		if item := HuoyuanCache.Get(hid); item != nil {
			return item.Value(), nil
		}
		var row HuoyuanRow
		err := db.GetContext(ctx, &row, "SELECT hid, pt, name, url, user, pass, status FROM lc_study_huoyuan WHERE hid = ? AND status = 1 LIMIT 1", hid)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}
		// 解密后再缓存，同时以 hid 和 pt 为 key
		if err := DecryptHuoyuanFields(&row); err != nil {
		}
		HuoyuanCache.Set(hid, &row, CacheDefaultTTL)
		if row.Pt != "" {
			HuoyuanCache.Set(row.Pt, &row, CacheDefaultTTL)
		}
		return &row, nil
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	result, ok := v.(*HuoyuanRow)
	if !ok {
		return nil, fmt.Errorf("huoyuan cache returned unexpected type %T", v)
	}
	return result, nil
}

// GetUserAddpriceCached 获取用户加价倍率（带缓存 + Singleflight 防缓存击穿）。
func GetUserAddpriceCached(ctx context.Context, uid int64) (float64, error) {
	if item := UserAddpriceCache.Get(uid); item != nil {
		return item.Value(), nil
	}

	v, err, _ := globalSfg.Do(fmt.Sprintf("useraddprice:%d", uid), func() (interface{}, error) {
		if item := UserAddpriceCache.Get(uid); item != nil {
			return item.Value(), nil
		}
		var addprice *float64
		err := db.QueryRowContext(ctx, "SELECT addprice FROM lc_study_user WHERE uid = ? LIMIT 1", uid).Scan(&addprice)
		if err != nil || addprice == nil {
			return 1.0, nil // 默认 1.0 倍
		}
		UserAddpriceCache.Set(uid, *addprice, CacheDefaultTTL)
		return *addprice, nil
	})
	if err != nil {
		return 1.0, err
	}
	return v.(float64), nil
}
