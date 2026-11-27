package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ================================
// Class 缓存（全量缓存，支持按 cid/name/status/fenlei 查询）
// ================================

// ClassCacheItem 单条 Class 缓存结构（完整字段）
type ClassCacheItem struct {
	Cid           int64   `json:"cid"`
	Sort          float64 `json:"sort"`
	Name          string  `json:"name"`
	Getnoun       string  `json:"getnoun"`
	Noun          string  `json:"noun"`
	Price         string  `json:"price"`
	Queryplat     string  `json:"queryplat"`
	Docking       string  `json:"docking"`
	Yunsuan       string  `json:"yunsuan"`
	Content       string  `json:"content"`
	Addtime       string  `json:"addtime"`
	Status        int     `json:"status"`
	Fenlei        string  `json:"fenlei"`
	Remarks       string  `json:"remarks"`
	Nochake       int     `json:"nochake"`
	CanModifyPwd  int     `json:"can_modify_pwd"`
	CanViewLog    int     `json:"can_view_log"`
	CanPauseOrder int     `json:"can_pause_order"`
	SetCycle      int     `json:"set_cycle"`
	SetScore      int     `json:"set_score"`
	SetDuration   int     `json:"set_duration"`
}

// ClassCache 全量 Class 缓存（TTL 10分钟）——按 cid 单条存取，供 GetClassByCid 使用
var ClassCache = NewRedisJSONCache[string, *ClassCacheItem](RedisDBCatalog, "class", 10*time.Minute)

// ClassListCache 整包列表缓存：把全量 Class 组装成一条按 sort 降序排好的切片，存进单个 key。
// GetAllClasses / QueryClassesFromCache 只需一次 GET 即可拿到全量数据，避免每次调用都对
// Redis 做全量 SCAN + MGET 再在 Go 侧过滤。重建缓存（loadClassCacheInner）时同步刷新。
var ClassListCache = NewRedisJSONCache[string, []*ClassCacheItem](RedisDBCatalog, "class_all", 10*time.Minute)

// classListCacheKey 整包列表在 ClassListCache 中的固定 key
const classListCacheKey = "all"

// loadClassCache 从数据库全量加载 Class 缓存。
// 用 singleflight 包裹：缓存整批 key TTL 相同会同时过期，过期瞬间的并发请求若各自
// 触发一次全表 SELECT + 全量 Redis 重写，会形成缓存击穿/雪崩；Redis 故障时更会让每个
// 请求都 miss→全表重载。singleflight 保证同一时刻只有一次真正重载，其余复用其结果。
func loadClassCache() error {
	_, err, _ := globalSfg.Do("class:reload", func() (interface{}, error) {
		return nil, loadClassCacheInner()
	})
	return err
}

// loadClassCacheInner 实际的全量重建逻辑（先写新数据、再删除多余旧 key，消除空窗）。
func loadClassCacheInner() error {
	ctx := context.Background()

	type classDBRow struct {
		Cid           int64   `db:"cid"`
		Sort          float64 `db:"sort"`
		Name          *string `db:"name"`
		Getnoun       *string `db:"getnoun"`
		Noun          *string `db:"noun"`
		Price         *string `db:"price"`
		Queryplat     *string `db:"queryplat"`
		Docking       *string `db:"docking"`
		Yunsuan       *string `db:"yunsuan"`
		Content       *string `db:"content"`
		Addtime       *string `db:"addtime"`
		Status        int     `db:"status"`
		Fenlei        *string `db:"fenlei"`
		Remarks       *string `db:"remarks"`
		Nochake       int     `db:"nochake"`
		CanModifyPwd  int     `db:"can_modify_pwd"`
		CanViewLog    int     `db:"can_view_log"`
		CanPauseOrder int     `db:"can_pause_order"`
		SetCycle      int     `db:"set_cycle"`
		SetScore      int     `db:"set_score"`
		SetDuration   int     `db:"set_duration"`
	}

	var rows []classDBRow
	query := `SELECT cid, sort, name, getnoun, noun, price, queryplat, docking,
		yunsuan, content, addtime, status, fenlei, remarks, nochake,
		can_modify_pwd, can_view_log, can_pause_order, set_cycle, set_score, set_duration
		FROM lc_study_class ORDER BY sort DESC`
	if err := db.SelectContext(ctx, &rows, query); err != nil {
		return fmt.Errorf("加载Class缓存失败: %w", err)
	}

	// 重建策略：先写新数据、再删除本次不存在的旧 key（差集），避免"先 DeleteAll 再逐条
	// Set"期间出现的空窗——空窗期其他请求会看到空缓存又触发一次 loadClassCache，形成踩踏。
	oldKeys := ClassCache.Items()
	newKeys := make(map[string]struct{}, len(rows))
	list := make([]*ClassCacheItem, 0, len(rows)) // 整包列表，rows 已按 sort DESC 排序

	for _, r := range rows {
		item := &ClassCacheItem{
			Cid:           r.Cid,
			Sort:          r.Sort,
			Status:        r.Status,
			Nochake:       r.Nochake,
			CanModifyPwd:  r.CanModifyPwd,
			CanViewLog:    r.CanViewLog,
			CanPauseOrder: r.CanPauseOrder,
			SetCycle:      r.SetCycle,
			SetScore:      r.SetScore,
			SetDuration:   r.SetDuration,
		}
		if r.Name != nil {
			item.Name = *r.Name
		}
		if r.Getnoun != nil {
			item.Getnoun = *r.Getnoun
		}
		if r.Noun != nil {
			item.Noun = *r.Noun
		}
		if r.Price != nil {
			item.Price = *r.Price
		}
		if r.Queryplat != nil {
			item.Queryplat = *r.Queryplat
		}
		if r.Docking != nil {
			item.Docking = *r.Docking
		}
		if r.Yunsuan != nil {
			item.Yunsuan = *r.Yunsuan
		}
		if r.Content != nil {
			item.Content = *r.Content
		}
		if r.Addtime != nil {
			item.Addtime = *r.Addtime
		}
		if r.Fenlei != nil {
			item.Fenlei = *r.Fenlei
		}
		if r.Remarks != nil {
			item.Remarks = *r.Remarks
		}

		cacheKey := fmt.Sprintf("%d", r.Cid)
		ClassCache.Set(cacheKey, item, CacheDefaultTTL)
		newKeys[cacheKey] = struct{}{}
		list = append(list, item)
	}

	// 删除本次已不存在的旧 key（数据库里被删掉的 class）。新数据已先行写入，
	// 全程无空窗；此处只清理差集，不会影响命中。
	for oldKey := range oldKeys {
		if _, ok := newKeys[oldKey]; !ok {
			ClassCache.Delete(oldKey)
		}
	}

	// 同步刷新整包列表缓存（list 在上方主循环中已按 rows 顺序即 sort DESC 收集完毕）。
	ClassListCache.Set(classListCacheKey, list, CacheDefaultTTL)

	return nil
}

// getClassListCached 返回整包列表缓存；缺失时触发一次重建后再读。
// 返回的切片由缓存反序列化而来，为独立副本，调用方可安全读取。
func getClassListCached() []*ClassCacheItem {
	if item := ClassListCache.Get(classListCacheKey); item != nil {
		return item.Value()
	}
	if err := loadClassCache(); err != nil {
		return nil
	}
	if item := ClassListCache.Get(classListCacheKey); item != nil {
		return item.Value()
	}
	return nil
}

// GetClassByCid 根据 cid 获取 Class 信息（走缓存）
func GetClassByCid(cid int64) (*ClassCacheItem, bool) {
	if cid <= 0 {
		return nil, false
	}
	if item := ClassCache.Get(fmt.Sprintf("%d", cid)); item != nil {
		return item.Value(), true
	}
	if err := loadClassCache(); err != nil {
		return nil, false
	}
	if item := ClassCache.Get(fmt.Sprintf("%d", cid)); item != nil {
		return item.Value(), true
	}
	return nil, false
}

// GetAllClasses 获取所有 Class（从整包列表缓存单 key 读取，已按 sort 降序）
func GetAllClasses() []*ClassCacheItem {
	return getClassListCached()
}

// QueryClassesFromCache 支持 cid精确/name模糊/status精确/fenlei精确/addtime范围/content模糊 的组合查询
// cid > 0 时精确匹配 cid；name 非空时模糊匹配 name；status >= 0 时精确匹配 status；fenlei 非空时精确匹配 fenlei
// addtimeAfter 非空时按 addtime 过滤（格式：2006-01-02 15:04:05）；content 非空时模糊匹配 content
func QueryClassesFromCache(cid int64, name string, status int, fenlei string, addtimeAfter string, content string) []*ClassCacheItem {
	items := getClassListCached()

	useCid := cid > 0
	useName := name != ""
	useStatus := status >= 0
	useFenlei := fenlei != ""
	useAddtime := addtimeAfter != ""
	useContent := content != ""

	result := make([]*ClassCacheItem, 0, len(items))
	for _, item := range items {
		if useCid && item.Cid != cid {
			continue
		}
		if useName && !strings.Contains(item.Name, name) {
			continue
		}
		if useStatus && item.Status != status {
			continue
		}
		if useFenlei && item.Fenlei != fenlei {
			continue
		}
		if useAddtime && item.Addtime < addtimeAfter {
			continue
		}
		if useContent && !strings.Contains(item.Content, content) && !strings.Contains(item.Name, content) {
			continue
		}

		result = append(result, item)
	}

	sort.SliceStable(result, func(i, j int) bool {
		return result[i].Sort > result[j].Sort
	})
	return result
}

// RefreshClassCache 删除并重新加载 Class 全量缓存
func RefreshClassCache() error {
	return loadClassCache()
}

// InvalidateClassCache 使 Class 缓存失效（新增/修改/删除后调用，重建缓存）。
// 无需先 DeleteAll：loadClassCache 内部已是"先写新数据、再删除差集"，会自动清理
// 数据库中已删除的 class，且全程无空窗。
func InvalidateClassCache() error {
	return loadClassCache()
}
