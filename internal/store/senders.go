package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// SenderConfig 是发送端的后台配置（名称/停用/备注），与 devices 的运行状态分表。
var ErrSenderNotFound = errors.New("发送端不存在")

type SenderConfig struct {
	Sender          string     `json:"sender"`
	DisplayName     string     `json:"display_name"`
	Enabled         bool       `json:"enabled"`
	Note            string     `json:"note"`
	TokenPrefix     *string    `json:"token_prefix,omitempty"`
	TokenLastUsedAt *time.Time `json:"token_last_used_at,omitempty"`
	TokenLastIP     *string    `json:"token_last_ip,omitempty"`
	PrevTokenUntil  *time.Time `json:"prev_token_expires_at,omitempty"`
	FirstSeen       *time.Time `json:"first_seen,omitempty"`
	LastSeen        *time.Time `json:"last_seen,omitempty"`
	Devices         int        `json:"devices"`
	// StorageBytes 是页面用的估算值；nil 表示本次估算失败。
	StorageBytes *int64 `json:"storage_bytes,omitempty"`
}

// ListSenders 返回全部发送端（devices 与 sender_configs 的并集），供后台管理页使用。
func (s *Store) ListSenders(ctx context.Context) ([]SenderConfig, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(c.sender, d.sender) AS sender,
		       COALESCE(c.display_name,''), COALESCE(c.enabled,true), COALESCE(c.note,''),
		       c.token_prefix, c.token_last_used_at, c.token_last_ip, c.prev_token_expires_at,
		       d.first_seen, d.last_seen,
		       (SELECT count(*) FROM device_assets a WHERE a.sender = COALESCE(c.sender, d.sender)) AS devices
		FROM (SELECT sender FROM devices UNION SELECT sender FROM sender_configs) u
		LEFT JOIN devices d ON d.sender = u.sender
		LEFT JOIN sender_configs c ON c.sender = u.sender
		ORDER BY COALESCE(d.last_seen, c.updated_at) DESC NULLS LAST, sender`)
	if err != nil {
		return nil, fmt.Errorf("查询发送端: %w", err)
	}
	defer rows.Close()
	out := []SenderConfig{}
	for rows.Next() {
		var c SenderConfig
		if err := rows.Scan(&c.Sender, &c.DisplayName, &c.Enabled, &c.Note,
			&c.TokenPrefix, &c.TokenLastUsedAt, &c.TokenLastIP, &c.PrevTokenUntil,
			&c.FirstSeen, &c.LastSeen, &c.Devices); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// senderDeleteTables 是删除整个发送端时清空的表。接入批次、审计、导出、删除任务
// 属于共享历史记录，保留；会话聚合没有 sender 维度，删除后按剩余流量重建。
var senderDeleteTables = []string{
	"flow_events", "dns_events", "traffic_events", "snapshots_1m",
	"agg_1m", "agg_1h", "agg_1d", "agg_qoe_1m",
	"ingest_errors", "device_assets", "snapshot_state", "interfaces",
	"peer_geo", "devices", "sender_configs",
}

func (s *Store) senderExists(ctx context.Context, sender string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM sender_configs WHERE sender=$1
		UNION ALL SELECT 1 FROM devices WHERE sender=$1
	)`, sender).Scan(&exists)
	return exists, err
}

// DeleteSenderAll 硬删除一个发送端的全部可归属数据、配置和令牌；不删除共享的
// 接入批次/审计/导出记录，也不阻止同一 sender 之后重新接入。
func (s *Store) DeleteSenderAll(ctx context.Context, sender string) error {
	if sender == "" {
		return ErrSenderNotFound
	}
	exists, err := s.senderExists(ctx, sender)
	if err != nil {
		return err
	}
	if !exists {
		return ErrSenderNotFound
	}
	from, to := s.senderFlowSpan(ctx, sender)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, table := range senderDeleteTables {
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE sender=$1`, pgIdent(table)), sender); err != nil {
			return fmt.Errorf("删除 %s: %w", table, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if !from.IsZero() {
		if err := s.RebuildSessionAggRange(ctx, from, to); err != nil {
			return fmt.Errorf("重建会话聚合: %w", err)
		}
	}
	return nil
}

// SenderPatch 是 PATCH 语义：nil 表示不改该字段。
type SenderPatch struct {
	DisplayName *string
	Enabled     *bool
	Note        *string
}

// UpdateSender 更新发送端配置；发送端不存在时创建（支持预注册）。
func (s *Store) UpdateSender(ctx context.Context, sender string, p SenderPatch) error {
	if sender == "" {
		return fmt.Errorf("sender 不能为空")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO sender_configs (sender, display_name, enabled, note, updated_at)
		VALUES ($1, COALESCE($2,''), COALESCE($3,true), COALESCE($4,''), now())
		ON CONFLICT (sender) DO UPDATE SET
			display_name = COALESCE($2, sender_configs.display_name),
			enabled      = COALESCE($3, sender_configs.enabled),
			note         = COALESCE($4, sender_configs.note),
			updated_at   = now()`,
		sender, p.DisplayName, p.Enabled, p.Note)
	if err != nil {
		return fmt.Errorf("更新发送端: %w", err)
	}
	return nil
}

// senderEnabled 供入库链路使用（阶段 B 启用停用判断）。
func (s *Store) senderEnabled(ctx context.Context, sender string) bool {
	var enabled bool
	err := s.pool.QueryRow(ctx,
		`SELECT enabled FROM sender_configs WHERE sender=$1`, sender).Scan(&enabled)
	if err != nil {
		return true // 没配置视为启用，保持旧行为
	}
	return enabled
}
