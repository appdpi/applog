package store

import (
	"context"
	"errors"
	"time"
)

var ErrSavedViewNotFound = errors.New("保存视图不存在")

type SavedView struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Params    string    `json:"params"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) CreateSavedView(ctx context.Context, user, name, path, params string) (SavedView, error) {
	var v SavedView
	err := s.pool.QueryRow(ctx, `INSERT INTO saved_views (username,name,path,params)
		VALUES ($1,$2,$3,$4) RETURNING id,username,name,path,params,created_at`,
		user, name, path, params).Scan(&v.ID, &v.Username, &v.Name, &v.Path, &v.Params, &v.CreatedAt)
	return v, err
}

func (s *Store) ListSavedViews(ctx context.Context, user string) ([]SavedView, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,username,name,path,params,created_at
		FROM saved_views WHERE username=$1 ORDER BY id DESC`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SavedView{}
	for rows.Next() {
		var v SavedView
		if err := rows.Scan(&v.ID, &v.Username, &v.Name, &v.Path, &v.Params, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSavedView(ctx context.Context, id int64, user string) error {
	ct, err := s.pool.Exec(ctx, `DELETE FROM saved_views WHERE id=$1 AND username=$2`, id, user)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrSavedViewNotFound
	}
	return nil
}
