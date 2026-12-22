package store

import (
	"context"
	"errors"
	"time"
)

var ErrReportNotFound = errors.New("报表任务不存在")

type ReportSchedule struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Params        string     `json:"params"`
	IntervalHours int        `json:"interval_hours"`
	Webhook       string     `json:"webhook,omitempty"`
	Enabled       bool       `json:"enabled"`
	LastRunAt     *time.Time `json:"last_run_at,omitempty"`
	LastStatus    string     `json:"last_status,omitempty"`
	LastReport    string     `json:"last_report,omitempty"`
	CreatedBy     string     `json:"created_by"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (s *Store) CreateReport(ctx context.Context, user, name, kind, params string, interval int, webhook string) (ReportSchedule, error) {
	var r ReportSchedule
	err := s.pool.QueryRow(ctx, `INSERT INTO report_schedules
		(name,kind,params,interval_hours,webhook,created_by)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id,name,kind,params,interval_hours,webhook,enabled,created_by,created_at`,
		name, kind, params, interval, webhook, user).
		Scan(&r.ID, &r.Name, &r.Kind, &r.Params, &r.IntervalHours, &r.Webhook, &r.Enabled, &r.CreatedBy, &r.CreatedAt)
	return r, err
}

func (s *Store) ListReports(ctx context.Context, user string, all bool) ([]ReportSchedule, error) {
	sql := `SELECT id,name,kind,params,interval_hours,webhook,enabled,
		last_run_at,COALESCE(last_status,''),COALESCE(last_report,''),created_by,created_at
		FROM report_schedules`
	args := []any{}
	if !all {
		sql += ` WHERE created_by=$1`
		args = append(args, user)
	}
	sql += ` ORDER BY id DESC`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReportSchedule{}
	for rows.Next() {
		var r ReportSchedule
		if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.Params, &r.IntervalHours, &r.Webhook,
			&r.Enabled, &r.LastRunAt, &r.LastStatus, &r.LastReport, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DeleteReport(ctx context.Context, id int64, user string, all bool) error {
	sql := `DELETE FROM report_schedules WHERE id=$1`
	args := []any{id}
	if !all {
		sql += ` AND created_by=$2`
		args = append(args, user)
	}
	ct, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrReportNotFound
	}
	return nil
}

func (s *Store) DueReports(ctx context.Context, now time.Time) ([]ReportSchedule, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,name,kind,params,interval_hours,webhook,enabled,
		last_run_at,COALESCE(last_status,''),COALESCE(last_report,''),created_by,created_at
		FROM report_schedules
		WHERE enabled AND (last_run_at IS NULL OR last_run_at + make_interval(hours=>interval_hours) <= $1)
		ORDER BY id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReportSchedule{}
	for rows.Next() {
		var r ReportSchedule
		if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.Params, &r.IntervalHours, &r.Webhook,
			&r.Enabled, &r.LastRunAt, &r.LastStatus, &r.LastReport, &r.CreatedBy, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) FinishReport(ctx context.Context, id int64, status, report string) error {
	_, err := s.pool.Exec(ctx, `UPDATE report_schedules SET last_run_at=now(), last_status=$2, last_report=$3 WHERE id=$1`,
		id, status, report)
	return err
}
