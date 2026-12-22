package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// IngestToken 是入库校验用的令牌工具：只存哈希，明文只在生成时返回一次。
type IngestToken struct {
	Sender     string     `json:"sender"`
	Prefix     string     `json:"token_prefix"`
	CreatedAt  *time.Time `json:"token_created_at,omitempty"`
	LastUsedAt *time.Time `json:"token_last_used_at,omitempty"`
	LastIP     string     `json:"token_last_ip,omitempty"`
	PrevUntil  *time.Time `json:"prev_token_expires_at,omitempty"`
}

// HashIngestToken 返回入库令牌的 SHA-256 十六进制摘要。
func HashIngestToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newTokenPlain() (string, string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain := hex.EncodeToString(buf)
	return plain, plain[:8], nil
}

// IssueSenderToken 为发送端生成/轮换令牌；宽限期内旧令牌仍可用。
func (s *Store) IssueSenderToken(ctx context.Context, sender string, graceDays int) (string, string, *time.Time, error) {
	if sender == "" {
		return "", "", nil, fmt.Errorf("sender 不能为空")
	}
	if graceDays <= 0 {
		graceDays = 7
	}
	if graceDays > 30 {
		graceDays = 30
	}
	plain, prefix, err := newTokenPlain()
	if err != nil {
		return "", "", nil, err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO sender_configs (sender) VALUES ($1)
		ON CONFLICT (sender) DO NOTHING`, sender); err != nil {
		return "", "", nil, fmt.Errorf("预创建发送端: %w", err)
	}
	var prevUntil *time.Time
	err = s.pool.QueryRow(ctx, `
		UPDATE sender_configs SET
			prev_token_hash = CASE WHEN token_hash IS NOT NULL THEN token_hash ELSE prev_token_hash END,
			prev_token_expires_at = CASE WHEN token_hash IS NOT NULL
				THEN now() + make_interval(days => $2)
				ELSE prev_token_expires_at END,
			token_hash = $1, token_prefix = $3, token_created_at = now(),
			token_last_used_at = NULL, token_last_ip = NULL, updated_at = now()
		WHERE sender = $4
		RETURNING prev_token_expires_at`, HashIngestToken(plain), graceDays, prefix, sender).Scan(&prevUntil)
	if err != nil {
		return "", "", nil, fmt.Errorf("写入令牌: %w", err)
	}
	return plain, prefix, prevUntil, nil
}

// RevokeSenderToken 清除发送端令牌（含宽限期内的旧令牌）。
func (s *Store) RevokeSenderToken(ctx context.Context, sender string) error {
	_, err := s.pool.Exec(ctx, `UPDATE sender_configs SET
		token_hash=NULL, token_prefix=NULL, token_created_at=NULL,
		prev_token_hash=NULL, prev_token_expires_at=NULL, updated_at=now()
		WHERE sender=$1`, sender)
	if err != nil {
		return fmt.Errorf("吊销令牌: %w", err)
	}
	return nil
}

// ResolveIngestToken 按令牌哈希查找发送端；宽限期内的旧令牌同样有效。
// 返回 found=false 表示令牌不属于任何发送端。
func (s *Store) ResolveIngestToken(ctx context.Context, token string) (sender string, enabled bool, found bool, err error) {
	if strings.TrimSpace(token) == "" {
		return "", false, false, nil
	}
	err = s.pool.QueryRow(ctx, `
		SELECT sender, enabled FROM sender_configs
		WHERE token_hash = $1
		   OR (prev_token_hash = $1 AND prev_token_expires_at > now())
		LIMIT 1`, HashIngestToken(token)).Scan(&sender, &enabled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, false, nil
		}
		return "", false, false, err
	}
	return sender, enabled, true, nil
}

// SenderHasToken 判断发送端是否配置了（或在宽限期内的）令牌。
func (s *Store) SenderHasToken(ctx context.Context, sender string) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM sender_configs WHERE sender=$1
		  AND (token_hash IS NOT NULL
		       OR (prev_token_hash IS NOT NULL AND prev_token_expires_at > now())))`, sender).Scan(&has)
	if err != nil {
		return false, err
	}
	return has, nil
}

// TouchSenderToken 节流更新最近使用时间/IP（每分钟最多一次）。
func (s *Store) TouchSenderToken(ctx context.Context, sender, ip string) {
	_, _ = s.pool.Exec(ctx, `UPDATE sender_configs
		SET token_last_used_at=now(), token_last_ip=$2
		WHERE sender=$1 AND (token_last_used_at IS NULL OR token_last_used_at < now()-interval '1 minute')`,
		sender, ip)
}

// IngestMode 返回入库令牌模式：compat（默认）或 strict；缓存 30 秒。
var ingestModeCache struct {
	mu sync.Mutex
	at time.Time
	v  string
}

const ingestModeTTL = 30 * time.Second

func (s *Store) IngestMode(ctx context.Context) (string, error) {
	ingestModeCache.mu.Lock()
	defer ingestModeCache.mu.Unlock()
	if ingestModeCache.v != "" && time.Since(ingestModeCache.at) < ingestModeTTL {
		return ingestModeCache.v, nil
	}
	mode := "compat"
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='ingest'`).Scan(&raw)
	if err == nil {
		var v struct {
			Mode string `json:"mode"`
		}
		if json.Unmarshal(raw, &v) == nil && (v.Mode == "compat" || v.Mode == "strict") {
			mode = v.Mode
		}
	}
	ingestModeCache.v, ingestModeCache.at = mode, time.Now()
	return mode, nil
}

// SaveIngestMode 保存令牌模式。
func (s *Store) SaveIngestMode(ctx context.Context, mode string) error {
	if mode != "compat" && mode != "strict" {
		return fmt.Errorf("令牌模式只支持 compat/strict")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at)
		VALUES ('ingest', jsonb_build_object('mode', $1::text), now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, mode)
	if err != nil {
		return fmt.Errorf("保存令牌模式: %w", err)
	}
	ingestModeCache.mu.Lock()
	ingestModeCache.v, ingestModeCache.at = mode, time.Now()
	ingestModeCache.mu.Unlock()
	return nil
}
