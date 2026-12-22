package store

import (
	"context"
	"testing"
)

func TestIntegrationSnapshotKindsFilterStillAggregates(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	kinds, err := parseSnapshotKinds("ip")
	if err != nil {
		t.Fatal(err)
	}
	st.snapshotKinds = kinds
	real := ingestDir(t, st, fixturePath("real"), fixtureReceived)
	derived := ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	if real.Accepted != 17 || derived.Accepted != 12 {
		t.Fatalf("accepted 不应因跳过原表而变化: real=%+v derived=%+v", real, derived)
	}
	var snapCount, stateCount, appAgg int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM snapshots_1m`).Scan(&snapCount); err != nil {
		t.Fatal(err)
	}
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM snapshot_state`).Scan(&stateCount); err != nil {
		t.Fatal(err)
	}
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM agg_1m WHERE kind='app'`).Scan(&appAgg); err != nil {
		t.Fatal(err)
	}
	if snapCount != 6 { // 只存 ip：两拍各 3 条
		t.Fatalf("snapshots=%d，期望 6 (仅 ip)", snapCount)
	}
	if stateCount == 0 {
		t.Fatal("snapshot_state 应继续维护，供增量/去重使用")
	}
	if appAgg == 0 {
		t.Fatal("app 原表被跳过时，app 预聚合仍应更新")
	}
	// 重放仍应被 snapshot_state 识别为重复，不能因为跳过原表而重复计数。
	dup := ingestDir(t, st, fixturePath("derived"), fixtureReceived)
	if dup.Duplicates != 12 || dup.Accepted != 0 {
		t.Fatalf("重放去重异常: %+v", dup)
	}
}

func TestIntegrationTimescaleSchema(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	var hypertables, nativeInherits int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.hypertables
		WHERE hypertable_name = ANY($1)`, factTables).Scan(&hypertables); err != nil {
		t.Fatal(err)
	}
	if hypertables != len(factTables) {
		t.Fatalf("hypertable 数=%d 期望=%d", hypertables, len(factTables))
	}
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM pg_inherits i
		JOIN pg_class p ON p.oid=i.inhparent WHERE p.relname = ANY($1)`, factTables).Scan(&nativeInherits); err != nil {
		t.Fatal(err)
	}
	if nativeInherits != 0 {
		t.Fatalf("Timescale 模式不应有原生日分区, got %d", nativeInherits)
	}
	ver, err := st.TimescaleVersion(ctx)
	if err != nil || ver == "" {
		t.Fatalf("Timescale 版本读取失败: %q %v", ver, err)
	}
	stats, err := st.StorageStats(ctx, fixtureReceived)
	if err != nil {
		t.Fatal(err)
	}
	if stats.StorageEngine != string(StorageEngineTimescale) {
		t.Fatalf("storage_engine=%q", stats.StorageEngine)
	}
	if len(stats.Tables) != len(ManagedTables) {
		t.Fatalf("表数量=%d 期望=%d", len(stats.Tables), len(ManagedTables))
	}
}

func TestIntegrationTimescaleColumnstoreDML(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	// 用独立测试时间，避免和保留/容量用例互相影响；压缩一个 chunk 后验证
	// DELETE、UPDATE 与 ON CONFLICT upsert 在 TimescaleDB 2.29 上可用。
	if _, err := st.pool.Exec(ctx, `ALTER TABLE flow_events SET (
		tsdb.enable_columnstore = true, tsdb.segmentby = 'sender, dev', tsdb.orderby = 'ts DESC')`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts,dev,bytes_total)
		VALUES ('cs-it',1,1,'2026-01-01T00:00:00Z','192.0.2.1',100),
		       ('cs-it',1,2,'2026-01-01T01:00:00Z','192.0.2.1',200)`); err != nil {
		t.Fatal(err)
	}
	var chunk string
	if err := st.pool.QueryRow(ctx, `SELECT chunk_schema || '.' || chunk_name
		FROM timescaledb_information.chunks WHERE hypertable_name='flow_events'
		  AND range_start <= '2026-01-01T00:00:00Z' AND range_end > '2026-01-01T00:00:00Z'
		LIMIT 1`).Scan(&chunk); err != nil {
		t.Fatal(err)
	}
	if _, err := st.pool.Exec(ctx, `CALL convert_to_columnstore($1::regclass)`, chunk); err != nil {
		t.Fatal(err)
	}
	var compressed int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.chunks
		WHERE hypertable_name='flow_events' AND is_compressed`).Scan(&compressed); err != nil {
		t.Fatal(err)
	}
	if compressed < 1 {
		t.Fatal("chunk 未压缩，无法验证压缩后的 DML")
	}
	tag, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts,dev,bytes_total)
		VALUES ('cs-it',1,1,'2026-01-01T00:00:00Z','192.0.2.1',100)
		ON CONFLICT (sender,boot,seq,ts) DO NOTHING`)
	if err != nil {
		t.Fatalf("压缩 chunk 上的 ON CONFLICT 失败: %v", err)
	}
	if tag.RowsAffected() != 0 {
		t.Fatalf("幂等冲突应删除/忽略, rows=%d", tag.RowsAffected())
	}
	if _, err := st.pool.Exec(ctx, `UPDATE flow_events SET bytes_total=bytes_total+1 WHERE sender='cs-it'`); err != nil {
		t.Fatalf("压缩 chunk 上 UPDATE 失败: %v", err)
	}
	if _, err := st.pool.Exec(ctx, `DELETE FROM flow_events WHERE sender='cs-it'`); err != nil {
		t.Fatalf("压缩 chunk 上 DELETE 失败: %v", err)
	}
	if _, err := st.DropOldPartitions(ctx, fixtureReceived); err != nil {
		t.Fatalf("删除压缩旧 chunk 失败: %v", err)
	}
	var remaining int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.chunks
		WHERE hypertable_name='flow_events' AND range_start < '2026-01-02T00:00:00Z'`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("压缩后的旧 chunk 仍存在: %d", remaining)
	}
}

func TestIntegrationSnapshotKindsFilterRawDedupeFallback(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	// 先模拟历史库：四类原表都有行。随后切到 ip-only 并清空 state，
	// 回放时非 ip 行仍必须靠原表唯一键判重，不能重复推进聚合。
	if res := ingestDir(t, st, fixturePath("real"), fixtureReceived); res.Accepted != 17 {
		t.Fatalf("首次入库: %+v", res)
	}
	kinds, _ := parseSnapshotKinds("ip")
	st.snapshotKinds = kinds
	if _, err := st.pool.Exec(ctx, `DELETE FROM snapshot_state`); err != nil {
		t.Fatal(err)
	}
	res := ingestDir(t, st, fixturePath("real"), fixtureReceived)
	if res.Accepted != 1 || res.Duplicates != 16 {
		t.Fatalf("清 state 后回放应仍按原表键去重: %+v", res)
	}
}

func TestIntegrationTimescaleCapacityEvictsOldestOnly(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if st.Engine() != StorageEngineTimescale {
		t.Skip("需要 TimescaleDB")
	}
	// 两个都超过 MinKeepDays=2 的旧 chunk；容量只差 1 字节时只应淘汰最老一个。
	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts)
		VALUES ('capacity-it',1,1,'2026-11-30T00:00:00Z'),('capacity-it',1,2,'2026-12-03T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	before, err := st.ManagedBytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ret := DefaultRetention()
	ret.MinKeepDays = 2
	ret.MaxManagedBytes = before - 1
	res := &MaintenanceResult{}
	if err := st.EnforceCapacity(ctx, fixtureReceived, ret, res); err != nil {
		t.Fatal(err)
	}
	if len(res.Evicted) != 1 {
		t.Fatalf("容量只差 1 字节时不应批量删 chunk: %v", res.Evicted)
	}
	var oldRows, newRows int
	if err := st.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM flow_events WHERE sender='capacity-it' AND ts < '2026-12-01'),
		(SELECT count(*) FROM flow_events WHERE sender='capacity-it' AND ts >= '2026-12-01')`).Scan(&oldRows, &newRows); err != nil {
		t.Fatal(err)
	}
	if oldRows != 0 || newRows != 1 {
		t.Fatalf("容量淘汰边界错误: old=%d new=%d", oldRows, newRows)
	}
}

func TestIntegrationTimescaleColumnstoreSettingAndManualRun(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if st.Engine() != StorageEngineTimescale {
		t.Skip("需要 TimescaleDB")
	}
	if _, err := st.pool.Exec(ctx, `DELETE FROM app_settings WHERE key='columnstore'`); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = st.pool.Exec(ctx, `DELETE FROM app_settings WHERE key='columnstore'`)
		_ = st.EnsureTimescaleColumnstore(ctx, 7)
	}()

	if _, err := st.pool.Exec(ctx, `INSERT INTO flow_events (sender,boot,seq,ts,dev,bytes_total)
		VALUES ('columnstore-it',1,1,'2019-02-03T12:00:00Z','192.0.2.1',100)`); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveColumnstoreSettings(ctx, ColumnstoreSettings{AfterDays: 1}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.StoredColumnstoreSettings(ctx)
	if err != nil || !ok || got.AfterDays != 1 {
		t.Fatalf("保存/读取列存设置失败: %+v ok=%v err=%v", got, ok, err)
	}
	if err := st.EnsureTimescaleColumnstore(ctx, 1); err != nil {
		t.Fatal(err)
	}
	before, err := st.compressedChunkCountsByTable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := st.RunColumnstoreCompression(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if counts["flow_events"] < 1 {
		t.Fatalf("未压缩新增的旧 chunk: %+v", counts)
	}
	after, err := st.compressedChunkCountsByTable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after["flow_events"] <= before["flow_events"] {
		t.Fatalf("压缩前后 chunk 数未变化: before=%d after=%d", before["flow_events"], after["flow_events"])
	}
	var compressed int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.chunks
		WHERE hypertable_name='flow_events' AND range_start <= '2019-02-03T12:00:00Z'
		  AND range_end > '2019-02-03T12:00:00Z' AND is_compressed`).Scan(&compressed); err != nil {
		t.Fatal(err)
	}
	if compressed == 0 {
		t.Fatal("旧 chunk 未转为列存")
	}
	if err := st.EnsureTimescaleColumnstore(ctx, 0); err != nil {
		t.Fatal(err)
	}
	var policies int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM timescaledb_information.jobs
		WHERE proc_name='policy_compression'`).Scan(&policies); err != nil {
		t.Fatal(err)
	}
	if policies != 0 {
		t.Fatalf("阈值 0 后仍残留 %d 条压缩 policy", policies)
	}
}
