package api

import (
	"log"
	"net/http"
	"strings"
)

// handleSearch 返回全局搜索对象（应用、内网设备、域名、对端），供顶栏搜索框使用。
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(qstr(r, "q"))
	if len([]rune(query)) > 100 {
		writeErr(w, http.StatusBadRequest, "搜索关键词过长")
		return
	}
	kind := qstr(r, "kind")
	switch kind {
	case "", "app", "device", "domain", "peer":
	default:
		writeErr(w, http.StatusBadRequest, "kind 只能是 app/device/domain/peer")
		return
	}
	items, err := s.st.SearchObjects(r.Context(), query, qint(r, "limit", 8), kind)
	if err != nil {
		log.Printf("全局搜索失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "搜索失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"q": query, "items": items})
}
