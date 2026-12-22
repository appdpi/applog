package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleDeviceConcurrency(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.DeviceConcurrency(r.Context(), store.DeviceConcurrencyFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 200),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "设备并发查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
