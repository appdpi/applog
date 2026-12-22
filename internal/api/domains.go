package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleDNSIntel(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.DomainIntel(r.Context(), store.DomainIntelFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Page: qint(r, "page", 1), Limit: qint(r, "limit", 50),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "域名情报查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
