package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/suling/applog/internal/config"
)

// LoadMCPSettings 读取后台保存的 MCP 运行期设置；第二个返回值表示是否存在数据库覆盖。
func (s *Store) LoadMCPSettings(ctx context.Context) (config.MCPRuntimeSettings, bool, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='mcp'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return config.MCPRuntimeSettings{}, false, nil
	}
	if err != nil {
		return config.MCPRuntimeSettings{}, false, fmt.Errorf("读取 MCP 设置: %w", err)
	}
	var out config.MCPRuntimeSettings
	if err := json.Unmarshal(raw, &out); err != nil {
		return config.MCPRuntimeSettings{}, true, fmt.Errorf("解析 MCP 设置: %w", err)
	}
	normalized, err := config.NormalizeMCPRuntimeSettings(out)
	if err != nil {
		return config.MCPRuntimeSettings{}, true, fmt.Errorf("校验 MCP 设置: %w", err)
	}
	return normalized, true, nil
}

// SaveMCPSettings 校验并覆盖写入 MCP 运行期设置。
func (s *Store) SaveMCPSettings(ctx context.Context, in config.MCPRuntimeSettings) error {
	normalized, err := config.NormalizeMCPRuntimeSettings(in)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at)
		VALUES ('mcp', $1, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, raw)
	if err != nil {
		return fmt.Errorf("保存 MCP 设置: %w", err)
	}
	return nil
}

// DeleteMCPSettings 删除数据库覆盖，之后 MCP 回退到环境变量默认值。
func (s *Store) DeleteMCPSettings(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM app_settings WHERE key='mcp'`); err != nil {
		return fmt.Errorf("删除 MCP 设置: %w", err)
	}
	return nil
}
