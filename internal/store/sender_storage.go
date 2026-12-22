package store

import (
	"context"
	"fmt"
	"strings"
)

// senderStorageTables 是能直接归属到发送端的表。会话聚合和接入批次是全局/多 sender
// 共享的，不在这里按行数硬拆；估算值只表示发送端可归属的数据占用。
var senderStorageTables = []string{
	"flow_events", "dns_events", "traffic_events", "snapshots_1m",
	"agg_1m", "agg_1h", "agg_1d", "agg_qoe_1m",
	"ingest_errors", "device_assets", "snapshot_state", "interfaces",
	"peer_geo", "devices", "sender_configs",
}

// SenderStorageBytes 按各表 sender 行数占比估算每个发送端的存储占用。
// 表内行宽/索引分布并不均匀，因此页面必须标为估算，不能当作精确计量。
func (s *Store) SenderStorageBytes(ctx context.Context) (map[string]int64, error) {
	sizes, err := s.senderTableSizes(ctx)
	if err != nil {
		return nil, err
	}
	parts := make([]string, 0, len(senderStorageTables))
	for _, table := range senderStorageTables {
		parts = append(parts, fmt.Sprintf(
			`SELECT '%s' AS tbl, COALESCE(sender,'') AS sender, count(*) AS n FROM %s GROUP BY 2`,
			strings.ReplaceAll(table, "'", "''"), pgIdent(table)))
	}
	rows, err := s.pool.Query(ctx, strings.Join(parts, " UNION ALL "))
	if err != nil {
		return nil, fmt.Errorf("统计发送端行数: %w", err)
	}
	defer rows.Close()
	totals := map[string]int64{}
	type countRow struct {
		table  string
		sender string
		n      int64
	}
	counts := []countRow{}
	for rows.Next() {
		var r countRow
		if err := rows.Scan(&r.table, &r.sender, &r.n); err != nil {
			return nil, err
		}
		totals[r.table] += r.n
		counts = append(counts, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range counts {
		total := totals[r.table]
		if total <= 0 || r.sender == "" {
			continue
		}
		out[r.sender] += int64(float64(sizes[r.table]) * float64(r.n) / float64(total))
	}
	return out, nil
}

// SenderStorageBytesFor 只计算指定发送端的估算占用；用于后台点击“计算占用”时按需计算。
func (s *Store) SenderStorageBytesFor(ctx context.Context, sender string) (int64, error) {
	exists, err := s.senderExists(ctx, sender)
	if err != nil {
		return 0, err
	}
	if !exists {
		return 0, ErrSenderNotFound
	}
	sizes, err := s.senderTableSizes(ctx)
	if err != nil {
		return 0, err
	}
	parts := make([]string, 0, len(senderStorageTables))
	for _, table := range senderStorageTables {
		parts = append(parts, fmt.Sprintf(
			`SELECT '%s' AS tbl, count(*) AS total, count(*) FILTER (WHERE sender=$1) AS mine FROM %s`,
			strings.ReplaceAll(table, "'", "''"), pgIdent(table)))
	}
	rows, err := s.pool.Query(ctx, strings.Join(parts, " UNION ALL "), sender)
	if err != nil {
		return 0, fmt.Errorf("统计发送端行数: %w", err)
	}
	defer rows.Close()
	var out int64
	for rows.Next() {
		var table string
		var total, mine int64
		if err := rows.Scan(&table, &total, &mine); err != nil {
			return 0, err
		}
		if total > 0 && mine > 0 {
			out += int64(float64(sizes[table]) * float64(mine) / float64(total))
		}
	}
	return out, rows.Err()
}

// senderTableSizes 汇总父表及所有分区（含索引/TOAST）的物理大小。
func (s *Store) senderTableSizes(ctx context.Context) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(p.relname, c.relname) AS tbl, sum(pg_total_relation_size(c.oid))
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
		LEFT JOIN pg_class p ON p.oid = i.inhparent
		WHERE n.nspname = current_schema() AND c.relkind IN ('r','p')
		  AND (c.relname = ANY($1) OR p.relname = ANY($1))
		GROUP BY 1`, senderStorageTables)
	if err != nil {
		return nil, fmt.Errorf("查询发送端表大小: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var table string
		var size int64
		if err := rows.Scan(&table, &size); err != nil {
			return nil, err
		}
		// native 的 SQL 已把子分区大小归并到父表名，必须保留事实表条目；
		// 只有 timescale 模式随后用 hypertable_size 覆盖事实表。
		if s.engine != StorageEngineTimescale || !isFactTable(table) {
			out[table] = size
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if s.engine == StorageEngineTimescale {
		for _, table := range factTables {
			size, err := s.hypertableSize(ctx, table)
			if err != nil {
				return nil, err
			}
			out[table] = size
		}
	}
	return out, nil
}
