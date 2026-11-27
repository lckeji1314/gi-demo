package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/tidwall/gjson"
)

type pjTicket struct {
	ID        int64  `db:"id" json:"id"`
	OrderID   int64  `db:"order_id" json:"order_id"`
	UID       int64  `db:"uid" json:"-"`
	UpID      string `db:"up_id" json:"-"`
	RequestID string `db:"request_id" json:"-"`
	Content   string `db:"content" json:"content"`
	State     string `db:"state" json:"state"`
	Status    int    `db:"status" json:"status"`
	CreatedAt string `db:"created_at" json:"created_at"`
	UpdatedAt string `db:"updated_at" json:"updated_at"`
}
type pjTicketMessage struct {
	ID        int64          `db:"id" json:"id"`
	TicketID  int64          `db:"ticket_id" json:"-"`
	RequestID string         `db:"request_id" json:"-"`
	RemoteID  sql.NullString `db:"remote_id" json:"-"`
	Content   string         `db:"content" json:"content"`
	IsAdmin   bool           `db:"is_admin" json:"is_admin"`
	IsSource  bool           `db:"is_source" json:"is_source"`
	State     string         `db:"state" json:"state"`
	CreatedAt string         `db:"created_at" json:"created_at"`
}

func ensurePojieTicketSchema(ctx context.Context) error {
	for _, query := range []string{
		`CREATE TABLE IF NOT EXISTS xl_study_pj_ticket (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,order_id BIGINT NOT NULL,uid BIGINT NOT NULL,
 up_id VARCHAR(80) NOT NULL DEFAULT '',request_id VARCHAR(64) NOT NULL,content TEXT NOT NULL,
 state VARCHAR(20) NOT NULL DEFAULT 'pending',status INT NOT NULL DEFAULT 0,
 created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
 UNIQUE KEY pj_ticket_request(uid,request_id),KEY pj_ticket_owner(uid,order_id,id)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS xl_study_pj_ticket_message (
 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,ticket_id BIGINT NOT NULL,request_id VARCHAR(64) NOT NULL,
 remote_id VARCHAR(80) NULL,content TEXT NOT NULL,is_admin TINYINT NOT NULL DEFAULT 0,is_source TINYINT NOT NULL DEFAULT 0,
 state VARCHAR(20) NOT NULL DEFAULT 'pending',created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
 UNIQUE KEY pj_message_request(ticket_id,request_id),UNIQUE KEY pj_message_remote(ticket_id,remote_id),KEY pj_message_ticket(ticket_id,id)
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	} {
		if _, e := db.ExecContext(ctx, query); e != nil {
			return e
		}
	}
	return nil
}

func pjTicketForRequest(ctx context.Context, r *http.Request, id int64) (pjTicket, pjOrderRow, error) {
	var t pjTicket
	if e := db.GetContext(ctx, &t, "SELECT * FROM xl_study_pj_ticket WHERE id=?", id); e != nil {
		return t, pjOrderRow{}, fmt.Errorf("工单不存在或无权访问")
	}
	o, e := pjOrderForRequest(ctx, r, t.OrderID)
	if e != nil {
		return t, o, e
	}
	if o.UID != t.UID {
		return t, o, fmt.Errorf("工单关联订单无效")
	}
	return t, o, nil
}

func pjTicketsHandler(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.URL.Query().Get("order_id"), 10, 64)
	if e != nil || id <= 0 {
		sendError(w, "请选择关联订单", 400)
		return
	}
	o, e := pjOrderForRequest(r.Context(), r, id)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	page, size := xtPagination(r)
	var total int
	if e = db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_pj_ticket WHERE order_id=? AND uid=?", o.ID, o.UID); e != nil {
		sendError(w, "工单列表读取失败", 500)
		return
	}
	rows := []pjTicket{}
	if e = db.SelectContext(r.Context(), &rows, "SELECT * FROM xl_study_pj_ticket WHERE order_id=? AND uid=? ORDER BY id DESC LIMIT ? OFFSET ?", o.ID, o.UID, size, (page-1)*size); e != nil {
		sendError(w, "工单列表读取失败", 500)
		return
	}
	sendSuccess(w, map[string]any{"records": rows, "total": total}, "获取成功")
}

func pjTicketAddHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID   int64  `json:"order_id" validate:"gt=0"`
		Content   string `json:"content" validate:"required,max=2000"`
		RequestID string `json:"request_id" validate:"required,uuid"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" {
		sendError(w, "请输入问题描述", 400)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
	defer cancel()
	o, e := pjOrderForRequest(ctx, r, req.OrderID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	if o.State != "confirmed" || o.YID == "" {
		sendError(w, "订单待确认，请同步原订单后再提交反馈", 400)
		return
	}
	c, e := pjNewClient(ctx)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if c.sourceID != o.SourceID {
		sendError(w, "订单货源已变化，请联系管理员", 400)
		return
	}
	unlock, e := xtLock(ctx, fmt.Sprintf("pojie:ticket-order:%d", o.ID))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	var ticket pjTicket
	e = db.GetContext(ctx, &ticket, "SELECT * FROM xl_study_pj_ticket WHERE uid=? AND request_id=?", o.UID, req.RequestID)
	if e == nil {
		if ticket.OrderID != o.ID || ticket.Content != req.Content {
			sendError(w, "该提交请求已使用，请查看原工单", 400)
			return
		}
		sendSuccess(w, pjReceipt{ticket.ID, ticket.State, "请查看原工单"}, "获取成功")
		return
	}
	if !errors.Is(e, sql.ErrNoRows) {
		sendError(w, "工单记录读取失败", 500)
		return
	}
	var open int
	if e = db.GetContext(ctx, &open, "SELECT COUNT(*) FROM xl_study_pj_ticket WHERE order_id=? AND state<>'rejected' AND status<>2", o.ID); e != nil {
		sendError(w, "工单状态读取失败", 500)
		return
	}
	if open > 0 {
		sendError(w, "该订单已有未结束工单，请在原工单中继续沟通", 400)
		return
	}
	result, e := db.ExecContext(ctx, "INSERT INTO xl_study_pj_ticket(order_id,uid,request_id,content) VALUES(?,?,?,?)", o.ID, o.UID, req.RequestID, req.Content)
	if e != nil {
		sendError(w, "工单记录保存失败", 500)
		return
	}
	id, e := result.LastInsertId()
	if e != nil {
		sendError(w, "工单编号读取失败", 500)
		return
	}
	data, e := c.ticketCreate(ctx, o.YID, pjTicketTitle(o.YID, req.RequestID), req.Content)
	state, message := "pending", "反馈已记录，上游结果待确认，请刷新原工单"
	upID := pjTicketUpID(data)
	if upID != "" && e == nil {
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET up_id=?,state='confirmed' WHERE id=?", upID, id); e == nil {
			state, message = "confirmed", "反馈已提交"
		}
	} else {
		var up *pjUpstreamError
		if errors.As(e, &up) && up.certain {
			if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET state='rejected',status=2 WHERE id=?", id); e == nil {
				state, message = "rejected", up.Error()
			}
		}
	}
	sendSuccess(w, pjReceipt{id, state, message}, "反馈请求已处理")
}

func pjTicketUpID(data gjson.Result) string {
	for _, key := range []string{"gid", "data.gid", "tid", "data.tid"} {
		value := data.Get(key)
		if !value.Exists() {
			continue
		}
		if id := pjTicketRemoteID(value); id != "" {
			return id
		}
		return ""
	}
	return ""
}

func pjTicketRemoteID(value gjson.Result) string {
	if value.Type != gjson.String && value.Type != gjson.Number {
		return ""
	}
	id := value.String()
	if value.Type == gjson.Number {
		id = value.Raw
		if strings.Trim(id, "0123456789") != "" {
			return ""
		}
	}
	if id == "" || len(id) > 80 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.:-") != "" {
		return ""
	}
	return id
}

func pjTicketTitle(yid, request string) string {
	return fmt.Sprintf("订单 %s 反馈 · %s", yid, request)
}

func pjRefreshTicket(ctx context.Context, c *pjClient, t pjTicket, o pjOrderRow) (pjTicket, error) {
	if !c.isPack {
		return t, nil
	}
	if t.UpID == "" && t.State == "pending" {
		// 只读查找丢失回执，绝不重发未确认的工单创建。
		matches := []gjson.Result{}
		for page := 1; page <= 20; page++ {
			list, e := c.call(ctx, "ticket_list", map[string]any{"yid": o.YID, "page": page, "limit": 20})
			if e != nil {
				return t, e
			}
			if !list.Get("data").IsArray() {
				return t, fmt.Errorf("工单列表格式尚未确认")
			}
			rows := list.Get("data").Array()
			if len(rows) == 0 {
				break
			}
			for _, item := range rows {
				if item.Get("yid").String() == o.YID && item.Get("title").String() == pjTicketTitle(o.YID, t.RequestID) {
					matches = append(matches, item)
				}
			}
			if len(rows) < 20 {
				break
			}
			if page == 20 {
				return t, fmt.Errorf("工单列表未完整读取，请联系管理员核对")
			}
		}
		if len(matches) != 1 {
			return t, fmt.Errorf("工单回执尚未唯一确认")
		}
		id := pjTicketUpID(matches[0])
		detail, e := c.ticketDetail(ctx, id)
		if e != nil {
			return t, e
		}
		msgs := detail.Get("data.messages").Array()
		if id == "" || pjTicketUpID(detail) != id || detail.Get("data.yid").String() != o.YID || detail.Get("data.title").String() != pjTicketTitle(o.YID, t.RequestID) || len(msgs) == 0 || msgs[0].Get("dir").String() != "user" || msgs[0].Get("body").String() != t.Content {
			return t, fmt.Errorf("工单内容尚未确认")
		}
		if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET up_id=?,state='confirmed' WHERE id=? AND state='pending'", id, t.ID); e != nil {
			return t, e
		}
		t.UpID = id
		t.State = "confirmed"
	}
	if t.UpID == "" {
		return t, fmt.Errorf("工单提交结果待确认")
	}
	data, e := c.ticketDetail(ctx, t.UpID)
	if e != nil {
		return t, e
	}
	remote := data.Get("data")
	if remote.Get("yid").String() != o.YID || pjTicketUpID(data) != t.UpID {
		return t, fmt.Errorf("工单关联订单尚未确认")
	}
	status64, validStatus := xtInteger(remote.Get("status"), 2)
	status := status64
	if !validStatus {
		return t, fmt.Errorf("工单状态无效")
	}
	if !remote.Get("messages").IsArray() {
		return t, fmt.Errorf("工单消息尚未完整返回")
	}
	messages := remote.Get("messages").Array()
	e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		for i, m := range messages {
			content := m.Get("body").String()
			id := pjTicketRemoteID(m.Get("id"))
			dir := m.Get("dir").String()
			if m.Get("body").Type != gjson.String || content == "" || id == "" || len([]rune(content)) > 6000 {
				continue
			}
			if i == 0 && dir == "user" && content == t.Content {
				continue
			}
			var exists int
			if e := tx.GetContext(ctx, &exists, "SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND remote_id=?", t.ID, id); e != nil {
				return e
			}
			if exists > 0 {
				continue
			}
			if dir != "user" && dir != "admin" && dir != "source" && dir != "up" {
				continue
			}
			sent := m.Get("sent_at").String()
			if _, e := time.Parse("2006-01-02 15:04:05", sent); e != nil {
				return fmt.Errorf("工单消息时间尚未确认")
			}
			if dir == "user" {
				var local pjTicketMessage
				e := tx.GetContext(ctx, &local, "SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND content=? AND is_admin=0 AND remote_id IS NULL AND state IN ('pending','confirmed') AND created_at<=? ORDER BY id LIMIT 1 FOR UPDATE", t.ID, content, sent)
				if e == nil {
					if _, e = tx.ExecContext(ctx, "UPDATE xl_study_pj_ticket_message SET remote_id=?,state='confirmed',created_at=? WHERE id=?", id, sent, local.ID); e != nil {
						return e
					}
					continue
				}
				if !errors.Is(e, sql.ErrNoRows) {
					return e
				}
			}
			remoteRequest := "remote-" + pjDigest([]string{t.UpID, id})[:48]
			if _, e := tx.ExecContext(ctx, "INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,remote_id,content,is_admin,is_source,state,created_at) VALUES(?,?,?,?,?,?,'confirmed',?)", t.ID, remoteRequest, id, content, dir == "admin", dir == "source" || dir == "up", sent); e != nil {
				return e
			}
		}
		if status != 2 {
			latest := []pjTicketMessage{}
			if e := tx.SelectContext(ctx, &latest, "SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND state='confirmed' ORDER BY created_at DESC,id DESC LIMIT 1", t.ID); e != nil {
				return e
			}
			if len(latest) > 0 {
				if latest[0].IsAdmin || latest[0].IsSource {
					status = 1
				} else {
					status = 0
				}
			}
		}
		_, e := tx.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET status=? WHERE id=?", status, t.ID)
		return e
	})
	if e == nil {
		t.Status = status
	}
	return t, e
}

func pjTicketDetailHandler(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	oid, oe := strconv.ParseInt(r.URL.Query().Get("order_id"), 10, 64)
	if e != nil || oe != nil || id <= 0 || oid <= 0 {
		sendError(w, "工单或关联订单无效", 400)
		return
	}
	ctx := r.Context()
	unlock, e := xtLock(ctx, fmt.Sprintf("pojie:ticket:%d", id))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	t, o, e := pjTicketForRequest(ctx, r, id)
	if e != nil || t.OrderID != oid {
		sendError(w, "工单不存在或无权访问", 404)
		return
	}
	c, e := pjNewClient(ctx)
	failed := e != nil
	if e == nil {
		if c.sourceID != o.SourceID {
			failed = true
		} else {
			t, e = pjRefreshTicket(ctx, c, t, o)
			failed = e != nil
		}
	}
	rows := []pjTicketMessage{}
	if e = db.SelectContext(ctx, &rows, "SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? ORDER BY created_at,id LIMIT 500", t.ID); e != nil {
		sendError(w, "工单消息读取失败", 500)
		return
	}
	canReply := t.State == "confirmed" && t.Status != 2 && c != nil && c.sourceID == o.SourceID && (c.isPack || xtIsAdmin(r))
	for _, m := range rows {
		if m.State == "pending" {
			canReply = false
		}
	}
	sendSuccess(w, map[string]any{"ticket": t, "messages": rows, "sync_failed": failed, "can_reply": canReply}, "获取成功")
}

func pjTicketReplyHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        int64  `json:"id" validate:"gt=0"`
		Content   string `json:"content" validate:"required,max=2000"`
		RequestID string `json:"request_id" validate:"required,uuid"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" {
		sendError(w, "请输入回复内容", 400)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
	defer cancel()
	unlock, e := xtLock(ctx, fmt.Sprintf("pojie:ticket:%d", req.ID))
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	defer unlock()
	t, o, e := pjTicketForRequest(ctx, r, req.ID)
	if e != nil {
		sendError(w, e.Error(), 404)
		return
	}
	c, e := pjNewClient(ctx)
	if e != nil {
		sendError(w, e.Error(), 400)
		return
	}
	if c.sourceID != o.SourceID {
		sendError(w, "订单货源已变化", 400)
		return
	}
	var old pjTicketMessage
	e = db.GetContext(ctx, &old, "SELECT * FROM xl_study_pj_ticket_message WHERE ticket_id=? AND request_id=?", t.ID, req.RequestID)
	if e == nil {
		if old.Content != req.Content {
			sendError(w, "回复请求已使用，请查看原消息", 400)
			return
		}
		sendSuccess(w, pjReceipt{old.ID, old.State, "请查看原消息"}, "获取成功")
		return
	}
	if !errors.Is(e, sql.ErrNoRows) {
		sendError(w, "回复状态读取失败", 500)
		return
	}
	if t.State != "confirmed" || t.UpID == "" || t.Status == 2 {
		sendError(w, "工单待确认或已结束，暂不能回复", 400)
		return
	}
	admin := xtIsAdmin(r)
	if !c.isPack && !admin {
		sendError(w, "当前上游未提供继续回复接口，请联系管理员处理", 400)
		return
	}
	var pending int
	if e = db.GetContext(ctx, &pending, "SELECT COUNT(*) FROM xl_study_pj_ticket_message WHERE ticket_id=? AND state='pending'", t.ID); e != nil {
		sendError(w, "回复状态读取失败", 500)
		return
	}
	if pending > 0 {
		sendError(w, "上一条回复结果待确认，请先刷新原工单", 400)
		return
	}
	if c.isPack {
		// Import all earlier echoes before reserving a new reply. Matching a later
		// lost acknowledgement by body alone could otherwise consume an old reply
		// whose text happens to be identical.
		t, e = pjRefreshTicket(ctx, c, t, o)
		if e != nil {
			sendError(w, "工单同步未完成，请刷新原工单后再回复", 400)
			return
		}
		if t.Status == 2 {
			sendError(w, "工单已结束，暂不能回复", 400)
			return
		}
	}
	if admin && !c.isPack {
		var id int64
		e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			result, e := tx.ExecContext(ctx, "INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,content,is_admin,state) VALUES(?,?,?,1,'confirmed')", t.ID, req.RequestID, req.Content)
			if e != nil {
				return e
			}
			id, e = result.LastInsertId()
			if e != nil {
				return e
			}
			_, e = tx.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET status=1 WHERE id=?", t.ID)
			return e
		})
		if e != nil {
			sendError(w, "客服回复保存失败，请使用原请求重试", 500)
			return
		}
		sendSuccess(w, pjReceipt{id, "confirmed", "客服回复已保存"}, "回复请求已处理")
		return
	}
	// 管理员在官方服务地址也按该订单的反馈方向向服务方发送补充。
	result, e := db.ExecContext(ctx, "INSERT INTO xl_study_pj_ticket_message(ticket_id,request_id,content,is_admin,state) VALUES(?,?,?,0,'pending')", t.ID, req.RequestID, req.Content)
	if e != nil {
		sendError(w, "回复记录保存失败", 500)
		return
	}
	id, e := result.LastInsertId()
	if e != nil {
		sendError(w, "回复编号读取失败", 500)
		return
	}
	state, message := "pending", "回复已记录，上游结果待确认，请刷新原工单"
	_, e = c.ticketReply(ctx, t.UpID, req.Content)
	if e == nil {
		e = RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
			if _, e := tx.ExecContext(ctx, "UPDATE xl_study_pj_ticket_message SET state='confirmed' WHERE id=?", id); e != nil {
				return e
			}
			_, e := tx.ExecContext(ctx, "UPDATE xl_study_pj_ticket SET status=0 WHERE id=?", t.ID)
			return e
		})
		if e == nil {
			state, message = "confirmed", "回复已提交"
		}
	} else {
		var up *pjUpstreamError
		if errors.As(e, &up) && up.certain {
			if _, e = db.ExecContext(ctx, "UPDATE xl_study_pj_ticket_message SET state='rejected' WHERE id=?", id); e == nil {
				state, message = "rejected", up.Error()
			}
		}
	}
	sendSuccess(w, pjReceipt{id, state, message}, "回复请求已处理")
}
