package api

import (
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/suling/applog/internal/store"
)

// 导出是重查询，单实例只允许一个并发任务，避免把连接池和磁盘打满。
var exportGate = make(chan struct{}, 1)

const (
	maxSessionExportRows = 100000
	maxDNSExportRows     = 100000
	maxTopExportRows     = 10000
)

func beginExport(w http.ResponseWriter) bool {
	select {
	case exportGate <- struct{}{}:
		return true
	default:
		writeErr(w, http.StatusTooManyRequests, "已有导出任务进行中，请稍后重试")
		return false
	}
}

func endExport() { <-exportGate }

func setupCSV(w http.ResponseWriter, name string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\ufeff"))
	return csv.NewWriter(w)
}

func csvName(prefix string) string {
	return fmt.Sprintf("%s-%s.csv", prefix, time.Now().UTC().Format("20060102-150405"))
}

func i64Cell(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

func intCell(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func appCell(id *int64, zh, name string) (string, string) {
	idCell := i64Cell(id)
	label := zh
	if label == "" {
		label = name
	}
	if label == "" {
		label = idCell
	}
	return idCell, label
}

// handleExportSessions 按当前筛选导出会话，最多 maxSessionExportRows 行。
func (s *Server) handleExportSessions(w http.ResponseWriter, r *http.Request) {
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
		CursorTS:     curTS, CursorID: curID, Limit: 500,
	}
	cw := setupCSV(w, csvName("sessions"))
	defer cw.Flush()
	_ = cw.Write([]string{
		"时间", "内网IP", "对端", "应用ID", "应用", "域名", "协议", "源端口", "目的端口",
		"上行字节", "下行字节", "总字节", "包数", "时长ms", "TCP状态",
		"结束原因", "FlowID", "应用来源", "域名来源", "SNI", "Host", "TLS版本", "VLAN",
		"重传上行", "重传下行", "接口", "MAC", "Sender",
	})
	count := 0
	for count < maxSessionExportRows {
		out, err := s.st.Sessions(r.Context(), f)
		if err != nil {
			log.Printf("导出会话查询失败: %v", err)
			return
		}
		for _, row := range out.Rows {
			appID, app := appCell(row.AppID, row.AppNameZh, row.AppName)
			_ = cw.Write([]string{
				row.TS.UTC().Format(time.RFC3339), row.Dev, row.Peer, appID, app, row.Domain,
				intCell(row.Proto), intCell(row.Sport), intCell(row.Dport),
				i64Cell(row.BytesC2S), i64Cell(row.BytesS2C), i64Cell(row.BytesTotal),
				i64Cell(row.PktsC2S), i64Cell(row.DurMS), intCell(row.TCPState),
				row.CloseReason, row.FlowID, row.AppSource, row.DomainSource, row.SNI, row.Host,
				intCell(row.TLSVersion), intCell(row.VLAN),
				intCell(row.RetransC2S), intCell(row.RetransS2C), row.IfName, row.Mac, row.Sender,
			})
			count++
			if count >= maxSessionExportRows {
				break
			}
		}
		if !out.HasMore || len(out.Rows) == 0 {
			break
		}
		last := out.Rows[len(out.Rows)-1]
		f.CursorTS, f.CursorID = last.TS, last.ID
	}
}

// dnsAnswersExport 把 answer_ips 展开为两列：全部 IP 与逐 IP 地理，顺序一致；无地理的 IP 用 - 占位。
func dnsAnswersExport(row store.DNSRow) (string, string) {
	if len(row.AnswerIPs) == 0 {
		return "", ""
	}
	ips := make([]string, 0, len(row.AnswerIPs))
	geos := make([]string, 0, len(row.AnswerIPs))
	for _, answer := range row.AnswerIPs {
		ips = append(ips, answer.IP)
		parts := make([]string, 0, 4)
		country := answer.Country
		if country == "" {
			country = answer.GeoISO
		}
		for _, part := range []string{country, answer.Province, answer.City, answer.ISP} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		if len(parts) == 0 {
			geos = append(geos, "-")
		} else {
			geos = append(geos, strings.Join(parts, " / "))
		}
	}
	return strings.Join(ips, "; "), strings.Join(geos, "; ")
}

// handleExportDNS 按当前筛选导出 DNS 记录，最多 maxDNSExportRows 行。
func (s *Server) handleExportDNS(w http.ResponseWriter, r *http.Request) {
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
	appID, err := s.appFilterID(r.Context(), qstr(r, "app_id"))
	if err != nil {
		log.Printf("解析应用筛选失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "应用筛选解析失败")
		return
	}
	f := store.DNSFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Dev: qstr(r, "dev"),
		QName: qstr(r, "qname"), QNameExact: qstr(r, "qname_exact") == "1", AppID: appID,
		QType: qint(r, "qtype", 0), RCode: qintPtr(r, "rcode"),
		Direction: qstr(r, "direction"), Status: qstr(r, "status"),
		CursorTS: curTS, CursorID: curID, Limit: 500,
	}
	cw := setupCSV(w, csvName("dns"))
	defer cw.Flush()
	_ = cw.Write([]string{
		"时间", "内网IP", "DNS服务器", "域名", "类型", "方向", "状态", "RCODE",
		"延迟ms", "答案数", "最小TTL", "AAAA", "CNAME", "TC", "解析结果", "全部应答IP", "全部应答IP归属地",
		"应用ID", "应用", "MAC", "Sender",
	})
	count := 0
	for count < maxDNSExportRows {
		out, err := s.st.DNS(r.Context(), f)
		if err != nil {
			log.Printf("导出 DNS 查询失败: %v", err)
			return
		}
		for _, row := range out.Rows {
			appID, app := appCell(row.AppID, "", row.AppName)
			allIPs, allGeo := dnsAnswersExport(row)
			_ = cw.Write([]string{
				row.TS.UTC().Format(time.RFC3339), row.Dev, row.Peer, row.QName,
				intCell(row.QType), row.Direction, row.Status, intCell(row.RCode),
				intCell(row.ElapsedMS), intCell(row.AnswersCount), intCell(row.MinTTL),
				row.AAAA, row.CNAME, intCell(row.TC), row.A, allIPs, allGeo, appID, app, row.Mac, row.Sender,
			})
			count++
			if count >= maxDNSExportRows {
				break
			}
		}
		if !out.HasMore || len(out.Rows) == 0 {
			break
		}
		last := out.Rows[len(out.Rows)-1]
		f.CursorTS, f.CursorID = last.TS, last.ID
	}
}

// handleExportTop 导出当前维度/指标/排序下的全部 Top 行，最多 maxTopExportRows 行。
func (s *Server) handleExportTop(w http.ResponseWriter, r *http.Request) {
	if !beginExport(w) {
		return
	}
	defer endExport()
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	dim := qstr(r, "dim")
	if dim == "" {
		dim = "app"
	}
	metric := qstr(r, "metric")
	if metric == "" {
		metric = "bytes"
	}
	q := store.TopQuery{
		Dim: dim, Metric: metric, From: from, To: to,
		Sender: qstr(r, "sender"), Dev: qstr(r, "dev"), Search: qstr(r, "search"),
		Sort: qstr(r, "sort"), Order: qstr(r, "order"), Page: 1, Limit: 200,
	}
	cw := setupCSV(w, csvName("top-"+sanitizeFilename(dim)))
	defer cw.Flush()
	_ = cw.Write([]string{
		"排名", "维度值", "名称", "应用ID", "上行字节", "下行字节", "总流量",
		"包数", "流数", "连接数", "峰值上行bps", "峰值下行bps", "采样数",
	})
	count := 0
	for count < maxTopExportRows {
		out, err := s.st.Top(r.Context(), q)
		if err != nil {
			log.Printf("导出 Top 查询失败: %v", err)
			return
		}
		for _, row := range out.Rows {
			appID := ""
			if row.AppID != 0 {
				appID = strconv.FormatInt(row.AppID, 10)
			}
			_ = cw.Write([]string{
				strconv.Itoa(count + 1), row.Key, row.Label, appID,
				i64Cell(row.BytesIn), i64Cell(row.BytesOut), strconv.FormatInt(row.BytesTotal, 10),
				strconv.FormatInt(row.Pkts, 10), strconv.FormatInt(row.Flows, 10),
				strconv.FormatInt(row.ConnsMax, 10), strconv.FormatInt(row.RateInMax, 10),
				strconv.FormatInt(row.RateOutMax, 10), strconv.FormatInt(row.Samples, 10),
			})
			count++
			if count >= maxTopExportRows {
				break
			}
		}
		if len(out.Rows) == 0 || int64(count) >= out.Total {
			break
		}
		q.Page++
	}
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "export"
	}
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "export"
	}
	// 允许扩展名，但不能出现路径片段。
	return strings.ReplaceAll(strings.Trim(b.String(), "."), "..", ".")
}
