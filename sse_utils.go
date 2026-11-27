package main

import (
	"fmt"
	"net/http"
	"time"

	json "github.com/goccy/go-json"
)

const defaultSSEHeartbeatInterval = 15 * time.Second

// SSEWriter 统一处理 SSE header、事件写入、心跳与 flush。
// 业务 handler 只负责决定发送什么事件，避免每个文件重复设置 header / Flush / 心跳格式。
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

func NewSSEWriter(w http.ResponseWriter) (*SSEWriter, error) {
	setSSEHeaders(w)
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("SSE not supported")
	}
	return &SSEWriter{w: w, flusher: flusher}, nil
}

func (s *SSEWriter) Event(eventType string, data interface{}) {
	if s == nil {
		return
	}
	_ = s.WriteEvent(eventType, data)
}

func (s *SSEWriter) EventWithID(id string, eventType string, data interface{}) {
	if s == nil {
		return
	}
	_ = s.WriteEventWithID(id, eventType, data)
}

func (s *SSEWriter) WriteEvent(eventType string, data interface{}) error {
	if s == nil {
		return nil
	}
	return writeSSEEventWithID(s.w, s.flusher, "", eventType, data)
}

func (s *SSEWriter) WriteEventWithID(id string, eventType string, data interface{}) error {
	if s == nil {
		return nil
	}
	return writeSSEEventWithID(s.w, s.flusher, id, eventType, data)
}

func (s *SSEWriter) Error(message string) {
	if s == nil || message == "" {
		return
	}
	_ = s.WriteEvent("error", map[string]string{"message": message})
}

func (s *SSEWriter) Heartbeat(eventType string, data interface{}) {
	if s == nil {
		return
	}
	if eventType == "" {
		eventType = "heartbeat"
	}
	_ = s.WriteEvent(eventType, data)
}

// KeepAlive 发送 SSE 注释帧。注释会产生网络字节以保持连接活跃，但不会触发任何
// message/event 回调，因此不会被客户端误当成业务数据。
func (s *SSEWriter) KeepAlive() {
	if s == nil {
		return
	}
	_ = s.RawString(": keep-alive\n\n")
}

func (s *SSEWriter) Raw(line []byte) error {
	if s == nil {
		return nil
	}
	if len(line) == 0 {
		return nil
	}
	if _, err := s.w.Write(line); err != nil {
		return err
	}
	s.Flush()
	return nil
}

func (s *SSEWriter) RawString(line string) error {
	if line == "" {
		return nil
	}
	return s.Raw([]byte(line))
}

func (s *SSEWriter) Flush() {
	if s == nil || s.flusher == nil {
		return
	}
	s.flusher.Flush()
}

func setSSEHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Accel-Buffering", "no")
}

func sendSSEEvent(w http.ResponseWriter, flusher http.Flusher, eventType string, data interface{}) {
	_ = writeSSEEventWithID(w, flusher, "", eventType, data)
}

func sendSSEEventWithID(w http.ResponseWriter, flusher http.Flusher, id string, eventType string, data interface{}) {
	_ = writeSSEEventWithID(w, flusher, id, eventType, data)
}

func writeSSEEventWithID(w http.ResponseWriter, flusher http.Flusher, id string, eventType string, data interface{}) error {
	if eventType == "" {
		eventType = "message"
	}
	jsonData, _ := json.Marshal(data)
	if id != "" {
		if _, err := fmt.Fprintf(w, "id: %s\n", id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, jsonData); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}
	return nil
}
