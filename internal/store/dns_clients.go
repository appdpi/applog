package store

import (
	"context"
	"fmt"
	"time"
)

type DNSClientRow struct {
	Dev         string `json:"dev"`
	Queries     int64  `json:"queries"`
	UniqueNames int64  `json:"unique_names"`
	NXDomain    int64  `json:"nxdomain"`
}

// DNSClientBehavior 按设备统计查询量、唯一域名数和 NXDOMAIN，用于客户端行为判定；
// 不把高扇出直接定性为恶意，页面/告警只描述“候选”。
func (s *Store) DNSClientBehavior(ctx context.Context, from, to time.Time, sender string, limit int) ([]DNSClientRow, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	args := []any{from, to}
	where := "q.ts>=$1 AND q.ts<$2 AND q.direction='query'"
	if sender != "" {
		args = append(args, sender)
		where += fmt.Sprintf(" AND q.sender=$%d", len(args))
	}
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT q.dev, count(*), count(DISTINCT q.qname),
			count(*) FILTER (WHERE EXISTS (
				SELECT 1 FROM dns_events r
				WHERE r.direction='response' AND r.dev=q.dev AND r.qname=q.qname
				  AND r.qtype=q.qtype AND r.ts>=q.ts AND r.ts<q.ts+interval '10 seconds'
				  AND (r.status='nxdomain' OR (r.status IS NULL AND r.rcode=3))
			))
		FROM dns_events q
		WHERE %s GROUP BY q.dev ORDER BY count(*) DESC LIMIT $%d`, where, len(args)), args...)
	if err != nil {
		return nil, fmt.Errorf("DNS 客户端行为: %w", err)
	}
	defer rows.Close()
	out := []DNSClientRow{}
	for rows.Next() {
		var r DNSClientRow
		if err := rows.Scan(&r.Dev, &r.Queries, &r.UniqueNames, &r.NXDomain); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
