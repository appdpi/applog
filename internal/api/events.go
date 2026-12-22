package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	unacked := q.Get("unacked") == "1" || q.Get("unacked") == "true"
	rows, err := s.st.ListSystemEvents(r.Context(), strings.TrimSpace(q.Get("kind")),
		strings.TrimSpace(q.Get("level")), unacked, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询系统事件失败")
		return
	}
	n, _ := s.st.UnackedEventCount(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "unacked": n})
}

func (s *Server) handleAckEvents(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	n, err := s.st.AckSystemEvents(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "标记已读失败")
		return
	}
	s.audit(r, "event_ack", "events", "ok", fmt.Sprintf("id=%d count=%d", id, n))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": n})
}

// handleNotifyTest 发送一条测试事件（走真实事件/webhook 链路）。
func (s *Server) handleNotifyTest(w http.ResponseWriter, r *http.Request) {
	created, err := s.st.EmitSystemEvent(r.Context(), "info", "test", "manual",
		"测试通知", map[string]any{"source": "admin-notify-test"})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建测试事件失败")
		return
	}
	s.audit(r, "notify_test", "notify", "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "created": created})
}

func (s *Server) handleNotifyDeliveries(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.st.ListNotifyDeliveries(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询投递记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// handleSenderCoverage 返回各发送端关键字段填充率。
func (s *Server) handleSenderCoverage(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.SenderCoverage(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询字段覆盖失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}
