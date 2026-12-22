package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleTrafficJoin(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.TrafficJoin(r.Context(), store.TrafficJoinFilter{
		From: from, To: to, Sender: qstr(r, "sender"),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "策略会话关联查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
