package store

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"
)

// partitionVictim 是过期分区候选。
type partitionVictim struct {
	child  string
	parent string
	day    time.Time
}

// MaintenanceResult 是一次维护任务的产出，用于后台展示与审计。
type MaintenanceResult struct {
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	Trigger    string    `json:"trigger"`
	Dropped    []string  `json:"dropped_partitions"`
	FreedBytes int64     `json:"freed_bytes"`
	Batches    int64     `json:"batches_deleted"`
	Errors     int64     `json:"errors_deleted"`
	Audit      int64     `json:"audit_deleted"`
	ExportJobs int64     `json:"export_deleted"`

	ManagedBefore int64    `json:"managed_bytes_before"`
	ManagedAfter  int64    `json:"managed_bytes_after"`
	Evicted       []string `json:"evicted,omitempty"`
	CapacityUnmet bool     `json:"capacity_unmet,omitempty"`
}

// MaintenanceRun 是 maintenance_runs 表的一行。
type MaintenanceRun struct {
	ID         int64      `json:"id"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Trigger    string     `json:"trigger"`
	OK         bool       `json:"ok"`
	Dropped    []string   `json:"dropped_partitions"`
	FreedBytes int64      `json:"freed_bytes"`
	Batches    int64      `json:"batches_deleted"`
	Errors     int64      `json:"errors_deleted"`
	Audit      int64      `json:"audit_deleted"`
	ExportJobs int64      `json:"export_deleted"`
	Error      string     `json:"error,omitempty"`

	ManagedBefore int64    `json:"managed_bytes_before"`
	ManagedAfter  int64    `json:"managed_bytes_after"`
	Evicted       []string `json:"evicted,omitempty"`
	CapacityUnmet bool     `json:"capacity_unmet,omitempty"`
}

// Maintained 执行一次完整维护并返回产出；调用方负责写 maintenance_runs。
func (s *Store) Maintained(ctx context.Context, now time.Time) (MaintenanceResult, error) {
	res := MaintenanceResult{StartedAt: now.UTC()}
	if err := s.EnsurePartitions(ctx, now.AddDate(0, 0, -2), now.AddDate(0, 0, 8)); err != nil {
		return res, err
	}
	var dropped []string
	var freed int64
	var err error
	if s.engine == StorageEngineTimescale {
		dropped, freed, err = s.dropOldChunksDetailed(ctx, now)
	} else {
		dropped, freed, err = s.dropOldPartitionsDetailed(ctx, now)
	}
	if err != nil {
		return res, err
	}
	res.Dropped, res.FreedBytes = dropped, freed
	if err := s.RefreshQoE(ctx, now, 20*time.Minute); err != nil {
		return res, err
	}
	if err := s.RefreshSessionAgg(ctx, now, 4*time.Hour); err != nil {
		return res, err
	}
	ret, err := s.LoadRetention(ctx)
	if err != nil {
		return res, err
	}
	if err := s.PurgeOldAggregates(ctx, now, ret); err != nil {
		return res, err
	}
	if err := s.CleanupRetention(ctx, now, ret, &res); err != nil {
		return res, err
	}
	if err := s.EnforceCapacity(ctx, now, ret, &res); err != nil {
		return res, err
	}
	res.FinishedAt = time.Now().UTC()
	s.EvaluateSystemEvents(ctx, now, ret)
	return res, nil
}

// dropOldPartitionsDetailed 在删除前测量大小，返回删除的分区与释放字节。
func (s *Store) dropOldPartitionsDetailed(ctx context.Context, now time.Time) ([]string, int64, error) {
	victims, err := s.oldPartitionVictims(ctx, now)
	if err != nil {
		return nil, 0, err
	}
	if len(victims) == 0 {
		return nil, 0, nil
	}
	names := make([]string, 0, len(victims))
	for _, v := range victims {
		names = append(names, v.child)
	}
	var freed int64
	err = s.pool.QueryRow(ctx,
		`SELECT COALESCE(sum(pg_total_relation_size(oid)),0) FROM pg_class WHERE relname = ANY($1)`,
		names).Scan(&freed)
	if err != nil {
		return nil, 0, fmt.Errorf("测量待删分区: %w", err)
	}
	removed := make([]string, 0, len(names))
	for _, name := range names {
		if _, err := s.pool.Exec(ctx, "DROP TABLE IF EXISTS "+pgIdent(name)); err != nil {
			return removed, freed, fmt.Errorf("删除分区 %s: %w", name, err)
		}
		s.partMu.Lock()
		delete(s.known, name)
		s.partMu.Unlock()
		removed = append(removed, name)
	}
	return removed, freed, nil
}

// RecordMaintenanceRun 写入一条运行记录；失败只记录日志，不影响维护结果。
// ManagedTables 是计入容量预算的托管表（原始分区 + 预聚合 + 接入/资产）。
var ManagedTables = []string{
	"flow_events", "dns_events", "traffic_events", "snapshots_1m",
	"agg_1m", "agg_1h", "agg_1d", "agg_qoe_1m",
	"agg_sess_1m", "agg_sess_1h", "agg_sess_1d",
	"agg_sess_port_1h", "agg_sess_port_1d",
	"ingest_batches", "ingest_errors", "device_assets", "snapshot_state",
	"interfaces", "peer_geo",
}

// ManagedBytes 是托管表总字节（含索引与 TOAST），容量上限按它判定。
func (s *Store) ManagedBytes(ctx context.Context) (int64, error) {
	if s.engine == StorageEngineTimescale {
		return s.managedBytesTimescale(ctx)
	}
	var n int64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(pg_total_relation_size(c.oid)),0)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r','p')
		  AND (c.relname = ANY($1) OR EXISTS (
			SELECT 1 FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent
			WHERE i.inhrelid = c.oid AND p.relname = ANY($1)))`, ManagedTables).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计托管字节: %w", err)
	}
	return n, nil
}

// EnforceCapacity 在超过容量上限时按“最老优先”淘汰：原始分区 → 分钟聚合 → 天聚合。
// 始终保留最近 MinKeepDays 天；仍无法达标时标记 CapacityUnmet，不删新数据。
func (s *Store) EnforceCapacity(ctx context.Context, now time.Time, ret RetentionSettings, res *MaintenanceResult) error {
	before, err := s.ManagedBytes(ctx)
	if err != nil {
		return err
	}
	res.ManagedBefore = before
	cur := before
	if ret.MaxManagedBytes <= 0 || cur <= ret.MaxManagedBytes {
		res.ManagedAfter = cur
		return nil
	}
	if res.Evicted == nil {
		res.Evicted = []string{}
	}
	floorDay := dayUTC(now).AddDate(0, 0, -ret.MinKeepDays)

	// 1. 原始数据：早于“今天 - MinKeepDays”的最老分区/chunk 优先删。
	if s.engine == StorageEngineTimescale {
		cur, err = s.evictOldFactChunks(ctx, floorDay, ret, res, cur)
		if err != nil {
			return err
		}
	} else {
		vics, err := s.partitionVictimsEarlierThan(ctx, floorDay)
		if err != nil {
			return err
		}
		sort.Slice(vics, func(i, j int) bool { return vics[i].day.Before(vics[j].day) })
		for _, v := range vics {
			if cur <= ret.MaxManagedBytes {
				break
			}
			var sz int64
			if err := s.pool.QueryRow(ctx,
				`SELECT pg_total_relation_size(oid) FROM pg_class WHERE relname=$1`, v.child).Scan(&sz); err != nil {
				continue
			}
			if ret.ArchiveBeforeDelete {
				dayStart := dayUTC(v.day)
				dayEnd := dayStart.AddDate(0, 0, 1)
				if _, _, aerr := s.ArchiveRange(ctx, v.parent, &dayStart, &dayEnd, ""); aerr != nil {
					return fmt.Errorf("归档分区 %s 失败: %w", v.child, aerr)
				}
			}
			if _, err := s.pool.Exec(ctx, "DROP TABLE IF EXISTS "+pgIdent(v.child)); err != nil {
				return fmt.Errorf("容量淘汰 %s: %w", v.child, err)
			}
			s.partMu.Lock()
			delete(s.known, v.child)
			s.partMu.Unlock()
			cur -= sz
			res.Evicted = append(res.Evicted, v.child)
		}
	}
	// 2. 预聚合按天淘汰（分钟级优先，小时/天级最后）。
	tiers := []string{"agg_1m", "agg_qoe_1m", "agg_sess_1m", "agg_sess_1h",
		"agg_sess_port_1h", "agg_sess_1d", "agg_sess_port_1d", "agg_1h", "agg_1d"}
	for _, tbl := range tiers {
		for cur > ret.MaxManagedBytes {
			var oldest *time.Time
			if err := s.pool.QueryRow(ctx,
				fmt.Sprintf(`SELECT min(bucket) FROM %s`, tbl)).Scan(&oldest); err != nil {
				return fmt.Errorf("容量淘汰查询 %s: %w", tbl, err)
			}
			if oldest == nil || !oldest.Before(floorDay) {
				break
			}
			d := dayUTC(*oldest)
			if _, err := s.pool.Exec(ctx,
				fmt.Sprintf(`DELETE FROM %s WHERE bucket >= $1 AND bucket < $2`, tbl),
				d, d.AddDate(0, 0, 1)); err != nil {
				return fmt.Errorf("容量淘汰 %s: %w", tbl, err)
			}
			res.Evicted = append(res.Evicted, tbl+"@"+d.Format("2006-01-02"))
			cur, err = s.ManagedBytes(ctx)
			if err != nil {
				return err
			}
		}
		if cur <= ret.MaxManagedBytes {
			break
		}
	}
	res.ManagedAfter = cur
	res.CapacityUnmet = cur > ret.MaxManagedBytes
	return nil
}

// partitionVictimsEarlierThan 返回早于 floorDay+? 的原始分区（不区分表的保留期）。
func (s *Store) partitionVictimsEarlierThan(ctx context.Context, floorDay time.Time) ([]partitionVictim, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.relname, p.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		JOIN pg_namespace n ON n.oid = p.relnamespace
		WHERE n.nspname = current_schema()
		  AND p.relname = ANY($1)`, []string{"flow_events", "dns_events", "traffic_events", "snapshots_1m"})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []partitionVictim
	for rows.Next() {
		var child, parent string
		if err := rows.Scan(&child, &parent); err != nil {
			return nil, err
		}
		d, ok := parsePartitionDay(child)
		if !ok || !d.Before(floorDay) {
			continue
		}
		out = append(out, partitionVictim{child: child, parent: parent, day: d})
	}
	return out, rows.Err()
}

func (s *Store) RecordMaintenanceRun(ctx context.Context, res MaintenanceResult, runErr error) {
	detail := ""
	ok := runErr == nil
	if runErr != nil {
		detail = runErr.Error()
	}
	dropped := res.Dropped
	if dropped == nil {
		dropped = []string{}
	}
	evicted := res.Evicted
	if evicted == nil {
		evicted = []string{}
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO maintenance_runs
		(started_at, finished_at, trigger, ok, dropped_partitions, freed_bytes,
		 batches_deleted, errors_deleted, audit_deleted, export_deleted, error,
		 managed_before, managed_after, evicted, capacity_unmet)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
		res.StartedAt, time.Now().UTC(), res.Trigger, ok, dropped, res.FreedBytes,
		res.Batches, res.Errors, res.Audit, res.ExportJobs, detail,
		res.ManagedBefore, res.ManagedAfter, evicted, res.CapacityUnmet)
	if err != nil {
		log.Printf("写维护记录失败: %v", err)
	}
}

// ListMaintenanceRuns 返回最近若干次维护记录。
func (s *Store) ListMaintenanceRuns(ctx context.Context, limit int) ([]MaintenanceRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `SELECT id, started_at, finished_at, trigger, ok,
		dropped_partitions, freed_bytes, batches_deleted, errors_deleted, audit_deleted,
		export_deleted, error, managed_before, managed_after, evicted, capacity_unmet
		FROM maintenance_runs ORDER BY started_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询维护记录: %w", err)
	}
	defer rows.Close()
	out := []MaintenanceRun{}
	for rows.Next() {
		var r MaintenanceRun
		if err := rows.Scan(&r.ID, &r.StartedAt, &r.FinishedAt, &r.Trigger, &r.OK,
			&r.Dropped, &r.FreedBytes, &r.Batches, &r.Errors, &r.Audit, &r.ExportJobs, &r.Error,
			&r.ManagedBefore, &r.ManagedAfter, &r.Evicted, &r.CapacityUnmet); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurgeOldAggregates 按后台设置清理各层预聚合（含此前未清理的 QoE/会话/端口层）。
func (s *Store) PurgeOldAggregates(ctx context.Context, now time.Time, ret RetentionSettings) error {
	jobs := []struct {
		table string
		days  int
	}{
		{"agg_1m", ret.Agg1mDays},
		{"agg_1h", ret.Agg1hDays},
		{"agg_1d", ret.Agg1dDays},
		{"agg_qoe_1m", ret.QoeDays},
		{"agg_sess_1m", ret.Sess1mDays},
		{"agg_sess_1h", ret.Sess1hDays},
		{"agg_sess_1d", ret.Sess1dDays},
		{"agg_sess_port_1h", ret.Sess1hDays},
		{"agg_sess_port_1d", ret.Sess1dDays},
	}
	for _, j := range jobs {
		cutoff := dayUTC(now).AddDate(0, 0, -j.days)
		if _, err := s.pool.Exec(ctx,
			fmt.Sprintf("DELETE FROM %s WHERE bucket < $1", j.table), cutoff); err != nil {
			return fmt.Errorf("清理 %s: %w", j.table, err)
		}
	}
	return nil
}
