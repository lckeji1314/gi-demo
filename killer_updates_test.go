package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

func killerTestOrder(id int64, remote string, status int) KillerOrderRow {
	return KillerOrderRow{ID: id, UID: 7, User: "student", RunType: 1, Yid: "S2:" + remote, Status: status, IsRun: 1, RunWeekRaw: "1,3,5", Info: "旧进度", TmpInfo: "旧操作", ProgressUpdatedAt: "2026-10-10 10:00:00"}
}

func TestKillerCompletionDoesNotRefundAndKeepsOperations(t *testing.T) {
	order := killerTestOrder(12, "99", 2)
	view := killerLocalView(order)
	result := gjson.Parse(`{"progress_fresh":true,"progress_order_id":99,"progress_info":"完成 100 公里\n有效 50 次","tmp_info":"10:00 同步\n10:01 完成","remote_status":"完成","is_run":1,"run_week":[1,3,5]}`)
	if !killerApplyProgress(&view, order, result) {
		t.Fatal("fresh progress rejected")
	}
	if view.IsRun != 0 || view.Status != 2 || !view.ProgressFresh || view.ProgressOrderID != 12 {
		t.Fatalf("completion changed order identity/financial status: %+v", view)
	}
	if view.TmpInfo != "10:00 同步\n10:01 完成" || !strings.Contains(view.ProgressInfo, "\n") {
		t.Fatal("multiline operations/progress lost")
	}
	if view.CachedProgressInfo != "" || view.ProgressSource != "realtime" {
		t.Fatal("fresh progress labelled as cache")
	}
}

func TestKillerUnverifiedProgressNeverReplacesCache(t *testing.T) {
	cases := []string{
		`{"progress_fresh":false,"progress_order_id":99,"progress_info":"新进度","tmp_info":"新操作","is_run":0}`,
		`{"progress_fresh":true,"progress_order_id":100,"progress_info":"其他订单","tmp_info":"新操作","is_run":0}`,
		`{"progress_fresh":true,"progress_order_id":99,"progress_info":"新进度","tmp_info":{},"is_run":0}`,
		`{"progress_fresh":true,"progress_order_id":99,"progress_info":"新进度","tmp_info":"新操作","is_run":0,"run_week":[9]}`,
		`{"info":"只有旧协议内容","tmp_info":"旧协议操作","is_run":0}`,
	}
	for _, raw := range cases {
		order := killerTestOrder(12, "99", 2)
		view := killerLocalView(order)
		if killerApplyProgress(&view, order, gjson.Parse(raw)) {
			t.Fatalf("accepted unverified progress: %s", raw)
		}
		if view.ProgressFresh || view.ProgressInfo != "" || view.CachedProgressInfo != "旧进度" || view.TmpInfo != "旧操作" {
			t.Fatalf("cache lost: %+v", view)
		}
	}
}

func TestKillerHistoricalOrdersNeverFetchAccountProgress(t *testing.T) {
	for _, status := range []int{0, 1, 3, 4} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("act") != "order_status" {
					t.Errorf("historical order fetched account progress: %s", r.URL.Query().Get("act"))
				}
				fmt.Fprint(w, `{"code":200,"success":true,"data":[]}`)
			}))
			defer server.Close()
			client := &killerAPIClient{baseURL: server.URL, uid: "1", key: "test", httpClient: server.Client()}
			view := killerLoadDetail(context.Background(), killerTestOrder(12, "99", status), client)
			if view.ProgressFresh || view.ProgressSource != "history" || view.CachedProgressInfo != "旧进度" {
				t.Fatalf("bad history view: %+v", view)
			}
			if status == 4 && view.IsRun != 0 {
				t.Fatal("refunded order still running")
			}
		})
	}
}

func TestKillerBatchReceiptsCheckOwnershipAndType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.URL.Query().Get("act") != "order_status" || len(r.Form["ids[]"]) != 5 {
			t.Error("wrong batch request")
		}
		fmt.Fprint(w, `{"code":1,"data":[
		{"id":99,"user":"student","run_type":1,"fresh":true,"upstream_order_status":"正在录入","status_content":"等待处理"},
		{"id":100,"user":"another","run_type":1,"fresh":true,"upstream_order_status":"下单成功","status_content":""},
		{"id":101,"user":"student","run_type":0,"fresh":true,"upstream_order_status":"下单成功","status_content":""},
		{"id":102,"user":"student","run_type":1,"fresh":false,"upstream_order_status":"下单成功","status_content":""},
		{"id":103,"user":"student","run_type":1,"fresh":true,"upstream_order_status":"完成","status_content":""}
		]}`)
	}))
	defer server.Close()
	client := &killerAPIClient{baseURL: server.URL, uid: "1", key: "test", httpClient: server.Client()}
	orders := []KillerOrderRow{}
	for i := 0; i < 5; i++ {
		orders = append(orders, killerTestOrder(int64(i+12), fmt.Sprint(99+i), 1))
	}
	rows, err := client.Statuses(context.Background(), orders)
	if err != nil || len(rows) != 1 || rows[12].Get("upstream_order_status").String() != "正在录入" {
		t.Fatalf("bad receipts: %v %v", rows, err)
	}
}

func TestKillerReceiptCannotClaimLocalRefund(t *testing.T) {
	for _, status := range []int{1, 2, 4, 5} {
		order := killerTestOrder(12, "99", status)
		view := killerLocalView(order)
		killerViewReceipt(&view, order, "下单失败", "账号错误，预扣费已退还")
		if status != 4 && strings.Contains(view.StatusText, "已退款") {
			t.Fatalf("upstream claim became local refund: %+v", view)
		}
		if status == 5 && view.StatusText != "退款处理中" {
			t.Fatal("original receipt overwrote refund state")
		}
		if status == 4 && view.StatusText != "下单失败（已退款）" {
			t.Fatal("failure receipt missing")
		}
	}
}

func TestKillerOperationsArePlainText(t *testing.T) {
	value := killerPlainText("<div>第一次</div><div>第二次<br>第三次</div><script>alert(1)</script>", 4000)
	if value != "第一次\n第二次\n第三次" {
		t.Fatalf("bad text: %q", value)
	}
	if strings.Contains(killerPlainText("正常记录\npassword:secret\n完成", 4000), "secret") {
		t.Fatal("sensitive text leaked")
	}
}

type killerCallerFunc func(context.Context, string, url.Values) (gjson.Result, error)

func (f killerCallerFunc) Call(ctx context.Context, action string, form url.Values) (gjson.Result, error) {
	return f(ctx, action, form)
}

type killerBatchArg struct{ value string }

func (a *killerBatchArg) Match(value driver.Value) bool {
	text, ok := value.(string)
	if !ok || text == "" {
		return false
	}
	if a.value == "" {
		a.value = text
	}
	return a.value == text
}

func killerRefundRows(orders []KillerOrderRow) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "uid", "user", "run_type", "yid", "status"})
	for _, o := range orders {
		rows.AddRow(o.ID, o.UID, o.User, o.RunType, o.Yid, o.Status)
	}
	return rows
}

func TestKillerGroupRefundMarksAllBeforeOneSubmission(t *testing.T) {
	for _, mode := range []string{"accepted", "uncertain", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			database := sqlx.NewDb(sqlDB, "sqlmock")
			orders := []KillerOrderRow{killerTestOrder(12, "99", 2), killerTestOrder(13, "100", 2)}
			batch := &killerBatchArg{}
			mock.ExpectQuery(`SELECT GET_LOCK`).WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .* FROM lc_study_killer_order WHERE user=\? AND run_type=\? AND status IN \(1,2,3,5\).*FOR UPDATE`).WithArgs("student", 1).WillReturnRows(killerRefundRows(orders))
			for _, o := range orders {
				mock.ExpectExec(`UPDATE lc_study_killer_order SET status=5,refund_batch=\? WHERE id=\? AND uid=\? AND status=2`).WithArgs(batch, o.ID, int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			calls := 0
			client := killerCallerFunc(func(ctx context.Context, action string, form url.Values) (gjson.Result, error) {
				calls++
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatalf("upstream called before entire group committed: %v", err)
				}
				if action != "refund" || form.Get("id") != "99" {
					t.Fatal("wrong upstream refund")
				}
				if mode == "rejected" {
					mock.ExpectExec(`UPDATE lc_study_killer_order SET status=2,refund_batch='' WHERE uid=\? AND user=\? AND run_type=\? AND status=5 AND refund_batch=\?`).WithArgs(int64(7), "student", 1, batch).WillReturnResult(sqlmock.NewResult(0, 2))
				}
				mock.ExpectQuery(`SELECT RELEASE_LOCK`).WithArgs(sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
				if mode == "uncertain" {
					return gjson.Result{}, &killerRequestError{Message: "timeout", Uncertain: true}
				}
				if mode == "rejected" {
					return gjson.Result{}, &killerRequestError{Message: "cannot refund"}
				}
				return gjson.Parse(`{"code":200,"success":true,"message":"已受理"}`), nil
			})
			result, err := killerRequestGroupRefund(context.Background(), database, orders[0], 7, client)
			if (err != nil) != (mode == "rejected") || calls != 1 {
				t.Fatalf("wrong outcome calls=%d err=%v", calls, err)
			}
			if err == nil {
				data := result.Data.(map[string]interface{})
				if data["count"] != 2 || data["pending"] != (mode == "uncertain") {
					t.Fatalf("bad group result: %+v", data)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKillerGroupRefundRejectsMixedAndRepeatedOrders(t *testing.T) {
	for _, mode := range []string{"other owner", "pending", "refunding", "missing target", "duplicate remote"} {
		t.Run(mode, func(t *testing.T) {
			a, b := killerTestOrder(12, "99", 2), killerTestOrder(13, "100", 2)
			switch mode {
			case "other owner":
				b.UID = 8
			case "pending":
				b.Status = 1
			case "refunding":
				b.Status = 5
			case "missing target":
				a.ID = 11
			case "duplicate remote":
				b.Yid = a.Yid
			}
			sqlDB, mock, _ := sqlmock.New()
			defer sqlDB.Close()
			mock.ExpectQuery(`SELECT GET_LOCK`).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FOR UPDATE`).WillReturnRows(killerRefundRows([]KillerOrderRow{a, b}))
			mock.ExpectRollback()
			mock.ExpectQuery(`SELECT RELEASE_LOCK`).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
			client := killerCallerFunc(func(context.Context, string, url.Values) (gjson.Result, error) {
				t.Error("invalid group reached upstream")
				return gjson.Result{}, errors.New("unexpected")
			})
			_, err := killerRequestGroupRefund(context.Background(), sqlx.NewDb(sqlDB, "sqlmock"), killerTestOrder(12, "99", 2), 7, client)
			if err == nil {
				t.Fatal("invalid group accepted")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestKillerPHPBatchIDsAndRebasedProgress(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ydsj/api.php?act=order_status", strings.NewReader("login_uid=7&ids%5B0%5D=12&ids%5B1%5D=13"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	input, err := killerPHPInput(req)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := killerParseIDs(input["ids"])
	if err != nil || len(ids) != 2 {
		t.Fatalf("PHP arrays not parsed: %v %v", ids, err)
	}
	data := killerPHPOrderData(killerTestOrder(12, "99", 2))
	if data["progress_order_id"] != float64(12) || data["progress_fresh"] != false {
		t.Fatalf("wrong layer's progress identity: %+v", data)
	}
}

func TestKillerRefundWorkerCreditsEachOrderOnce(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	oldDB := db
	db = &loggedDB{DB: sqlx.NewDb(sqlDB, "sqlmock")}
	t.Cleanup(func() { db = oldDB })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		id := r.Form.Get("keywords")
		amount := "3.00"
		if id == "100" {
			amount = "0.00"
		}
		fmt.Fprintf(w, `{"code":200,"success":true,"data":[{"id":%s,"user":"student","run_type":1,"status":4,"refund_money":"%s"}]}`, id, amount)
	}))
	defer server.Close()
	orders := []KillerRefundSyncRow{{ID: 12, UID: 7, User: "student", RunType: 1, Yid: "S2:99", Status: 5}, {ID: 13, UID: 7, User: "student", RunType: 1, Yid: "S2:100", Status: 5}}
	for pass := 0; pass < 2; pass++ {
		for _, o := range orders {
			mock.ExpectQuery(`SELECT GET_LOCK`).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
			mock.ExpectQuery(`SELECT config_value FROM lc_study_config WHERE config_key = \?`).WithArgs("jg_price_scale").WillReturnRows(sqlmock.NewRows([]string{"config_value"}))
			mock.ExpectBegin()
			claim := int64(1)
			if pass == 1 {
				claim = 0
			}
			mock.ExpectExec(`UPDATE lc_study_killer_order SET status = 6 WHERE id = \? AND status = 5`).WithArgs(o.ID).WillReturnResult(sqlmock.NewResult(0, claim))
			if pass == 0 {
				amount := "3.00"
				if o.ID == 12 {
					mock.ExpectExec(`UPDATE lc_study_user SET money = money \+ \? WHERE uid = \?`).WithArgs(amount, int64(7)).WillReturnResult(sqlmock.NewResult(0, 1))
				} else {
					amount = "0.00"
				}
				mock.ExpectQuery(`SELECT money FROM lc_study_user WHERE uid = \?`).WithArgs(int64(7)).WillReturnRows(sqlmock.NewRows([]string{"money"}).AddRow("103.00"))
				mock.ExpectExec(`UPDATE lc_study_killer_order SET status = 4, refund_money = \?, is_run = 0, remote_status = '已退单', remarks = \? WHERE id = \? AND status = 6`).WithArgs(amount, "退款金额: "+amount+"元", o.ID).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			mock.ExpectQuery(`SELECT RELEASE_LOCK`).WillReturnRows(sqlmock.NewRows([]string{"released"}).AddRow(1))
		}
		want := 2
		if pass == 1 {
			want = 0
		}
		if got := processKillerRefundBatch(context.Background(), orders, server.URL, "1", "test", KillerSportsConfig{PriceMultiplier: 1}); got != want {
			t.Fatalf("pass %d: credited %d orders, want %d", pass, got, want)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestKillerGroupRefundConcurrentRequestStopsAtLock(t *testing.T) {
	sqlDB, mock, _ := sqlmock.New()
	defer sqlDB.Close()
	mock.ExpectQuery(`SELECT GET_LOCK`).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(0))
	client := killerCallerFunc(func(context.Context, string, url.Values) (gjson.Result, error) {
		t.Error("concurrent request reached upstream")
		return gjson.Result{}, nil
	})
	_, err := killerRequestGroupRefund(context.Background(), sqlx.NewDb(sqlDB, "sqlmock"), killerTestOrder(12, "99", 2), 7, client)
	if err == nil {
		t.Fatal("concurrent request accepted")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
