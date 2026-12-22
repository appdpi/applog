package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// AuthSettings 是登录失败锁定策略。
type AuthSettings struct {
	MaxFailed   int `json:"max_failed"`
	LockMinutes int `json:"lock_minutes"`
}

// DefaultAuthSettings 与历史行为保持一致：5 次失败锁 15 分钟。
func DefaultAuthSettings() AuthSettings {
	return AuthSettings{MaxFailed: 5, LockMinutes: 15}
}

// LoadAuthSettingsStrict 读取策略；未配置返回默认值，存储或配置损坏时返回错误。
func (s *Store) LoadAuthSettingsStrict(ctx context.Context) (AuthSettings, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='auth'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultAuthSettings(), nil
	}
	if err != nil {
		return DefaultAuthSettings(), fmt.Errorf("读取登录策略: %w", err)
	}
	var v AuthSettings
	if err := json.Unmarshal(raw, &v); err != nil {
		return DefaultAuthSettings(), fmt.Errorf("解析登录策略: %w", err)
	}
	if v.MaxFailed <= 0 || v.LockMinutes <= 0 {
		return DefaultAuthSettings(), errors.New("登录策略配置非法")
	}
	return v, nil
}

// LoadAuthSettings 读取策略；缺省/非法时回退默认值，供登录等热路径使用。
func (s *Store) LoadAuthSettings(ctx context.Context) AuthSettings {
	v, err := s.LoadAuthSettingsStrict(ctx)
	if err != nil {
		return DefaultAuthSettings()
	}
	return v
}

// SaveAuthSettings 校验并保存策略。
func (s *Store) SaveAuthSettings(ctx context.Context, v AuthSettings) error {
	if v.MaxFailed < 1 || v.MaxFailed > 20 {
		return errors.New("失败次数上限需要 1–20")
	}
	if v.LockMinutes < 1 || v.LockMinutes > 1440 {
		return errors.New("锁定时长需要 1–1440 分钟")
	}
	raw, _ := json.Marshal(v)
	_, err := s.pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('auth', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value=$1::jsonb`, string(raw))
	return err
}
