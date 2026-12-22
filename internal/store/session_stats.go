package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// SessionStats 是"会话查询"页面图表的全量聚合结果：按流量取前 topN 个应用，
// 在这些应用的会话上做完整统计（不做采样）。
type SessionStats struct {
	Total     int64               `json:"total"`
	Bytes     int64               `json:"bytes"`
	AllBytes  int64               `json:"all_bytes"`
	AppTotal  int                 `json:"app_total"`
	DurP50    int64               `json:"dur_p50"`
	DurP95    int64               `json:"dur_p95"`
	Apps      []SessionStatApp    `json:"apps"`
	ProtoDur  []SessionStatProto  `json:"proto_dur"`
	DurHist   []SessionStatBucket `json:"dur_hist"`
	SizeHist  []SessionStatBucket `json:"size_hist"`
	Heat      []SessionStatHeat   `json:"heat"`
	PortTop   []SessionStatPort   `json:"port_top"`
	PortBytes []SessionStatPort   `json:"port_bytes"`
	Series    []SessionTimePoint  `json:"series"`
	AppDur    []SessionStatAppDur `json:"app_dur"`
}

type SessionStatApp struct {
	AppID int64  `json:"app_id"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"`
}

type SessionStatProto struct {
	Proto  int    `json:"proto"`
	Bucket string `json:"bucket"`
	Count  int64  `json:"count"`
}

type SessionStatBucket struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

type SessionStatHeat struct {
	Dur   int   `json:"dur"`
	Size  int   `json:"size"`
	Count int64 `json:"count"`
}

// SessionTimePoint 是按当前粒度归并后的时间序列点（点数 ≤120）。
type SessionTimePoint struct {
	TS    string `json:"ts"`
	Flows int64  `json:"flows"`
}

// SessionStatAppDur 是「应用 × 时长档」的会话数，用于看哪些应用产生长/短连接。
type SessionStatAppDur struct {
	AppID     int64  `json:"app_id"`
	Name      string `json:"name"`
	DurBucket int    `json:"dur_bucket"`
	Flows     int64  `json:"flows"`
}

type SessionStatPort struct {
	Port  int   `json:"port"`
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"`
}

// HasExtraFilters 判断是否带了时间之外的筛选条件。
// 预聚合表只有时间维度与 exclusion 标记，带任何额外条件都必须回落实时聚合，
// 否则图表会显示未筛选的全量结果。
func (f SessionFilter) HasExtraFilters() bool {
	return f.Sender != "" || f.Dev != "" || f.Peer != "" || f.Domain != "" ||
		f.AppID != 0 || f.Proto > 0 || f.Sport > 0 || f.Dport > 0 ||
		f.IfName != "" || f.FlowID != "" || f.CloseReason != "" ||
		f.AppSource != "" || f.DomainSource != "" || f.VLAN > 0 || f.MinBytes > 0
}

// baseConds 生成会话过滤条件（不含游标），供明细查询与统计共用。
func (f SessionFilter) baseConds() ([]string, []any) {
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
	return conds, args
}

const durBucketExpr = `CASE
	WHEN dur_ms < 10 THEN '<10ms'
	WHEN dur_ms < 100 THEN '10–100ms'
	WHEN dur_ms < 1000 THEN '0.1–1s'
	WHEN dur_ms < 10000 THEN '1–10s'
	WHEN dur_ms < 60000 THEN '10–60s'
	ELSE '≥60s' END`

const sizeBucketExpr = `CASE
	WHEN bytes_total < 1024 THEN '<1KB'
	WHEN bytes_total < 10240 THEN '1–10KB'
	WHEN bytes_total < 102400 THEN '10–100KB'
	WHEN bytes_total < 1048576 THEN '0.1–1MB'
	WHEN bytes_total < 10485760 THEN '1–10MB'
	ELSE '>10MB' END`

// SessionStatsAgg 是实时兜底聚合：覆盖窗口内全部会话（不按应用裁剪）。
func (s *Store) SessionStatsAgg(ctx context.Context, f SessionFilter, topN int) (SessionStats, error) {
	if topN <= 0 || topN > 1000 {
		topN = 300
	}
	conds, args := f.baseConds()
	// 排除采集链路会话（全局开关）：排除后占比按剩余会话重新归一
	if s.exclusionEnabled(ctx) {
		port, ips := exclusionArgs()
		conds = append(conds, "NOT "+ingestExcludedExpr(len(args)+1, len(args)+2))
		args = append(args, port, ips)
	}
	args = append(args, topN)
	n := len(args)
	// 时间序列：与预聚合路径一致，按跨度取固定约 120 个等宽桶
	_, seriesSecs := seriesSource(f.To.Sub(f.From))
	args = append(args, seriesSecs)
	seriesArg := len(args)
	sql := fmt.Sprintf(`
WITH scoped AS (
	SELECT app_id, proto, ts, dur_ms, bytes_total, dport, COALESCE(app_name_zh,'') AS app_name_zh, COALESCE(app_name,'') AS app_name
	FROM flow_events WHERE %s
), picked AS (
	SELECT * FROM scoped
)
SELECT json_build_object(
	'total', (SELECT count(*) FROM picked),
	'bytes', (SELECT COALESCE(sum(bytes_total),0) FROM picked),
	'all_bytes', (SELECT COALESCE(sum(bytes_total),0) FROM scoped),
	'app_total', (SELECT count(DISTINCT app_id) FROM picked),
	'dur_p50', (SELECT COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY dur_ms),0) FROM picked WHERE dur_ms > 0)::bigint,
	'dur_p95', (SELECT COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY dur_ms),0) FROM picked WHERE dur_ms > 0)::bigint,
	'apps', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT app_id,
			(SELECT COALESCE(NULLIF(app_name_zh,''), NULLIF(app_name,''), '应用 '||app_id::text) FROM picked pp WHERE pp.app_id = p.app_id LIMIT 1) AS name,
			count(*) AS count, sum(bytes_total) AS bytes
		FROM picked p GROUP BY app_id ORDER BY bytes DESC LIMIT $%d) t),
	'proto_dur', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT proto, %s AS bucket, count(*) AS count FROM picked GROUP BY 1,2) t),
	'dur_hist', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT %s AS label, count(*) AS count FROM picked GROUP BY 1) t),
	'size_hist', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT %s AS label, count(*) AS count FROM picked GROUP BY 1) t),
	'heat', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT wid.d AS dur, wid.s AS size, count(*) AS count FROM picked p
		CROSS JOIN LATERAL (SELECT
			CASE WHEN dur_ms < 10 THEN 0 WHEN dur_ms < 100 THEN 1 WHEN dur_ms < 1000 THEN 2
				WHEN dur_ms < 10000 THEN 3 WHEN dur_ms < 60000 THEN 4 ELSE 5 END AS d,
			CASE WHEN bytes_total < 1024 THEN 0 WHEN bytes_total < 10240 THEN 1 WHEN bytes_total < 102400 THEN 2
				WHEN bytes_total < 1048576 THEN 3 WHEN bytes_total < 10485760 THEN 4 ELSE 5 END AS s) wid
		GROUP BY 1,2) t),
	'series', (SELECT COALESCE(json_agg(t ORDER BY ts),'[]') FROM (
		SELECT to_char(to_timestamp(floor(extract(epoch FROM ts) / $%d::bigint) * $%d::bigint)
			AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"+00"') AS ts, count(*) AS flows
		FROM picked GROUP BY floor(extract(epoch FROM ts) / $%d::bigint)) t),
	'port_top', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT dport AS port, count(*) AS count, COALESCE(sum(bytes_total),0) AS bytes
		FROM picked WHERE dport > 0 GROUP BY 1 ORDER BY count DESC LIMIT 10) t),
	'port_bytes', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT dport AS port, count(*) AS count, COALESCE(sum(bytes_total),0) AS bytes
		FROM picked WHERE dport > 0 GROUP BY 1 ORDER BY bytes DESC LIMIT 10) t)
)`, strings.Join(conds, " AND "), n, durBucketExpr, durBucketExpr, sizeBucketExpr, seriesArg, seriesArg, seriesArg)

	var raw []byte
	if err := s.pool.QueryRow(ctx, sql, args...).Scan(&raw); err != nil {
		return SessionStats{}, fmt.Errorf("会话统计: %w", err)
	}
	var out SessionStats
	if err := json.Unmarshal(raw, &out); err != nil {
		return SessionStats{}, fmt.Errorf("解析会话统计: %w", err)
	}
	return out, nil
}
