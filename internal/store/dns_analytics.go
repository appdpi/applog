package store

import (
	"context"
	"fmt"
	"time"
)

// DNSAnalyticsFilter 是 DNS 健康与重复解析分析的公共窗口过滤条件。
type DNSAnalyticsFilter struct {
	From, To time.Time
	Sender   string
	Limit    int
	// All 为 true 时忽略 Limit，返回窗口内全部聚合行。
	All bool
}

// DNSBucketRow 是按 qtype/rcode/status 聚合的计数行。
type DNSBucketRow struct {
	Key  string `json:"key"`
	Hits int64  `json:"hits"`
}

// DNSUPstreamRow 是 DNS 服务器（peer）的查询、应答与失败分布。
type DNSUPstreamRow struct {
	Peer      string  `json:"peer"`
	Hits      int64   `json:"hits"` // 逻辑查询数；旧数据为记录数
	Queries   int64   `json:"queries"`
	Responses int64   `json:"responses"`
	Timeouts  int64   `json:"timeouts"`
	NoError   int64   `json:"noerror"`
	NXDomain  int64   `json:"nxdomain"`
	Other     int64   `json:"other"`
	P50MS     float64 `json:"p50_ms"`
	P95MS     float64 `json:"p95_ms"`
	Country   string  `json:"country,omitempty"`
	Province  string  `json:"province,omitempty"`
	City      string  `json:"city,omitempty"`
	ISP       string  `json:"isp,omitempty"`
}

// DNSFailureRow 是按域名聚合的失败分布。
type DNSFailureRow struct {
	QName    string `json:"qname"`
	Hits     int64  `json:"hits"`
	Fails    int64  `json:"fails"`
	NXDomain int64  `json:"nxdomain"`
	Devices  int64  `json:"devices"`
}

// DNSHealth 是 DNS 查询健康总览。
//
// 新契约 query/response 各一行：查询数用 direction='query'，应答/失败率用
// direction='response'，timeout 是合成的 response，不计入延迟且不算成功。
// direction 为空的历史行按旧契约 response 处理，但不能参与 query 口径。
// DNSCrossRow 是 (查询类型, RCODE) 交叉计数，供前端画交叉热力图。
type DNSCrossRow struct {
	QType string `json:"qtype"`
	RCode string `json:"rcode"`
	Hits  int64  `json:"hits"`
}

type DNSHealth struct {
	From         time.Time        `json:"from"`
	To           time.Time        `json:"to"`
	Total        int64            `json:"total"` // 兼容旧前端：新数据=查询数；旧数据=响应数
	Queries      int64            `json:"queries"`
	Responses    int64            `json:"responses"`
	Timeouts     int64            `json:"timeouts"`
	Paired       int64            `json:"paired"`
	PairingRate  float64          `json:"pairing_rate"`
	Legacy       bool             `json:"legacy"`
	LegacyRows   int64            `json:"legacy_rows"`
	UniqueQName  int64            `json:"unique_qnames"`
	Devices      int64            `json:"devices"`
	Upstreams    int64            `json:"upstreams"`
	NoError      int64            `json:"noerror"`
	NXDomain     int64            `json:"nxdomain"`
	ServFail     int64            `json:"servfail"`
	Refused      int64            `json:"refused"`
	Other        int64            `json:"other"`
	Trunc        int64            `json:"trunc"`
	ANY          int64            `json:"any"`
	NoErrorRate  float64          `json:"noerror_rate"`
	AnswerRate   float64          `json:"answer_rate"`
	EmptyAnswer  int64            `json:"empty_answer"`
	SlowCount    int64            `json:"slow_count"`
	P50MS        float64          `json:"p50_ms"`
	P95MS        float64          `json:"p95_ms"`
	QTypeRows    []DNSBucketRow   `json:"qtype_rows"`
	RCodeRows    []DNSBucketRow   `json:"rcode_rows"`
	StatusRows   []DNSBucketRow   `json:"status_rows"`
	UpstreamRows []DNSUPstreamRow `json:"upstream_rows"`
	FailureRows  []DNSFailureRow  `json:"failure_rows"`
	CrossRows    []DNSCrossRow    `json:"cross_rows"`
}

func (f *DNSAnalyticsFilter) normalize() {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 10
	}
}

func dnsWindow(filter DNSAnalyticsFilter) (string, []any) {
	args := []any{filter.From, filter.To}
	sender := ""
	if filter.Sender != "" {
		args = append(args, filter.Sender)
		sender = fmt.Sprintf(" AND sender=$%d", len(args))
	}
	return sender, args
}

// DNSHealth 汇总窗口内 DNS 的查询量、应答码、类型、上游与失败域名。
func (s *Store) DNSHealth(ctx context.Context, f DNSAnalyticsFilter) (DNSHealth, error) {
	f.normalize()
	out := DNSHealth{From: f.From, To: f.To, QTypeRows: []DNSBucketRow{}, RCodeRows: []DNSBucketRow{},
		StatusRows: []DNSBucketRow{}, UpstreamRows: []DNSUPstreamRow{}, FailureRows: []DNSFailureRow{}, CrossRows: []DNSCrossRow{}}
	sender, args := dnsWindow(f)
	where := "ts>=$1 AND ts<$2" + sender
	// 新数据只统计明确方向；旧数据 direction 为空只能计入 Legacy，不混入新口径。
	responseCond := "direction='response'"
	queryCond := "direction='query'"

	var legacyCount int64
	err := s.pool.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE direction='query') AS queries,
			count(*) FILTER (WHERE `+responseCond+`) AS responses,
			count(*) FILTER (WHERE direction='response' AND status='timeout') AS timeouts,
			count(DISTINCT qname) FILTER (WHERE `+queryCond+`) AS unique_qnames,
			count(DISTINCT dev) FILTER (WHERE `+queryCond+`) AS devices,
			count(DISTINCT peer) FILTER (WHERE `+queryCond+`) AS upstreams,
			count(*) FILTER (WHERE `+responseCond+` AND (status='ok' OR (status IS NULL AND COALESCE(rcode,0)=0))) AS noerror,
			count(*) FILTER (WHERE `+responseCond+` AND (status='nxdomain' OR (status IS NULL AND rcode=3))) AS nxdomain,
			count(*) FILTER (WHERE `+responseCond+` AND (status='servfail' OR (status IS NULL AND rcode=2))) AS servfail,
			count(*) FILTER (WHERE `+responseCond+` AND (status='refused' OR (status IS NULL AND rcode=5))) AS refused,
			count(*) FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout'
				AND COALESCE(status,'') NOT IN ('ok','nxdomain','servfail','refused','notimp')
				AND (status IS NOT NULL OR COALESCE(rcode,0) NOT IN (0,2,3,5))) AS other,
			count(*) FILTER (WHERE `+responseCond+` AND COALESCE(tc,trunc,0)=1) AS trunc,
			count(*) FILTER (WHERE qtype=255 AND `+queryCond+`) AS any_count,
			count(*) FILTER (WHERE `+responseCond+` AND status='ok' AND COALESCE(answers_count,0)=0) AS empty_answer,
			count(*) FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout' AND elapsed_ms>=1000) AS slow_count,
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY elapsed_ms)
				FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout' AND elapsed_ms IS NOT NULL), 0) AS p50,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY elapsed_ms)
				FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout' AND elapsed_ms IS NOT NULL), 0) AS p95,
			count(*) FILTER (WHERE direction IS NULL) AS legacy
		FROM dns_events WHERE `+where, args...).Scan(
		&out.Queries, &out.Responses, &out.Timeouts, &out.UniqueQName, &out.Devices,
		&out.Upstreams, &out.NoError, &out.NXDomain, &out.ServFail, &out.Refused,
		&out.Other, &out.Trunc, &out.ANY, &out.EmptyAnswer, &out.SlowCount,
		&out.P50MS, &out.P95MS, &legacyCount,
	)
	if err != nil {
		return out, fmt.Errorf("DNS 健康总览: %w", err)
	}
	out.LegacyRows = legacyCount
	out.Legacy = legacyCount > 0
	out.Total = out.Queries
	if out.Queries > 0 {
		out.PairingRate = float64(out.Responses) / float64(out.Queries)
		if out.PairingRate > 1 {
			out.PairingRate = 1
		}
		out.Paired = out.Responses
		if out.Paired > out.Queries {
			out.Paired = out.Queries
		}
	}
	if out.Responses > 0 {
		out.NoErrorRate = float64(out.NoError) / float64(out.Responses)
		out.AnswerRate = float64(out.Responses-out.EmptyAnswer) / float64(out.Responses)
	} else if out.Queries == 0 && out.Responses > 0 {
		out.NoErrorRate = float64(out.NoError) / float64(out.Responses)
	}

	qargs := append([]any{}, args...)
	limitSQL := ""
	if !f.All {
		qargs = append(qargs, f.Limit)
		limitSQL = fmt.Sprintf(" LIMIT $%d", len(qargs))
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(qtype::text,''), count(*)
		FROM dns_events WHERE %s AND `+queryCond+` GROUP BY 1 ORDER BY 2 DESC, 1`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 类型分布: %w", err)
	}
	for rows.Next() {
		var r DNSBucketRow
		if err := rows.Scan(&r.Key, &r.Hits); err != nil {
			rows.Close()
			return out, err
		}
		out.QTypeRows = append(out.QTypeRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	// (查询类型, RCODE) 交叉计数：解析分析页的交叉热力图数据源。
	rows, err = s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(qtype::text,''), COALESCE(rcode::text,''), count(*)
		FROM dns_events WHERE %s AND `+responseCond+` GROUP BY 1,2 ORDER BY 3 DESC`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 交叉分布: %w", err)
	}
	for rows.Next() {
		var c DNSCrossRow
		if err := rows.Scan(&c.QType, &c.RCode, &c.Hits); err != nil {
			rows.Close()
			return out, err
		}
		out.CrossRows = append(out.CrossRows, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(rcode::text,''),
			count(*) FROM dns_events WHERE %s AND `+responseCond+` GROUP BY 1 ORDER BY 2 DESC, 1`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 应答码分布: %w", err)
	}
	for rows.Next() {
		var r DNSBucketRow
		if err := rows.Scan(&r.Key, &r.Hits); err != nil {
			rows.Close()
			return out, err
		}
		out.RCodeRows = append(out.RCodeRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(status,''), count(*)
		FROM dns_events WHERE %s AND `+responseCond+` GROUP BY 1 ORDER BY 2 DESC, 1`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 状态分布: %w", err)
	}
	for rows.Next() {
		var r DNSBucketRow
		if err := rows.Scan(&r.Key, &r.Hits); err != nil {
			rows.Close()
			return out, err
		}
		out.StatusRows = append(out.StatusRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, fmt.Sprintf(`SELECT peer,
			count(*) FILTER (WHERE `+queryCond+`) AS queries,
			count(*) FILTER (WHERE `+responseCond+`) AS responses,
			count(*) FILTER (WHERE direction='response' AND status='timeout') AS timeouts,
			count(*) FILTER (WHERE `+responseCond+` AND (status='ok' OR (status IS NULL AND COALESCE(rcode,0)=0))) AS noerror,
			count(*) FILTER (WHERE `+responseCond+` AND (status='nxdomain' OR (status IS NULL AND rcode=3))) AS nxdomain,
			count(*) FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout'
				AND COALESCE(status,'') NOT IN ('ok','nxdomain','servfail','refused','notimp')
				AND (status IS NOT NULL OR COALESCE(rcode,0) NOT IN (0,2,3,5))) AS other,
			COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY elapsed_ms)
				FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout' AND elapsed_ms IS NOT NULL), 0) AS p50,
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY elapsed_ms)
				FILTER (WHERE `+responseCond+` AND status IS DISTINCT FROM 'timeout' AND elapsed_ms IS NOT NULL), 0) AS p95,
			COALESCE(max(split_part(country, E'\t', 1)),''), COALESCE(max(province),''), COALESCE(max(city),''),
			COALESCE(max(isp),'')
		FROM dns_events WHERE %s GROUP BY peer ORDER BY queries DESC, peer`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 上游分布: %w", err)
	}
	for rows.Next() {
		var r DNSUPstreamRow
		if err := rows.Scan(&r.Peer, &r.Queries, &r.Responses, &r.Timeouts, &r.NoError,
			&r.NXDomain, &r.Other, &r.P50MS, &r.P95MS, &r.Country, &r.Province, &r.City, &r.ISP); err != nil {
			rows.Close()
			return out, err
		}
		r.Hits = r.Queries
		if r.Hits == 0 {
			r.Hits = r.Responses
		}
		out.UpstreamRows = append(out.UpstreamRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, fmt.Sprintf(`SELECT qname,
			count(*) FILTER (WHERE `+queryCond+`) AS hits,
			count(*) FILTER (WHERE `+responseCond+` AND COALESCE(status,'') NOT IN ('ok')
				AND (status IS NOT NULL OR COALESCE(rcode,0)<>0)) AS fails,
			count(*) FILTER (WHERE `+responseCond+` AND (status='nxdomain' OR (status IS NULL AND rcode=3))) AS nxdomain,
			count(DISTINCT dev) FILTER (WHERE `+queryCond+`) AS devices
		FROM dns_events WHERE %s
		GROUP BY qname HAVING count(*) FILTER (WHERE `+responseCond+` AND COALESCE(status,'') NOT IN ('ok')
			AND (status IS NOT NULL OR COALESCE(rcode,0)<>0))>0
		ORDER BY 3 DESC, 2 DESC, 1`, where)+limitSQL, qargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 失败域名: %w", err)
	}
	for rows.Next() {
		var r DNSFailureRow
		if err := rows.Scan(&r.QName, &r.Hits, &r.Fails, &r.NXDomain, &r.Devices); err != nil {
			rows.Close()
			return out, err
		}
		out.FailureRows = append(out.FailureRows, r)
	}
	return out, rows.Err()
}

// DNSRepeatRow 是 (dev,qname,qtype) 在窗口内的重复查询明细。
type DNSRepeatRow struct {
	Dev     string    `json:"dev"`
	QName   string    `json:"qname"`
	QType   int       `json:"qtype"`
	Hits    int64     `json:"hits"`
	Repeats int64     `json:"repeats"`
	First   time.Time `json:"first"`
	Last    time.Time `json:"last"`
}

// DNSRepeat 用同设备同域名同类型在 60s 内的再次 query 估算“缓存未命中候选”。
// 新数据只统计 direction=query；旧数据 direction 为空，按旧 response 兼容。
// DNS 日志没有 cache_hit 字段，因此不把它称为缓存命中率。
type DNSRepeat struct {
	From          time.Time      `json:"from"`
	To            time.Time      `json:"to"`
	WindowSeconds int            `json:"window_seconds"`
	Queries       int64          `json:"queries"`
	RepeatQueries int64          `json:"repeat_queries"`
	Pairs         int64          `json:"pairs"`
	RepeatedPairs int64          `json:"repeated_pairs"`
	RepeatRate    float64        `json:"repeat_rate"`
	Rows          []DNSRepeatRow `json:"rows"`
}

// DNSRepeat 统计 DNS 查询中的重复解析压力。
func (s *Store) DNSRepeat(ctx context.Context, f DNSAnalyticsFilter) (DNSRepeat, error) {
	f.normalize()
	out := DNSRepeat{From: f.From, To: f.To, WindowSeconds: 60, Rows: []DNSRepeatRow{}}
	sender, args := dnsWindow(f)
	where := "ts>=$1 AND ts<$2" + sender
	var hasQuery int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM dns_events WHERE `+where+` AND direction='query'`, args...).Scan(&hasQuery)
	queryCond := "direction='query'"
	if hasQuery == 0 {
		queryCond = "direction IS NULL"
	}
	cte := `WITH q AS (
		SELECT dev, qname, COALESCE(qtype,0) AS qtype, ts,
			lag(ts) OVER (PARTITION BY dev, qname, COALESCE(qtype,0) ORDER BY ts, id) AS prev_ts
		FROM dns_events WHERE ` + where + ` AND ` + queryCond + `
	)`
	err := s.pool.QueryRow(ctx, cte+` SELECT count(*),
			count(*) FILTER (WHERE prev_ts IS NOT NULL AND ts-prev_ts <= interval '60 seconds'),
			count(DISTINCT (dev,qname,qtype)),
			count(DISTINCT (dev,qname,qtype)) FILTER (WHERE prev_ts IS NOT NULL AND ts-prev_ts <= interval '60 seconds')
		FROM q`, args...).Scan(&out.Queries, &out.RepeatQueries, &out.Pairs, &out.RepeatedPairs)
	if err != nil {
		return out, fmt.Errorf("DNS 重复查询总览: %w", err)
	}
	if out.Queries > 0 {
		out.RepeatRate = float64(out.RepeatQueries) / float64(out.Queries)
	}

	rargs := append(append([]any{}, args...), f.Limit)
	rows, err := s.pool.Query(ctx, cte+fmt.Sprintf(` SELECT dev, qname, qtype, count(*),
			count(*) FILTER (WHERE prev_ts IS NOT NULL AND ts-prev_ts <= interval '60 seconds'),
			min(ts), max(ts)
		FROM q GROUP BY 1,2,3 HAVING count(*)>1
		ORDER BY 5 DESC, 4 DESC, 2 LIMIT $%d`, len(rargs)), rargs...)
	if err != nil {
		return out, fmt.Errorf("DNS 重复查询明细: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r DNSRepeatRow
		if err := rows.Scan(&r.Dev, &r.QName, &r.QType, &r.Hits, &r.Repeats, &r.First, &r.Last); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, r)
	}
	return out, rows.Err()
}
