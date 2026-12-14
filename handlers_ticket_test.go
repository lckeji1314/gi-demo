package main

import (
	"context"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

func TestTicketListOrderDetailsAndAccessScope(t *testing.T) {
	for _, tc := range []struct {
		name    string
		role    string
		isAdmin bool
	}{
		{name: "owner", role: "role_user"},
		{name: "admin", role: "role_admin", isAdmin: true},
		{name: "similar admin role", role: "role_admin_readonly"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			previousCache := UserCache
			UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "ticket-list-test", time.Minute)
			t.Cleanup(func() { UserCache = previousCache })
			mock.ExpectQuery("SELECT name, avatar, roles, permissions, active, .* FROM lc_study_user WHERE uid = \\? LIMIT 1").
				WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(tc.role))

			filters := "1=1"
			args := []driver.Value{}
			// 货源必须为正整数且与订单一致，空值、默认 0 和其他货源均不能撞号关联。
			join := "o.oid = t.order_id AND t.platform > 0 AND o.hid = t.platform"
			if !tc.isAdmin {
				filters += " AND t.uid = ?"
				args = append(args, int64(2))
				join += " AND o.uid = t.uid"
			}
			filters += " AND t.status = ? AND (t.title LIKE ? OR t.order_id LIKE ? OR t.super_order_id LIKE ? OR t.content LIKE ?)"
			args = append(args, "0", "%feedback%", "%feedback%", "%feedback%", "%feedback%")
			mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*) FROM lc_study_tickets t WHERE " + filters)).
				WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(14))

			query := `SELECT .*` + regexp.QuoteMeta("COALESCE(o.status, '') AS order_status, COALESCE(o.remarks, '') AS remarks, o.oid IS NOT NULL AS order_exists,") + ` .*` + regexp.QuoteMeta("FROM lc_study_tickets t LEFT JOIN lc_study_order o ON "+join+" WHERE "+filters+" ORDER BY t.created_at DESC LIMIT ? OFFSET ?") + `$`
			rows := sqlmock.NewRows([]string{"id", "uid", "order_id", "super_order_id", "account", "password", "course_name", "order_status", "remarks", "order_exists", "title", "content", "answer", "status", "created_at"}).
				AddRow("ticket-own", "2", "order-own", "remote-own", "student", "course-secret", "高等数学", "进行中", "章节已完成 8/12\n考试尚未开放", true, "进度反馈", "反馈内容", "", 0, "2026-10-25 10:00:00").
				AddRow("ticket-deleted", "2", "order-deleted", "remote-deleted", "", "", "", "", "", false, "订单已删除", "反馈内容", "", 0, "2026-10-25 09:00:00").
				AddRow("ticket-sports", "2", "sports-remote", "", "", "", "", "", "", false, "体育反馈", "反馈内容", "", 0, "2026-10-25 08:00:00")
			// 普通用户即使提交了其他用户订单的工单，也不能借此取得订单凭证。
			otherAccount, otherPassword, otherCourse := "", "", ""
			otherStatus, otherRemarks := "", ""
			if tc.isAdmin {
				otherAccount, otherPassword, otherCourse = "other-student", "other-secret", "大学英语"
				otherStatus, otherRemarks = "已退款", "管理员已处理退款"
			}
			rows.AddRow("ticket-other", "2", "order-other", "remote-other", otherAccount, otherPassword, otherCourse, otherStatus, otherRemarks, tc.isAdmin, "其他订单", "反馈内容", "", 0, "2026-10-25 07:00:00")
			rows.AddRow("ticket-zero-platform", "2", "order-zero-source", "", "", "", "", "", "", false, "默认来源", "反馈内容", "", 0, "2026-10-25 06:00:00")
			rows.AddRow("ticket-wrong-source", "2", "order-wrong-source", "", "", "", "", "", "", false, "来源不匹配", "反馈内容", "", 0, "2026-10-25 05:00:00")
			mock.ExpectQuery(query).WithArgs(append(args, 10, 10)...).WillReturnRows(rows)

			r := httptest.NewRequest(http.MethodGet, "/api/extras/tickets/list?page=2&pageSize=10&status=0&keyword=feedback", nil)
			r = r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
			w := httptest.NewRecorder()
			getTicketListHandler(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("list request failed: %s", w.Body.String())
			}
			var response struct {
				Success bool `json:"success"`
				Data    struct {
					Records  []TicketItem `json:"records"`
					Total    int          `json:"total"`
					Page     int          `json:"page"`
					PageSize int          `json:"pageSize"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if !response.Success || response.Data.Total != 14 || response.Data.Page != 2 || response.Data.PageSize != 10 || len(response.Data.Records) != 6 {
				t.Fatalf("ticket list or pagination changed: %s", w.Body.String())
			}
			for _, record := range gjson.GetBytes(w.Body.Bytes(), "data.records").Array() {
				if record.Get("platform_name").Exists() {
					t.Fatal("ticket response still contains platform_name")
				}
				if !tc.isAdmin && (record.Get("uid").Exists() || record.Get("super_order_id").Exists()) {
					t.Fatal("non-admin response exposes uid or super_order_id")
				}
				if tc.isAdmin && record.Get("uid").String() != "2" {
					t.Fatal("admin response lost the ticket owner UID")
				}
				if tc.isAdmin {
					expectedSources := map[string]string{"ticket-own": "remote-own", "ticket-deleted": "remote-deleted", "ticket-other": "remote-other"}
					if expected, ok := expectedSources[record.Get("id").String()]; ok && record.Get("super_order_id").String() != expected {
						t.Fatal("admin response lost a non-empty upstream order ID")
					}
				}
				// 未匹配订单的展示字段仍返回空字符串。
				for _, field := range []string{"account", "password", "course_name", "order_status", "remarks"} {
					value := record.Get(field)
					if !value.Exists() || value.Type != gjson.String {
						t.Fatalf("ticket response is missing string field %s", field)
					}
				}
				if exists := record.Get("order_exists"); exists.Type != gjson.True && exists.Type != gjson.False {
					t.Fatal("ticket response is missing boolean order_exists")
				}
			}
			own := response.Data.Records[0]
			if own.Account != "student" || own.Password != "course-secret" || own.CourseName != "高等数学" || own.OrderStatus != "进行中" || own.Remarks != "章节已完成 8/12\n考试尚未开放" || !own.OrderExists {
				t.Fatalf("order details missing: %+v", own)
			}
			if own.Status != 0 {
				t.Fatal("order status overwrote the ticket reply status")
			}
			for _, index := range []int{1, 2, 4, 5} {
				item := response.Data.Records[index]
				if item.Account != "" || item.Password != "" || item.CourseName != "" || item.OrderStatus != "" || item.Remarks != "" || item.OrderExists {
					t.Fatalf("unmatched ticket acquired order details: %+v", item)
				}
			}
			other := response.Data.Records[3]
			if other.Account != otherAccount || other.Password != otherPassword || other.OrderStatus != otherStatus || other.Remarks != otherRemarks || other.OrderExists != tc.isAdmin {
				t.Fatalf("unexpected order credential visibility: %+v", other)
			}
			for _, item := range response.Data.Records {
				if !tc.isAdmin && (item.UID != "" || item.SuperOrderID != "") {
					t.Fatal("non-admin received the owner UID or upstream order ID")
				}
			}
			if tc.isAdmin && own.SuperOrderID != "remote-own" {
				t.Fatal("admin lost the upstream order ID")
			}
		})
	}
}

func TestTicketListIncludesLocalStatusOnlyForAdmin(t *testing.T) {
	for _, role := range []string{"role_admin", "role_user"} {
		t.Run(role, func(t *testing.T) {
			mock := xtTestDB(t)
			previous := UserCache
			UserCache = NewRedisJSONCache[string, *CachedUserInfo](-1, "ticket-refund-list-test", time.Minute)
			t.Cleanup(func() { UserCache = previous })
			mock.ExpectQuery(`SELECT name, avatar, roles`).WithArgs(int64(2)).WillReturnRows(sqlmock.NewRows([]string{"roles"}).AddRow(role))
			mock.ExpectQuery(`SELECT COUNT\(\*\) FROM lc_study_tickets`).WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(2))
			mock.ExpectQuery(`SELECT .* CASE WHEN o.uid = t.uid THEN COALESCE\(o.dockstatus, ''\) ELSE '' END AS order_dockstatus, .* FROM lc_study_tickets`).WillReturnRows(
				sqlmock.NewRows([]string{"id", "order_status", "order_dockstatus", "order_exists"}).AddRow("pending", "已退款", "1", true).AddRow("settled", "已退款", "4", true))
			r := httptest.NewRequest(http.MethodGet, "/api/extras/tickets/list", nil)
			w := httptest.NewRecorder()
			getTicketListHandler(w, r.WithContext(context.WithValue(r.Context(), "userID", int64(2))))
			data := gjson.GetBytes(w.Body.Bytes(), "data.records").Array()
			if len(data) != 2 {
				t.Fatal("missing tickets")
			}
			for i, expected := range []string{"1", "4"} {
				status := data[i].Get("order_dockstatus")
				if role == "role_admin" && status.String() != expected || role == "role_user" && status.Exists() {
					t.Fatalf("unexpected local status for %s: %v", role, status)
				}
			}
		})
	}
}
