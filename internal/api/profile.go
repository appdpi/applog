package api

import (
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// handleProfile 返回单个对象的画像聚合。kind=devices 这类路由名不直接暴露给 API。
func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	kind := qstr(r, "kind")
	key := strings.TrimSpace(qstr(r, "key"))
	switch kind {
	case "device", "peer":
		if net.ParseIP(key) == nil {
			writeErr(w, http.StatusBadRequest, "对象 IP 非法")
			return
		}
	case "app":
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "应用 ID 非法")
			return
		}
		key = strconv.FormatInt(id, 10)
	case "domain":
		key = strings.TrimSuffix(strings.ToLower(key), ".")
		if key == "" || len(key) > 253 || strings.ContainsAny(key, " \t\r\n") {
			writeErr(w, http.StatusBadRequest, "域名非法")
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, "不支持的画像类型")
		return
	}
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.LoadProfile(r.Context(), kind, key, from, to, qstr(r, "sender"))
	if err != nil {
		log.Printf("画像查询失败 kind=%s key=%s: %v", kind, key, err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
