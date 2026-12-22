package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// factTables 与 storage/ingest 中的四类事实表一致；TimescaleDB 下对应 hypertable。
var factTables = []string{"flow_events", "dns_events", "traffic_events", "snapshots_1m"}

func isFactTable(name string) bool {
	for _, t := range factTables {
		if t == name {
			return true
		}
	}
	return false
}

// hypertableSize 返回 hypertable 当前总占用（含 chunk/索引/TOAST/列存）。
func (s *Store) hypertableSize(ctx context.Context, table string) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(hypertable_size($1::regclass), 0)`, table).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("查询 hypertable 大小 %s: %w", table, err)
	}
	return n, nil
}

// dropChunksOlderThan 用 TimescaleDB 原生 drop_chunks 删除早于 cutoff 的 chunk。
// 返回值是 chunk 名；不安装 Timescale retention policy，避免与应用的保留设置双 owner。
func (s *Store) dropChunksOlderThan(ctx context.Context, table string, cutoff time.Time) ([]string, int64, error) {
	before, err := s.hypertableSize(ctx, table)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT drop_chunks($1::regclass, older_than => $2::timestamptz)`, table, cutoff)
	if err != nil {
		return nil, 0, fmt.Errorf("删除 %s 过期 chunk: %w", table, err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, 0, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	after, err := s.hypertableSize(ctx, table)
	if err != nil {
		return names, 0, err
	}
	freed := before - after
	if freed < 0 {
		freed = 0
	}
	return names, freed, nil
}

// dropOldChunksDetailed 按各表的保留天数删除旧 chunk；与应用保留设置保持唯一 owner。
func (s *Store) dropOldChunksDetailed(ctx context.Context, now time.Time) ([]string, int64, error) {
	ret := s.retention(ctx)
	base := dayUTC(now)
	specs := []struct {
		table string
		days  int
	}{
		{"flow_events", ret.FlowDays},
		{"dns_events", ret.DNSDays},
		{"traffic_events", ret.TrafficDays},
		{"snapshots_1m", ret.SnapshotDays},
	}
	var dropped []string
	var freed int64
	for _, spec := range specs {
		cutoff := base.AddDate(0, 0, -spec.days)
		names, n, err := s.dropChunksOlderThan(ctx, spec.table, cutoff)
		if err != nil {
			return dropped, freed, err
		}
		dropped = append(dropped, names...)
		freed += n
	}
	return dropped, freed, nil
}

// chunkVictim 是 TimescaleDB 容量淘汰候选。
type chunkVictim struct {
	table string
	child string
	start time.Time
	end   time.Time
}

// chunkVictimsBefore 按全局最老顺序返回早于 cutoff 的 chunk。
func (s *Store) chunkVictimsBefore(ctx context.Context, cutoff time.Time) ([]chunkVictim, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT hypertable_name, chunk_schema || '.' || chunk_name, range_start, range_end
		FROM timescaledb_information.chunks
		WHERE hypertable_schema = current_schema() AND hypertable_name = ANY($1)
		  AND range_end <= $2::timestamptz
		ORDER BY range_end, range_start, hypertable_name`, factTables, cutoff)
	if err != nil {
		return nil, fmt.Errorf("查询旧 chunk: %w", err)
	}
	defer rows.Close()
	var out []chunkVictim
	for rows.Next() {
		var v chunkVictim
		if err := rows.Scan(&v.table, &v.child, &v.start, &v.end); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// evictOldFactChunks 是 TimescaleDB 下的容量淘汰；只删早于 MinKeepDays 的 chunk。
func (s *Store) evictOldFactChunks(ctx context.Context, floorDay time.Time, ret RetentionSettings,
	res *MaintenanceResult, cur int64) (int64, error) {
	if ret.MaxManagedBytes <= 0 || cur <= ret.MaxManagedBytes {
		return cur, nil
	}
	vics, err := s.chunkVictimsBefore(ctx, floorDay)
	if err != nil {
		return cur, err
	}
	for _, v := range vics {
		if cur <= ret.MaxManagedBytes {
			break
		}
		if ret.ArchiveBeforeDelete {
			start, end := v.start, v.end
			if _, _, err := s.ArchiveRange(ctx, v.table, &start, &end, ""); err != nil {
				return cur, fmt.Errorf("归档 chunk %s 失败: %w", v.child, err)
			}
		}
		// 只按当前最老 chunk 的 range_end 作为阈值；全局按 range_end 排序，
		// 因此一次最多删除这个 chunk，删完立即重算字节并在达标时停止。
		names, freed, err := s.dropChunksOlderThan(ctx, v.table, v.end)
		if err != nil {
			return cur, err
		}
		if len(names) > 0 {
			res.Evicted = append(res.Evicted, names...)
			// 统一用实际托管字节重算，避免压缩/归档导致差值不准。
			cur, err = s.ManagedBytes(ctx)
			if err != nil {
				return cur, err
			}
		} else if freed > 0 {
			cur -= freed
		}
	}
	return cur, nil
}

// EnsureTimescaleColumnstore 配置列存并安装压缩 policy。afterDays=0 表示关闭：
// 移除压缩 policy，但不解压已压缩 chunk。policy 只压缩、不删除，保留期仍由应用
// drop_chunks 唯一管理。
func (s *Store) EnsureTimescaleColumnstore(ctx context.Context, afterDays int) error {
	if s.engine != StorageEngineTimescale {
		return nil
	}
	if afterDays < 0 || afterDays > 3650 {
		return fmt.Errorf("列存压缩阈值需要 0–3650 天")
	}
	if afterDays == 0 {
		for _, table := range factTables {
			var old bool
			if err := s.pool.QueryRow(ctx, `SELECT EXISTS(
				SELECT 1 FROM timescaledb_information.jobs
				WHERE proc_name = 'policy_compression' AND hypertable_name = $1)`, table).Scan(&old); err != nil {
				return fmt.Errorf("查询压缩 policy %s: %w", table, err)
			}
			if old {
				if _, err := s.pool.Exec(ctx,
					`CALL remove_columnstore_policy($1::regclass)`, table); err != nil {
					return fmt.Errorf("移除压缩 policy %s: %w", table, err)
				}
			}
		}
		return nil
	}
	settings := map[string]struct {
		segment string
	}{
		"flow_events":    {"sender, dev"},
		"dns_events":     {"sender, dev"},
		"snapshots_1m":   {"sender, kind, dev"},
		"traffic_events": {"sender"},
	}
	for _, table := range factTables {
		st := settings[table]
		if _, err := s.pool.Exec(ctx, fmt.Sprintf(
			`ALTER TABLE %s SET (tsdb.enable_columnstore = true, tsdb.segmentby = %s, tsdb.orderby = 'ts DESC')`,
			pgIdent(table), quoteSQL(st.segment))); err != nil {
			return fmt.Errorf("配置列存 %s: %w", table, err)
		}
		var exists bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM timescaledb_information.jobs
			WHERE proc_name = 'policy_compression' AND hypertable_name = $1
			  AND config->>'compress_after' = ($2::interval)::text)`, table, fmt.Sprintf("%d days", afterDays)).Scan(&exists); err != nil {
			return fmt.Errorf("查询压缩 policy %s: %w", table, err)
		}
		if exists {
			continue
		}
		// 清掉同表旧阈值的 policy，再安装当前配置，保证参数变更后不会留下双 policy。
		var old bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM timescaledb_information.jobs
			WHERE proc_name = 'policy_compression' AND hypertable_name = $1)`, table).Scan(&old); err != nil {
			return err
		}
		if old {
			if _, err := s.pool.Exec(ctx,
				`CALL remove_columnstore_policy($1::regclass)`, table); err != nil {
				return fmt.Errorf("移除旧压缩 policy %s: %w", table, err)
			}
		}
		if _, err := s.pool.Exec(ctx,
			fmt.Sprintf(`CALL add_columnstore_policy(%s, after => INTERVAL '%d days')`,
				quoteSQL(table), afterDays)); err != nil {
			return fmt.Errorf("安装压缩 policy %s: %w", table, err)
		}
	}
	return nil
}

// compressedChunkCountsByTable 统计四个 hypertable 当前已压缩的 chunk 数。
func (s *Store) compressedChunkCountsByTable(ctx context.Context) (map[string]int64, error) {
	out := make(map[string]int64, len(factTables))
	for _, table := range factTables {
		out[table] = 0
	}
	rows, err := s.pool.Query(ctx, `
		SELECT hypertable_name, count(*)
		FROM timescaledb_information.chunks
		WHERE hypertable_schema = current_schema()
		  AND hypertable_name = ANY($1) AND is_compressed
		GROUP BY hypertable_name`, factTables)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		var n int64
		if err := rows.Scan(&table, &n); err != nil {
			return nil, err
		}
		out[table] = n
	}
	return out, rows.Err()
}

// RunColumnstoreCompression 立即执行当前阈值的四条压缩 policy，返回每张表本次
// 新增的压缩 chunk 数。使用 TimescaleDB 自身的 policy 逻辑，只压缩早于阈值的 chunk。
func (s *Store) RunColumnstoreCompression(ctx context.Context, afterDays int) (map[string]int64, error) {
	if s.engine != StorageEngineTimescale {
		return nil, fmt.Errorf("仅 TimescaleDB 模式支持列存压缩")
	}
	if afterDays < 1 || afterDays > 3650 {
		return nil, fmt.Errorf("列存压缩阈值需要 1–3650 天")
	}
	before, err := s.compressedChunkCountsByTable(ctx)
	if err != nil {
		return nil, fmt.Errorf("统计压缩前 chunk: %w", err)
	}
	if err := s.EnsureTimescaleColumnstore(ctx, afterDays); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT job_id, hypertable_name
		FROM timescaledb_information.jobs
		WHERE proc_name = 'policy_compression'
		  AND hypertable_schema = current_schema()
		  AND hypertable_name = ANY($1)
		  AND config->>'compress_after' = ($2::interval)::text`, factTables, fmt.Sprintf("%d days", afterDays))
	if err != nil {
		return nil, fmt.Errorf("查询压缩 policy: %w", err)
	}
	jobs := make(map[string]int64, len(factTables))
	for rows.Next() {
		var jobID int64
		var table string
		if err := rows.Scan(&jobID, &table); err != nil {
			rows.Close()
			return nil, err
		}
		jobs[table] = jobID
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, table := range factTables {
		if _, ok := jobs[table]; !ok {
			return nil, fmt.Errorf("缺少 %s 的压缩 policy", table)
		}
	}
	for _, table := range factTables {
		if _, err := s.pool.Exec(ctx, `CALL run_job($1::integer)`, jobs[table]); err != nil {
			return nil, fmt.Errorf("执行 %s 压缩任务: %w", table, err)
		}
	}
	after, err := s.compressedChunkCountsByTable(ctx)
	if err != nil {
		return nil, fmt.Errorf("统计压缩后 chunk: %w", err)
	}
	newly := make(map[string]int64, len(factTables))
	for _, table := range factTables {
		if n := after[table] - before[table]; n > 0 {
			newly[table] = n
		} else {
			newly[table] = 0
		}
	}
	return newly, nil
}

func quoteSQL(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}
