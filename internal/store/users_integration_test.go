package store

import (
	"context"
	"errors"
	"testing"
)

func TestIntegrationUsersAndRoles(t *testing.T) {
	st := testStore(t)
	defer st.Close()
	ctx := context.Background()
	if _, err := st.pool.Exec(ctx, `DELETE FROM users`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureBootstrapAdmin(ctx, "admin", "admin123"); err != nil {
		t.Fatal(err)
	}
	// 二次初始化不应覆盖已存在密码。
	if err := st.EnsureBootstrapAdmin(ctx, "admin", "other"); err != nil {
		t.Fatal(err)
	}
	u, err := st.Authenticate(ctx, "admin", "admin123")
	if err != nil || u.Role != "admin" {
		t.Fatalf("admin 登录失败: %+v %v", u, err)
	}
	if _, err := st.Authenticate(ctx, "admin", "other"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("错误密码应失败: %v", err)
	}
	viewer, err := st.CreateUser(ctx, "viewer", "viewer123", "viewer")
	if err != nil || viewer.Role != "viewer" {
		t.Fatalf("创建 viewer 失败: %+v %v", viewer, err)
	}
	if _, err := st.CreateUser(ctx, "viewer", "viewer123", "viewer"); !errors.Is(err, ErrUserExists) {
		t.Fatalf("重复用户应冲突: %v", err)
	}
	if _, err := st.CreateUser(ctx, "bad", "bad123", "root"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("非法角色应拒绝: %v", err)
	}
	if err := st.ChangePassword(ctx, "viewer", "viewer123", "viewer456"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Authenticate(ctx, "viewer", "viewer456"); err != nil {
		t.Fatalf("改密后登录失败: %v", err)
	}
	disabled := true
	if _, err := st.UpdateUser(ctx, "viewer", "", &disabled, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Authenticate(ctx, "viewer", "viewer456"); !errors.Is(err, ErrUserDisabled) {
		t.Fatalf("禁用用户应拒绝: %v", err)
	}
	users, err := st.ListUsers(ctx)
	if err != nil || len(users) < 2 {
		t.Fatalf("用户列表异常: %v %v", users, err)
	}

	if _, err := st.UpdateUser(ctx, "admin", "viewer", nil, ""); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最后一个管理员不能降级: %v", err)
	}
	disable := true
	if _, err := st.UpdateUser(ctx, "admin", "", &disable, ""); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最后一个管理员不能禁用: %v", err)
	}
	if _, err := st.CreateUser(ctx, "admin2", "admin123", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateUser(ctx, "admin", "viewer", nil, ""); err != nil {
		t.Fatalf("有第二个管理员后可以降级: %v", err)
	}

	// 删除用户应清理个人保存视图，并让该账号不再活跃；最后一个管理员仍受保护。
	if _, err := st.pool.Exec(ctx, `INSERT INTO saved_views (username, name, path, params)
		VALUES ('viewer', 'delete-me', '/sessions', '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, "viewer"); err != nil {
		t.Fatalf("删除用户失败: %v", err)
	}
	var saved int64
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM saved_views WHERE username='viewer'`).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != 0 {
		t.Fatalf("删除用户后保存视图残留 %d 条", saved)
	}
	active, err := st.UserActive(ctx, "viewer")
	if err != nil || active {
		t.Fatalf("删除用户后仍活跃: active=%v err=%v", active, err)
	}
	if err := st.DeleteUser(ctx, "admin2"); !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("不能删除最后一个管理员: %v", err)
	}
}
