package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// User 是可登录的本地账号；密码只保存 bcrypt hash。
type User struct {
	Username       string     `json:"username"`
	Role           string     `json:"role"`
	Disabled       bool       `json:"disabled"`
	FailedAttempts int        `json:"failed_attempts"`
	LockedUntil    *time.Time `json:"locked_until,omitempty"`
	CreatedAt      string     `json:"created_at,omitempty"`
	UpdatedAt      string     `json:"updated_at,omitempty"`
}

// ErrLocked 表示账号因连续失败被临时锁定。
var ErrLocked = errors.New("账号已锁定")

var (
	ErrUserNotFound    = errors.New("用户不存在")
	ErrUserExists      = errors.New("用户已存在")
	ErrInvalidRole     = errors.New("角色只能是 admin、data_admin 或 viewer")
	ErrUserDisabled    = errors.New("用户已禁用")
	ErrInvalidPassword = errors.New("密码错误")
	ErrLastAdmin       = errors.New("不能删除、禁用或降级最后一个管理员")
)

// HashPassword 供创建/改密使用。
func HashPassword(password string) (string, error) {
	if len(password) < 6 {
		return "", errors.New("密码至少 6 位")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// EnsureBootstrapAdmin 在用户表里没有该 admin 时创建；已存在则不改密码。
func (s *Store) EnsureBootstrapAdmin(ctx context.Context, username, password string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("admin 用户名不能为空")
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE username=$1)`, username).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	if password == "" {
		return errors.New("admin 密码不能为空")
	}
	// 引导密码兼容默认 admin/admin；新建用户仍要求至少 6 位。
	hashBytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	hash := string(hashBytes)
	_, err = s.pool.Exec(ctx, `INSERT INTO users (username, password_hash, role)
		VALUES ($1,$2,'admin') ON CONFLICT (username) DO NOTHING`, username, hash)
	return err
}

// Authenticate 校验用户名、密码、禁用状态与失败锁定；连续失败达上限后锁定。
func (s *Store) Authenticate(ctx context.Context, username, password string) (User, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT username, password_hash, role, disabled, failed_attempts, locked_until
		FROM users WHERE username=$1`, strings.TrimSpace(username)).
		Scan(&u.Username, &hash, &u.Role, &u.Disabled, &u.FailedAttempts, &u.LockedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrUserNotFound
	}
	if err != nil {
		return u, err
	}
	if u.Disabled {
		return u, ErrUserDisabled
	}
	now := time.Now()
	if u.LockedUntil != nil && now.Before(*u.LockedUntil) {
		return u, ErrLocked
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		cfg := s.LoadAuthSettings(ctx)
		attempts := u.FailedAttempts + 1
		if attempts >= cfg.MaxFailed {
			until := now.Add(time.Duration(cfg.LockMinutes) * time.Minute)
			_, _ = s.pool.Exec(ctx, `UPDATE users SET failed_attempts=0, locked_until=$2, updated_at=now()
				WHERE username=$1`, u.Username, until)
			u.LockedUntil = &until
			return u, ErrLocked
		}
		_, _ = s.pool.Exec(ctx, `UPDATE users SET failed_attempts=$2, updated_at=now() WHERE username=$1`,
			u.Username, attempts)
		u.FailedAttempts = attempts
		return u, ErrInvalidPassword
	}
	if u.FailedAttempts > 0 || u.LockedUntil != nil {
		_, _ = s.pool.Exec(ctx, `UPDATE users SET failed_attempts=0, locked_until=NULL, updated_at=now()
			WHERE username=$1`, u.Username)
		u.FailedAttempts, u.LockedUntil = 0, nil
	}
	return u, nil
}

// ListUsers 返回全部用户，按用户名排序。
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT username, role, disabled, failed_attempts, locked_until,
		created_at::text, updated_at::text FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.Username, &u.Role, &u.Disabled, &u.FailedAttempts, &u.LockedUntil,
			&u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateUser 创建本地账号；role 只能是 admin/viewer。
func (s *Store) CreateUser(ctx context.Context, username, password, role string) (User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return User{}, errors.New("用户名不能为空")
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role != "admin" && role != "data_admin" && role != "viewer" {
		return User{}, ErrInvalidRole
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var u User
	err = s.pool.QueryRow(ctx, `INSERT INTO users (username, password_hash, role)
		VALUES ($1,$2,$3) RETURNING username, role, disabled, created_at::text, updated_at::text`,
		username, hash, role).Scan(&u.Username, &u.Role, &u.Disabled, &u.CreatedAt, &u.UpdatedAt)
	if isUniqueViolation(err) {
		return User{}, ErrUserExists
	}
	return u, err
}

// UpdateUser 改角色/禁用状态；password 非空时同时改密。
func (s *Store) UpdateUser(ctx context.Context, username, role string, disabled *bool, password string) (User, error) {
	username = strings.TrimSpace(username)
	if role != "" {
		role = strings.ToLower(strings.TrimSpace(role))
		if role != "admin" && role != "data_admin" && role != "viewer" {
			return User{}, ErrInvalidRole
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// 用户管理频率低；表级锁让“最后一个管理员”检查与更新在同一临界区，
	// 避免两个管理员并发互相降级后同时通过检查。
	if _, err := tx.Exec(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return User{}, err
	}

	var activeAdmin bool
	if err := tx.QueryRow(ctx, `SELECT role='admin' AND NOT disabled FROM users WHERE username=$1`,
		username).Scan(&activeAdmin); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return User{}, err
	}
	if activeAdmin && ((role != "" && role != "admin") || (disabled != nil && *disabled)) {
		var others int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users
			WHERE role='admin' AND NOT disabled AND username<>$1`, username).Scan(&others); err != nil {
			return User{}, err
		}
		if others == 0 {
			return User{}, ErrLastAdmin
		}
	}

	if password != "" {
		hash, err := HashPassword(password)
		if err != nil {
			return User{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=now()
			WHERE username=$1`, username, hash); err != nil {
			return User{}, err
		}
	}
	if role != "" {
		if _, err := tx.Exec(ctx, `UPDATE users SET role=$2, updated_at=now()
			WHERE username=$1`, username, role); err != nil {
			return User{}, err
		}
	}
	if disabled != nil {
		if _, err := tx.Exec(ctx, `UPDATE users SET disabled=$2, updated_at=now()
			WHERE username=$1`, username, *disabled); err != nil {
			return User{}, err
		}
	}
	var u User
	err = tx.QueryRow(ctx, `SELECT username, role, disabled, created_at::text, updated_at::text
		FROM users WHERE username=$1`, username).
		Scan(&u.Username, &u.Role, &u.Disabled, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUserNotFound
	}
	if err != nil {
		return User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, err
	}
	return u, nil
}

// DeleteUser 硬删除本地账号和该账号的个人保存视图；审计日志保留。
func (s *Store) DeleteUser(ctx context.Context, username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return ErrUserNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	var activeAdmin bool
	err = tx.QueryRow(ctx, `SELECT role='admin' AND NOT disabled FROM users WHERE username=$1`,
		username).Scan(&activeAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	if activeAdmin {
		var others int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users
			WHERE role='admin' AND NOT disabled AND username<>$1`, username).Scan(&others); err != nil {
			return err
		}
		if others == 0 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM saved_views WHERE username=$1`, username); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE username=$1`, username)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return tx.Commit(ctx)
}

// UserActive 复用已签发的 JWT 时校验账号仍然存在且未被禁用。
// 删除/禁用用户后，旧 token 不应再能访问接口。
func (s *Store) UserActive(ctx context.Context, username string) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM users WHERE username=$1 AND NOT disabled
	)`, strings.TrimSpace(username)).Scan(&active)
	return active, err
}

// ChangePassword 校验旧密码后改密。
func (s *Store) ChangePassword(ctx context.Context, username, oldPassword, newPassword string) error {
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE username=$1`, username).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPassword)) != nil {
		return ErrInvalidPassword
	}
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=now()
		WHERE username=$1`, username, newHash)
	return err
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	// 避免把 pgconn 类型暴露到 api；错误串足够识别唯一键冲突。
	return strings.Contains(err.Error(), "SQLSTATE 23505") || strings.Contains(err.Error(), "duplicate key")
}
