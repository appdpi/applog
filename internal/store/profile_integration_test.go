package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestIntegrationProfiles 覆盖四类画像的对象过滤、地图模式与 DNS legacy 标记。
func TestIntegrationProfiles(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()

	ingestDir(t, st, fixturePath("real"), fixtureReceived)
	ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	ingestDir(t, st, fixturePath("contract"), fixtureReceived)

	// 设备/应用地图读 peer_geo 最新态；域名应答地图在 peer_geo 缺失时会回退 flow 地理。
	base := time.Unix(1796682553, 0).UTC()
	for _, row := range []struct {
		peer, country, province, iso string
	}{
		{"93.184.216.34", "美国", "加利福尼亚", "US"},
		{"220.181.12.1", "中国", "北京", "CN"},
		{"8.8.8.8", "中国", "", "CN"},
	} {
		if _, err := st.pool.Exec(ctx, `INSERT INTO peer_geo
			(sender, peer, country, province, geo_iso, geo_source, last_ts)
			VALUES ('a1d23ca8e06b',$1,$2,$3,$4,'test',$5)
			ON CONFLICT (sender, peer) DO UPDATE SET
			country=excluded.country, province=excluded.province, geo_iso=excluded.geo_iso,
			geo_source=excluded.geo_source, last_ts=excluded.last_ts`,
			row.peer, row.country, row.province, row.iso, base); err != nil {
			t.Fatalf("写入 peer_geo: %v", err)
		}
	}

	from, to := base.Add(-time.Hour), base.Add(time.Hour)

	// 设备画像：快照 KPI、flow 构成、世界地图。
	device, err := st.LoadProfile(ctx, "device", "192.168.1.100", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if device.Title != "192.168.1.100" || len(device.KPI) != 5 {
		t.Fatalf("设备画像头部/KPI 异常: %+v", device.KPI)
	}
	if sectionByKey(t, device, "device-app-duration").Scatter == nil {
		t.Fatalf("设备画像缺少应用散点: %+v", device.Sections)
	}
	for _, key := range []string{"device-apps", "device-domains", "device-peers", "device-protocols", "device-ports"} {
		if sec := sectionByKey(t, device, key); len(sec.Rows) == 0 {
			t.Fatalf("设备画像缺少维度 %s: %+v", key, sec)
		}
	}
	totalFlowBytes := queryInt(t, st, ctx, `SELECT COALESCE(sum(bytes_total),0) FROM flow_events
		WHERE dev='192.168.1.100' AND ts>=$1 AND ts<$2`, from, to)
	for _, key := range []string{"device-app-trend", "device-category-trend"} {
		sec := sectionByKey(t, device, key)
		if len(sec.Series) == 0 {
			t.Fatalf("设备画像缺少分组趋势 %s: %+v", key, sec)
		}
		var trendBytes float64
		for _, series := range sec.Series {
			if len(series.Points) == 0 {
				t.Fatalf("分组趋势 %s 系列 %s 没有点", key, series.Key)
			}
			for _, point := range series.Points {
				trendBytes += point.Value
			}
		}
		if int64(trendBytes) != totalFlowBytes {
			t.Fatalf("分组趋势 %s 总量不等于设备 flow 合计: trend=%v flow=%d", key, trendBytes, totalFlowBytes)
		}
	}
	geo := mapSection(t, device)
	world := viewOf(t, geo, "world")
	if world.Mode != "world" || world.Coverage.Total < 1 || world.Coverage.Mapped != 1 {
		t.Fatalf("设备世界地图异常: %+v", world)
	}
	if len(world.Rows) == 0 || world.Rows[0].Country != "美国" || len(world.Rows[0].Top) == 0 {
		t.Fatalf("设备世界地图行异常: %+v", world.Rows)
	}
	if geo.DefaultScope != "world" || viewOf(t, geo, "china").Mode != "none" {
		t.Fatalf("设备默认视角/中国视角异常: %+v", geo)
	}
	apps := sectionByKey(t, device, "device-apps")
	var appSum float64
	for _, row := range apps.Rows {
		appSum += row.Value
	}
	if int64(appSum) != totalFlowBytes || len(apps.Rows) == 0 {
		t.Fatalf("应用构成分母不等于设备 flow 合计: 行合计=%v flow=%d", appSum, totalFlowBytes)
	}

	// 中国模式：全部公网对端在国内且有省级信息。
	china, err := st.LoadProfile(ctx, "device", "192.168.1.101", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	geo = mapSection(t, china)
	chinaView := viewOf(t, geo, "china")
	if geo.DefaultScope != "china" || chinaView.Mode != "china" || len(chinaView.Rows) != 1 || chinaView.Rows[0].Province != "北京市" {
		t.Fatalf("中国地图异常: %+v", geo)
	}

	// 列表回退：全部在中国但没有任何省级信息。
	list, err := st.LoadProfile(ctx, "device", "192.168.1.102", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	geo = mapSection(t, list)
	listView := viewOf(t, geo, "china")
	if listView.Mode != "list" || listView.Coverage.NoProvince == 0 || listView.Coverage.Mapped != 0 {
		t.Fatalf("省级缺失回退异常: %+v", listView)
	}
	if viewOf(t, geo, "world").Mode != "world" {
		t.Fatalf("省级缺失时全球视角仍应可用: %+v", geo)
	}

	// 没有任何可入图对象：地图模式必须是 none，而不是空地图或伪造落点。
	empty, err := st.LoadProfile(ctx, "device", "10.0.0.99", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	geo = mapSection(t, empty)
	for _, scope := range []string{"world", "china"} {
		view := viewOf(t, geo, scope)
		if view.Mode != "none" || view.Coverage.Total != 0 || view.Coverage.Mapped != 0 {
			t.Fatalf("无可入图对象应返回 none: %s %+v", scope, view)
		}
	}

	// 应用画像：对象过滤与各类构成都不为空，地图按同一对端口径。
	app, err := st.LoadProfile(ctx, "app", "2239", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if app.Title != "流利说" || len(app.KPI) != 5 || len(sectionByKey(t, app, "app-devices").Rows) == 0 {
		t.Fatalf("应用画像异常: %+v", app.KPI)
	}
	if len(sectionByKey(t, app, "app-trend-packets").Series) == 0 || len(sectionByKey(t, app, "app-peers").Rows) == 0 {
		t.Fatalf("应用趋势/对端构成异常: %+v", app.Sections)
	}
	for _, sec := range app.Sections {
		if sec.Key == "app-trend-sessions" {
			t.Fatalf("应用画像不应再返回会话数趋势: %+v", sec)
		}
	}
	for _, sec := range app.Sections {
		if sec.Key == "app-category" {
			t.Fatalf("应用画像不应再返回分类对照图: %+v", sec)
		}
	}
	if geo = mapSection(t, app); viewOf(t, geo, "world").Mode != "world" || viewOf(t, geo, "china").Mode != "none" {
		t.Fatalf("应用地图异常: %+v", geo)
	}

	// 对端画像只有折线图与圆环图，不生成地图。
	peer, err := st.LoadProfile(ctx, "peer", "93.184.216.34", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if peer.Identity.Geo == nil || peer.Identity.Geo.Country != "美国" || len(peer.KPI) != 5 {
		t.Fatalf("对端位置事实/KPI 异常: %+v %+v", peer.Identity, peer.KPI)
	}
	for _, sec := range peer.Sections {
		if sec.Type == "map" {
			t.Fatalf("对端画像不应生成地图: %+v", sec)
		}
	}

	// 域名画像：fixture 的 DNS 行没有 direction，必须显式标 legacy，不能伪装成查询或应答。
	domain, err := st.LoadProfile(ctx, "domain", "www.kuaishou.com", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(domain.KPI) != 5 {
		t.Fatalf("域名画像应只保留五个 KPI: %+v", domain.KPI)
	}
	for _, kpi := range domain.KPI {
		if kpi.Key == "legacy" {
			t.Fatalf("legacy DNS 行不应作为 KPI 磁贴: %+v", kpi)
		}
	}
	if domain.KPI[0].Value != 0 || domain.KPI[1].Value != 0 {
		t.Fatalf("legacy DNS 行不应计入查询/应答: %+v", domain.KPI[:2])
	}
	if len(domain.Warnings) != 1 || !strings.Contains(domain.Warnings[0], "1 条") {
		t.Fatalf("legacy DNS 行应给出数据提示: %+v", domain.Warnings)
	}

	// 精确 qname 过滤应排除 .lan 这类子串/后缀命中。
	exact, err := st.DNS(ctx, DNSFilter{From: from, To: to, QName: "www.kuaishou.com", QNameExact: true, Limit: 10})
	if err != nil || len(exact.Rows) != 1 || exact.Rows[0].QName != "www.kuaishou.com" {
		t.Fatalf("DNS 精确过滤异常: %+v %v", exact.Rows, err)
	}

	// 能力声明关闭 flow/dns：不能用历史 flow/dns 数据伪装成当前可用。
	if _, err := st.pool.Exec(ctx, `UPDATE devices SET capabilities_by_type='{"ip":{}}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	appOff, err := st.LoadProfile(ctx, "app", "2239", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(appOff.Sections) != 0 {
		t.Fatalf("flow 关闭时应用画像不应有 flow 区块: %+v", appOff.Sections)
	}
	for _, kpi := range appOff.KPI {
		if !kpi.Missing {
			t.Fatalf("flow 关闭时应用 KPI 未标缺失: %+v", kpi)
		}
	}
	deviceOff, err := st.LoadProfile(ctx, "device", "192.168.1.100", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(deviceOff.Sections) != 1 || deviceOff.Sections[0].Key != "device-trend" {
		t.Fatalf("flow 关闭时设备画像应只保留快照趋势: %+v", deviceOff.Sections)
	}
	domainOff, err := st.LoadProfile(ctx, "domain", "www.kuaishou.com", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(domainOff.Sections) != 0 {
		t.Fatalf("DNS 关闭时域名画像不应有 DNS 区块: %+v", domainOff.Sections)
	}
	for _, kpi := range domainOff.KPI {
		if !kpi.Missing {
			t.Fatalf("DNS 关闭时域名 KPI 未标缺失: %+v", kpi)
		}
	}
	peerOff, err := st.LoadProfile(ctx, "peer", "93.184.216.34", from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, sec := range peerOff.Sections {
		if sec.Key == "peer-devices" || sec.Key == "peer-apps" || sec.Key == "peer-protocols" || sec.Key == "peer-ports" {
			t.Fatalf("flow 关闭时对端画像不应有 flow 构成: %+v", sec)
		}
	}
}

// TestIntegrationDomainGeoFlowFallback 验证 DNS 应答 IP 没有 peer_geo 时，
// 域名的应答地理分布会回退到同一 IP 最近一次 flow 的地理，而不是直接空白。
func TestIntegrationDomainGeoFlowFallback(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC)
	sender := "geo-fallback"
	const peer = "139.170.154.23"
	const qname = "geo-fallback.example"

	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
		(sender, boot, seq, ts, dev, peer, country, province, city, isp, bytes_total)
		VALUES ($1, 1, 1, $2, 'dev', $3, '中国', '青海', '海东', '中国联通', 1024)`,
		sender, ts, peer); err != nil {
		t.Fatalf("写入 flow: %v", err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO dns_events
		(sender, boot, seq, ts, dev, peer, qname, qtype, a, direction, rcode)
		VALUES ($1, 1, 1, $2, 'dev', '192.168.1.1', $3, 1, $4, 'response', 0)`,
		sender, ts, qname, peer); err != nil {
		t.Fatalf("写入 dns: %v", err)
	}

	from, to := ts.Add(-time.Hour), ts.Add(time.Hour)
	profile, err := st.LoadProfile(ctx, "domain", qname, from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	geo := mapSection(t, profile)
	world := viewOf(t, geo, "world")
	if world.Coverage.Total != 1 || world.Coverage.Mapped != 1 || len(world.Rows) != 1 {
		t.Fatalf("域名应答地理应按 flow 回退覆盖该 IP: %+v", world)
	}
	if world.Rows[0].Country != "中国" {
		t.Fatalf("域名应答地理回退值异常: %+v", world.Rows)
	}
	china := viewOf(t, geo, "china")
	if china.Mode != "china" || len(china.Rows) != 1 || china.Rows[0].Province != "青海省" {
		t.Fatalf("域名应答地理的省级信息异常: %+v", china)
	}

	dns, err := st.DNS(ctx, DNSFilter{From: from, To: to, QName: qname, QNameExact: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(dns.Rows) != 1 || dns.Rows[0].ACountry != "中国" || dns.Rows[0].AProvince != "青海" {
		t.Fatalf("DNS 明细的应答 IP 归属地回退异常: %+v", dns.Rows)
	}
	if len(dns.Rows[0].AnswerIPs) != 1 || dns.Rows[0].AnswerIPs[0].IP != peer ||
		dns.Rows[0].AnswerIPs[0].Country != "中国" || dns.Rows[0].AnswerIPs[0].Province != "青海" {
		t.Fatalf("旧 DNS 行的应答列表未补齐 A 的回退地理: %+v", dns.Rows[0].AnswerIPs)
	}
}

func mapSection(t *testing.T, profile ProfileResponse) ProfileGeo {
	t.Helper()
	for _, sec := range profile.Sections {
		if sec.Type == "map" && sec.Geo != nil {
			return *sec.Geo
		}
	}
	t.Fatalf("画像缺少地图区块: %s", profile.Kind)
	return ProfileGeo{}
}

func viewOf(t *testing.T, geo ProfileGeo, scope string) ProfileGeoView {
	t.Helper()
	view, ok := geo.Scopes[scope]
	if !ok {
		t.Fatalf("地图缺少 %s 视角: %+v", scope, geo)
	}
	return view
}

func sectionByKey(t *testing.T, profile ProfileResponse, key string) ProfileSection {
	t.Helper()
	for _, sec := range profile.Sections {
		if sec.Key == key {
			return sec
		}
	}
	t.Fatalf("画像缺少区块 %s: %s", key, profile.Kind)
	return ProfileSection{}
}

func queryInt(t *testing.T, st *Store, ctx context.Context, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("查询 %s: %v", sql, err)
	}
	return n
}
