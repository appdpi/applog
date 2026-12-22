package store

import (
	"context"
	"fmt"
	"time"
)

type TrafficPolicyRow struct {
	PolicyID int64     `json:"policy_id"`
	Kind     string    `json:"kind"`
	Action   string    `json:"action,omitempty"`
	Mode     string    `json:"mode"`
	RuleDesc string    `json:"rule_desc,omitempty"`
	App      string    `json:"app,omitempty"`
	Hits     int64     `json:"hits"`
	Devices  int64     `json:"devices"`
	Dsts     int64     `json:"dsts"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
}

type TrafficDeviceRow struct {
	Dev      string    `json:"dev"`
	Hits     int64     `json:"hits"`
	Bytes    int64     `json:"bytes"`
	Policies int64     `json:"policies"`
	Dsts     int64     `json:"dsts"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
}

type TrafficActionRow struct {
	Action  string `json:"action"`
	Kind    string `json:"kind,omitempty"`
	Hits    int64  `json:"hits"`
	Devices int64  `json:"devices"`
}

type TrafficAppRow struct {
	AppID    int64  `json:"app_id,omitempty"`
	App      string `json:"app"`
	Category string `json:"category,omitempty"`
	Hits     int64  `json:"hits"`
	Bytes    int64  `json:"bytes"`
}

type TrafficRegionRow struct {
	Country  string `json:"country,omitempty"`
	Province string `json:"province,omitempty"`
	City     string `json:"city,omitempty"`
	District string `json:"district,omitempty"`
	Hits     int64  `json:"hits"`
}

type TrafficPhaseRow struct {
	Phase string `json:"phase"`
	Hits  int64  `json:"hits"`
}

type TrafficIntel struct {
	From         time.Time          `json:"from"`
	To           time.Time          `json:"to"`
	Total        int64              `json:"total"`
	TotalBytes   int64              `json:"total_bytes"`
	Devices      int64              `json:"devices"`
	Policies     int64              `json:"policies"`
	DryRun       int64              `json:"dryrun"`
	Enforce      int64              `json:"enforce"`
	Allow        int64              `json:"allow"`
	Deny         int64              `json:"deny"`
	Shape        int64              `json:"shape"`
	Hit          int64              `json:"hit"`
	End          int64              `json:"end"`
	PoliciesRows []TrafficPolicyRow `json:"policy_rows"`
	DeviceRows   []TrafficDeviceRow `json:"device_rows"`
	ActionRows   []TrafficActionRow `json:"action_rows"`
	AppRows      []TrafficAppRow    `json:"app_rows"`
	RegionRows   []TrafficRegionRow `json:"region_rows"`
	PhaseRows    []TrafficPhaseRow  `json:"phase_rows"`
}

type TrafficIntelFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

func (s *Store) TrafficIntel(ctx context.Context, f TrafficIntelFilter) (TrafficIntel, error) {
	out := TrafficIntel{
		From: f.From, To: f.To,
		PoliciesRows: []TrafficPolicyRow{}, DeviceRows: []TrafficDeviceRow{},
		ActionRows: []TrafficActionRow{}, AppRows: []TrafficAppRow{},
		RegionRows: []TrafficRegionRow{}, PhaseRows: []TrafficPhaseRow{},
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	args := []any{f.From, f.To}
	where := "ts>=$1 AND ts<$2"
	if f.Sender != "" {
		args = append(args, f.Sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	actionExpr := `COALESCE(NULLIF(action,''), CASE kind WHEN 'permit' THEN 'allow' WHEN 'ratelimit' THEN 'shape' ELSE 'deny' END)`
	if err := s.pool.QueryRow(ctx, `SELECT count(*), count(DISTINCT dev),
			count(DISTINCT COALESCE(policy_id,0)), count(*) FILTER (WHERE mode='dryrun'),
			count(*) FILTER (WHERE mode='enforce'),
			count(*) FILTER (WHERE `+actionExpr+`='allow'),
			count(*) FILTER (WHERE `+actionExpr+`='deny'),
			count(*) FILTER (WHERE `+actionExpr+`='shape'),
			count(*) FILTER (WHERE phase='hit'), count(*) FILTER (WHERE phase='end'),
			COALESCE(sum(COALESCE(bytes_c2s,0)+COALESCE(bytes_s2c,0)),0)
		FROM traffic_events WHERE `+where, args...).
		Scan(&out.Total, &out.Devices, &out.Policies, &out.DryRun, &out.Enforce,
			&out.Allow, &out.Deny, &out.Shape, &out.Hit, &out.End, &out.TotalBytes); err != nil {
		return out, err
	}

	pArgs := append(append([]any{}, args...), f.Limit)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(policy_id,0), COALESCE(kind,''),
			COALESCE(NULLIF(action,''), CASE kind WHEN 'permit' THEN 'allow' WHEN 'ratelimit' THEN 'shape' ELSE 'deny' END),
			COALESCE(mode,''), COALESCE(max(rule_desc), max(description), ''), COALESCE(max(app_name_zh), max(app_name), ''),
			count(*), count(DISTINCT dev), count(DISTINCT dst), min(ts), max(ts)
		FROM traffic_events WHERE %s
		GROUP BY 1,2,3,4 ORDER BY count(*) DESC LIMIT $%d`, where, len(pArgs)), pArgs...)
	if err != nil {
		return out, fmt.Errorf("策略命中聚合: %w", err)
	}
	for rows.Next() {
		var r TrafficPolicyRow
		if err := rows.Scan(&r.PolicyID, &r.Kind, &r.Action, &r.Mode, &r.RuleDesc, &r.App,
			&r.Hits, &r.Devices, &r.Dsts, &r.First, &r.Last); err != nil {
			rows.Close()
			return out, err
		}
		out.PoliciesRows = append(out.PoliciesRows, r)
	}
	rows.Close()

	dArgs := append(append([]any{}, args...), f.Limit)
	drows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT dev, count(*),
			COALESCE(sum(COALESCE(bytes_c2s,0)+COALESCE(bytes_s2c,0)),0),
			count(DISTINCT COALESCE(policy_id,0)), count(DISTINCT dst), min(ts), max(ts)
		FROM traffic_events WHERE %s GROUP BY dev ORDER BY count(*) DESC LIMIT $%d`, where, len(dArgs)), dArgs...)
	if err != nil {
		return out, fmt.Errorf("设备命中聚合: %w", err)
	}
	defer drows.Close()
	for drows.Next() {
		var r TrafficDeviceRow
		if err := drows.Scan(&r.Dev, &r.Hits, &r.Bytes, &r.Policies, &r.Dsts, &r.First, &r.Last); err != nil {
			return out, err
		}
		out.DeviceRows = append(out.DeviceRows, r)
	}
	if err := drows.Err(); err != nil {
		return out, err
	}

	// 动作/类型、应用、地区、阶段分布：可视化与分析用。
	aArgs := append(append([]any{}, args...), f.Limit)
	arows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT `+actionExpr+`, COALESCE(kind,''), count(*), count(DISTINCT dev)
		FROM traffic_events WHERE %s GROUP BY 1,2 ORDER BY count(*) DESC LIMIT $%d`, where, len(aArgs)), aArgs...)
	if err != nil {
		return out, fmt.Errorf("动作聚合: %w", err)
	}
	for arows.Next() {
		var r TrafficActionRow
		if err := arows.Scan(&r.Action, &r.Kind, &r.Hits, &r.Devices); err != nil {
			arows.Close()
			return out, err
		}
		out.ActionRows = append(out.ActionRows, r)
	}
	arows.Close()

	appArgs := append(append([]any{}, args...), f.Limit)
	appRows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(app_id,0),
			COALESCE(NULLIF(app_name_zh,''), NULLIF(app_name,''), '未知'),
			COALESCE(app_category,''), count(*), COALESCE(sum(COALESCE(bytes_c2s,0)+COALESCE(bytes_s2c,0)),0)
		FROM traffic_events WHERE %s GROUP BY 1,2,3 ORDER BY 4 DESC LIMIT $%d`, where, len(appArgs)), appArgs...)
	if err != nil {
		return out, fmt.Errorf("应用聚合: %w", err)
	}
	for appRows.Next() {
		var r TrafficAppRow
		if err := appRows.Scan(&r.AppID, &r.App, &r.Category, &r.Hits, &r.Bytes); err != nil {
			appRows.Close()
			return out, err
		}
		out.AppRows = append(out.AppRows, r)
	}
	appRows.Close()

	regionArgs := append(append([]any{}, args...), f.Limit)
	regionRows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(country,''), COALESCE(province,''),
			COALESCE(city,''), COALESCE(district,''), count(*)
		FROM traffic_events WHERE %s GROUP BY 1,2,3,4 ORDER BY count(*) DESC LIMIT $%d`, where, len(regionArgs)), regionArgs...)
	if err != nil {
		return out, fmt.Errorf("地区聚合: %w", err)
	}
	for regionRows.Next() {
		var r TrafficRegionRow
		if err := regionRows.Scan(&r.Country, &r.Province, &r.City, &r.District, &r.Hits); err != nil {
			regionRows.Close()
			return out, err
		}
		out.RegionRows = append(out.RegionRows, r)
	}
	regionRows.Close()

	phaseArgs := append(append([]any{}, args...), f.Limit)
	phaseRows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(phase,''), count(*)
		FROM traffic_events WHERE %s GROUP BY 1 ORDER BY count(*) DESC LIMIT $%d`, where, len(phaseArgs)), phaseArgs...)
	if err != nil {
		return out, fmt.Errorf("阶段聚合: %w", err)
	}
	for phaseRows.Next() {
		var r TrafficPhaseRow
		if err := phaseRows.Scan(&r.Phase, &r.Hits); err != nil {
			phaseRows.Close()
			return out, err
		}
		out.PhaseRows = append(out.PhaseRows, r)
	}
	phaseRows.Close()

	return out, nil
}
