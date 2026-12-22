package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/suling/applog/internal/model"
)

// BatchMeta 描述一次 ingest 请求的非记录信息。
type BatchMeta struct {
	RemoteAddr      string
	ContentEncoding string
	BytesReceived   int64
	Lines           int
	ReceivedAt      time.Time
}

// IngestResult 是一次入库的统计，返回给 appdpi 与数据质量页。
type IngestResult struct {
	BatchID    int64 `json:"batch_id"`
	Accepted   int   `json:"accepted"`
	Duplicates int   `json:"duplicates"`
	Rejected   int   `json:"rejected"`
	Expired    int   `json:"expired"`
}

// Ingest 把一批已解析记录写入 PostgreSQL。整个请求一个事务：
// 只有 COMMIT 成功才返回 nil，调用方据此决定 2xx / 5xx。
func (s *Store) Ingest(ctx context.Context, recs []*model.Record, rejects []model.Reject, meta BatchMeta) (IngestResult, error) {
	if meta.ReceivedAt.IsZero() {
		meta.ReceivedAt = time.Now().UTC()
	}
	now := meta.ReceivedAt.UTC()
	flowCutoff := now.AddDate(0, 0, -s.retentionFlowDays)
	snapCutoff := now.AddDate(0, 0, -s.retentionSnapshotDays)
	futureLimit := now.AddDate(0, 0, 7)

	res := IngestResult{Rejected: len(rejects)}
	accepted := make([]*model.Record, 0, len(recs))
	var minTS, maxTS time.Time
	for _, r := range recs {
		ts := r.TSOf()
		if ts.After(futureLimit) {
			rejects = append(rejects, model.Reject{
				Reason: "记录时间超过未来 7 天", Sender: r.Sender, Boot: r.Boot, Type: r.T, Seq: r.Seq,
			})
			res.Rejected++
			continue
		}
		cutoff := flowCutoff
		if isSnapshot(r.Kind) {
			cutoff = snapCutoff
		}
		if ts.Before(cutoff) {
			res.Expired++
			continue
		}
		accepted = append(accepted, r)
		if minTS.IsZero() || ts.Before(minTS) {
			minTS = ts
		}
		if maxTS.IsZero() || ts.After(maxTS) {
			maxTS = ts
		}
	}
	if len(accepted) > 0 {
		if err := s.EnsurePartitions(ctx, minTS, maxTS); err != nil {
			return res, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("开启事务: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	senders, types := collectKeys(accepted)
	batchID, err := insertBatch(ctx, tx, meta, senders, types)
	if err != nil {
		return res, err
	}
	res.BatchID = batchID
	for _, rej := range rejects {
		if _, err := tx.Exec(ctx, `INSERT INTO ingest_errors
			(batch_id, received_at, sender, boot, type, seq, reason, line) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			batchID, meta.ReceivedAt, nullStr(rej.Sender), nullInt(rej.Boot), nullStr(rej.Type), nullInt(rej.Seq),
			rej.Reason, truncate(rej.Line, 4096)); err != nil {
			return res, fmt.Errorf("写死信: %w", err)
		}
	}

	dims := newDimBuffer()
	for _, r := range accepted {
		switch r.Kind {
		case model.TypeMeta:
			if err := applyMeta(ctx, tx, r, now); err != nil {
				return res, err
			}
			dims.touchDevice(r.Sender, r.TSOf())
			res.Accepted++
		case model.TypeIP, model.TypeApp, model.TypeDomain, model.TypePeer:
			ok, err := s.applySnapshot(ctx, tx, r, dims)
			if err != nil {
				return res, err
			}
			if ok {
				dims.touchDevice(r.Sender, r.TSOf())
				res.Accepted++
			} else {
				res.Duplicates++
			}
		case model.TypeFlow:
			ok, err := applyFlow(ctx, tx, r, dims)
			if err != nil {
				return res, err
			}
			if ok {
				dims.touchDevice(r.Sender, r.TSOf())
				res.Accepted++
			} else {
				res.Duplicates++
			}
		case model.TypeDNS:
			ok, err := applyDNS(ctx, tx, r, dims)
			if err != nil {
				return res, err
			}
			if ok {
				dims.touchDevice(r.Sender, r.TSOf())
				res.Accepted++
			} else {
				res.Duplicates++
			}
		case model.TypeTraffic:
			ok, err := applyTraffic(ctx, tx, r)
			if err != nil {
				return res, err
			}
			if ok {
				dims.touchDevice(r.Sender, r.TSOf())
				res.Accepted++
			} else {
				res.Duplicates++
			}
		}
	}
	if err := dims.flush(ctx, tx); err != nil {
		return res, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ingest_batches SET
		records_total=$2, accepted=$3, duplicates=$4, rejected=$5, expired=$6, duration_ms=$7
		WHERE id=$1`,
		batchID, res.Accepted+res.Duplicates+res.Rejected+res.Expired,
		res.Accepted, res.Duplicates, res.Rejected, res.Expired,
		int(time.Since(meta.ReceivedAt).Milliseconds())); err != nil {
		return res, fmt.Errorf("更新 batch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return res, fmt.Errorf("提交事务: %w", err)
	}
	return res, nil
}

func isSnapshot(kind string) bool {
	switch kind {
	case model.TypeIP, model.TypeApp, model.TypeDomain, model.TypePeer:
		return true
	}
	return false
}

func collectKeys(recs []*model.Record) ([]string, []string) {
	send := map[string]struct{}{}
	typ := map[string]struct{}{}
	for _, r := range recs {
		send[r.Sender] = struct{}{}
		typ[r.Kind] = struct{}{}
	}
	return sortedKeys(send), sortedKeys(typ)
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func insertBatch(ctx context.Context, tx pgx.Tx, meta BatchMeta, senders, types []string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO ingest_batches
		(received_at, remote_addr, content_encoding, bytes_received, senders, types, status)
		VALUES ($1,$2,$3,$4,$5,$6,'ok') RETURNING id`,
		meta.ReceivedAt, meta.RemoteAddr, meta.ContentEncoding, meta.BytesReceived, senders, types).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("写 ingest_batches: %w", err)
	}
	return id, nil
}

// ---------------------------------------------------------------- meta

func applyMeta(ctx context.Context, tx pgx.Tx, r *model.Record, now time.Time) error {
	m := r.Meta
	ts := r.TSOf()
	sampling, _ := json.Marshal(m.Sampling)
	caps, _ := json.Marshal(m.Capabilities)
	capsByType, _ := json.Marshal(m.CapabilitiesByType)
	types, _ := json.Marshal(m.Types)
	intervals, _ := json.Marshal(m.Intervals)
	_, err := tx.Exec(ctx, `INSERT INTO devices
		(sender, first_seen, last_seen, schema_version, engine, rulepack, apps_loaded, rules_loaded,
		 app_top_n, geoip, sampling, capabilities, capabilities_by_type, types, intervals, updated_at)
		VALUES ($1,$2,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$2)
		ON CONFLICT (sender) DO UPDATE SET
			last_seen=GREATEST(devices.last_seen, EXCLUDED.last_seen),
			schema_version=COALESCE(EXCLUDED.schema_version, devices.schema_version),
			engine=COALESCE(NULLIF(EXCLUDED.engine,''), devices.engine),
			rulepack=COALESCE(NULLIF(EXCLUDED.rulepack,''), devices.rulepack),
			apps_loaded=COALESCE(EXCLUDED.apps_loaded, devices.apps_loaded),
			rules_loaded=COALESCE(EXCLUDED.rules_loaded, devices.rules_loaded),
			app_top_n=COALESCE(EXCLUDED.app_top_n, devices.app_top_n),
			geoip=COALESCE(NULLIF(EXCLUDED.geoip,''), devices.geoip),
			sampling=COALESCE(EXCLUDED.sampling, devices.sampling),
			capabilities=COALESCE(EXCLUDED.capabilities, devices.capabilities),
			capabilities_by_type=COALESCE(EXCLUDED.capabilities_by_type, devices.capabilities_by_type),
			types=COALESCE(EXCLUDED.types, devices.types),
			intervals=COALESCE(EXCLUDED.intervals, devices.intervals),
			updated_at=now()`,
		r.Sender, ts, m.Schema, m.Engine, m.Rulepack, m.AppsLoaded, m.RulesLoaded, m.AppTopN,
		m.GeoIP, jsonArg(sampling), jsonArg(caps), jsonArg(capsByType), jsonArg(types), jsonArg(intervals))
	return err
}

func jsonArg(b []byte) any {
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	return b
}

// ---------------------------------------------------------------- 快照

// snapshotValues 是 snapshots_1m 的列顺序，插入 SQL 由它生成，避免列值错位。
var snapshotColumns = []string{
	"sender", "boot", "seq", "ts", "kind", "dev", "peer", "domain", "app_id",
	"app_name", "app_name_zh", "app_category", "app_cat_id", "ipver",
	"conns", "in_bytes", "out_bytes", "in_pkts", "out_pkts", "flows", "bytes", "pkts", "hits",
	"in_bps", "out_bps", "in_bps_1s", "out_bps_1s", "in_bps_60s", "out_bps_60s",
	"rate_1s_valid", "rate_60s_valid", "online_ms", "live", "top_app", "top_app_name", "top_app_bytes", "app_bytes",
	"url_live", "last_seen", "trunc",
	"app_flags", "bridge", "mac", "hostname", "vlan", "vendor", "inblacklist",
	"d_in_bytes", "d_out_bytes", "d_bytes", "d_pkts", "d_flows", "d_hits", "d_dur_ms",
	"rate_in_bps", "rate_out_bps", "rate_bps", "prev_ts",
	"in_bps_max", "out_bps_max",
}

var snapshotInsertSQL = buildInsertSQL("snapshots_1m", snapshotColumns,
	"ON CONFLICT (sender, boot, kind, seq, ts) DO NOTHING RETURNING id")

func buildInsertSQL(table string, cols []string, tail string) string {
	q := "INSERT INTO " + table + " (" + joinCols(cols) + ") VALUES ("
	for i := range cols {
		if i > 0 {
			q += ","
		}
		q += fmt.Sprintf("$%d", i+1)
	}
	q += ") " + tail
	return q
}

func joinCols(cols []string) string {
	out := ""
	for i, c := range cols {
		if i > 0 {
			out += ","
		}
		out += c
	}
	return out
}

type snapState struct {
	found                                                     bool
	lastTS                                                    time.Time
	lastBoot                                                  int64
	in, out, inPkts, outPkts, flows, bytes, pkts, hits, conns *int64
}

func (s *Store) applySnapshot(ctx context.Context, tx pgx.Tx, r *model.Record, dims *dimBuffer) (bool, error) {
	ts := r.TSOf()
	key, err := snapshotKey(r)
	if err != nil {
		return false, err
	}

	var st snapState
	err = tx.QueryRow(ctx, `SELECT last_ts, last_boot, in_bytes, out_bytes, in_pkts, out_pkts,
		flows, bytes, pkts, hits, conns
		FROM snapshot_state
		WHERE sender=$1 AND kind=$2 AND dev=$3 AND app_id=$4 AND peer=$5 AND domain=$6
		FOR UPDATE`,
		r.Sender, key.kind, key.dev, key.appID, key.peer, key.domain).
		Scan(&st.lastTS, &st.lastBoot, &st.in, &st.out, &st.inPkts, &st.outPkts,
			&st.flows, &st.bytes, &st.pkts, &st.hits, &st.conns)
	switch {
	case err == pgx.ErrNoRows:
		st.found = false
	case err != nil:
		return false, fmt.Errorf("读取快照状态: %w", err)
	default:
		st.found = true
	}

	// 同一 boot 内时间不前进：重复投递或乱序，直接丢弃，绝不重复计数。
	if st.found && st.lastBoot == r.Boot && !ts.After(st.lastTS) {
		return false, nil
	}

	var dIn, dOut, dInPkts, dOutPkts, dFlows, dBytes, dPkts, dHits int64
	var durMs int64
	if st.found && st.lastBoot == r.Boot {
		durMs = ts.UnixMilli() - st.lastTS.UnixMilli()
		dIn = counterDelta(key.inBytes, st.in)
		dOut = counterDelta(key.outBytes, st.out)
		dInPkts = counterDelta(key.inPkts, st.inPkts)
		dOutPkts = counterDelta(key.outPkts, st.outPkts)
		dFlows = counterDelta(key.flows, st.flows)
		dBytes = counterDelta(key.bytes, st.bytes)
		dPkts = counterDelta(key.pkts, st.pkts)
		dHits = counterDelta(key.hits, st.hits)
	}

	var rateIn, rateOut, rateAny int64
	if durMs >= 1000 {
		if dIn > 0 {
			rateIn = dIn * 8000 / durMs
		}
		if dOut > 0 {
			rateOut = dOut * 8000 / durMs
		}
		if dBytes > 0 {
			rateAny = dBytes * 8000 / durMs
		}
	}

	dTotal := dIn + dOut
	if key.kind == model.TypeApp || key.kind == model.TypeDomain {
		dTotal = dBytes
	}

	args := []any{
		r.Sender, r.Boot, r.Seq, ts, key.kind, key.dev, key.peer, key.domain, key.appID,
		key.appName, key.appNameZh, key.appCategory, key.appCatID, key.ipver,
		key.conns, key.inBytes, key.outBytes, key.inPkts, key.outPkts, key.flows,
		key.bytes, key.pkts, key.hits,
		key.inBps, key.outBps, key.inBps1s, key.outBps1s, key.inBps60s, key.outBps60s,
		key.rate1sValid, key.rate60sValid, key.onlineMs, key.live, key.topApp, key.topAppName, key.topAppBytes, key.appBytes,
		key.urlLive, key.lastSeen, key.trunc,
		key.appFlags, key.bridge, key.mac, key.hostname, key.vlan, key.vendor, key.inBlacklist,
		dIn, dOut, dBytes, dPkts, dFlows, dHits, durMs,
		rateIn, rateOut, rateAny,
	}
	if st.found {
		args = append(args, st.lastTS)
	} else {
		args = append(args, nil)
	}
	args = append(args, nullableInt64(key.inBpsMax), nullableInt64(key.outBpsMax))
	if s.storeSnapshot(key.kind) {
		var id int64
		if err := tx.QueryRow(ctx, snapshotInsertSQL, args...).Scan(&id); err != nil {
			if err == pgx.ErrNoRows {
				return false, nil
			}
			return false, fmt.Errorf("写入快照 %s %s: %w", key.kind, key.entity(), err)
		}
	} else {
		// 历史库可能保留了该 kind 的旧原表行（或 meta 清理只删了 state）。
		// 跳过原表插入时仍查一次原表唯一键，避免 state 缺失导致重复计数。
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM snapshots_1m
			WHERE sender=$1 AND boot=$2 AND kind=$3 AND seq=$4 AND ts=$5)`,
			r.Sender, r.Boot, key.kind, r.Seq, ts).Scan(&exists); err != nil {
			return false, fmt.Errorf("检查历史快照 %s %s: %w", key.kind, key.entity(), err)
		}
		if exists {
			return false, nil
		}
	}

	// 更新实体最新状态。即使 APPLOG_SNAPSHOT_KINDS 跳过原表，也继续维护状态、
	// 预聚合和资产/地理派生数据，保证重放幂等与查询口径不变。
	if _, err := tx.Exec(ctx, `INSERT INTO snapshot_state
		(sender, kind, dev, app_id, peer, domain, last_ts, last_boot, last_seq,
		 in_bytes, out_bytes, in_pkts, out_pkts, flows, bytes, pkts, hits, conns, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,now())
		ON CONFLICT (sender, kind, dev, app_id, peer, domain) DO UPDATE SET
			last_ts=EXCLUDED.last_ts, last_boot=EXCLUDED.last_boot, last_seq=EXCLUDED.last_seq,
			in_bytes=EXCLUDED.in_bytes, out_bytes=EXCLUDED.out_bytes,
			in_pkts=EXCLUDED.in_pkts, out_pkts=EXCLUDED.out_pkts,
			flows=EXCLUDED.flows, bytes=EXCLUDED.bytes, pkts=EXCLUDED.pkts,
			hits=EXCLUDED.hits, conns=EXCLUDED.conns, updated_at=now()`,
		r.Sender, key.kind, key.dev, key.appID, key.peer, key.domain, ts, r.Boot, r.Seq,
		key.inBytes, key.outBytes, key.inPkts, key.outPkts, key.flows, key.bytes,
		key.pkts, key.hits, key.conns); err != nil {
		return false, fmt.Errorf("更新快照状态: %w", err)
	}

	if key.kind == model.TypeIP {
		if err := upsertDeviceAsset(ctx, tx, r.Sender, key, ts); err != nil {
			return false, err
		}
	}
	if key.kind == model.TypePeer {
		if err := upsertPeerGeo(ctx, tx, r.Sender, r.Peer, ts); err != nil {
			return false, err
		}
	}

	// 累计量增量写入预聚合（只写真正的新快照，重放不会重复）。
	if st.found && st.lastBoot == r.Boot {
		aggKind := key.kind
		if aggKind == model.TypeIP {
			aggKind = "dev"
		}
		agg := aggRow{
			kind:        aggKind,
			sender:      r.Sender,
			dev:         key.dev,
			appID:       key.appID,
			peer:        key.peer,
			domain:      key.domain,
			appName:     key.appName,
			appNameZh:   key.appNameZh,
			appCategory: key.appCategory,
			bytesIn:     dIn,
			bytesOut:    dOut,
			bytesTotal:  dTotal,
			pkts:        maxInt64(dPkts, dInPkts+dOutPkts),
			flows:       dFlows,
			hits:        dHits,
			connsMax:    model.Deref(key.conns),
			connsLast:   model.Deref(key.conns),
			rateInMax:   maxInt64(rateIn, model.Deref(key.inBpsMax)),
			rateOutMax:  maxInt64(rateOut, model.Deref(key.outBpsMax)),
			samples:     1,
		}
		if key.kind == model.TypeApp {
			agg.pkts = dPkts
		}
		if key.kind == model.TypeDomain {
			agg.hits = dHits
		}
		if key.kind == model.TypeApp {
			agg.rateInMax = rateAny
			agg.rateOutMax = rateAny
		}
		if err := upsertAgg(ctx, tx, ts, agg); err != nil {
			return false, err
		}
	}

	dims.fromSnapshot(r, key)
	return true, nil
}

// upsertPeerGeo 保存 peer 快照的最新地理归属；不写 0，不做 OUI/ASN 推断。
func upsertPeerGeo(ctx context.Context, tx pgx.Tx, sender string, p *model.Peer, ts time.Time) error {
	if p == nil || p.Peer == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO peer_geo
		(sender, peer, country, province, city, district, isp, geo_iso, geo_source, last_ts, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now())
		ON CONFLICT (sender, peer) DO UPDATE SET
			country=COALESCE(NULLIF(EXCLUDED.country,''), peer_geo.country),
			province=COALESCE(NULLIF(EXCLUDED.province,''), peer_geo.province),
			city=COALESCE(NULLIF(EXCLUDED.city,''), peer_geo.city),
			district=COALESCE(NULLIF(EXCLUDED.district,''), peer_geo.district),
			isp=COALESCE(NULLIF(EXCLUDED.isp,''), peer_geo.isp),
			geo_iso=COALESCE(NULLIF(EXCLUDED.geo_iso,''), peer_geo.geo_iso),
			geo_source=COALESCE(NULLIF(EXCLUDED.geo_source,''), peer_geo.geo_source),
			last_ts=EXCLUDED.last_ts, updated_at=now()
		WHERE EXCLUDED.last_ts >= peer_geo.last_ts`,
		sender, p.Peer, nullStr(p.Country), nullStr(p.Province), nullStr(p.City),
		nullStr(p.District), nullStr(p.ISP), nullStr(p.GeoISO), nullStr(p.GeoSource), ts)
	return err
}

// upsertDeviceAsset 把 ip 快照的资产字段写成每设备最新状态；旧时间戳不覆盖新状态。
func upsertDeviceAsset(ctx context.Context, tx pgx.Tx, sender string, k snapKey, ts time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO device_assets
		(sender, dev, hostname, mac, bridge, vendor, vlan, ipver, inblacklist,
		 online_ms, live, conns, in_bytes, out_bytes, in_bps, out_bps,
		 in_bps_1s, out_bps_1s, in_bps_60s, out_bps_60s, rate_1s_valid, rate_60s_valid,
		 first_seen, last_ts, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$23,now())
		ON CONFLICT (sender, dev) DO UPDATE SET
			hostname=COALESCE(NULLIF(EXCLUDED.hostname,''), device_assets.hostname),
			mac=COALESCE(NULLIF(EXCLUDED.mac,''), device_assets.mac),
			bridge=COALESCE(NULLIF(EXCLUDED.bridge,''), device_assets.bridge),
			vendor=COALESCE(NULLIF(EXCLUDED.vendor,''), device_assets.vendor),
			vlan=COALESCE(EXCLUDED.vlan, device_assets.vlan),
			ipver=COALESCE(EXCLUDED.ipver, device_assets.ipver),
			inblacklist=COALESCE(EXCLUDED.inblacklist, device_assets.inblacklist),
			online_ms=COALESCE(EXCLUDED.online_ms, device_assets.online_ms),
			live=COALESCE(EXCLUDED.live, device_assets.live),
			conns=COALESCE(EXCLUDED.conns, device_assets.conns),
			in_bytes=COALESCE(EXCLUDED.in_bytes, device_assets.in_bytes),
			out_bytes=COALESCE(EXCLUDED.out_bytes, device_assets.out_bytes),
			in_bps=COALESCE(EXCLUDED.in_bps, device_assets.in_bps),
			out_bps=COALESCE(EXCLUDED.out_bps, device_assets.out_bps),
			in_bps_1s=COALESCE(EXCLUDED.in_bps_1s, device_assets.in_bps_1s),
			out_bps_1s=COALESCE(EXCLUDED.out_bps_1s, device_assets.out_bps_1s),
			in_bps_60s=COALESCE(EXCLUDED.in_bps_60s, device_assets.in_bps_60s),
			out_bps_60s=COALESCE(EXCLUDED.out_bps_60s, device_assets.out_bps_60s),
			rate_1s_valid=COALESCE(EXCLUDED.rate_1s_valid, device_assets.rate_1s_valid),
			rate_60s_valid=COALESCE(EXCLUDED.rate_60s_valid, device_assets.rate_60s_valid),
			first_seen=LEAST(device_assets.first_seen, EXCLUDED.first_seen),
			last_ts=EXCLUDED.last_ts, updated_at=now()
		WHERE EXCLUDED.last_ts >= device_assets.last_ts`,
		sender, k.dev, k.hostname, k.mac, k.bridge, k.vendor, k.vlan, k.ipver, k.inBlacklist,
		k.onlineMs, k.live, k.conns, k.inBytes, k.outBytes, k.inBps, k.outBps,
		k.inBps1s, k.outBps1s, k.inBps60s, k.outBps60s, k.rate1sValid, k.rate60sValid, ts)
	return err
}

func counterDelta(cur, prev *int64) int64 {
	if cur == nil || prev == nil {
		return 0
	}
	d := *cur - *prev
	if d < 0 { // counter 回绕/重置：按当前累计值作为增量，不产生负数
		return *cur
	}
	return d
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

type snapKey struct {
	kind                                      string
	dev, peer, domain                         string
	appID                                     int64
	appName, appNameZh, appCategory           string
	appCatID                                  *int
	ipver, live, urlLive, trunc               *int
	conns, inBytes, outBytes, inPkts, outPkts *int64
	flows, bytes, pkts, hits                  *int64
	inBps, outBps, inBps1s, outBps1s          *int64
	inBps60s, outBps60s, onlineMs             *int64
	topApp, topAppBytes, appBytes             *int64
	topAppName, lastSeen                      any
	appFlags                                  *int
	bridge, mac, hostname, vendor             string
	inBpsMax, outBpsMax                       *int64
	vlan, inBlacklist                         *int
	rate1sValid, rate60sValid                 *int
}

func (k snapKey) entity() string {
	switch k.kind {
	case model.TypeIP:
		return k.dev
	case model.TypeApp:
		return fmt.Sprintf("%s/%d", k.dev, k.appID)
	case model.TypeDomain:
		return k.domain
	case model.TypePeer:
		return k.dev + "/" + k.peer
	}
	return ""
}

func snapshotKey(r *model.Record) (snapKey, error) {
	switch r.Kind {
	case model.TypeIP:
		v := r.IP
		return snapKey{kind: v.T, dev: v.Dev, ipver: v.IPVer, conns: v.Conns,
			inBpsMax: v.InBpsMax, outBpsMax: v.OutBpsMax,
			inBytes: v.InBytes, outBytes: v.OutBytes, inPkts: v.InPkts, outPkts: v.OutPkts,
			inBps: v.InBps, outBps: v.OutBps, inBps1s: v.InBps1s, outBps1s: v.OutBps1s,
			inBps60s: v.InBps60s, outBps60s: v.OutBps60s, onlineMs: v.OnlineMs, live: v.Live,
			topApp: v.TopApp, topAppName: v.TopAppName, topAppBytes: v.TopAppBytes,
			appBytes: v.AppBytes, trunc: v.Trunc, vlan: v.Vlan,
			rate1sValid: v.Rate1sValid, rate60sValid: v.Rate60sValid,
			bridge: v.Bridge, mac: v.Mac, hostname: v.Hostname, vendor: v.Vendor,
			inBlacklist: v.InBlacklist}, nil
	case model.TypeApp:
		v := r.App
		return snapKey{kind: v.T, dev: v.Dev, appID: v.AppID, ipver: v.IPVer,
			appName: v.AppName, appNameZh: v.AppNameZh, appCategory: v.AppCategory,
			appCatID: v.AppCatID, conns: v.Conns, flows: v.Flows, bytes: v.Bytes, pkts: v.Pkts,
			appFlags: v.AppFlags}, nil
	case model.TypeDomain:
		v := r.Domain
		appID := model.Deref(v.AppID)
		return snapKey{kind: v.T, domain: v.Domain, appID: appID, appName: v.AppName,
			appCategory: v.AppCategory, appCatID: v.AppCatID, conns: v.Conns, hits: v.Hits,
			bytes: v.Bytes, urlLive: v.URLLive, trunc: v.Trunc}, nil
	case model.TypePeer:
		v := r.Peer
		appID := model.Deref(v.AppID)
		return snapKey{kind: v.T, dev: v.Dev, peer: v.Peer, appID: appID, ipver: v.IPVer,
			appName: v.AppName, appCategory: v.AppCategory, appCatID: v.AppCatID,
			conns: v.Conns, flows: v.Flows, inBytes: v.InBytes, outBytes: v.OutBytes,
			lastSeen: v.LastSeen}, nil
	}
	return snapKey{}, fmt.Errorf("不是快照类型: %s", r.Kind)
}

// ---------------------------------------------------------------- 事件

const flowInsertSQL = `INSERT INTO flow_events
	(sender, boot, seq, ts, dev, peer, ipver, proto, sport, dport, app_id, app_name,
	 app_name_zh, app_category, app_cat_id, domain, flow_id, app_source, domain_source,
	 sni, host, tls_version, vlan, close_reason, pkts_c2s, pkts_s2c, bytes_c2s,
	 bytes_s2c, bytes_total, dur_ms, first_seen_ms, last_seen_ms, end_ts, tcp_state,
	 rtt_us, clnt_us, mss, retrans_c2s, retrans_s2c, ifname, mac,
	 country, province, city, district, isp, asn, trunc)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
	 $21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,
	 $41,$42,$43,$44,$45,$46,$47,$48)
	ON CONFLICT (sender, boot, seq, ts) DO NOTHING`

func applyFlow(ctx context.Context, tx pgx.Tx, r *model.Record, dims *dimBuffer) (bool, error) {
	f := r.Flow
	c2s := model.Deref(f.BytesC2S)
	s2c := model.Deref(f.BytesS2C)
	total := model.Deref(f.BytesTotal)
	if total == 0 {
		total = c2s + s2c
	}
	ct, err := tx.Exec(ctx, flowInsertSQL,
		r.Sender, r.Boot, r.Seq, r.TSOf(), f.Dev, f.Peer, f.IPVer, f.Proto, f.Sport, f.Dport,
		f.AppID, nullStr(f.AppName), nullStr(f.AppNameZh), nullStr(f.AppCategory), f.AppCatID,
		nullStr(f.Domain), nullStr(f.FlowID), nullStr(f.AppSource), nullStr(f.DomainSource),
		nullStr(f.SNI), nullStr(f.Host), f.TLSVersion, f.VLAN, nullStr(f.CloseReason),
		f.PktsC2S, f.PktsS2C, f.BytesC2S, f.BytesS2C, total, f.DurMs,
		f.FirstSeenMs, f.LastSeenMs, f.EndTS, f.TCPState, f.RTTUs, f.ClntUs, f.MSS,
		f.RetransC2S, f.RetransS2C, nullStr(f.IfName), nullStr(f.Mac),
		nullStr(f.Country), nullStr(f.Province), nullStr(f.City), nullStr(f.District), nullStr(f.ISP), f.ASN, f.Trunc)
	if err != nil {
		return false, fmt.Errorf("写入 flow: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return false, nil
	}
	// 端口维度来自会话事件（快照里没有端口）。bytes_in=下行=s2c。
	agg := aggRow{
		kind:       "port",
		sender:     r.Sender,
		dev:        f.Dev,
		dport:      model.Deref(f.Dport),
		proto:      model.Deref(f.Proto),
		bytesIn:    s2c,
		bytesOut:   c2s,
		bytesTotal: total,
		pkts:       model.Deref(f.PktsC2S) + model.Deref(f.PktsS2C),
		flows:      1,
	}
	if err := upsertAgg(ctx, tx, r.TSOf(), agg); err != nil {
		return false, err
	}
	dims.fromFlow(f)
	return true, nil
}

const dnsInsertSQL = `INSERT INTO dns_events
	(sender, boot, seq, ts, dev, peer, qname, qtype, a, app_id, app_name, app_name_zh, app_category,
	 app_cat_id, rcode, direction, dns_id, query_ts, elapsed_ms, status, answers_count,
	 min_ttl, aaaa, answer_ips, cname, query_size, response_size, tc, mac,
	 country, province, city, district, isp, asn, trunc)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
	 $21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36)
	ON CONFLICT (sender, boot, seq, ts) DO NOTHING`

// dnsAnswerIPsJSON 把 answer_ips 规范成 JSONB 参数：去重、规范 IP 文本、保留首次出现的顺序。
// 非法 IP 与空 IP 不落库，避免把非地址当成应答 IP 参与地图统计；没有有效条目时写 NULL。
func dnsAnswerIPsJSON(answers []model.DNSAnswerIP) ([]byte, error) {
	if len(answers) == 0 {
		return nil, nil
	}
	out := make([]model.DNSAnswerIP, 0, len(answers))
	seen := make(map[string]struct{}, len(answers))
	for _, answer := range answers {
		ip := strings.TrimSpace(answer.IP)
		if ip == "" {
			continue
		}
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		ip = addr.String()
		if _, ok := seen[ip]; ok {
			continue
		}
		seen[ip] = struct{}{}
		answer.IP = ip
		out = append(out, answer)
	}
	if len(out) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func applyDNS(ctx context.Context, tx pgx.Tx, r *model.Record, dims *dimBuffer) (bool, error) {
	d := r.DNS
	answerIPs, err := dnsAnswerIPsJSON(d.AnswerIPs)
	if err != nil {
		return false, fmt.Errorf("序列化 dns answer_ips: %w", err)
	}
	ct, err := tx.Exec(ctx, dnsInsertSQL,
		r.Sender, r.Boot, r.Seq, r.TSOf(), d.Dev, d.Peer, d.QName, d.QType,
		nullStr(d.A), d.AppID, nullStr(d.AppName), nullStr(d.AppNameZh), nullStr(d.AppCategory), d.AppCatID,
		d.RCode, nullStr(d.Direction), d.DNSID, d.QueryTS, d.ElapsedMS, nullStr(d.Status),
		d.AnswersCount, d.MinTTL, nullStr(d.AAAA), jsonArg(answerIPs), nullStr(d.CNAME), d.QuerySize,
		d.ResponseSize, d.TC, nullStr(d.Mac), nullStr(d.Country), nullStr(d.Province),
		nullStr(d.City), nullStr(d.District), nullStr(d.ISP), d.ASN, d.Trunc)
	if err != nil {
		return false, fmt.Errorf("写入 dns: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return false, nil
	}
	dims.fromDNS(d)
	return true, nil
}

const trafficInsertSQL = `INSERT INTO traffic_events
	(sender, boot, seq, ts, schema, wall_time, phase, hit_ts, flow_id, kind, action, mode,
	 policy_id, rule_desc, sched, description, dev, dst, sport, dport, proto, ipver, ifname,
	 app_id, app_name, app_name_zh, app_category, app_cat_id, app_flags, app_source, domain,
	 domain_source, src_mac, src_host, country, province, city, district, isp, asn, geo_iso,
	 geo_source, pipe, pipe_name, ttl_s, pri, tos, duration_ms, first_seen_ms, last_seen_ms,
	 bytes_c2s, bytes_s2c, pkts_c2s, pkts_s2c, rtt_us, clnt_us, mss, retrans_c2s,
	 retrans_s2c, ja3_known, tcp_state, rulepack)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,
	 $11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
	 $21,$22,$23,$24,$25,$26,$27,$28,$29,$30,
	 $31,$32,$33,$34,$35,$36,$37,$38,$39,$40,
	 $41,$42,$43,$44,$45,$46,$47,$48,$49,$50,
	 $51,$52,$53,$54,$55,$56,$57,$58,$59,$60,
	 $61,$62)
	ON CONFLICT (sender, boot, seq, ts) DO NOTHING`

func applyTraffic(ctx context.Context, tx pgx.Tx, r *model.Record) (bool, error) {
	t := r.Traffic
	ct, err := tx.Exec(ctx, trafficInsertSQL,
		r.Sender, r.Boot, r.Seq, r.TSOf(), t.Schema, nullStr(t.WallTime), nullStr(t.Phase),
		t.HitTS, nullStr(t.FlowID), nullStr(t.Kind), nullStr(t.Action), nullStr(t.Mode),
		t.PolicyID, nullStr(t.RuleDesc), nullStr(t.Sched), nullStr(t.Description), t.Dev,
		nullStr(t.Dst), t.Sport, t.Dport, t.Proto, t.IPVer, nullStr(t.IfName), t.AppID,
		nullStr(t.AppName), nullStr(t.AppCName), nullStr(t.AppCategory), t.AppCatID,
		t.AppFlags, nullStr(t.AppSource), nullStr(t.Domain), nullStr(t.DomainSource),
		nullStr(t.SrcMac), nullStr(t.SrcHost), nullStr(t.Country), nullStr(t.Province),
		nullStr(t.City), nullStr(t.District), nullStr(t.ISP), t.ASN, nullStr(t.GeoISO),
		nullStr(t.GeoSource), t.Pipe, nullStr(t.PipeName), t.TTLS, t.Pri, t.TOS,
		t.DurationMS, t.FirstSeenMS, t.LastSeenMS, t.BytesC2S, t.BytesS2C, t.PktsC2S,
		t.PktsS2C, t.RTTUS, t.ClntUS, t.MSS, t.RetransC2S, t.RetransS2C, t.JA3Known,
		t.TCPState, nullStr(t.Rulepack))
	if err != nil {
		return false, fmt.Errorf("写入 traffic: %w", err)
	}
	return ct.RowsAffected() > 0, nil
}

// ---------------------------------------------------------------- 预聚合

type aggRow struct {
	kind        string
	sender      string
	dev         string
	appID       int64
	peer        string
	domain      string
	dport       int
	proto       int
	appName     string
	appNameZh   string
	appCategory string
	bytesIn     int64
	bytesOut    int64
	bytesTotal  int64
	pkts        int64
	flows       int64
	hits        int64
	connsMax    int64
	connsLast   int64
	rateInMax   int64
	rateOutMax  int64
	samples     int
}

var aggBuckets = []struct {
	table string
	unit  time.Duration
}{
	{"agg_1m", time.Minute},
	{"agg_1h", time.Hour},
	{"agg_1d", 24 * time.Hour},
}

func upsertAgg(ctx context.Context, tx pgx.Tx, ts time.Time, a aggRow) error {
	for _, b := range aggBuckets {
		bucket := ts.UTC().Truncate(b.unit)
		sql := fmt.Sprintf(`INSERT INTO %[1]s
			(bucket, kind, sender, dev, app_id, peer, domain, dport, proto, app_name,
			 app_name_zh, app_category, bytes_in, bytes_out, bytes_total, pkts, flows, hits,
			 conns_max, conns_last, rate_in_max, rate_out_max, samples)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23)
			ON CONFLICT (bucket, kind, sender, dev, app_id, peer, domain, dport, proto) DO UPDATE SET
				app_name=CASE WHEN EXCLUDED.app_name<>'' THEN EXCLUDED.app_name ELSE %[1]s.app_name END,
				app_name_zh=CASE WHEN EXCLUDED.app_name_zh<>'' THEN EXCLUDED.app_name_zh ELSE %[1]s.app_name_zh END,
				app_category=CASE WHEN EXCLUDED.app_category<>'' THEN EXCLUDED.app_category ELSE %[1]s.app_category END,
				bytes_in=%[1]s.bytes_in+EXCLUDED.bytes_in,
				bytes_out=%[1]s.bytes_out+EXCLUDED.bytes_out,
				bytes_total=%[1]s.bytes_total+EXCLUDED.bytes_total,
				pkts=%[1]s.pkts+EXCLUDED.pkts,
				flows=%[1]s.flows+EXCLUDED.flows,
				hits=%[1]s.hits+EXCLUDED.hits,
				conns_max=GREATEST(%[1]s.conns_max, EXCLUDED.conns_max),
				conns_last=EXCLUDED.conns_last,
				rate_in_max=GREATEST(%[1]s.rate_in_max, EXCLUDED.rate_in_max),
				rate_out_max=GREATEST(%[1]s.rate_out_max, EXCLUDED.rate_out_max),
				samples=%[1]s.samples+EXCLUDED.samples`, b.table)
		if _, err := tx.Exec(ctx, sql,
			bucket, a.kind, a.sender, a.dev, a.appID, a.peer, a.domain, a.dport, a.proto,
			a.appName, a.appNameZh, a.appCategory, a.bytesIn, a.bytesOut, a.bytesTotal,
			a.pkts, a.flows, a.hits, a.connsMax, a.connsLast, a.rateInMax, a.rateOutMax,
			a.samples); err != nil {
			return fmt.Errorf("写 %s: %w", b.table, err)
		}
	}
	return nil
}

// ---------------------------------------------------------------- 维度缓冲

type appDim struct {
	name, nameZh, category string
	catID, flags           *int
	lastSeen               time.Time
}

type domainDim struct {
	appID    *int64
	appName  string
	lastSeen time.Time
}

type dimBuffer struct {
	apps    map[int64]appDim
	domains map[string]domainDim
	ifaces  map[[2]string]time.Time
	devices map[string]time.Time
}

func newDimBuffer() *dimBuffer {
	return &dimBuffer{
		apps:    map[int64]appDim{},
		domains: map[string]domainDim{},
		ifaces:  map[[2]string]time.Time{},
		devices: map[string]time.Time{},
	}
}

func (d *dimBuffer) touchDevice(sender string, ts time.Time) {
	if cur, ok := d.devices[sender]; !ok || ts.After(cur) {
		d.devices[sender] = ts
	}
}

func (d *dimBuffer) fromSnapshot(r *model.Record, k snapKey) {
	if k.appID > 0 {
		d.apps[k.appID] = appDim{name: k.appName, nameZh: k.appNameZh, category: k.appCategory,
			catID: k.appCatID, lastSeen: r.TSOf()}
	}
	if k.domain != "" {
		var appID *int64
		if k.appID > 0 {
			appID = &k.appID
		}
		d.domains[k.domain] = domainDim{appID: appID, appName: k.appName, lastSeen: r.TSOf()}
	}
}

func (d *dimBuffer) fromFlow(f *model.Flow) {
	if f.AppID != nil && *f.AppID > 0 {
		d.apps[*f.AppID] = appDim{name: f.AppName, nameZh: f.AppNameZh,
			category: f.AppCategory, catID: f.AppCatID}
	}
	if f.Domain != "" {
		d.domains[f.Domain] = domainDim{appID: f.AppID, appName: f.AppName}
	}
	if f.IfName != "" {
		k := [2]string{f.Sender, f.IfName}
		ts := time.Unix(f.TS, 0).UTC()
		if cur, ok := d.ifaces[k]; !ok || ts.After(cur) {
			d.ifaces[k] = ts
		}
	}
}

func (d *dimBuffer) fromDNS(v *model.DNS) {
	if v.AppID != nil && *v.AppID > 0 {
		d.apps[*v.AppID] = appDim{name: v.AppName, category: v.AppCategory, catID: v.AppCatID}
	}
	if v.QName != "" {
		d.domains[v.QName] = domainDim{appID: v.AppID, appName: v.AppName}
	}
}

func (d *dimBuffer) flush(ctx context.Context, tx pgx.Tx) error {
	for id, a := range d.apps {
		last := a.lastSeen
		if last.IsZero() {
			last = time.Now().UTC()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO apps
			(app_id, name, name_zh, category, cat_id, flags, first_seen, last_seen)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$7)
			ON CONFLICT (app_id) DO UPDATE SET
				name=CASE WHEN EXCLUDED.name<>'' THEN EXCLUDED.name ELSE apps.name END,
				name_zh=CASE WHEN EXCLUDED.name_zh<>'' THEN EXCLUDED.name_zh ELSE apps.name_zh END,
				category=CASE WHEN EXCLUDED.category<>'' THEN EXCLUDED.category ELSE apps.category END,
				cat_id=COALESCE(EXCLUDED.cat_id, apps.cat_id),
				flags=COALESCE(EXCLUDED.flags, apps.flags),
				last_seen=GREATEST(apps.last_seen, EXCLUDED.last_seen)`,
			id, a.name, a.nameZh, a.category, a.catID, a.flags, last); err != nil {
			return fmt.Errorf("upsert app %d: %w", id, err)
		}
	}
	for domain, dd := range d.domains {
		last := dd.lastSeen
		if last.IsZero() {
			last = time.Now().UTC()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO domains
			(domain, app_id, app_name, first_seen, last_seen) VALUES ($1,$2,$3,$4,$4)
			ON CONFLICT (domain) DO UPDATE SET
				app_id=COALESCE(EXCLUDED.app_id, domains.app_id),
				app_name=COALESCE(NULLIF(EXCLUDED.app_name,''), domains.app_name),
				last_seen=GREATEST(domains.last_seen, EXCLUDED.last_seen)`,
			domain, dd.appID, nullStr(dd.appName), last); err != nil {
			return fmt.Errorf("upsert domain %s: %w", domain, err)
		}
	}
	for k, ts := range d.ifaces {
		if _, err := tx.Exec(ctx, `INSERT INTO interfaces
			(sender, ifname, first_seen, last_seen) VALUES ($1,$2,$3,$3)
			ON CONFLICT (sender, ifname) DO UPDATE SET last_seen=GREATEST(interfaces.last_seen, EXCLUDED.last_seen)`,
			k[0], k[1], ts); err != nil {
			return fmt.Errorf("upsert interface %s/%s: %w", k[0], k[1], err)
		}
	}
	for sender, ts := range d.devices {
		if _, err := tx.Exec(ctx, `INSERT INTO devices (sender, first_seen, last_seen)
			VALUES ($1,$2,$2)
			ON CONFLICT (sender) DO UPDATE SET last_seen=GREATEST(devices.last_seen, EXCLUDED.last_seen)`,
			sender, ts); err != nil {
			return fmt.Errorf("upsert device %s: %w", sender, err)
		}
	}
	return nil
}

// ---------------------------------------------------------------- 小工具

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// nullableInt64 把「未上报」保留为 SQL NULL，避免把缺失当成真实的 0 峰值。
func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
