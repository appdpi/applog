package store

import (
	"context"
	"fmt"
	"time"
)

// PeerStructureFilter 是对端流量结构的查询窗口。
type PeerStructureFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

// PeerStructureRow 是一个对端在窗口内的流量与集中度。
type PeerStructureRow struct {
	Peer       string  `json:"peer"`
	BytesIn    int64   `json:"bytes_in"`
	BytesOut   int64   `json:"bytes_out"`
	BytesTotal int64   `json:"bytes_total"`
	Flows      int64   `json:"flows"`
	Devices    int64   `json:"devices"`
	Share      float64 `json:"share"`
	InPct      float64 `json:"in_pct"`
	Country    string  `json:"country,omitempty"`
	Province   string  `json:"province,omitempty"`
	City       string  `json:"city,omitempty"`
	ISP        string  `json:"isp,omitempty"`
	GeoISO     string  `json:"geo_iso,omitempty"`
	GeoSource  string  `json:"geo_source,omitempty"`
}

// PeerStructure 是对端集中度、方向和流量总览。
type PeerStructure struct {
	From       time.Time          `json:"from"`
	To         time.Time          `json:"to"`
	Peers      int64              `json:"peers"`
	TotalBytes int64              `json:"total_bytes"`
	TotalFlows int64              `json:"total_flows"`
	InPct      float64            `json:"in_pct"`
	Top1Share  float64            `json:"top1_share"`
	Top5Share  float64            `json:"top5_share"`
	Top10Share float64            `json:"top10_share"`
	Rows       []PeerStructureRow `json:"rows"`
}

// PeerStructure 直接从 flow_events 按对端聚合，保证窗口内所有对端都参与
// 集中度计算，不受快照 top-N 截断影响。方向口径：bytes_in=下行=s2c，
// bytes_out=上行=c2s。
func (s *Store) PeerStructure(ctx context.Context, f PeerStructureFilter) (PeerStructure, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	if f.Limit < 10 {
		// Top5/Top10 需要至少 10 行，否则会把“前 N 个”误标成 Top5/Top10。
		f.Limit = 10
	}
	out := PeerStructure{From: f.From, To: f.To, Rows: []PeerStructureRow{}}
	args := []any{f.From, f.To}
	where := "ts>=$1 AND ts<$2 AND NULLIF(btrim(peer),'') IS NOT NULL"
	if s.exclusionEnabled(ctx) {
		port, ips := exclusionArgs()
		args = append(args, port, ips)
		where += " AND NOT " + ingestExcludedExpr(len(args)-1, len(args))
	}
	if f.Sender != "" {
		args = append(args, f.Sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	limitArg := len(args) + 1
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		WITH p AS (
			SELECT peer,
				COALESCE(sum(bytes_s2c),0) AS bytes_in,
				COALESCE(sum(bytes_c2s),0) AS bytes_out,
				COALESCE(sum(bytes_total),0) AS bytes_total,
				count(*) AS flows,
				count(DISTINCT dev) AS devices
			FROM %s WHERE %s GROUP BY peer
			HAVING COALESCE(sum(bytes_total),0) > 0
		), r AS (
			SELECT *, sum(bytes_total) OVER () AS total
			FROM p
		), g AS (
			SELECT DISTINCT ON (peer) peer, country, province, city, isp, geo_iso, geo_source
			FROM peer_geo ORDER BY peer, last_ts DESC
		)
		SELECT r.peer, r.bytes_in, r.bytes_out, r.bytes_total, r.flows, r.devices,
			CASE WHEN r.total > 0 THEN r.bytes_total::float8 / r.total * 100 ELSE 0 END AS share,
			CASE WHEN r.bytes_in + r.bytes_out > 0
				THEN r.bytes_in::float8 / (r.bytes_in + r.bytes_out) * 100 ELSE 0 END AS in_pct,
			COALESCE(g.country,''), COALESCE(g.province,''), COALESCE(g.city,''),
			COALESCE(g.isp,''), COALESCE(g.geo_iso,''), COALESCE(g.geo_source,''),
			count(*) OVER (),
			sum(r.bytes_total) OVER (),
			sum(r.flows) OVER (),
			sum(r.bytes_in) OVER (),
			sum(r.bytes_out) OVER ()
		FROM r LEFT JOIN g USING (peer)
		ORDER BY r.bytes_total DESC, r.peer
		LIMIT $%d`, "flow_events", where, limitArg), append(args, f.Limit)...)
	if err != nil {
		return out, fmt.Errorf("对端流量结构: %w", err)
	}
	defer rows.Close()
	var globalIn, globalOut int64
	for rows.Next() {
		var r PeerStructureRow
		if err := rows.Scan(&r.Peer, &r.BytesIn, &r.BytesOut, &r.BytesTotal,
			&r.Flows, &r.Devices, &r.Share, &r.InPct, &r.Country, &r.Province,
			&r.City, &r.ISP, &r.GeoISO, &r.GeoSource, &out.Peers,
			&out.TotalBytes, &out.TotalFlows, &globalIn, &globalOut); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if out.Peers == 0 {
		return out, nil
	}
	for i, r := range out.Rows {
		switch i {
		case 0:
			out.Top1Share = r.Share
		case 4:
			// Top5 在第 5 行之后计算，避免把“前 4 个”误当 Top5。
			out.Top5Share = sumShare(out.Rows[:5])
		case 9:
			out.Top10Share = sumShare(out.Rows[:10])
		}
	}
	if len(out.Rows) < 5 {
		out.Top5Share = sumShare(out.Rows)
	}
	if len(out.Rows) < 10 {
		out.Top10Share = sumShare(out.Rows)
	}
	if globalIn+globalOut > 0 {
		out.InPct = float64(globalIn) / float64(globalIn+globalOut) * 100
	}
	return out, nil
}

func sumShare(rows []PeerStructureRow) float64 {
	var n float64
	for _, r := range rows {
		n += r.Share
	}
	return n
}
