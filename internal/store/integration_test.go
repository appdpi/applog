package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

// 集成测试需要一个独立的测试库：
//
//	测试库必须是 PostgreSQL + TimescaleDB（先 CREATE EXTENSION timescaledb CASCADE）。
//	APPLOG_TEST_DSN='postgres://applog@127.0.0.1:55432/applog_ts?sslmode=disable' go test ./internal/store/
//
// 未设置 APPLOG_TEST_DSN 时跳过，保证 go test ./... 在无数据库环境也能通过。
func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("APPLOG_TEST_DSN")
	if dsn == "" {
		t.Skip("未设置 APPLOG_TEST_DSN，跳过 PostgreSQL 集成测试")
	}
	time.Local = time.UTC
	ctx := context.Background()
	st, err := Open(ctx, Options{
		DSN: dsn, RetentionFlowDays: 30, RetentionSnapshotDays: 365,
		SnapshotKinds: os.Getenv("APPLOG_TEST_SNAPSHOT_KINDS"),
	})
	if err != nil {
		t.Fatalf("连接测试库: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("迁移: %v", err)
	}
	_, err = st.pool.Exec(ctx, `TRUNCATE devices, apps, domains, interfaces, ingest_batches,
		ingest_errors, snapshot_state, flow_events, dns_events, traffic_events, snapshots_1m,
		agg_1m, agg_1h, agg_1d, device_assets, peer_geo, export_jobs, saved_views, report_schedules, audit_log, mcp_tokens`)
	if err != nil {
		t.Fatalf("清空测试库: %v", err)
	}
	return st
}

// 固定“收到时间”，让 fixture 不随墙钟过期。
var fixtureReceived = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)

func ingestDir(t *testing.T, st *Store, dir string, received time.Time) IngestResult {
	t.Helper()
	ctx := context.Background()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取 %s: %v", dir, err)
	}
	var recs []*model.Record
	var rejects []model.Reject
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".jsonl" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		start := 0
		for i := 0; i <= len(b); i++ {
			if i < len(b) && b[i] != '\n' {
				continue
			}
			line := b[start:i]
			start = i + 1
			if len(line) == 0 {
				continue
			}
			rec, err := model.ParseLine(line)
			if err != nil {
				rejects = append(rejects, model.Reject{Line: string(line), Reason: err.Error()})
				continue
			}
			recs = append(recs, rec)
		}
	}
	res, err := st.Ingest(ctx, recs, rejects, BatchMeta{
		RemoteAddr: "test", ContentEncoding: "gzip", ReceivedAt: received,
	})
	if err != nil {
		t.Fatalf("ingest %s: %v", dir, err)
	}
	return res
}

func fixturePath(parts ...string) string {
	all := append([]string{"..", "..", "tests", "fixtures"}, parts...)
	return filepath.Join(all...)
}

func TestIntegrationIngestIdempotentAndQuery(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()

	// 1) 真实 appdpi 样例 + 派生的第二拍快照 + 契约里的 traffic 样例。
	real := ingestDir(t, st, fixturePath("real"), fixtureReceived)
	derived := ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	contract := ingestDir(t, st, fixturePath("contract"), fixtureReceived)
	if real.Accepted != 17 || real.Duplicates != 0 || real.Rejected != 0 {
		t.Fatalf("real=%+v", real)
	}
	if derived.Accepted != 12 || derived.Duplicates != 0 {
		t.Fatalf("derived=%+v", derived)
	}
	if contract.Accepted != 1 {
		t.Fatalf("contract=%+v", contract)
	}

	// 2) 重复投递：全部按幂等键去重，聚合不重复计数。
	dup := ingestDir(t, st, fixturePath("real"), fixtureReceived)
	if dup.Duplicates != 16 || dup.Accepted != 1 { // meta 无去重表，重复 upsert
		t.Fatalf("重复投递统计不对: %+v", dup)
	}
	dup2 := ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	if dup2.Duplicates != 12 || dup2.Accepted != 0 {
		t.Fatalf("重复投递统计不对: %+v", dup2)
	}

	var devIn, devOut, devTotal int64
	if err := st.pool.QueryRow(ctx, `SELECT COALESCE(sum(bytes_in),0), COALESCE(sum(bytes_out),0),
		COALESCE(sum(bytes_total),0) FROM agg_1m WHERE kind='dev'`).Scan(&devIn, &devOut, &devTotal); err != nil {
		t.Fatal(err)
	}
	if devIn != 14336 || devOut != 14336 || devTotal != 28672 {
		t.Fatalf("dev 聚合不是 14336/14336/28672: %d/%d/%d", devIn, devOut, devTotal)
	}
	var snapCount int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM snapshots_1m`).Scan(&snapCount); err != nil {
		t.Fatal(err)
	}
	if snapCount != 24 { // 每拍 12 条（ip/app/domain/peer 各 3），两拍共 24
		t.Fatalf("snapshots=%d，期望 24", snapCount)
	}

	// 3) 总览查询。
	from := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	ov, err := st.Overview(ctx, from, to, "", "")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.KPI.BytesIn != 14336 || ov.KPI.BytesOut != 14336 {
		t.Fatalf("kpi bytes=%+v", ov.KPI)
	}
	if ov.KPI.Sessions != 3 || ov.KPI.DNS != 1 || ov.KPI.Traffic != 1 {
		t.Fatalf("kpi 计数=%+v", ov.KPI)
	}
	if ov.KPI.PeakConns != 4 || ov.KPI.PeakInBps != 1092 {
		t.Fatalf("峰值=%+v", ov.KPI)
	}
	if len(ov.TopApps) != 3 || ov.TopApps[0].Label != "网易邮箱" || ov.TopApps[0].BytesTotal != 12288 {
		t.Fatalf("top_apps=%+v", ov.TopApps)
	}
	if len(ov.Trend) == 0 {
		t.Fatal("趋势为空")
	}
	if len(ov.Protocols) != 2 {
		t.Fatalf("协议分布=%+v", ov.Protocols)
	}

	// 4) Top 分页 + 搜索。
	top, err := st.Top(ctx, TopQuery{Dim: "app", Metric: "bytes", From: from, To: to, Page: 1, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if top.Total != 3 || len(top.Rows) != 2 || top.Rows[0].Key != "537" {
		t.Fatalf("top=%+v", top)
	}
	top2, err := st.Top(ctx, TopQuery{Dim: "app", Metric: "bytes", From: from, To: to, Page: 2, Limit: 2})
	if err != nil || len(top2.Rows) != 1 {
		t.Fatalf("第二页=%+v err=%v", top2, err)
	}
	search, err := st.Top(ctx, TopQuery{Dim: "app", Search: "快手", From: from, To: to, Page: 1, Limit: 20})
	if err != nil || search.Total != 1 {
		t.Fatalf("搜索=%+v err=%v", search, err)
	}

	// 4.1) 内网设备维度：dev 过滤进入 Top 与总览。
	devTop, err := st.Top(ctx, TopQuery{Dim: "app", Metric: "bytes", From: from, To: to,
		Dev: "192.168.1.101", Page: 1, Limit: 20})
	if err != nil || devTop.Total != 1 || devTop.Rows[0].Key != "537" {
		t.Fatalf("dev 过滤 Top=%+v err=%v", devTop, err)
	}
	ovDev, err := st.Overview(ctx, from, to, "", "192.168.1.101")
	if err != nil {
		t.Fatal(err)
	}
	if ovDev.KPI.BytesIn != 8192 || ovDev.KPI.BytesOut != 4096 || ovDev.KPI.Sessions != 1 {
		t.Fatalf("dev 过滤 KPI=%+v", ovDev.KPI)
	}

	// 5) 会话 keyset 分页。
	p1, err := st.Sessions(ctx, SessionFilter{From: from, To: to, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Rows) != 2 || !p1.HasMore {
		t.Fatalf("第一页=%+v", p1)
	}
	last := p1.Rows[len(p1.Rows)-1]
	p2, err := st.Sessions(ctx, SessionFilter{From: from, To: to, Limit: 2,
		CursorTS: last.TS, CursorID: last.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Rows) != 1 || p2.HasMore {
		t.Fatalf("第二页=%+v", p2)
	}
	if p2.Rows[0].ID == p1.Rows[0].ID || p2.Rows[0].ID == p1.Rows[1].ID {
		t.Fatal("分页出现重复行")
	}

	// 6) DNS / traffic / 设备 / 质量。
	dns, err := st.DNS(ctx, DNSFilter{From: from, To: to, QName: "kuaishou", Limit: 10})
	if err != nil || len(dns.Rows) != 1 || dns.Rows[0].QName != "www.kuaishou.com" {
		t.Fatalf("dns=%+v err=%v", dns, err)
	}
	tr, err := st.Traffic(ctx, TrafficFilter{From: from, To: to, Limit: 10})
	if err != nil || len(tr.Rows) != 1 || tr.Rows[0].Mode != "dryrun" {
		t.Fatalf("traffic=%+v err=%v", tr, err)
	}
	devs, err := st.Devices(ctx)
	if err != nil || len(devs) != 1 || devs[0].Rulepack != "20261204.153410" {
		t.Fatalf("devices=%+v err=%v", devs, err)
	}
	q, err := st.Quality(ctx, fixtureReceived.Add(-time.Hour), fixtureReceived.Add(time.Hour))
	if err != nil || q.Batches != 5 || q.Records != 59 {
		t.Fatalf("quality=%+v err=%v", q, err)
	}

	// 7) 采样声明：1 表示全量。
	if ov.Sampled {
		t.Fatal("sampling=1 不应标记为采样")
	}
}

// 60 秒快照的增量必须按累计 counter 差计算，而不是直接用 in_bps。
func TestIntegrationRateFromCounters(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	res := ingestDir(t, st, fixturePath("real"), fixtureReceived)
	if res.Accepted == 0 {
		t.Fatal("首要 fixture 未入库")
	}
	ingestDir(t, st, fixturePath("derived"), fixtureReceived)

	var rateIn, rateOut int64
	if err := st.pool.QueryRow(ctx, `SELECT COALESCE(max(rate_in_max),0), COALESCE(max(rate_out_max),0)
		FROM agg_1m WHERE kind='dev' AND dev='192.168.1.101'`).Scan(&rateIn, &rateOut); err != nil {
		t.Fatal(err)
	}
	// 60 秒内 +8192 字节 => 8192*8/60 = 1092 bps。
	if rateIn != 1092 || rateOut != 546 {
		t.Fatalf("rate_in=%d rate_out=%d，期望 1092/546", rateIn, rateOut)
	}
}

func TestIntegrationQualityRecentErrors(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	_, err := st.Ingest(ctx, nil, []model.Reject{{
		Reason: "测试死信", Sender: "s", Type: "flow", Seq: 9,
	}}, BatchMeta{ReceivedAt: fixtureReceived})
	if err != nil {
		t.Fatal(err)
	}
	q, err := st.Quality(ctx, fixtureReceived.Add(-time.Hour), fixtureReceived.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(q.RecentErrors) != 1 || q.RecentErrors[0].Reason != "测试死信" ||
		q.RecentErrors[0].Seq == nil || *q.RecentErrors[0].Seq != 9 {
		t.Fatalf("recent_errors=%+v", q.RecentErrors)
	}
}

// 30 天区间必须走天聚合，且 Top 的服务端排序按聚合列生效。
func TestIntegrationMonthlyAndTopSort(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if res := ingestDir(t, st, fixturePath("real"), fixtureReceived); res.Accepted == 0 {
		t.Fatal("fixture 未入库")
	}
	// 第二拍快照才会产生累计量增量，Top 依赖这些聚合。
	ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	from := fixtureReceived.AddDate(0, 0, -30)
	to := fixtureReceived.Add(time.Hour)
	ov, err := st.Overview(ctx, from, to, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if ov.Interval != "day" {
		t.Fatalf("30 天区间粒度=%s，期望 day", ov.Interval)
	}
	out, err := st.Top(ctx, TopQuery{
		Dim: "app", Metric: "bytes", From: from, To: to,
		Sort: "pkts", Order: "asc", Page: 1, Limit: 200,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Rows) < 2 {
		t.Fatalf("Top 行数=%d，期望至少 2 行", len(out.Rows))
	}
	for i := 1; i < len(out.Rows); i++ {
		if out.Rows[i-1].Pkts > out.Rows[i].Pkts {
			t.Fatalf("pkts 升序被破坏: %d > %d", out.Rows[i-1].Pkts, out.Rows[i].Pkts)
		}
	}
}
