package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// MCP token 前缀。完整 token 仅创建时返回一次，数据库只保存 SHA-256 哈希与前缀。
const mcpTokenPrefix = "applog_mcp_"
const mcpTokenDisplaySuffix = 8

// MCP token 派生状态；与数据库列的对应关系见 MCPToken.StatusAt。
const (
	MCPTokenStatusActive   = "active"
	MCPTokenStatusDisabled = "disabled"
	MCPTokenStatusExpired  = "expired"
	MCPTokenStatusRevoked  = "revoked"
)

var (
	ErrMCPTokenNotFound = errors.New("MCP token 不存在")
	ErrMCPTokenRevoked  = errors.New("MCP token 已撤销")
)

// MCPToken 是数据库 MCP token 的非秘密元数据；TokenHash 不序列化也不向 API 返回。
type MCPToken struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	Enabled   bool       `json:"enabled"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
	Status    string     `json:"status"`
}

// StatusAt 派生 token 状态：撤销 > 禁用 > 过期 > 有效。
func (t MCPToken) StatusAt(now time.Time) string {
	now = now.UTC()
	switch {
	case t.RevokedAt != nil:
		return MCPTokenStatusRevoked
	case !t.Enabled:
		return MCPTokenStatusDisabled
	case t.ExpiresAt != nil && !now.Before(*t.ExpiresAt):
		return MCPTokenStatusExpired
	default:
		return MCPTokenStatusActive
	}
}

// ActiveAt 表示 token 当前可用于 MCP 认证。
func (t MCPToken) ActiveAt(now time.Time) bool {
	return t.StatusAt(now) == MCPTokenStatusActive
}

const mcpTokenColumns = `id, name, prefix, enabled, created_by, created_at, expires_at, revoked_at`

func scanMCPToken(row pgx.Row) (MCPToken, error) {
	var t MCPToken
	var expiresAt, revokedAt *time.Time
	if err := row.Scan(&t.ID, &t.Name, &t.Prefix, &t.Enabled, &t.CreatedBy,
		&t.CreatedAt, &expiresAt, &revokedAt); err != nil {
		return MCPToken{}, err
	}
	t.ExpiresAt = expiresAt
	t.RevokedAt = revokedAt
	t.Status = t.StatusAt(time.Now().UTC())
	return t, nil
}

func hashMCPToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func generateMCPToken() (secret, prefix, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", "", err
	}
	secret = mcpTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	prefix = secret[:len(mcpTokenPrefix)+mcpTokenDisplaySuffix]
	return secret, prefix, hashMCPToken(secret), nil
}

// CreateMCPToken 生成新 token；明文只在此返回，数据库仅保存哈希。
func (s *Store) CreateMCPToken(ctx context.Context, name string, expiresAt *time.Time, createdBy string) (string, MCPToken, error) {
	secret, prefix, hash, err := generateMCPToken()
	if err != nil {
		return "", MCPToken{}, fmt.Errorf("生成 MCP token: %w", err)
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO mcp_tokens (name, prefix, token_hash, created_by, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+mcpTokenColumns, name, prefix, hash, createdBy, expiresAt)
	token, err := scanMCPToken(row)
	if err != nil {
		return "", MCPToken{}, fmt.Errorf("创建 MCP token: %w", err)
	}
	return secret, token, nil
}

// ListMCPTokens 返回全部 token 元数据（含已撤销记录），按创建时间倒序。
func (s *Store) ListMCPTokens(ctx context.Context) ([]MCPToken, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+mcpTokenColumns+` FROM mcp_tokens
		ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("列出 MCP token: %w", err)
	}
	defer rows.Close()
	out := []MCPToken{}
	for rows.Next() {
		token, err := scanMCPToken(rows)
		if err != nil {
			return nil, fmt.Errorf("读取 MCP token: %w", err)
		}
		out = append(out, token)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMCPToken 按 id 读取 token 元数据。
func (s *Store) GetMCPToken(ctx context.Context, id int64) (MCPToken, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+mcpTokenColumns+` FROM mcp_tokens WHERE id=$1`, id)
	token, err := scanMCPToken(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return MCPToken{}, false, nil
	}
	if err != nil {
		return MCPToken{}, false, fmt.Errorf("读取 MCP token: %w", err)
	}
	return token, true, nil
}

// LookupMCPToken 按明文 token 的 SHA-256 哈希查找；返回的记录可能已禁用/过期/撤销，由调用方校验。
func (s *Store) LookupMCPToken(ctx context.Context, secret string) (MCPToken, bool, error) {
	if secret == "" {
		return MCPToken{}, false, nil
	}
	row := s.pool.QueryRow(ctx, `SELECT `+mcpTokenColumns+` FROM mcp_tokens WHERE token_hash=$1`, hashMCPToken(secret))
	token, err := scanMCPToken(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return MCPToken{}, false, nil
	}
	if err != nil {
		return MCPToken{}, false, fmt.Errorf("查找 MCP token: %w", err)
	}
	return token, true, nil
}

// SetMCPTokenEnabled 启用/禁用未撤销 token；已撤销返回 ErrMCPTokenRevoked。
func (s *Store) SetMCPTokenEnabled(ctx context.Context, id int64, enabled bool) (MCPToken, error) {
	row := s.pool.QueryRow(ctx, `UPDATE mcp_tokens SET enabled=$2
		WHERE id=$1 AND revoked_at IS NULL
		RETURNING `+mcpTokenColumns, id, enabled)
	token, err := scanMCPToken(row)
	if !errors.Is(err, pgx.ErrNoRows) {
		if err != nil {
			return MCPToken{}, fmt.Errorf("更新 MCP token: %w", err)
		}
		return token, nil
	}
	_, exists, gerr := s.GetMCPToken(ctx, id)
	if gerr != nil {
		return MCPToken{}, gerr
	}
	if !exists {
		return MCPToken{}, ErrMCPTokenNotFound
	}
	return MCPToken{}, ErrMCPTokenRevoked
}

// RevokeMCPToken 软撤销 token（保留记录用于审计）；重复撤销幂等并保留原 revoked_at。
func (s *Store) RevokeMCPToken(ctx context.Context, id int64) (MCPToken, error) {
	row := s.pool.QueryRow(ctx, `UPDATE mcp_tokens
		SET enabled=false, revoked_at=COALESCE(revoked_at, now())
		WHERE id=$1
		RETURNING `+mcpTokenColumns, id)
	token, err := scanMCPToken(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return MCPToken{}, ErrMCPTokenNotFound
	}
	if err != nil {
		return MCPToken{}, fmt.Errorf("撤销 MCP token: %w", err)
	}
	return token, nil
}
