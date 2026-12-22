package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/suling/applog/internal/store"
)

// handleQuerySettings 返回「查询界面」配置（全站时间选择器读取）。
func (s *Server) handleQuerySettings(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.GetQuerySettings(r.Context())
	if err != nil {
		log.Printf("读取查询配置失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "读取配置失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSaveQuerySettings 保存配置（仅管理员）。
func (s *Server) handleSaveQuerySettings(w http.ResponseWriter, r *http.Request) {
	var in store.QuerySettings
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "参数格式错误")
		return
	}
	if err := store.ValidatePresets(in.Presets); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Default = in.NormalizeDefault()
	before, _ := s.st.GetQuerySettings(r.Context())
	if err := s.st.SaveQuerySettings(r.Context(), in); err != nil {
		log.Printf("保存查询配置失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	// 排除口径变化时，重算最近 7 天聚合，保证图表立即与明细一致
	if before.ExcludeIngest != in.ExcludeIngest {
		go func() {
			bg, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			if err := s.st.RebuildExclusionAggregates(bg, time.Now()); err != nil {
				log.Printf("重算排除口径聚合失败: %v", err)
				return
			}
			log.Printf("聚合已按新的排除口径重算（近 7 天）")
		}()
	}
	s.audit(r, "update", "query_settings", "ok", "")
	writeJSON(w, http.StatusOK, in)
}
