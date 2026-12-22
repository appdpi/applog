package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// FieldCoverageRow 是某 sender/type/field 在窗口内的实际填充率。
// Declared 来自 meta.capabilities_by_type；旧数据/未声明字段不能按 0 解释。
type FieldCoverageRow struct {
	Sender   string  `json:"sender"`
	Type     string  `json:"type"`
	Field    string  `json:"field"`
	Rows     int64   `json:"rows"`
	Filled   int64   `json:"filled"`
	FillRate float64 `json:"fill_rate"`
	Declared bool    `json:"declared"`
}

var coverageFields = map[string][]string{
	"ip":      {"in_bps_1s", "out_bps_1s", "in_bps_60s", "out_bps_60s", "rate_1s_valid", "rate_60s_valid", "vlan", "mac"},
	"dns":     {"direction", "dns_id", "elapsed_ms", "status", "answers_count", "min_ttl", "aaaa", "answer_ips", "cname", "tc"},
	"flow":    {"flow_id", "app_source", "domain_source", "sni", "host", "tls_version", "vlan", "close_reason", "rtt_us", "retrans_c2s"},
	"traffic": {"flow_id", "hit_ts", "phase", "action", "bytes_c2s", "bytes_s2c"},
	"peer":    {"geo_iso", "geo_source", "country", "isp"},
}

// FieldCoverage 按最近窗口统计关键字段的“声明 + 实际有值”情况。
// 它用固定字段白名单拼列名，字段名不来自用户输入。
func (s *Store) FieldCoverage(ctx context.Context, from, to time.Time) ([]FieldCoverageRow, error) {
	capsRows, err := s.pool.Query(ctx, `SELECT sender, capabilities_by_type FROM devices`)
	if err != nil {
		return nil, err
	}
	declared := map[string]map[string]bool{}
	for capsRows.Next() {
		var sender string
		var raw []byte
		if err := capsRows.Scan(&sender, &raw); err != nil {
			capsRows.Close()
			return nil, err
		}
		m := map[string][]string{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &m)
		}
		declared[sender] = map[string]bool{}
		for typ, fields := range m {
			for _, f := range fields {
				declared[sender][typ+"."+f] = true
			}
		}
	}
	if err := capsRows.Err(); err != nil {
		capsRows.Close()
		return nil, err
	}
	capsRows.Close()

	out := []FieldCoverageRow{}
	for typ, fields := range coverageFields {
		table := "flow_events"
		cond := "ts>=$1 AND ts<$2"
		switch typ {
		case "ip":
			table = "snapshots_1m"
			cond = "kind='ip' AND ts>=$1 AND ts<$2"
		case "dns":
			table = "dns_events"
		case "traffic":
			table = "traffic_events"
		case "peer":
			// peer 快照没有地理列，使用独立 peer_geo 最新态；窗口按 last_ts。
			table = "peer_geo"
			cond = "last_ts>=$1 AND last_ts<$2"
		}
		selects := []string{"sender", "count(*)"}
		for _, f := range fields {
			selects = append(selects, fmt.Sprintf("count(*) FILTER (WHERE %s IS NOT NULL)", f))
		}
		rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE %s GROUP BY sender ORDER BY sender`,
			strings.Join(selects, ", "), table, cond), from, to)
		if err != nil {
			return nil, fmt.Errorf("字段覆盖 %s: %w", typ, err)
		}
		for rows.Next() {
			var sender string
			var total int64
			vals := make([]int64, len(fields))
			dest := []any{&sender, &total}
			for i := range vals {
				dest = append(dest, &vals[i])
			}
			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				return nil, err
			}
			for i, f := range fields {
				r := FieldCoverageRow{Sender: sender, Type: typ, Field: f, Rows: total, Filled: vals[i],
					Declared: declared[sender][typ+"."+f]}
				if total > 0 {
					r.FillRate = float64(vals[i]) / float64(total)
				}
				out = append(out, r)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}
