package store

import (
	"context"
	"fmt"
	"strings"
)

// StorageEngine 是事实表的存储实现。本项目仅支持 TimescaleDB，不再支持
// 原生 PostgreSQL 天分区；保留类型供 API/日志表示当前引擎。
type StorageEngine string

const StorageEngineTimescale StorageEngine = "timescaledb"

// Engine 返回当前存储引擎（始终为 TimescaleDB）。
func (s *Store) Engine() StorageEngine { return StorageEngineTimescale }

// validateTimescale 在迁移前确认扩展与 shared_preload_libraries；避免以错误模式启动。
func (s *Store) validateTimescale(ctx context.Context) error {
	var ext string
	err := s.pool.QueryRow(ctx,
		`SELECT extversion FROM pg_extension WHERE extname = 'timescaledb'`).Scan(&ext)
	if err != nil {
		return fmt.Errorf("timescaledb 扩展未安装；请先执行 CREATE EXTENSION timescaledb CASCADE: %w", err)
	}
	var preload string
	if err := s.pool.QueryRow(ctx, `SHOW shared_preload_libraries`).Scan(&preload); err != nil {
		return fmt.Errorf("读取 shared_preload_libraries: %w", err)
	}
	found := false
	for _, item := range strings.Split(preload, ",") {
		if strings.TrimSpace(item) == "timescaledb" {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("shared_preload_libraries 不包含 timescaledb（当前 %q）", preload)
	}
	return nil
}

// TimescaleVersion 返回扩展版本。
func (s *Store) TimescaleVersion(ctx context.Context) (string, error) {
	var ext string
	err := s.pool.QueryRow(ctx, `SELECT extversion FROM pg_extension WHERE extname='timescaledb'`).Scan(&ext)
	return ext, err
}

// checkLegacyNativeSchema 阻止旧的原生 PostgreSQL 分区库直接启动。
// 旧库只有 version=1 起头的 native 迁移记录，没有 TimescaleDB 1001 基线。
func (s *Store) checkLegacyNativeSchema(ctx context.Context) error {
	var nativeBase bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=1)`).Scan(&nativeBase); err != nil {
		return err
	}
	if nativeBase {
		return fmt.Errorf("检测到旧的原生 PostgreSQL 分区 schema；本项目仅支持 TimescaleDB，请使用新的 TimescaleDB 数据库（旧数据请通过导出/迁移流程迁移）")
	}
	return nil
}

// parseSnapshotKinds 解析 APPLOG_SNAPSHOT_KINDS；空/all 表示四类都写原表。
func parseSnapshotKinds(v string) (map[string]struct{}, error) {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" || v == "all" {
		return nil, nil
	}
	out := make(map[string]struct{})
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		switch item {
		case "ip", "app", "domain", "peer":
			out[item] = struct{}{}
		default:
			return nil, fmt.Errorf("APPLOG_SNAPSHOT_KINDS 含未知类型: %q", item)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("APPLOG_SNAPSHOT_KINDS 为空；使用 all 或 ip,app,domain,peer")
	}
	return out, nil
}

// storeSnapshot 判断某类快照是否写入原表；即使不写原表，聚合/状态仍会处理。
func (s *Store) storeSnapshot(kind string) bool {
	if s.snapshotKinds == nil {
		return true
	}
	_, ok := s.snapshotKinds[kind]
	return ok
}
