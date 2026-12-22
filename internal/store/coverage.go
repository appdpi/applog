package store

import (
	"context"
	"sort"
)

// SenderCoverage 是发送端关键字段填充率（最近 24 小时 / 当前资产）。
type SenderCoverage struct {
	Sender      string  `json:"sender"`
	DisplayName string  `json:"display_name"`
	Devices     int64   `json:"devices"`
	HostnamePct float64 `json:"hostname_pct"`
	MacPct      float64 `json:"mac_pct"`
	AppNamePct  float64 `json:"app_name_pct"`
	PeakPct     float64 `json:"peak_pct"`
	AppSamples  int64   `json:"app_samples"`
	PeakSamples int64   `json:"peak_samples"`
}

// SenderCoverage 汇总各发送端 hostname/mac/app_name/峰值字段填充率，用于数据源页徽标。
func (s *Store) SenderCoverage(ctx context.Context) ([]SenderCoverage, error) {
	out := []SenderCoverage{}
	rows, err := s.pool.Query(ctx, `
		SELECT sender, coalesce(max(display_name),''),
			count(*),
			avg(CASE WHEN coalesce(hostname,'') <> '' THEN 1 ELSE 0 END),
			avg(CASE WHEN coalesce(mac,'') <> '' THEN 1 ELSE 0 END)
		FROM device_assets FULL OUTER JOIN sender_configs USING (sender)
		GROUP BY sender ORDER BY sender`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	index := map[string]int{}
	for rows.Next() {
		var c SenderCoverage
		var hostname, mac float64
		if err := rows.Scan(&c.Sender, &c.DisplayName, &c.Devices, &hostname, &mac); err != nil {
			return nil, err
		}
		c.HostnamePct, c.MacPct = hostname*100, mac*100
		index[c.Sender] = len(out)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	appRows, err := s.pool.Query(ctx, `
		SELECT sender, count(*), avg(CASE WHEN coalesce(app_name_zh,'') <> '' THEN 1 ELSE 0 END)
		FROM flow_events WHERE ts > now() - interval '24 hours' AND app_id > 0
		GROUP BY sender`)
	if err != nil {
		return nil, err
	}
	for appRows.Next() {
		var sender string
		var n int64
		var pct float64
		if err := appRows.Scan(&sender, &n, &pct); err != nil {
			appRows.Close()
			return nil, err
		}
		idx, ok := index[sender]
		if !ok {
			idx = len(out)
			index[sender] = idx
			out = append(out, SenderCoverage{Sender: sender})
		}
		out[idx].AppNamePct, out[idx].AppSamples = pct*100, n
	}
	appRows.Close()

	peakRows, err := s.pool.Query(ctx, `
		SELECT sender, count(*), avg(CASE WHEN in_bps_max IS NOT NULL THEN 1 ELSE 0 END)
		FROM snapshots_1m WHERE ts > now() - interval '24 hours' AND kind = 'ip'
		GROUP BY sender`)
	if err != nil {
		return nil, err
	}
	for peakRows.Next() {
		var sender string
		var n int64
		var pct float64
		if err := peakRows.Scan(&sender, &n, &pct); err != nil {
			peakRows.Close()
			return nil, err
		}
		idx, ok := index[sender]
		if !ok {
			idx = len(out)
			index[sender] = idx
			out = append(out, SenderCoverage{Sender: sender})
		}
		out[idx].PeakPct, out[idx].PeakSamples = pct*100, n
	}
	peakRows.Close()
	sort.Slice(out, func(i, j int) bool { return out[i].Sender < out[j].Sender })
	return out, nil
}

// AppCoverageRow 是缺少中文名/英文名的应用（按最近出现排序）。
type AppCoverageRow struct {
	AppID    int64  `json:"app_id"`
	Name     string `json:"name"`
	NameZh   string `json:"name_zh"`
	Category string `json:"category"`
	LastSeen string `json:"last_seen"`
}

// AppCoverage 汇总应用维度命名覆盖率与未登记 app_id。
type AppCoverage struct {
	Total        int64            `json:"total"`
	Named        int64            `json:"named"`
	NamedZh      int64            `json:"named_zh"`
	Both         int64            `json:"both"`
	Neither      int64            `json:"neither"`
	UnresolvedID int64            `json:"unresolved_ids"`
	Rows         []AppCoverageRow `json:"rows"`
}

// AppCoverage 统计 apps 表命名覆盖与 flow_events 里未登记到 apps 的 app_id。
func (s *Store) AppCoverage(ctx context.Context) (AppCoverage, error) {
	out := AppCoverage{Rows: []AppCoverageRow{}}
	err := s.pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE coalesce(name,'') <> ''),
		count(*) FILTER (WHERE coalesce(name_zh,'') <> ''),
		count(*) FILTER (WHERE coalesce(name,'') <> '' AND coalesce(name_zh,'') <> ''),
		count(*) FILTER (WHERE coalesce(name,'') = '' AND coalesce(name_zh,'') = '')
		FROM apps`).Scan(&out.Total, &out.Named, &out.NamedZh, &out.Both, &out.Neither)
	if err != nil {
		return out, err
	}
	_ = s.pool.QueryRow(ctx, `SELECT count(DISTINCT f.app_id) FROM flow_events f
		WHERE f.ts > now() - interval '24 hours' AND f.app_id > 0
		AND NOT EXISTS (SELECT 1 FROM apps a WHERE a.app_id = f.app_id)`).Scan(&out.UnresolvedID)

	rows, err := s.pool.Query(ctx, `SELECT app_id, coalesce(name,''), coalesce(name_zh,''), coalesce(category,''),
		last_seen::text FROM apps WHERE coalesce(name_zh,'') = '' ORDER BY last_seen DESC LIMIT 20`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r AppCoverageRow
		if err := rows.Scan(&r.AppID, &r.Name, &r.NameZh, &r.Category, &r.LastSeen); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}
