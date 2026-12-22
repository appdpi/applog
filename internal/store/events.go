package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SystemEvent 是一条站内事件。
type SystemEvent struct {
	ID         int64           `json:"id"`
	TS         time.Time       `json:"ts"`
	Level      string          `json:"level"`
	Kind       string          `json:"kind"`
	Key        string          `json:"key"`
	Title      string          `json:"title"`
	Detail     json.RawMessage `json:"detail"`
	NotifiedAt *time.Time      `json:"notified_at,omitempty"`
	AckedAt    *time.Time      `json:"acked_at,omitempty"`
}

// NotifySettings 是 webhook 通知配置。
type NotifySettings struct {
	WebhookURL string   `json:"webhook_url"`
	Secret     string   `json:"secret,omitempty"`
	Enabled    bool     `json:"enabled"`
	Events     []string `json:"events"`
}

type notifySettingsJSON struct {
	WebhookURL string   `json:"webhook_url"`
	Secret     string   `json:"secret"`
	Enabled    bool     `json:"enabled"`
	Events     []string `json:"events"`
}

// EmitSystemEvent 写入事件；同 (kind,key) 6 小时内已存在则跳过并返回 false。
func (s *Store) EmitSystemEvent(ctx context.Context, level, kind, key, title string, detail map[string]any) (bool, error) {
	raw, _ := json.Marshal(detail)
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var id int64
	err := s.pool.QueryRow(ctx, `INSERT INTO system_events (level, kind, key, title, detail)
		SELECT $1,$2,$3,$4,$5::jsonb
		WHERE NOT EXISTS (SELECT 1 FROM system_events WHERE kind=$2 AND key=$3 AND ts > now() - interval '6 hours')
		RETURNING id`, level, kind, key, title, string(raw)).Scan(&id)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return false, nil
		}
		return false, err
	}
	go s.deliverEvent(id)
	return true, nil
}

// ListSystemEvents 按过滤条件返回事件（倒序）。
func (s *Store) ListSystemEvents(ctx context.Context, kind, level string, unackedOnly bool, limit int) ([]SystemEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	conds := []string{"1=1"}
	args := []any{}
	if kind != "" {
		args = append(args, kind)
		conds = append(conds, fmt.Sprintf("kind=$%d", len(args)))
	}
	if level != "" {
		args = append(args, level)
		conds = append(conds, fmt.Sprintf("level=$%d", len(args)))
	}
	if unackedOnly {
		conds = append(conds, "acked_at IS NULL")
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT id, ts, level, kind, key, title, detail, notified_at, acked_at
		FROM system_events WHERE %s ORDER BY ts DESC LIMIT $%d`, strings.Join(conds, " AND "), len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SystemEvent{}
	for rows.Next() {
		var e SystemEvent
		if err := rows.Scan(&e.ID, &e.TS, &e.Level, &e.Kind, &e.Key, &e.Title, &e.Detail, &e.NotifiedAt, &e.AckedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AckSystemEvents 标记事件已读；id=0 表示全部。
func (s *Store) AckSystemEvents(ctx context.Context, id int64) (int64, error) {
	var tag interface{ RowsAffected() int64 }
	var err error
	if id > 0 {
		tag, err = s.pool.Exec(ctx, `UPDATE system_events SET acked_at=now() WHERE id=$1 AND acked_at IS NULL`, id)
	} else {
		tag, err = s.pool.Exec(ctx, `UPDATE system_events SET acked_at=now() WHERE acked_at IS NULL`)
	}
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// UnackedEventCount 返回未读事件数（概览角标用）。
func (s *Store) UnackedEventCount(ctx context.Context) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM system_events WHERE acked_at IS NULL`).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------- 通知配置

func (s *Store) LoadNotifyStrict(ctx context.Context) (NotifySettings, error) {
	defaults := NotifySettings{Events: defaultNotifyEvents()}
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key='notify'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, fmt.Errorf("读取通知配置: %w", err)
	}
	var v notifySettingsJSON
	if err := json.Unmarshal(raw, &v); err != nil {
		return defaults, fmt.Errorf("解析通知配置: %w", err)
	}
	ev := v.Events
	if len(ev) == 0 {
		ev = defaultNotifyEvents()
	}
	return NotifySettings{WebhookURL: v.WebhookURL, Secret: v.Secret, Enabled: v.Enabled, Events: ev}, nil
}

// LoadNotify 读取通知配置；缺省/损坏时回退默认值，供事件投递热路径使用。
func (s *Store) LoadNotify(ctx context.Context) NotifySettings {
	n, err := s.LoadNotifyStrict(ctx)
	if err != nil {
		return NotifySettings{Events: defaultNotifyEvents()}
	}
	return n
}

func defaultNotifyEvents() []string {
	return []string{"storage", "maintenance", "ingest_lag", "sender_silent", "dead_letter", "purge", "token_reject"}
}

// SaveNotify 保存通知配置；secret 为空时保留原值。
func (s *Store) SaveNotify(ctx context.Context, n NotifySettings) error {
	cur, err := s.LoadNotifyStrict(ctx)
	if err != nil {
		return fmt.Errorf("读取现有通知配置: %w", err)
	}
	secret := n.Secret
	if secret == "" {
		secret = cur.Secret
	}
	if n.Events == nil {
		n.Events = defaultNotifyEvents()
	}
	raw, _ := json.Marshal(notifySettingsJSON{
		WebhookURL: strings.TrimSpace(n.WebhookURL),
		Secret:     secret,
		Enabled:    n.Enabled,
		Events:     n.Events,
	})
	_, err = s.pool.Exec(ctx, `INSERT INTO app_settings (key, value) VALUES ('notify', $1::jsonb)
		ON CONFLICT (key) DO UPDATE SET value=$1::jsonb`, string(raw))
	return err
}

// NotifySecretConfigured 供 API 返回脱敏状态。
func (s *Store) NotifySecretConfigured(ctx context.Context) bool {
	return s.LoadNotify(ctx).Secret != ""
}

// ---------------------------------------------------------------- webhook

// deliverEvent 异步投递事件：签名 + 5s 超时 + 3 次退避，记录投递结果。
func (s *Store) deliverEvent(eventID int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	e, err := s.getSystemEvent(ctx, eventID)
	if err != nil {
		return
	}
	cfg := s.LoadNotify(ctx)
	if !cfg.Enabled || strings.TrimSpace(cfg.WebhookURL) == "" || !notifyWanted(cfg.Events, e.Kind) {
		return
	}
	body, _ := json.Marshal(map[string]any{
		"id":     e.ID,
		"ts":     e.TS,
		"level":  e.Level,
		"kind":   e.Kind,
		"key":    e.Key,
		"title":  e.Title,
		"detail": json.RawMessage(e.Detail),
	})
	attempts := 0
	var lastErr string
	var lastStatus int
	for attempts < 3 {
		attempts++
		code, err := postWebhook(ctx, cfg, body, e)
		lastStatus = code
		if err == nil && code >= 200 && code < 300 {
			_, _ = s.pool.Exec(ctx, `INSERT INTO notify_deliveries(event_id,url,status,http_status,attempts,error)
				VALUES ($1,$2,'ok',$3,$4,'')`, e.ID, cfg.WebhookURL, code, attempts)
			_, _ = s.pool.Exec(ctx, `UPDATE system_events SET notified_at=now() WHERE id=$1`, e.ID)
			return
		}
		if err != nil {
			lastErr = err.Error()
		} else {
			lastErr = fmt.Sprintf("HTTP %d", code)
		}
		time.Sleep(time.Duration(attempts) * time.Second)
	}
	_, _ = s.pool.Exec(ctx, `INSERT INTO notify_deliveries(event_id,url,status,http_status,attempts,error)
		VALUES ($1,$2,'failed',$3,$4,$5)`, e.ID, cfg.WebhookURL, lastStatus, attempts, lastErr)
	log.Printf("webhook 投递事件 %d 失败: %s", e.ID, lastErr)
}

func notifyWanted(events []string, kind string) bool {
	if len(events) == 0 {
		return true
	}
	for _, e := range events {
		if e == kind {
			return true
		}
	}
	return false
}

func postWebhook(ctx context.Context, cfg NotifySettings, body []byte, e SystemEvent) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.WebhookURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Applog-Event", e.Kind)
	if cfg.Secret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.Secret))
		_, _ = mac.Write(body)
		req.Header.Set("X-Applog-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	return resp.StatusCode, nil
}

func (s *Store) getSystemEvent(ctx context.Context, id int64) (SystemEvent, error) {
	var e SystemEvent
	err := s.pool.QueryRow(ctx, `SELECT id, ts, level, kind, key, title, detail, notified_at, acked_at
		FROM system_events WHERE id=$1`, id).Scan(&e.ID, &e.TS, &e.Level, &e.Kind, &e.Key, &e.Title,
		&e.Detail, &e.NotifiedAt, &e.AckedAt)
	return e, err
}

// Deliveries 返回最近 webhook 投递记录。
type NotifyDelivery struct {
	ID         int64     `json:"id"`
	EventID    int64     `json:"event_id"`
	EventTitle string    `json:"event_title,omitempty"`
	URL        string    `json:"url"`
	Status     string    `json:"status"`
	HTTPStatus int       `json:"http_status"`
	Attempts   int       `json:"attempts"`
	Error      string    `json:"error,omitempty"`
	TS         time.Time `json:"ts"`
}

func (s *Store) ListNotifyDeliveries(ctx context.Context, limit int) ([]NotifyDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `SELECT d.id, d.event_id, COALESCE(e.title,''), d.url, d.status,
			d.http_status, d.attempts, d.error, d.ts
		FROM notify_deliveries d LEFT JOIN system_events e ON e.id=d.event_id
		ORDER BY d.ts DESC, d.id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotifyDelivery{}
	for rows.Next() {
		var d NotifyDelivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.EventTitle, &d.URL, &d.Status, &d.HTTPStatus, &d.Attempts, &d.Error, &d.TS); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// EvaluateSystemEvents 在每次维护后评估水位/滞后/死信/停报并写入事件。
// 评估失败不影响维护结果，只记日志。
func (s *Store) EvaluateSystemEvents(ctx context.Context, now time.Time, ret RetentionSettings) {
	if managed, err := s.ManagedBytes(ctx); err == nil && ret.MaxManagedBytes > 0 {
		pct := float64(managed) * 100 / float64(ret.MaxManagedBytes)
		if pct >= 100 {
			_, _ = s.EmitSystemEvent(ctx, "critical", "storage", "cap",
				"托管数据超过容量上限", map[string]any{"managed_bytes": managed, "max_bytes": ret.MaxManagedBytes, "percent": pct})
		} else if pct >= float64(ret.StorageWarnPct) {
			_, _ = s.EmitSystemEvent(ctx, "warning", "storage", "warn",
				"托管数据达到水位", map[string]any{"managed_bytes": managed, "max_bytes": ret.MaxManagedBytes, "percent": pct})
		}
	}
	var lastIngest *time.Time
	_ = s.pool.QueryRow(ctx, `SELECT max(received_at) FROM ingest_batches`).Scan(&lastIngest)
	if lastIngest != nil && now.Sub(*lastIngest) > 10*time.Minute {
		_, _ = s.EmitSystemEvent(ctx, "warning", "ingest_lag", "global",
			"入库滞后超过 10 分钟", map[string]any{"last_received_at": lastIngest})
	}
	var errCount int64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM ingest_errors WHERE received_at > $1`,
		now.Add(-time.Hour)).Scan(&errCount)
	if errCount >= 100 {
		_, _ = s.EmitSystemEvent(ctx, "warning", "dead_letter", "global",
			"一小时内死信超过 100 条", map[string]any{"errors": errCount})
	}
	rows, err := s.pool.Query(ctx, `SELECT sender, max(last_ts) FROM device_assets
		GROUP BY sender HAVING max(last_ts) < $1 AND max(last_ts) > $2`, now.Add(-30*time.Minute), now.Add(-7*24*time.Hour))
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var sender string
			var last time.Time
			if err := rows.Scan(&sender, &last); err != nil {
				continue
			}
			_, _ = s.EmitSystemEvent(ctx, "warning", "sender_silent", sender,
				"发送端超过 30 分钟未上报", map[string]any{"sender": sender, "last_ts": last})
		}
	}
}
