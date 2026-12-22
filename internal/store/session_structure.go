package store

import (
	"context"
	"fmt"
	"time"
)

// SessionStructureFilter 是会话结构的查询窗口。
type SessionStructureFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
}

// StructureBucket 是时长/大小分布的一个桶。
type StructureBucket struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Flows int64   `json:"flows"`
	Bytes int64   `json:"bytes"`
	Pct   float64 `json:"pct"`
}

// SessionStructureRow 是长连接明细，app/domain 只是特征列。
type SessionStructureRow struct {
	TS      string `json:"ts"`
	Dev     string `json:"dev"`
	Peer    string `json:"peer"`
	Ifname  string `json:"ifname,omitempty"`
	DurMs   int64  `json:"dur_ms"`
	Bytes   int64  `json:"bytes_total"`
	AppName string `json:"app_name,omitempty"`
	Domain  string `json:"domain,omitempty"`
}

// StructureHeatCell 是「时长桶 × 大小桶」的联合分布格点。
type StructureHeatCell struct {
	DurKey  string `json:"dur_key"`
	SizeKey string `json:"size_key"`
	Flows   int64  `json:"flows"`
}

// SessionStructure 是会话长短、大小、方向的窗口结构。
type SessionStructure struct {
	From         time.Time             `json:"from"`
	To           time.Time             `json:"to"`
	Flows        int64                 `json:"flows"`
	DurKnown     int64                 `json:"dur_known"`
	Short1s      int64                 `json:"short_1s"`
	Long60s      int64                 `json:"long_60s"`
	P50          float64               `json:"p50"`
	P95          float64               `json:"p95"`
	BytesUp      int64                 `json:"bytes_up"`
	BytesDown    int64                 `json:"bytes_down"`
	Pkts         int64                 `json:"pkts"`
	HeatCells    []StructureHeatCell   `json:"heat_cells"`
	DurationRows []StructureBucket     `json:"duration_rows"`
	ProtocolRows []StructureBucket     `json:"protocol_rows"`
	SizeRows     []StructureBucket     `json:"size_rows"`
	CloseRows    []StructureBucket     `json:"close_rows"`
	TCPFlows     int64                 `json:"tcp_flows"`
	CloseKnown   int64                 `json:"close_known"`
	RSTFlows     int64                 `json:"rst_flows"`
	Longest      []SessionStructureRow `json:"longest"`
}

// SessionStructure 只对 flow 事件做结构聚合；不做应用/域名主维度。
func (s *Store) SessionStructure(ctx context.Context, f SessionStructureFilter) (SessionStructure, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 20
	}
	out := SessionStructure{From: f.From, To: f.To,
		DurationRows: []StructureBucket{}, SizeRows: []StructureBucket{},
		CloseRows: []StructureBucket{}, Longest: []SessionStructureRow{}, HeatCells: []StructureHeatCell{}}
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
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE dur_ms>0),
			count(*) FILTER (WHERE dur_ms>0 AND dur_ms<1000),
			count(*) FILTER (WHERE dur_ms>=60000),
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY dur_ms)
				FILTER (WHERE dur_ms>0), 0),
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY dur_ms)
				FILTER (WHERE dur_ms>0), 0),
			COALESCE(sum(bytes_c2s),0), COALESCE(sum(bytes_s2c),0),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0)
		FROM flow_events WHERE `+where, args...).Scan(
		&out.Flows, &out.DurKnown, &out.Short1s, &out.Long60s, &out.P50, &out.P95,
		&out.BytesUp, &out.BytesDown, &out.Pkts,
	); err != nil {
		return out, fmt.Errorf("会话结构总览: %w", err)
	}

	durRows, err := s.pool.Query(ctx, `
		SELECT CASE
			WHEN dur_ms IS NULL OR dur_ms<=0 THEN 'unknown'
			WHEN dur_ms<100 THEN 'lt100ms'
			WHEN dur_ms<1000 THEN 'lt1s'
			WHEN dur_ms<10000 THEN 'lt10s'
			WHEN dur_ms<60000 THEN 'lt60s'
			WHEN dur_ms<300000 THEN 'lt5m'
			ELSE 'gte5m' END AS key,
			count(*), COALESCE(sum(bytes_total),0)
		FROM flow_events WHERE `+where+`
		GROUP BY key ORDER BY min(CASE
			WHEN dur_ms IS NULL OR dur_ms<=0 THEN 0
			WHEN dur_ms<100 THEN 1
			WHEN dur_ms<1000 THEN 2
			WHEN dur_ms<10000 THEN 3
			WHEN dur_ms<60000 THEN 4
			WHEN dur_ms<300000 THEN 5 ELSE 6 END)`, args...)
	if err != nil {
		return out, fmt.Errorf("会话时长分布: %w", err)
	}
	for durRows.Next() {
		var b StructureBucket
		if err := durRows.Scan(&b.Key, &b.Flows, &b.Bytes); err != nil {
			durRows.Close()
			return out, err
		}
		b.Label = durationLabel(b.Key)
		if out.Flows > 0 {
			b.Pct = float64(b.Flows) / float64(out.Flows) * 100
		}
		out.DurationRows = append(out.DurationRows, b)
	}
	if err := durRows.Err(); err != nil {
		durRows.Close()
		return out, err
	}
	durRows.Close()

	protoRows, err := s.pool.Query(ctx, `
		SELECT COALESCE(proto::text, '0') AS key,
			count(*), COALESCE(sum(bytes_total),0)
		FROM flow_events WHERE `+where+`
		GROUP BY key ORDER BY count(*) DESC, key`, args...)
	if err != nil {
		return out, fmt.Errorf("会话协议分布: %w", err)
	}
	for protoRows.Next() {
		var b StructureBucket
		if err := protoRows.Scan(&b.Key, &b.Flows, &b.Bytes); err != nil {
			protoRows.Close()
			return out, err
		}
		b.Label = protoLabel(b.Key)
		if out.Flows > 0 {
			b.Pct = float64(b.Flows) / float64(out.Flows) * 100
		}
		out.ProtocolRows = append(out.ProtocolRows, b)
	}
	if err := protoRows.Err(); err != nil {
		protoRows.Close()
		return out, err
	}
	protoRows.Close()

	sizeRows, err := s.pool.Query(ctx, `
		SELECT CASE
			WHEN bytes_total<1024 THEN 'lt1k'
			WHEN bytes_total<10240 THEN 'lt10k'
			WHEN bytes_total<102400 THEN 'lt100k'
			WHEN bytes_total<1048576 THEN 'lt1m'
			ELSE 'gte1m' END AS key,
			count(*), COALESCE(sum(bytes_total),0)
		FROM flow_events WHERE `+where+`
		GROUP BY key ORDER BY min(CASE
			WHEN bytes_total<1024 THEN 0
			WHEN bytes_total<10240 THEN 1
			WHEN bytes_total<102400 THEN 2
			WHEN bytes_total<1048576 THEN 3 ELSE 4 END)`, args...)
	if err != nil {
		return out, fmt.Errorf("会话大小分布: %w", err)
	}
	for sizeRows.Next() {
		var b StructureBucket
		if err := sizeRows.Scan(&b.Key, &b.Flows, &b.Bytes); err != nil {
			sizeRows.Close()
			return out, err
		}
		b.Label = sizeLabel(b.Key)
		if out.Flows > 0 {
			b.Pct = float64(b.Flows) / float64(out.Flows) * 100
		}
		out.SizeRows = append(out.SizeRows, b)
	}
	if err := sizeRows.Err(); err != nil {
		sizeRows.Close()
		return out, err
	}
	sizeRows.Close()

	heatRows, err := s.pool.Query(ctx, `
		SELECT CASE
			WHEN dur_ms IS NULL OR dur_ms<=0 THEN 'unknown'
			WHEN dur_ms<100 THEN 'lt100ms'
			WHEN dur_ms<1000 THEN 'lt1s'
			WHEN dur_ms<10000 THEN 'lt10s'
			WHEN dur_ms<60000 THEN 'lt60s'
			WHEN dur_ms<300000 THEN 'lt5m'
			ELSE 'gte5m' END AS dur_key,
			CASE
			WHEN bytes_total<1024 THEN 'lt1k'
			WHEN bytes_total<10240 THEN 'lt10k'
			WHEN bytes_total<102400 THEN 'lt100k'
			WHEN bytes_total<1048576 THEN 'lt1m'
			ELSE 'gte1m' END AS size_key,
			count(*)
		FROM flow_events WHERE `+where+`
		GROUP BY 1, 2`, args...)
	if err != nil {
		return out, fmt.Errorf("时长大小联合分布: %w", err)
	}
	for heatRows.Next() {
		var cell StructureHeatCell
		if err := heatRows.Scan(&cell.DurKey, &cell.SizeKey, &cell.Flows); err != nil {
			heatRows.Close()
			return out, err
		}
		out.HeatCells = append(out.HeatCells, cell)
	}
	if err := heatRows.Err(); err != nil {
		heatRows.Close()
		return out, err
	}
	heatRows.Close()

	rowsClose, err := s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(close_reason,''),'unknown'), count(*), COALESCE(sum(bytes_total),0)
		FROM flow_events WHERE `+where+` AND proto=6
		GROUP BY 1 ORDER BY 2 DESC, 1`, args...)
	if err != nil {
		return out, fmt.Errorf("会话结束原因: %w", err)
	}
	for rowsClose.Next() {
		var b StructureBucket
		if err := rowsClose.Scan(&b.Key, &b.Flows, &b.Bytes); err != nil {
			rowsClose.Close()
			return out, err
		}
		b.Label = closeLabel(b.Key)
		out.CloseRows = append(out.CloseRows, b)
		out.TCPFlows += b.Flows
		if b.Key != "unknown" {
			out.CloseKnown += b.Flows
		}
		if b.Key == "rst" {
			out.RSTFlows = b.Flows
		}
	}
	if err := rowsClose.Err(); err != nil {
		rowsClose.Close()
		return out, err
	}
	rowsClose.Close()
	for i := range out.CloseRows {
		if out.TCPFlows > 0 {
			out.CloseRows[i].Pct = float64(out.CloseRows[i].Flows) / float64(out.TCPFlows) * 100
		}
	}

	largs := append(args, f.Limit)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT ts, dev, peer, COALESCE(ifname,''), dur_ms, bytes_total,
			COALESCE(NULLIF(app_name_zh,''), app_name, ''), COALESCE(domain,'')
		FROM flow_events WHERE %s AND dur_ms>0
		ORDER BY dur_ms DESC, bytes_total DESC LIMIT $%d`, where, len(largs)), largs...)
	if err != nil {
		return out, fmt.Errorf("长连接明细: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r SessionStructureRow
		var ts time.Time
		if err := rows.Scan(&ts, &r.Dev, &r.Peer, &r.Ifname, &r.DurMs,
			&r.Bytes, &r.AppName, &r.Domain); err != nil {
			return out, err
		}
		r.TS = ts.UTC().Format(time.RFC3339)
		out.Longest = append(out.Longest, r)
	}
	return out, rows.Err()
}

func protoLabel(key string) string {
	switch key {
	case "6":
		return "TCP"
	case "17":
		return "UDP"
	case "1":
		return "ICMP"
	case "58":
		return "ICMPv6"
	case "132":
		return "SCTP"
	case "0":
		return "未知"
	default:
		return "其他 (" + key + ")"
	}
}

func durationLabel(key string) string {
	switch key {
	case "lt100ms":
		return "<100ms"
	case "lt1s":
		return "0.1–1s"
	case "lt10s":
		return "1–10s"
	case "lt60s":
		return "10–60s"
	case "lt5m":
		return "1–5m"
	case "gte5m":
		return ">5m"
	default:
		return "未知"
	}
}

func sizeLabel(key string) string {
	switch key {
	case "lt1k":
		return "<1KB"
	case "lt10k":
		return "1–10KB"
	case "lt100k":
		return "10–100KB"
	case "lt1m":
		return "100KB–1MB"
	default:
		return ">1MB"
	}
}

func closeLabel(key string) string {
	switch key {
	case "fin":
		return "FIN"
	case "rst":
		return "RST"
	case "idle":
		return "idle"
	default:
		return "旧数据/未知"
	}
}
