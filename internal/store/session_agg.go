package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 会话维度分桶：与前端图表顺序保持一致（0–5）。
const durBucketSQL = `CASE
	WHEN dur_ms < 10 THEN 0 WHEN dur_ms < 100 THEN 1 WHEN dur_ms < 1000 THEN 2
	WHEN dur_ms < 10000 THEN 3 WHEN dur_ms < 60000 THEN 4 ELSE 5 END`

const sizeBucketSQL = `CASE
	WHEN bytes_total < 1024 THEN 0 WHEN bytes_total < 10240 THEN 1 WHEN bytes_total < 102400 THEN 2
	WHEN bytes_total < 1048576 THEN 3 WHEN bytes_total < 10485760 THEN 4 ELSE 5 END`

// SessionAggTable 选择与时间跨度匹配的预聚合粒度。
// 粒度只影响扫描行数，不影响分布口径（桶维已存在表里）。
func sessionAggTable(span time.Duration) (sess, port string) {
	switch {
	case span <= 3*time.Hour:
		return "agg_sess_1m", ""
	case span <= 40*24*time.Hour:
		return "agg_sess_1h", "agg_sess_port_1h"
	default:
		return "agg_sess_1d", "agg_sess_port_1d"
	}
}

// RefreshSessionAgg 增量刷新三档粒度与端口聚合；lookback 内重算，成本与历史无关。
func (s *Store) RefreshSessionAgg(ctx context.Context, now time.Time, lookback time.Duration) error {
	if lookback <= 0 {
		lookback = 2 * time.Hour
	}
	to := now.UTC().Truncate(time.Minute).Add(time.Minute)
	jobs := []struct {
		table    string
		trunc    string
		lookback time.Duration
	}{
		{"agg_sess_1m", "minute", minDur(lookback, 3*time.Hour)},
		{"agg_sess_1h", "hour", minDur(lookback, 48*time.Hour)},
		{"agg_sess_1d", "day", 72 * time.Hour},
	}
	sinkPort, sinkIPs := exclusionArgs()
	for _, job := range jobs {
		from := now.UTC().Add(-job.lookback).Truncate(time.Hour)
		_, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s AS t (bucket, app_id, app_name, proto, dur_bucket, size_bucket, excluded, flows, bytes, updated_at)
SELECT date_trunc('%s', ts) AS bucket,
	COALESCE(app_id, 0),
	COALESCE(max(app_name_zh), ''),
	COALESCE(proto, 0),
	%s, %s,
	%s AS excluded,
	count(*), COALESCE(sum(bytes_total), 0), now()
FROM flow_events
WHERE ts >= $1 AND ts < $2
GROUP BY 1, 2, 4, 5, 6, 7
ON CONFLICT (bucket, app_id, proto, dur_bucket, size_bucket, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes,
	app_name = EXCLUDED.app_name, updated_at = now()`,
			job.table, job.trunc, durBucketSQL, sizeBucketSQL, ingestExcludedExpr(3, 4)), from, to, sinkPort, sinkIPs)
		if err != nil {
			return fmt.Errorf("刷新 %s: %w", job.table, err)
		}
	}
	for _, job := range []struct {
		table string
		trunc string
		span  time.Duration
	}{
		{"agg_sess_port_1h", "hour", 48 * time.Hour},
		{"agg_sess_port_1d", "day", 72 * time.Hour},
	} {
		from := now.UTC().Add(-job.span).Truncate(time.Hour)
		_, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s AS t (bucket, dport, excluded, flows, bytes, updated_at)
SELECT date_trunc('%s', ts) AS bucket, dport,
	%s AS excluded, count(*), COALESCE(sum(bytes_total),0), now()
FROM flow_events WHERE ts >= $1 AND ts < $2 AND dport > 0
GROUP BY 1, 2, 3
ON CONFLICT (bucket, dport, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes, updated_at = now()`,
			job.table, job.trunc, ingestExcludedExpr(3, 4)), from, to, sinkPort, sinkIPs)
		if err != nil {
			return fmt.Errorf("刷新 %s: %w", job.table, err)
		}
	}
	return nil
}

type aggBucketRow struct {
	Label int   `json:"label"`
	Count int64 `json:"count"`
}

func durBucketLabel(index int) string {
	labels := []string{"<10ms", "10–100ms", "0.1–1s", "1–10s", "10–60s", "≥60s"}
	if index < 0 || index >= len(labels) {
		return "未知"
	}
	return labels[index]
}

func sizeBucketLabel(index int) string {
	labels := []string{"<1KB", "1–10KB", "10–100KB", "0.1–1MB", "1–10MB", ">10MB"}
	if index < 0 || index >= len(labels) {
		return "未知"
	}
	return labels[index]
}

// seriesTrunc 选时间序列的归并粒度，保证点数不超过 ~120。
// seriesSource 选速率序列的源表与桶宽：固定约 120 个点（不足 1 分钟按 1 分钟）。
func seriesSource(span time.Duration) (string, int) {
	secs := int(span.Seconds() / 120)
	switch {
	case span <= 24*time.Hour:
		if secs < 60 {
			secs = 60
		}
		return "agg_sess_1m", secs
	case span <= 40*24*time.Hour:
		secs = secs / 3600 * 3600
		if secs < 3600 {
			secs = 3600
		}
		return "agg_sess_1h", secs
	default:
		secs = secs / 86400 * 86400
		if secs < 86400 {
			secs = 86400
		}
		return "agg_sess_1d", secs
	}
}

func seriesTrunc(span time.Duration) string {
	switch {
	case span <= 6*time.Hour:
		return "minute"
	case span <= 10*24*time.Hour:
		return "hour"
	case span <= 60*24*time.Hour:
		return "hour"
	default:
		return "day"
	}
}

func minDur(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// BackfillSessionAgg 全量回填指定区间（一次性维护用）。
func (s *Store) BackfillSessionAgg(ctx context.Context, from, to time.Time) error {
	return s.RefreshSessionAgg(ctx, to, to.Sub(from)+time.Hour)
}

// SessionStatsFromAgg 从预聚合表读取统计；span 决定粒度。
func (s *Store) SessionStatsFromAgg(ctx context.Context, f SessionFilter, topN int, span time.Duration) (SessionStats, error) {
	if topN <= 0 || topN > 1000 {
		topN = 300
	}
	sessTable, portTable := sessionAggTable(span)
	// 预聚合有分钟级滞后：窗口尾部 5 分钟用原始表补齐，保证与明细口径一致。
	cut := f.To.Add(-5 * time.Minute)
	if cut.Before(f.From) {
		cut = f.From
	}
	aggFilter := f
	aggFilter.To = cut
	seriesTable, seriesSecs := seriesSource(span)
	args := []any{aggFilter.From, aggFilter.To, topN, seriesSecs}

	sql := fmt.Sprintf(`
WITH scoped AS (
	SELECT bucket, app_id, app_name, proto, dur_bucket, size_bucket, flows, bytes FROM %s
	WHERE bucket >= $1 AND bucket < $2
	)
SELECT json_build_object(
	'total', (SELECT COALESCE(sum(flows),0) FROM scoped),
	'bytes', (SELECT COALESCE(sum(bytes),0) FROM scoped),
	'all_bytes', (SELECT COALESCE(sum(bytes),0) FROM scoped),
	'app_total', (SELECT count(DISTINCT app_id) FROM scoped),
	'apps', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT app_id, COALESCE(max(NULLIF(app_name,'')), '应用 '||app_id::text) AS name,
			sum(flows) AS count, sum(bytes) AS bytes
		FROM scoped GROUP BY app_id ORDER BY bytes DESC LIMIT $3) t),
	'proto_dur', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT proto, dur_bucket AS bucket, sum(flows) AS count FROM scoped GROUP BY 1,2) t),
	'dur_hist', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT dur_bucket AS label, sum(flows) AS count FROM scoped GROUP BY 1) t),
	'size_hist', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT size_bucket AS label, sum(flows) AS count FROM scoped GROUP BY 1) t),
	'heat', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT dur_bucket AS dur, size_bucket AS size, sum(flows) AS count FROM scoped GROUP BY 1,2) t),
	'series', (SELECT COALESCE(json_agg(t ORDER BY ts),'[]') FROM (
		SELECT to_char(to_timestamp(floor(extract(epoch FROM bucket) / $4::bigint) * $4::bigint)
			AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"+00"') AS ts, sum(flows) AS flows
		FROM %s WHERE bucket >= $1 AND bucket < $2
		GROUP BY floor(extract(epoch FROM bucket) / $4::bigint)) t),
	'app_dur', (SELECT COALESCE(json_agg(t),'[]') FROM (
		SELECT p.app_id, COALESCE(max(NULLIF(p.app_name,'')), '应用 '||p.app_id::text) AS name,
			p.dur_bucket, sum(p.flows) AS flows
		FROM scoped p
		WHERE p.app_id IN (SELECT app_id FROM (
			SELECT app_id, sum(bytes) b FROM scoped GROUP BY 1 ORDER BY b DESC LIMIT 8) top8)
		GROUP BY 1,3) t)
)`, sessTable, seriesTable)

	var raw []byte
	if s.exclusionEnabled(ctx) {
		sql = strings.ReplaceAll(sql, "WHERE bucket >= $1 AND bucket < $2", "WHERE bucket >= $1 AND bucket < $2 AND excluded = false")
	}
	if err := s.pool.QueryRow(ctx, sql, args...).Scan(&raw); err != nil {
		return SessionStats{}, fmt.Errorf("会话预聚合统计: %w", err)
	}
	var agg struct {
		Total    int64            `json:"total"`
		Bytes    int64            `json:"bytes"`
		AllBytes int64            `json:"all_bytes"`
		AppTotal int              `json:"app_total"`
		Apps     []SessionStatApp `json:"apps"`
		ProtoDur []struct {
			Proto  int   `json:"proto"`
			Bucket int   `json:"bucket"`
			Count  int64 `json:"count"`
		} `json:"proto_dur"`
		DurHist  []aggBucketRow      `json:"dur_hist"`
		SizeHist []aggBucketRow      `json:"size_hist"`
		Heat     []SessionStatHeat   `json:"heat"`
		Series   []SessionTimePoint  `json:"series"`
		AppDur   []SessionStatAppDur `json:"app_dur"`
	}
	if err := json.Unmarshal(raw, &agg); err != nil {
		return SessionStats{}, fmt.Errorf("解析会话预聚合: %w", err)
	}
	out := SessionStats{
		Total: agg.Total, Bytes: agg.Bytes, AllBytes: agg.AllBytes,
		AppTotal: agg.AppTotal, Apps: agg.Apps, Heat: agg.Heat,
		Series: agg.Series, AppDur: agg.AppDur,
	}
	for _, item := range agg.ProtoDur {
		out.ProtoDur = append(out.ProtoDur, SessionStatProto{Proto: item.Proto, Bucket: durBucketLabel(item.Bucket), Count: item.Count})
	}
	for _, item := range agg.DurHist {
		out.DurHist = append(out.DurHist, SessionStatBucket{Label: durBucketLabel(item.Label), Count: item.Count})
	}
	for _, item := range agg.SizeHist {
		out.SizeHist = append(out.SizeHist, SessionStatBucket{Label: sizeBucketLabel(item.Label), Count: item.Count})
	}

	// 端口：按会话数与按流量各取前 10；≤3h 走实时、更长区间走端口预聚合。
	if top, err := s.sessionPortTop(ctx, f, portTable, false); err == nil {
		out.PortTop = top
	}
	if bytes30, err := s.sessionPortTop(ctx, f, portTable, true); err == nil {
		out.PortBytes = bytes30
	}

	// 尾部实时补齐
	if f.To.After(cut) {
		tailFilter := f
		tailFilter.From = cut
		if tail, err := s.SessionStatsAgg(ctx, tailFilter, topN); err == nil {
			out = mergeSessionStats(out, tail)
		}
	}
	return out, nil
}

// mergeSessionStats 把 tail（实时）结果并入 base（预聚合）结果。
func mergeSessionStats(base, tail SessionStats) SessionStats {
	base.Total += tail.Total
	base.Bytes += tail.Bytes
	base.AllBytes += tail.AllBytes
	if tail.DurP50 > 0 {
		base.DurP50 = tail.DurP50
	}
	if tail.DurP95 > 0 {
		base.DurP95 = tail.DurP95
	}

	// 应用合并
	appIndex := map[int64]int{}
	for i, app := range base.Apps {
		appIndex[app.AppID] = i
	}
	for _, app := range tail.Apps {
		if idx, ok := appIndex[app.AppID]; ok {
			base.Apps[idx].Count += app.Count
			base.Apps[idx].Bytes += app.Bytes
			continue
		}
		base.Apps = append(base.Apps, app)
	}
	sort.Slice(base.Apps, func(i, j int) bool { return base.Apps[i].Bytes > base.Apps[j].Bytes })
	base.AppTotal = len(base.Apps)

	// 协议 × 时长
	protoIndex := map[string]int{}
	for i, item := range base.ProtoDur {
		protoIndex[fmt.Sprintf("%d|%s", item.Proto, item.Bucket)] = i
	}
	for _, item := range tail.ProtoDur {
		key := fmt.Sprintf("%d|%s", item.Proto, item.Bucket)
		if idx, ok := protoIndex[key]; ok {
			base.ProtoDur[idx].Count += item.Count
			continue
		}
		base.ProtoDur = append(base.ProtoDur, item)
	}

	mergeBucket := func(dst []SessionStatBucket, src []SessionStatBucket) []SessionStatBucket {
		index := map[string]int{}
		for i, item := range dst {
			index[item.Label] = i
		}
		for _, item := range src {
			if idx, ok := index[item.Label]; ok {
				dst[idx].Count += item.Count
				continue
			}
			dst = append(dst, item)
		}
		return dst
	}
	base.DurHist = mergeBucket(base.DurHist, tail.DurHist)
	base.SizeHist = mergeBucket(base.SizeHist, tail.SizeHist)

	heatIndex := map[[2]int]int{}
	for i, item := range base.Heat {
		heatIndex[[2]int{item.Dur, item.Size}] = i
	}
	for _, item := range tail.Heat {
		key := [2]int{item.Dur, item.Size}
		if idx, ok := heatIndex[key]; ok {
			base.Heat[idx].Count += item.Count
			continue
		}
		base.Heat = append(base.Heat, item)
	}

	// 时间序列合并：尾部实时点是更细的桶，先按 base 的桶宽对齐再累加，
	// 否则尾部会多出几个窄点，图上表现为末尾突然掉下来。
	base.Series = mergeSeriesPoints(base.Series, tail.Series)

	// 应用 × 时长
	appDurIndex := map[[2]int64]int{}
	for i, item := range base.AppDur {
		appDurIndex[[2]int64{item.AppID, int64(item.DurBucket)}] = i
	}
	for _, item := range tail.AppDur {
		key := [2]int64{item.AppID, int64(item.DurBucket)}
		if idx, ok := appDurIndex[key]; ok {
			base.AppDur[idx].Flows += item.Flows
			continue
		}
		base.AppDur = append(base.AppDur, item)
	}

	// 端口
	portIndex := map[int]int{}
	for i, item := range base.PortTop {
		portIndex[item.Port] = i
	}
	for _, item := range tail.PortTop {
		if idx, ok := portIndex[item.Port]; ok {
			base.PortTop[idx].Count += item.Count
			continue
		}
		base.PortTop = append(base.PortTop, item)
	}
	sort.Slice(base.PortTop, func(i, j int) bool { return base.PortTop[i].Count > base.PortTop[j].Count })
	if len(base.PortTop) > 10 {
		base.PortTop = base.PortTop[:10]
	}
	return base
}

// RebuildSessionAgg 在指定区间内重算三档聚合与端口聚合：
// 先删后插，保证「切换排除开关」后受影响的窗口立即与原始数据一致。
// 插入使用 upsert，避免与增量刷新并发时出现同键冲突。
func (s *Store) RebuildSessionAgg(ctx context.Context, from, to time.Time) error {
	sinkPort, sinkIPs := exclusionArgs()
	for _, job := range []struct {
		table string
		trunc string
	}{
		{"agg_sess_1m", "minute"},
		{"agg_sess_1h", "hour"},
		{"agg_sess_1d", "day"},
	} {
		start := from.UTC().Truncate(time.Hour)
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE bucket >= $1 AND bucket < $2`, job.table), start, to); err != nil {
			return fmt.Errorf("清理 %s: %w", job.table, err)
		}
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s (bucket, app_id, app_name, proto, dur_bucket, size_bucket, excluded, flows, bytes, updated_at)
SELECT date_trunc('%s', ts) AS bucket,
	COALESCE(app_id, 0),
	COALESCE(max(app_name_zh), ''),
	COALESCE(proto, 0),
	%s, %s,
	%s AS excluded,
	count(*), COALESCE(sum(bytes_total), 0), now()
FROM flow_events
WHERE ts >= $1 AND ts < $2
GROUP BY 1, 2, 4, 5, 6, 7
ON CONFLICT (bucket, app_id, proto, dur_bucket, size_bucket, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes,
	app_name = EXCLUDED.app_name, updated_at = now()`,
			job.table, job.trunc, durBucketSQL, sizeBucketSQL, ingestExcludedExpr(3, 4)), start, to, sinkPort, sinkIPs); err != nil {
			return fmt.Errorf("重建 %s: %w", job.table, err)
		}
	}
	for _, job := range []struct {
		table string
		trunc string
	}{
		{"agg_sess_port_1h", "hour"},
		{"agg_sess_port_1d", "day"},
	} {
		start := from.UTC().Truncate(time.Hour)
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE bucket >= $1 AND bucket < $2`, job.table), start, to); err != nil {
			return fmt.Errorf("清理 %s: %w", job.table, err)
		}
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s (bucket, dport, excluded, flows, updated_at)
SELECT date_trunc('%s', ts) AS bucket, dport,
	%s AS excluded, count(*), now()
FROM flow_events WHERE ts >= $1 AND ts < $2 AND dport > 0
GROUP BY 1, 2, 3
ON CONFLICT (bucket, dport, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes, updated_at = now()`,
			job.table, job.trunc, ingestExcludedExpr(3, 4)), start, to, sinkPort, sinkIPs); err != nil {
			return fmt.Errorf("重建 %s: %w", job.table, err)
		}
	}
	return nil
}

// sessionPortTop 按会话数或字节数取端口前 10。
// portTable 为空表示走实时表（短窗口），否则读对应粒度的端口预聚合。
func (s *Store) sessionPortTop(ctx context.Context, f SessionFilter, portTable string, byBytes bool) ([]SessionStatPort, error) {
	order := "count DESC"
	if byBytes {
		order = "bytes DESC"
	}
	var sql string
	var args []any
	if portTable == "" {
		conds, condArgs := f.baseConds()
		if s.exclusionEnabled(ctx) {
			port, ips := exclusionArgs()
			condArgs = append(condArgs, port, ips)
			conds = append(conds, "NOT "+ingestExcludedExpr(len(condArgs)-1, len(condArgs)))
		}
		sql = fmt.Sprintf(`SELECT COALESCE(json_agg(t),'[]') FROM (
			SELECT dport AS port, count(*) AS count, COALESCE(sum(bytes_total),0) AS bytes
			FROM flow_events WHERE %s AND dport > 0
			GROUP BY 1 ORDER BY %s LIMIT 10) t`, strings.Join(conds, " AND "), order)
		args = condArgs
	} else {
		excl := ""
		if s.exclusionEnabled(ctx) {
			excl = " AND excluded = false"
		}
		sql = fmt.Sprintf(`SELECT COALESCE(json_agg(t),'[]') FROM (
			SELECT dport AS port, sum(flows) AS count, sum(bytes) AS bytes FROM %s
			WHERE bucket >= $1 AND bucket < $2%s GROUP BY 1 ORDER BY %s LIMIT 10) t`, portTable, excl, order)
		args = []any{f.From, f.To}
	}
	var raw []byte
	if err := s.pool.QueryRow(ctx, sql, args...).Scan(&raw); err != nil {
		return nil, err
	}
	var out []SessionStatPort
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// mergeSeriesPoints 把 tail 序列按 base 的桶宽对齐后并入（尾部补齐用）。
func mergeSeriesPoints(base, tail []SessionTimePoint) []SessionTimePoint {
	// 序列时间格式为 to_char(...,'+00")，偏移不带冒号
	layout := "2006-01-02T15:04:05-07"
	if len(base) < 2 || len(tail) == 0 {
		for _, item := range tail {
			base = append(base, item)
		}
		sort.Slice(base, func(i, j int) bool { return base[i].TS < base[j].TS })
		return base
	}
	first, err1 := time.Parse(layout, base[0].TS)
	second, err2 := time.Parse(layout, base[1].TS)
	width := time.Duration(0)
	if err1 == nil && err2 == nil {
		width = second.Sub(first)
	}
	index := map[string]int{}
	for i, item := range base {
		index[item.TS] = i
	}
	for _, item := range tail {
		ts, err := time.Parse(layout, item.TS)
		if err != nil || width <= 0 {
			base = append(base, item)
			continue
		}
		key := ts.Truncate(width).UTC().Format(layout)
		if idx, ok := index[key]; ok {
			base[idx].Flows += item.Flows
			continue
		}
		index[key] = len(base)
		base = append(base, SessionTimePoint{TS: key, Flows: item.Flows})
	}
	sort.Slice(base, func(i, j int) bool { return base[i].TS < base[j].TS })
	return base
}

// RebuildSessionAggRange 在任意区间内重建会话聚合（删除旧桶后按 flow_events 重算）。
// 与 RefreshSessionAgg 不同，这里不限制回看窗口，供范围删除后的修复使用。
func (s *Store) RebuildSessionAggRange(ctx context.Context, from, to time.Time) error {
	if from.IsZero() {
		from = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if !to.After(from) {
		return nil
	}
	sinkPort, sinkIPs := exclusionArgs()
	for _, job := range []struct{ table, trunc string }{
		{"agg_sess_1m", "minute"},
		{"agg_sess_1h", "hour"},
		{"agg_sess_1d", "day"},
	} {
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(
			`DELETE FROM %s WHERE bucket >= date_trunc('%s', $1::timestamptz) AND bucket < $2`,
			job.table, job.trunc), from, to); err != nil {
			return fmt.Errorf("清理 %s: %w", job.table, err)
		}
		_, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s AS t (bucket, app_id, app_name, proto, dur_bucket, size_bucket, excluded, flows, bytes, updated_at)
SELECT date_trunc('%s', ts) AS bucket,
	COALESCE(app_id, 0),
	COALESCE(max(app_name_zh), ''),
	COALESCE(proto, 0),
	%s, %s,
	%s AS excluded,
	count(*), COALESCE(sum(bytes_total), 0), now()
FROM flow_events
WHERE ts >= $1 AND ts < $2
GROUP BY 1, 2, 4, 5, 6, 7
ON CONFLICT (bucket, app_id, proto, dur_bucket, size_bucket, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes,
	app_name = EXCLUDED.app_name, updated_at = now()`,
			job.table, job.trunc, durBucketSQL, sizeBucketSQL, ingestExcludedExpr(3, 4)),
			from, to, sinkPort, sinkIPs)
		if err != nil {
			return fmt.Errorf("重建 %s: %w", job.table, err)
		}
	}
	for _, job := range []struct{ table, trunc string }{
		{"agg_sess_port_1h", "hour"},
		{"agg_sess_port_1d", "day"},
	} {
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(
			`DELETE FROM %s WHERE bucket >= date_trunc('%s', $1::timestamptz) AND bucket < $2`,
			job.table, job.trunc), from, to); err != nil {
			return fmt.Errorf("清理 %s: %w", job.table, err)
		}
		_, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO %s AS t (bucket, dport, excluded, flows, bytes, updated_at)
SELECT date_trunc('%s', ts) AS bucket, dport,
	%s AS excluded, count(*), COALESCE(sum(bytes_total),0), now()
FROM flow_events WHERE ts >= $1 AND ts < $2 AND dport > 0
GROUP BY 1, 2, 3
ON CONFLICT (bucket, dport, excluded) DO UPDATE SET
	flows = EXCLUDED.flows, bytes = EXCLUDED.bytes, updated_at = now()`,
			job.table, job.trunc, ingestExcludedExpr(3, 4)),
			from, to, sinkPort, sinkIPs)
		if err != nil {
			return fmt.Errorf("重建 %s: %w", job.table, err)
		}
	}
	return nil
}
