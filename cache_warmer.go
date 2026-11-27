package main

import (
	"context"
	json "github.com/json-iterator/go"
	"log"
	"sync"
	"time"
)

// ================================
// 缓存预热机制
// 服务启动时主动加载高频数据到内存，减少冷启动的缓存穿透
// ================================

// cacheWarmerMutex 确保预热操作只执行一次
var cacheWarmerMutex sync.Once

// WarmAllCaches 启动时执行所有缓存预热（幂等，仅执行一次）
// 分批执行，避免数据库压力过大
func WarmAllCaches() {
	cacheWarmerMutex.Do(func() {
		log.Println("[CacheWarmer] 开始缓存预热...")
		start := time.Now()

		// 第一批：核心配置（并发数：5）
		batch1 := []func(){
			warmConfigCache,
			warmClassCache,
			warmMenuCache,
			warmDictDataCache,
			warmAPITemplateCache,
		}
		executeBatch(batch1, "核心配置")

		// 第二批：业务配置（并发数：4）
		batch2 := []func(){
			warmHuoyuanCache,
			warmCopSchoolCache,
			warmGradeListCache,
			warmCategoryListCache,
		}
		executeBatch(batch2, "业务配置")

		// 第三批：商城及打卡配置（并发数：3）
		batch3 := []func(){
			warmMallDomainsConfig,
			warmMallBasicConfig,
			warmCopConfig,
		}
		executeBatch(batch3, "商城配置")

		log.Printf("[CacheWarmer] 缓存预热完成，耗时: %v", time.Since(start))
	})
}

// executeBatch 分批执行预热任务
func executeBatch(tasks []func(), batchName string) {
	var wg sync.WaitGroup
	wg.Add(len(tasks))
	for _, task := range tasks {
		go func(t func()) {
			defer wg.Done()
			t()
		}(task)
	}
	wg.Wait()
	log.Printf("[CacheWarmer] %s批次完成", batchName)
}

// ================================
// 各缓存预热实现
// ================================

// warmConfigCache 预热系统配置缓存
// 预加载所有配置项到 configCache，避免首次访问时缓存穿透
func warmConfigCache() {
	ctx := context.Background()
	type configRow struct {
		ConfigKey   string `db:"config_key"`
		ConfigValue string `db:"config_value"`
	}

	var configs []configRow
	if err := db.SelectContext(ctx, &configs, "SELECT config_key, config_value FROM lc_study_config"); err != nil {
		log.Printf("[CacheWarmer] 预热配置缓存失败: %v", err)
		return
	}

	for _, cfg := range configs {
		setCachedConfig(cfg.ConfigKey, cfg.ConfigValue)
	}
	log.Printf("[CacheWarmer] 预热配置缓存完成，共 %d 项", len(configs))
}

// warmClassCache 预热 Class 全量缓存
// 通过 WarmAllCaches() 统一调用，避免重复加载
func warmClassCache() {
	if err := loadClassCache(); err != nil {
		log.Printf("[CacheWarmer] 预热 Class 缓存失败: %v", err)
		return
	}
	log.Println("[CacheWarmer] 预热 Class 缓存完成")
}

// warmMenuCache 预热菜单树缓存
// 加载完整菜单树到 MenuCache，供所有用户路由使用
func warmMenuCache() {
	roots, err := LoadMenuTreeFromDB()
	if err != nil {
		log.Printf("[CacheWarmer] 预热菜单缓存失败: %v", err)
		return
	}

	for _, root := range roots {
		sortMenuChildrenPtr(root)
	}
	MenuCache.Set("menu_tree", roots, CacheNoTTL)
	log.Printf("[CacheWarmer] 预热菜单缓存完成，共 %d 个菜单项", len(roots))
}

// warmDictDataCache 预热字典数据缓存
// 直接调用已有的 queryDictDataFromDB，利用其自身的 Redis 永久缓存机制
func warmDictDataCache() {
	// 调用已有的字典查询函数，它会自己管理缓存
	data, err := queryDictDataFromDB()
	if err != nil {
		log.Printf("[CacheWarmer] 预热字典缓存失败: %v", err)
		return
	}
	count := 0
	for _, opts := range data {
		count += len(opts)
	}
	log.Printf("[CacheWarmer] 预热字典缓存完成，共 %d 个字典类型", len(data))
	_ = count
}

// warmAPITemplateCache 预热 API 模板缓存
// 预加载高频使用的 API 模板
func warmAPITemplateCache() {
	ctx := context.Background()
	type templateRow struct {
		ID          int64   `db:"id"`
		Hid         *string `db:"hid"`
		Action      *string `db:"action"`
		Method      *string `db:"method"`
		Path        *string `db:"path"`
		Encode      *string `db:"encode"`
		ParamsJSON  *string `db:"params_json"`
		HeadersJSON *string `db:"headers_json"`
		RespMapJSON *string `db:"resp_map_json"`
		SuccessRule *string `db:"success_rule"`
		TimeoutMs   *int    `db:"timeout_ms"`
		Retry       *int    `db:"retry"`
		Enabled     *bool   `db:"enabled"`
	}

	var templates []templateRow
	query := `
		SELECT id, hid, action, method, path, encode,
		params_json, headers_json, resp_map_json, success_rule,
		timeout_ms, retry, enabled
		FROM lc_study_wk_api_tpl
		WHERE enabled = 1
		ORDER BY id DESC
		LIMIT 500`

	if err := db.SelectContext(ctx, &templates, query); err != nil {
		log.Printf("[CacheWarmer] 预热 API 模板缓存失败: %v", err)
		return
	}

	for _, t := range templates {
		if t.Hid == nil || t.Action == nil {
			continue
		}
		cacheKey := *t.Hid + "_" + *t.Action
		tpl := &ApiTemplate{
			ID:          t.ID,
			Pt:          t.Hid,
			Action:      t.Action,
			Method:      t.Method,
			Path:        t.Path,
			Encode:      t.Encode,
			ParamsJSON:  t.ParamsJSON,
			HeadersJSON: t.HeadersJSON,
			RespMapJSON: t.RespMapJSON,
			SuccessRule: t.SuccessRule,
			TimeoutMs:   t.TimeoutMs,
			Retry:       t.Retry,
			Enabled:     t.Enabled,
		}
		tplCopy := *tpl
		tplCache.Set(cacheKey, &tplCopy, CacheDefaultTTL)
	}

	log.Printf("[CacheWarmer] 预热 API 模板缓存完成，共 %d 个模板", len(templates))
}

// warmHuoyuanCache 预热货源配置缓存
// 预加载所有启用的货源配置到 HuoyuanCache
func warmHuoyuanCache() {
	ctx := context.Background()

	var rows []HuoyuanRow
	if err := db.SelectContext(ctx, &rows, "SELECT hid, pt, name, url, user, pass FROM lc_study_huoyuan WHERE status = 1"); err != nil {
		log.Printf("[CacheWarmer] 预热货源缓存失败: %v", err)
		return
	}

	for _, r := range rows {
		if r.Hid == "" || r.Pt == "" {
			continue
		}
		// 先解密再缓存
		decrypted := r
		if err := DecryptHuoyuanFields(&decrypted); err != nil {
			log.Printf("[CacheWarmer] 预热时解密货源失败 [hid=%s, pt=%s]: %v，缓存密文", r.Hid, r.Pt, err)
		}
		HuoyuanCache.Set(r.Pt, &decrypted, CacheDefaultTTL)
		HuoyuanCache.Set(r.Hid, &decrypted, CacheDefaultTTL)
	}

	log.Printf("[CacheWarmer] 预热货源缓存完成，共 %d 个货源配置", len(rows))
}

// warmCopSchoolCache 预热 COP 学校列表缓存
// 预加载高频省份的学校列表
func warmCopSchoolCache() {
	ctx := context.Background()

	_, err := getXXYSchoolList(ctx)
	if err != nil {
		log.Printf("[CacheWarmer] 预热 COP 学校缓存失败: %v", err)
		return
	}

	log.Printf("[CacheWarmer] 预热 COP 学校缓存完成")
}

// warmGradeListCache 预热等级列表缓存
// 预加载所有启用的等级配置
func warmGradeListCache() {
	ctx := context.Background()
	type gradeRow struct {
		ID       *int64   `db:"id"`
		Addprice *float64 `db:"addprice"`
		Sort     *int64   `db:"sort"`
		Name     *string  `db:"name"`
		Money    *float64 `db:"money"`
		Addkf    *int     `db:"addkf"`
		Xgkf     *int     `db:"xgkf"`
		Status   *int     `db:"status"`
	}

	var grades []gradeRow
	if err := db.SelectContext(ctx, &grades, "SELECT id, addprice, sort, name, money, addkf, xgkf, status FROM lc_study_grade WHERE status = 1 ORDER BY sort ASC"); err != nil {
		log.Printf("[CacheWarmer] 预热等级列表缓存失败: %v", err)
		return
	}

	records := make([]map[string]interface{}, 0, len(grades))
	for _, g := range grades {
		item := map[string]interface{}{}
		if g.ID != nil {
			item["id"] = *g.ID
		}
		if g.Addprice != nil {
			item["addprice"] = *g.Addprice
		}
		if g.Sort != nil {
			item["sort"] = *g.Sort
		}
		if g.Name != nil {
			item["name"] = *g.Name
		}
		if g.Money != nil {
			item["money"] = *g.Money
		}
		if g.Addkf != nil {
			item["addkf"] = *g.Addkf
		}
		if g.Xgkf != nil {
			item["xgkf"] = *g.Xgkf
		}
		records = append(records, item)
	}

	setCachedList("grade_list", records)
	log.Printf("[CacheWarmer] 预热等级列表缓存完成，共 %d 个等级", len(grades))
}

// warmCategoryListCache 预热分类列表缓存
// 预加载所有启用的分类
func warmCategoryListCache() {
	ctx := context.Background()
	type categoryRow struct {
		ID     *int64  `db:"id"`
		Sort   *int64  `db:"sort"`
		Name   *string `db:"name"`
		Status *int64  `db:"status"`
	}

	var categories []categoryRow
	if err := db.SelectContext(ctx, &categories, "SELECT id, sort, name, status FROM lc_study_category WHERE status = 1 ORDER BY sort DESC"); err != nil {
		log.Printf("[CacheWarmer] 预热分类列表缓存失败: %v", err)
		return
	}

	records := make([]map[string]interface{}, 0, len(categories))
	for _, c := range categories {
		item := map[string]interface{}{}
		if c.ID != nil {
			item["id"] = *c.ID
		}
		if c.Sort != nil {
			item["sort"] = int(*c.Sort)
		}
		if c.Name != nil {
			item["name"] = *c.Name
		}
		item["status"] = 1
		records = append(records, item)
	}

	setCachedList("category_list", records)
	log.Printf("[CacheWarmer] 预热分类列表缓存完成，共 %d 个分类", len(categories))
}

// warmMallDomainsConfig 预热商城域名配置
// 预加载商城域名后缀列表
func warmMallDomainsConfig() {
	mallDomainsStr, err := GetConfigFromDB("mall_domains")
	if err != nil || mallDomainsStr == "" {
		return
	}

	// 缓存域名配置
	setCachedConfig("mall_domains", mallDomainsStr)
	log.Println("[CacheWarmer] 预热商城域名配置完成")
}

// ScheduleCacheRefresh 定时刷新缓存（与 sync_scheduler 配合）
// 建议每小时执行一次增量刷新
func ScheduleCacheRefresh() {
	// 异步刷新配置缓存
	go func() {
		warmConfigCache()
	}()

	// 异步刷新 Class 缓存
	go func() {
		if err := InvalidateClassCache(); err != nil {
			log.Printf("[CacheWarmer] 定时刷新 Class 缓存失败: %v", err)
		}
	}()

	// 异步刷新货源缓存
	go func() {
		warmHuoyuanCache()
	}()

	// 异步刷新菜单缓存
	go func() {
		invalidateMenuCache()
		warmMenuCache()
	}()

	// 异步刷新字典缓存
	go func() {
		warmDictDataCache()
	}()

	// 异步刷新 COP 缓存
	go func() {
		warmCopConfig()
	}()

	// 异步刷新 COP 学校缓存
	go func() {
		warmCopSchoolCache()
	}()

	// 异步刷新等级和分类缓存
	go func() {
		warmGradeListCache()
	}()

	go func() {
		warmCategoryListCache()
	}()

	log.Println("[CacheWarmer] 定时缓存刷新已触发")
}

// ================================
// 更多缓存预热函数
// ================================

// warmMallBasicConfig 预热商城基础配置
// 预加载商城公告等基础配置
func warmMallBasicConfig() {
	// 商城基础配置已通过 GetConfigFromDB 预热，无需额外处理
	// 此函数可扩展：预加载热门用户的商城配置到 mallConfigCache
	ctx := context.Background()

	// 预热最近登录的用户商城配置（限制 20 个）
	type uidRow struct {
		Uid int64 `db:"uid"`
	}
	var uids []uidRow
	if err := db.SelectContext(ctx, &uids, `
		SELECT DISTINCT u.uid
		FROM lc_study_user u
		INNER JOIN (
			SELECT uid
			FROM lc_study_logs
			WHERE operation_time >= DATE_SUB(NOW(), INTERVAL 30 DAY)
			GROUP BY uid
			ORDER BY MAX(operation_time) DESC
			LIMIT 20
		) recent ON recent.uid = u.uid`); err != nil {
		return
	}

	for _, u := range uids {
		type userDataRow struct {
			Touristdata string  `db:"touristdata"`
			Paydata     string  `db:"paydata"`
			Storedomain *string `db:"storedomain"`
		}
		var row userDataRow
		if err := db.GetContext(ctx, &row,
			"SELECT touristdata, paydata, storedomain FROM lc_study_user WHERE uid = ?", u.Uid); err != nil {
			continue
		}

		basic := MallBasicInfo{}
		if row.Touristdata != "" {
			_ = json.Unmarshal([]byte(row.Touristdata), &basic)
		}
		pay := MallPayConfig{}
		if row.Paydata != "" {
			_ = json.Unmarshal([]byte(row.Paydata), &pay)
		}
		storeDomain := ""
		if row.Storedomain != nil {
			storeDomain = *row.Storedomain
		}
		mallDomainsStr, _ := GetConfigFromDB("mall_domains")
		mallDomains := parseDomainSuffixes(mallDomainsStr)

		resp := map[string]interface{}{
			"basic":        basic,
			"pay":          pay,
			"mall_domains": mallDomains,
			"store_domain": storeDomain,
		}

		data, _ := json.Marshal(resp)
		setCachedMallConfig(u.Uid, data)
	}

	log.Printf("[CacheWarmer] 预热商城基础配置完成，共 %d 个用户", len(uids))
}

// warmCopConfig 预热 COP 配置缓存
// 预加载 COP 统一配置
func warmCopConfig() {
	ctx := context.Background()
	type copConfigRow struct {
		ConfigKey   string  `db:"config_key"`
		ConfigValue *string `db:"config_value"`
	}

	var configs []copConfigRow
	if err := db.SelectContext(ctx, &configs,
		"SELECT config_key, config_value FROM lc_study_config WHERE config_key LIKE 'cop_%'"); err != nil {
		log.Printf("[CacheWarmer] 预热 COP 配置缓存失败: %v", err)
		return
	}

	for _, cfg := range configs {
		if cfg.ConfigValue != nil {
			setCachedConfig(cfg.ConfigKey, *cfg.ConfigValue)
		}
	}

	log.Printf("[CacheWarmer] 预热 COP 配置缓存完成，共 %d 项", len(configs))
}
