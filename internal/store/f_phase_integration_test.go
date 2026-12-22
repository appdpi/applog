package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestIntegrationLoginLockout(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if err := st.SaveAuthSettings(ctx, AuthSettings{MaxFailed: 2, LockMinutes: 1}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = st.SaveAuthSettings(ctx, DefaultAuthSettings())
		_, _ = st.pool.Exec(ctx, `DELETE FROM users WHERE username='lock-it'`)
	}()
	if _, err := st.CreateUser(ctx, "lock-it", "pass1234", "viewer"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := st.Authenticate(ctx, "lock-it", "bad"); !errors.Is(err, ErrLocked) && !errors.Is(err, ErrInvalidPassword) {
			t.Fatalf("第 %d 次失败应返回锁定/密码错误: %v", i+1, err)
		}
	}
	if _, err := st.Authenticate(ctx, "lock-it", "pass1234"); !errors.Is(err, ErrLocked) {
		t.Fatalf("锁定期内正确密码也应拒绝: %v", err)
	}
	// 手动把锁定时间拨到过去，验证恢复。
	if _, err := st.pool.Exec(ctx, `UPDATE users SET locked_until=now()-interval '1 minute' WHERE username='lock-it'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Authenticate(ctx, "lock-it", "pass1234"); err != nil {
		t.Fatalf("锁定过期后应可登录: %v", err)
	}
	if _, err := st.Authenticate(ctx, "lock-it", "pass1234"); err != nil {
		t.Fatalf("成功后再次登录应正常: %v", err)
	}
}

func TestIntegrationAppCoverageAndThresholds(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	cov, err := st.AppCoverage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cov.Total < 0 || cov.Named > cov.Total || cov.NamedZh > cov.Total {
		t.Fatalf("应用覆盖计数异常: %+v", cov)
	}
	if err := st.SaveAnomalyThresholds(ctx, AnomalyThresholds{RetransPct: 3, RetransBaseMult: 2,
		RTTMissingMinFlows: 500, RTTMissingPct: 80, RTTMinUS: 120000, RTTBaseMult: 2,
		DNSMinQueries: 100, DNSTimeoutPct: 5, DNSP95MS: 1000,
		UpstreamMinResponses: 50, UpstreamTimeoutPct: 10, NXDomainMinHits: 10, NXDomainPct: 20,
		DNSPairingMin: 0.9, DNSNoErrorMin: 0.8, RSTPct: 10}); err != nil {
		t.Fatal(err)
	}
	got := st.LoadAnomalyThresholds(ctx)
	if got.RetransPct != 3 || got.RTTMinUS != 120000 {
		t.Fatalf("阈值保存不一致: %+v", got)
	}
	if err := st.SaveAnomalyThresholds(ctx, DefaultAnomalyThresholds()); err != nil {
		t.Fatal(err)
	}
	if got := st.LoadAnomalyThresholds(ctx); got.RetransPct != 2 {
		t.Fatalf("默认阈值恢复失败: %+v", got)
	}
}

func TestIntegrationPurgeArchive(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	st.SetExportDir(t.TempDir())
	ctx := context.Background()
	day := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	if err := st.EnsurePartitions(ctx, day, day.AddDate(0, 0, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
		(ts,sender,boot,seq,dev,peer,received_at) VALUES ('2026-01-05T03:00:00Z','arch-it',1,1,'192.0.2.95','203.0.113.14',now())`); err != nil {
		t.Fatal(err)
	}
	to := day.AddDate(0, 0, 1)
	req := PurgeRequest{Scope: "all", From: &day, To: &to, Modules: []string{"flow"}, Archive: true}
	id, err := st.CreatePurgeJob(ctx, "itest", req)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RunPurgeJob(ctx, id); err != nil {
		t.Fatal(err)
	}
	job, err := st.GetPurgeJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "done" || !job.Archive {
		t.Fatalf("归档删除任务异常: %+v", job)
	}
	var kind, status string
	if err := st.pool.QueryRow(ctx, `SELECT kind, status FROM export_jobs WHERE kind='archive' ORDER BY id DESC LIMIT 1`).
		Scan(&kind, &status); err != nil {
		t.Fatalf("应生成归档任务: %v", err)
	}
	if status != "done" {
		t.Fatalf("归档任务状态异常: %s", status)
	}
	var n int64
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM flow_events WHERE sender='arch-it'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("归档后原始行应删除，剩余 %d", n)
	}
	if _, err := st.pool.Exec(ctx, `DROP TABLE IF EXISTS flow_events_p20260105`); err != nil {
		t.Fatal(err)
	}
}
