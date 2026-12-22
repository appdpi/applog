package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

func TestIntegrationDeviceAssets(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	host := "nas-01"
	mac := "aa:bb:cc:dd:ee:ff"
	bridge := "br-lan"
	vlan := 20
	live := 1
	conns := int64(7)
	rec := func(seq int64, ts int64, in int64) *model.Record {
		env := model.Envelope{V: 1, T: "ip", Seq: seq, TS: ts, Sender: "s1", Boot: 1700000000000}
		return &model.Record{Envelope: env, Kind: model.TypeIP, IP: &model.IP{
			Envelope: env,
			Dev:      "10.1.2.3", Hostname: host, Mac: mac, Bridge: bridge,
			Vlan: &vlan, Live: &live, Conns: &conns, InBytes: &in, OutBytes: &in,
		}}
	}
	if _, err := st.Ingest(ctx, []*model.Record{rec(1, fixtureReceived.Unix(), 100)}, nil, BatchMeta{ReceivedAt: fixtureReceived}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Ingest(ctx, []*model.Record{rec(2, fixtureReceived.Add(time.Minute).Unix(), 300)}, nil, BatchMeta{ReceivedAt: fixtureReceived.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.Assets(ctx, "", "nas", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("资产行数=%d，期望 1", len(rows))
	}
	a := rows[0]
	if a.Hostname != host || a.Mac != mac || a.Bridge != bridge || a.VLAN == nil || *a.VLAN != vlan {
		t.Fatalf("资产字段未落库: %+v", a)
	}
	if a.InBytes == nil || *a.InBytes != 300 {
		t.Fatalf("资产应取最新累计值: %+v", a)
	}
}

// TestIntegrationAssetLastFlow 覆盖内网设备在线判定的辅助字段：
// 即使采集端 live=0，只要设备最近有 flow，Assets 也必须给出 last_flow_ts。
func TestIntegrationAssetLastFlow(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	live := 0
	ipEnv := model.Envelope{V: 1, T: "ip", Seq: 1, TS: now.Unix(), Sender: "s1", Boot: 1}
	ipRec := &model.Record{Envelope: ipEnv, Kind: model.TypeIP, IP: &model.IP{
		Envelope: ipEnv, Dev: "10.9.8.7", Live: &live, OnlineMs: model.Int64Ptr(120000),
	}}
	if _, err := st.Ingest(ctx, []*model.Record{ipRec}, nil, BatchMeta{ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	flowEnv := model.Envelope{V: 1, T: "flow", Seq: 2, TS: now.Unix(), Sender: "s1", Boot: 1}
	bytes := int64(1024)
	flowRec := &model.Record{Envelope: flowEnv, Kind: model.TypeFlow, Flow: &model.Flow{
		Envelope: flowEnv, Dev: "10.9.8.7", Peer: "1.1.1.1",
		BytesC2S: &bytes, BytesS2C: &bytes, BytesTotal: &bytes,
	}}
	if _, err := st.Ingest(ctx, []*model.Record{flowRec}, nil, BatchMeta{ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.Assets(ctx, "", "10.9.8.7", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].LastFlowTS == nil {
		t.Fatalf("应返回 last_flow_ts: %+v", rows)
	}
	if delta := now.Sub(*rows[0].LastFlowTS); delta < 0 || delta > time.Minute {
		t.Fatalf("last_flow_ts 偏差过大: %v", delta)
	}
}
