package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

func TestIntegrationAnalytics(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	ts := fixtureReceived
	env := func(kind string, seq int64) model.Envelope {
		return model.Envelope{V: 1, T: kind, Seq: seq, TS: ts.Unix(), Sender: "s1", Boot: 1}
	}
	bytes, pkts := int64(4096), int64(100)
	rtt, mss, retrans := 25000, 1460, 5
	appID := int64(100)
	fenv := env("flow", 1)
	flow := &model.Record{Envelope: fenv, Kind: model.TypeFlow, Flow: &model.Flow{
		Envelope: fenv, Dev: "10.0.0.5", Peer: "1.1.1.1", Proto: model.IntPtr(6),
		AppID: &appID, AppNameZh: "测试应用", Domain: "example.com",
		BytesC2S: &bytes, BytesS2C: &bytes, BytesTotal: &bytes, PktsC2S: &pkts, PktsS2C: &pkts,
		RTTUs: &rtt, MSS: &mss, RetransC2S: &retrans, IfName: "eth0",
	}}
	denv := env("dns", 2)
	dns := &model.Record{Envelope: denv, Kind: model.TypeDNS, DNS: &model.DNS{
		Envelope: denv, Dev: "10.0.0.5", Peer: "8.8.8.8", QName: "example.com", QType: model.IntPtr(1),
		A: "1.1.1.1", RCode: model.IntPtr(0),
	}}
	if _, err := st.Ingest(ctx, []*model.Record{flow, dns}, nil, BatchMeta{ReceivedAt: ts}); err != nil {
		t.Fatal(err)
	}
	exp, err := st.Experience(ctx, ExperienceFilter{From: ts.Add(-time.Hour), To: ts.Add(time.Hour), Dim: "app"})
	if err != nil || len(exp.Rows) != 1 || exp.Rows[0].RTTP95 != int64(rtt) || exp.Rows[0].MSSAvg != int64(mss) {
		t.Fatalf("体验聚合异常: %+v %v", exp, err)
	}
	di, err := st.DomainIntel(ctx, DomainIntelFilter{From: ts.Add(-time.Hour), To: ts.Add(time.Hour), Limit: 10})
	if err != nil || len(di.Rows) != 1 || di.Rows[0].QName != "example.com" || di.Rows[0].Hits != 1 {
		t.Fatalf("域名情报异常: %+v %v", di, err)
	}
	if di.Rows[0].Linked != 1 {
		t.Fatalf("DNS→flow 关联应为 1: %+v", di.Rows[0])
	}
	exported, err := st.DomainIntelExport(ctx, DomainIntelFilter{From: ts.Add(-time.Hour), To: ts.Add(time.Hour)}, 10)
	if err != nil || len(exported) != 1 || exported[0].QName != "example.com" || exported[0].Hits != 1 {
		t.Fatalf("域名情报导出异常: %+v %v", exported, err)
	}
	beh, err := st.Behavior(ctx, BehaviorFilter{From: ts.Add(-time.Hour), To: ts.Add(time.Hour)})
	if err != nil || len(beh.Rows) != 1 || beh.Rows[0].Dev != "10.0.0.5" {
		t.Fatalf("设备行为异常: %+v %v", beh, err)
	}
}
