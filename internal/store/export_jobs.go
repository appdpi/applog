package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrExportJobNotFound = errors.New("导出任务不存在")

type ExportJob struct {
	ID         int64      `json:"id"`
	CreatedAt  time.Time  `json:"created_at"`
	CreatedBy  string     `json:"created_by"`
	Kind       string     `json:"kind"`
	Params     string     `json:"params"`
	Status     string     `json:"status"`
	Filename   string     `json:"filename,omitempty"`
	Error      string     `json:"error,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

func (s *Store) CreateExportJob(ctx context.Context, user, kind, params string) (ExportJob, error) {
	var j ExportJob
	err := s.pool.QueryRow(ctx, `INSERT INTO export_jobs (created_by, kind, params)
		VALUES ($1,$2,$3) RETURNING id, created_at, created_by, kind, params, status`,
		user, kind, params).Scan(&j.ID, &j.CreatedAt, &j.CreatedBy, &j.Kind, &j.Params, &j.Status)
	return j, err
}

func (s *Store) StartExportJob(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE export_jobs SET status='running', started_at=now() WHERE id=$1`, id)
	return err
}

func (s *Store) FinishExportJob(ctx context.Context, id int64, filename, filePath, errMsg string) error {
	status := "done"
	if errMsg != "" {
		status = "failed"
	}
	_, err := s.pool.Exec(ctx, `UPDATE export_jobs SET status=$2, filename=NULLIF($3,''),
		file_path=NULLIF($4,''), error=NULLIF($5,''), finished_at=now() WHERE id=$1`,
		id, status, filename, filePath, errMsg)
	return err
}

func (s *Store) ListExportJobs(ctx context.Context, user string, all bool, limit int) ([]ExportJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	sql := `SELECT id, created_at, created_by, kind, params, status,
		COALESCE(filename,''), COALESCE(error,''), started_at, finished_at
		FROM export_jobs`
	args := []any{}
	if !all {
		sql += ` WHERE created_by=$1`
		args = append(args, user)
	}
	sql += fmt.Sprintf(` ORDER BY id DESC LIMIT $%d`, len(args)+1)
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportJob{}
	for rows.Next() {
		var j ExportJob
		if err := rows.Scan(&j.ID, &j.CreatedAt, &j.CreatedBy, &j.Kind, &j.Params, &j.Status,
			&j.Filename, &j.Error, &j.StartedAt, &j.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) GetExportJob(ctx context.Context, id int64) (ExportJob, error) {
	var j ExportJob
	err := s.pool.QueryRow(ctx, `SELECT id, created_at, created_by, kind, params, status,
		COALESCE(filename,''), COALESCE(error,''), started_at, finished_at
		FROM export_jobs WHERE id=$1`, id).
		Scan(&j.ID, &j.CreatedAt, &j.CreatedBy, &j.Kind, &j.Params, &j.Status,
			&j.Filename, &j.Error, &j.StartedAt, &j.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, ErrExportJobNotFound
	}
	return j, err
}
