package api

import (
	"log"
	"net/http"

	"github.com/suling/applog/internal/store"
)

// handleSessionStats 返回会话页图表的全量聚合（前 topN 应用，默认 300）。
func (s *Server) handleSessionStats(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	appID, err := s.appFilterID(r.Context(), qstr(r, "app_id"))
	if err != nil {
		log.Printf("解析应用筛选失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "应用筛选解析失败")
		return
	}
	f := store.SessionFilter{
		From: from, To: to, Sender: qstr(r, "sender"),
		Dev: qstr(r, "dev"), Peer: qstr(r, "peer"), Domain: qstr(r, "domain"),
		AppID: appID, Proto: qint(r, "proto", 0),
		Sport: qint(r, "sport", 0), Dport: qint(r, "dport", 0),
		IfName:       qstr(r, "ifname"),
		FlowID:       qstr(r, "flow_id"),
		CloseReason:  qstr(r, "close_reason"),
		AppSource:    qstr(r, "app_source"),
		DomainSource: qstr(r, "domain_source"),
		VLAN:         qint(r, "vlan", 0),
		MinBytes:     qint64(r, "min_bytes", 0),
	}
	topN := qint(r, "top", 300)
	// 预聚合表只有时间维度：带任何非时间筛选时直接走实时聚合，
	// 否则图表会显示未筛选的全量结果（与下方明细表对不上）。
	var out store.SessionStats
	if f.HasExtraFilters() {
		out, err = s.st.SessionStatsAgg(r.Context(), f, topN)
	} else {
		// 预聚合优先（按跨度自动选粒度）；未回填到位的区间回落实时聚合。
		out, err = s.st.SessionStatsFromAgg(r.Context(), f, topN, to.Sub(from))
		if err == nil && out.Total == 0 {
			out, err = s.st.SessionStatsAgg(r.Context(), f, topN)
		}
	}
	if err != nil {
		log.Printf("会话统计失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "统计失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
