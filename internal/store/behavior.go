package store

import (
	"context"
	"fmt"
	"time"
)

// BehaviorRow 是设备在窗口内的行为聚合；Peers/Domains 是独立对端/域名数，
// ShortFlows 是 <1s 的短连接数，New 表示资产首次出现在窗口内。
type BehaviorRow struct {
	Dev         string     `json:"dev"`
	Hostname    string     `json:"hostname,omitempty"`
	Mac         string     `json:"mac,omitempty"`
	FirstSeen   *time.Time `json:"first_seen,omitempty"`
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	Flows       int64      `json:"flows"`
	Bytes       int64      `json:"bytes"`
	Peers       int64      `json:"peers"`
	Domains     int64      `json:"domains"`
	ShortFlows  int64      `json:"short_flows"`
	New         bool       `json:"new"`
	FanoutAlert bool       `json:"fanout_alert"`
}

type ConflictIP struct {
	Dev  string `json:"dev"`
	MACs int64  `json:"macs"`
}

type ConflictMAC struct {
	Mac  string `json:"mac"`
	Devs int64  `json:"devs"`
}

type Behavior struct {
	From         time.Time     `json:"from"`
	To           time.Time     `json:"to"`
	Rows         []BehaviorRow `json:"rows"`
	NewDevices   int64         `json:"new_devices"`
	ConflictIPs  []ConflictIP  `json:"conflict_ips"`
	ConflictMACs []ConflictMAC `json:"conflict_macs"`
}

type BehaviorFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

func (s *Store) Behavior(ctx context.Context, f BehaviorFilter) (Behavior, error) {
	out := Behavior{From: f.From, To: f.To, Rows: []BehaviorRow{}, ConflictIPs: []ConflictIP{}, ConflictMACs: []ConflictMAC{}}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	args := []any{f.From, f.To}
	senderFlow := ""
	if f.Sender != "" {
		args = append(args, f.Sender)
		senderFlow = fmt.Sprintf(" AND f.sender=$%d", len(args))
	}
	if s.exclusionEnabled(ctx) {
		ports, ips := exclusionArgs()
		args = append(args, ports, ips)
		senderFlow += fmt.Sprintf(" AND NOT COALESCE((f.dport, f.peer) IN (SELECT port, peer FROM unnest($%d::int[], $%d::text[]) AS e(port, peer)), false)", len(args)-1, len(args))
	}
	args = append(args, f.Limit)
	sql := fmt.Sprintf(`SELECT f.dev,
			COALESCE(a.hostname,''), COALESCE(a.mac,''), a.first_seen, a.last_ts,
			count(*) flows, COALESCE(sum(f.bytes_total),0),
			count(DISTINCT NULLIF(f.peer,'')) peers,
			count(DISTINCT NULLIF(f.domain,'')) domains,
			count(*) FILTER (WHERE COALESCE(f.dur_ms,0) < 1000) short_flows
		FROM flow_events f
		LEFT JOIN LATERAL (
			SELECT hostname, mac, first_seen, last_ts FROM device_assets
			WHERE dev=f.dev ORDER BY last_ts DESC LIMIT 1
		) a ON true
		WHERE f.ts>=$1 AND f.ts<$2%s
		GROUP BY f.dev, a.hostname, a.mac, a.first_seen, a.last_ts
		ORDER BY count(*) DESC LIMIT $%d`, senderFlow, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return out, fmt.Errorf("设备行为: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r BehaviorRow
		if err := rows.Scan(&r.Dev, &r.Hostname, &r.Mac, &r.FirstSeen, &r.LastSeen,
			&r.Flows, &r.Bytes, &r.Peers, &r.Domains, &r.ShortFlows); err != nil {
			return out, err
		}
		if r.FirstSeen != nil && !r.FirstSeen.Before(f.From) {
			r.New = true
			out.NewDevices++
		}
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(out.Rows) > 0 {
		peers := make([]int64, 0, len(out.Rows))
		for _, r := range out.Rows {
			peers = append(peers, r.Peers)
		}
		median := medianInt64(peers)
		for i := range out.Rows {
			out.Rows[i].FanoutAlert = out.Rows[i].Peers >= 20 && out.Rows[i].Peers > median*3
		}
	}

	cargs := []any{f.From, f.To}
	cwhere := "kind='ip' AND ts>=$1 AND ts<$2"
	if f.Sender != "" {
		cargs = append(cargs, f.Sender)
		cwhere += fmt.Sprintf(" AND sender=$%d", len(cargs))
	}
	ipRows, err := s.pool.Query(ctx, `SELECT dev, count(DISTINCT mac) n FROM snapshots_1m
		WHERE `+cwhere+` AND mac<>'' GROUP BY dev HAVING count(DISTINCT mac)>1 ORDER BY n DESC LIMIT 20`, cargs...)
	if err != nil {
		return out, err
	}
	for ipRows.Next() {
		var c ConflictIP
		if err := ipRows.Scan(&c.Dev, &c.MACs); err != nil {
			ipRows.Close()
			return out, err
		}
		out.ConflictIPs = append(out.ConflictIPs, c)
	}
	ipRows.Close()
	macRows, err := s.pool.Query(ctx, `SELECT mac, count(DISTINCT dev) n FROM snapshots_1m
		WHERE `+cwhere+` AND mac<>'' GROUP BY mac HAVING count(DISTINCT dev)>1 ORDER BY n DESC LIMIT 20`, cargs...)
	if err != nil {
		return out, err
	}
	for macRows.Next() {
		var c ConflictMAC
		if err := macRows.Scan(&c.Mac, &c.Devs); err != nil {
			macRows.Close()
			return out, err
		}
		out.ConflictMACs = append(out.ConflictMACs, c)
	}
	return out, macRows.Err()
}

func medianInt64(v []int64) int64 {
	if len(v) == 0 {
		return 0
	}
	cp := make([]int64, len(v))
	copy(cp, v)
	for i := 1; i < len(cp); i++ {
		for j := i; j > 0 && cp[j] < cp[j-1]; j-- {
			cp[j], cp[j-1] = cp[j-1], cp[j]
		}
	}
	return cp[len(cp)/2]
}
