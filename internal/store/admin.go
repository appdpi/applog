package store

import (
	"context"
	"time"
)

// AdminCounts 是后台概览需要的少量计数；不返回业务明细。
type AdminCounts struct {
	Users         int64
	Admins        int64
	DisabledUsers int64
	Reports       int64
	ReportsFailed int64
	ExportJobs    int64
	ExportPending int64
	ExportFailed  int64
	IngestErrors  int64
}

// AdminCounts 查询后台管理概览计数。
func (s *Store) AdminCounts(ctx context.Context) (AdminCounts, error) {
	var c AdminCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(*) FROM users WHERE role='admin' AND NOT disabled),
			(SELECT count(*) FROM users WHERE disabled),
			(SELECT count(*) FROM report_schedules),
			(SELECT count(*) FROM report_schedules WHERE last_status IN ('error','webhook_error')),
			(SELECT count(*) FROM export_jobs),
			(SELECT count(*) FROM export_jobs WHERE status IN ('pending','running')),
			(SELECT count(*) FROM export_jobs WHERE status='failed'),
			(SELECT count(*) FROM ingest_errors)`).
		Scan(&c.Users, &c.Admins, &c.DisabledUsers, &c.Reports, &c.ReportsFailed,
			&c.ExportJobs, &c.ExportPending, &c.ExportFailed, &c.IngestErrors)
	return c, err
}

// AdminLastError 是后台概览里的最近死信摘要。
type AdminLastError struct {
	ReceivedAt time.Time `json:"received_at"`
	Sender     string    `json:"sender,omitempty"`
	Type       string    `json:"type,omitempty"`
	Reason     string    `json:"reason"`
}

// AdminLastErrors 返回最近 n 条 ingest 死信，供后台概览显示。
func (s *Store) AdminLastErrors(ctx context.Context, n int) ([]AdminLastError, error) {
	if n <= 0 || n > 20 {
		n = 5
	}
	rows, err := s.pool.Query(ctx, `SELECT received_at, COALESCE(sender,''), COALESCE(type,''), reason
		FROM ingest_errors ORDER BY id DESC LIMIT $1`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminLastError{}
	for rows.Next() {
		var e AdminLastError
		if err := rows.Scan(&e.ReceivedAt, &e.Sender, &e.Type, &e.Reason); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
