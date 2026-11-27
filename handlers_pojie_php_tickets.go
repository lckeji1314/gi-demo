package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

func pjPHPTicketData(ticket pjTicket, messages []pjTicketMessage) map[string]any {
	statusText := "待回复"
	if ticket.Status == 1 {
		statusText = "已回复"
	}
	if ticket.Status == 2 {
		statusText = "已结束"
	}
	data := map[string]any{"gid": ticket.ID, "yid": pjPHPYID(ticket.OrderID), "title": "订单 " + pjPHPYID(ticket.OrderID) + " 反馈", "status": ticket.Status, "status_text": statusText, "last_msg": ticket.Content, "has_upstream": ticket.State == "confirmed", "state": ticket.State, "addtime": ticket.CreatedAt, "uptime": ticket.UpdatedAt}
	if messages != nil {
		out := []map[string]any{{"id": "initial", "dir": "user", "body": ticket.Content, "images": []string{}, "sent_at": ticket.CreatedAt}}
		for _, msg := range messages {
			if msg.State != "confirmed" {
				continue
			}
			direction := "user"
			if msg.IsAdmin || msg.IsSource {
				direction = "up"
			}
			out = append(out, map[string]any{"id": strconv.FormatInt(msg.ID, 10), "dir": direction, "body": msg.Content, "images": []string{}, "sent_at": msg.CreatedAt})
			data["last_msg"] = msg.Content
		}
		data["messages"] = out
	}
	return data
}

func pjPHPTicketContent(input map[string]any, create bool) (string, error) {
	content := strings.TrimSpace(firstNonEmpty(copPHPString(input["question"]), copPHPString(input["content"])))
	if content == "" {
		return "", fmt.Errorf("请输入反馈内容")
	}
	if create {
		if title := strings.TrimSpace(copPHPString(input["title"])); title != "" {
			content = title + "\n" + content
		}
	}
	var images []string
	switch value := input["images"].(type) {
	case nil:
	case []string:
		images = value
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return "", fmt.Errorf("图片地址不正确")
			}
			images = append(images, text)
		}
	case string:
		if value != "" && pjPHPDecode(value, &images) != nil {
			return "", fmt.Errorf("图片地址不正确")
		}
	default:
		return "", fmt.Errorf("图片地址不正确")
	}
	if len(images) > 6 {
		return "", fmt.Errorf("图片数量过多")
	}
	for _, image := range images {
		u, e := url.Parse(image)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(image) > 1000 || strings.ContainsAny(image, "\r\n\t ") {
			return "", fmt.Errorf("图片地址不正确")
		}
		content += "\n" + image
	}
	if !utf8.ValidString(content) || utf8.RuneCountInString(content) > 2000 {
		return "", fmt.Errorf("反馈内容与图片地址合计不能超过 2000 字")
	}
	return content, nil
}

func pjPHPTicketRequest(uid int64, action string, id int64, content string, input map[string]any) (string, error) {
	reference := copPHPString(input["request_id"])
	if reference == "" {
		reference = pjDigest([]any{action, id, content})
	}
	return pjPHPRequestID(uid, reference)
}

func pjPHPTicketOwner(r *http.Request, id int64) (pjTicket, error) {
	var ticket pjTicket
	uid := mustGetUID(r)
	if db.GetContext(r.Context(), &ticket, "SELECT * FROM xl_study_pj_ticket WHERE id=? AND uid=?", id, uid) != nil {
		return ticket, fmt.Errorf("工单不存在或无权访问")
	}
	if _, err := pjGetOrder(r.Context(), ticket.OrderID, uid); err != nil {
		return ticket, err
	}
	return ticket, nil
}

func pjPHPTicketReceipt(w http.ResponseWriter, result gjson.Result, ticketID, orderID int64) {
	if !result.Get("success").Bool() {
		pjPHPRelay(w, result)
		return
	}
	state := result.Get("data.state").String()
	fields := map[string]any{"gid": ticketID, "upstream": state == "confirmed", "data": map[string]any{"gid": ticketID, "yid": pjPHPYID(orderID), "state": state}}
	if state == "pending" {
		fields["pending"] = true
	}
	code := 200
	if state != "confirmed" {
		code = 409
	}
	pjPHPWrite(w, state == "confirmed", code, firstNonEmpty(result.Get("data.message").String(), "工单处理结果待确认"), fields)
}

func pjPHPTicketAction(w http.ResponseWriter, r *http.Request, action string, input map[string]any) bool {
	switch action {
	case "ticket_submit", "ticket_list", "ticket_detail", "ticket_reply":
	default:
		return false
	}
	uid := mustGetUID(r)
	if action == "ticket_list" {
		pjPHPTicketList(w, r, input)
		return true
	}
	if action == "ticket_submit" {
		id, err := pjPHPOrderID(input["yid"])
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		if _, err = pjGetOrder(r.Context(), id, uid); err != nil {
			pjPHPError(w, err.Error(), 404)
			return true
		}
		content, err := pjPHPTicketContent(input, true)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		request, err := pjPHPTicketRequest(uid, action, id, content, input)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		result := pjPHPCall(r, pjTicketAddHandler, map[string]any{"order_id": id, "content": content, "request_id": request}, nil)
		pjPHPTicketReceipt(w, result, result.Get("data.id").Int(), id)
		return true
	}
	id, err := pjPHPInt(input["gid"], 0, 2147483647)
	if err != nil || id == 0 {
		pjPHPError(w, "工单编号不正确", 400)
		return true
	}
	ticket, err := pjPHPTicketOwner(r, int64(id))
	if err != nil {
		pjPHPError(w, err.Error(), 404)
		return true
	}
	if action == "ticket_reply" {
		content, err := pjPHPTicketContent(input, false)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		request, err := pjPHPTicketRequest(uid, action, ticket.ID, content, input)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		// A docking administrator is still a customer. Never turn its reply into
		// the existing web handler's local administrator answer for a direct source.
		client, err := pjNewClient(r.Context())
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return true
		}
		if !client.isPack {
			pjPHPError(w, "当前上游未提供继续回复接口，请联系管理员处理", 400)
			return true
		}
		result := pjPHPCall(r, pjTicketReplyHandler, map[string]any{"id": ticket.ID, "content": content, "request_id": request}, nil)
		pjPHPTicketReceipt(w, result, ticket.ID, ticket.OrderID)
		return true
	}
	result := pjPHPCall(r, pjTicketDetailHandler, nil, url.Values{"id": {strconv.FormatInt(ticket.ID, 10)}, "order_id": {strconv.FormatInt(ticket.OrderID, 10)}})
	if !result.Get("success").Bool() {
		pjPHPRelay(w, result)
		return true
	}
	var detail struct {
		Ticket     pjTicket          `json:"ticket"`
		Messages   []pjTicketMessage `json:"messages"`
		SyncFailed bool              `json:"sync_failed"`
	}
	if pjPHPDecode(result.Get("data").Raw, &detail) != nil {
		pjPHPError(w, "工单资料不可读取", 500)
		return true
	}
	data := pjPHPTicketData(detail.Ticket, append([]pjTicketMessage{}, detail.Messages...))
	data["sync_failed"] = detail.SyncFailed
	pjPHPWrite(w, true, 200, "获取成功", map[string]any{"data": data})
	return true
}

func pjPHPTicketList(w http.ResponseWriter, r *http.Request, input map[string]any) {
	page, err := pjPHPInt(input["page"], 1, 100000)
	if err != nil {
		pjPHPError(w, err.Error(), 400)
		return
	}
	where, args := "t.uid=? AND o.uid=?", []any{mustGetUID(r), mustGetUID(r)}
	if raw := copPHPString(input["yid"]); raw != "" {
		id, err := pjPHPOrderID(raw)
		if err != nil {
			pjPHPError(w, err.Error(), 400)
			return
		}
		where += " AND t.order_id=?"
		args = append(args, id)
	}
	if raw := copPHPString(input["status"]); raw != "" {
		if raw != "0" && raw != "1" && raw != "2" {
			pjPHPError(w, "工单状态不正确", 400)
			return
		}
		where += " AND t.status=?"
		args = append(args, raw)
	}
	var total int
	join := " FROM xl_study_pj_ticket t JOIN xl_study_pj_order o ON o.id=t.order_id WHERE " + where
	if db.GetContext(r.Context(), &total, "SELECT COUNT(*)"+join, args...) != nil {
		pjPHPError(w, "工单列表读取失败", 500)
		return
	}
	rows := []pjTicket{}
	args = append(args, 20, (page-1)*20)
	if db.SelectContext(r.Context(), &rows, "SELECT t.*"+join+" ORDER BY t.id DESC LIMIT ? OFFSET ?", args...) != nil {
		pjPHPError(w, "工单列表读取失败", 500)
		return
	}
	list := []map[string]any{}
	for _, row := range rows {
		list = append(list, pjPHPTicketData(row, nil))
	}
	pjPHPWrite(w, true, 200, "获取成功", map[string]any{"data": list, "total": total, "page": page})
}
