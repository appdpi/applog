package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

// TestIntegrationDNSAnswerIPs 覆盖 answer_ips 的入库去重、API 返回、应答 IP TopN
// 与地图口径：新数据只使用逐 IP 自带的归属地，缺失地理保持无地理；查询数按
// DNS 应答记录去重，不按多个应答 IP 重复累计。
func TestIntegrationDNSAnswerIPs(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := fixtureReceived
	sender := "s-answer-ips"
	const (
		qname = "answers.example"
		a1    = "203.0.113.10"
		a2    = "203.0.113.11"
		a3    = "203.0.113.12"
		a4    = "203.0.113.13"
		a5    = "198.51.100.20"
		a6    = "2001:db8::10"
	)
	env := func(seq int64, at time.Time) model.Envelope {
		return model.Envelope{V: 1, T: "dns", Seq: seq, TS: at.Unix(), Sender: sender, Boot: 1}
	}
	queryType, rcode := 1, 0
	firstEnv := env(1, ts)
	first := &model.Record{Envelope: firstEnv, Kind: model.TypeDNS, DNS: &model.DNS{
		Envelope: firstEnv, Dev: "10.0.0.8", Peer: "1.1.1.1", QName: qname,
		QType: &queryType, RCode: &rcode, Direction: "response", Status: "ok",
		A: a1, AAAA: a6,
		// 顶层地理是 resolver 位置，不能被当成应答 IP 的地理。
		Country: "IANA",
		AnswerIPs: []model.DNSAnswerIP{
			{IP: a1, Country: "中国", Province: "广东省", City: "深圳市", ISP: "测试运营商", GeoISO: "CN"},
			{IP: a2, Country: "中国", Province: "广东省", City: "深圳市"},
			{IP: a3, Country: "美国", Province: "加利福尼亚", GeoISO: "US"},
			{IP: a1, Country: "美国", Province: "加利福尼亚", GeoISO: "US"},
			{IP: a5},
			{IP: "2001:0db8:0000:0000:0000:0000:0000:0010", Country: "中国", Province: "北京"},
		},
	}}
	secondEnv := env(2, ts.Add(time.Second))
	second := &model.Record{Envelope: secondEnv, Kind: model.TypeDNS, DNS: &model.DNS{
		Envelope: secondEnv, Dev: "10.0.0.8", Peer: "1.1.1.1", QName: qname,
		QType: &queryType, RCode: &rcode, Direction: "response", Status: "ok",
		A: a1,
		AnswerIPs: []model.DNSAnswerIP{
			{IP: a1, Country: "中国", Province: "广东省", City: "深圳市"},
			{IP: a4, Country: "中国", Province: "北京"},
		},
	}}
	if _, err := st.Ingest(ctx, []*model.Record{first, second}, nil, BatchMeta{ReceivedAt: ts}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `UPDATE devices SET capabilities_by_type='{"dns":["answer_ips"]}'::jsonb
		WHERE sender=$1`, sender); err != nil {
		t.Fatalf("声明采集端 DNS 能力: %v", err)
	}
	// 即使 peer_geo 有 A5 的记录，新 answer_ips 中的 A5 也不应被回填；其地理就是缺失。
	if _, err := st.pool.Exec(ctx, `INSERT INTO peer_geo
		(sender, peer, country, province, geo_iso, geo_source, last_ts)
		VALUES ($1,$2,'中国','广东','CN','test',$3)`, sender, a5, ts); err != nil {
		t.Fatalf("写入 peer_geo: %v", err)
	}

	from, to := ts.Add(-time.Hour), ts.Add(time.Hour)
	dns, err := st.DNS(ctx, DNSFilter{From: from, To: to, QName: qname, QNameExact: true, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(dns.Rows) != 2 {
		t.Fatalf("DNS 行数=%d，期望 2", len(dns.Rows))
	}
	var firstRow, secondRow *DNSRow
	for i := range dns.Rows {
		switch {
		case dns.Rows[i].TS.Equal(ts):
			firstRow = &dns.Rows[i]
		case dns.Rows[i].TS.Equal(ts.Add(time.Second)):
			secondRow = &dns.Rows[i]
		}
	}
	if firstRow == nil || secondRow == nil {
		t.Fatalf("找不到按时间区分的 DNS 行: %+v", dns.Rows)
	}
	if len(firstRow.AnswerIPs) != 5 || firstRow.A != a1 || firstRow.AAAA != a6 {
		t.Fatalf("全部应答 IP/兼容字段异常: %+v", firstRow)
	}
	wantIPs := []string{a1, a2, a3, a5, a6}
	for i, want := range wantIPs {
		if firstRow.AnswerIPs[i].IP != want {
			t.Fatalf("answer_ips 第 %d 项=%q，期望 %q: %+v", i, firstRow.AnswerIPs[i].IP, want, firstRow.AnswerIPs)
		}
	}
	if firstRow.AnswerIPs[0].Country != "中国" || firstRow.AnswerIPs[0].Province != "广东省" ||
		firstRow.AnswerIPs[4].IP != a6 || firstRow.AnswerIPs[4].Country != "中国" {
		t.Fatalf("逐 IP 地理或 IPv6 规范化异常: %+v", firstRow.AnswerIPs)
	}
	if firstRow.AnswerIPs[3].Country != "" || firstRow.AnswerIPs[3].Province != "" {
		t.Fatalf("缺失地理不应被回填: %+v", firstRow.AnswerIPs[3])
	}
	if len(secondRow.AnswerIPs) != 2 {
		t.Fatalf("第二条应答列表异常: %+v", secondRow.AnswerIPs)
	}

	profile, err := st.LoadProfile(ctx, "domain", qname, from, to, "")
	if err != nil {
		t.Fatal(err)
	}
	answersTop := sectionByKey(t, profile, "domain-answers")
	var topA1, topA5 float64
	for _, row := range answersTop.Rows {
		switch row.Key {
		case a1:
			topA1 = row.Value
		case a5:
			topA5 = row.Value
		}
	}
	if topA1 != 2 || topA5 != 1 {
		t.Fatalf("应答 IP TopN 应按全部应答统计: %+v", answersTop.Rows)
	}

	geo := mapSection(t, profile)
	if len(geo.Metrics) != 2 || geo.Metrics[0].Label != "查询数" || geo.Metrics[1].Label != "应答 IP" {
		t.Fatalf("地图口径应只保留查询数/应答 IP: %+v", geo.Metrics)
	}
	world := viewOf(t, geo, "world")
	if world.Coverage.Total != 6 || world.Coverage.Mapped != 5 || world.Coverage.NoGeo != 1 {
		t.Fatalf("世界地图覆盖异常: %+v", world.Coverage)
	}
	if world.Coverage.ValueTotal != 2 || world.Coverage.ValueMapped != 2 {
		t.Fatalf("世界地图查询数覆盖应去重: %+v", world.Coverage)
	}
	var worldChina, worldUS *ProfileGeoRow
	for i := range world.Rows {
		switch world.Rows[i].Country {
		case "中国":
			worldChina = &world.Rows[i]
		case "美国":
			worldUS = &world.Rows[i]
		}
	}
	if worldChina == nil || worldUS == nil {
		t.Fatalf("世界地图缺少中国/美国行: %+v", world.Rows)
	}
	if worldChina.Answers != 4 || worldChina.Queries != 2 || worldUS.Answers != 1 || worldUS.Queries != 1 {
		t.Fatalf("世界地图查询数应按应答记录去重: %+v", world.Rows)
	}
	var queriesTotal, queriesMapped, answersTotal, answersMapped int64
	for _, metric := range world.Coverage.Metrics {
		switch metric.Key {
		case "queries":
			queriesTotal, queriesMapped = metric.Total, metric.Mapped
		case "answers":
			answersTotal, answersMapped = metric.Total, metric.Mapped
		}
	}
	if queriesTotal != 2 || queriesMapped != 2 || answersTotal != 6 || answersMapped != 5 {
		t.Fatalf("世界地图指标覆盖异常: %+v", world.Coverage.Metrics)
	}

	china := viewOf(t, geo, "china")
	if china.Mode != "china" || china.Coverage.Total != 6 || china.Coverage.Mapped != 4 {
		t.Fatalf("中国地图模式/覆盖异常: %+v", china)
	}
	foundProvince := map[string]ProfileGeoRow{}
	for _, row := range china.Rows {
		foundProvince[row.Province] = row
	}
	guangdong, beijing := foundProvince["广东省"], foundProvince["北京市"]
	if guangdong.Answers != 2 || guangdong.Queries != 2 || beijing.Answers != 2 || beijing.Queries != 2 {
		t.Fatalf("中国地图省级查询数应按应答记录去重: %+v", china.Rows)
	}
}
