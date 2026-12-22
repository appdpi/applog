package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/model"
)

func TestIntegrationGeoDimensions(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	env := model.Envelope{V: 1, T: "flow", Seq: 1, TS: fixtureReceived.Unix(), Sender: "s1", Boot: 1}
	bytes := int64(1000)
	rec := &model.Record{Envelope: env, Kind: model.TypeFlow, Flow: &model.Flow{
		Envelope: env, Dev: "10.0.0.1", Peer: "8.8.8.8", Proto: model.IntPtr(6),
		BytesC2S: &bytes, BytesS2C: &bytes, BytesTotal: &bytes,
		Country: "中国", Province: "北京", City: "北京", ISP: "电信", ASN: model.Int64Ptr(4134),
	}}
	if _, err := st.Ingest(ctx, []*model.Record{rec}, nil, BatchMeta{ReceivedAt: fixtureReceived}); err != nil {
		t.Fatal(err)
	}
	out, err := st.Top(ctx, TopQuery{Dim: "country", Metric: "bytes", From: fixtureReceived.Add(-time.Hour), To: fixtureReceived.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if out.Total != 1 || len(out.Rows) != 1 || out.Rows[0].Key != "中国" {
		t.Fatalf("国家维度异常: %+v", out)
	}
	isp, err := st.Top(ctx, TopQuery{Dim: "isp", Metric: "bytes", From: fixtureReceived.Add(-time.Hour), To: fixtureReceived.Add(time.Hour)})
	if err != nil || len(isp.Rows) != 1 || isp.Rows[0].Key != "电信" {
		t.Fatalf("运营商维度异常: %+v %v", isp, err)
	}
	sess, err := st.Sessions(ctx, SessionFilter{From: fixtureReceived.Add(-time.Hour), To: fixtureReceived.Add(time.Hour), Limit: 10})
	if err != nil || len(sess.Rows) != 1 || sess.Rows[0].ISP != "电信" || sess.Rows[0].ASN == nil {
		t.Fatalf("会话地理字段异常: %+v %v", sess.Rows, err)
	}
}
