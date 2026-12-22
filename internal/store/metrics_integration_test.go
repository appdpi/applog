package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationMetricsAndRetention(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -40)
	if st.Engine() == StorageEngineTimescale {
		// hypertable 按行自动建 chunk：流入一条 40 天前的 flow 和 snapshot，
		// 前者应被保留策略删除，后者（365 天）保留。
		if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts)
			VALUES ('retention-it',1,1,$1)`, old); err != nil {
			t.Fatal(err)
		}
		if _, err := st.pool.Exec(ctx, `INSERT INTO snapshots_1m (sender,boot,seq,ts,kind,dev)
			VALUES ('retention-it',1,1,$1,'ip','192.0.2.1')`, old); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DropOldPartitions(ctx, now); err != nil {
			t.Fatal(err)
		}
		var flowOld, snapOld int
		if err := st.pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM flow_events WHERE sender='retention-it' AND ts=$1),
			(SELECT count(*) FROM snapshots_1m WHERE sender='retention-it' AND ts=$1)`, old).
			Scan(&flowOld, &snapOld); err != nil {
			t.Fatal(err)
		}
		if flowOld != 0 || snapOld != 1 {
			t.Fatalf("Timescale 保留异常: flow=%d snapshot=%d", flowOld, snapOld)
		}
	} else {
		if err := st.EnsurePartitions(ctx, old, old); err != nil {
			t.Fatal(err)
		}
		dropped, err := st.DropOldPartitions(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		foundOldFlow := false
		for _, name := range dropped {
			if name == partitionName("flow_events", old) {
				foundOldFlow = true
			}
			if name == partitionName("snapshots_1m", old) {
				t.Fatalf("快照保留 365 天，不应被删除: %s", name)
			}
		}
		if !foundOldFlow {
			t.Fatalf("40 天前的 flow 分区应被删除，实际 %v", dropped)
		}
	}
	m, err := st.Metrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if m.DBSizeBytes <= 0 || m.Partitions == nil {
		t.Fatalf("metrics 异常: %+v", m)
	}
}
