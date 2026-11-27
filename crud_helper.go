package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	json "github.com/json-iterator/go"
)

// ParseJSONAndValidate 统一解析 JSON + validator 校验。
// handler 只关心业务字段，避免到处重复 io.ReadAll/json.Unmarshal/validate.Struct。
func ParseJSONAndValidate(r *http.Request, dst interface{}) error {
	if r == nil || r.Body == nil {
		return fmt.Errorf("参数解析失败")
	}
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("参数解析失败")
	}
	if err := validate.Struct(dst); err != nil {
		return fmt.Errorf("参数校验失败，请检查输入")
	}
	return nil
}

func sendParseValidateError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		msg = "参数错误"
	}
	sendError(w, msg, 400)
	return true
}

func ExecAndInvalidateCache(ctx context.Context, query string, args []interface{}, invalidators ...func()) (sql.Result, error) {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	for _, invalidate := range invalidators {
		if invalidate != nil {
			invalidate()
		}
	}
	return res, nil
}

func cacheInvalidator(keys ...string) func() {
	return func() {
		for _, key := range keys {
			InvalidateListCache(key)
		}
	}
}

func IntSliceToArgs(ids []int) []interface{} {
	args := make([]interface{}, len(ids))
	for i, v := range ids {
		args[i] = v
	}
	return args
}

func Int64SliceToArgs(ids []int64) []interface{} {
	args := make([]interface{}, len(ids))
	for i, v := range ids {
		args[i] = v
	}
	return args
}

func StringSliceToArgs(values []string) []interface{} {
	args := make([]interface{}, len(values))
	for i, v := range values {
		args[i] = v
	}
	return args
}

func SQLPlaceholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", count), ",")
}
