package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/suling/applog/internal/store"
)

type claimsCtxKey struct{}

func withClaims(ctx context.Context, c claims) context.Context {
	return context.WithValue(ctx, claimsCtxKey{}, c)
}

func claimsFrom(r *http.Request) claims {
	c, _ := r.Context().Value(claimsCtxKey{}).(claims)
	return c
}

// requireRole 在 requireAuth 之后使用，按 token 中的角色拒绝。
func (s *Server) requireRole(role string, h http.HandlerFunc) http.HandlerFunc {
	return s.requireAnyRole([]string{role}, h)
}

// requireAnyRole 允许列表内任一角色；data_admin 用于数据管理类接口。
func (s *Server) requireAnyRole(roles []string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := claimsFrom(r).Role
		for _, v := range roles {
			if role == v {
				h(w, r)
				return
			}
		}
		writeErr(w, http.StatusForbidden, "当前角色无权执行该操作")
	}
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.st.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询用户失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	u, err := s.st.CreateUser(r.Context(), req.Username, req.Password, req.Role)
	if err != nil {
		writeErr(w, userErrStatus(err), err.Error())
		return
	}
	s.audit(r, "user_create", u.Username, "ok", "role="+u.Role)
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PathValue("username"))
	var req struct {
		Role     string `json:"role"`
		Disabled *bool  `json:"disabled"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if username == claimsFrom(r).Sub && req.Disabled != nil && *req.Disabled {
		writeErr(w, http.StatusBadRequest, "不能禁用当前登录账号")
		return
	}
	u, err := s.st.UpdateUser(r.Context(), username, req.Role, req.Disabled, req.Password)
	if err != nil {
		writeErr(w, userErrStatus(err), err.Error())
		return
	}
	detail := "role=" + u.Role
	if req.Disabled != nil {
		detail += fmt.Sprintf(",disabled=%t", *req.Disabled)
	}
	if req.Password != "" {
		detail += ",password=reset"
	}
	s.audit(r, "user_update", u.Username, "ok", detail)
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PathValue("username"))
	if username == "" {
		writeErr(w, http.StatusBadRequest, "用户名不能为空")
		return
	}
	if username == claimsFrom(r).Sub {
		writeErr(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	if err := s.st.DeleteUser(r.Context(), username); err != nil {
		s.audit(r, "user_delete", username, "error", err.Error())
		writeErr(w, userErrStatus(err), err.Error())
		return
	}
	s.audit(r, "user_delete", username, "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	username := claimsFrom(r).Sub
	if err := s.st.ChangePassword(r.Context(), username, req.OldPassword, req.NewPassword); err != nil {
		writeErr(w, userErrStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func userErrStatus(err error) int {
	switch {
	case errors.Is(err, store.ErrUserNotFound):
		return http.StatusNotFound
	case errors.Is(err, store.ErrUserExists):
		return http.StatusConflict
	case errors.Is(err, store.ErrInvalidRole), errors.Is(err, store.ErrInvalidPassword):
		return http.StatusBadRequest
	case errors.Is(err, store.ErrUserDisabled):
		return http.StatusForbidden
	case errors.Is(err, store.ErrLastAdmin):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}
