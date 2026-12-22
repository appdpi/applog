package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleIdentification(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.Identification(r.Context(), store.IdentificationFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 20),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "识别覆盖查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
