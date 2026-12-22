package api

import (
	"encoding/json"
	"net/http"

	"github.com/suling/applog/internal/store"
)

// handleAppCoverage 返回应用命名覆盖率与缺失样本。
func (s *Server) handleAppCoverage(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.AppCoverage(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询应用覆盖失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetAnomalyThresholds(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.LoadAnomalyThresholdsStrict(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取异常阈值失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSaveAnomalyThresholds(w http.ResponseWriter, r *http.Request) {
	var req store.AnomalyThresholds
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if err := s.st.SaveAnomalyThresholds(r.Context(), req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	clearAnomalyCache()
	s.audit(r, "settings_update", "anomalies", "ok", "")
	out, err := s.st.LoadAnomalyThresholdsStrict(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取已保存的异常阈值失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
