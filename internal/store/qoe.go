package store

import (
	"context"
	"fmt"
	"time"
)

// RefreshQoE 把最近 lookback 内的 flow_events 重新聚合成分钟粒度写入 agg_qoe_1m。
//
// 为什么需要独立聚合：agg_1m 是逐条累加（bytes = bytes + delta），而百分位
// 无法用加法增量维护；这里按分钟窗口整段重算，单次窗口成本恒定，与历史
// 数据量解耦。实测两天回填 20,346 行 / 486ms，分钟级增量在毫秒量级。
func (s *Store) RefreshQoE(ctx context.Context, now time.Time, lookback time.Duration) error {
	if lookback <= 0 {
		lookback = 15 * time.Minute
	}
	from := now.UTC().Add(-lookback).Truncate(time.Minute)
	to := now.UTC().Truncate(time.Minute).Add(time.Minute)
	sinkPort, sinkIPs := exclusionArgs()
	_, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO agg_qoe_1m AS q
	(bucket, sender, app_id, excluded, flows, bytes_total, rtt_p50, rtt_p95,
	 retrans_c2s, retrans_s2c, retrans_flows, rtt_missing, updated_at)
SELECT date_trunc('minute', ts) AS bucket,
	COALESCE(sender,''), COALESCE(app_id,0),
	%s AS excluded,
	count(*), COALESCE(sum(bytes_total),0),
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
	COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
	COALESCE(sum(retrans_c2s),0), COALESCE(sum(retrans_s2c),0),
	count(*) FILTER (WHERE retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL),
	count(*) FILTER (WHERE rtt_us IS NULL OR rtt_us = 0),
	now()
FROM flow_events
WHERE ts >= $1 AND ts < $2 AND proto = 6
GROUP BY 1, 2, 3, 4
ON CONFLICT (bucket, sender, app_id, excluded) DO UPDATE SET
	flows         = EXCLUDED.flows,
	bytes_total   = EXCLUDED.bytes_total,
	rtt_p50       = EXCLUDED.rtt_p50,
	rtt_p95       = EXCLUDED.rtt_p95,
	retrans_c2s   = EXCLUDED.retrans_c2s,
	retrans_s2c   = EXCLUDED.retrans_s2c,
	retrans_flows = EXCLUDED.retrans_flows,
	rtt_missing   = EXCLUDED.rtt_missing,
	updated_at    = now()`, ingestExcludedExpr(3, 4)), from, to, sinkPort, sinkIPs)
	if err != nil {
		return fmt.Errorf("刷新 QoE 预聚合: %w", err)
	}
	return nil
}

// ExperienceFromQoE 用分钟预聚合数据回答体验维度聚合，供异常中心使用。
// p95 为按 flows 加权的近似值（分钟粒度的 p95 再加权），精度损失在 1–2% 内。
func (s *Store) ExperienceFromQoE(ctx context.Context, f ExperienceFilter) (Experience, error) {
	out := Experience{From: f.From, To: f.To, Dim: f.Dim, Rows: []ExperienceRow{}}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	qoeExcl := ""
	if s.exclusionEnabled(ctx) {
		qoeExcl = " AND excluded = false"
	}
	titles := s.appTitleMap(ctx)
	rows, err := s.pool.Query(ctx, `
SELECT app_id,
	sum(flows), sum(bytes_total),
	(COALESCE(sum(rtt_p50*flows),0) / NULLIF(sum(flows),0))::bigint,
	(COALESCE(sum(rtt_p95*flows),0) / NULLIF(sum(flows),0))::bigint,
	sum(retrans_c2s), sum(retrans_s2c), sum(retrans_flows), sum(rtt_missing)
FROM agg_qoe_1m
WHERE bucket >= $1 AND bucket < $2`+qoeExcl+`
  AND ($3 = '' OR sender = $3)
GROUP BY 1
ORDER BY sum(bytes_total) DESC
LIMIT $4`, f.From, f.To, f.Sender, limit)
	if err != nil {
		return out, fmt.Errorf("体验预聚合查询: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var appID int64
		var r ExperienceRow
		var p50, p95 int64
		if err := rows.Scan(&appID, &r.Flows, &r.Bytes, &p50, &p95,
			&r.RetransC2S, &r.RetransS2C, &r.RetransFlows, &r.RTTMissing); err != nil {
			return out, err
		}
		r.Key = fmt.Sprintf("app:%d", appID)
		if appID == 0 {
			r.Label = "未知应用"
		} else if r.Label = titles[appID]; r.Label == "" {
			r.Label = r.Key
		}
		r.RTTP50, r.RTTP95 = p50, p95
		if r.RetransFlows > 0 {
			r.RetransRate = float64(r.RetransC2S+r.RetransS2C) / float64(r.RetransFlows)
		}
		out.Flows += r.Flows
		out.Bytes += r.Bytes
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}

// RebuildQoE 在指定区间内重算 QoE 预聚合（先删后插），用于切换排除开关后立即对齐口径。
// 插入使用 upsert，避免与维护任务的增量刷新并发时出现同键冲突。
func (s *Store) RebuildQoE(ctx context.Context, from, to time.Time) error {
	sinkPort, sinkIPs := exclusionArgs()
	start := from.UTC().Truncate(time.Minute)
	if _, err := s.pool.Exec(ctx, `DELETE FROM agg_qoe_1m WHERE bucket >= $1 AND bucket < $2`, start, to); err != nil {
		return fmt.Errorf("清理 QoE 预聚合: %w", err)
	}
	if _, err := s.pool.Exec(ctx, fmt.Sprintf(`
INSERT INTO agg_qoe_1m
	(bucket, sender, app_id, excluded, flows, bytes_total, rtt_p50, rtt_p95,
	 retrans_c2s, retrans_s2c, retrans_flows, rtt_missing, updated_at)
SELECT date_trunc('minute', ts) AS bucket,
	COALESCE(sender,''), COALESCE(app_id,0),
	%s AS excluded,
	count(*), COALESCE(sum(bytes_total),0),
	COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
	COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
	COALESCE(sum(retrans_c2s),0), COALESCE(sum(retrans_s2c),0),
	count(*) FILTER (WHERE retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL),
	count(*) FILTER (WHERE rtt_us IS NULL OR rtt_us = 0),
	now()
FROM flow_events
WHERE ts >= $1 AND ts < $2 AND proto = 6
GROUP BY 1, 2, 3, 4
ON CONFLICT (bucket, sender, app_id, excluded) DO UPDATE SET
	flows         = EXCLUDED.flows,
	bytes_total   = EXCLUDED.bytes_total,
	rtt_p50       = EXCLUDED.rtt_p50,
	rtt_p95       = EXCLUDED.rtt_p95,
	retrans_c2s   = EXCLUDED.retrans_c2s,
	retrans_s2c   = EXCLUDED.retrans_s2c,
	retrans_flows = EXCLUDED.retrans_flows,
	rtt_missing   = EXCLUDED.rtt_missing,
	updated_at    = now()`, ingestExcludedExpr(3, 4)), start, to, sinkPort, sinkIPs); err != nil {
		return fmt.Errorf("重建 QoE 预聚合: %w", err)
	}
	return nil
}
