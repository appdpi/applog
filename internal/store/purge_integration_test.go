package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationPurgeSenderScope(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	sender := "purge-it"
	if err := st.EnsurePartitions(ctx, now, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
			(ts,sender,boot,seq,dev,peer,received_at,dport,proto,bytes_total)
			VALUES ($1,$2,1,$3,'192.0.2.90','203.0.113.9',now(),443,6,100)`,
			now.Add(-time.Duration(i)*time.Minute), sender, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO device_assets(sender,dev,hostname,last_ts,updated_at,first_seen)
		VALUES ($1,'192.0.2.90','purge-test',now(),now(),now())`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO snapshot_state(sender,kind,dev,last_ts,last_boot,last_seq,updated_at)
		VALUES ($1,'ip','192.0.2.90',now(),1,1,now())`, sender); err != nil {
		t.Fatal(err)
	}
	req := PurgeRequest{Scope: "sender", Sender: sender, Modules: []string{"flow", "session", "meta"}}
	preview, err := st.PreviewPurge(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if preview.TotalRows < 5 {
		t.Fatalf("预览行数偏少: %+v", preview)
	}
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
	if job.Status != "done" || job.RowsDeleted < 5 {
		t.Fatalf("任务未完成: %+v", job)
	}
	var flows, assets, state int
	if err := st.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM flow_events WHERE sender=$1),
		(SELECT count(*) FROM device_assets WHERE sender=$1),
		(SELECT count(*) FROM snapshot_state WHERE sender=$1)`, sender).Scan(&flows, &assets, &state); err != nil {
		t.Fatal(err)
	}
	if flows != 0 || assets != 0 || state != 0 {
		t.Fatalf("删除不彻底: flows=%d assets=%d state=%d", flows, assets, state)
	}
}

func TestPurgeValidation(t *testing.T) {
	st := &Store{}
	t0 := time.Now()
	cases := []PurgeRequest{
		{Scope: "all", Modules: []string{"flow"}},
		{Scope: "sender", Sender: "a", Modules: []string{"session"}},
		{Scope: "all", From: &t0, To: &t0, Modules: []string{"flow"}},
		{Scope: "sender", Sender: "a", Modules: []string{"nope"}},
	}
	for _, c := range cases {
		if err := st.PreviewPurgeValidate(c); err == nil {
			t.Fatalf("应当校验失败: %+v", c)
		}
	}
}

func TestIntegrationPurgeWholeDayDropClearsPartitionCache(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	t.Skip("原生日分区路径已移除，整日 DROP 分区测试不再适用")
	ctx := context.Background()
	now := time.Now().UTC()
	day := dayUTC(now).AddDate(0, 0, -3)
	if err := st.EnsurePartitions(ctx, day, day); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
		(ts,sender,boot,seq,dev,peer,received_at,dport,proto,bytes_total)
		VALUES ($1,'purge-drop',1,1,'192.0.2.91','203.0.113.10',now(),443,6,100)`,
		day.Add(12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	from, to := day, day.AddDate(0, 0, 1)
	req := PurgeRequest{Scope: "all", From: &from, To: &to, Modules: []string{"flow"}}
	id, err := st.CreatePurgeJob(ctx, "itest", req)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RunPurgeJob(ctx, id); err != nil {
		t.Fatal(err)
	}
	name := partitionName("flow_events", day)
	var exists bool
	if err := st.pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatalf("整日删除后分区 %s 仍存在", name)
	}
	if err := st.EnsurePartitions(ctx, day, day); err != nil {
		t.Fatal(err)
	}
	if err := st.pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatalf("EnsurePartitions 未重建被 purge 删除的分区 %s", name)
	}
}
