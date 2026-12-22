package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleTrafficIntel(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.TrafficIntel(r.Context(), store.TrafficIntelFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 50),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "策略分析查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
