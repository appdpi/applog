package api

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/suling/applog/internal/store"
)

const (
	maxDomainIntelExportRows = 100000
	maxTrafficExportRows     = 100000
)

func (s *Server) handleExportDomainIntel(w http.ResponseWriter, r *http.Request) {
	if !beginExport(w) {
		return
	}
	defer endExport()
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rows, err := s.st.DomainIntelExport(r.Context(), store.DomainIntelFilter{
		From: from, To: to, Sender: qstr(r, "sender"),
	}, maxDomainIntelExportRows)
	if err != nil {
		log.Printf("导出域名情报失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "导出域名情报失败")
		return
	}
	cw := setupCSV(w, csvName("domain-intel"))
	defer cw.Flush()
	_ = cw.Write([]string{
		"域名", "当前查询", "上一窗口", "变化", "变化率", "设备数",
		"NXDOMAIN", "OK", "应用", "分类", "DNS服务器", "查询类型",
	})
	for _, row := range rows {
		apps := make([]string, 0, len(row.Apps))
		cats := make([]string, 0, len(row.Apps))
		seenCat := map[string]bool{}
		for _, app := range row.Apps {
			name := app.AppName
			if name == "" {
				name = strconv.FormatInt(app.AppID, 10)
			}
			apps = append(apps, name)
			if app.AppCategory != "" && !seenCat[app.AppCategory] {
				seenCat[app.AppCategory] = true
				cats = append(cats, app.AppCategory)
			}
		}
		servers := make([]string, 0, len(row.DNSServers))
		for _, server := range row.DNSServers {
			servers = append(servers, fmt.Sprintf("%s(%d)", server.Peer, server.Hits))
		}
		qtypes := make([]string, 0, len(row.QTypes))
		for _, qtype := range row.QTypes {
			qtypes = append(qtypes, strconv.Itoa(qtype))
		}
		change := ""
		if row.PrevHits > 0 {
			change = strconv.FormatFloat(row.Change*100, 'f', 2, 64) + "%"
		}
		_ = cw.Write([]string{
			row.QName, strconv.FormatInt(row.Hits, 10), strconv.FormatInt(row.PrevHits, 10),
			strconv.FormatInt(row.Delta, 10), change, strconv.FormatInt(row.Devices, 10),
			strconv.FormatInt(row.NXDomain, 10), strconv.FormatInt(row.OK, 10),
			strings.Join(apps, "; "), strings.Join(cats, "; "),
			strings.Join(servers, "; "), strings.Join(qtypes, "; "),
		})
	}
}

func (s *Server) handleExportTraffic(w http.ResponseWriter, r *http.Request) {
	if !beginExport(w) {
		return
	}
	defer endExport()
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	curTS, curID, err := decodeCursor(qstr(r, "cursor"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f := store.TrafficFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Dev: qstr(r, "dev"),
		Dst: qstr(r, "dst"), FlowID: qstr(r, "flow_id"),
		Kind: qstr(r, "type"), Action: qstr(r, "action"),
		Phase: qstr(r, "phase"), Mode: qstr(r, "mode"),
		PolicyID: qint(r, "policy_id", 0), CursorTS: curTS, CursorID: curID,
		Limit: 500,
	}
	cw := setupCSV(w, csvName("traffic"))
	defer cw.Flush()
	_ = cw.Write([]string{
		"时间", "动作", "类型", "阶段", "模式", "策略ID", "规则描述",
		"内网IP", "主机名", "MAC", "目的", "应用ID", "应用", "域名",
		"字节", "地区", "FlowID", "Sender",
	})
	count := 0
	for count < maxTrafficExportRows {
		out, err := s.st.Traffic(r.Context(), f)
		if err != nil {
			log.Printf("导出策略事件查询失败: %v", err)
			return
		}
		for _, row := range out.Rows {
			action := row.Action
			if action == "" {
				switch row.Kind {
				case "permit":
					action = "allow"
				case "ratelimit":
					action = "shape"
				default:
					action = "deny"
				}
			}
			bytesTotal := int64(0)
			if row.BytesC2S != nil {
				bytesTotal += *row.BytesC2S
			}
			if row.BytesS2C != nil {
				bytesTotal += *row.BytesS2C
			}
			region := strings.Join(nonEmpty(row.Country, row.Province, row.City, row.District), " / ")
			appID, app := appCell(row.AppID, row.AppCName, row.AppName)
			_ = cw.Write([]string{
				row.TS.UTC().Format(time.RFC3339Nano), action, row.Kind, row.Phase, row.Mode,
				intCell(row.PolicyID), row.RuleDesc, row.Dev, row.SrcHost, row.SrcMac,
				row.Dst, appID, app, row.Domain, strconv.FormatInt(bytesTotal, 10),
				region, row.FlowID, row.Sender,
			})
			count++
			if count >= maxTrafficExportRows {
				break
			}
		}
		if len(out.Rows) == 0 || !out.HasMore || count >= maxTrafficExportRows {
			break
		}
		last := out.Rows[len(out.Rows)-1]
		f.CursorTS = last.TS
		f.CursorID = last.ID
	}
}

// handleExportDevices 复用 Top 排行导出，固定按设备维度导出。
func (s *Server) handleExportDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("dim", "dev")
	clone := r.Clone(r.Context())
	clone.URL.RawQuery = q.Encode()
	s.handleExportTop(w, clone)
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}
