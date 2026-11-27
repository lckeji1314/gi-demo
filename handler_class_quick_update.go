package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
)

const (
	classQuickUpdateLimit = 200
	classQuickNameLimit   = 255
	classQuickPriceLimit  = 64
)

var (
	classQuickPricePattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
	errClassQuickNotFound  = errors.New("部分商品不存在，请刷新列表后重试")
)

// Pointer fields distinguish an omitted field from an explicit zero price/status.
type ClassQuickUpdateItem struct {
	Cid    int64   `json:"cid"`
	Name   *string `json:"name,omitempty"`
	Price  *string `json:"price,omitempty"`
	Status *int    `json:"status,omitempty"`
}

type ClassQuickUpdateReq struct {
	Items []ClassQuickUpdateItem `json:"items"`
}

func validateClassQuickUpdate(req *ClassQuickUpdateReq) error {
	if len(req.Items) == 0 || len(req.Items) > classQuickUpdateLimit {
		return fmt.Errorf("每次请选择1至%d个商品", classQuickUpdateLimit)
	}
	seen := make(map[int64]struct{}, len(req.Items))
	for i := range req.Items {
		item := &req.Items[i]
		if item.Cid <= 0 {
			return fmt.Errorf("第%d个商品ID无效", i+1)
		}
		if _, exists := seen[item.Cid]; exists {
			return fmt.Errorf("商品%d重复提交", item.Cid)
		}
		seen[item.Cid] = struct{}{}
		if item.Name == nil && item.Price == nil && item.Status == nil {
			return fmt.Errorf("商品%d没有需要修改的字段", item.Cid)
		}
		if item.Name != nil {
			*item.Name = strings.TrimSpace(*item.Name)
			if *item.Name == "" || utf8.RuneCountInString(*item.Name) > classQuickNameLimit {
				return fmt.Errorf("商品%d的名称须为1至%d个字符", item.Cid, classQuickNameLimit)
			}
		}
		if item.Price != nil {
			*item.Price = strings.TrimSpace(*item.Price)
			// Keep decimal text intact: product prices may use more than two decimals.
			if len(*item.Price) > classQuickPriceLimit || !classQuickPricePattern.MatchString(*item.Price) {
				return fmt.Errorf("商品%d的价格须为非负十进制数字，最多%d个字符", item.Cid, classQuickPriceLimit)
			}
		}
		if item.Status != nil && *item.Status != 0 && *item.Status != 1 {
			return fmt.Errorf("商品%d的状态只能是0或1", item.Cid)
		}
	}
	return nil
}

func quickUpdateClassHandler(w http.ResponseWriter, r *http.Request) {
	var req ClassQuickUpdateReq
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		sendError(w, "参数格式错误，仅支持修改商品名称、价格和状态", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		sendError(w, "参数格式错误", http.StatusBadRequest)
		return
	}
	if err := validateClassQuickUpdate(&req); err != nil {
		sendError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Consistent lock/update order prevents reversed selections from deadlocking.
	sort.Slice(req.Items, func(i, j int) bool { return req.Items[i].Cid < req.Items[j].Cid })
	ids := make([]interface{}, len(req.Items))
	for i, item := range req.Items {
		ids[i] = item.Cid
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var existingIDs []int64
		if err := tx.SelectContext(r.Context(), &existingIDs,
			"SELECT cid FROM lc_study_class WHERE cid IN ("+placeholders+") ORDER BY cid FOR UPDATE", ids...); err != nil {
			return err
		}
		// Check existence separately: MySQL can report zero changed rows for a no-op.
		if len(existingIDs) != len(req.Items) {
			return errClassQuickNotFound
		}
		for _, item := range req.Items {
			fields := make([]string, 0, 3)
			args := make([]interface{}, 0, 4)
			if item.Name != nil {
				fields, args = append(fields, "name = ?"), append(args, *item.Name)
			}
			if item.Price != nil {
				fields, args = append(fields, "price = ?"), append(args, *item.Price)
			}
			if item.Status != nil {
				fields, args = append(fields, "status = ?"), append(args, *item.Status)
			}
			args = append(args, item.Cid)
			if _, err := tx.ExecContext(r.Context(), "UPDATE lc_study_class SET "+strings.Join(fields, ", ")+" WHERE cid = ?", args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errClassQuickNotFound) {
			sendError(w, errClassQuickNotFound.Error(), http.StatusNotFound)
		} else {
			sendError(w, "快捷修改失败，请重试", http.StatusInternalServerError)
		}
		return
	}
	InvalidateClassCache()
	sendSuccess(w, map[string]interface{}{"affected": len(req.Items)}, "修改成功")
}
