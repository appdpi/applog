package store

import (
	"context"
	"fmt"
	"time"
)

// ExperienceRow 是一个应用/对端/域名的网络体验聚合（接口维度保留兼容）。
type ExperienceRow struct {
	Key          string  `json:"key"`
	Label        string  `json:"label"`
	Flows        int64   `json:"flows"`
	Bytes        int64   `json:"bytes"`
	Pkts         int64   `json:"pkts"`
	RTTP50       int64   `json:"rtt_p50_us"`
	RTTP95       int64   `json:"rtt_p95_us"`
	ClntP95      int64   `json:"clnt_p95_us"`
	MSSAvg       int64   `json:"mss_avg"`
	RetransC2S   int64   `json:"retrans_c2s"`
	RetransS2C   int64   `json:"retrans_s2c"`
	RetransFlows int64   `json:"retrans_flows"`
	RetransPkts  int64   `json:"retrans_pkts"`
	RetransRate  float64 `json:"retrans_rate"`
	RTTFlows     int64   `json:"rtt_flows"`
	RTTMissing   int64   `json:"rtt_missing"`
}

type Experience struct {
	From         time.Time       `json:"from"`
	To           time.Time       `json:"to"`
	Dim          string          `json:"dim"`
	Flows        int64           `json:"flows"`
	Bytes        int64           `json:"bytes"`
	Pkts         int64           `json:"pkts"`
	RTTP50       int64           `json:"rtt_p50_us"`
	RTTP95       int64           `json:"rtt_p95_us"`
	ClntP95      int64           `json:"clnt_p95_us"`
	MSSAvg       int64           `json:"mss_avg"`
	Retrans      int64           `json:"retrans"`
	RetransFlows int64           `json:"retrans_flows"`
	RetransPkts  int64           `json:"retrans_pkts"`
	RetransRate  float64         `json:"retrans_rate"`
	RTTFlows     int64           `json:"rtt_flows"`
	Rows         []ExperienceRow `json:"rows"`
}

type ExperienceFilter struct {
	From, To time.Time
	Sender   string
	Dim      string
	Limit    int
}

func (s *Store) Experience(ctx context.Context, f ExperienceFilter) (Experience, error) {
	out := Experience{From: f.From, To: f.To, Dim: f.Dim, Rows: []ExperienceRow{}}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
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
	var keyExpr, labelExpr, groupExpr string
	switch f.Dim {
	case "", "app":
		out.Dim = "app"
		keyExpr, labelExpr, groupExpr = "app_id::text", `COALESCE(NULLIF(max(app_name_zh),''),NULLIF(max(app_name),''),app_id::text)`, "app_id"
	case "ifname":
		keyExpr, labelExpr, groupExpr = `COALESCE(NULLIF(ifname,''),'未知')`, `COALESCE(NULLIF(ifname,''),'未知')`, `COALESCE(NULLIF(ifname,''),'未知')`
	case "peer":
		keyExpr, labelExpr, groupExpr = `COALESCE(NULLIF(peer,''),'未知')`, `COALESCE(NULLIF(peer,''),'未知')`, `COALESCE(NULLIF(peer,''),'未知')`
	case "domain":
		keyExpr, labelExpr, groupExpr = `COALESCE(NULLIF(domain,''),'未知')`, `COALESCE(NULLIF(domain,''),'未知')`, `COALESCE(NULLIF(domain,''),'未知')`
	default:
		return out, fmt.Errorf("experience dim 只能是 app/peer/ifname/domain")
	}

	var last *time.Time
	_ = last
	err := s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(bytes_total),0),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0),
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY clnt_us) FILTER (WHERE clnt_us>0),0)::bigint,
			COALESCE(avg(mss) FILTER (WHERE mss>0),0)::bigint,
			COALESCE(sum(COALESCE(retrans_c2s,0)+COALESCE(retrans_s2c,0))
				FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),0),
			count(*) FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0))
				FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),0),
			count(*) FILTER (WHERE rtt_us>0)
		FROM flow_events WHERE `+where, args...).
		Scan(&out.Flows, &out.Bytes, &out.Pkts, &out.RTTP50, &out.RTTP95, &out.ClntP95,
			&out.MSSAvg, &out.Retrans, &out.RetransFlows, &out.RetransPkts, &out.RTTFlows)
	if err != nil {
		return out, fmt.Errorf("体验汇总: %w", err)
	}
	if out.RetransPkts > 0 {
		out.RetransRate = float64(out.Retrans) / float64(out.RetransPkts)
	}

	args = append(args, f.Limit)
	q := fmt.Sprintf(`SELECT %s AS key, %s AS label,
			count(*), COALESCE(sum(bytes_total),0),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0)),0),
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY rtt_us) FILTER (WHERE rtt_us>0),0)::bigint,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY clnt_us) FILTER (WHERE clnt_us>0),0)::bigint,
			COALESCE(avg(mss) FILTER (WHERE mss>0),0)::bigint,
			COALESCE(sum(COALESCE(retrans_c2s,0))
				FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),0),
			COALESCE(sum(COALESCE(retrans_s2c,0))
				FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),0),
			count(*) FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),
			COALESCE(sum(COALESCE(pkts_c2s,0)+COALESCE(pkts_s2c,0))
				FILTER (WHERE proto=6 AND (retrans_c2s IS NOT NULL OR retrans_s2c IS NOT NULL)),0),
			count(*) FILTER (WHERE rtt_us>0), count(*) FILTER (WHERE rtt_us IS NULL OR rtt_us=0)
		FROM flow_events WHERE %s
		GROUP BY %s ORDER BY count(*) DESC, 6 DESC LIMIT $%d`,
		keyExpr, labelExpr, where, groupExpr, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return out, fmt.Errorf("体验分组: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r ExperienceRow
		if err := rows.Scan(&r.Key, &r.Label, &r.Flows, &r.Bytes, &r.Pkts, &r.RTTP50,
			&r.RTTP95, &r.ClntP95, &r.MSSAvg, &r.RetransC2S, &r.RetransS2C,
			&r.RetransFlows, &r.RetransPkts, &r.RTTFlows, &r.RTTMissing); err != nil {
			return out, err
		}
		if r.RetransPkts > 0 {
			r.RetransRate = float64(r.RetransC2S+r.RetransS2C) / float64(r.RetransPkts)
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}
