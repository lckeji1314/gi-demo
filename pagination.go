package main

import (
	"net/http"
	"strconv"
)

// 注意：本项目数据库为 MySQL 5.7，不支持窗口函数（如 COUNT(*) OVER()）。
// 分页统计总数请保持"先 COUNT 再 SELECT"两次查询的写法。

// GetPageParams getPageParams 统一获取分页参数
// 返回: page, pageSize, offset
func getPageParams(r *http.Request) (int, int, int) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}

	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	if pageSize <= 0 {
		// 尝试兼容 "limit" 或 "size"
		if l := q.Get("limit"); l != "" {
			pageSize, _ = strconv.Atoi(l)
		}
		if s := q.Get("size"); s != "" {
			pageSize, _ = strconv.Atoi(s)
		}
	}
	if pageSize <= 0 {
		pageSize = 20 // 默认 20
	}

	offset := (page - 1) * pageSize
	return page, pageSize, offset
}
