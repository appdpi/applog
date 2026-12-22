package store

import (
	"context"
	"sort"
	"strings"
	"time"
)

// TableSpan 是一个分区表当前覆盖的分区范围；日期来自分区名，不扫描数据。
type TableSpan struct {
	Table      string `json:"table"`
	Partitions int    `json:"partitions"`
	Oldest     string `json:"oldest,omitempty"`
	Newest     string `json:"newest,omitempty"`
}

// TableSpans 返回事实表的分区/chunk 数量与首末日期。
func (s *Store) TableSpans(ctx context.Context) ([]TableSpan, error) {
	if s.engine == StorageEngineTimescale {
		return s.tableSpansTimescale(ctx)
	}
	rows, err := s.pool.Query(ctx, `SELECT c.relname
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind = 'r'
		  AND (c.relname LIKE 'flow_events_p%' OR c.relname LIKE 'dns_events_p%'
		    OR c.relname LIKE 'traffic_events_p%' OR c.relname LIKE 'snapshots_1m_p%')
		ORDER BY c.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	spans := map[string]*TableSpan{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		i := strings.LastIndex(name, "_p")
		if i <= 0 || len(name) < i+9 {
			continue
		}
		table := name[:i]
		day, err := time.ParseInLocation("20060102", name[i+2:i+10], time.UTC)
		if err != nil {
			continue
		}
		sp := spans[table]
		if sp == nil {
			sp = &TableSpan{Table: table}
			spans[table] = sp
		}
		sp.Partitions++
		d := day.Format("2006-01-02")
		if sp.Oldest == "" || d < sp.Oldest {
			sp.Oldest = d
		}
		if sp.Newest == "" || d > sp.Newest {
			sp.Newest = d
		}
	}
	out := make([]TableSpan, 0, len(spans))
	for _, sp := range spans {
		out = append(out, *sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Table < out[j].Table })
	return out, rows.Err()
}
