package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/suling/applog/internal/model"
)

// ---------------------------------------------------------------- 通用

func aggTableFor(from, to time.Time) (table string, interval string) {
	d := to.Sub(from)
	switch {
	case d <= 2*time.Hour:
		return "agg_1m", "minute"
	case d <= 10*24*time.Hour:
		return "agg_1h", "hour"
	default:
		return "agg_1d", "day"
	}
}

// trendSourceTable 选趋势源表：细粒度源 + 服务端合并，保证总览曲线固定约 240 个点。
func trendSourceTable(span time.Duration) string {
	switch {
	case span <= 7*24*time.Hour:
		return "agg_1m"
	case span <= 60*24*time.Hour:
		return "agg_1h"
	default:
		return "agg_1d"
	}
}

// trendBucketWidth 把窗口切成 240 个等宽桶，桶宽对齐源表粒度（至少 1 个粒度单位）。
func trendBucketWidth(span time.Duration, table string) time.Duration {
	const points = 240
	unit := time.Minute
	switch table {
	case "agg_1h":
		unit = time.Hour
	case "agg_1d":
		unit = 24 * time.Hour
	}
	w := span / points
	if w < unit {
		w = unit
	}
	return w.Truncate(unit)
}

// mergeTrendBuckets 按等宽桶合并细粒度点；conns 取桶内峰值。
func mergeTrendBuckets(points []TrendPoint, width time.Duration) []TrendPoint {
	if width <= 0 || len(points) == 0 {
		return points
	}
	out := make([]TrendPoint, 0, len(points))
	index := map[int64]int{}
	for _, p := range points {
		key := p.TS.Truncate(width).Unix()
		if idx, ok := index[key]; ok {
			out[idx].BytesIn += p.BytesIn
			out[idx].BytesOut += p.BytesOut
			if p.Conns > out[idx].Conns {
				out[idx].Conns = p.Conns
			}
			continue
		}
		index[key] = len(out)
		out = append(out, TrendPoint{TS: p.TS.Truncate(width), BytesIn: p.BytesIn, BytesOut: p.BytesOut, Conns: p.Conns})
	}
	return out
}

// TopQuery 是 Top 排名查询参数。
type TopQuery struct {
	Dim    string
	Metric string
	From   time.Time
	To     time.Time
	Sender string
	Dev    string
	Search string
	Sort   string
	Order  string
	Page   int
	Limit  int
}

// TopRow 是 Top 排名的一行。
type TopRow struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	AppID       int64  `json:"app_id,omitempty"`
	AppCategory string `json:"app_category,omitempty"`
	BytesIn     *int64 `json:"bytes_in,omitempty"`
	BytesOut    *int64 `json:"bytes_out,omitempty"`
	BytesTotal  int64  `json:"bytes_total"`
	Pkts        int64  `json:"pkts"`
	Flows       int64  `json:"flows"`
	Hits        int64  `json:"hits"`
	ConnsMax    int64  `json:"conns_max"`
	RateInMax   int64  `json:"rate_in_max"`
	RateOutMax  int64  `json:"rate_out_max"`
	AvgInBps    int64  `json:"avg_in_bps"`
	AvgOutBps   int64  `json:"avg_out_bps"`
	Samples     int64  `json:"samples"`
	// 仅 dev 维度：设备行为的独有指标（合并自 /behavior）。
	Peers      int64 `json:"peers,omitempty"`
	Domains    int64 `json:"domains,omitempty"`
	ShortFlows int64 `json:"short_flows,omitempty"`
}

// TopResult 是服务端分页结果。
type TopResult struct {
	Total int64    `json:"total"`
	Page  int      `json:"page"`
	Limit int      `json:"limit"`
	Rows  []TopRow `json:"rows"`
}

// flowDimConf 描述一个直接基于 flow_events 的 Top 维度。
// 快照预聚合按 app_top_n 截断，不能用于“全量排名”；所有 Top 维度统一走 flow_events。
type flowDimConf struct {
	keyExpr    string
	groupExpr  string
	appIDExpr  string
	labelExpr  string
	searchExpr string
	filters    []string
}

func flowDimConfig(dim string) (flowDimConf, bool) {
	switch dim {
	case "app":
		return flowDimConf{
			keyExpr:    "app_id",
			groupExpr:  "app_id",
			appIDExpr:  "COALESCE(max(app_id),0)",
			labelExpr:  "COALESCE(NULLIF(max(app_name_zh),''),NULLIF(max(app_name),''),max(app_id::text),'未知')",
			searchExpr: "(app_name ILIKE $%d OR app_name_zh ILIKE $%d OR app_id::text ILIKE $%d)",
			filters:    []string{"app_id IS NOT NULL", "app_id<>0"},
		}, true
	case "domain":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(domain,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(domain,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(domain,''),'未知') ILIKE $%d",
			filters:    []string{"NULLIF(btrim(domain),'') IS NOT NULL"},
		}, true
	case "peer":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(peer,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(peer,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(peer,''),'未知') ILIKE $%d",
			filters:    []string{"NULLIF(btrim(peer),'') IS NOT NULL"},
		}, true
	case "dev":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(dev,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(dev,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(dev,''),'未知') ILIKE $%d",
			filters:    []string{"NULLIF(btrim(dev),'') IS NOT NULL"},
		}, true
	case "port":
		return flowDimConf{
			keyExpr:    "COALESCE(dport::text,'未知')",
			groupExpr:  "COALESCE(dport::text,'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(dport::text,'未知') ILIKE $%d",
		}, true
	case "ifname":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(ifname,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(ifname,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(ifname,''),'未知') ILIKE $%d",
		}, true
	case "vlan":
		return flowDimConf{
			keyExpr:    "COALESCE(vlan::text,'未知')",
			groupExpr:  "COALESCE(vlan::text,'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(vlan::text,'未知') ILIKE $%d",
		}, true
	case "proto":
		const protoLabel = "CASE proto WHEN 6 THEN 'TCP' WHEN 17 THEN 'UDP' WHEN 1 THEN 'ICMP' ELSE '其他' END"
		return flowDimConf{
			keyExpr:    protoLabel,
			groupExpr:  protoLabel,
			appIDExpr:  "0::bigint",
			searchExpr: protoLabel + " ILIKE $%d",
		}, true
	case "country":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(split_part(country,E'\\t',1),''),'未知')",
			groupExpr:  "COALESCE(NULLIF(split_part(country,E'\\t',1),''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(split_part(country,E'\\t',1),''),'未知') ILIKE $%d",
			filters:    []string{"NULLIF(btrim(country),'') IS NOT NULL", "country NOT IN ('IANA','局域网','IANA特殊地址')"},
		}, true
	case "district":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(district,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(district,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(district,''),'未知') ILIKE $%d",
		}, true
	case "isp":
		return flowDimConf{
			keyExpr:    "COALESCE(NULLIF(isp,''),'未知')",
			groupExpr:  "COALESCE(NULLIF(isp,''),'未知')",
			appIDExpr:  "0::bigint",
			searchExpr: "COALESCE(NULLIF(isp,''),'未知') ILIKE $%d",
		}, true
	default:
		return flowDimConf{}, false
	}
}

func flowMetricExpr(metric string) string {
	switch metric {
	case "bytes_in":
		return "COALESCE(sum(bytes_s2c),0)"
	case "bytes_out":
		return "COALESCE(sum(bytes_c2s),0)"
	case "pkts":
		return "COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0)"
	case "flows":
		return "count(*)"
	case "conns":
		return "count(*)"
	case "rate":
		return "COALESCE(sum(bytes_total),0)"
	default: // bytes
		return "COALESCE(sum(bytes_total),0)"
	}
}

// flowSortExpr 只允许已知聚合列，避免把用户输入拼进 ORDER BY。
func flowSortExpr(field string) (string, bool) {
	switch field {
	case "bytes_total", "bytes":
		return "COALESCE(sum(bytes_total),0)", true
	case "bytes_in":
		return "COALESCE(sum(bytes_s2c),0)", true
	case "bytes_out":
		return "COALESCE(sum(bytes_c2s),0)", true
	case "pkts":
		return "COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0)", true
	case "flows", "conns_max", "conns":
		return "count(*)", true
	case "rate_in_max", "rate_out_max", "samples":
		return "COALESCE(sum(bytes_total),0)", true
	default:
		return "", false
	}
}

// Top 直接按 flow_events 聚合。这样指定窗口内所有被日志记录的应用/域名/
// 对端/设备/端口/接口都参与排名，不受快照 top-N 截断影响。
func (s *Store) Top(ctx context.Context, q TopQuery) (TopResult, error) {
	conf, ok := flowDimConfig(q.Dim)
	if !ok {
		return TopResult{}, fmt.Errorf("未知维度 %q", q.Dim)
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 200 {
		q.Limit = 200
	}

	args := []any{q.From, q.To}
	conds := []string{"ts>=$1", "ts<$2"}
	// 排除采集链路会话（全局开关）
	if s.exclusionEnabled(ctx) {
		port, ips := exclusionArgs()
		args = append(args, port, ips)
		conds = append(conds, "NOT "+ingestExcludedExpr(len(args)-1, len(args)))
	}
	if q.Sender != "" {
		args = append(args, q.Sender)
		conds = append(conds, fmt.Sprintf("sender=$%d", len(args)))
	}
	if q.Dev != "" {
		args = append(args, q.Dev)
		conds = append(conds, fmt.Sprintf("dev=$%d", len(args)))
	}
	if q.Search != "" {
		args = append(args, "%"+q.Search+"%")
		n := len(args)
		// 同一个搜索参数可以重复引用（例如 app_name/app_name_zh/app_id）。
		formatArgs := make([]any, strings.Count(conf.searchExpr, "%d"))
		for i := range formatArgs {
			formatArgs[i] = n
		}
		conds = append(conds, fmt.Sprintf(conf.searchExpr, formatArgs...))
	}
	conds = append(conds, conf.filters...)

	orderExpr := flowMetricExpr(q.Metric)
	if expr, ok := flowSortExpr(q.Sort); ok {
		orderExpr = expr
	}
	orderDir := "DESC"
	if strings.EqualFold(q.Order, "asc") {
		orderDir = "ASC"
	}

	labelExpr := conf.labelExpr
	if labelExpr == "" {
		labelExpr = "COALESCE(max(" + conf.keyExpr + "),'')"
	}
	args = append(args, q.Limit, (q.Page-1)*q.Limit)
	peersExpr, domainsExpr, shortExpr := "0::bigint", "0::bigint", "0::bigint"
	if q.Dim == "dev" {
		peersExpr = "count(DISTINCT NULLIF(peer,''))"
		domainsExpr = "count(DISTINCT NULLIF(domain,''))"
		shortExpr = "count(*) FILTER (WHERE COALESCE(dur_ms,0) < 1000)"
	}
	sql := fmt.Sprintf(`SELECT %s::text AS key, %s AS app_id,
			COALESCE(%s,'') AS label,
			COALESCE(max(app_category),'') AS app_category,
			COALESCE(sum(bytes_s2c),0), COALESCE(sum(bytes_c2s),0),
			COALESCE(sum(bytes_total),0),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0),
			count(*), 0::bigint, 0::bigint, 0::bigint, 0::bigint,
			0::bigint, %s, %s, %s, count(*) OVER ()
		FROM flow_events
		WHERE %s
		GROUP BY %s
		ORDER BY %s %s, key ASC
		LIMIT $%d OFFSET $%d`,
		conf.keyExpr, conf.appIDExpr, labelExpr, peersExpr, domainsExpr, shortExpr,
		strings.Join(conds, " AND "),
		conf.groupExpr, orderExpr, orderDir, len(args)-1, len(args))

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return TopResult{}, fmt.Errorf("Top 查询: %w", err)
	}
	defer rows.Close()
	out := TopResult{Page: q.Page, Limit: q.Limit, Rows: []TopRow{}}
	windowSec := q.To.Sub(q.From).Seconds()
	for rows.Next() {
		var r TopRow
		var appID int64
		var key string
		if err := rows.Scan(&key, &appID, &r.Label, &r.AppCategory, &r.BytesIn, &r.BytesOut,
			&r.BytesTotal, &r.Pkts, &r.Flows, &r.Hits, &r.ConnsMax, &r.RateInMax,
			&r.RateOutMax, &r.Samples, &r.Peers, &r.Domains, &r.ShortFlows, &out.Total); err != nil {
			return out, err
		}
		if windowSec > 0 {
			r.AvgInBps = int64(float64(model.Deref(r.BytesIn)) * 8 / windowSec)
			r.AvgOutBps = int64(float64(model.Deref(r.BytesOut)) * 8 / windowSec)
		}
		r.Key = key
		r.AppID = appID
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- 快照 Top（仅总览使用）

// 快照预聚合按 app_top_n 截断；Overview 的仪表盘 Top 沿用该口径以保持
// 与 KPI/趋势的快照来源一致。用户可点击进入 /top 查看 flow 全量排名。
type dimConf struct {
	kind    string
	keyExpr string
	keyIsID bool
	label   string
	search  []string
}

var dimConfs = map[string]dimConf{
	"app":    {kind: "app", keyExpr: "app_id", keyIsID: true, label: "CASE WHEN app_name_zh<>'' THEN app_name_zh ELSE app_name END", search: []string{"app_name", "app_name_zh"}},
	"domain": {kind: "domain", keyExpr: "domain", label: "domain", search: []string{"domain"}},
	"peer":   {kind: "peer", keyExpr: "peer", label: "peer", search: []string{"peer"}},
	"dev":    {kind: "dev", keyExpr: "dev", label: "dev", search: []string{"dev"}},
}

func snapshotMetricExpr(metric string) string {
	switch metric {
	case "bytes_in":
		return "COALESCE(sum(bytes_in),0)"
	case "bytes_out":
		return "COALESCE(sum(bytes_out),0)"
	case "pkts":
		return "COALESCE(sum(pkts),0)"
	case "flows":
		return "COALESCE(sum(flows),0)"
	case "hits":
		return "COALESCE(sum(hits),0)"
	case "conns":
		return "COALESCE(max(conns_max),0)"
	case "rate":
		return "GREATEST(COALESCE(max(rate_in_max),0),COALESCE(max(rate_out_max),0))"
	default:
		return "COALESCE(sum(bytes_total),0)"
	}
}

func snapshotSortExpr(field string) (string, bool) {
	switch field {
	case "bytes_total", "bytes":
		return "COALESCE(sum(bytes_total),0)", true
	case "bytes_in":
		return "COALESCE(sum(bytes_in),0)", true
	case "bytes_out":
		return "COALESCE(sum(bytes_out),0)", true
	case "pkts":
		return "COALESCE(sum(pkts),0)", true
	case "flows":
		return "COALESCE(sum(flows),0)", true
	case "conns_max", "conns":
		return "COALESCE(max(conns_max),0)", true
	case "rate_in_max":
		return "COALESCE(max(rate_in_max),0)", true
	case "rate_out_max":
		return "COALESCE(max(rate_out_max),0)", true
	case "samples":
		return "COALESCE(sum(samples),0)", true
	default:
		return "", false
	}
}

func (s *Store) topSnapshot(ctx context.Context, q TopQuery) (TopResult, error) {
	conf, ok := dimConfs[q.Dim]
	if !ok {
		return TopResult{}, fmt.Errorf("未知快照维度 %q", q.Dim)
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 200 {
		q.Limit = 200
	}
	table, _ := aggTableFor(q.From, q.To)

	keySel := conf.keyExpr + "::text"
	keyGroup := conf.keyExpr
	appIDExpr := "0"
	if conf.keyIsID {
		appIDExpr = "app_id"
	}
	args := []any{conf.kind, q.From, q.To}
	conds := []string{"kind=$1", "bucket>=$2", "bucket<$3"}
	if q.Sender != "" {
		args = append(args, q.Sender)
		conds = append(conds, fmt.Sprintf("sender=$%d", len(args)))
	}
	if q.Dev != "" {
		args = append(args, q.Dev)
		conds = append(conds, fmt.Sprintf("dev=$%d", len(args)))
	}
	if q.Search != "" && len(conf.search) > 0 {
		args = append(args, "%"+q.Search+"%")
		n := len(args)
		var parts []string
		for _, c := range conf.search {
			parts = append(parts, fmt.Sprintf("%s ILIKE $%d", c, n))
		}
		conds = append(conds, "("+strings.Join(parts, " OR ")+")")
	}

	orderExpr := snapshotMetricExpr(q.Metric)
	if expr, ok := snapshotSortExpr(q.Sort); ok {
		orderExpr = expr
	}
	orderDir := "DESC"
	if strings.EqualFold(q.Order, "asc") {
		orderDir = "ASC"
	}

	args = append(args, q.Limit, (q.Page-1)*q.Limit)
	sql := fmt.Sprintf(`SELECT %s AS key, %s AS app_id,
			COALESCE(max(%s),'') AS label,
			COALESCE(max(app_category),'') AS app_category,
			COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0),
			COALESCE(sum(bytes_total),0), COALESCE(sum(pkts),0), COALESCE(sum(flows),0),
			COALESCE(sum(hits),0), COALESCE(max(conns_max),0),
			COALESCE(max(rate_in_max),0), COALESCE(max(rate_out_max),0),
			COALESCE(sum(samples),0), count(*) OVER () AS total
		FROM %s
		WHERE %s
		GROUP BY %s
		ORDER BY %s %s, key ASC
		LIMIT $%d OFFSET $%d`,
		keySel, appIDExpr, conf.label, table, strings.Join(conds, " AND "), keyGroup,
		orderExpr, orderDir, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return TopResult{}, fmt.Errorf("快照 Top 查询: %w", err)
	}
	defer rows.Close()
	out := TopResult{Page: q.Page, Limit: q.Limit, Rows: []TopRow{}}
	windowSec := q.To.Sub(q.From).Seconds()
	for rows.Next() {
		var r TopRow
		var appID int64
		var key string
		if err := rows.Scan(&key, &appID, &r.Label, &r.AppCategory, &r.BytesIn, &r.BytesOut, &r.BytesTotal,
			&r.Pkts, &r.Flows, &r.Hits, &r.ConnsMax, &r.RateInMax, &r.RateOutMax,
			&r.Samples, &out.Total); err != nil {
			return out, err
		}
		if windowSec > 0 {
			r.AvgInBps = int64(float64(model.Deref(r.BytesIn)) * 8 / windowSec)
			r.AvgOutBps = int64(float64(model.Deref(r.BytesOut)) * 8 / windowSec)
		}
		r.Key = key
		if conf.keyIsID {
			r.AppID = appID
		}
		if conf.kind == "app" || conf.kind == "domain" {
			r.BytesIn, r.BytesOut = nil, nil
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- 总览

type OverviewKPI struct {
	BytesIn    int64 `json:"bytes_in"`
	BytesOut   int64 `json:"bytes_out"`
	BytesTotal int64 `json:"bytes_total"`
	Pkts       int64 `json:"pkts"`
	Flows      int64 `json:"flows"`
	Sessions   int64 `json:"sessions"`
	DNS        int64 `json:"dns"`
	Traffic    int64 `json:"traffic"`
	Devices    int64 `json:"devices"`
	Apps       int64 `json:"apps"`
	Domains    int64 `json:"domains"`
	PeakInBps  int64 `json:"peak_in_bps"`
	PeakOutBps int64 `json:"peak_out_bps"`
	AvgInBps   int64 `json:"avg_in_bps"`
	AvgOutBps  int64 `json:"avg_out_bps"`
	PeakConns  int64 `json:"peak_conns"`
}

type TrendPoint struct {
	TS       time.Time `json:"ts"`
	BytesIn  int64     `json:"bytes_in"`
	BytesOut int64     `json:"bytes_out"`
	Conns    int64     `json:"conns"`
}

type CategoryRow struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	BytesTotal int64  `json:"bytes_total"`
}

type Overview struct {
	From       time.Time       `json:"from"`
	To         time.Time       `json:"to"`
	Interval   string          `json:"interval"`
	Sampling   json.RawMessage `json:"sampling,omitempty"`
	Sampled    bool            `json:"sampled"`
	KPI        OverviewKPI     `json:"kpi"`
	Trend      []TrendPoint    `json:"trend"`
	TopApps    []TopRow        `json:"top_apps"`
	TopDomains []TopRow        `json:"top_domains"`
	TopPeers   []TopRow        `json:"top_peers"`
	TopDevs    []TopRow        `json:"top_devs"`
	Protocols  []CategoryRow   `json:"protocols"`
	Categories []CategoryRow   `json:"categories"`
}

// Sampling 返回最近一次 meta 声明的采样率。
func (s *Store) Sampling(ctx context.Context) (json.RawMessage, bool, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT sampling FROM devices WHERE sampling IS NOT NULL ORDER BY last_seen DESC LIMIT 1`).Scan(&raw)
	if err == pgx.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var v struct {
		Flow *int `json:"flow"`
		DNS  *int `json:"dns"`
	}
	_ = json.Unmarshal(raw, &v)
	sampled := (v.Flow != nil && *v.Flow > 1) || (v.DNS != nil && *v.DNS > 1)
	return json.RawMessage(raw), sampled, nil
}

// Overview 汇总 KPI、趋势、Top 与分布。dev 非空时用于内网设备详情。
func (s *Store) Overview(ctx context.Context, from, to time.Time, sender, dev string) (Overview, error) {
	table, interval := aggTableFor(from, to)
	out := Overview{From: from, To: to, Interval: interval, Trend: []TrendPoint{},
		TopApps: []TopRow{}, TopDomains: []TopRow{}, TopPeers: []TopRow{}, TopDevs: []TopRow{},
		Protocols: []CategoryRow{}, Categories: []CategoryRow{}}

	raw, sampled, err := s.Sampling(ctx)
	if err != nil {
		return out, err
	}
	out.Sampling, out.Sampled = raw, sampled

	extra := ""
	args := []any{from, to}
	if sender != "" {
		args = append(args, sender)
		extra += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	if dev != "" {
		args = append(args, dev)
		extra += fmt.Sprintf(" AND dev=$%d", len(args))
	}

	// KPI：设备维度来自 ip 快照累计 counters。
	err = s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT
			COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0), COALESCE(sum(bytes_total),0),
			COALESCE(sum(pkts),0), COALESCE(sum(flows),0), COALESCE(max(conns_max),0),
			COALESCE(max(rate_in_max),0), COALESCE(max(rate_out_max),0)
		FROM %s WHERE kind='dev' AND bucket>=$1 AND bucket<$2%s`, table, extra), args...).
		Scan(&out.KPI.BytesIn, &out.KPI.BytesOut, &out.KPI.BytesTotal, &out.KPI.Pkts,
			&out.KPI.Flows, &out.KPI.PeakConns, &out.KPI.PeakInBps, &out.KPI.PeakOutBps)
	if err != nil {
		return out, fmt.Errorf("总览 KPI: %w", err)
	}
	secs := to.Sub(from).Seconds()
	if secs > 0 {
		out.KPI.AvgInBps = int64(float64(out.KPI.BytesIn) * 8 / secs)
		out.KPI.AvgOutBps = int64(float64(out.KPI.BytesOut) * 8 / secs)
	}

	_ = s.pool.QueryRow(ctx, fmt.Sprintf(
		`SELECT COALESCE(sum(flows),0) FROM %s WHERE kind='port' AND bucket>=$1 AND bucket<$2%s`,
		table, extra), args...).Scan(&out.KPI.Sessions)
	_ = s.pool.QueryRow(ctx, fmt.Sprintf(
		`SELECT COALESCE(sum(flows),0) FROM %s WHERE kind='app' AND bucket>=$1 AND bucket<$2%s`,
		table, extra), args...).Scan(&out.KPI.Flows)
	_ = s.pool.QueryRow(ctx, fmt.Sprintf(
		`SELECT count(DISTINCT app_id) FROM %s WHERE kind='app' AND bucket>=$1 AND bucket<$2%s`,
		table, extra), args...).Scan(&out.KPI.Apps)
	if dev != "" {
		_ = s.pool.QueryRow(ctx,
			`SELECT count(DISTINCT qname) FROM dns_events WHERE ts>=$1 AND ts<$2 AND dev=$3`,
			from, to, dev).Scan(&out.KPI.Domains)
	} else {
		_ = s.pool.QueryRow(ctx, fmt.Sprintf(
			`SELECT count(DISTINCT domain) FROM %s WHERE kind='domain' AND bucket>=$1 AND bucket<$2%s`,
			table, extra), args...).Scan(&out.KPI.Domains)
	}
	_ = s.pool.QueryRow(ctx, fmt.Sprintf(
		`SELECT count(DISTINCT dev) FROM %s WHERE kind='dev' AND bucket>=$1 AND bucket<$2%s`,
		table, extra), args...).Scan(&out.KPI.Devices)

	dnsArgs := []any{from, to}
	dnsExtra := ""
	if sender != "" {
		dnsArgs = append(dnsArgs, sender)
		dnsExtra += fmt.Sprintf(" AND sender=$%d", len(dnsArgs))
	}
	if dev != "" {
		dnsArgs = append(dnsArgs, dev)
		dnsExtra += fmt.Sprintf(" AND dev=$%d", len(dnsArgs))
	}
	// 新契约 query/response 各一行；旧数据 direction 为空，按旧 response 计数。
	// 不能用 count(*) 直接把 query 算成查询次数。
	hasNewExtra := strings.ReplaceAll(strings.ReplaceAll(dnsExtra, "sender", "d2.sender"), "dev", "d2.dev")
	if err := s.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT CASE WHEN EXISTS (
				SELECT 1 FROM dns_events d2 WHERE d2.ts>=$1 AND d2.ts<$2%s AND d2.direction='query'
			) THEN count(*) FILTER (WHERE direction='query')
			ELSE count(*) FILTER (WHERE direction IS NULL) END
			FROM dns_events WHERE ts>=$1 AND ts<$2%s`, hasNewExtra, dnsExtra),
		dnsArgs...).Scan(&out.KPI.DNS); err != nil {
		return out, fmt.Errorf("DNS 计数: %w", err)
	}
	if err := s.pool.QueryRow(ctx,
		fmt.Sprintf(`SELECT count(*) FROM traffic_events WHERE ts>=$1 AND ts<$2%s`, dnsExtra),
		dnsArgs...).Scan(&out.KPI.Traffic); err != nil {
		return out, fmt.Errorf("traffic 计数: %w", err)
	}

	// 趋势：设备维度按桶聚合；源表按跨度选细粒度，再合并成约 240 个等宽点，
	// 避免 7 天窗口只有 7 个一天粒度的点、曲线看不出形状。
	span := to.Sub(from)
	trendTable := trendSourceTable(span)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT bucket,
			COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0), COALESCE(max(conns_max),0)
		FROM %s WHERE kind='dev' AND bucket>=$1 AND bucket<$2%s
		GROUP BY bucket ORDER BY bucket`, trendTable, extra), args...)
	if err != nil {
		return out, fmt.Errorf("趋势查询: %w", err)
	}
	for rows.Next() {
		var p TrendPoint
		if err := rows.Scan(&p.TS, &p.BytesIn, &p.BytesOut, &p.Conns); err != nil {
			rows.Close()
			return out, err
		}
		out.Trend = append(out.Trend, p)
	}
	rows.Close()
	out.Trend = mergeTrendBuckets(out.Trend, trendBucketWidth(span, trendTable))

	limit := 5
	for _, spec := range []struct {
		dim  string
		dest *[]TopRow
	}{{"app", &out.TopApps}, {"domain", &out.TopDomains}, {"peer", &out.TopPeers}, {"dev", &out.TopDevs}} {
		r, err := s.topSnapshot(ctx, TopQuery{Dim: spec.dim, Metric: "bytes", From: from, To: to,
			Sender: sender, Dev: dev, Page: 1, Limit: limit})
		if err != nil {
			return out, err
		}
		*spec.dest = r.Rows
	}

	// 协议分布来自会话（flow 日志关闭时为空，UI 需提示）。
	out.Protocols, err = s.categoryRows(ctx, table, "port", "proto", from, to, sender, dev)
	if err != nil {
		return out, err
	}
	out.Categories, err = s.categoryRows(ctx, table, "app", "app_category", from, to, sender, dev)
	if err != nil {
		return out, err
	}
	return out, nil
}

func (s *Store) categoryRows(ctx context.Context, table, kind, keyCol string, from, to time.Time, sender, dev string) ([]CategoryRow, error) {
	args := []any{from, to}
	cond := ""
	if sender != "" {
		args = append(args, sender)
		cond += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	if dev != "" {
		args = append(args, dev)
		cond += fmt.Sprintf(" AND dev=$%d", len(args))
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s::text, COALESCE(sum(bytes_total),0)
		FROM %s WHERE kind='%s' AND bucket>=$1 AND bucket<$2%s
		GROUP BY %s ORDER BY 2 DESC LIMIT 20`, keyCol, table, kind, cond, keyCol), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CategoryRow{}
	for rows.Next() {
		var r CategoryRow
		if err := rows.Scan(&r.Key, &r.BytesTotal); err != nil {
			return nil, err
		}
		r.Label = r.Key
		if keyCol == "proto" {
			switch r.Key {
			case "6":
				r.Label = "TCP"
			case "17":
				r.Label = "UDP"
			case "1":
				r.Label = "ICMP"
			case "58":
				r.Label = "ICMPv6"
			case "132":
				r.Label = "SCTP"
			default:
				r.Label = "其他"
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- 会话

type SessionFilter struct {
	From, To     time.Time
	Sender       string
	Dev          string
	Peer         string
	Domain       string
	AppID        int64
	Proto        int
	Sport        int
	Dport        int
	IfName       string
	FlowID       string
	CloseReason  string
	AppSource    string
	DomainSource string
	VLAN         int
	MinBytes     int64
	CursorTS     time.Time
	CursorID     int64
	Limit        int
}

type SessionRow struct {
	ID           int64     `json:"id"`
	TS           time.Time `json:"ts"`
	EndTS        *int64    `json:"end_ts,omitempty"`
	Dev          string    `json:"dev"`
	Peer         string    `json:"peer"`
	IPVer        *int      `json:"ipver,omitempty"`
	Proto        *int      `json:"proto,omitempty"`
	Sport        *int      `json:"sport,omitempty"`
	Dport        *int      `json:"dport,omitempty"`
	AppID        *int64    `json:"app_id,omitempty"`
	AppName      string    `json:"app_name,omitempty"`
	AppNameZh    string    `json:"app_name_zh,omitempty"`
	AppCategory  string    `json:"app_category,omitempty"`
	AppCatID     *int      `json:"app_cat_id,omitempty"`
	Hostname     string    `json:"hostname,omitempty"`
	Domain       string    `json:"domain,omitempty"`
	FlowID       string    `json:"flow_id,omitempty"`
	AppSource    string    `json:"app_source,omitempty"`
	DomainSource string    `json:"domain_source,omitempty"`
	SNI          string    `json:"sni,omitempty"`
	Host         string    `json:"host,omitempty"`
	TLSVersion   *int      `json:"tls_version,omitempty"`
	VLAN         *int      `json:"vlan,omitempty"`
	CloseReason  string    `json:"close_reason,omitempty"`
	PktsC2S      *int64    `json:"pkts_c2s,omitempty"`
	PktsS2C      *int64    `json:"pkts_s2c,omitempty"`
	BytesC2S     *int64    `json:"bytes_c2s,omitempty"`
	BytesS2C     *int64    `json:"bytes_s2c,omitempty"`
	BytesTotal   *int64    `json:"bytes_total,omitempty"`
	DurMS        *int64    `json:"dur_ms,omitempty"`
	FirstSeenMS  *int64    `json:"first_seen_ms,omitempty"`
	LastSeenMS   *int64    `json:"last_seen_ms,omitempty"`
	TCPState     *int      `json:"tcp_state,omitempty"`
	RTTUS        *int      `json:"rtt_us,omitempty"`
	ClntUS       *int      `json:"clnt_us,omitempty"`
	MSS          *int      `json:"mss,omitempty"`
	RetransC2S   *int      `json:"retrans_c2s,omitempty"`
	RetransS2C   *int      `json:"retrans_s2c,omitempty"`
	IfName       string    `json:"ifname,omitempty"`
	Mac          string    `json:"mac,omitempty"`
	Country      string    `json:"country,omitempty"`
	Province     string    `json:"province,omitempty"`
	City         string    `json:"city,omitempty"`
	District     string    `json:"district,omitempty"`
	ISP          string    `json:"isp,omitempty"`
	ASN          *int64    `json:"asn,omitempty"`
	Trunc        *int      `json:"trunc,omitempty"`
	Sender       string    `json:"sender"`
}

type SessionResult struct {
	Rows       []SessionRow `json:"rows"`
	NextCursor string       `json:"next_cursor"`
	HasMore    bool         `json:"has_more"`
}

// Sessions 按 (ts,id) keyset 分页查询会话。
func (s *Store) Sessions(ctx context.Context, f SessionFilter) (SessionResult, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	// 图表采样需要 600 点；表格翻页仍是 50–200，不受影响。
	if f.Limit > 600 {
		f.Limit = 600
	}
	args := []any{f.From, f.To}
	conds := []string{"ts>=$1", "ts<$2"}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	// 排除 appdpi → applog 采集链路会话（全局开关）
	if s.exclusionEnabled(ctx) {
		port, ips := exclusionArgs()
		args = append(args, port, ips)
		conds = append(conds, "NOT "+ingestExcludedExpr(len(args)-1, len(args)))
	}
	if f.Sender != "" {
		add("sender=$%d", f.Sender)
	}
	if f.Dev != "" {
		add("dev=$%d", f.Dev)
	}
	if f.Peer != "" {
		add("peer=$%d", f.Peer)
	}
	if f.Domain != "" {
		add("domain ILIKE '%%'||$%d||'%%'", f.Domain)
	}
	if f.AppID > 0 {
		add("app_id=$%d", f.AppID)
	} else if f.AppID < 0 {
		conds = append(conds, "FALSE")
	}
	if f.Proto > 0 {
		add("proto=$%d", f.Proto)
	}
	if f.Sport > 0 {
		add("sport=$%d", f.Sport)
	}
	if f.Dport > 0 {
		add("dport=$%d", f.Dport)
	}
	if f.IfName != "" {
		add("ifname=$%d", f.IfName)
	}
	if f.FlowID != "" {
		add("flow_id=$%d", f.FlowID)
	}
	if f.CloseReason != "" {
		add("close_reason=$%d", f.CloseReason)
	}
	if f.AppSource != "" {
		add("app_source=$%d", f.AppSource)
	}
	if f.DomainSource != "" {
		add("domain_source=$%d", f.DomainSource)
	}
	if f.VLAN > 0 {
		add("vlan=$%d", f.VLAN)
	}
	if f.MinBytes > 0 {
		add("bytes_total>=$%d", f.MinBytes)
	}
	if !f.CursorTS.IsZero() && f.CursorID > 0 {
		args = append(args, f.CursorTS, f.CursorID)
		conds = append(conds, fmt.Sprintf("(ts,id)<($%d,$%d)", len(args)-1, len(args)))
	}
	args = append(args, f.Limit+1)
	sql := fmt.Sprintf(`SELECT id, ts, end_ts, dev, peer, ipver, proto, sport, dport, app_id,
			COALESCE(app_name,''), COALESCE(app_name_zh,''), COALESCE(app_category,''), app_cat_id,
			COALESCE(domain,''), COALESCE(flow_id,''), COALESCE(app_source,''),
			COALESCE(domain_source,''), COALESCE(sni,''), COALESCE(host,''), tls_version,
			vlan, COALESCE(close_reason,''), pkts_c2s, pkts_s2c, bytes_c2s, bytes_s2c,
			bytes_total, dur_ms, first_seen_ms, last_seen_ms, tcp_state, rtt_us, clnt_us, mss,
			retrans_c2s, retrans_s2c, COALESCE(ifname,''), COALESCE(mac,''),
			COALESCE(country,''), COALESCE(province,''), COALESCE(city,''), COALESCE(district,''), COALESCE(isp,''), asn, trunc, sender
		FROM flow_events WHERE %s ORDER BY ts DESC, id DESC LIMIT $%d`,
		strings.Join(conds, " AND "), len(args))
	devAssets := s.devAssetMap(ctx)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return SessionResult{}, fmt.Errorf("会话查询: %w", err)
	}
	defer rows.Close()
	res := SessionResult{Rows: []SessionRow{}}
	for rows.Next() {
		var r SessionRow
		if err := rows.Scan(&r.ID, &r.TS, &r.EndTS, &r.Dev, &r.Peer, &r.IPVer, &r.Proto,
			&r.Sport, &r.Dport, &r.AppID, &r.AppName, &r.AppNameZh, &r.AppCategory, &r.AppCatID, &r.Domain,
			&r.FlowID, &r.AppSource, &r.DomainSource, &r.SNI, &r.Host, &r.TLSVersion, &r.VLAN,
			&r.CloseReason, &r.PktsC2S, &r.PktsS2C, &r.BytesC2S, &r.BytesS2C, &r.BytesTotal, &r.DurMS,
			&r.FirstSeenMS, &r.LastSeenMS, &r.TCPState, &r.RTTUS, &r.ClntUS, &r.MSS,
			&r.RetransC2S, &r.RetransS2C, &r.IfName, &r.Mac, &r.Country, &r.Province,
			&r.City, &r.District, &r.ISP, &r.ASN, &r.Trunc, &r.Sender); err != nil {
			return res, err
		}
		// 采集端不发主机名、MAC 近乎为空：用 device_assets 里该 IP 的资产补名
		if a, ok := devAssets[r.Dev]; ok {
			if r.Hostname == "" {
				r.Hostname = a.Hostname
			}
			if r.Mac == "" {
				r.Mac = a.Mac
			}
		}
		res.Rows = append(res.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	if len(res.Rows) > f.Limit {
		res.HasMore = true
		res.Rows = res.Rows[:f.Limit]
	}
	return res, nil
}

// ---------------------------------------------------------------- DNS / 策略

type DNSFilter struct {
	From, To   time.Time
	Sender     string
	Dev        string
	QName      string
	QNameExact bool
	AppID      int64
	QType      int
	RCode      *int
	Direction  string
	Status     string
	CursorTS   time.Time
	CursorID   int64
	Limit      int
}

type DNSRow struct {
	ID           int64               `json:"id"`
	TS           time.Time           `json:"ts"`
	Dev          string              `json:"dev"`
	Hostname     string              `json:"hostname,omitempty"`
	Peer         string              `json:"peer"`
	QName        string              `json:"qname"`
	QType        *int                `json:"qtype,omitempty"`
	A            string              `json:"a,omitempty"`
	AppID        *int64              `json:"app_id,omitempty"`
	AppName      string              `json:"app_name,omitempty"`
	AppNameZh    string              `json:"app_name_zh,omitempty"`
	AppCategory  string              `json:"app_category,omitempty"`
	AppCatID     *int                `json:"app_cat_id,omitempty"`
	RCode        *int                `json:"rcode,omitempty"`
	Direction    string              `json:"direction,omitempty"`
	DNSID        *int                `json:"dns_id,omitempty"`
	QueryTS      *int64              `json:"query_ts,omitempty"`
	ElapsedMS    *int                `json:"elapsed_ms,omitempty"`
	Status       string              `json:"status,omitempty"`
	AnswersCount *int                `json:"answers_count,omitempty"`
	MinTTL       *int                `json:"min_ttl,omitempty"`
	AAAA         string              `json:"aaaa,omitempty"`
	AnswerIPs    []model.DNSAnswerIP `json:"answer_ips,omitempty"`
	CNAME        string              `json:"cname,omitempty"`
	QuerySize    *int                `json:"query_size,omitempty"`
	ResponseSize *int                `json:"response_size,omitempty"`
	TC           *int                `json:"tc,omitempty"`
	Mac          string              `json:"mac,omitempty"`
	Country      string              `json:"country,omitempty"`
	Province     string              `json:"province,omitempty"`
	City         string              `json:"city,omitempty"`
	District     string              `json:"district,omitempty"`
	ISP          string              `json:"isp,omitempty"`
	ASN          *int64              `json:"asn,omitempty"`
	Trunc        *int                `json:"trunc,omitempty"`
	Sender       string              `json:"sender"`
	// 以下字段按解析结果 a（应答 IP）归属地解析，不是 DNS 服务器归属：
	// 优先 peer_geo 最新态，缺失时回退到同 IP 最近一次 flow 地理。
	ACountry  string `json:"a_country,omitempty"`
	AProvince string `json:"a_province,omitempty"`
	ACity     string `json:"a_city,omitempty"`
	AISP      string `json:"a_isp,omitempty"`
}

type DNSResult struct {
	Rows       []DNSRow `json:"rows"`
	NextCursor string   `json:"next_cursor"`
	HasMore    bool     `json:"has_more"`
}

// legacyDNSAnswerIPs 为没有 answer_ips 的旧记录补齐应答列表：a 带旧的 a_* 归属地，
// aaaa 只保留地址本身。新记录由 appdpi 的 answer_ips 直接给出完整列表与逐 IP 地理，
// 这里不会用 peer_geo/flow 回填缺失的地理。
func legacyDNSAnswerIPs(r DNSRow) []model.DNSAnswerIP {
	out := make([]model.DNSAnswerIP, 0, 2)
	if r.A != "" {
		out = append(out, model.DNSAnswerIP{
			IP: r.A, Country: r.ACountry, Province: r.AProvince, City: r.ACity, ISP: r.AISP,
		})
	}
	if r.AAAA != "" && r.AAAA != r.A {
		out = append(out, model.DNSAnswerIP{IP: r.AAAA})
	}
	return out
}

func (s *Store) DNS(ctx context.Context, f DNSFilter) (DNSResult, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	args := []any{f.From, f.To}
	conds := []string{"ts>=$1", "ts<$2"}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.Sender != "" {
		add("sender=$%d", f.Sender)
	}
	if f.Dev != "" {
		add("dev=$%d", f.Dev)
	}
	if f.QName != "" {
		if f.QNameExact {
			add("qname=$%d", f.QName)
		} else {
			add("qname ILIKE '%%'||$%d||'%%'", f.QName)
		}
	}
	if f.AppID > 0 {
		add("app_id=$%d", f.AppID)
	} else if f.AppID < 0 {
		conds = append(conds, "FALSE")
	}
	if f.QType > 0 {
		add("qtype=$%d", f.QType)
	}
	if f.RCode != nil {
		add("rcode=$%d", *f.RCode)
	}
	if f.Direction != "" {
		add("direction=$%d", f.Direction)
	}
	if f.Status != "" {
		add("status=$%d", f.Status)
	}
	if !f.CursorTS.IsZero() && f.CursorID > 0 {
		args = append(args, f.CursorTS, f.CursorID)
		conds = append(conds, fmt.Sprintf("(ts,id)<($%d,$%d)", len(args)-1, len(args)))
	}
	args = append(args, f.Limit+1)
	sql := fmt.Sprintf(`SELECT id, ts, dev, COALESCE(peer,''), qname, qtype, COALESCE(a,''), app_id,
			COALESCE(app_name,''), COALESCE(app_name_zh,''), COALESCE(app_category,''), app_cat_id, rcode, COALESCE(direction,''), dns_id,
			query_ts, elapsed_ms, COALESCE(status,''), answers_count, min_ttl, COALESCE(aaaa,''),
			COALESCE(cname,''), query_size, response_size, tc, COALESCE(mac,''),
			COALESCE(country,''), COALESCE(province,''), COALESCE(city,''), COALESCE(district,''), COALESCE(isp,''), asn, trunc, sender,
			COALESCE(answer_ips,'null'::jsonb),
			COALESCE(ag.a_country, fg.f_country,''), COALESCE(ag.a_province, fg.f_province,''),
			COALESCE(ag.a_city, fg.f_city,''), COALESCE(ag.a_isp, fg.f_isp,'')
		FROM dns_events
		LEFT JOIN LATERAL (
			SELECT pg.country AS a_country, pg.province AS a_province, pg.city AS a_city, pg.isp AS a_isp
			FROM peer_geo pg
			WHERE pg.sender=dns_events.sender AND pg.peer=dns_events.a AND dns_events.a<>''
			LIMIT 1
		) ag ON true
		LEFT JOIN LATERAL (
			SELECT f.country AS f_country, f.province AS f_province, f.city AS f_city, f.isp AS f_isp
			FROM flow_events f
			WHERE f.sender=dns_events.sender AND f.peer=dns_events.a AND dns_events.a<>''
				AND COALESCE(f.country,'')<>''
			ORDER BY f.ts DESC LIMIT 1
		) fg ON true
		WHERE %s ORDER BY ts DESC, id DESC LIMIT $%d`,
		strings.Join(conds, " AND "), len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return DNSResult{}, fmt.Errorf("DNS 查询: %w", err)
	}
	defer rows.Close()
	// dns_events 没有中文名列、也基本没有主机名：从缓存映射补齐
	zhMap := s.appNameZhMap(ctx)
	devAssets := s.devAssetMap(ctx)
	res := DNSResult{Rows: []DNSRow{}}
	for rows.Next() {
		var r DNSRow
		var answerRaw []byte
		if err := rows.Scan(&r.ID, &r.TS, &r.Dev, &r.Peer, &r.QName, &r.QType, &r.A,
			&r.AppID, &r.AppName, &r.AppNameZh, &r.AppCategory, &r.AppCatID, &r.RCode, &r.Direction, &r.DNSID,
			&r.QueryTS, &r.ElapsedMS, &r.Status, &r.AnswersCount, &r.MinTTL, &r.AAAA,
			&r.CNAME, &r.QuerySize, &r.ResponseSize, &r.TC, &r.Mac, &r.Country,
			&r.Province, &r.City, &r.District, &r.ISP, &r.ASN, &r.Trunc, &r.Sender,
			&answerRaw, &r.ACountry, &r.AProvince, &r.ACity, &r.AISP); err != nil {
			return res, err
		}
		if len(answerRaw) > 0 && string(answerRaw) != "null" {
			if err := json.Unmarshal(answerRaw, &r.AnswerIPs); err != nil {
				return res, fmt.Errorf("解析 DNS answer_ips: %w", err)
			}
		}
		if len(r.AnswerIPs) == 0 {
			r.AnswerIPs = legacyDNSAnswerIPs(r)
		}
		// dns_events 无中文名列：用 flow_events 的 app_id→中文名映射补齐
		if r.AppNameZh == "" && r.AppID != nil {
			r.AppNameZh = zhMap[*r.AppID]
		}
		if a, ok := devAssets[r.Dev]; ok {
			r.Hostname = a.Hostname
			if r.Mac == "" {
				r.Mac = a.Mac
			}
		}
		res.Rows = append(res.Rows, r)
	}
	if len(res.Rows) > f.Limit {
		res.HasMore = true
		res.Rows = res.Rows[:f.Limit]
	}
	return res, rows.Err()
}

type TrafficFilter struct {
	From, To time.Time
	Sender   string
	Dev      string
	Dst      string
	FlowID   string
	Kind     string
	Action   string
	Phase    string
	Mode     string
	PolicyID int
	CursorTS time.Time
	CursorID int64
	Limit    int
}

// TrafficRow 保持旧字段名（type/desc/appname/appcname）兼容，同时透出 traffic schema=2 全字段。
type TrafficRow struct {
	ID           int64     `json:"id"`
	TS           time.Time `json:"ts"`
	Schema       *int      `json:"schema,omitempty"`
	WallTime     string    `json:"time,omitempty"`
	Phase        string    `json:"phase,omitempty"`
	HitTS        *int64    `json:"hit_ts,omitempty"`
	FlowID       string    `json:"flow_id,omitempty"`
	Kind         string    `json:"type,omitempty"`
	Action       string    `json:"action,omitempty"`
	Mode         string    `json:"mode,omitempty"`
	PolicyID     *int      `json:"policy_id,omitempty"`
	RuleDesc     string    `json:"rule_desc,omitempty"`
	Sched        string    `json:"sched,omitempty"`
	Description  string    `json:"desc,omitempty"`
	Dev          string    `json:"dev"`
	Dst          string    `json:"dst,omitempty"`
	Sport        *int      `json:"sport,omitempty"`
	Dport        *int      `json:"dport,omitempty"`
	Proto        *int      `json:"proto,omitempty"`
	IPVer        *int      `json:"ipver,omitempty"`
	IfName       string    `json:"ifname,omitempty"`
	AppID        *int64    `json:"app_id,omitempty"`
	AppName      string    `json:"appname,omitempty"`
	AppCName     string    `json:"appcname,omitempty"`
	AppCategory  string    `json:"app_category,omitempty"`
	AppCatID     *int      `json:"app_cat_id,omitempty"`
	AppFlags     *int      `json:"app_flags,omitempty"`
	AppSource    string    `json:"app_source,omitempty"`
	Domain       string    `json:"domain,omitempty"`
	DomainSource string    `json:"domain_source,omitempty"`
	SrcMac       string    `json:"src_mac,omitempty"`
	SrcHost      string    `json:"src_host,omitempty"`
	Country      string    `json:"country,omitempty"`
	Province     string    `json:"province,omitempty"`
	City         string    `json:"city,omitempty"`
	District     string    `json:"district,omitempty"`
	ISP          string    `json:"isp,omitempty"`
	ASN          *int64    `json:"asn,omitempty"`
	GeoISO       string    `json:"geo_iso,omitempty"`
	GeoSource    string    `json:"geo_source,omitempty"`
	Pipe         *int      `json:"pipe,omitempty"`
	PipeName     string    `json:"pipe_name,omitempty"`
	TTLS         *int      `json:"ttl_s,omitempty"`
	Pri          *int      `json:"pri,omitempty"`
	TOS          *int      `json:"tos,omitempty"`
	DurationMS   *int64    `json:"duration_ms,omitempty"`
	FirstSeenMS  *int64    `json:"first_seen_ms,omitempty"`
	LastSeenMS   *int64    `json:"last_seen_ms,omitempty"`
	BytesC2S     *int64    `json:"bytes_c2s,omitempty"`
	BytesS2C     *int64    `json:"bytes_s2c,omitempty"`
	PktsC2S      *int64    `json:"pkts_c2s,omitempty"`
	PktsS2C      *int64    `json:"pkts_s2c,omitempty"`
	RTTUS        *int      `json:"rtt_us,omitempty"`
	ClntUS       *int      `json:"clnt_us,omitempty"`
	MSS          *int      `json:"mss,omitempty"`
	RetransC2S   *int      `json:"retrans_c2s,omitempty"`
	RetransS2C   *int      `json:"retrans_s2c,omitempty"`
	JA3Known     *int      `json:"ja3_known,omitempty"`
	TCPState     *int      `json:"tcp_state,omitempty"`
	Rulepack     string    `json:"rulepack,omitempty"`
	Sender       string    `json:"sender"`
}

type TrafficResult struct {
	Rows       []TrafficRow `json:"rows"`
	NextCursor string       `json:"next_cursor"`
	HasMore    bool         `json:"has_more"`
}

func (s *Store) Traffic(ctx context.Context, f TrafficFilter) (TrafficResult, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	args := []any{f.From, f.To}
	conds := []string{"ts>=$1", "ts<$2"}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.Sender != "" {
		add("sender=$%d", f.Sender)
	}
	if f.Dev != "" {
		add("dev=$%d", f.Dev)
	}
	if f.Dst != "" {
		add("dst=$%d", f.Dst)
	}
	if f.FlowID != "" {
		add("flow_id=$%d", f.FlowID)
	}
	if f.Kind != "" {
		add("kind=$%d", f.Kind)
	}
	if f.Action != "" {
		add("COALESCE(NULLIF(action,''), CASE kind WHEN 'permit' THEN 'allow' WHEN 'ratelimit' THEN 'shape' ELSE 'deny' END)=$%d", f.Action)
	}
	if f.Phase != "" {
		add("phase=$%d", f.Phase)
	}
	if f.Mode != "" {
		add("mode=$%d", f.Mode)
	}
	if f.PolicyID > 0 {
		add("policy_id=$%d", f.PolicyID)
	}
	if !f.CursorTS.IsZero() && f.CursorID > 0 {
		args = append(args, f.CursorTS, f.CursorID)
		conds = append(conds, fmt.Sprintf("(ts,id)<($%d,$%d)", len(args)-1, len(args)))
	}
	args = append(args, f.Limit+1)
	sql := fmt.Sprintf(`SELECT id, ts, schema, COALESCE(wall_time,''), COALESCE(phase,''),
			hit_ts, COALESCE(flow_id,''), COALESCE(kind,''), COALESCE(action,''),
			COALESCE(mode,''), policy_id, COALESCE(rule_desc,''), COALESCE(sched,''),
			COALESCE(description,''), dev, COALESCE(dst,''), sport, dport, proto, ipver,
			COALESCE(ifname,''), app_id, COALESCE(app_name,''), COALESCE(app_name_zh,''),
			COALESCE(app_category,''), app_cat_id, app_flags, COALESCE(app_source,''),
			COALESCE(domain,''), COALESCE(domain_source,''), COALESCE(src_mac,''),
			COALESCE(src_host,''), COALESCE(country,''), COALESCE(province,''),
			COALESCE(city,''), COALESCE(district,''), COALESCE(isp,''), asn,
			COALESCE(geo_iso,''), COALESCE(geo_source,''), pipe, COALESCE(pipe_name,''),
			ttl_s, pri, tos, duration_ms, first_seen_ms, last_seen_ms, bytes_c2s,
			bytes_s2c, pkts_c2s, pkts_s2c, rtt_us, clnt_us, mss, retrans_c2s,
			retrans_s2c, ja3_known, tcp_state, COALESCE(rulepack,''), sender
		FROM traffic_events WHERE %s ORDER BY ts DESC, id DESC LIMIT $%d`,
		strings.Join(conds, " AND "), len(args))
	devAssets := s.devAssetMap(ctx)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return TrafficResult{}, fmt.Errorf("traffic 查询: %w", err)
	}
	defer rows.Close()
	res := TrafficResult{Rows: []TrafficRow{}}
	for rows.Next() {
		var r TrafficRow
		if err := rows.Scan(&r.ID, &r.TS, &r.Schema, &r.WallTime, &r.Phase, &r.HitTS,
			&r.FlowID, &r.Kind, &r.Action, &r.Mode, &r.PolicyID, &r.RuleDesc,
			&r.Sched, &r.Description, &r.Dev, &r.Dst, &r.Sport, &r.Dport,
			&r.Proto, &r.IPVer, &r.IfName, &r.AppID, &r.AppName, &r.AppCName,
			&r.AppCategory, &r.AppCatID, &r.AppFlags, &r.AppSource, &r.Domain,
			&r.DomainSource, &r.SrcMac, &r.SrcHost, &r.Country, &r.Province,
			&r.City, &r.District, &r.ISP, &r.ASN, &r.GeoISO, &r.GeoSource,
			&r.Pipe, &r.PipeName, &r.TTLS, &r.Pri, &r.TOS, &r.DurationMS,
			&r.FirstSeenMS, &r.LastSeenMS, &r.BytesC2S, &r.BytesS2C, &r.PktsC2S,
			&r.PktsS2C, &r.RTTUS, &r.ClntUS, &r.MSS, &r.RetransC2S, &r.RetransS2C,
			&r.JA3Known, &r.TCPState, &r.Rulepack, &r.Sender); err != nil {
			return res, err
		}
		// 策略事件日志几乎不带主机名/MAC：按内网 IP 从资产表补
		if a, ok := devAssets[r.Dev]; ok {
			if r.SrcHost == "" {
				r.SrcHost = a.Hostname
			}
			if r.SrcMac == "" {
				r.SrcMac = a.Mac
			}
		}
		res.Rows = append(res.Rows, r)
	}
	if len(res.Rows) > f.Limit {
		res.HasMore = true
		res.Rows = res.Rows[:f.Limit]
	}
	return res, rows.Err()
}

// ---------------------------------------------------------------- 设备与质量

type DeviceRow struct {
	Sender             string          `json:"sender"`
	Name               string          `json:"name,omitempty"`
	SchemaVersion      *int            `json:"schema_version,omitempty"`
	Engine             string          `json:"engine,omitempty"`
	Rulepack           string          `json:"rulepack,omitempty"`
	AppTopN            *int            `json:"app_top_n,omitempty"`
	GeoIP              string          `json:"geoip,omitempty"`
	Sampling           json.RawMessage `json:"sampling,omitempty"`
	CapabilitiesByType json.RawMessage `json:"capabilities_by_type,omitempty"`
	FirstSeen          time.Time       `json:"first_seen"`
	LastSeen           time.Time       `json:"last_seen"`
}

func (s *Store) Devices(ctx context.Context) ([]DeviceRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT d.sender, COALESCE(c.display_name,''),
			d.schema_version, COALESCE(d.engine,''), COALESCE(d.rulepack,''),
			d.app_top_n, COALESCE(d.geoip,''), d.sampling, d.capabilities_by_type, d.first_seen, d.last_seen
		FROM devices d LEFT JOIN sender_configs c ON c.sender = d.sender
		ORDER BY d.sender`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeviceRow{}
	for rows.Next() {
		var d DeviceRow
		var sampling, caps []byte
		if err := rows.Scan(&d.Sender, &d.Name, &d.SchemaVersion, &d.Engine, &d.Rulepack, &d.AppTopN,
			&d.GeoIP, &sampling, &caps, &d.FirstSeen, &d.LastSeen); err != nil {
			return nil, err
		}
		if len(sampling) > 0 {
			d.Sampling = sampling
		}
		if len(caps) > 0 {
			d.CapabilitiesByType = caps
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type Quality struct {
	Batches       int64              `json:"batches"`
	Records       int64              `json:"records"`
	Accepted      int64              `json:"accepted"`
	Duplicates    int64              `json:"duplicates"`
	Rejected      int64              `json:"rejected"`
	Expired       int64              `json:"expired"`
	LastBatchAt   *time.Time         `json:"last_batch_at,omitempty"`
	Devices       []QualityDev       `json:"devices"`
	RecentErrors  []QualityError     `json:"recent_errors"`
	FieldCoverage []FieldCoverageRow `json:"field_coverage"`
}

// QualityError 是 ingest 死信，用于数据质量页定位坏记录。
type QualityError struct {
	ID         int64     `json:"id"`
	ReceivedAt time.Time `json:"received_at"`
	Sender     string    `json:"sender,omitempty"`
	Type       string    `json:"type,omitempty"`
	Seq        *int64    `json:"seq,omitempty"`
	Reason     string    `json:"reason"`
}

type QualityDev struct {
	Sender     string          `json:"sender"`
	LastSeen   time.Time       `json:"last_seen"`
	LagSeconds int64           `json:"lag_seconds"`
	Rulepack   string          `json:"rulepack,omitempty"`
	Sampling   json.RawMessage `json:"sampling,omitempty"`
}

func (s *Store) Quality(ctx context.Context, from, to time.Time) (Quality, error) {
	q := Quality{Devices: []QualityDev{}, RecentErrors: []QualityError{}, FieldCoverage: []FieldCoverageRow{}}
	err := s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(records_total),0),
			COALESCE(sum(accepted),0), COALESCE(sum(duplicates),0), COALESCE(sum(rejected),0),
			COALESCE(sum(expired),0), max(received_at)
		FROM ingest_batches WHERE received_at>=$1 AND received_at<$2`, from, to).
		Scan(&q.Batches, &q.Records, &q.Accepted, &q.Duplicates, &q.Rejected, &q.Expired, &q.LastBatchAt)
	if err != nil {
		return q, err
	}
	rows, err := s.pool.Query(ctx, `SELECT sender, last_seen, COALESCE(rulepack,''), sampling
		FROM devices ORDER BY last_seen DESC`)
	if err != nil {
		return q, err
	}
	defer rows.Close()
	now := time.Now().UTC()
	for rows.Next() {
		var d QualityDev
		var sampling []byte
		if err := rows.Scan(&d.Sender, &d.LastSeen, &d.Rulepack, &sampling); err != nil {
			return q, err
		}
		d.LagSeconds = int64(now.Sub(d.LastSeen).Seconds())
		if d.LagSeconds < 0 {
			d.LagSeconds = 0
		}
		if len(sampling) > 0 {
			d.Sampling = sampling
		}
		q.Devices = append(q.Devices, d)
	}
	if err := rows.Err(); err != nil {
		return q, err
	}
	q.FieldCoverage, err = s.FieldCoverage(ctx, from, to)
	if err != nil {
		return q, err
	}
	erows, err := s.pool.Query(ctx, `SELECT id, received_at, COALESCE(sender,''), COALESCE(type,''),
			seq, reason FROM ingest_errors WHERE received_at>=$1 AND received_at<$2
		ORDER BY id DESC LIMIT 20`, from, to)
	if err != nil {
		return q, err
	}
	defer erows.Close()
	for erows.Next() {
		var e QualityError
		if err := erows.Scan(&e.ID, &e.ReceivedAt, &e.Sender, &e.Type, &e.Seq, &e.Reason); err != nil {
			return q, err
		}
		q.RecentErrors = append(q.RecentErrors, e)
	}
	return q, erows.Err()
}

// AssetRow 是 ip 快照里最新的设备资产状态。
type AssetRow struct {
	Sender       string    `json:"sender"`
	Dev          string    `json:"dev"`
	Hostname     string    `json:"hostname,omitempty"`
	Mac          string    `json:"mac,omitempty"`
	Bridge       string    `json:"bridge,omitempty"`
	Vendor       string    `json:"vendor,omitempty"`
	VLAN         *int      `json:"vlan,omitempty"`
	IPVer        *int      `json:"ipver,omitempty"`
	InBlacklist  *int      `json:"inblacklist,omitempty"`
	OnlineMs     *int64    `json:"online_ms,omitempty"`
	Live         *int      `json:"live,omitempty"`
	Conns        *int64    `json:"conns,omitempty"`
	InBytes      *int64    `json:"in_bytes,omitempty"`
	OutBytes     *int64    `json:"out_bytes,omitempty"`
	InBps        *int64    `json:"in_bps,omitempty"`
	OutBps       *int64    `json:"out_bps,omitempty"`
	InBps1s      *int64    `json:"in_bps_1s,omitempty"`
	OutBps1s     *int64    `json:"out_bps_1s,omitempty"`
	InBps60s     *int64    `json:"in_bps_60s,omitempty"`
	OutBps60s    *int64    `json:"out_bps_60s,omitempty"`
	Rate1sValid  *int      `json:"rate_1s_valid,omitempty"`
	Rate60sValid *int      `json:"rate_60s_valid,omitempty"`
	FirstSeen    time.Time `json:"first_seen"`
	LastTS       time.Time `json:"last_ts"`
	// LastFlowTS 是最近 24h 内该设备最后一条 flow 的时间；用于在采集端
	// live 状态滞后/缺失时判断“近期是否真的有流量”，不参与累计流量口径。
	LastFlowTS *time.Time `json:"last_flow_ts,omitempty"`
}

// Assets 返回设备资产列表；search 匹配 IP/主机名/MAC。
func (s *Store) Assets(ctx context.Context, sender, search string, limit int) ([]AssetRow, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	args := []any{}
	conds := []string{"1=1"}
	if sender != "" {
		args = append(args, sender)
		conds = append(conds, fmt.Sprintf("sender=$%d", len(args)))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		n := len(args)
		conds = append(conds, fmt.Sprintf("(dev ILIKE $%d OR hostname ILIKE $%d OR mac ILIKE $%d)", n, n, n))
	}
	args = append(args, limit)
	sql := `SELECT sender, dev, COALESCE(hostname,''), COALESCE(mac,''), COALESCE(bridge,''),
			COALESCE(vendor,''), vlan, ipver, inblacklist, online_ms, live, conns,
			in_bytes, out_bytes, in_bps, out_bps, in_bps_1s, out_bps_1s,
			in_bps_60s, out_bps_60s, rate_1s_valid, rate_60s_valid, first_seen, last_ts
		FROM device_assets WHERE ` + strings.Join(conds, " AND ") +
		fmt.Sprintf(" ORDER BY last_ts DESC LIMIT $%d", len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetRow{}
	for rows.Next() {
		var a AssetRow
		if err := rows.Scan(&a.Sender, &a.Dev, &a.Hostname, &a.Mac, &a.Bridge, &a.Vendor,
			&a.VLAN, &a.IPVer, &a.InBlacklist, &a.OnlineMs, &a.Live, &a.Conns,
			&a.InBytes, &a.OutBytes, &a.InBps, &a.OutBps,
			&a.InBps1s, &a.OutBps1s, &a.InBps60s, &a.OutBps60s,
			&a.Rate1sValid, &a.Rate60sValid, &a.FirstSeen, &a.LastTS); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	// 批量补最近一次 flow，避免逐设备 N+1 查询。这里只做状态辅助：
	// 查询失败不应让资产列表整体 500，前端会退回到 live/conns/rate 判定。
	devs := make([]string, 0, len(out))
	seen := make(map[string]struct{}, len(out))
	for _, a := range out {
		if _, ok := seen[a.Dev]; ok {
			continue
		}
		seen[a.Dev] = struct{}{}
		devs = append(devs, a.Dev)
	}
	lastFlow := make(map[string]time.Time, len(devs))
	frows, ferr := s.pool.Query(ctx, `SELECT dev, max(ts) FROM flow_events
		WHERE dev = ANY($1::text[]) AND ts >= now() - interval '24 hours'
		GROUP BY dev`, devs)
	if ferr == nil {
		for frows.Next() {
			var dev string
			var ts time.Time
			if err := frows.Scan(&dev, &ts); err != nil {
				break
			}
			lastFlow[dev] = ts
		}
		frows.Close()
	}
	if len(lastFlow) > 0 {
		for i := range out {
			if ts, ok := lastFlow[out[i].Dev]; ok {
				t := ts
				out[i].LastFlowTS = &t
			}
		}
	}
	return out, nil
}
