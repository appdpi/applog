package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationMaintenanceRetention(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	prev, err := st.LoadRetention(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.SaveRetention(ctx, prev) }()

	ret := prev
	ret.BatchesDays, ret.DeadLetterDays, ret.AuditDays = 5, 5, 5
	if err := st.SaveRetention(ctx, ret); err != nil {
		t.Fatal(err)
	}
	const tag = "itest-maintenance"
	if _, err := st.pool.Exec(ctx, `DELETE FROM ingest_batches WHERE remote_addr=$1`, tag); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `DELETE FROM ingest_errors WHERE sender=$1`, tag); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `DELETE FROM audit_log WHERE username=$1`, tag); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM ingest_batches WHERE remote_addr=$1`, tag)
		_, _ = st.pool.Exec(ctx, `DELETE FROM ingest_errors WHERE sender=$1`, tag)
		_, _ = st.pool.Exec(ctx, `DELETE FROM audit_log WHERE username=$1`, tag)
	}()
	if _, err := st.pool.Exec(ctx, `INSERT INTO ingest_batches (received_at, remote_addr, status)
		VALUES (now() - interval '10 days', $1, 'ok')`, tag); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO ingest_errors (received_at, sender, type, reason)
		VALUES (now() - interval '10 days', $1, 'ip', 'test')`, tag); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO audit_log (ts, username, action, target, result)
		VALUES (now() - interval '10 days', $1, 'test', 'x', 'ok')`, tag); err != nil {
		t.Fatal(err)
	}

	res, err := st.Maintained(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("维护失败: %v", err)
	}
	if res.Batches < 1 || res.Errors < 1 || res.Audit < 1 {
		t.Fatalf("清理计数异常: %+v", res)
	}
	res.Trigger = "test"
	st.RecordMaintenanceRun(ctx, res, nil)
	runs, err := st.ListMaintenanceRuns(ctx, 5)
	if err != nil || len(runs) == 0 {
		t.Fatalf("维护记录为空: %v", err)
	}
	if runs[0].Trigger != "test" || !runs[0].OK {
		t.Fatalf("最近维护记录异常: %+v", runs[0])
	}
}
