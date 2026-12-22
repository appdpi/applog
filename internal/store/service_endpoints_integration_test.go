package store

import (
	"context"
	"testing"
	"time"

	"github.com/suling/applog/internal/config"
)

func TestIntegrationServiceEndpointExclusion(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	previous, err := st.GetQuerySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.SetIngestSink(nil)
		_ = st.SaveQuerySettings(context.Background(), previous)
	})

	settings := previous
	settings.ExcludeIngest = true
	if err := st.SaveQuerySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	st.SetIngestSink([]config.ServiceEndpoint{
		{IP: "192.0.2.10", Port: 8080},
		{IP: "192.0.2.10", Port: 8081},
	})

	ts := time.Now().UTC().Truncate(time.Minute)
	rows := []struct {
		seq  int64
		peer string
		port int
	}{
		{seq: 1, peer: "192.0.2.10", port: 8080},
		{seq: 2, peer: "192.0.2.10", port: 8081},
		{seq: 3, peer: "192.0.2.10", port: 9090},
		{seq: 4, peer: "192.0.2.11", port: 8080},
	}
	for _, row := range rows {
		if _, err := st.pool.Exec(ctx,
			`INSERT INTO flow_events (sender, boot, seq, ts, dev, peer, dport, bytes_total)
			 VALUES ($1, 1, $2, $3, $4, $5, $6, 100)`,
			"service-endpoint-test", row.seq, ts, "10.0.0.10", row.peer, row.port); err != nil {
			t.Fatalf("插入 flow_events: %v", err)
		}
	}

	got, err := st.Behavior(ctx, BehaviorFilter{
		From:   ts.Add(-time.Minute),
		To:     ts.Add(time.Minute),
		Sender: "service-endpoint-test",
		Limit:  100,
	})
	if err != nil {
		t.Fatal(err)
	}
	var flows int64
	for _, row := range got.Rows {
		if row.Dev == "10.0.0.10" {
			flows = row.Flows
		}
	}
	if flows != 2 {
		t.Fatalf("按 (IP, 端口) 成对排除后应剩 2 条 flow，得到 %d 条", flows)
	}
}

func TestIntegrationServiceEndpointConfigRebuild(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	previous, err := st.GetQuerySettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.SetIngestSink(nil)
		_ = st.SaveQuerySettings(context.Background(), previous)
		_, _ = st.pool.Exec(context.Background(), `DELETE FROM app_settings WHERE key = $1`, serviceEndpointSettingsKey)
	})
	if _, err := st.pool.Exec(ctx, `DELETE FROM app_settings WHERE key = $1`, serviceEndpointSettingsKey); err != nil {
		t.Fatal(err)
	}
	settings := previous
	settings.ExcludeIngest = true
	if err := st.SaveQuerySettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	st.SetIngestSink([]config.ServiceEndpoint{{IP: "192.0.2.10", Port: 8080}})

	changed, rebuilt, err := st.EnsureServiceEndpointExclusion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !rebuilt {
		t.Fatalf("首次配置应重算：changed=%v rebuilt=%v", changed, rebuilt)
	}
	changed, rebuilt, err = st.EnsureServiceEndpointExclusion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if changed || rebuilt {
		t.Fatalf("配置未变不应重复重算：changed=%v rebuilt=%v", changed, rebuilt)
	}
}
