package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// TimePreset 是管理员定义的快捷时间维度（数字 + 单位）。
type TimePreset struct {
	N int    `json:"n"`
	U string `json:"u"` // minute | hour | day
}

// QuerySettings 是「查询界面」配置。
//
// Default 指向某个快捷维度的标识（如 "12h"、"7d"），打开/切换页面时默认选中它；
// 为空或不再存在于 Presets 中时回退到第一条。
type QuerySettings struct {
	Presets       []TimePreset `json:"presets"`
	Default       string       `json:"default"`
	ExcludeIngest bool         `json:"exclude_ingest"`
}

// presetKey 生成快捷维度的稳定标识，与前端 id 规则一致。
func presetKey(item TimePreset) string {
	unit := "h"
	switch item.U {
	case "minute":
		unit = "m"
	case "day":
		unit = "d"
	}
	return fmt.Sprintf("%d%s", item.N, unit)
}

// NormalizeDefault 返回合法默认项：指定项存在则用之，否则取第一条。
func (q QuerySettings) NormalizeDefault() string {
	if len(q.Presets) == 0 {
		return ""
	}
	for _, item := range q.Presets {
		if presetKey(item) == q.Default {
			return q.Default
		}
	}
	return presetKey(q.Presets[0])
}

var presetUnits = map[string]bool{"minute": true, "hour": true, "day": true}

// ValidatePresets 校验：1–4 条、数字 1–999、单位合法、不允许重复。
func ValidatePresets(presets []TimePreset) error {
	if len(presets) == 0 || len(presets) > 4 {
		return fmt.Errorf("快捷时间需要 1–4 条")
	}
	seen := make(map[string]bool, len(presets))
	for _, item := range presets {
		if item.N < 1 || item.N > 999 {
			return fmt.Errorf("数值需要在 1–999 之间")
		}
		if !presetUnits[item.U] {
			return fmt.Errorf("单位只支持分钟/小时/天")
		}
		key := fmt.Sprintf("%d%s", item.N, item.U)
		if seen[key] {
			return fmt.Errorf("存在重复的时间维度")
		}
		seen[key] = true
	}
	return nil
}

// GetQuerySettings 读取配置；缺失时返回默认值。
func (s *Store) GetQuerySettings(ctx context.Context) (QuerySettings, error) {
	out := QuerySettings{
		Presets: []TimePreset{{N: 1, U: "hour"}, {N: 12, U: "hour"}, {N: 24, U: "hour"}, {N: 7, U: "day"}},
	}
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = 'query'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return QuerySettings{}, fmt.Errorf("读取查询配置: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return QuerySettings{}, fmt.Errorf("解析查询配置: %w", err)
	}
	if len(out.Presets) == 0 {
		out.Presets = []TimePreset{{N: 1, U: "hour"}}
	}
	out.Default = out.NormalizeDefault()
	return out, nil
}

// SaveQuerySettings 校验后整体写入。
func (s *Store) SaveQuerySettings(ctx context.Context, in QuerySettings) error {
	if err := ValidatePresets(in.Presets); err != nil {
		return err
	}
	in.Default = in.NormalizeDefault()
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at)
		VALUES ('query', $1, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, raw); err != nil {
		return fmt.Errorf("保存查询配置: %w", err)
	}
	return nil
}

// RetentionSettings 是可在后台调整的清理周期（天数）与查询护栏。
// 阶段 C 会在此基础上扩展原始/预聚合分层的保留期与容量上限。
type RetentionSettings struct {
	FlowDays     int `json:"flow_days"`
	DNSDays      int `json:"dns_days"`
	TrafficDays  int `json:"traffic_days"`
	SnapshotDays int `json:"snapshot_days"`

	Agg1mDays int `json:"agg_1m_days"`
	Agg1hDays int `json:"agg_1h_days"`
	Agg1dDays int `json:"agg_1d_days"`
	QoeDays   int `json:"qoe_days"`

	Sess1mDays int `json:"sess_1m_days"`
	Sess1hDays int `json:"sess_1h_days"`
	Sess1dDays int `json:"sess_1d_days"`

	BatchesDays      int `json:"batches_days"`
	DeadLetterDays   int `json:"dead_letter_days"`
	ExportDays       int `json:"export_days"`
	AuditDays        int `json:"audit_days"`
	MaxQuerySpanDays int `json:"max_query_span_days"`

	MaxManagedBytes     int64 `json:"max_managed_bytes"`
	MinKeepDays         int   `json:"min_keep_days"`
	StorageWarnPct      int   `json:"storage_warn_pct"`
	ArchiveBeforeDelete bool  `json:"archive_before_delete"`
}

// ColumnstoreSettings 是 TimescaleDB 列存压缩阈值的数据库覆盖值；
// 未配置时遵循环境变量 APPLOG_TIMESCALE_COLUMNSTORE_AFTER_DAYS。AfterDays=0 表示关闭。
type ColumnstoreSettings struct {
	AfterDays int `json:"after_days"`
}

func validateColumnstoreAfterDays(days int) error {
	if days < 0 || days > 3650 {
		return fmt.Errorf("列存压缩阈值需要 0–3650 天")
	}
	return nil
}

// StoredColumnstoreSettings 读取已保存的列存阈值；第二个返回值为是否显式配置。
func (s *Store) StoredColumnstoreSettings(ctx context.Context) (ColumnstoreSettings, bool, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='columnstore'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return ColumnstoreSettings{}, false, nil
	}
	if err != nil {
		return ColumnstoreSettings{}, false, fmt.Errorf("读取列存设置: %w", err)
	}
	var out ColumnstoreSettings
	if err := json.Unmarshal(raw, &out); err != nil {
		return ColumnstoreSettings{}, false, fmt.Errorf("解析列存设置: %w", err)
	}
	if err := validateColumnstoreAfterDays(out.AfterDays); err != nil {
		return ColumnstoreSettings{}, true, err
	}
	return out, true, nil
}

// SaveColumnstoreSettings 覆盖写入列存阈值。
func (s *Store) SaveColumnstoreSettings(ctx context.Context, in ColumnstoreSettings) error {
	if err := validateColumnstoreAfterDays(in.AfterDays); err != nil {
		return err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at)
		VALUES ('columnstore', $1, now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, raw); err != nil {
		return fmt.Errorf("保存列存设置: %w", err)
	}
	return nil
}

// DeleteColumnstoreSettings 删除数据库覆盖值，恢复遵循环境变量。
func (s *Store) DeleteColumnstoreSettings(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM app_settings WHERE key='columnstore'`); err != nil {
		return fmt.Errorf("删除列存设置: %w", err)
	}
	return nil
}

// DefaultRetention 与历史行为保持一致，并补齐此前没有清理的预聚合层。
func DefaultRetention() RetentionSettings {
	return RetentionSettings{
		FlowDays:     30,
		DNSDays:      30,
		TrafficDays:  30,
		SnapshotDays: 365,

		Agg1mDays: 7,
		Agg1hDays: 180,
		Agg1dDays: 730,
		QoeDays:   30,

		Sess1mDays: 7,
		Sess1hDays: 60,
		Sess1dDays: 365,

		BatchesDays:      30,
		DeadLetterDays:   30,
		ExportDays:       30,
		AuditDays:        365,
		MaxQuerySpanDays: 60,

		MaxManagedBytes: 0,
		MinKeepDays:     2,
		StorageWarnPct:  80,
	}
}

func (r *RetentionSettings) normalize() {
	d := DefaultRetention()
	clampDays := func(v *int, def int) {
		if *v <= 0 || *v > 3650 {
			*v = def
		}
	}
	clampDays(&r.FlowDays, d.FlowDays)
	clampDays(&r.DNSDays, d.DNSDays)
	clampDays(&r.TrafficDays, d.TrafficDays)
	clampDays(&r.SnapshotDays, d.SnapshotDays)
	clampDays(&r.Agg1mDays, d.Agg1mDays)
	clampDays(&r.Agg1hDays, d.Agg1hDays)
	clampDays(&r.Agg1dDays, d.Agg1dDays)
	clampDays(&r.QoeDays, d.QoeDays)
	clampDays(&r.Sess1mDays, d.Sess1mDays)
	clampDays(&r.Sess1hDays, d.Sess1hDays)
	clampDays(&r.Sess1dDays, d.Sess1dDays)
	clampDays(&r.BatchesDays, d.BatchesDays)
	clampDays(&r.DeadLetterDays, d.DeadLetterDays)
	clampDays(&r.ExportDays, d.ExportDays)
	clampDays(&r.AuditDays, d.AuditDays)
	clampDays(&r.MaxQuerySpanDays, d.MaxQuerySpanDays)
	if r.MaxQuerySpanDays > 400 {
		r.MaxQuerySpanDays = 400
	}
	if r.MinKeepDays <= 0 || r.MinKeepDays > 30 {
		r.MinKeepDays = d.MinKeepDays
	}
	if r.StorageWarnPct < 50 || r.StorageWarnPct > 99 {
		r.StorageWarnPct = d.StorageWarnPct
	}
	if r.MaxManagedBytes != 0 && r.MaxManagedBytes < 100<<20 {
		r.MaxManagedBytes = 0 // 小于 100MB 的上限视为未启用，避免误删
	}
}

// NormalizeForAdmin 为后台保存请求补齐缺省字段；非法值留给校验函数拒绝。
func (r *RetentionSettings) NormalizeForAdmin() {
	d := DefaultRetention()
	fill := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	fill(&r.FlowDays, d.FlowDays)
	fill(&r.DNSDays, d.DNSDays)
	fill(&r.TrafficDays, d.TrafficDays)
	fill(&r.SnapshotDays, d.SnapshotDays)
	fill(&r.Agg1mDays, d.Agg1mDays)
	fill(&r.Agg1hDays, d.Agg1hDays)
	fill(&r.Agg1dDays, d.Agg1dDays)
	fill(&r.QoeDays, d.QoeDays)
	fill(&r.Sess1mDays, d.Sess1mDays)
	fill(&r.Sess1hDays, d.Sess1hDays)
	fill(&r.Sess1dDays, d.Sess1dDays)
	fill(&r.BatchesDays, d.BatchesDays)
	fill(&r.DeadLetterDays, d.DeadLetterDays)
	fill(&r.ExportDays, d.ExportDays)
	fill(&r.AuditDays, d.AuditDays)
	fill(&r.MaxQuerySpanDays, d.MaxQuerySpanDays)
	if r.MinKeepDays == 0 {
		r.MinKeepDays = d.MinKeepDays
	}
	if r.StorageWarnPct == 0 {
		r.StorageWarnPct = d.StorageWarnPct
	}
}

// LoadRetention 读取后台清理设置；没有配置时返回默认值。
func (s *Store) LoadRetention(ctx context.Context) (RetentionSettings, error) {
	out := DefaultRetention()
	var raw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT value FROM app_settings WHERE key='retention'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil // 未配置：用默认值
	}
	if err != nil {
		return out, fmt.Errorf("读取 retention 设置: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return DefaultRetention(), fmt.Errorf("解析 retention 设置: %w", err)
	}
	out.normalize()
	return out, nil
}

// retention 返回缓存 30 秒的清理设置，供入库/维护热路径使用。
func (s *Store) retention(ctx context.Context) RetentionSettings {
	s.retMu.Lock()
	defer s.retMu.Unlock()
	if !s.retAt.IsZero() && time.Since(s.retAt) < 30*time.Second {
		return s.ret
	}
	r := DefaultRetention()
	var raw []byte
	if err := s.pool.QueryRow(ctx,
		`SELECT value FROM app_settings WHERE key='retention'`).Scan(&raw); err == nil {
		if json.Unmarshal(raw, &r) == nil {
			r.normalize()
		} else {
			r = DefaultRetention()
		}
	}
	s.ret, s.retAt = r, time.Now()
	return r
}

// SaveRetention 覆盖写入清理设置。
func (s *Store) SaveRetention(ctx context.Context, r RetentionSettings) error {
	r.normalize()
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO app_settings (key, value, updated_at)
		VALUES ('retention', $1, now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, raw)
	if err != nil {
		return fmt.Errorf("保存 retention 设置: %w", err)
	}
	s.retMu.Lock()
	s.ret, s.retAt = r, time.Now()
	s.retMu.Unlock()
	return nil
}

// SetExportDir 让定时维护也能清理导出文件（由 API 启动时注入）。
func (s *Store) SetExportDir(dir string) {
	s.exportDir = dir
}

// CleanupRetention 按设置清理接入记录、死信、审计与过期导出任务/文件。
func (s *Store) CleanupRetention(ctx context.Context, now time.Time, ret RetentionSettings, res *MaintenanceResult) error {
	day := dayUTC(now)
	cut := func(days int) time.Time { return day.AddDate(0, 0, -days) }
	deletes := []struct {
		table string
		col   string
		days  int
		dst   *int64
	}{
		{"ingest_batches", "received_at", ret.BatchesDays, &res.Batches},
		{"ingest_errors", "received_at", ret.DeadLetterDays, &res.Errors},
		{"audit_log", "ts", ret.AuditDays, &res.Audit},
	}
	for _, d := range deletes {
		tag, err := s.pool.Exec(ctx,
			fmt.Sprintf("DELETE FROM %s WHERE %s < $1", d.table, d.col), cut(d.days))
		if err != nil {
			return fmt.Errorf("清理 %s: %w", d.table, err)
		}
		if d.dst != nil {
			*d.dst = tag.RowsAffected()
		}
	}
	if err := s.cleanupExports(ctx, cut(ret.ExportDays), &res.ExportJobs); err != nil {
		return err
	}
	// 投递记录只保留最近 200 条，避免 webhook 长期运行涨表。
	_, _ = s.pool.Exec(ctx, `DELETE FROM notify_deliveries WHERE id NOT IN (
		SELECT id FROM notify_deliveries ORDER BY ts DESC LIMIT 200)`)
	return nil
}

func (s *Store) cleanupExports(ctx context.Context, cutoff time.Time, deleted *int64) error {
	rows, err := s.pool.Query(ctx,
		`SELECT id FROM export_jobs WHERE created_at < $1 AND status IN ('done','failed')`, cutoff)
	if err != nil {
		return fmt.Errorf("查询过期导出任务: %w", err)
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	if dir := strings.TrimSpace(s.exportDir); dir != "" {
		for _, id := range ids {
			_ = os.Remove(filepath.Join(dir, fmt.Sprintf("job-%d.csv", id)))
		}
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM export_jobs WHERE id = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("删除过期导出任务: %w", err)
	}
	*deleted = tag.RowsAffected()
	return nil
}
