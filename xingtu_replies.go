package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/tidwall/gjson"
)

type xtReply struct {
	ID          string `json:"id"`
	Content     string `json:"content"`
	IsAdmin     int    `json:"is_admin"`
	IsSource    int    `json:"is_source,omitempty"`
	IsInitial   bool   `json:"is_initial,omitempty"`
	State       string `json:"state"`
	Message     string `json:"message,omitempty"`
	CreatedAt   string `json:"created_at"`
	RequestID   string `json:"request_id,omitempty"`
	UpstreamKey string `json:"upstream_key,omitempty"`
}

type xtTicketThread struct {
	Format  string    `json:"format"`
	Content string    `json:"content"`
	Replies []xtReply `json:"replies"`
}

// 原工单的 content 兼容纯文本；新增记录和继续回复保存为完整对话。
func xtDecodeTicket(ticket xtTicket) xtTicket {
	ticket.Replies = []xtReply{}
	var thread xtTicketThread
	if json.Unmarshal([]byte(ticket.Content), &thread) == nil && thread.Format == "xingtu-thread-v1" && thread.Content != "" && thread.Replies != nil {
		ticket.Content, ticket.Replies = thread.Content, thread.Replies
	}
	return ticket
}

func xtEncodeTicket(ticket xtTicket) (string, error) {
	replies := ticket.Replies
	if replies == nil {
		replies = []xtReply{}
	}
	body, err := json.Marshal(xtTicketThread{"xingtu-thread-v1", ticket.Content, replies})
	if err != nil || len(body) > 65535 {
		return "", fmt.Errorf("工单内容超出保存范围，请关闭后提交新反馈")
	}
	return string(body), nil
}

func xtSaveTicketThread(ctx context.Context, ticket xtTicket) error {
	content, err := xtEncodeTicket(ticket)
	if err != nil {
		return err
	}
	result, err := db.ExecContext(ctx, "UPDATE xl_study_xt_ticket SET content=?,status=?,updated_at=NOW() WHERE id=? AND uid=?", content, ticket.Status, ticket.ID, ticket.UID)
	if err != nil {
		return fmt.Errorf("工单回复保存失败")
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return fmt.Errorf("工单回复保存失败")
	}
	return nil
}

func xtReplyReceipt(ticketID int64, reply xtReply) xtReceipt {
	message := "回复已发送"
	if reply.State == "pending" {
		message = "回复已保存，发送结果待核对，请刷新回复，勿重复发送"
	}
	if reply.State == "rejected" {
		message = firstNonEmpty(reply.Message, "回复未受理")
	}
	return xtReceipt{ticketID, reply.State, message}
}

func xtTicketReplyHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        int64  `json:"id" validate:"gt=0"`
		Content   string `json:"content" validate:"required,max=500"`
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
	uid := mustGetUID(r)
	result, err, _ := xtWrites.Do(fmt.Sprintf("ticket-reply:%d:%d:%s", uid, req.ID, xtDigest(req)), func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
		defer cancel()
		unlock, err := xtLock(ctx, fmt.Sprintf("xingtu:ticket:%d", req.ID))
		if err != nil {
			return nil, err
		}
		defer unlock()
		ticket, err := xtGetTicket(ctx, req.ID, uid)
		if err != nil {
			return nil, err
		}
		for _, previous := range ticket.Replies {
			if previous.RequestID == req.RequestID {
				if previous.Content != req.Content {
					return nil, fmt.Errorf("该请求已有回复记录，请查看原工单")
				}
				return xtReplyReceipt(ticket.ID, previous), nil
			}
		}
		if ticket.Status == 3 {
			return nil, fmt.Errorf("工单已关闭")
		}
		c, err := xtNewClient(ctx)
		if err != nil {
			return nil, err
		}
		ticket, _, err = xtResolveTicket(ctx, c, ticket)
		if err != nil {
			return nil, err
		}
		reply := xtReply{ID: req.RequestID, RequestID: req.RequestID, Content: req.Content, State: "pending", CreatedAt: time.Now().Format("2006-01-02 15:04:05")}
		ticket.Replies = append(ticket.Replies, reply)
		if err = xtSaveTicketThread(ctx, ticket); err != nil {
			return nil, err
		}
		_, callErr := c.call(ctx, "ticket_reply", url.Values{"id": {ticket.YID}, "content": {req.Content}, "request_id": {c.upperRequestID(uid, "ticket_reply", req.RequestID)}})
		var upstream *xtUpstreamError
		if callErr != nil && (!errors.As(callErr, &upstream) || !upstream.certain) {
			return xtReplyReceipt(ticket.ID, reply), nil
		}
		reply.State = "confirmed"
		if callErr != nil {
			reply.State, reply.Message = "rejected", xtLimitText(callErr.Error(), 500)
		}
		ticket.Replies[len(ticket.Replies)-1] = reply
		if err = xtSaveTicketThread(ctx, ticket); err != nil {
			reply.State = "pending"
		}
		return xtReplyReceipt(ticket.ID, reply), nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, result, "回复请求已处理")
}

func xtReplyTime(value string) (time.Time, bool) {
	if len(value) == 10 || len(value) == 13 {
		if timestamp, err := strconv.ParseInt(value, 10, 64); err == nil && timestamp > 0 {
			if len(value) == 13 {
				timestamp /= 1000
			}
			return time.Unix(timestamp, 0).In(time.Local), true
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		if result, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return result.In(time.Local), true
		}
	}
	return time.Time{}, false
}

func xtRemoteReplies(data gjson.Result) ([]xtReply, error) {
	values := data.Get("replies")
	if values.Exists() && !values.IsArray() {
		return nil, fmt.Errorf("上游回复格式不正确")
	}
	replies := []xtReply{}
	for _, item := range values.Array() {
		content := strings.TrimSpace(item.Get("content").String())
		created, valid := xtReplyTime(firstNonEmpty(item.Get("created_time").String(), item.Get("created_at").String()))
		if !item.IsObject() || item.Get("content").Type != gjson.String || content == "" || !valid {
			return nil, fmt.Errorf("上游回复内容或时间不完整")
		}
		isAdmin := xtFlag(item.Get("is_admin"))
		key := xtDigest([]any{content, created.Unix(), isAdmin})
		if id := item.Get("id").String(); id != "" {
			key = xtDigest([]string{"id", id})
		}
		replies = append(replies, xtReply{ID: key, UpstreamKey: key, Content: content, IsAdmin: isAdmin, IsSource: 1, State: "confirmed", CreatedAt: created.Format("2006-01-02 15:04:05")})
	}
	return replies, nil
}

func xtMergeReplies(local, remote []xtReply) []xtReply {
	known := map[string]bool{}
	for _, reply := range local {
		if reply.UpstreamKey != "" {
			known[reply.UpstreamKey] = true
		}
	}
	for _, reply := range remote {
		if known[reply.UpstreamKey] {
			continue
		}
		match, closest := -1, 10*time.Minute+time.Second
		created, _ := xtReplyTime(reply.CreatedAt)
		for i, item := range local {
			if reply.IsInitial || item.RequestID == "" || item.UpstreamKey != "" || item.State == "rejected" || item.Content != reply.Content {
				continue
			}
			timestamp, valid := xtReplyTime(item.CreatedAt)
			if !valid {
				continue
			}
			difference := timestamp.Sub(created)
			if difference < 0 {
				difference = -difference
			}
			if difference < closest {
				match, closest = i, difference
			}
		}
		if match >= 0 {
			local[match].UpstreamKey, local[match].State, local[match].Message = reply.UpstreamKey, "confirmed", ""
		} else {
			local = append(local, reply)
		}
		known[reply.UpstreamKey] = true
	}
	sort.SliceStable(local, func(i, j int) bool { return local[i].CreatedAt < local[j].CreatedAt })
	return local
}

// 首条问题可能包含在上游 replies 中。只匹配工单创建时间，避免吞掉后来发送的相同内容。
func xtMarkInitialReply(ticket *xtTicket, data gjson.Result) {
	for _, reply := range ticket.Replies {
		if reply.IsInitial {
			return
		}
	}
	created, valid := xtReplyTime(firstNonEmpty(data.Get("created_time").String(), data.Get("created_at").String(), ticket.CreatedAt))
	if !valid {
		return
	}
	for i, reply := range ticket.Replies {
		timestamp, valid := xtReplyTime(reply.CreatedAt)
		if reply.RequestID == "" && reply.UpstreamKey != "" && reply.Content == ticket.Content && valid && timestamp.Equal(created) {
			ticket.Replies[i].IsInitial = true
			return
		}
	}
}

func xtTicketMessages(ticket xtTicket) []xtReply {
	state := "confirmed"
	if ticket.Status == 0 {
		state = "pending"
	}
	messages := []xtReply{{ID: fmt.Sprintf("question-%d", ticket.ID), Content: ticket.Content, CreatedAt: ticket.CreatedAt, IsInitial: true, State: state}}
	for _, reply := range ticket.Replies {
		if !reply.IsInitial {
			if reply.RequestID == "" && reply.UpstreamKey != "" {
				reply.IsSource = 1
			}
			messages = append(messages, reply)
		}
	}
	// JSON 中的保存顺序相当于本地消息的插入顺序，同一秒内保持该顺序，不用随机 UUID 排序。
	return messages
}
