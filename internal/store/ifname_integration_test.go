package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

func TestIntegrationIfnameDimension(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	mk := func(seq int64, ts time.Time, bytes int64) *model.Record {
		env := model.Envelope{V: 1, T: "flow", Seq: seq, TS: ts.Unix(), Sender: "s1", Boot: 1}
		return &model.Record{Envelope: env, Kind: model.TypeFlow, Flow: &model.Flow{
			Envelope: env, Dev: "10.0.0.1", Peer: "1.1.1.1", Proto: model.IntPtr(6),
			BytesC2S: &bytes, BytesS2C: &bytes, BytesTotal: &bytes, IfName: "eth0",
		}}
	}
	base := fixtureReceived
	if _, err := st.Ingest(ctx, []*model.Record{mk(1, base, 100), mk(2, base.Add(time.Minute), 300)}, nil,
		BatchMeta{ReceivedAt: base}); err != nil {
		t.Fatal(err)
	}
	out, err := st.Top(ctx, TopQuery{Dim: "ifname", Metric: "bytes", From: base.Add(-time.Hour), To: base.Add(time.Hour), Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if out.Total != 1 || len(out.Rows) != 1 || out.Rows[0].Key != "eth0" || out.Rows[0].BytesTotal != 400 {
		t.Fatalf("接口聚合异常: %+v", out)
	}
	sess, err := st.Sessions(ctx, SessionFilter{From: base.Add(-time.Hour), To: base.Add(time.Hour), IfName: "eth0", Limit: 10})
	if err != nil || len(sess.Rows) != 2 {
		t.Fatalf("接口会话过滤异常: %d %v", len(sess.Rows), err)
	}
}
