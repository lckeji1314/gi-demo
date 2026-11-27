package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

type xtTicket struct {
	ID          int64     `db:"id" json:"id"`
	OrderID     int64     `db:"order_id" json:"order_id"`
	UID         int64     `db:"uid" json:"-"`
	YID         string    `db:"yid" json:"-"`
	RequestID   string    `db:"request_id" json:"-"`
	Account     string    `db:"account" json:"account"`
	ProjectName string    `db:"project_name" json:"project_name"`
	Content     string    `db:"content" json:"content"`
	Replies     []xtReply `db:"-" json:"-"`
	Status      int       `db:"status" json:"status"`
	CreatedAt   string    `db:"created_at" json:"created_at"`
	UpdatedAt   string    `db:"updated_at" json:"updated_at"`
}

const xtTicketSelect = "SELECT t.*,o.account,o.project_name FROM xl_study_xt_ticket t JOIN xl_study_xt_order o ON o.id=t.order_id"

func xtGetTicket(ctx context.Context, id, uid int64) (xtTicket, error) {
	var ticket xtTicket
	err := db.GetContext(ctx, &ticket, xtTicketSelect+" WHERE t.id=? AND t.uid=? AND o.uid=?", id, uid, uid)
	if err != nil {
		return ticket, fmt.Errorf("工单不存在或无权访问")
	}
	return xtDecodeTicket(ticket), nil
}
func xtTicketsHandler(w http.ResponseWriter, r *http.Request) {
	page, size := xtPagination(r)
	uid := mustGetUID(r)
	orderID, err := strconv.ParseInt(r.URL.Query().Get("order_id"), 10, 64)
	if err != nil || orderID <= 0 {
		sendError(w, "请选择关联订单", 400)
		return
	}
	if _, err = xtGetOrder(r.Context(), orderID, uid); err != nil {
		sendError(w, err.Error(), 404)
		return
	}
	where := " WHERE t.uid=? AND o.uid=? AND t.order_id=?"
	args := []any{uid, uid, orderID}
	var counts struct {
		Total     int `db:"total"`
		OpenCount int `db:"open_count"`
	}
	if err := db.GetContext(r.Context(), &counts, "SELECT COUNT(*) AS total,COALESCE(SUM(t.status<>3),0) AS open_count FROM xl_study_xt_ticket t JOIN xl_study_xt_order o ON o.id=t.order_id"+where, args...); err != nil {
		sendError(w, "读取工单失败", 500)
		return
	}
	rows := []xtTicket{}
	args = append(args, size, (page-1)*size)
	if err := db.SelectContext(r.Context(), &rows, xtTicketSelect+where+" ORDER BY t.id DESC LIMIT ? OFFSET ?", args...); err != nil {
		sendError(w, "读取工单失败", 500)
		return
	}
	for i := range rows {
		rows[i] = xtDecodeTicket(rows[i])
	}
	sendSuccess(w, struct {
		Records       []xtTicket `json:"records"`
		Total         int        `json:"total"`
		HasOpenTicket bool       `json:"has_open_ticket"`
	}{rows, counts.Total, counts.OpenCount > 0}, "获取成功")
}

func xtTicketAddHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID   int64  `json:"order_id" validate:"gt=0"`
		Content   string `json:"content" validate:"required,max=500"`
		RequestID string `json:"request_id" validate:"required,uuid"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" {
		sendError(w, "请输入反馈内容", 400)
		return
	}
	uid := mustGetUID(r)
	result, err, _ := xtWrites.Do(fmt.Sprintf("ticket-add:%d:%d:%s", uid, req.OrderID, xtDigest(req)), func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
		defer cancel()
		row, err := xtGetOrder(ctx, req.OrderID, uid)
		if err != nil {
			return nil, err
		}
		if row.State != "confirmed" || row.YID == "" {
			return nil, fmt.Errorf("订单待确认，暂不能提交工单")
		}
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		if c.sourceID != row.SourceID {
			return nil, fmt.Errorf("订单货源已变化")
		}
		var id int64
		existing := false
		err = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			var lockID int64
			if e := tx.GetContext(ctx, &lockID, "SELECT id FROM xl_study_xt_order WHERE id=? AND uid=? FOR UPDATE", row.ID, uid); e != nil {
				return fmt.Errorf("订单记录读取失败")
			}
			var ticket xtTicket
			e := tx.GetContext(ctx, &ticket, "SELECT * FROM xl_study_xt_ticket WHERE uid=? AND request_id=?", uid, req.RequestID)
			if e == nil {
				ticket = xtDecodeTicket(ticket)
				if ticket.OrderID != req.OrderID || ticket.Content != req.Content {
					return fmt.Errorf("该提交请求已有工单，请查看原记录")
				}
				id = ticket.ID
				existing = true
				return nil
			}
			if !errors.Is(e, sql.ErrNoRows) {
				return fmt.Errorf("读取原工单失败")
			}
			var count int
			if e = tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM xl_study_xt_ticket WHERE order_id=? AND status<>3", row.ID); e != nil {
				return fmt.Errorf("工单状态读取失败")
			}
			if count > 0 {
				return fmt.Errorf("该订单已有未关闭工单，请在原工单中继续回复")
			}
			res, e := tx.ExecContext(ctx, "INSERT INTO xl_study_xt_ticket(order_id,uid,request_id,content) VALUES(?,?,?,?)", row.ID, uid, req.RequestID, req.Content)
			if e != nil {
				return fmt.Errorf("工单记录创建失败")
			}
			id, e = res.LastInsertId()
			if e != nil {
				return fmt.Errorf("工单编号读取失败")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if existing {
			return xtReceipt{id, "pending", "请查看原工单"}, nil
		}
		data, err := c.call(ctx, "submit_ticket", url.Values{"order_id": {row.YID}, "content": {req.Content}, "request_id": {c.upperRequestID(uid, "submit_ticket", req.RequestID)}})
		if err != nil {
			return xtReceipt{id, "pending", "反馈已记录，上游结果待核对，请查看原工单"}, nil
		}
		yid := firstNonEmpty(data.Get("id").String(), data.Get("work_order_id").String(), data.Get("ticket_id").String())
		if !xtOrderIDPattern.MatchString(yid) {
			return xtReceipt{id, "pending", "工单回执待核对"}, nil
		}
		if _, err = db.ExecContext(ctx, "UPDATE xl_study_xt_ticket SET yid=?,status=1 WHERE id=?", yid, id); err != nil {
			return xtReceipt{id, "pending", "工单回执保存待核对"}, nil
		}
		return xtReceipt{id, "confirmed", "反馈已提交"}, nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "反馈请求已处理")
}

func xtResolveTicket(ctx context.Context, c *xtClient, ticket xtTicket) (xtTicket, xtOrderRow, error) {
	row, err := xtGetOrder(ctx, ticket.OrderID, ticket.UID)
	if err != nil {
		return ticket, row, err
	}
	if row.SourceID != c.sourceID {
		return ticket, row, fmt.Errorf("订单货源已变化")
	}
	if ticket.YID != "" {
		return ticket, row, nil
	}
	data, err := c.call(ctx, "tickets", url.Values{"page": {"1"}, "limit": {"100"}})
	if err != nil {
		return ticket, row, err
	}
	matches := []gjson.Result{}
	for _, item := range data.Get("list").Array() {
		if item.Get("order_id").String() == row.YID && item.Get("content").String() == ticket.Content {
			matches = append(matches, item)
		}
	}
	if len(matches) != 1 {
		return ticket, row, fmt.Errorf("工单提交结果尚未唯一匹配，请稍后核对，勿重复提交")
	}
	id := matches[0].Get("id").String()
	if !xtOrderIDPattern.MatchString(id) {
		return ticket, row, fmt.Errorf("工单回执不正确")
	}
	if _, err = db.ExecContext(ctx, "UPDATE xl_study_xt_ticket SET yid=?,status=1 WHERE id=? AND yid=''", id, ticket.ID); err != nil {
		return ticket, row, fmt.Errorf("工单回执保存失败")
	}
	ticket.YID = id
	ticket.Status = 1
	return ticket, row, nil
}

func xtTicketDetailHandler(w http.ResponseWriter, r *http.Request) {
	orderID, parseErr := strconv.ParseInt(r.URL.Query().Get("order_id"), 10, 64)
	if parseErr != nil || orderID <= 0 {
		sendError(w, "请选择关联订单", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	unlock, err := xtLock(ctx, fmt.Sprintf("xingtu:ticket:%d", xtQueryID(r)))
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	defer unlock()
	ticket, err := xtGetTicket(ctx, xtQueryID(r), mustGetUID(r))
	if err != nil {
		sendError(w, err.Error(), 404)
		return
	}
	if ticket.OrderID != orderID {
		sendError(w, "该工单不属于当前订单", 404)
		return
	}
	c, syncErr := xtNewClient(ctx)
	if syncErr == nil {
		ticket, syncErr = xtRefreshTicket(ctx, c, ticket)
	}
	sendSuccess(w, struct {
		Ticket     xtTicket  `json:"ticket"`
		Messages   []xtReply `json:"messages"`
		SyncFailed bool      `json:"sync_failed"`
	}{ticket, xtTicketMessages(ticket), syncErr != nil}, "获取成功")
}

func xtRefreshTicket(ctx context.Context, c *xtClient, ticket xtTicket) (xtTicket, error) {
	ticket, row, err := xtResolveTicket(ctx, c, ticket)
	if err != nil {
		return ticket, err
	}
	data, err := c.call(ctx, "ticket_detail", url.Values{"id": {ticket.YID}})
	if err != nil {
		return ticket, err
	}
	if data.Get("id").String() != ticket.YID || (data.Get("order_id").Exists() && data.Get("order_id").String() != row.YID) {
		return ticket, fmt.Errorf("工单回执不匹配")
	}
	status, valid := xtInteger(data.Get("status"), 3)
	if !valid || status < 1 {
		return ticket, fmt.Errorf("工单状态无效")
	}
	replies, err := xtRemoteReplies(data)
	if err != nil {
		return ticket, err
	}
	remote := ticket
	remote.Replies = replies
	xtMarkInitialReply(&remote, data)
	updated := ticket
	updated.Status = status
	updated.Replies = xtMergeReplies(append([]xtReply{}, ticket.Replies...), remote.Replies)
	xtMarkInitialReply(&updated, data)
	if ticket.Status != status || xtDigest(ticket.Replies) != xtDigest(updated.Replies) {
		if err = xtSaveTicketThread(ctx, updated); err != nil {
			return ticket, err
		}
	}
	return updated, nil
}
