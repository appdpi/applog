package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleDNSHealth(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.DNSHealth(r.Context(), store.DNSAnalyticsFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 10),
		All: qint(r, "all", 0) == 1,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "DNS 健康分析失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDNSRepeat(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.DNSRepeat(r.Context(), store.DNSAnalyticsFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 20),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "DNS 重复解析分析失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
