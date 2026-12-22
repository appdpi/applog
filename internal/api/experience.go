package api

import (
	"net/http"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleExperience(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.Experience(r.Context(), store.ExperienceFilter{
		From: from, To: to, Sender: qstr(r, "sender"),
		Dim: qstr(r, "dim"), Limit: qint(r, "limit", 50),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}
