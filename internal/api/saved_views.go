package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleListSavedViews(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListSavedViews(r.Context(), claimsFrom(r).Sub)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询保存视图失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleCreateSavedView(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string         `json:"name"`
		Path   string         `json:"path"`
		Params map[string]any `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || !strings.HasPrefix(req.Path, "/") {
		writeErr(w, http.StatusBadRequest, "name 不能为空，path 必须以 / 开头")
		return
	}
	raw, _ := json.Marshal(req.Params)
	view, err := s.st.CreateSavedView(r.Context(), claimsFrom(r).Sub, req.Name, req.Path, string(raw))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "保存视图失败")
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleDeleteSavedView(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.st.DeleteSavedView(r.Context(), id, claimsFrom(r).Sub); err != nil {
		writeErr(w, http.StatusNotFound, "保存视图不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
