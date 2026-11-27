package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

func xtPHPTicketData(ticket xtTicket) map[string]any {
	data := map[string]any{"id": strconv.FormatInt(ticket.ID, 10), "order_id": strconv.FormatInt(ticket.OrderID, 10), "content": ticket.Content, "status": ticket.Status, "created_at": ticket.CreatedAt, "updated_at": ticket.UpdatedAt}
	replies := []map[string]any{}
	for _, reply := range xtTicketMessages(ticket) {
		if reply.IsInitial || reply.State != "confirmed" {
			continue
		}
		created, _ := xtReplyTime(reply.CreatedAt)
		replies = append(replies, map[string]any{"id": reply.ID, "content": reply.Content, "is_admin": reply.IsAdmin, "created_at": reply.CreatedAt, "created_time": created.Unix()})
	}
	data["replies"] = replies
	return data
}

func xtPHPTicketAction(w http.ResponseWriter, r *http.Request, action string, input map[string]any) bool {
	switch action {
	case "tickets", "ticket_detail", "submit_ticket", "ticket_reply", "ticket_close":
	default:
		return false
	}
	uid := mustGetUID(r)
	if action == "tickets" {
		page, limit := xtPHPPagination(input)
		where := " WHERE t.uid=? AND o.uid=?"
		args := []any{uid, uid}
		if order := copPHPString(input["order_id"]); order != "" {
			id, err := strconv.ParseInt(order, 10, 64)
			if err != nil || id <= 0 {
				xtPHPError(w, "订单编号不正确", 400)
				return true
			}
			where += " AND t.order_id=?"
			args = append(args, id)
		}
		var total int
		if db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM xl_study_xt_ticket t JOIN xl_study_xt_order o ON o.id=t.order_id"+where, args...) != nil {
			xtPHPError(w, "读取工单失败", 500)
			return true
		}
		rows := []xtTicket{}
		args = append(args, limit, (page-1)*limit)
		if db.SelectContext(r.Context(), &rows, xtTicketSelect+where+" ORDER BY t.id DESC LIMIT ? OFFSET ?", args...) != nil {
			xtPHPError(w, "读取工单失败", 500)
			return true
		}
		list := []map[string]any{}
		for _, ticket := range rows {
			data := xtPHPTicketData(xtDecodeTicket(ticket))
			delete(data, "replies")
			list = append(list, data)
		}
		xtPHPWrite(w, true, 200, "获取成功", map[string]any{"list": list, "pagination": map[string]int{"page": page, "limit": limit, "total": total, "last_page": max(1, (total+limit-1)/limit)}}, nil)
		return true
	}
	if action == "submit_ticket" {
		id, err := xtPHPOrderID(input)
		if err != nil {
			xtPHPError(w, err.Error(), 400)
			return true
		}
		if _, err := xtGetOrder(r.Context(), id, uid); err != nil {
			xtPHPError(w, err.Error(), 404)
			return true
		}
		requestID, err := xtPHPRequestID(input)
		if err != nil {
			xtPHPError(w, err.Error(), 400)
			return true
		}
		result := xtPHPCall(r, xtTicketAddHandler, map[string]any{"order_id": id, "content": copPHPString(input["content"]), "request_id": requestID})
		if !result.Get("success").Bool() {
			xtPHPRelay(w, result)
			return true
		}
		pending := result.Get("data.state").String() != "confirmed"
		xtPHPWrite(w, true, 200, result.Get("data.message").String(), map[string]any{"id": result.Get("data.id").String(), "order_id": strconv.FormatInt(id, 10), "pending": pending}, nil)
		return true
	}
	id, err := strconv.ParseInt(copPHPString(input["id"]), 10, 64)
	if err != nil || id <= 0 {
		xtPHPError(w, "工单编号不正确", 400)
		return true
	}
	ticket, err := xtGetTicket(r.Context(), id, uid)
	if err != nil {
		xtPHPError(w, err.Error(), 404)
		return true
	}
	if action == "ticket_reply" {
		requestID, err := xtPHPRequestID(input)
		if err != nil {
			xtPHPError(w, err.Error(), 400)
			return true
		}
		result := xtPHPCall(r, xtTicketReplyHandler, map[string]any{"id": id, "content": copPHPString(input["content"]), "request_id": requestID})
		if !result.Get("success").Bool() {
			xtPHPRelay(w, result)
			return true
		}
		state := result.Get("data.state").String()
		xtPHPWrite(w, state == "confirmed", func() int {
			if state == "confirmed" {
				return 200
			}
			return 409
		}(), result.Get("data.message").String(), map[string]any{"id": strconv.FormatInt(id, 10), "pending": state == "pending"}, map[string]any{"operation_state": state})
		return true
	}
	if action == "ticket_close" {
		xtPHPCloseTicket(w, r, ticket)
		return true
	}
	request := r.Clone(r.Context())
	target := *r.URL
	request.URL = &target
	request.URL.RawQuery = url.Values{"id": {strconv.FormatInt(id, 10)}, "order_id": {strconv.FormatInt(ticket.OrderID, 10)}}.Encode()
	result := xtPHPCall(request, xtTicketDetailHandler, nil)
	if !result.Get("success").Bool() {
		xtPHPRelay(w, result)
		return true
	}
	var detail struct {
		Ticket     xtTicket  `json:"ticket"`
		Messages   []xtReply `json:"messages"`
		SyncFailed bool      `json:"sync_failed"`
	}
	if json.Unmarshal([]byte(result.Get("data").Raw), &detail) != nil {
		xtPHPError(w, "工单回执格式不正确", 500)
		return true
	}
	detail.Ticket.Replies = detail.Messages
	data := xtPHPTicketData(detail.Ticket)
	data["sync_failed"] = detail.SyncFailed
	xtPHPWrite(w, true, 200, "获取成功", data, nil)
	return true
}

func xtPHPCloseTicket(w http.ResponseWriter, r *http.Request, ticket xtTicket) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 100*time.Second)
	defer cancel()
	unlock, err := xtLock(ctx, fmt.Sprintf("xingtu:ticket:%d", ticket.ID))
	if err != nil {
		xtPHPError(w, err.Error(), 400)
		return
	}
	defer unlock()
	ticket, err = xtGetTicket(ctx, ticket.ID, mustGetUID(r))
	if err != nil {
		xtPHPError(w, err.Error(), 404)
		return
	}
	if ticket.Status != 3 {
		client, e := xtNewClient(ctx)
		if e != nil {
			xtPHPError(w, e.Error(), 400)
			return
		}
		ticket, _, e = xtResolveTicket(ctx, client, ticket)
		if e != nil {
			xtPHPError(w, e.Error(), 400)
			return
		}
		if _, e = client.call(ctx, "ticket_close", url.Values{"id": {ticket.YID}}); e != nil {
			xtPHPError(w, e.Error(), 409)
			return
		}
		ticket.Status = 3
		if xtSaveTicketThread(ctx, ticket) != nil {
			xtPHPError(w, "上游工单已处理，本地状态待核对", 409)
			return
		}
	}
	xtPHPWrite(w, true, 200, "工单已关闭", map[string]any{"id": strconv.FormatInt(ticket.ID, 10), "status": 3}, nil)
}
