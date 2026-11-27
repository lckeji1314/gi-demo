package main

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"

	"github.com/shopspring/decimal"
)

func cachedUserInfoToMap(cached *CachedUserInfo) map[string]string {
	if cached == nil {
		return nil
	}
	return map[string]string{
		"name":             cached.Name,
		"avatar":           cached.Avatar,
		"roles":            cached.Roles,
		"permissions":      cached.Permissions,
		"active":           strconv.Itoa(cached.Active),
		"user":             "",
		"money":            "",
		"money2":           "",
		"addprice":         cached.Addprice.String(),
		"ip_address":       "",
		"google2fa_secret": "",
		"yqm":              "",
		"yqprice":          "",
		"notice":           "",
		"tuisongtoken":     "",
		"key":              "",
		"tongzhi":          "",
	}
}

// queryUserInfoByUID reads a user profile as map data, with Redis cache and
// singleflight protection against concurrent cache misses.
func queryUserInfoByUID(uid int64) (map[string]string, error) {
	if cached, err := getCachedUserInfo(uid); err == nil {
		return cachedUserInfoToMap(cached), nil
	}

	v, err, _ := globalSfg.Do(fmt.Sprintf("userinfo:%d", uid), func() (interface{}, error) {
		if cached, err := getCachedUserInfo(uid); err == nil {
			return cachedUserInfoToMap(cached), nil
		}

		var profileDB UserProfileDB
		err := db.Get(&profileDB,
			"SELECT name, avatar, roles, permissions, active, "+
				"user, money, money2, addprice, ip_address, "+
				"google2fa_secret, yqm, yqprice, notice, tuisongtoken, `dock_key`, `dock_uid`, tongzhi "+
				"FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}
			return nil, err
		}

		result := map[string]string{}
		if profileDB.Name != nil {
			result["name"] = *profileDB.Name
		}
		if profileDB.Avatar != nil {
			result["avatar"] = *profileDB.Avatar
		}
		if profileDB.Roles != nil {
			result["roles"] = *profileDB.Roles
		}
		if profileDB.Permissions != nil {
			result["permissions"] = *profileDB.Permissions
		}
		if profileDB.Active != nil {
			result["active"] = strconv.FormatInt(*profileDB.Active, 10)
		} else {
			result["active"] = "1"
		}
		if profileDB.User != nil {
			result["user"] = *profileDB.User
		}
		if profileDB.Money != nil {
			result["money"] = *profileDB.Money
		}
		if profileDB.Money2 != nil {
			result["money2"] = *profileDB.Money2
		}
		if profileDB.Addprice != nil {
			result["addprice"] = *profileDB.Addprice
		}
		if profileDB.IpAddress != nil {
			result["ip_address"] = *profileDB.IpAddress
		}
		if profileDB.Google2FaSecret != nil {
			result["google2fa_secret"] = *profileDB.Google2FaSecret
		}
		if profileDB.Yqm != nil {
			result["yqm"] = *profileDB.Yqm
		}
		if profileDB.Yqprice != nil {
			result["yqprice"] = *profileDB.Yqprice
		}
		if profileDB.Notice != nil {
			result["notice"] = *profileDB.Notice
		}
		if profileDB.Tuisongtoken != nil {
			result["tuisongtoken"] = *profileDB.Tuisongtoken
		}
		if profileDB.DockKey != nil {
			result["dock_key"] = *profileDB.DockKey
		}
		if profileDB.DockUid != nil {
			result["dock_uid"] = *profileDB.DockUid
		}
		if profileDB.Tongzhi != nil {
			result["tongzhi"] = *profileDB.Tongzhi
		}

		cached := &CachedUserInfo{}
		if profileDB.Name != nil && *profileDB.Name != "" {
			cached.Name = *profileDB.Name
		}
		if profileDB.Avatar != nil {
			cached.Avatar = *profileDB.Avatar
		}
		if profileDB.Roles != nil {
			cached.Roles = *profileDB.Roles
		}
		if profileDB.Permissions != nil {
			cached.Permissions = *profileDB.Permissions
		}
		if profileDB.Active != nil {
			cached.Active = int(*profileDB.Active)
		} else {
			cached.Active = 1
		}
		if profileDB.Addprice != nil {
			if ap, err := decimal.NewFromString(*profileDB.Addprice); err == nil {
				cached.Addprice = ap
			}
		}
		setCachedUserInfo(uid, cached)

		return result, nil
	})
	if err != nil {
		return nil, err
	}

	switch result := v.(type) {
	case nil:
		return nil, nil
	case map[string]string:
		return result, nil
	case *CachedUserInfo:
		return cachedUserInfoToMap(result), nil
	default:
		return nil, fmt.Errorf("unexpected user info result type %T", v)
	}
}

// getUserMoneyDecimal 获取用户余额（高精度 decimal）
func getUserMoneyDecimal(ctx context.Context, uid int64) (decimal.Decimal, error) {
	var row UserMoneyOnlyRow
	err := db.GetContext(ctx, &row, "SELECT money FROM lc_study_user WHERE uid = ? LIMIT 1", uid)
	if err != nil {
		if err == sql.ErrNoRows {
			return decimal.Zero, nil
		}
		return decimal.Zero, err
	}
	money, err := decimal.NewFromString(strconv.FormatFloat(row.Money, 'f', -1, 64))
	if err != nil {
		return decimal.Zero, nil
	}
	return money, nil
}
