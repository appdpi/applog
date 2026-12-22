package store

import (
	"context"
	"fmt"
	"time"
)

// DeviceConcurrencyFilter 是设备并发基线的查询窗口。
type DeviceConcurrencyFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

// DeviceConcurrencyRow 是一台设备在窗口内的并发分布。
type DeviceConcurrencyRow struct {
	Dev           string  `json:"dev"`
	Hostname      string  `json:"hostname,omitempty"`
	Mac           string  `json:"mac,omitempty"`
	Bridge        string  `json:"bridge,omitempty"`
	Samples       int64   `json:"samples"`
	ActiveSamples int64   `json:"active_samples"`
	P50           float64 `json:"p50"`
	P95           float64 `json:"p95"`
	Peak          int64   `json:"peak"`
	PeakRatio     float64 `json:"peak_ratio"`
	OnlineMs      int64   `json:"online_ms"`
	LastSeen      string  `json:"last_seen,omitempty"`
}

// DeviceConcurrency 是设备并发基线的总览 + 设备明细。
type DeviceConcurrency struct {
	From          time.Time              `json:"from"`
	To            time.Time              `json:"to"`
	Devices       int64                  `json:"devices"`
	ActiveDevices int64                  `json:"active_devices"`
	TotalSamples  int64                  `json:"total_samples"`
	P50           float64                `json:"p50"`
	P95           float64                `json:"p95"`
	Peak          int64                  `json:"peak"`
	Rows          []DeviceConcurrencyRow `json:"rows"`
}

// DeviceConcurrency 从 ip 快照计算设备并发基线。conns=0 是离线/空闲的
// 真实状态，不计入 p50/p95 的分母；active_samples 单独保留。
func (s *Store) DeviceConcurrency(ctx context.Context, f DeviceConcurrencyFilter) (DeviceConcurrency, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	out := DeviceConcurrency{From: f.From, To: f.To, Rows: []DeviceConcurrencyRow{}}
	args := []any{f.From, f.To}
	where := "kind='ip' AND ts>=$1 AND ts<$2"
	if f.Sender != "" {
		args = append(args, f.Sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	rows, err := s.pool.Query(ctx, `
		WITH s AS (
			SELECT dev, ts, conns, online_ms, mac, bridge
			FROM snapshots_1m WHERE `+where+`
		), d AS (
			SELECT dev,
				count(*) AS samples,
				count(*) FILTER (WHERE conns > 0) AS active_samples,
				COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY conns)
					FILTER (WHERE conns > 0), 0) AS p50,
				COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY conns)
					FILTER (WHERE conns > 0), 0) AS p95,
				COALESCE(max(conns), 0) AS peak,
				COALESCE(max(online_ms), 0) AS online_ms,
				COALESCE(max(mac), '') AS mac,
				COALESCE(max(bridge), '') AS bridge,
				max(ts) AS last_ts
			FROM s GROUP BY dev
		)
		SELECT dev, samples, active_samples, p50, p95, peak, online_ms,
			mac, bridge, last_ts,
			CASE WHEN p50 > 0 THEN peak::float8 / p50 ELSE 0 END AS peak_ratio
		FROM d
		ORDER BY p95 DESC, peak DESC, dev
		LIMIT $`+fmt.Sprint(len(args)+1), append(args, f.Limit)...)
	if err != nil {
		return out, fmt.Errorf("设备并发查询: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r DeviceConcurrencyRow
		var last time.Time
		if err := rows.Scan(&r.Dev, &r.Samples, &r.ActiveSamples, &r.P50, &r.P95,
			&r.Peak, &r.OnlineMs, &r.Mac, &r.Bridge, &last, &r.PeakRatio); err != nil {
			return out, err
		}
		r.LastSeen = last.UTC().Format(time.RFC3339)
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	// 主机名/MAC 以设备资产为准：快照里的 hostname 只有极少数行有值，
	// 资产表由 ip 快照的 hostname/mac 汇总而来，覆盖更完整。
	assets := s.devAssetMap(ctx)
	for i := range out.Rows {
		if a, ok := assets[out.Rows[i].Dev]; ok {
			out.Rows[i].Hostname = a.Hostname
			if out.Rows[i].Mac == "" {
				out.Rows[i].Mac = a.Mac
			}
		}
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(DISTINCT dev),
			count(DISTINCT dev) FILTER (WHERE conns > 0), count(*),
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY conns)
				FILTER (WHERE conns > 0), 0),
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY conns)
				FILTER (WHERE conns > 0), 0),
			COALESCE(max(conns), 0)
		FROM snapshots_1m WHERE `+where, args...).Scan(
		&out.Devices, &out.ActiveDevices, &out.TotalSamples, &out.P50, &out.P95, &out.Peak,
	); err != nil {
		return out, fmt.Errorf("设备并发总览: %w", err)
	}
	return out, nil
}
