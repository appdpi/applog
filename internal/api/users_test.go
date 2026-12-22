package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/suling/applog/internal/config"
)

func TestRoleMiddleware(t *testing.T) {
	s := &Server{cfg: config.Config{JWTSecret: "secret"}}
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	adminOnly := s.requireAuth(s.requireRole("admin", ok))

	viewer, _, _ := signToken("secret", "viewer", "viewer", time.Hour)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req.Header.Set("Authorization", "Bearer "+viewer)
	w := httptest.NewRecorder()
	adminOnly(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer 应 403，得到 %d", w.Code)
	}

	admin, _, _ := signToken("secret", "admin", "admin", time.Hour)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	w = httptest.NewRecorder()
	adminOnly(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("admin 应通过，得到 %d", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	w = httptest.NewRecorder()
	adminOnly(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("无 token 应 401，得到 %d", w.Code)
	}
}
