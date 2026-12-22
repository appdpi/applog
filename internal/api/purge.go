package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/suling/applog/internal/store"
)

// handlePurgeSenders 返回范围删除可选的发送端，供 admin 与 data_admin 共用。
func (s *Server) handlePurgeSenders(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.ListSenders(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询发送端失败")
		return
	}
	type option struct {
		Sender      string `json:"sender"`
		DisplayName string `json:"display_name"`
		Enabled     bool   `json:"enabled"`
	}
	out := make([]option, 0, len(rows))
	for _, row := range rows {
		out = append(out, option{Sender: row.Sender, DisplayName: row.DisplayName, Enabled: row.Enabled})
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": out})
}

// handlePurgePreview 预览范围删除：返回各模块行数/估算字节/是否可整分区删除。
func (s *Server) handlePurgePreview(w http.ResponseWriter, r *http.Request) {
	var req store.PurgeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	preview, err := s.st.PreviewPurge(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

// handlePurgeCreate 创建并异步执行删除任务；同一时间只允许一个删除任务。
func (s *Server) handlePurgeCreate(w http.ResponseWriter, r *http.Request) {
	var req store.PurgeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	requester := claimsFrom(r).Sub
	if requester == "" {
		requester = "admin"
	}
	id, err := s.st.CreatePurgeJob(r.Context(), requester, req)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(r, "purge", "range", "ok",
		fmt.Sprintf("job=%d scope=%s sender=%s modules=%s from=%v to=%v",
			id, req.Scope, req.Sender, strings.Join(req.Modules, ","), req.From, req.To))
	go func() {
		s.maintenanceMu.Lock()
		defer s.maintenanceMu.Unlock()
		if err := s.st.RunPurgeJob(context.Background(), id); err != nil {
			log.Printf("删除任务 %d 失败: %v", id, err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id})
}

// handlePurgeJobs 返回最近的删除任务。
func (s *Server) handlePurgeJobs(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	jobs, err := s.st.ListPurgeJobs(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询删除任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": jobs})
}

func (s *Server) handlePurgeJob(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id <= 0 {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	job, err := s.st.GetPurgeJob(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// handlePurgeCancel 取消尚未开始的任务。
func (s *Server) handlePurgeCancel(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id <= 0 {
		writeErr(w, http.StatusBadRequest, "id 非法")
		return
	}
	ok, err := s.st.CancelPurgeJob(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "取消任务失败")
		return
	}
	if !ok {
		writeErr(w, http.StatusConflict, "任务已开始或已结束，无法取消")
		return
	}
	s.audit(r, "purge", "range", "ok", fmt.Sprintf("cancelled job=%d", id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
