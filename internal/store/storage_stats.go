package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// TableStat 是托管表的容量明细。
type TableStat struct {
	Table       string     `json:"table"`
	Description string     `json:"description,omitempty"`
	Partitions  int        `json:"partitions"`
	Bytes       int64      `json:"bytes"`
	Oldest      *time.Time `json:"oldest,omitempty"`
	Newest      *time.Time `json:"newest,omitempty"`
	DailyBytes  int64      `json:"daily_bytes"`

	// 仅 TimescaleDB 模式填充：压缩 chunk 数和列存压缩前后占用。
	CompressedChunks       int64 `json:"compressed_chunks,omitempty"`
	ColumnstoreBytes       int64 `json:"columnstore_bytes,omitempty"`
	BeforeCompressionBytes int64 `json:"before_compression_bytes,omitempty"`
}

// StorageStats 是存储页需要的容量视图。
type StorageStats struct {
	DBSizeBytes      int64             `json:"db_size_bytes"`
	ManagedBytes     int64             `json:"managed_bytes"`
	Tables           []TableStat       `json:"table_stats"`
	Retention        RetentionSettings `json:"retention"`
	ProjectedDays    *int64            `json:"projected_days_at_cap,omitempty"`
	DailyGrowth      int64             `json:"daily_growth_bytes"`
	MinKeepBytes     int64             `json:"min_keep_bytes,omitempty"`
	StorageEngine    string            `json:"storage_engine,omitempty"`
	TimescaleVersion string            `json:"timescale_version,omitempty"`
}

// StorageStats 汇总库大小、托管字节、各表大小与按当前增速的容量预计天数。
func (s *Store) StorageStats(ctx context.Context, now time.Time) (StorageStats, error) {
	if s.engine == StorageEngineTimescale {
		return s.storageStatsTimescale(ctx, now)
	}
	out := StorageStats{Tables: []TableStat{}, StorageEngine: string(s.engine)}
	ret, err := s.LoadRetention(ctx)
	if err != nil {
		return out, err
	}
	out.Retention = ret
	if err := s.pool.QueryRow(ctx,
		`SELECT pg_database_size(current_database())`).Scan(&out.DBSizeBytes); err != nil {
		return out, fmt.Errorf("查询库大小: %w", err)
	}
	managed, err := s.ManagedBytes(ctx)
	if err != nil {
		return out, err
	}
	out.ManagedBytes = managed

	rows, err := s.pool.Query(ctx, `
		SELECT c.relname, p.relname, pg_total_relation_size(c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
		LEFT JOIN pg_class p ON p.oid = i.inhparent
		WHERE n.nspname = current_schema() AND c.relkind IN ('r','p')
		  AND (c.relname = ANY($1) OR p.relname = ANY($1))`, ManagedTables)
	if err != nil {
		return out, fmt.Errorf("查询表大小: %w", err)
	}
	defer rows.Close()
	type acc struct {
		bytes      int64
		partitions int
		oldest     *time.Time
		newest     *time.Time
		yesterday  int64
	}
	byTable := map[string]*acc{}
	for _, t := range ManagedTables {
		byTable[t] = &acc{}
	}
	prevDay := dayUTC(now).AddDate(0, 0, -1)
	for rows.Next() {
		var name string
		var parent *string
		var size int64
		if err := rows.Scan(&name, &parent, &size); err != nil {
			return out, err
		}
		table := name
		if parent != nil {
			table = *parent
		}
		a := byTable[table]
		if a == nil {
			continue
		}
		a.bytes += size
		if parent != nil {
			a.partitions++
			if d, ok := parsePartitionDay(name); ok {
				if a.oldest == nil || d.Before(*a.oldest) {
					dd := d
					a.oldest = &dd
				}
				if a.newest == nil || d.After(*a.newest) {
					dd := d
					a.newest = &dd
				}
				if d.Equal(prevDay) {
					a.yesterday += size
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	var daily int64
	for _, t := range ManagedTables {
		a := byTable[t]
		stat := TableStat{Table: t, Description: tableDescriptions[t], Partitions: a.partitions, Bytes: a.bytes,
			Oldest: a.oldest, Newest: a.newest}
		stat.DailyBytes = a.yesterday
		if stat.DailyBytes == 0 && a.partitions == 0 && a.bytes > 0 && isAggTable(t) {
			// 非分区预聚合：按覆盖天数摊到每天。
			var minBucket *time.Time
			if err := s.pool.QueryRow(ctx,
				fmt.Sprintf(`SELECT min(bucket) FROM %s`, pgIdent(t))).Scan(&minBucket); err == nil && minBucket != nil {
				days := int(now.Sub(*minBucket).Hours()/24) + 1
				if days > 0 {
					stat.DailyBytes = a.bytes / int64(days)
				}
			}
		}
		daily += stat.DailyBytes
		out.Tables = append(out.Tables, stat)
	}
	out.DailyGrowth = daily
	if ret.MaxManagedBytes > 0 && daily > 0 {
		remain := ret.MaxManagedBytes - managed
		if remain < 0 {
			remain = 0
		}
		pd := remain / daily
		out.ProjectedDays = &pd
	}
	return out, nil
}

func isAggTable(t string) bool { return strings.HasPrefix(t, "agg_") }

// tableDescriptions 与 ManagedTables 对齐，供「表容量」页面解释每张表存什么。
var tableDescriptions = map[string]string{
	"flow_events":      "流量原始日志：每条 TCP/UDP 会话的端点、应用、域名、字节、RTT、重传和 TCP 状态",
	"dns_events":       "DNS 原始日志：查询/应答的域名、类型、RCODE、应答、时延和 TTL",
	"traffic_events":   "策略事件原始日志：命中的策略、动作、规则、源/目的、应用和域名",
	"snapshots_1m":     "设备/应用/对端分钟快照：用于趋势、排行和设备资产的原始聚合输入",
	"agg_1m":           "流量趋势分钟预聚合：按维度汇总的字节、包数、流数",
	"agg_1h":           "流量趋势小时预聚合：按维度汇总的字节、包数、流数",
	"agg_1d":           "流量趋势天预聚合：按维度汇总的字节、包数、流数",
	"agg_qoe_1m":       "应用体验分钟预聚合：RTT、重传和缺失样本，按发送端/应用汇总",
	"agg_sess_1m":      "会话分布分钟预聚合：应用×协议×时长档×流量档",
	"agg_sess_1h":      "会话分布小时预聚合：应用×协议×时长档×流量档",
	"agg_sess_1d":      "会话分布天预聚合：应用×协议×时长档×流量档",
	"agg_sess_port_1h": "会话端口小时预聚合：按目的端口的流数/字节",
	"agg_sess_port_1d": "会话端口天预聚合：按目的端口的流数/字节",
	"ingest_batches":   "接入批次元数据：每次 HTTP 入库的时间、字节数、接收/重复/拒绝计数",
	"ingest_errors":    "入库失败/死信明细：无法解析或被拒绝的记录及原因",
	"device_assets":    "设备资产最新态：主机名、MAC、厂商、VLAN、接入接口等",
	"snapshot_state":   "快照游标状态：每个发送端/快照类型已处理到的位置",
	"interfaces":       "设备接口记录：发送端上报的接口名及首见/末见时间",
	"peer_geo":         "对端地理最新态：国家、省、市、区县、运营商和 GeoIP 来源",
}

// managedBytesTimescale 统计托管表：事实表走 hypertable_size，普通表走 pg_total_relation_size。
func (s *Store) managedBytesTimescale(ctx context.Context) (int64, error) {
	regular := make([]string, 0, len(ManagedTables))
	for _, t := range ManagedTables {
		if !isFactTable(t) {
			regular = append(regular, t)
		}
	}
	var n int64
	if len(regular) > 0 {
		if err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(sum(pg_total_relation_size(c.oid)),0)
			FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = current_schema() AND c.relname = ANY($1)`, regular).Scan(&n); err != nil {
			return 0, fmt.Errorf("统计托管字节: %w", err)
		}
	}
	for _, t := range factTables {
		sz, err := s.hypertableSize(ctx, t)
		if err != nil {
			return 0, err
		}
		n += sz
	}
	return n, nil
}

// tableSpansTimescale 返回 hypertable 的 chunk 覆盖范围。
func (s *Store) tableSpansTimescale(ctx context.Context) ([]TableSpan, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT hypertable_name, count(*), min(range_start), max(range_start)
		FROM timescaledb_information.chunks
		WHERE hypertable_schema = current_schema() AND hypertable_name = ANY($1)
		GROUP BY hypertable_name`, factTables)
	if err != nil {
		return nil, fmt.Errorf("查询 chunk 范围: %w", err)
	}
	defer rows.Close()
	out := []TableSpan{}
	for rows.Next() {
		var sp TableSpan
		var oldest, newest time.Time
		if err := rows.Scan(&sp.Table, &sp.Partitions, &oldest, &newest); err != nil {
			return nil, err
		}
		sp.Oldest = oldest.UTC().Format("2006-01-02")
		sp.Newest = newest.UTC().Format("2006-01-02")
		out = append(out, sp)
	}
	return out, rows.Err()
}

// metricPartitions 返回原生分区或 TimescaleDB chunk 数量。
func (s *Store) metricPartitions(ctx context.Context) (pgx.Rows, error) {
	if s.engine == StorageEngineTimescale {
		return s.pool.Query(ctx, `
			SELECT hypertable_name, count(*)
			FROM timescaledb_information.chunks
			WHERE hypertable_schema = current_schema() AND hypertable_name = ANY($1)
			GROUP BY hypertable_name`, factTables)
	}
	return s.pool.Query(ctx, `
		SELECT p.relname, count(*)
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		JOIN pg_class p ON p.oid = i.inhparent
		JOIN pg_namespace n ON n.oid = p.relnamespace
		WHERE n.nspname = current_schema()
		  AND p.relname = ANY($1)
		GROUP BY p.relname`, []string{"flow_events", "dns_events", "traffic_events", "snapshots_1m", "agg_1m", "agg_1h", "agg_1d"})
}

// storageStatsTimescale 汇总 hypertable chunk/列存与普通表占用。
func (s *Store) storageStatsTimescale(ctx context.Context, now time.Time) (StorageStats, error) {
	out := StorageStats{Tables: []TableStat{}, StorageEngine: string(StorageEngineTimescale)}
	ret, err := s.LoadRetention(ctx)
	if err != nil {
		return out, err
	}
	out.Retention = ret
	if ver, err := s.TimescaleVersion(ctx); err == nil {
		out.TimescaleVersion = ver
	}
	if err := s.pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&out.DBSizeBytes); err != nil {
		return out, fmt.Errorf("查询库大小: %w", err)
	}
	managed, err := s.ManagedBytes(ctx)
	if err != nil {
		return out, err
	}
	out.ManagedBytes = managed
	prevDay := dayUTC(now).AddDate(0, 0, -1)

	// 普通托管表。
	sizes := map[string]int64{}
	rows, err := s.pool.Query(ctx, `
		SELECT c.relname, pg_total_relation_size(c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r','p') AND c.relname = ANY($1)`, ManagedTables)
	if err != nil {
		return out, fmt.Errorf("查询普通表大小: %w", err)
	}
	for rows.Next() {
		var name string
		var size int64
		if err := rows.Scan(&name, &size); err != nil {
			rows.Close()
			return out, err
		}
		if !isFactTable(name) {
			sizes[name] = size
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	var daily int64
	for _, table := range ManagedTables {
		stat := TableStat{Table: table, Description: tableDescriptions[table]}
		if isFactTable(table) {
			sz, err := s.hypertableSize(ctx, table)
			if err != nil {
				return out, err
			}
			stat.Bytes = sz
			var chunks int64
			var oldest, newest *time.Time
			if err := s.pool.QueryRow(ctx, `
				SELECT count(*), min(range_start), max(range_start)
				FROM timescaledb_information.chunks
				WHERE hypertable_schema=current_schema() AND hypertable_name=$1`, table).
				Scan(&chunks, &oldest, &newest); err != nil {
				return out, err
			}
			stat.Partitions = int(chunks)
			stat.Oldest, stat.Newest = oldest, newest
			if err := s.pool.QueryRow(ctx, `
				SELECT COALESCE(sum(pg_total_relation_size(format('%I.%I', chunk_schema, chunk_name)::regclass)),0)
				FROM timescaledb_information.chunks
				WHERE hypertable_schema=current_schema() AND hypertable_name=$1
				  AND range_start < $3 AND range_end > $2`, table, prevDay, prevDay.AddDate(0, 0, 1)).Scan(&stat.DailyBytes); err != nil {
				return out, err
			}
			var cc, before, after int64
			if err := s.pool.QueryRow(ctx, `
				SELECT number_compressed_chunks, before_compression_total_bytes, after_compression_total_bytes
				FROM hypertable_columnstore_stats($1::regclass)`, table).Scan(&cc, &before, &after); err == nil {
				stat.CompressedChunks = cc
				stat.BeforeCompressionBytes = before
				stat.ColumnstoreBytes = after
			}
		} else {
			stat.Bytes = sizes[table]
			if stat.Bytes > 0 && isAggTable(table) {
				var minBucket *time.Time
				if err := s.pool.QueryRow(ctx,
					fmt.Sprintf(`SELECT min(bucket) FROM %s`, pgIdent(table))).Scan(&minBucket); err == nil && minBucket != nil {
					days := int(now.Sub(*minBucket).Hours()/24) + 1
					if days > 0 {
						stat.DailyBytes = stat.Bytes / int64(days)
					}
				}
			}
		}
		daily += stat.DailyBytes
		out.Tables = append(out.Tables, stat)
	}
	out.DailyGrowth = daily
	if ret.MaxManagedBytes > 0 && daily > 0 {
		remain := ret.MaxManagedBytes - managed
		if remain < 0 {
			remain = 0
		}
		pd := remain / daily
		out.ProjectedDays = &pd
	}
	return out, nil
}
