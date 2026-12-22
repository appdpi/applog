package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/suling/applog/internal/store"
)

// handleListSenders 返回全部发送端配置（名称/停用/令牌前缀/设备数），不计算存储占用。
func (s *Server) handleListSenders(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListSenders(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询发送端失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// handleSenderStorage 按需估算单个发送端的存储占用；页面点击“计算占用”时调用。
func (s *Server) handleSenderStorage(w http.ResponseWriter, r *http.Request) {
	sender := strings.TrimSpace(r.PathValue("sender"))
	if !validSenderID(sender) {
		writeErr(w, http.StatusBadRequest, "sender 非法（1–64 位字母/数字/._:-）")
		return
	}
	bytes, err := s.st.SenderStorageBytesFor(r.Context(), sender)
	if err != nil {
		if errors.Is(err, store.ErrSenderNotFound) {
			writeErr(w, http.StatusNotFound, "发送端不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "估算发送端存储失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sender": sender, "storage_bytes": bytes})
}

// handleUpdateSender 修改发送端名称/停用/备注；PATCH 语义，未提供的字段不改。
func (s *Server) handleUpdateSender(w http.ResponseWriter, r *http.Request) {
	sender := strings.TrimSpace(r.PathValue("sender"))
	if !validSenderID(sender) {
		writeErr(w, http.StatusBadRequest, "sender 非法（1–64 位字母/数字/._:-）")
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Enabled     *bool   `json:"enabled"`
		Note        *string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	patch := store.SenderPatch{}
	detail := []string{}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if utf8.RuneCountInString(name) > 40 {
			writeErr(w, http.StatusBadRequest, "名称最多 40 个字符")
			return
		}
		patch.DisplayName = &name
		detail = append(detail, "name="+name)
	}
	if req.Enabled != nil {
		patch.Enabled = req.Enabled
		detail = append(detail, "enabled="+boolText(*req.Enabled))
	}
	if req.Note != nil {
		note := strings.TrimSpace(*req.Note)
		if utf8.RuneCountInString(note) > 120 {
			writeErr(w, http.StatusBadRequest, "备注最多 120 个字符")
			return
		}
		patch.Note = &note
		detail = append(detail, "note="+note)
	}
	if patch.DisplayName == nil && patch.Enabled == nil && patch.Note == nil {
		writeErr(w, http.StatusBadRequest, "没有需要修改的字段")
		return
	}
	if err := s.st.UpdateSender(r.Context(), sender, patch); err != nil {
		s.audit(r, "sender_update", sender, "error", err.Error())
		writeErr(w, http.StatusInternalServerError, "更新发送端失败")
		return
	}
	s.audit(r, "sender_update", sender, "ok", strings.Join(detail, ","))
	rows, err := s.st.ListSenders(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"sender": sender})
		return
	}
	for _, row := range rows {
		if row.Sender == sender {
			writeJSON(w, http.StatusOK, row)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sender": sender})
}

// handleDeleteSender 硬删除发送端数据与配置；共享的接入批次、审计/导出记录保留。
func (s *Server) handleDeleteSender(w http.ResponseWriter, r *http.Request) {
	sender := strings.TrimSpace(r.PathValue("sender"))
	if !validSenderID(sender) {
		writeErr(w, http.StatusBadRequest, "sender 非法（1–64 位字母/数字/._:-）")
		return
	}
	if !s.maintenanceMu.TryLock() {
		writeErr(w, http.StatusConflict, "维护或删除任务正在执行，请稍后再试")
		return
	}
	defer s.maintenanceMu.Unlock()
	if err := s.st.DeleteSenderAll(r.Context(), sender); err != nil {
		s.audit(r, "sender_delete", sender, "error", err.Error())
		if errors.Is(err, store.ErrSenderNotFound) {
			writeErr(w, http.StatusNotFound, "发送端不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "删除发送端失败")
		return
	}
	s.audit(r, "sender_delete", sender, "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleIssueSenderToken 生成/轮换发送端令牌；明文只在响应里返回一次。
func (s *Server) handleIssueSenderToken(w http.ResponseWriter, r *http.Request) {
	sender := strings.TrimSpace(r.PathValue("sender"))
	if !validSenderID(sender) {
		writeErr(w, http.StatusBadRequest, "sender 非法")
		return
	}
	var req struct {
		GraceDays int `json:"grace_days"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	token, prefix, prevUntil, err := s.st.IssueSenderToken(r.Context(), sender, req.GraceDays)
	if err != nil {
		s.audit(r, "token_issue", sender, "error", err.Error())
		writeErr(w, http.StatusInternalServerError, "生成令牌失败")
		return
	}
	s.audit(r, "token_issue", sender, "ok", "prefix="+prefix)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token, "prefix": prefix, "prev_token_expires_at": prevUntil,
	})
}

// handleRevokeSenderToken 吊销发送端令牌。
func (s *Server) handleRevokeSenderToken(w http.ResponseWriter, r *http.Request) {
	sender := strings.TrimSpace(r.PathValue("sender"))
	if !validSenderID(sender) {
		writeErr(w, http.StatusBadRequest, "sender 非法")
		return
	}
	if err := s.st.RevokeSenderToken(r.Context(), sender); err != nil {
		s.audit(r, "token_revoke", sender, "error", err.Error())
		writeErr(w, http.StatusInternalServerError, "吊销令牌失败")
		return
	}
	s.audit(r, "token_revoke", sender, "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func validSenderID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == ':' || r == '-':
		default:
			return false
		}
	}
	return true
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
