package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/suling/applog/internal/model"
)

// ProfileResponse 是画像页的聚合结果。四类对象共享页壳，图表区块由后端按对象裁剪。
type ProfileResponse struct {
	Kind      string           `json:"kind"`
	Key       string           `json:"key"`
	Title     string           `json:"title"`
	Subtitle  string           `json:"subtitle"`
	TypeLabel string           `json:"type_label"`
	Sender    string           `json:"sender,omitempty"`
	From      time.Time        `json:"from"`
	To        time.Time        `json:"to"`
	Interval  string           `json:"interval"`
	Sampled   bool             `json:"sampled"`
	Sampling  json.RawMessage  `json:"sampling,omitempty"`
	Warnings  []string         `json:"warnings,omitempty"`
	Sources   []ProfileSource  `json:"sources"`
	Identity  ProfileIdentity  `json:"identity"`
	KPI       []ProfileKPI     `json:"kpi"`
	Sections  []ProfileSection `json:"sections"`
}

type ProfileSource struct {
	Sender   string          `json:"sender"`
	Name     string          `json:"name,omitempty"`
	Flow     bool            `json:"flow"`
	DNS      bool            `json:"dns"`
	Sampling json.RawMessage `json:"sampling,omitempty"`
	LastSeen *time.Time      `json:"last_seen,omitempty"`
}

type ProfileIdentity struct {
	AppID     *int64              `json:"app_id,omitempty"`
	Category  string              `json:"category,omitempty"`
	FirstSeen *time.Time          `json:"first_seen,omitempty"`
	LastSeen  *time.Time          `json:"last_seen,omitempty"`
	Device    *ProfileDeviceFacts `json:"device,omitempty"`
	Geo       *ProfileGeoFacts    `json:"geo,omitempty"`
}

type ProfileDeviceFacts struct {
	Hostname    string     `json:"hostname,omitempty"`
	MAC         string     `json:"mac,omitempty"`
	Bridge      string     `json:"bridge,omitempty"`
	Vendor      string     `json:"vendor,omitempty"`
	VLAN        *int       `json:"vlan,omitempty"`
	IPVersion   *int       `json:"ip_version,omitempty"`
	InBlacklist *int       `json:"in_blacklist,omitempty"`
	OnlineMS    *int64     `json:"online_ms,omitempty"`
	Live        *int       `json:"live,omitempty"`
	Conns       *int64     `json:"conns,omitempty"`
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	FirstSeen   *time.Time `json:"first_seen,omitempty"`
}

type ProfileGeoFacts struct {
	Country   string     `json:"country,omitempty"`
	Province  string     `json:"province,omitempty"`
	City      string     `json:"city,omitempty"`
	District  string     `json:"district,omitempty"`
	ISP       string     `json:"isp,omitempty"`
	GeoISO    string     `json:"geo_iso,omitempty"`
	GeoSource string     `json:"geo_source,omitempty"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
}

type ProfileKPI struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Value   float64 `json:"value"`
	Text    string  `json:"text,omitempty"`
	Unit    string  `json:"unit"`
	Hint    string  `json:"hint,omitempty"`
	Source  string  `json:"source,omitempty"`
	Missing bool    `json:"missing,omitempty"`
}

type ProfileSection struct {
	Key           string                `json:"key"`
	Title         string                `json:"title"`
	Hint          string                `json:"hint,omitempty"`
	Detail        string                `json:"detail,omitempty"`
	Source        string                `json:"source,omitempty"`
	Unit          string                `json:"unit,omitempty"`
	Type          string                `json:"type"`
	Span          string                `json:"span,omitempty"`
	Metrics       []ProfileMetricOption `json:"metrics,omitempty"`
	DefaultMetric string                `json:"default_metric,omitempty"`
	Series        []ProfileSeries       `json:"series,omitempty"`
	Rows          []ProfileRow          `json:"rows,omitempty"`
	Scatter       *ProfileScatter       `json:"scatter,omitempty"`
	Geo           *ProfileGeo           `json:"geo,omitempty"`
}

type ProfileMetricOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Unit  string `json:"unit"`
}

type ProfileSeries struct {
	Key    string         `json:"key"`
	Label  string         `json:"label"`
	Unit   string         `json:"unit"`
	Axis   int            `json:"axis,omitempty"`
	Points []ProfilePoint `json:"points"`
}

type ProfilePoint struct {
	TS    time.Time `json:"ts"`
	Value float64   `json:"value"`
}

type ProfileRow struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value float64 `json:"value"`
	In    float64 `json:"in,omitempty"`
	Out   float64 `json:"out,omitempty"`
	Flows float64 `json:"flows,omitempty"`
	Other bool    `json:"other,omitempty"`
	Hint  string  `json:"hint,omitempty"`
}

type ProfileScatter struct {
	XUnit            string              `json:"x_unit"`
	YUnit            string              `json:"y_unit"`
	Rows             []ProfileScatterRow `json:"rows"`
	DurationCoverage float64             `json:"duration_coverage"`
	DurationFlows    int64               `json:"duration_flows"`
	TotalFlows       int64               `json:"total_flows"`
}

type ProfileScatterRow struct {
	Key      string  `json:"key"`
	Label    string  `json:"label"`
	Category string  `json:"category,omitempty"`
	Bytes    float64 `json:"bytes"`
	Duration float64 `json:"duration_ms"`
	Flows    float64 `json:"flows"`
}

type ProfileGeo struct {
	Metrics       []ProfileMetricOption     `json:"metrics"`
	DefaultMetric string                    `json:"default_metric"`
	DefaultScope  string                    `json:"default_scope"`
	Scopes        map[string]ProfileGeoView `json:"scopes"`
}

// ProfileGeoView 是一个地图视角（世界或中国）的行与覆盖。两个视角共享同一批对象，
// 但“国内”只纳入中国且可归省的对象。
type ProfileGeoView struct {
	Mode     string             `json:"mode"`
	Rows     []ProfileGeoRow    `json:"rows"`
	Coverage ProfileGeoCoverage `json:"coverage"`
}

type ProfileGeoRow struct {
	Country     string                     `json:"country,omitempty"`
	Province    string                     `json:"province,omitempty"`
	GeoISO      string                     `json:"geo_iso,omitempty"`
	Bytes       int64                      `json:"bytes"`
	Flows       int64                      `json:"flows"`
	Peers       int64                      `json:"peers"`
	Queries     int64                      `json:"queries"`
	Answers     int64                      `json:"answers"`
	Top         []ProfileGeoTop            `json:"top,omitempty"`
	TopByMetric map[string][]ProfileGeoTop `json:"top_by_metric,omitempty"`
}

type ProfileGeoTop struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Bytes   int64  `json:"bytes"`
	Flows   int64  `json:"flows"`
	Queries int64  `json:"queries"`
}

type ProfileGeoCoverage struct {
	Entity      string                  `json:"entity"`
	ValueUnit   string                  `json:"value_unit"`
	Total       int64                   `json:"total"`
	Mapped      int64                   `json:"mapped"`
	Internal    int64                   `json:"internal"`
	NoGeo       int64                   `json:"nogeo"`
	NoProvince  int64                   `json:"no_province"`
	ValueTotal  int64                   `json:"value_total"`
	ValueMapped int64                   `json:"value_mapped"`
	Metrics     []ProfileMetricCoverage `json:"metrics"`
}

type ProfileMetricCoverage struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Unit   string `json:"unit"`
	Total  int64  `json:"total"`
	Mapped int64  `json:"mapped"`
}

// LoadProfile 汇聚单个画像。kind 为 device/app/domain/peer；key 已由 API 校验。
func (s *Store) LoadProfile(ctx context.Context, kind, key string, from, to time.Time, sender string) (ProfileResponse, error) {
	out := ProfileResponse{
		Kind: kind, Key: key, From: from, To: to, Sender: sender,
		Interval: profileInterval(from, to), Sources: []ProfileSource{},
		KPI: []ProfileKPI{}, Sections: []ProfileSection{},
	}
	sources, err := s.profileSources(ctx, sender)
	if err != nil {
		return out, err
	}
	out.Sources = sources
	out.Sampled = profileSampled(sources)
	if raw, _, err := s.Sampling(ctx); err == nil {
		out.Sampling = raw
	}
	flowAvailable := len(sources) == 0
	for _, src := range sources {
		if src.Flow {
			flowAvailable = true
		}
	}
	dnsAvailable := len(sources) == 0
	for _, src := range sources {
		if src.DNS {
			dnsAvailable = true
		}
	}
	switch kind {
	case "device":
		err = s.loadDeviceProfile(ctx, key, sender, from, to, flowAvailable, &out)
	case "app":
		err = s.loadAppProfile(ctx, key, sender, from, to, flowAvailable, &out)
	case "domain":
		err = s.loadDomainProfile(ctx, key, sender, from, to, dnsAvailable, &out)
	case "peer":
		err = s.loadPeerProfile(ctx, key, sender, from, to, flowAvailable, &out)
	default:
		err = fmt.Errorf("不支持的画像类型")
	}
	return out, err
}

func (s *Store) profileSources(ctx context.Context, sender string) ([]ProfileSource, error) {
	rows, err := s.Devices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileSource, 0, len(rows))
	for _, row := range rows {
		if sender != "" && row.Sender != sender {
			continue
		}
		caps := map[string]json.RawMessage{}
		if len(row.CapabilitiesByType) > 0 {
			_ = json.Unmarshal(row.CapabilitiesByType, &caps)
		}
		last := row.LastSeen
		out = append(out, ProfileSource{
			Sender: row.Sender, Name: row.Name,
			Flow: len(caps["flow"]) > 0, DNS: len(caps["dns"]) > 0,
			Sampling: row.Sampling, LastSeen: &last,
		})
	}
	return out, nil
}

func profileSampled(sources []ProfileSource) bool {
	for _, src := range sources {
		var v struct {
			Flow *int `json:"flow"`
			DNS  *int `json:"dns"`
		}
		if len(src.Sampling) > 0 && json.Unmarshal(src.Sampling, &v) == nil {
			if (v.Flow != nil && *v.Flow > 1) || (v.DNS != nil && *v.DNS > 1) {
				return true
			}
		}
	}
	return false
}

func profileInterval(from, to time.Time) string {
	w := profileBucketWidth(from, to)
	switch {
	case w < time.Hour:
		return "minute"
	case w < 24*time.Hour:
		return "hour"
	default:
		return "day"
	}
}

func profileBucketWidth(from, to time.Time) time.Duration {
	span := to.Sub(from)
	table := trendSourceTable(span)
	return trendBucketWidth(span, table)
}

// profileSourceInterval 与总览趋势的源表粒度一致：先取源桶，再按目标宽度合并。
func profileSourceInterval(span time.Duration) string {
	switch trendSourceTable(span) {
	case "agg_1h":
		return "1 hour"
	case "agg_1d":
		return "1 day"
	default:
		return "1 minute"
	}
}

// profileFlowConds 为 flow 查询追加统一过滤；args 由调用方持有。
func profileFlowConds(args *[]any, from, to time.Time, sender, dev, peer string, appID int64) string {
	add := func(template string, v any) string {
		*args = append(*args, v)
		return fmt.Sprintf(template, len(*args))
	}
	conds := []string{add("f.ts>=$%d", from), add("f.ts<$%d", to)}
	if sender != "" {
		conds = append(conds, add("f.sender=$%d", sender))
	}
	if dev != "" {
		conds = append(conds, add("f.dev=$%d", dev))
	}
	if peer != "" {
		conds = append(conds, add("f.peer=$%d", peer))
	}
	if appID > 0 {
		conds = append(conds, add("f.app_id=$%d", appID))
	}
	return strings.Join(conds, " AND ")
}

func profileDNSConds(args *[]any, from, to time.Time, sender, qname string) string {
	add := func(template string, v any) string {
		*args = append(*args, v)
		return fmt.Sprintf(template, len(*args))
	}
	conds := []string{add("d.ts>=$%d", from), add("d.ts<$%d", to)}
	if sender != "" {
		conds = append(conds, add("d.sender=$%d", sender))
	}
	if qname != "" {
		conds = append(conds, add("d.qname=$%d", qname))
	}
	return strings.Join(conds, " AND ")
}

func profileSnapshotTable(from, to time.Time) (string, string) {
	return aggTableFor(from, to)
}

func profileSnapshotConds(args *[]any, from, to time.Time, kind, sender, dev, peer string) string {
	add := func(template string, v any) string {
		*args = append(*args, v)
		return fmt.Sprintf(template, len(*args))
	}
	conds := []string{add("bucket>=$%d", from), add("bucket<$%d", to), add("kind=$%d", kind)}
	if sender != "" {
		conds = append(conds, add("sender=$%d", sender))
	}
	if dev != "" {
		conds = append(conds, add("dev=$%d", dev))
	}
	if peer != "" {
		conds = append(conds, add("peer=$%d", peer))
	}
	return strings.Join(conds, " AND ")
}

// profileSnapshotKPI 读取快照 KPI；适用 kind=dev/peer。
func (s *Store) profileSnapshotKPI(ctx context.Context, from, to time.Time, kind, sender, dev, peer string) (ProfileSnapshotKPI, error) {
	table, _ := profileSnapshotTable(from, to)
	args := []any{}
	conds := profileSnapshotConds(&args, from, to, kind, sender, dev, peer)
	var k ProfileSnapshotKPI
	err := s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT
		COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0), COALESCE(sum(bytes_total),0),
		COALESCE(sum(pkts),0), COALESCE(max(conns_max),0),
		COALESCE(max(rate_in_max),0), COALESCE(max(rate_out_max),0), COALESCE(sum(flows),0)
		FROM %s WHERE %s`, table, conds), args...).
		Scan(&k.BytesIn, &k.BytesOut, &k.BytesTotal, &k.Pkts, &k.PeakConns, &k.PeakInBps, &k.PeakOutBps, &k.Flows)
	if err != nil {
		return k, fmt.Errorf("画像快照 KPI: %w", err)
	}
	return k, nil
}

type ProfileSnapshotKPI struct {
	BytesIn, BytesOut, BytesTotal, Pkts, PeakConns, PeakInBps, PeakOutBps, Flows int64
}

// profileSnapshotTrend 读取快照趋势，按与总览一致的 240 点机制合并。
func (s *Store) profileSnapshotTrend(ctx context.Context, from, to time.Time, kind, sender, dev, peer string) ([]ProfilePoint, []ProfilePoint, []ProfilePoint, error) {
	span := to.Sub(from)
	table := trendSourceTable(span)
	args := []any{}
	conds := profileSnapshotConds(&args, from, to, kind, sender, dev, peer)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT bucket,
			COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0), COALESCE(max(conns_max),0)
		FROM %s WHERE %s GROUP BY bucket ORDER BY bucket`, table, conds), args...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	type point struct {
		TS       time.Time
		BytesIn  int64
		BytesOut int64
		Conns    int64
	}
	pts := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.TS, &p.BytesIn, &p.BytesOut, &p.Conns); err != nil {
			return nil, nil, nil, err
		}
		pts = append(pts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, err
	}
	width := trendBucketWidth(span, table)
	merged := []point{}
	index := map[int64]int{}
	for _, p := range pts {
		key := p.TS.Truncate(width).Unix()
		if idx, ok := index[key]; ok {
			merged[idx].BytesIn += p.BytesIn
			merged[idx].BytesOut += p.BytesOut
			if p.Conns > merged[idx].Conns {
				merged[idx].Conns = p.Conns
			}
			continue
		}
		index[key] = len(merged)
		merged = append(merged, point{TS: p.TS.Truncate(width), BytesIn: p.BytesIn, BytesOut: p.BytesOut, Conns: p.Conns})
	}
	bytesIn := make([]ProfilePoint, 0, len(merged))
	bytesOut := make([]ProfilePoint, 0, len(merged))
	conns := make([]ProfilePoint, 0, len(merged))
	for _, p := range merged {
		bytesIn = append(bytesIn, ProfilePoint{TS: p.TS, Value: float64(p.BytesIn)})
		bytesOut = append(bytesOut, ProfilePoint{TS: p.TS, Value: float64(p.BytesOut)})
		conns = append(conns, ProfilePoint{TS: p.TS, Value: float64(p.Conns)})
	}
	return bytesIn, bytesOut, conns, nil
}

// profileFlowKPI 汇总 flow KPI。
type ProfileFlowKPI struct {
	BytesIn, BytesOut, BytesTotal, Pkts, Flows, Devices, Peers, Apps int64
}

func (s *Store) profileFlowKPI(ctx context.Context, where string, args []any) (ProfileFlowKPI, error) {
	var k ProfileFlowKPI
	err := s.pool.QueryRow(ctx, `SELECT
		COALESCE(sum(f.bytes_s2c),0), COALESCE(sum(f.bytes_c2s),0), COALESCE(sum(f.bytes_total),0),
		COALESCE(sum(COALESCE(f.pkts_c2s,0)+COALESCE(f.pkts_s2c,0)),0), count(*),
		count(DISTINCT f.dev), count(DISTINCT f.peer),
		count(DISTINCT f.app_id) FILTER (WHERE f.app_id IS NOT NULL AND f.app_id > 0)
		FROM flow_events f WHERE `+where, args...).
		Scan(&k.BytesIn, &k.BytesOut, &k.BytesTotal, &k.Pkts, &k.Flows, &k.Devices, &k.Peers, &k.Apps)
	if err != nil {
		return k, fmt.Errorf("画像 flow KPI: %w", err)
	}
	return k, nil
}

// profileFlowBucket 保留每个桶的累计值，供应用趋势复用。
type profileFlowBucket struct {
	TS         time.Time
	BytesIn    int64
	BytesOut   int64
	BytesTotal int64
	Pkts       int64
	Flows      int64
}

func (s *Store) profileFlowBuckets(ctx context.Context, where string, args []any, from, to time.Time) ([]profileFlowBucket, error) {
	span := to.Sub(from)
	args = append(args, fmt.Sprintf("%d seconds", int64(profileBucketWidth(from, to).Seconds())))
	args = append(args, profileSourceInterval(span))
	args = append(args, time.Time{})
	bucket := fmt.Sprintf("date_bin($%d::interval, f.ts, $%d)", len(args)-2, len(args))
	sourceBucket := fmt.Sprintf("date_bin($%d::interval, f.ts, $%d)", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s AS bucket,
		COALESCE(sum(f.bytes_s2c),0), COALESCE(sum(f.bytes_c2s),0), COALESCE(sum(f.bytes_total),0),
		COALESCE(sum(COALESCE(f.pkts_c2s,0)+COALESCE(f.pkts_s2c,0)),0), count(*)
		FROM flow_events f WHERE %s AND %s >= $1 GROUP BY bucket ORDER BY bucket`, bucket, where, sourceBucket), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []profileFlowBucket{}
	for rows.Next() {
		var b profileFlowBucket
		if err := rows.Scan(&b.TS, &b.BytesIn, &b.BytesOut, &b.BytesTotal, &b.Pkts, &b.Flows); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func profileFlowSeries(buckets []profileFlowBucket, keys []string) []ProfileSeries {
	series := make([]ProfileSeries, 0, len(keys))
	for _, key := range keys {
		s := ProfileSeries{Key: key, Points: []ProfilePoint{}}
		switch key {
		case "bytes_in":
			s.Label, s.Unit = "下行", "bytes"
		case "bytes_out":
			s.Label, s.Unit = "上行", "bytes"
		case "bytes_total":
			s.Label, s.Unit = "总流量", "bytes"
		case "pkts":
			s.Label, s.Unit = "包数", "count"
		case "flows":
			s.Label, s.Unit = "流数", "count"
		}
		for _, b := range buckets {
			switch key {
			case "bytes_in":
				s.Points = append(s.Points, ProfilePoint{TS: b.TS, Value: float64(b.BytesIn)})
			case "bytes_out":
				s.Points = append(s.Points, ProfilePoint{TS: b.TS, Value: float64(b.BytesOut)})
			case "bytes_total":
				s.Points = append(s.Points, ProfilePoint{TS: b.TS, Value: float64(b.BytesTotal)})
			case "pkts":
				s.Points = append(s.Points, ProfilePoint{TS: b.TS, Value: float64(b.Pkts)})
			case "flows":
				s.Points = append(s.Points, ProfilePoint{TS: b.TS, Value: float64(b.Flows)})
			}
		}
		series = append(series, s)
	}
	return series
}

// profileFlowTrendByGroup 返回按对象/分类拆分的 flow 流量趋势。
// 时间桶先按总览同粒度源桶截取、再合并到目标桶，确保与流量趋势的取点一致。
func (s *Store) profileFlowTrendByGroup(ctx context.Context, where string, args []any, from, to time.Time, group, label string, limit int) ([]ProfileSeries, error) {
	if limit <= 0 {
		limit = 7
	}
	span := to.Sub(from)
	trendArgs := append([]any{}, args...)
	trendArgs = append(trendArgs, fmt.Sprintf("%d seconds", int64(profileBucketWidth(from, to).Seconds())))
	trendArgs = append(trendArgs, profileSourceInterval(span))
	trendArgs = append(trendArgs, time.Time{})
	bucket := fmt.Sprintf("date_bin($%d::interval, f.ts, $%d)", len(trendArgs)-2, len(trendArgs))
	sourceBucket := fmt.Sprintf("date_bin($%d::interval, f.ts, $%d)", len(trendArgs)-1, len(trendArgs))
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s AS bucket, %s AS key, %s AS label,
		COALESCE(sum(f.bytes_total),0)
		FROM flow_events f WHERE %s AND %s >= $1
		GROUP BY 1,2 ORDER BY 1`, bucket, group, label, where, sourceBucket), trendArgs...)
	if err != nil {
		return nil, fmt.Errorf("画像分组趋势: %w", err)
	}
	defer rows.Close()
	type groupedPoint struct {
		ts    time.Time
		key   string
		value int64
	}
	points := []groupedPoint{}
	totals := map[string]int64{}
	labels := map[string]string{}
	for rows.Next() {
		var point groupedPoint
		var name string
		if err := rows.Scan(&point.ts, &point.key, &name, &point.value); err != nil {
			return nil, err
		}
		points = append(points, point)
		totals[point.key] += point.value
		if name != "" {
			labels[point.key] = name
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(totals))
	for key := range totals {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if totals[keys[i]] == totals[keys[j]] {
			return keys[i] < keys[j]
		}
		return totals[keys[i]] > totals[keys[j]]
	})
	if len(keys) > limit {
		keys = keys[:limit]
	}
	topIndex := make(map[string]int, len(keys))
	series := make([]ProfileSeries, 0, len(keys)+1)
	for i, key := range keys {
		topIndex[key] = i
		name := labels[key]
		if name == "" {
			name = key
		}
		series = append(series, ProfileSeries{Key: key, Label: name, Unit: "bytes", Points: []ProfilePoint{}})
	}
	other := map[time.Time]int64{}
	for _, point := range points {
		if idx, ok := topIndex[point.key]; ok {
			series[idx].Points = append(series[idx].Points, ProfilePoint{TS: point.ts, Value: float64(point.value)})
			continue
		}
		other[point.ts] += point.value
	}
	if len(other) > 0 {
		times := make([]time.Time, 0, len(other))
		for ts := range other {
			times = append(times, ts)
		}
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		otherSeries := ProfileSeries{Key: "other", Label: "其他", Unit: "bytes", Points: make([]ProfilePoint, 0, len(times))}
		for _, ts := range times {
			otherSeries.Points = append(otherSeries.Points, ProfilePoint{TS: ts, Value: float64(other[ts])})
		}
		series = append(series, otherSeries)
	}
	return series, nil
}

// profileComposition 查询 TopN + 其他；topWhere/totalWhere 用于“未识别计入其他”的口径。
func (s *Store) profileComposition(ctx context.Context, topWhere, totalWhere string, args []any, group, label string, limit int, withOther bool, total int64) ([]ProfileRow, error) {
	topArgs := append([]any{}, args...)
	topArgs = append(topArgs, limit)
	sql := fmt.Sprintf(`SELECT %s AS key, %s AS label,
		COALESCE(sum(f.bytes_total),0), COALESCE(sum(f.bytes_s2c),0), COALESCE(sum(f.bytes_c2s),0), count(*)
		FROM flow_events f WHERE %s GROUP BY %s ORDER BY 3 DESC, 2 LIMIT $%d`, group, label, topWhere, group, len(topArgs))
	rows, err := s.pool.Query(ctx, sql, topArgs...)
	if err != nil {
		return nil, fmt.Errorf("画像构成查询: %w", err)
	}
	defer rows.Close()
	out := []ProfileRow{}
	var sum float64
	for rows.Next() {
		var r ProfileRow
		var bytes, in, outBytes int64
		var flows int64
		if err := rows.Scan(&r.Key, &r.Label, &bytes, &in, &outBytes, &flows); err != nil {
			return nil, err
		}
		r.Value, r.In, r.Out, r.Flows = float64(bytes), float64(in), float64(outBytes), float64(flows)
		sum += r.Value
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !withOther {
		return out, nil
	}
	// 调用方已有对象 flow 合计时直接复用，避免为“其他”再扫一遍 flow。
	if total <= 0 {
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(f.bytes_total),0) FROM flow_events f WHERE `+totalWhere, args...).Scan(&total); err != nil {
			return nil, fmt.Errorf("画像构成合计: %w", err)
		}
	}
	if rest := float64(total) - sum; rest > 0 {
		out = append(out, ProfileRow{Key: "__other", Label: "其他（含未识别/长尾）", Value: rest, Other: true})
	}
	return out, nil
}

func (s *Store) profileDNSKPI(ctx context.Context, where string, args []any) (ProfileDNSKPI, error) {
	var k ProfileDNSKPI
	err := s.pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE d.direction='query'),
		count(*) FILTER (WHERE d.direction='response'),
		count(*) FILTER (WHERE d.direction='response' AND d.status='ok'),
		count(*) FILTER (WHERE d.direction='response' AND d.status='nxdomain'),
		count(*) FILTER (WHERE d.direction='response' AND d.status='timeout'),
		count(DISTINCT d.dev),
		count(DISTINCT d.peer),
		count(DISTINCT d.a) FILTER (WHERE d.direction='response' AND COALESCE(d.a,'')<>''),
		COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY d.elapsed_ms) FILTER (WHERE d.direction='response' AND d.status<>'timeout' AND d.elapsed_ms IS NOT NULL),0),
		COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY d.elapsed_ms) FILTER (WHERE d.direction='response' AND d.status<>'timeout' AND d.elapsed_ms IS NOT NULL),0),
		count(*) FILTER (WHERE d.direction='response' AND d.status<>'timeout' AND d.elapsed_ms IS NOT NULL),
		count(*) FILTER (WHERE COALESCE(d.direction,'')='')
		FROM dns_events d WHERE `+where, args...).
		Scan(&k.Queries, &k.Responses, &k.OK, &k.NXDomain, &k.Timeouts, &k.Devices, &k.Upstreams, &k.AnswerIPs, &k.P50MS, &k.P95MS, &k.LatencySamples, &k.Legacy)
	if err != nil {
		return k, fmt.Errorf("DNS KPI: %w", err)
	}
	return k, nil
}

type ProfileDNSKPI struct {
	Queries, Responses, OK, NXDomain, Timeouts, Devices, Upstreams, AnswerIPs, Legacy, LatencySamples int64
	P50MS, P95MS                                                                                      float64
}

type profileDNSBucket struct {
	TS        time.Time
	Queries   int64
	Responses int64
	OK        int64
	Timeout   int64
	NXDomain  int64
	P95MS     float64
}

func (s *Store) profileDNSBuckets(ctx context.Context, where string, args []any, from, to time.Time) ([]profileDNSBucket, error) {
	span := to.Sub(from)
	args = append(args, fmt.Sprintf("%d seconds", int64(profileBucketWidth(from, to).Seconds())))
	args = append(args, profileSourceInterval(span))
	args = append(args, time.Time{})
	bucket := fmt.Sprintf("date_bin($%d::interval, d.ts, $%d)", len(args)-2, len(args))
	sourceBucket := fmt.Sprintf("date_bin($%d::interval, d.ts, $%d)", len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s AS bucket,
			count(*) FILTER (WHERE d.direction='query'),
			count(*) FILTER (WHERE d.direction='response'),
			count(*) FILTER (WHERE d.direction='response' AND d.status='ok'),
			count(*) FILTER (WHERE d.direction='response' AND d.status='timeout'),
			count(*) FILTER (WHERE d.direction='response' AND d.status='nxdomain'),
			COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY d.elapsed_ms)
				FILTER (WHERE d.direction='response' AND d.status<>'timeout' AND d.elapsed_ms IS NOT NULL),0)
		FROM dns_events d WHERE %s AND %s >= $1 GROUP BY bucket ORDER BY bucket`, bucket, where, sourceBucket), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []profileDNSBucket{}
	for rows.Next() {
		var b profileDNSBucket
		if err := rows.Scan(&b.TS, &b.Queries, &b.Responses, &b.OK, &b.Timeout, &b.NXDomain, &b.P95MS); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func profileRate(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) * 100 / float64(total)
}

// ------------------------------------------------------------------ 通用小工具

func normalizeProvince(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	base := s
	for _, suffix := range []string{"特别行政区", "维吾尔自治区", "壮族自治区", "回族自治区", "自治区", "省", "市", "区"} {
		if strings.HasSuffix(base, suffix) {
			base = strings.TrimSuffix(base, suffix)
			break
		}
	}
	if full, ok := provinceFull[base]; ok {
		return full
	}
	return s
}

var provinceFull = map[string]string{
	"北京": "北京市", "天津": "天津市", "上海": "上海市", "重庆": "重庆市",
	"河北": "河北省", "山西": "山西省", "辽宁": "辽宁省", "吉林": "吉林省", "黑龙江": "黑龙江省",
	"江苏": "江苏省", "浙江": "浙江省", "安徽": "安徽省", "福建": "福建省", "江西": "江西省",
	"山东": "山东省", "河南": "河南省", "湖北": "湖北省", "湖南": "湖南省", "广东": "广东省",
	"海南": "海南省", "四川": "四川省", "贵州": "贵州省", "云南": "云南省", "陕西": "陕西省",
	"甘肃": "甘肃省", "青海": "青海省", "台湾": "台湾省",
	"内蒙古": "内蒙古自治区", "广西": "广西壮族自治区", "西藏": "西藏自治区",
	"宁夏": "宁夏回族自治区", "新疆": "新疆维吾尔自治区",
	"香港": "香港特别行政区", "澳门": "澳门特别行政区",
}

func normalizeChinaCountry(country string) string {
	c := strings.TrimSpace(country)
	if c == "" {
		return ""
	}
	if c == "中国" || strings.EqualFold(c, "China") || strings.EqualFold(c, "CN") || strings.HasPrefix(c, "中国") {
		return "中国"
	}
	return c
}

func profileIsChina(country, iso string) bool {
	if strings.EqualFold(strings.TrimSpace(iso), "CN") || strings.EqualFold(strings.TrimSpace(iso), "CHN") {
		return true
	}
	return normalizeChinaCountry(country) == "中国"
}

var unusableGeo = map[string]bool{
	"局域网": true, "IANA": true, "IANA特殊地址": true, "保留地址": true,
	"亚太地区": true, "北美地区": true, "欧洲地区": true, "非洲地区": true, "南美地区": true,
	"大洋洲": true, "其他": true, "-": true,
}

func profileGeoUsable(country, iso string) bool {
	if strings.TrimSpace(iso) != "" {
		return true
	}
	c := strings.TrimSpace(country)
	if c == "" {
		return false
	}
	return !unusableGeo[c]
}

// profileIsPublicIP 排除内网、回环、链路本地、组播、未指定与 CGNAT。
func profileIsPublicIP(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return false
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 CGNAT
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return false
		}
	}
	return true
}

func profileAddTop(m map[string]*ProfileGeoTop, key, label string, bytes, flows, queries int64) {
	if key == "" {
		return
	}
	t, ok := m[key]
	if !ok {
		t = &ProfileGeoTop{Key: key, Label: label}
		m[key] = t
	}
	t.Bytes += bytes
	t.Flows += flows
	t.Queries += queries
}

func profileGeoRowTop(m map[string]*ProfileGeoTop, metric string) []ProfileGeoTop {
	if len(m) == 0 {
		return nil
	}
	out := make([]ProfileGeoTop, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		var a, b int64
		switch metric {
		case "flows":
			a, b = out[i].Flows, out[j].Flows
		case "queries":
			a, b = out[i].Queries, out[j].Queries
		default:
			a, b = out[i].Bytes, out[j].Bytes
		}
		if a == b {
			return out[i].Key < out[j].Key
		}
		return a > b
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func profileTimePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

var _ = sql.ErrNoRows
var _ = pgx.ErrNoRows

// ------------------------------------------------------------------ 设备画像

func (s *Store) loadDeviceProfile(ctx context.Context, dev, sender string, from, to time.Time, flowAvailable bool, out *ProfileResponse) error {
	out.TypeLabel = "内网设备画像"
	out.Title = dev
	out.Subtitle = "单设备流量、应用与对端"

	var hostname, mac, bridge, vendor sql.NullString
	var vlan, ipver, inblacklist, online, live, conns sql.NullInt64
	var last, first sql.NullTime
	args := []any{dev}
	where := "dev=$1"
	if sender != "" {
		args = append(args, sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	err := s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT hostname, mac, bridge, vendor, vlan, ipver, inblacklist, online_ms, live, conns, last_ts, first_seen
		FROM device_assets WHERE %s ORDER BY last_ts DESC LIMIT 1`, where), args...).
		Scan(&hostname, &mac, &bridge, &vendor, &vlan, &ipver, &inblacklist, &online, &live, &conns, &last, &first)
	if err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("设备资产: %w", err)
	}
	if err == nil {
		facts := &ProfileDeviceFacts{
			Hostname: hostname.String, MAC: mac.String, Bridge: bridge.String, Vendor: vendor.String,
			VLAN: nullIntPtr(vlan), IPVersion: nullIntPtr(ipver), InBlacklist: nullIntPtr(inblacklist),
			OnlineMS: nullInt64Ptr(online), Live: nullIntPtr(live), Conns: nullInt64Ptr(conns),
			LastSeen: nullTimePtr(last), FirstSeen: nullTimePtr(first),
		}
		out.Identity.Device = facts
		out.Identity.LastSeen = facts.LastSeen
		out.Identity.FirstSeen = facts.FirstSeen
		if hostname.Valid && hostname.String != "" {
			out.Subtitle = hostname.String
		}
	}

	k, err := s.profileSnapshotKPI(ctx, from, to, "dev", sender, dev, "")
	if err != nil {
		return err
	}
	out.KPI = []ProfileKPI{
		{Key: "bytes_total", Label: "总流量", Value: float64(k.BytesTotal), Unit: "bytes", Hint: "本时间范围内的总流量", Source: "ip 快照"},
		{Key: "bytes_in", Label: "下行", Value: float64(k.BytesIn), Unit: "bytes", Hint: "发往该设备的流量", Source: "ip 快照"},
		{Key: "bytes_out", Label: "上行", Value: float64(k.BytesOut), Unit: "bytes", Hint: "从该设备发出的流量", Source: "ip 快照"},
		{Key: "peak_in_bps", Label: "峰值下行", Value: float64(k.PeakInBps), Unit: "rate", Hint: "下行速度在窗口内的最高值", Source: "ip 快照"},
	}
	if out.Identity.Device != nil {
		state := "离线"
		if out.Identity.Device.Live != nil && *out.Identity.Device.Live == 1 {
			state = "在线"
		}
		out.KPI = append(out.KPI, ProfileKPI{Key: "online", Label: "在线状态", Text: state, Unit: "text", Hint: "设备最近一次上报的在线状态", Source: "device_assets"})
	} else {
		out.KPI = append(out.KPI, ProfileKPI{Key: "online", Label: "在线 / 最后快照", Text: "—", Unit: "text", Missing: true, Source: "device_assets"})
	}

	bin, bout, bconns, err := s.profileSnapshotTrend(ctx, from, to, "dev", sender, dev, "")
	if err != nil {
		return err
	}
	series := []ProfileSeries{
		{Key: "bytes_in", Label: "下行", Unit: "bytes", Points: bin},
		{Key: "bytes_out", Label: "上行", Unit: "bytes", Points: bout},
		{Key: "conns", Label: "连接数", Unit: "count", Axis: 1, Points: bconns},
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-trend", Title: "上下行流量与连接数趋势", Hint: "ip 快照 · 按服务端桶",
		Detail: "设备 KPI/趋势来自 ip 快照累计 counters；连接数使用右轴，不把计数与字节放在同一轴上。",
		Source: "ip 快照", Type: "trend", Span: "full", Series: series,
	})
	if !flowAvailable {
		return nil
	}

	args = nil
	where = profileFlowConds(&args, from, to, sender, dev, "", 0)
	appTrend, err := s.profileFlowTrendByGroup(ctx, where, args, from, to,
		"COALESCE(f.app_id,0)",
		"COALESCE(NULLIF(MAX(f.app_name_zh),''), NULLIF(MAX(f.app_name),''), CASE WHEN COALESCE(MAX(f.app_id),0)>0 THEN '应用 #'||MAX(f.app_id)::text ELSE '未识别' END)", 7)
	if err != nil {
		return err
	}
	categoryTrend, err := s.profileFlowTrendByGroup(ctx, where, args, from, to,
		"COALESCE(NULLIF(f.app_category,''),'未知流量')",
		"COALESCE(NULLIF(MAX(f.app_category),''),'未知流量')", 7)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections,
		ProfileSection{
			Key: "device-app-trend", Title: "应用趋势", Hint: "flow 样本 · Top 应用",
			Detail: "按应用汇总的流量趋势；Top 7 应用 + 其他，取点与流量趋势一致。",
			Source: "flow 日志", Type: "trend", Span: "half", Unit: "bytes", Series: appTrend,
		},
		ProfileSection{
			Key: "device-category-trend", Title: "应用分类趋势", Hint: "flow 样本 · 应用分类",
			Detail: "按应用分类汇总的流量趋势；Top 7 分类 + 其他，取点与流量趋势一致。",
			Source: "flow 日志", Type: "trend", Span: "half", Unit: "bytes", Series: categoryTrend,
		},
	)
	topWhere := where + " AND f.app_id IS NOT NULL AND f.app_id > 0"
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-apps", Title: "应用构成", Hint: "flow 样本 · 分母=设备 flow 对象合计",
		Detail: "TopN 应用按 flow bytes_total 排序；其他包含未识别应用和长尾。分母是该设备窗口内全部 flow，不是 TopN 之和。",
		Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half",
	})
	rows, err := s.profileComposition(ctx, topWhere, where, args, "f.app_id",
		"COALESCE(NULLIF(max(f.app_name_zh),''), NULLIF(max(f.app_name),''), '应用 #'||f.app_id::text)", 10, true, 0)
	if err != nil {
		return err
	}
	out.Sections[len(out.Sections)-1].Rows = rows

	domainRows, err := s.profileComposition(ctx, where, where, args,
		"COALESCE(NULLIF(f.domain,''), NULLIF(f.sni,''), NULLIF(f.host,''), '__none')",
		"COALESCE(NULLIF(MAX(f.domain),''), NULLIF(MAX(f.sni),''), NULLIF(MAX(f.host),''), '未识别')", 10, true, 0)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-domains", Title: "域名构成", Hint: "flow 样本 · domain/sni/host",
		Detail: "按 flow bytes_total 排序的关联域名；其他包含未识别和长尾。",
		Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: domainRows,
	})

	// 设备画像独有：应用流量 × 会话时长散点；时长只取 dur_ms>0 的样本。
	durWhere := where + " AND f.app_id IS NOT NULL AND f.app_id > 0"
	var totalFlows, durFlows int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE f.dur_ms>0) FROM flow_events f WHERE `+where, args...).Scan(&totalFlows, &durFlows); err != nil {
		return fmt.Errorf("设备时长覆盖: %w", err)
	}
	scatterRows := []ProfileScatterRow{}
	if durFlows > 0 {
		scatterQuery, err := s.pool.Query(ctx, `SELECT f.app_id,
				COALESCE(NULLIF(max(f.app_name_zh),''), NULLIF(max(f.app_name),''), '应用 #'||f.app_id::text),
				COALESCE(max(f.app_category),''),
				COALESCE(sum(f.bytes_total),0),
				COALESCE(sum(CASE WHEN f.dur_ms>0 THEN f.dur_ms ELSE 0 END),0),
				count(*)
			FROM flow_events f WHERE `+durWhere+` GROUP BY f.app_id ORDER BY 4 DESC, 1 LIMIT 30`, args...)
		if err != nil {
			return fmt.Errorf("设备应用散点: %w", err)
		}
		for scatterQuery.Next() {
			var r ProfileScatterRow
			var bytes, duration, flows int64
			if err := scatterQuery.Scan(&r.Key, &r.Label, &r.Category, &bytes, &duration, &flows); err != nil {
				scatterQuery.Close()
				return err
			}
			r.Bytes, r.Duration, r.Flows = float64(bytes), float64(duration), float64(flows)
			scatterRows = append(scatterRows, r)
		}
		if err := scatterQuery.Err(); err != nil {
			scatterQuery.Close()
			return err
		}
		scatterQuery.Close()
	}
	coverage := 0.0
	if totalFlows > 0 {
		coverage = float64(durFlows) / float64(totalFlows)
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-app-duration", Title: "应用流量 × 会话时长", Hint: "流量×时长",
		Detail: "X=应用 flow 流量，Y=该应用会话时长合计（flow.dur_ms，只有 dur_ms>0 的流进入 Y），气泡=流数，颜色=应用分类。不是真实活跃使用时间。",
		Source: "flow 日志", Type: "scatter", Span: "half",
		Scatter: &ProfileScatter{
			XUnit: "bytes", YUnit: "duration_ms", Rows: scatterRows,
			DurationCoverage: coverage, DurationFlows: durFlows, TotalFlows: totalFlows,
		},
	})

	peerRows, err := s.profileComposition(ctx, where, where, args, "f.peer",
		"COALESCE(NULLIF(MAX(f.peer),''),'未识别')", 10, true, 0)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-peers", Title: "对端构成", Hint: "flow 样本 · 对端 IP",
		Detail: "按 flow bytes_total 排序的远端 IP；其他包含未识别与长尾，内网/无地理对端也计入本构成，地理图另做公网与地理筛选。",
		Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: peerRows,
	})
	protocolRows, err := s.profileComposition(ctx, where, where, args, "COALESCE(f.proto,-1)",
		"COALESCE(MAX(CASE f.proto WHEN 6 THEN 'TCP' WHEN 17 THEN 'UDP' WHEN 1 THEN 'ICMP' WHEN 58 THEN 'ICMPv6' WHEN 0 THEN '未知' ELSE f.proto::text END),'未知')", 10, true, 0)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-protocols", Title: "协议构成", Hint: "flow 样本 · TCP/UDP/ICMP",
		Detail: "按 flow bytes_total 排序的传输协议；其他包含未知协议。",
		Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: protocolRows,
	})
	portRows, err := s.profileComposition(ctx, where, where, args, "COALESCE(f.dport,0)",
		"':'||MAX(COALESCE(f.dport,0))::text", 10, true, 0)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-ports", Title: "目的端口构成", Hint: "flow 样本 · dport",
		Detail: "按 flow bytes_total 排序的目的端口；其他包含未识别和长尾。",
		Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: portRows,
	})
	geo, err := s.profileFlowGeo(ctx, where, args)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "device-geo", Title: "对端地理分布", Hint: "flow 对端 + peer_geo · 仅公网且有地理",
		Detail: "进入地图的对象是当前窗口内有 flow 的对端，地理归属取 peer_geo 当前最新态；内网和非公网 IP 不进入地图。颜色默认=流量，可切流数。",
		Source: "flow 日志 + peer_geo", Type: "map", Span: "full", Geo: &geo,
	})
	return nil
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nullTimePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

// ------------------------------------------------------------------ 应用画像

func (s *Store) loadAppProfile(ctx context.Context, idText, sender string, from, to time.Time, flowAvailable bool, out *ProfileResponse) error {
	appID, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || appID <= 0 {
		return fmt.Errorf("应用 ID 非法")
	}
	out.TypeLabel = "应用画像"
	out.Title = fmt.Sprintf("应用 #%d", appID)

	var name, nameZh, category sql.NullString
	var first, last sql.NullTime
	err = s.pool.QueryRow(ctx, `SELECT name, name_zh, category, first_seen, last_seen FROM apps WHERE app_id=$1`, appID).
		Scan(&name, &nameZh, &category, &first, &last)
	if err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("应用元数据: %w", err)
	}
	if err == nil {
		if nameZh.String != "" {
			out.Title = nameZh.String
		} else if name.String != "" {
			out.Title = name.String
		}
		out.Subtitle = "App ID " + idText
		if nameZh.String != "" && name.String != "" && name.String != nameZh.String {
			out.Subtitle = name.String + " · App ID " + idText
		}
		out.Identity.Category = category.String
		out.Identity.FirstSeen = nullTimePtr(first)
		out.Identity.LastSeen = nullTimePtr(last)
	} else {
		out.Subtitle = "App ID " + idText
	}
	appIDVal := appID
	out.Identity.AppID = &appIDVal
	out.Identity.Category = category.String

	args := []any{}
	where := profileFlowConds(&args, from, to, sender, "", "", appID)
	k, err := s.profileFlowKPI(ctx, where, args)
	if err != nil {
		return err
	}
	if nameZh.String == "" && k.Flows > 0 {
		var latestName, latestZh, latestCategory sql.NullString
		_ = s.pool.QueryRow(ctx, `SELECT app_name, app_name_zh, app_category
			FROM flow_events WHERE app_id=$1 ORDER BY ts DESC LIMIT 1`, appID).Scan(&latestName, &latestZh, &latestCategory)
		if latestZh.String != "" {
			out.Title = latestZh.String
		} else if latestName.String != "" {
			out.Title = latestName.String
		}
		if latestCategory.String != "" && out.Identity.Category == "" {
			out.Identity.Category = latestCategory.String
		}
	}
	out.KPI = []ProfileKPI{
		{Key: "bytes_total", Label: "总流量", Value: float64(k.BytesTotal), Unit: "bytes", Hint: "本时间范围内该应用的总流量", Source: "flow 日志", Missing: !flowAvailable},
		{Key: "bytes_in", Label: "下行", Value: float64(k.BytesIn), Unit: "bytes", Hint: "从网络发往该应用的流量", Source: "flow 日志", Missing: !flowAvailable},
		{Key: "bytes_out", Label: "上行", Value: float64(k.BytesOut), Unit: "bytes", Hint: "从该应用发往网络的流量", Source: "flow 日志", Missing: !flowAvailable},
		{Key: "devices", Label: "关联设备", Value: float64(k.Devices), Unit: "count", Hint: "使用过该应用的设备数", Source: "flow 日志", Missing: !flowAvailable},
		{Key: "peers", Label: "关联对端", Value: float64(k.Peers), Unit: "count", Hint: "该应用连接过的对端数量", Source: "flow 日志", Missing: !flowAvailable},
	}
	if !flowAvailable {
		for i := range out.KPI {
			out.KPI[i].Missing = true
		}
		return nil
	}

	buckets, err := s.profileFlowBuckets(ctx, where, args, from, to)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections,
		ProfileSection{
			Key: "app-trend-bytes", Title: "应用流量趋势", Hint: "flow 样本",
			Detail: "按服务端时间桶汇总该应用的下行与上行流量。",
			Source: "flow 日志", Type: "trend", Span: "half",
			Series: profileFlowSeries(buckets, []string{"bytes_in", "bytes_out"}),
		},
		ProfileSection{
			Key: "app-trend-packets", Title: "应用包数与流数趋势", Hint: "flow 样本",
			Detail: "包数来自 pkts_c2s+pkts_s2c，流数是 flow 记录数；二者都是计数口径。",
			Source: "flow 日志", Type: "trend", Span: "half",
			Series: profileFlowSeries(buckets, []string{"pkts", "flows"}),
		},
	)

	addComposition := func(key, title, hint, group, label, topWhere string, withOther bool) error {
		rows, err := s.profileComposition(ctx, topWhere, where, args, group, label, 10, withOther, k.BytesTotal)
		if err != nil {
			return err
		}
		out.Sections = append(out.Sections, ProfileSection{
			Key: key, Title: title, Hint: hint, Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: rows,
		})
		return nil
	}
	if err := addComposition("app-domains", "关联域名", "flow 样本 · domain/sni/host", "COALESCE(NULLIF(f.domain,''), NULLIF(f.sni,''), NULLIF(f.host,''), '__none')",
		"COALESCE(NULLIF(MAX(f.domain),''), NULLIF(MAX(f.sni),''), NULLIF(MAX(f.host),''), '未识别')", where, true); err != nil {
		return err
	}
	if err := addComposition("app-peers", "对端设备", "flow 样本 · 对端 IP", "f.peer", "COALESCE(NULLIF(MAX(f.peer),''),'未识别')", where, true); err != nil {
		return err
	}
	if err := addComposition("app-protocols", "协议构成", "flow 样本 · TCP/UDP/ICMP", "COALESCE(f.proto,-1)", "COALESCE(MAX(CASE f.proto WHEN 6 THEN 'TCP' WHEN 17 THEN 'UDP' WHEN 1 THEN 'ICMP' WHEN 58 THEN 'ICMPv6' WHEN 0 THEN '未知' ELSE f.proto::text END),'未知')", where, true); err != nil {
		return err
	}
	if err := addComposition("app-ports", "目的端口构成", "flow 样本 · dport", "COALESCE(f.dport,0)", "':'||MAX(COALESCE(f.dport,0))::text", where, true); err != nil {
		return err
	}
	if err := addComposition("app-devices", "关联内网设备", "flow 样本 · 内网 IP", "f.dev", "COALESCE(NULLIF(MAX(f.dev),''),'未识别')", where, true); err != nil {
		return err
	}
	geo, err := s.profileFlowGeo(ctx, where, args)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "app-geo", Title: "对端地理分布", Hint: "flow 对端 + peer_geo · 仅公网且有地理",
		Detail: "应用 flow 的对端地理分布；地图只使用当前窗口内出现的公网对端，并使用 peer_geo 当前最新地理归属。",
		Source: "flow 日志 + peer_geo", Type: "map", Span: "full", Geo: &geo,
	})
	return nil
}

func senderClause(sender string) string {
	if sender == "" {
		return ""
	}
	return " AND sender=$2"
}

func senderArgs(sender string) []any {
	if sender == "" {
		return nil
	}
	return []any{sender}
}

// ------------------------------------------------------------------ 对端画像

func (s *Store) loadPeerProfile(ctx context.Context, peer, sender string, from, to time.Time, flowAvailable bool, out *ProfileResponse) error {
	out.TypeLabel = "对端画像"
	out.Title = peer
	out.Subtitle = "远端 IP 的流量、来源设备与应用"

	var country, province, city, district, isp, iso, source sql.NullString
	var last sql.NullTime
	args := []any{peer}
	where := "peer=$1"
	if sender != "" {
		args = append(args, sender)
		where += fmt.Sprintf(" AND sender=$%d", len(args))
	}
	err := s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT country, province, city, district, isp, geo_iso, geo_source, last_ts
		FROM peer_geo WHERE %s ORDER BY last_ts DESC LIMIT 1`, where), args...).
		Scan(&country, &province, &city, &district, &isp, &iso, &source, &last)
	if err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("对端地理: %w", err)
	}
	if err == nil {
		geo := &ProfileGeoFacts{
			Country: normalizeChinaCountry(country.String), Province: normalizeProvince(province.String),
			City: city.String, District: district.String, ISP: isp.String,
			GeoISO: iso.String, GeoSource: source.String, LastSeen: nullTimePtr(last),
		}
		// IANA/局域网等是数据源的占位分类，不是可展示的归属地；位置卡不能把它们当成国家。
		if !profileGeoUsable(geo.Country, geo.GeoISO) {
			geo.Country, geo.Province, geo.City, geo.District = "", "", "", ""
		}
		out.Identity.Geo = geo
		parts := []string{}
		for _, v := range []string{geo.Country, geo.Province, geo.City, geo.ISP} {
			if v != "" {
				parts = append(parts, v)
			}
		}
		if len(parts) > 0 {
			out.Subtitle = strings.Join(parts, " · ")
		}
	}

	k, err := s.profileSnapshotKPI(ctx, from, to, "peer", sender, "", peer)
	if err != nil {
		return err
	}
	out.KPI = []ProfileKPI{
		{Key: "bytes_total", Label: "总流量", Value: float64(k.BytesTotal), Unit: "bytes", Hint: "本时间范围内与该对端的总流量", Source: "peer 快照"},
		{Key: "bytes_in", Label: "下行", Value: float64(k.BytesIn), Unit: "bytes", Hint: "从该对端进入内网的流量", Source: "peer 快照"},
		{Key: "bytes_out", Label: "上行", Value: float64(k.BytesOut), Unit: "bytes", Hint: "从内网发往该对端的流量", Source: "peer 快照"},
	}
	args = nil
	where = profileFlowConds(&args, from, to, sender, "", peer, 0)
	fk, err := s.profileFlowKPI(ctx, where, args)
	if err != nil {
		return err
	}
	out.KPI = append(out.KPI,
		ProfileKPI{Key: "devices", Label: "来源设备", Value: float64(fk.Devices), Unit: "count", Hint: "与该对端通信过的内网设备数", Source: "flow 日志", Missing: !flowAvailable},
		ProfileKPI{Key: "apps", Label: "关联应用", Value: float64(fk.Apps), Unit: "count", Hint: "与该对端通信过的应用数", Source: "flow 日志", Missing: !flowAvailable},
	)

	bin, bout, bconns, err := s.profileSnapshotTrend(ctx, from, to, "peer", sender, "", peer)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "peer-trend", Title: "对端流量趋势", Hint: "peer 快照 · 按服务端桶",
		Detail: "对端 KPI/趋势来自 peer 快照；流数/来源设备/应用构成需要 flow，flow 关闭时只保留快照部分。",
		Source: "peer 快照", Type: "trend", Span: "full",
		Series: []ProfileSeries{
			{Key: "bytes_in", Label: "下行", Unit: "bytes", Points: bin},
			{Key: "bytes_out", Label: "上行", Unit: "bytes", Points: bout},
			{Key: "conns", Label: "连接数", Unit: "count", Axis: 1, Points: bconns},
		},
	})
	if !flowAvailable {
		return nil
	}
	args = nil
	where = profileFlowConds(&args, from, to, sender, "", peer, 0)
	addComposition := func(key, title, hint, group, label, topWhere string, withOther bool) error {
		rows, err := s.profileComposition(ctx, topWhere, where, args, group, label, 10, withOther, fk.BytesTotal)
		if err != nil {
			return err
		}
		out.Sections = append(out.Sections, ProfileSection{
			Key: key, Title: title, Hint: hint, Source: "flow 日志", Unit: "bytes", Type: "composition", Span: "half", Rows: rows,
		})
		return nil
	}
	if err := addComposition("peer-devices", "来源设备", "flow 样本 · TopN + 其他", "f.dev", "COALESCE(NULLIF(f.dev,''),'未识别')", where, true); err != nil {
		return err
	}
	if err := addComposition("peer-apps", "关联应用", "flow 样本 · TopN + 其他", "f.app_id",
		"COALESCE(NULLIF(MAX(f.app_name_zh),''), NULLIF(MAX(f.app_name),''), '应用 #'||COALESCE(f.app_id,0)::text)", where+" AND f.app_id IS NOT NULL AND f.app_id > 0", true); err != nil {
		return err
	}
	if err := addComposition("peer-protocols", "协议构成", "flow 样本 · TCP/UDP/ICMP", "COALESCE(f.proto,-1)", "COALESCE(MAX(CASE f.proto WHEN 6 THEN 'TCP' WHEN 17 THEN 'UDP' WHEN 1 THEN 'ICMP' WHEN 58 THEN 'ICMPv6' WHEN 0 THEN '未知' ELSE f.proto::text END),'未知')", where, true); err != nil {
		return err
	}
	if err := addComposition("peer-ports", "目的端口 TopN", "flow 样本 · dport", "COALESCE(f.dport,0)", "':'||MAX(COALESCE(f.dport,0))::text", where, true); err != nil {
		return err
	}
	return nil
}

// ------------------------------------------------------------------ 待实现：域名画像与地图聚合

// ------------------------------------------------------------------ 域名画像

func (s *Store) loadDomainProfile(ctx context.Context, qname, sender string, from, to time.Time, dnsAvailable bool, out *ProfileResponse) error {
	out.TypeLabel = "域名画像"
	out.Title = qname
	out.Subtitle = "DNS 解析与应答 IP"

	var appID sql.NullInt64
	var appName sql.NullString
	var first, last sql.NullTime
	err := s.pool.QueryRow(ctx, `SELECT app_id, app_name, first_seen, last_seen FROM domains WHERE domain=$1`, qname).
		Scan(&appID, &appName, &first, &last)
	if err != nil && err != pgx.ErrNoRows {
		return fmt.Errorf("域名元数据: %w", err)
	}
	if err == nil {
		if appID.Valid && appID.Int64 > 0 {
			id := appID.Int64
			out.Identity.AppID = &id
		}
		out.Identity.FirstSeen = nullTimePtr(first)
		out.Identity.LastSeen = nullTimePtr(last)
		if out.Identity.AppID != nil && appName.String != "" && !strings.EqualFold(appName.String, "unknown") {
			out.Subtitle = "关联应用 " + appName.String
		}
	}
	if out.Identity.AppID != nil {
		var name sql.NullString
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(name_zh,''), name) FROM apps WHERE app_id=$1`, *out.Identity.AppID).Scan(&name); err == nil && name.String != "" {
			out.Subtitle = "关联应用 " + name.String
		}
	}

	args := []any{}
	where := profileDNSConds(&args, from, to, sender, qname)
	k, err := s.profileDNSKPI(ctx, where, args)
	if err != nil {
		return err
	}
	out.KPI = []ProfileKPI{
		{Key: "queries", Label: "查询次数", Value: float64(k.Queries), Unit: "count", Hint: "本时间范围内的域名查询次数", Source: "DNS 日志", Missing: !dnsAvailable},
		{Key: "responses", Label: "应答次数", Value: float64(k.Responses), Unit: "count", Hint: "收到的域名解析应答次数", Source: "DNS 日志", Missing: !dnsAvailable},
		{Key: "answer_rate", Label: "解析成功率", Value: profileRate(k.OK, k.Responses), Unit: "percent", Hint: "收到的应答中成功解析的比例", Source: "DNS 日志", Missing: !dnsAvailable || k.Responses == 0},
		{Key: "nxdomain_rate", Label: "域名未找到", Value: profileRate(k.NXDomain, k.Responses), Unit: "percent", Hint: "应答中域名不存在的比例", Source: "DNS 日志", Missing: !dnsAvailable || k.Responses == 0},
		{Key: "p95", Label: "解析延迟", Value: k.P95MS, Unit: "duration", Hint: "95% 的解析请求快于该响应时间", Source: "DNS 日志", Missing: !dnsAvailable || k.LatencySamples == 0},
	}
	if k.Legacy > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("窗口内有 %d 条缺少方向的旧 DNS 记录，未计入查询、应答和质量指标。", k.Legacy))
	}
	if !dnsAvailable {
		return nil
	}

	buckets, err := s.profileDNSBuckets(ctx, where, args, from, to)
	if err != nil {
		return err
	}
	queryPts := make([]ProfilePoint, 0, len(buckets))
	for _, b := range buckets {
		queryPts = append(queryPts, ProfilePoint{TS: b.TS, Value: float64(b.Queries)})
	}
	out.Sections = append(out.Sections,
		ProfileSection{
			Key: "domain-queries", Title: "DNS 查询趋势", Hint: "DNS 日志 · direction=query",
			Detail: "只统计精确命中该 qname 的查询行；旧数据没有 direction 时不混入查询趋势。",
			Source: "DNS 日志", Type: "trend", Span: "full",
			Series: []ProfileSeries{{Key: "queries", Label: "查询数", Unit: "count", Points: queryPts}},
		},
		ProfileSection{
			Key: "domain-status", Title: "应答状态构成", Hint: "DNS 日志 · 应答结果",
			Detail: "按 response 行统计；成功、NXDOMAIN、超时和其他失败互斥，分母是窗口内应答行。",
			Source: "DNS 日志", Unit: "count", Type: "composition", Span: "half",
			Rows: []ProfileRow{
				{Key: "ok", Label: "成功", Value: float64(k.OK)},
				{Key: "nxdomain", Label: "NXDOMAIN", Value: float64(k.NXDomain)},
				{Key: "timeout", Label: "超时", Value: float64(k.Timeouts)},
				{Key: "other", Label: "其他失败", Value: float64(maxInt64(k.Responses-k.OK-k.NXDomain-k.Timeouts, 0)), Other: true},
			},
		},
	)
	respondPts, timeoutPts, nxPts, p95Pts := []ProfilePoint{}, []ProfilePoint{}, []ProfilePoint{}, []ProfilePoint{}
	for _, b := range buckets {
		respondPts = append(respondPts, ProfilePoint{TS: b.TS, Value: profileRate(b.OK, b.Responses)})
		timeoutPts = append(timeoutPts, ProfilePoint{TS: b.TS, Value: profileRate(b.Timeout, b.Responses)})
		nxPts = append(nxPts, ProfilePoint{TS: b.TS, Value: profileRate(b.NXDomain, b.Responses)})
		p95Pts = append(p95Pts, ProfilePoint{TS: b.TS, Value: b.P95MS})
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "domain-quality", Title: "应答质量趋势", Hint: "DNS 日志 · 成功率/超时/NXDOMAIN/P95",
		Detail: "成功率、超时率、NXDOMAIN 率用左轴百分比，P95 用右轴毫秒；超时不计入 P95。",
		Source: "DNS 日志", Type: "trend", Span: "full",
		Series: []ProfileSeries{
			{Key: "answer_rate", Label: "成功率", Unit: "percent", Points: respondPts},
			{Key: "timeout_rate", Label: "超时率", Unit: "percent", Points: timeoutPts},
			{Key: "nxdomain_rate", Label: "NXDOMAIN 率", Unit: "percent", Points: nxPts},
			{Key: "p95", Label: "P95", Unit: "duration", Axis: 1, Points: p95Pts},
		},
	})

	// M4 查询类型。
	if rows, err := s.profileDNSComposition(ctx, where, "COALESCE(d.qtype,0)",
		"COALESCE(MAX(CASE d.qtype WHEN 1 THEN 'A' WHEN 28 THEN 'AAAA' WHEN 65 THEN 'HTTPS' WHEN 5 THEN 'CNAME' WHEN 15 THEN 'MX' WHEN 16 THEN 'TXT' ELSE d.qtype::text END),'未知')",
		args, 10, "query", true, k.Queries); err != nil {
		return err
	} else {
		out.Sections = append(out.Sections, ProfileSection{
			Key: "domain-qtypes", Title: "查询类型构成", Hint: "DNS 日志 · query",
			Detail: "按 qtype 统计查询行；其他包含长尾类型。",
			Source: "DNS 日志", Unit: "count", Type: "composition", Span: "half", Rows: rows,
		})
	}

	// M5 客户端 TopN。
	if rows, err := s.profileDNSComposition(ctx, where, "COALESCE(d.dev,'')", "COALESCE(NULLIF(MAX(d.dev),''),'未识别')",
		args, 10, "query", true, k.Queries); err != nil {
		return err
	} else {
		out.Sections = append(out.Sections, ProfileSection{
			Key: "domain-clients", Title: "请求客户端 TopN", Hint: "DNS 日志 · 按设备",
			Detail: "客户端是发起查询的内网设备 IP；不推断客户端地理位置。",
			Source: "DNS 日志", Unit: "count", Type: "rank", Span: "half", Rows: rows,
		})
	}

	// M6 上游 DNS 分布。
	upRows, err := s.profileDNSUPstreams(ctx, where, args, 10)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "domain-upstreams", Title: "上游 DNS 分布", Hint: "DNS 日志 · 按 resolver peer",
		Detail: "peer 是接收查询的上游 DNS 服务器，不是域名部署位置；按查询数排序，同时展示应答/超时数。",
		Source: "DNS 日志", Unit: "count", Type: "rank", Span: "half", Rows: upRows,
	})

	// M7 应答 IP 列表与地图共用同一次展开，避免 TopN 仍按首答 A、地图按全量 answer_ips。
	geo, topRows, err := s.profileDNSGeo(ctx, where, args)
	if err != nil {
		return err
	}
	out.Sections = append(out.Sections, ProfileSection{
		Key: "domain-answers", Title: "应答 IP TopN", Hint: "DNS 日志 · 全部 A/AAAA",
		Detail: "按 response 行的全部应答 IP 统计；同一响应内重复 IP 去重，地图另做公网与地理筛选。",
		Source: "DNS 日志", Unit: "count", Type: "rank", Span: "half", Rows: topRows,
	})
	out.Sections = append(out.Sections, ProfileSection{
		Key: "domain-geo", Title: "应答 IP 地理分布", Hint: "DNS 应答 IP（A/AAAA）→ answer_ips 逐 IP 地理；旧首答 A 回退 peer_geo / flow",
		Detail: "展示域名应答到的公网 IP 地理分布，不是请求客户端位置，也不是 resolver 位置。新数据使用 answer_ips 中每个 IP 自带的归属地，GeoIP 缺失即归为无地理；没有 answer_ips 的旧记录仍按首答 A 回退 peer_geo/flow。颜色默认=查询数，可切应答 IP 数；查询数按 DNS 应答记录去重，应答 IP 数按去重 IP 计。",
		Source: "DNS 日志 + answer_ips 逐 IP 地理 / peer_geo / flow 地理", Type: "map", Span: "full", Geo: &geo,
	})
	return nil
}

func (s *Store) profileDNSComposition(ctx context.Context, where, group, label string, args []any, limit int, direction string, withOther bool, total int64) ([]ProfileRow, error) {
	dir := ""
	if direction == "query" {
		dir = " AND d.direction='query'"
	} else if direction == "response" {
		dir = " AND d.direction='response'"
	}
	qargs := append([]any{}, args...)
	qargs = append(qargs, limit)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s AS key, %s AS label, count(*)
		FROM dns_events d WHERE %s%s GROUP BY %s ORDER BY 3 DESC, 2 LIMIT $%d`, group, label, where, dir, group, len(qargs)), qargs...)
	if err != nil {
		return nil, fmt.Errorf("DNS 构成: %w", err)
	}
	defer rows.Close()
	out := []ProfileRow{}
	var sum int64
	for rows.Next() {
		var r ProfileRow
		var n int64
		if err := rows.Scan(&r.Key, &r.Label, &n); err != nil {
			return nil, err
		}
		r.Value = float64(n)
		sum += n
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !withOther {
		return out, nil
	}
	if total <= 0 {
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM dns_events d WHERE `+where+dir, args...).Scan(&total); err != nil {
			return nil, fmt.Errorf("DNS 构成合计: %w", err)
		}
	}
	if rest := total - sum; rest > 0 {
		out = append(out, ProfileRow{Key: "__other", Label: "其他（含长尾）", Value: float64(rest), Other: true})
	}
	return out, nil
}

func (s *Store) profileDNSUPstreams(ctx context.Context, where string, args []any, limit int) ([]ProfileRow, error) {
	qargs := append([]any{}, args...)
	qargs = append(qargs, limit)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT COALESCE(d.peer,''),
			count(*) FILTER (WHERE d.direction='query'),
			count(*) FILTER (WHERE d.direction='response'),
			count(*) FILTER (WHERE d.direction='response' AND d.status='timeout')
		FROM dns_events d WHERE %s GROUP BY d.peer
		ORDER BY 2 DESC, 1 LIMIT $%d`, where, len(qargs)), qargs...)
	if err != nil {
		return nil, fmt.Errorf("DNS 上游: %w", err)
	}
	defer rows.Close()
	out := []ProfileRow{}
	for rows.Next() {
		var r ProfileRow
		var queries, responses, timeouts int64
		if err := rows.Scan(&r.Key, &queries, &responses, &timeouts); err != nil {
			return nil, err
		}
		r.Label, r.Value = r.Key, float64(queries)
		r.Hint = fmt.Sprintf("响应 %d · 超时 %d", responses, timeouts)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ 地理聚合

type profileGeoEntity struct {
	Key      string
	Country  string
	Province string
	GeoISO   string
	Bytes    int64
	Flows    int64
	Queries  int64
	LastSeen time.Time
}

func (s *Store) profileFlowGeo(ctx context.Context, where string, args []any) (ProfileGeo, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.peer, p.bytes, p.flows,
			COALESCE(g.country,''), COALESCE(g.province,''), COALESCE(g.geo_iso,''), g.last_ts
		FROM (
			SELECT f.sender, f.peer,
				COALESCE(sum(f.bytes_total),0) AS bytes, count(*) AS flows
			FROM flow_events f WHERE `+where+`
			GROUP BY f.sender, f.peer
		) p
		LEFT JOIN LATERAL (
			SELECT pg.country, pg.province, pg.geo_iso, pg.last_ts
			FROM peer_geo pg
			WHERE pg.sender=p.sender AND pg.peer=p.peer
			ORDER BY pg.last_ts DESC LIMIT 1
		) g ON true`, args...)
	if err != nil {
		return ProfileGeo{}, fmt.Errorf("flow 地理: %w", err)
	}
	defer rows.Close()
	byKey := map[string]*profileGeoEntity{}
	for rows.Next() {
		var key, country, province, iso string
		var bytes, flows int64
		var last sql.NullTime
		if err := rows.Scan(&key, &bytes, &flows, &country, &province, &iso, &last); err != nil {
			return ProfileGeo{}, err
		}
		if key == "" {
			continue
		}
		e, ok := byKey[key]
		if !ok {
			e = &profileGeoEntity{Key: key}
			byKey[key] = e
		}
		e.Bytes += bytes
		e.Flows += flows
		if last.Valid && last.Time.After(e.LastSeen) {
			e.Country, e.Province, e.GeoISO, e.LastSeen = country, province, iso, last.Time
		}
	}
	if err := rows.Err(); err != nil {
		return ProfileGeo{}, err
	}
	entities := make([]*profileGeoEntity, 0, len(byKey))
	for _, e := range byKey {
		entities = append(entities, e)
	}
	return profileBuildGeo(entities, "flow", nil), nil
}

// profileDNSCounts 保存 DNS 地图的查询数口径：查询数按应答记录去重，
// 同一响应返回多个同区域 IP 只算一次；应答 IP 数仍按去重 IP 计。
type profileDNSCounts struct {
	total        int64
	worldQueries map[string]int64
	chinaQueries map[string]int64
	worldMapped  int64
	chinaMapped  int64
}

type profileDNSGeoAnswer struct {
	IP       string
	Country  string
	Province string
	GeoISO   string
	LastSeen time.Time
}

// profileDNSGeoAnswers 展开一条 DNS response 的应答 IP。
// 新记录只信 answer_ips 自带地理，缺失就是无地理；没有 answer_ips 的历史行
// 才继续用 a 的 peer_geo/flow 回退，aaaa 只保留地址本身。
func profileDNSGeoAnswers(raw []byte, responseTS time.Time, legacyA, legacyAAAA, peerCountry, peerProvince, peerISO string,
	peerLast sql.NullTime, flowCountry, flowProvince string, flowLast sql.NullTime) ([]profileDNSGeoAnswer, error) {
	if len(raw) > 0 && string(raw) != "null" {
		var stored []model.DNSAnswerIP
		if err := json.Unmarshal(raw, &stored); err != nil {
			return nil, err
		}
		if len(stored) > 0 {
			out := make([]profileDNSGeoAnswer, 0, len(stored))
			seen := make(map[string]struct{}, len(stored))
			for _, item := range stored {
				ip := strings.TrimSpace(item.IP)
				if ip == "" {
					continue
				}
				if _, ok := seen[ip]; ok {
					continue
				}
				seen[ip] = struct{}{}
				out = append(out, profileDNSGeoAnswer{
					IP: ip, Country: item.Country, Province: item.Province, GeoISO: item.GeoISO,
					LastSeen: responseTS,
				})
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}

	country, province, iso := peerCountry, peerProvince, peerISO
	last := time.Time{}
	if peerLast.Valid {
		last = peerLast.Time
	}
	if !profileGeoUsable(country, iso) && profileGeoUsable(flowCountry, "") {
		country, province, iso = flowCountry, flowProvince, ""
		if flowLast.Valid {
			last = flowLast.Time
		}
	}
	out := make([]profileDNSGeoAnswer, 0, 2)
	if legacyA != "" {
		out = append(out, profileDNSGeoAnswer{IP: legacyA, Country: country, Province: province, GeoISO: iso, LastSeen: last})
	}
	if legacyAAAA != "" && legacyAAAA != legacyA {
		out = append(out, profileDNSGeoAnswer{IP: legacyAAAA})
	}
	return out, nil
}

func profileDNSTopRows(byKey map[string]*profileGeoEntity) []ProfileRow {
	rows := make([]ProfileRow, 0, len(byKey))
	var total int64
	for _, e := range byKey {
		total += e.Queries
		rows = append(rows, ProfileRow{Key: e.Key, Label: e.Key, Value: float64(e.Queries)})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Value == rows[j].Value {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Value > rows[j].Value
	})
	const limit = 10
	if len(rows) <= limit {
		return rows
	}
	var shown int64
	for _, row := range rows[:limit] {
		shown += int64(row.Value)
	}
	rows = rows[:limit]
	if rest := total - shown; rest > 0 {
		rows = append(rows, ProfileRow{Key: "__other", Label: "其他（含长尾）", Value: float64(rest), Other: true})
	}
	return rows
}

func (s *Store) profileDNSGeo(ctx context.Context, where string, args []any) (ProfileGeo, []ProfileRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT d.ts, COALESCE(d.answer_ips,'null'::jsonb),
			COALESCE(d.a,''), COALESCE(d.aaaa,''),
			COALESCE(g.country,''), COALESCE(g.province,''), COALESCE(g.geo_iso,''), g.last_ts,
			COALESCE(fg.country,''), COALESCE(fg.province,''), fg.last_ts
		FROM dns_events d
		LEFT JOIN LATERAL (
			SELECT pg.country, pg.province, pg.geo_iso, pg.last_ts
			FROM peer_geo pg
			WHERE pg.sender=d.sender AND pg.peer=d.a AND COALESCE(d.a,'')<>''
			ORDER BY pg.last_ts DESC LIMIT 1
		) g ON true
		LEFT JOIN LATERAL (
			SELECT f.country, f.province, f.ts AS last_ts
			FROM flow_events f
			WHERE f.sender=d.sender AND f.peer=d.a AND COALESCE(d.a,'')<>'' AND COALESCE(f.country,'')<>''
			ORDER BY f.ts DESC LIMIT 1
		) fg ON true
		WHERE `+where+` AND d.direction='response'
			AND (COALESCE(d.a,'')<>'' OR COALESCE(d.aaaa,'')<>''
				OR (d.answer_ips IS NOT NULL AND jsonb_typeof(d.answer_ips)='array' AND jsonb_array_length(d.answer_ips)>0))`, args...)
	if err != nil {
		return ProfileGeo{}, nil, fmt.Errorf("DNS 地理: %w", err)
	}
	defer rows.Close()
	byKey := map[string]*profileGeoEntity{}
	counts := &profileDNSCounts{
		worldQueries: map[string]int64{},
		chinaQueries: map[string]int64{},
	}
	for rows.Next() {
		var legacyA, legacyAAAA string
		var peerCountry, peerProvince, peerISO string
		var flowCountry, flowProvince string
		var ts time.Time
		var answerRaw []byte
		var peerLast, flowLast sql.NullTime
		if err := rows.Scan(&ts, &answerRaw, &legacyA, &legacyAAAA,
			&peerCountry, &peerProvince, &peerISO, &peerLast,
			&flowCountry, &flowProvince, &flowLast); err != nil {
			return ProfileGeo{}, nil, err
		}
		answers, err := profileDNSGeoAnswers(answerRaw, ts, legacyA, legacyAAAA,
			peerCountry, peerProvince, peerISO, peerLast, flowCountry, flowProvince, flowLast)
		if err != nil {
			return ProfileGeo{}, nil, fmt.Errorf("解析 DNS answer_ips: %w", err)
		}
		if len(answers) == 0 {
			continue
		}
		counts.total++
		worldSeen := map[string]struct{}{}
		chinaSeen := map[string]struct{}{}
		for _, answer := range answers {
			e, ok := byKey[answer.IP]
			if !ok {
				e = &profileGeoEntity{Key: answer.IP}
				byKey[answer.IP] = e
			}
			e.Queries++
			if profileGeoUsable(answer.Country, answer.GeoISO) &&
				(e.LastSeen.IsZero() || answer.LastSeen.After(e.LastSeen)) {
				e.Country, e.Province, e.GeoISO = answer.Country, answer.Province, answer.GeoISO
				e.LastSeen = answer.LastSeen
			}
			if !profileIsPublicIP(answer.IP) || !profileGeoUsable(answer.Country, answer.GeoISO) {
				continue
			}
			key := normalizeChinaCountry(answer.Country)
			if key == "" {
				key = answer.GeoISO
			}
			if key != "" {
				worldSeen[key] = struct{}{}
			}
			if profileIsChina(answer.Country, answer.GeoISO) {
				if province := normalizeProvince(answer.Province); province != "" {
					chinaSeen[province] = struct{}{}
				}
			}
		}
		for key := range worldSeen {
			counts.worldQueries[key]++
		}
		for key := range chinaSeen {
			counts.chinaQueries[key]++
		}
		if len(worldSeen) > 0 {
			counts.worldMapped++
		}
		if len(chinaSeen) > 0 {
			counts.chinaMapped++
		}
	}
	if err := rows.Err(); err != nil {
		return ProfileGeo{}, nil, err
	}
	entities := make([]*profileGeoEntity, 0, len(byKey))
	for _, e := range byKey {
		entities = append(entities, e)
	}
	return profileBuildGeo(entities, "dns", counts), profileDNSTopRows(byKey), nil
}

func profileBuildGeo(entities []*profileGeoEntity, kind string, dnsCounts *profileDNSCounts) ProfileGeo {
	defaultMetric := "bytes"
	coverageEntity, coverageUnit := "对端", "bytes"
	metrics := []ProfileMetricOption{
		{Key: "bytes", Label: "流量", Unit: "bytes"},
		{Key: "flows", Label: "流数", Unit: "count"},
		{Key: "peers", Label: "对端数", Unit: "count"},
	}
	if kind == "dns" {
		defaultMetric = "queries"
		coverageEntity, coverageUnit = "应答 IP", "queries"
		metrics = []ProfileMetricOption{
			{Key: "queries", Label: "查询数", Unit: "count"},
			{Key: "answers", Label: "应答 IP", Unit: "count"},
		}
	}
	geo := ProfileGeo{
		Metrics: metrics, DefaultMetric: defaultMetric, DefaultScope: "world",
		Scopes: map[string]ProfileGeoView{},
	}
	base := ProfileGeoCoverage{Entity: coverageEntity, ValueUnit: coverageUnit}
	if kind == "dns" && dnsCounts != nil {
		// 查询数的分母是应答记录本身，不能按应答 IP 求和，否则多 IP 响应会重复计数。
		base.ValueTotal = dnsCounts.total
	}
	eligible := []*profileGeoEntity{}
	allCN := true
	var totalFlows int64
	for _, e := range entities {
		base.Total++
		if kind != "dns" {
			base.ValueTotal += profileGeoEntityValue(e, kind)
		}
		totalFlows += e.Flows
		if !profileIsPublicIP(e.Key) {
			base.Internal++
			continue
		}
		if !profileGeoUsable(e.Country, e.GeoISO) {
			base.NoGeo++
			continue
		}
		eligible = append(eligible, e)
		if !profileIsChina(e.Country, e.GeoISO) {
			allCN = false
		}
	}

	world := profileGeoView(eligible, kind, "world", base, totalFlows, dnsCounts)
	chinaEligible := make([]*profileGeoEntity, 0, len(eligible))
	for _, e := range eligible {
		if profileIsChina(e.Country, e.GeoISO) {
			chinaEligible = append(chinaEligible, e)
		}
	}
	china := profileGeoView(chinaEligible, kind, "china", base, totalFlows, dnsCounts)
	geo.Scopes["world"] = world
	geo.Scopes["china"] = china
	if len(eligible) > 0 && allCN && china.Mode == "china" {
		geo.DefaultScope = "china"
	}
	return geo
}

func profileGeoView(eligible []*profileGeoEntity, kind, scope string, base ProfileGeoCoverage, totalFlows int64, dnsCounts *profileDNSCounts) ProfileGeoView {
	view := ProfileGeoView{Mode: "none", Rows: []ProfileGeoRow{}, Coverage: base}
	metric := "bytes"
	if kind == "dns" {
		metric = "queries"
	}
	if len(eligible) > 0 {
		if scope == "world" {
			view.Mode = "world"
			view.Coverage.Mapped = int64(len(eligible))
			for _, e := range eligible {
				view.Coverage.ValueMapped += profileGeoEntityValue(e, kind)
			}
			view.Rows = profileGeoRows(eligible, "world", kind, metric)
		} else {
			withProvince := make([]*profileGeoEntity, 0, len(eligible))
			for _, e := range eligible {
				if normalizeProvince(e.Province) == "" {
					view.Coverage.NoProvince++
					continue
				}
				withProvince = append(withProvince, e)
			}
			if len(withProvince) > 0 {
				view.Mode = "china"
				view.Coverage.Mapped = int64(len(withProvince))
				for _, e := range withProvince {
					view.Coverage.ValueMapped += profileGeoEntityValue(e, kind)
				}
				view.Rows = profileGeoRows(withProvince, "china", kind, metric)
			} else {
				view.Mode = "list"
				view.Rows = profileGeoRows(eligible, "list", kind, metric)
			}
		}
	}
	if kind == "dns" && dnsCounts != nil {
		queries := dnsCounts.worldQueries
		keyField := "country"
		if view.Mode == "china" {
			queries = dnsCounts.chinaQueries
			keyField = "province"
		}
		for i := range view.Rows {
			if keyField == "province" {
				view.Rows[i].Queries = queries[view.Rows[i].Province]
			} else {
				view.Rows[i].Queries = queries[view.Rows[i].Country]
			}
		}
		// 区域查询数覆盖后按默认指标重新排序，避免沿用按应答 IP 关联次数算出的顺序。
		sort.Slice(view.Rows, func(i, j int) bool {
			if view.Rows[i].Queries == view.Rows[j].Queries {
				return view.Rows[i].Country+view.Rows[i].Province < view.Rows[j].Country+view.Rows[j].Province
			}
			return view.Rows[i].Queries > view.Rows[j].Queries
		})
	}
	var dnsMappedQueries int64
	if kind == "dns" && dnsCounts != nil {
		if view.Mode == "china" {
			dnsMappedQueries = dnsCounts.chinaMapped
		} else if view.Mode == "world" {
			dnsMappedQueries = dnsCounts.worldMapped
		}
		view.Coverage.ValueMapped = dnsMappedQueries
	}
	view.Coverage.Metrics = profileGeoMetrics(kind, view.Coverage, view.Rows, totalFlows,
		view.Mode == "world" || view.Mode == "china", dnsMappedQueries)
	return view
}

func profileGeoEntityValue(e *profileGeoEntity, kind string) int64 {
	if kind == "dns" {
		return e.Queries
	}
	return e.Bytes
}

func profileGeoMetrics(kind string, coverage ProfileGeoCoverage, rows []ProfileGeoRow, totalFlows int64, mapped bool, dnsMappedQueries int64) []ProfileMetricCoverage {
	var mappedFlows, mappedPeers, mappedAnswers int64
	if mapped {
		for _, row := range rows {
			mappedFlows += row.Flows
			mappedPeers += row.Peers
			mappedAnswers += row.Answers
		}
	}
	if kind == "dns" {
		return []ProfileMetricCoverage{
			{Key: "queries", Label: "查询数", Unit: "count", Total: coverage.ValueTotal, Mapped: dnsMappedQueries},
			{Key: "answers", Label: "应答 IP", Unit: "count", Total: coverage.Total, Mapped: mappedAnswers},
		}
	}
	return []ProfileMetricCoverage{
		{Key: "bytes", Label: "流量", Unit: "bytes", Total: coverage.ValueTotal, Mapped: coverage.ValueMapped},
		{Key: "flows", Label: "流数", Unit: "count", Total: totalFlows, Mapped: mappedFlows},
		{Key: "peers", Label: "对端数", Unit: "count", Total: coverage.Total, Mapped: mappedPeers},
	}
}

func profileGeoRows(entities []*profileGeoEntity, scope, kind, metric string) []ProfileGeoRow {
	type region struct {
		country  string
		province string
		iso      string
		bytes    int64
		flows    int64
		queries  int64
		entities map[string]bool
		top      map[string]*ProfileGeoTop
	}
	regions := map[string]*region{}
	getRegion := func(key, country, province, iso string) *region {
		r, ok := regions[key]
		if !ok {
			r = &region{country: country, province: province, iso: iso, entities: map[string]bool{}, top: map[string]*ProfileGeoTop{}}
			regions[key] = r
		}
		return r
	}
	for _, e := range entities {
		var key, country, province string
		switch scope {
		case "china":
			province = normalizeProvince(e.Province)
			if province == "" {
				continue
			}
			key, country = province, "中国"
		case "list":
			country = normalizeChinaCountry(e.Country)
			if country == "" {
				country = "中国"
			}
			key, province = country, ""
		default:
			country = normalizeChinaCountry(e.Country)
			if country == "" {
				country = e.GeoISO
			}
			key, province = country, ""
		}
		r := getRegion(key, country, province, e.GeoISO)
		r.bytes += e.Bytes
		r.flows += e.Flows
		r.queries += e.Queries
		r.entities[e.Key] = true
		profileAddTop(r.top, e.Key, e.Key, e.Bytes, e.Flows, e.Queries)
	}
	rows := make([]ProfileGeoRow, 0, len(regions))
	for _, r := range regions {
		row := ProfileGeoRow{
			Country: r.country, Province: r.province, GeoISO: r.iso,
			Bytes: r.bytes, Flows: r.flows, Queries: r.queries,
		}
		if kind == "dns" {
			row.Answers = int64(len(r.entities))
		} else {
			row.Peers = int64(len(r.entities))
		}
		row.Top = profileGeoRowTop(r.top, metric)
		row.TopByMetric = map[string][]ProfileGeoTop{
			"bytes":   profileGeoRowTop(r.top, "bytes"),
			"flows":   profileGeoRowTop(r.top, "flows"),
			"queries": profileGeoRowTop(r.top, "queries"),
		}
		if kind == "dns" {
			row.TopByMetric["answers"] = row.TopByMetric["queries"]
		} else {
			row.TopByMetric["peers"] = row.TopByMetric["flows"]
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := profileGeoRowValue(rows[i], metric), profileGeoRowValue(rows[j], metric)
		if a == b {
			return rows[i].Country+rows[i].Province < rows[j].Country+rows[j].Province
		}
		return a > b
	})
	return rows
}

func profileGeoRowValue(row ProfileGeoRow, metric string) int64 {
	switch metric {
	case "flows":
		return row.Flows
	case "peers":
		return row.Peers
	case "queries":
		return row.Queries
	case "answers":
		return row.Answers
	default:
		return row.Bytes
	}
}
