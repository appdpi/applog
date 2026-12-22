package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

func TestIntegrationV2Fields(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := fixtureReceived
	env := func(kind string, seq int64) model.Envelope {
		return model.Envelope{V: 1, T: kind, Seq: seq, TS: ts.Unix(), Sender: "s-v2", Boot: 7}
	}
	flowID := "0123456789abcdef"
	bytes, pkts := int64(2048), int64(20)
	rtt, mss, retrans, tls, vlan := 12000, 1460, 1, 772, 100
	appCatID, trunc := 5, 1
	recs := []*model.Record{}
	fenv := env("flow", 1)
	recs = append(recs, &model.Record{Envelope: fenv, Kind: model.TypeFlow, Flow: &model.Flow{
		Envelope: fenv, Dev: "10.0.0.8", Peer: "1.1.1.1", Proto: model.IntPtr(6),
		AppNameZh: "v2-app", Domain: "v2.example", FlowID: flowID,
		AppCatID: &appCatID, Trunc: &trunc,
		AppSource: "sni", DomainSource: "sni", SNI: "v2.example", Host: "v2.example",
		TLSVersion: &tls, VLAN: &vlan, CloseReason: "rst",
		BytesC2S: &bytes, BytesS2C: &bytes, BytesTotal: &bytes,
		PktsC2S: &pkts, PktsS2C: &pkts, RTTUs: &rtt, MSS: &mss, RetransC2S: &retrans,
	}})
	denv := env("dns", 2)
	dnsID, queryTS, elapsed, answers, ttl, tc := 42, ts.UnixMilli(), 7, 2, 30, 1
	recs = append(recs, &model.Record{Envelope: denv, Kind: model.TypeDNS, DNS: &model.DNS{
		Envelope: denv, Dev: "10.0.0.8", Peer: "1.1.1.1", QName: "v2.example",
		QType: model.IntPtr(1), A: "1.1.1.1", RCode: model.IntPtr(0),
		AppCatID: &appCatID, Trunc: &trunc,
		Direction: "query", DNSID: &dnsID, QueryTS: &queryTS, Status: "pending",
	}})
	renv := env("dns", 3)
	recs = append(recs, &model.Record{Envelope: renv, Kind: model.TypeDNS, DNS: &model.DNS{
		Envelope: renv, Dev: "10.0.0.8", Peer: "1.1.1.1", QName: "v2.example",
		QType: model.IntPtr(1), A: "1.1.1.1", RCode: model.IntPtr(0),
		AppCatID: &appCatID, Trunc: &trunc,
		Direction: "response", DNSID: &dnsID, QueryTS: &queryTS, ElapsedMS: &elapsed,
		Status: "ok", AnswersCount: &answers, MinTTL: &ttl, TC: &tc,
	}})
	ienv := env("ip", 4)
	one, zero := 1, 0
	recs = append(recs, &model.Record{Envelope: ienv, Kind: model.TypeIP, IP: &model.IP{
		Envelope: ienv, Dev: "10.0.0.8", Conns: model.Int64Ptr(2),
		InBps1s: model.Int64Ptr(800), OutBps1s: model.Int64Ptr(400),
		InBps60s: model.Int64Ptr(700), OutBps60s: model.Int64Ptr(300),
		Rate1sValid: &one, Rate60sValid: &zero,
	}})
	penv := env("peer", 5)
	recs = append(recs, &model.Record{Envelope: penv, Kind: model.TypePeer, Peer: &model.Peer{
		Envelope: penv, Dev: "10.0.0.8", Peer: "1.1.1.1", Flows: model.Int64Ptr(1),
		Country: "美国", ISP: "Example", GeoISO: "US", GeoSource: "qqwry.dat",
	}})
	tenv := env("traffic", 6)
	hit := ts.Unix()
	policy := 9
	recs = append(recs, &model.Record{Envelope: tenv, Kind: model.TypeTraffic, Traffic: &model.Traffic{
		Envelope: tenv, Dev: "10.0.0.8", Dst: "1.1.1.1", Proto: model.IntPtr(6),
		FlowID: flowID, Phase: "hit", HitTS: &hit, PolicyID: &policy, Action: "deny", Kind: "deny",
		BytesC2S: &bytes, BytesS2C: &bytes,
	}})

	if _, err := st.Ingest(ctx, recs, nil, BatchMeta{ReceivedAt: ts}); err != nil {
		t.Fatal(err)
	}
	from, to := ts.Add(-time.Hour), ts.Add(time.Hour)
	sess, err := st.Sessions(ctx, SessionFilter{From: from, To: to, FlowID: flowID})
	if err != nil || len(sess.Rows) != 1 {
		t.Fatalf("flow_id 会话过滤失败: %+v %v", sess, err)
	}
	if sess.Rows[0].CloseReason != "rst" || sess.Rows[0].AppSource != "sni" || sess.Rows[0].VLAN == nil {
		t.Fatalf("flow v2 字段未回传: %+v", sess.Rows[0])
	}
	if sess.Rows[0].AppCatID == nil || *sess.Rows[0].AppCatID != appCatID ||
		sess.Rows[0].Trunc == nil || *sess.Rows[0].Trunc != trunc {
		t.Fatalf("flow appdpi app_cat_id/trunc 未回传: %+v", sess.Rows[0])
	}
	dnsRows, err := st.DNS(ctx, DNSFilter{From: from, To: to, QName: "v2.example", QNameExact: true, Limit: 10})
	if err != nil || len(dnsRows.Rows) == 0 {
		t.Fatalf("dns 查询失败: %+v %v", dnsRows, err)
	}
	dnsDetail := dnsRows.Rows[0]
	if dnsDetail.AppCatID == nil || *dnsDetail.AppCatID != appCatID ||
		dnsDetail.Trunc == nil || *dnsDetail.Trunc != trunc {
		t.Fatalf("dns appdpi app_cat_id/trunc 未回传: %+v", dnsDetail)
	}
	dns, err := st.DNSHealth(ctx, DNSAnalyticsFilter{From: from, To: to})
	if err != nil || dns.Queries != 1 || dns.Responses != 1 || dns.P95MS == 0 {
		t.Fatalf("DNS v2 健康口径失败: %+v %v", dns, err)
	}
	id, err := st.Identification(ctx, IdentificationFilter{From: from, To: to})
	if err != nil || id.AppCovered != 1 || id.DomainCovered != 1 || id.AppSources[0].Source != "sni" {
		t.Fatalf("识别覆盖失败: %+v %v", id, err)
	}
	join, err := st.TrafficJoin(ctx, TrafficJoinFilter{From: from, To: to})
	if err != nil || join.Total != 1 || join.WithID != 1 || join.Matched != 1 || join.Unmatched != 0 || join.Coverage != 1 {
		t.Fatalf("traffic/flow join 失败: %+v %v", join, err)
	}
	if len(join.Rows) != 1 || join.Rows[0].PolicyID != 9 || join.Rows[0].Action != "deny" ||
		join.Rows[0].Flows != 1 || join.Rows[0].Matched != 1 {
		t.Fatalf("traffic/flow 策略分组失败: %+v", join.Rows)
	}
	ss, err := st.SessionStructure(ctx, SessionStructureFilter{From: from, To: to, Limit: 10})
	if err != nil || ss.RSTFlows != 1 || ss.CloseKnown != 1 {
		t.Fatalf("结束原因失败: %+v %v", ss, err)
	}
	cov, err := st.FieldCoverage(ctx, from, to)
	if err != nil || len(cov) == 0 {
		t.Fatalf("字段覆盖失败: %v %v", len(cov), err)
	}
	_ = ctx
}

// 快照的 app_top_n 只有 8，Top 必须直接聚合 flow_events，不能只返回快照里
// 的少量应用。这里写入 12 个不同 app_id，要求全部进入榜单。
func TestIntegrationTopIncludesAllFlowApps(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := fixtureReceived
	recs := make([]*model.Record, 0, 12)
	for i := 1; i <= 12; i++ {
		appID := int64(9000 + i)
		bytes := int64(100 * i)
		env := model.Envelope{V: 1, T: "flow", Seq: int64(i), TS: ts.Unix(), Sender: "s-top", Boot: 1}
		recs = append(recs, &model.Record{
			Envelope: env,
			Kind:     model.TypeFlow,
			Flow: &model.Flow{
				Envelope:   env,
				Dev:        "10.0.0.8",
				Peer:       "1.1.1.1",
				AppID:      &appID,
				AppNameZh:  fmt.Sprintf("全量应用-%02d", i),
				BytesC2S:   &bytes,
				BytesS2C:   &bytes,
				BytesTotal: &bytes,
			},
		})
	}
	if _, err := st.Ingest(ctx, recs, nil, BatchMeta{ReceivedAt: ts}); err != nil {
		t.Fatal(err)
	}
	from, to := ts.Add(-time.Hour), ts.Add(time.Hour)
	top, err := st.Top(ctx, TopQuery{Dim: "app", Metric: "bytes", From: from, To: to, Page: 1, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if top.Total != 12 || len(top.Rows) != 12 {
		t.Fatalf("Top 应用总数=%d rows=%d，期望 12/12（不能受 app_top_n 截断）", top.Total, len(top.Rows))
	}
}
