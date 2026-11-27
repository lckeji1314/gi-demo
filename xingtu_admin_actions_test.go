package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

func xtAdminTestCaches(t *testing.T, role string, server *httptest.Server) *xtClient {
	t.Helper()
	pjSupplierTestCache(t)
	previousUser, previousConfig := UserCache, configCache
	UserCache = NewRedisJSONCache[string, *CachedUserInfo](RedisDBUserRuntime, "xt-admin-user", time.Minute)
	configCache = NewRedisJSONCache[string, string](RedisDBConfigTpl, "xt-admin-config", time.Minute)
	t.Cleanup(func() { UserCache, configCache = previousUser, previousConfig })
	userCacheClient := redis.NewClient(&redis.Options{Addr: "unused:0", MaxRetries: -1})
	userCacheValues := map[string]string{}
	userCacheClient.AddHook(&orderSyncRedisTestHook{process: func(cmd redis.Cmder) error {
		args := cmd.Args()
		switch cmd.Name() {
		case "get":
			value, ok := userCacheValues[args[1].(string)]
			if !ok {
				return redis.Nil
			}
			cmd.(*redis.StringCmd).SetVal(value)
		case "set":
			value, ok := args[2].([]byte)
			if !ok {
				return fmt.Errorf("unexpected cache value type %T", args[2])
			}
			userCacheValues[args[1].(string)] = string(value)
			cmd.(*redis.StatusCmd).SetVal("OK")
		case "del":
			var removed int64
			for _, arg := range args[1:] {
				if _, ok := userCacheValues[arg.(string)]; ok {
					delete(userCacheValues, arg.(string))
					removed++
				}
			}
			cmd.(*redis.IntCmd).SetVal(removed)
		default:
			return fmt.Errorf("unexpected user cache command %q", cmd.Name())
		}
		return nil
	}})
	redisClientsMu.Lock()
	previousClient, hadClient := redisClients[RedisDBUserRuntime]
	redisClients[RedisDBUserRuntime] = userCacheClient
	redisClientsMu.Unlock()
	t.Cleanup(func() {
		redisClientsMu.Lock()
		if hadClient {
			redisClients[RedisDBUserRuntime] = previousClient
		} else {
			delete(redisClients, RedisDBUserRuntime)
		}
		redisClientsMu.Unlock()
		_ = userCacheClient.Close()
	})
	setCachedUserInfo(2, &CachedUserInfo{Roles: role, Active: 1})
	configCache.Set("jg_price_scale", "2", CacheDefaultTTL)
	base := "https://supplier.example"
	if server != nil {
		base = server.URL
	}
	HuoyuanCache.Set("name:星途", &HuoyuanRow{Hid: "17", Name: "星途", URL: base, User: "7", Pass: "test-key", Status: 1}, CacheDefaultTTL)
	return &xtClient{base: base, uid: "7", key: "test-key", sourceID: xtDigest([]string{"17", base, "7"}), http: xtHTTPClient}
}

func xtAdminTestRequest(path string, input any) *http.Request {
	body, _ := json.Marshal(input)
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	return r.WithContext(context.WithValue(r.Context(), "userID", int64(2)))
}

func xtAdminTestForeignOrder(mock sqlmock.Sqlmock, row xtOrderRow, role string) {
	mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(row.ID, int64(2)).WillReturnError(sql.ErrNoRows)
	if role == "role_admin" {
		mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect + " WHERE o.id=?")).WithArgs(row.ID).WillReturnRows(xtPHPFlowRows(row))
	}
}

func TestXingtuAdminSyncForeignOrder(t *testing.T) {
	for _, status := range []int{2, 4, 7} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			mock := xtTestDB(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"code":200,"data":{"order_id":"100","account":"student","status":%d,"complete_count":4}}`, status)
			}))
			defer server.Close()
			c := xtAdminTestCaches(t, "role_admin", server)
			row, _ := xtTestEdit(t, "")
			row.UID, row.SourceID, row.Status = 42, c.sourceID, status
			xtAdminTestForeignOrder(mock, row, "role_admin")
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id").WithArgs(row.ID).WillReturnError(sql.ErrNoRows)
			mock.ExpectExec("UPDATE xl_study_xt_order SET status").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(row.ID, row.UID).WillReturnRows(xtPHPFlowRows(row))
			w := httptest.NewRecorder()
			xtSyncHandler(w, xtAdminTestRequest("/xingtu/order/sync", xtIDRequest{ID: row.ID}))
			if w.Code != http.StatusOK || gjson.Get(w.Body.String(), "data.uid").Int() != row.UID {
				t.Fatalf("admin cannot sync foreign order: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestXingtuAdminDeleteRefundsOriginalOwner(t *testing.T) {
	for _, status := range []int{2, 4, 7} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			mock := xtTestDB(t)
			calls := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Query().Get("act"))
				fmt.Fprintf(w, `{"code":200,"data":{"order_id":"100","status":%d,"count":10,"complete_count":4}}`, status)
			}))
			defer server.Close()
			c := xtAdminTestCaches(t, "role_admin", server)
			row, _ := xtTestEdit(t, "")
			row.UID, row.SourceID, row.Status, row.Amount = 42, c.sourceID, status, decimal.NewFromInt(10)
			pjTicketTestLock(mock, "xingtu:order:9")
			xtAdminTestForeignOrder(mock, row, "role_admin")
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id").WithArgs(row.ID).WillReturnError(sql.ErrNoRows)
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(row.ID, row.UID).WillReturnRows(xtPHPFlowRows(row))
			mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("6.0000", row.UID, "6.0000").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(row.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("16"))
			mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(row.UID, "星途删除退款", sqlmock.AnyArg(), "6.0000", "16.0000").WillReturnResult(sqlmock.NewResult(1, 1))
			mock.ExpectExec("UPDATE xl_study_xt_order SET status=8").WithArgs("6", int64(4), row.ID).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			pjTicketTestUnlock(mock, "xingtu:order:9")
			w := httptest.NewRecorder()
			xtDeleteHandler(w, xtAdminTestRequest("/xingtu/order/delete", xtIDRequest{ID: row.ID}))
			if w.Code != http.StatusOK || len(calls) != 2 || calls[1] != "delete" {
				t.Fatalf("admin deletion failed: %d %s calls=%v", w.Code, w.Body.String(), calls)
			}
		})
	}
}

func TestXingtuEndedCompletedOrderCannotBeDeletedWithoutRefund(t *testing.T) {
	mock := xtTestDB(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, `{"code":200,"data":{"order_id":"100","status":7,"count":10,"complete_count":10}}`)
	}))
	defer server.Close()
	c := xtAdminTestCaches(t, "role_admin", server)
	row, _ := xtTestEdit(t, "")
	row.UID, row.SourceID, row.Status = 42, c.sourceID, 7
	pjTicketTestLock(mock, "xingtu:order:9")
	xtAdminTestForeignOrder(mock, row, "role_admin")
	mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE order_id").WithArgs(row.ID).WillReturnError(sql.ErrNoRows)
	pjTicketTestUnlock(mock, "xingtu:order:9")
	w := httptest.NewRecorder()
	xtDeleteHandler(w, xtAdminTestRequest("/xingtu/order/delete", xtIDRequest{ID: row.ID}))
	if w.Code != http.StatusBadRequest || calls != 1 || !strings.Contains(w.Body.String(), "无剩余可退次数") {
		t.Fatalf("completed ended order deletion was not blocked: %d %s, upstream calls=%d", w.Code, w.Body.String(), calls)
	}
}

func TestXingtuAdminEditChargesOwnerAndRetriesOnce(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status, count int
		password      string
	}{
		{"password error", 2, 10, "updated-student"},
		{"ended order increase", 7, 12, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := xtTestDB(t)
			calls := 0
			var source *xtClient
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("act") {
				case "projects":
					fmt.Fprint(w, `{"code":200,"data":[{"id":1,"name":"校园跑","billing_method":1,"verification_method":1}]}`)
				case "edit":
					calls++
					if err := r.ParseForm(); err != nil {
						t.Error(err)
					}
					if r.PostForm.Get("request_id") != source.upperRequestID(42, "edit", xtReplyTestRequestID) {
						t.Error("upstream edit must use original owner")
					}
					if r.PostForm.Get("password") != tc.password {
						t.Error("password edit was lost")
					}
					fmt.Fprint(w, `{"code":200,"data":{}}`)
				default:
					t.Errorf("unexpected upstream action %s", r.URL.Query().Get("act"))
				}
			}))
			defer server.Close()
			source = xtAdminTestCaches(t, "role_admin", server)
			row, op := xtTestEdit(t, "accepted")
			row.UID, row.SourceID, row.Status = 42, source.sourceID, tc.status
			req := xtEditRequest{xtEditForm: xtEditForm{ID: row.ID, Count: tc.count, Password: tc.password, RunDays: []int{1, 3, 5}}, RequestID: xtReplyTestRequestID}
			form, fee, err := xtPrepareEdit(row, xtProject{VerificationMethod: 1}, req.xtEditForm, 2)
			if err != nil {
				t.Fatal(err)
			}
			req.QuoteToken = source.quote(2, xtEditQuoteKind(row), form, fee.StringFixed(2))
			op.UID, op.OrderID, op.PayloadHash, op.Amount, op.TargetCount = row.UID, row.ID, xtDigest(req.xtEditForm), fee, tc.count
			body, _ := json.Marshal(form)
			op.Payload, _ = huoyuanEncrypt(string(body))
			for attempt := 0; attempt < 1; attempt++ {
				pjTicketTestLock(mock, "xingtu:order:9")
				xtAdminTestForeignOrder(mock, row, "role_admin")
				lookup := mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(int64(42), req.RequestID)
				if attempt == 0 {
					lookup.WillReturnError(sql.ErrNoRows)
					if tc.password != "" {
						mock.ExpectQuery("SELECT id,uid,state,amount FROM xl_study_xt_activation").WillReturnError(sql.ErrNoRows)
					}
					mock.ExpectBegin()
					mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(row.ID, row.UID).WillReturnRows(xtPHPFlowRows(row))
					mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM xl_study_xt_edit").WithArgs(row.ID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
					mock.ExpectExec("INSERT INTO xl_study_xt_edit").WithArgs(row.ID, row.UID, req.RequestID, op.PayloadHash, sqlmock.AnyArg(), xtDigest(row.Payload), 10, tc.count, fee.String()).WillReturnResult(sqlmock.NewResult(op.ID, 1))
					if fee.IsPositive() {
						mock.ExpectExec("UPDATE lc_study_user SET money").WithArgs("-2.0000", row.UID, "-2.0000").WillReturnResult(sqlmock.NewResult(0, 1))
						mock.ExpectQuery("SELECT money FROM lc_study_user").WithArgs(row.UID).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("18"))
						mock.ExpectExec("INSERT INTO lc_study_logs").WithArgs(row.UID, "星途追加预扣", sqlmock.AnyArg(), "-2.0000", "18.0000").WillReturnResult(sqlmock.NewResult(1, 1))
					}
					mock.ExpectExec("UPDATE xl_study_xt_order SET remarks='编辑结果待核对'").WithArgs(row.ID, row.UID).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectCommit()
					mock.ExpectExec("UPDATE xl_study_xt_edit SET outcome").WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectBegin()
					mock.ExpectQuery("SELECT \\* FROM xl_study_xt_order WHERE id=\\? AND uid=\\? FOR UPDATE").WithArgs(row.ID, row.UID).WillReturnRows(xtPHPFlowRows(row))
					mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE id=\\? AND order_id=\\? AND uid=\\? FOR UPDATE").WithArgs(op.ID, row.ID, row.UID).WillReturnRows(xtEditRows(op))
					mock.ExpectExec("UPDATE xl_study_xt_order SET payload").WithArgs(op.Payload, fee.String(), row.ID, row.UID).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectExec("UPDATE xl_study_xt_edit SET state").WithArgs("confirmed", op.ID).WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectCommit()
					op.State = "confirmed"
					mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(row.UID, req.RequestID).WillReturnRows(xtEditRows(op))
				} else {
					lookup.WillReturnRows(xtEditRows(op))
				}
				pjTicketTestUnlock(mock, "xingtu:order:9")
				w := httptest.NewRecorder()
				xtEditHandler(w, xtAdminTestRequest("/xingtu/order/edit", req))
				if w.Code != 200 || gjson.Get(w.Body.String(), "data.state").String() != "confirmed" {
					t.Fatalf("edit attempt %d failed: %s", attempt, w.Body.String())
				}
			}
			// Repeating the same UUID returns the saved receipt without another upstream edit.
			pjTicketTestLock(mock, "xingtu:order:9")
			xtAdminTestForeignOrder(mock, row, "role_admin")
			mock.ExpectQuery("SELECT \\* FROM xl_study_xt_edit WHERE uid=\\? AND request_id=\\?").WithArgs(row.UID, req.RequestID).WillReturnRows(xtEditRows(op))
			pjTicketTestUnlock(mock, "xingtu:order:9")
			w := httptest.NewRecorder()
			xtEditHandler(w, xtAdminTestRequest("/xingtu/order/edit", req))
			if w.Code != 200 || gjson.Get(w.Body.String(), "data.state").String() != "confirmed" {
				t.Fatalf("idempotent edit retry failed: %s", w.Body.String())
			}
			if calls != 1 {
				t.Fatalf("edit sent %d times", calls)
			}
		})
	}
}

func TestXingtuOrderActionsRejectForeignUserAndDockAdmin(t *testing.T) {
	for _, tc := range []struct {
		role string
		dock bool
	}{{"role_user", false}, {"role_admin_readonly", false}, {"role_admin", true}} {
		for _, action := range []string{"sync", "delete", "edit", "quote"} {
			t.Run(fmt.Sprintf("%s/dock=%t/%s", tc.role, tc.dock, action), func(t *testing.T) {
				mock := xtTestDB(t)
				xtAdminTestCaches(t, tc.role, nil)
				var input any = xtIDRequest{ID: 9}
				handler := xtSyncHandler
				switch action {
				case "delete":
					handler = xtDeleteHandler
				case "edit":
					handler = xtEditHandler
					input = xtEditRequest{xtEditForm: xtEditForm{ID: 9, Count: 12, RunDays: []int{1}}, RequestID: xtReplyTestRequestID, QuoteToken: "unused"}
				case "quote":
					handler = xtEditQuoteHandler
					input = xtEditForm{ID: 9, Count: 12, RunDays: []int{1}}
				}
				if action == "delete" || action == "edit" {
					pjTicketTestLock(mock, "xingtu:order:9")
				}
				mock.ExpectQuery(regexp.QuoteMeta(xtOrderSelect+" WHERE o.id=? AND o.uid=?")).WithArgs(int64(9), int64(2)).WillReturnError(sql.ErrNoRows)
				if !tc.dock {
				}
				if action == "delete" || action == "edit" {
					pjTicketTestUnlock(mock, "xingtu:order:9")
				}
				r := xtAdminTestRequest("/xingtu/order/"+action, input)
				r = r.WithContext(context.WithValue(r.Context(), apiDockRequestContextKey{}, tc.dock))
				w := httptest.NewRecorder()
				handler(w, r)
				if w.Code < 400 || !strings.Contains(w.Body.String(), "无权访问") {
					t.Fatal(w.Body.String())
				}
			})
		}
	}
}

func TestXingtuAdminActivationEditUsesOriginalOrderOwner(t *testing.T) {
	mock := xtTestDB(t)
	xtAdminTestCaches(t, "role_admin", nil)
	row, _ := xtTestEdit(t, "")
	row.UID = 42
	form, err := xtDecodeForm(row)
	if err != nil {
		t.Fatal(err)
	}
	xtAdminTestForeignOrder(mock, row, "role_admin")
	uid, err := xtActivationOwner(xtAdminTestRequest("/xingtu/activation/check", nil), row.ID, form)
	if err != nil || uid != row.UID {
		t.Fatalf("activation owner=%d err=%v", uid, err)
	}
}
