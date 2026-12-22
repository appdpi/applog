package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleSessionStructure(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.SessionStructure(r.Context(), store.SessionStructureFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 20),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "会话结构查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
