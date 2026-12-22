package store

import (
	"context"
	"fmt"
	"time"
)

// IdentificationFilter 是识别覆盖率窗口。
type IdentificationFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

// IdentificationSourceRow 是识别来源（app_source/domain_source）的构成。
type IdentificationSourceRow struct {
	Source string  `json:"source"`
	Flows  int64   `json:"flows"`
	Bytes  int64   `json:"bytes_total"`
	Share  float64 `json:"share"`
}

// IdentificationUnknownRow 是未知流量的去向。
type IdentificationUnknownRow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Flows int64  `json:"flows"`
	Bytes int64  `json:"bytes_total"`
}

// IdentificationDeviceRow 是每设备识别覆盖。
type IdentificationDeviceRow struct {
	Dev           string  `json:"dev"`
	Flows         int64   `json:"flows"`
	Bytes         int64   `json:"bytes_total"`
	AppCovered    int64   `json:"app_covered"`
	DomainCovered int64   `json:"domain_covered"`
	DoubleUnknown int64   `json:"double_unknown"`
	AppRate       float64 `json:"app_rate"`
	DomainRate    float64 `json:"domain_rate"`
}

// IdentificationCoverage 是应用/域名识别覆盖与来源构成。
type IdentificationCoverage struct {
	From              time.Time                  `json:"from"`
	To                time.Time                  `json:"to"`
	Flows             int64                      `json:"flows"`
	Bytes             int64                      `json:"bytes_total"`
	AppCovered        int64                      `json:"app_covered"`
	DomainCovered     int64                      `json:"domain_covered"`
	DoubleUnknown     int64                      `json:"double_unknown"`
	Legacy            int64                      `json:"legacy"`
	ModernFlows       int64                      `json:"modern_flows"`
	AppRate           float64                    `json:"app_rate"`
	DomainRate        float64                    `json:"domain_rate"`
	DoubleUnknownRate float64                    `json:"double_unknown_rate"`
	AppSources        []IdentificationSourceRow  `json:"app_sources"`
	DomainSources     []IdentificationSourceRow  `json:"domain_sources"`
	UnknownTop        []IdentificationUnknownRow `json:"unknown_top"`
	Devices           []IdentificationDeviceRow  `json:"devices"`
}

// Identification 只读 flow_events；app/domain 快照有 app_top_n 截断，不能替代。
func (s *Store) Identification(ctx context.Context, f IdentificationFilter) (IdentificationCoverage, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	out := IdentificationCoverage{From: f.From, To: f.To,
		AppSources: []IdentificationSourceRow{}, DomainSources: []IdentificationSourceRow{},
		UnknownTop: []IdentificationUnknownRow{}, Devices: []IdentificationDeviceRow{}}
	args := []any{f.From, f.To}
	where := "ts>=$1 AND ts<$2"
	if s.exclusionEnabled(ctx) {
		port, ips := exclusionArgs()
		args = append(args, port, ips)
		where += " AND NOT " + ingestExcludedExpr(len(args)-1, len(args))
	}
	if f.Sender != "" {
		args = append(args, f.Sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}

	err := s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(bytes_total),0),
			count(*) FILTER (WHERE app_source IS NOT NULL AND app_source NOT IN ('','none')),
			count(*) FILTER (WHERE domain_source IS NOT NULL AND domain_source NOT IN ('','none')),
			count(*) FILTER (WHERE app_source='none' AND domain_source='none'),
			count(*) FILTER (WHERE app_source IS NULL OR domain_source IS NULL),
			count(*) FILTER (WHERE app_source IS NOT NULL OR domain_source IS NOT NULL)
		FROM flow_events WHERE `+where, args...).Scan(
		&out.Flows, &out.Bytes, &out.AppCovered, &out.DomainCovered,
		&out.DoubleUnknown, &out.Legacy, &out.ModernFlows)
	if err != nil {
		return out, fmt.Errorf("识别覆盖总览: %w", err)
	}
	if out.ModernFlows > 0 {
		out.AppRate = float64(out.AppCovered) / float64(out.ModernFlows)
		out.DomainRate = float64(out.DomainCovered) / float64(out.ModernFlows)
		out.DoubleUnknownRate = float64(out.DoubleUnknown) / float64(out.ModernFlows)
	}

	sourceRows := func(col string) ([]IdentificationSourceRow, error) {
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(NULLIF(%s,''),'legacy'),
				count(*), COALESCE(sum(bytes_total),0)
			FROM flow_events WHERE %s
			GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT $%d`, col, where, len(args)+1), append(args, f.Limit)...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := []IdentificationSourceRow{}
		for rows.Next() {
			var r IdentificationSourceRow
			if err := rows.Scan(&r.Source, &r.Flows, &r.Bytes); err != nil {
				return nil, err
			}
			if out.Flows > 0 {
				r.Share = float64(r.Flows) / float64(out.Flows)
			}
			list = append(list, r)
		}
		return list, rows.Err()
	}
	if out.AppSources, err = sourceRows("app_source"); err != nil {
		return out, fmt.Errorf("应用来源构成: %w", err)
	}
	if out.DomainSources, err = sourceRows("domain_source"); err != nil {
		return out, fmt.Errorf("域名来源构成: %w", err)
	}

	unknown, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(proto::text || ' / ' || dport::text, '未知'),
			count(*), COALESCE(sum(bytes_total),0)
		FROM flow_events WHERE %s AND (app_source='none' OR domain_source='none')
		GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT $%d`, where, len(args)+1), append(args, f.Limit)...)
	if err != nil {
		return out, fmt.Errorf("未知流量 Top: %w", err)
	}
	for unknown.Next() {
		var r IdentificationUnknownRow
		if err := unknown.Scan(&r.Key, &r.Flows, &r.Bytes); err != nil {
			unknown.Close()
			return out, err
		}
		r.Label = r.Key
		out.UnknownTop = append(out.UnknownTop, r)
	}
	if err := unknown.Err(); err != nil {
		unknown.Close()
		return out, err
	}
	unknown.Close()

	devRows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT dev, count(*), COALESCE(sum(bytes_total),0),
			count(*) FILTER (WHERE app_source IS NOT NULL AND app_source NOT IN ('','none')),
			count(*) FILTER (WHERE domain_source IS NOT NULL AND domain_source NOT IN ('','none')),
			count(*) FILTER (WHERE app_source='none' AND domain_source='none')
		FROM flow_events WHERE %s
		GROUP BY dev ORDER BY 2 DESC LIMIT $%d`, where, len(args)+1), append(args, f.Limit)...)
	if err != nil {
		return out, fmt.Errorf("设备识别覆盖: %w", err)
	}
	defer devRows.Close()
	for devRows.Next() {
		var r IdentificationDeviceRow
		if err := devRows.Scan(&r.Dev, &r.Flows, &r.Bytes, &r.AppCovered,
			&r.DomainCovered, &r.DoubleUnknown); err != nil {
			return out, err
		}
		if r.Flows > 0 {
			r.AppRate = float64(r.AppCovered) / float64(r.Flows)
			r.DomainRate = float64(r.DomainCovered) / float64(r.Flows)
		}
		out.Devices = append(out.Devices, r)
	}
	return out, devRows.Err()
}
