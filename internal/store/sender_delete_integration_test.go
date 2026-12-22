package store

import (
	"context"
	"testing"
	"time"
)

func TestIntegrationDeleteSenderAll(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	sender := "delete-all-it"
	if err := st.EnsurePartitions(ctx, now, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM ingest_batches WHERE remote_addr=$1`, sender)
		_, _ = st.pool.Exec(ctx, `DELETE FROM audit_log WHERE target=$1`, sender)
	}
	cleanup()
	defer cleanup()

	if _, err := st.pool.Exec(ctx, `INSERT INTO sender_configs(sender, display_name) VALUES ($1,'Delete Me')`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO devices(sender) VALUES ($1)`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events
		(ts,sender,boot,seq,dev,peer,received_at,dport,proto,bytes_total)
		VALUES ($1,$2,1,1,'192.0.2.90','203.0.113.9',now(),443,6,100)`, now, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO device_assets(sender,dev,hostname,last_ts,updated_at,first_seen)
		VALUES ($1,'192.0.2.90','delete-test',now(),now(),now())`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO snapshot_state(sender,kind,dev,last_ts,last_boot,last_seq,updated_at)
		VALUES ($1,'ip','192.0.2.90',now(),1,1,now())`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO interfaces(sender,ifname) VALUES ($1,'eth0')`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO peer_geo(sender,peer,last_ts) VALUES ($1,'203.0.113.9',now())`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO ingest_errors(sender,type,reason) VALUES ($1,'ip','test')`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO ingest_batches(remote_addr, senders, status) VALUES ($1, ARRAY[$1], 'ok')`, sender); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO audit_log(username, action, target, result) VALUES ('itest','test',$1,'ok')`, sender); err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteSenderAll(ctx, sender); err != nil {
		t.Fatalf("删除发送端失败: %v", err)
	}
	var remaining int64
	if err := st.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM sender_configs WHERE sender=$1) +
		(SELECT count(*) FROM devices WHERE sender=$1) +
		(SELECT count(*) FROM flow_events WHERE sender=$1) +
		(SELECT count(*) FROM device_assets WHERE sender=$1) +
		(SELECT count(*) FROM snapshot_state WHERE sender=$1) +
		(SELECT count(*) FROM interfaces WHERE sender=$1) +
		(SELECT count(*) FROM peer_geo WHERE sender=$1) +
		(SELECT count(*) FROM ingest_errors WHERE sender=$1)`, sender).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("发送端数据残留 %d 行", remaining)
	}
	var batches, audits int64
	if err := st.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM ingest_batches WHERE remote_addr=$1),
		(SELECT count(*) FROM audit_log WHERE target=$1)`, sender).Scan(&batches, &audits); err != nil {
		t.Fatal(err)
	}
	if batches != 1 || audits != 1 {
		t.Fatalf("共享批次/审计不应删除: batches=%d audits=%d", batches, audits)
	}
}
