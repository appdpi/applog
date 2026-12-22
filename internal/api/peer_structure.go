package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handlePeerStructure(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.PeerStructure(r.Context(), store.PeerStructureFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Limit: qint(r, "limit", 200),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "对端流量结构查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
