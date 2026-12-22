package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueryPageFallbacks(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?page=3&page_size=50&limit=200", nil)
	page, size := queryPage(req)
	if page != 3 || size != 50 {
		t.Fatalf("page_size 应优先于 limit: page=%d size=%d", page, size)
	}
	req = httptest.NewRequest(http.MethodGet, "/?limit=200", nil)
	_, size = queryPage(req)
	if size != 200 {
		t.Fatalf("未传 page_size 时应兼容旧 limit: size=%d", size)
	}
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	page, size = queryPage(req)
	if page != 1 || size != 0 {
		t.Fatalf("空分页参数应交给 Store 归一化: page=%d size=%d", page, size)
	}
}

func TestAdminHistoryRejectsBadRange(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name    string
		path    string
		handler http.HandlerFunc
	}{
		{"audit_bad_time", "/api/v1/admin/audit?from=bad", s.handleAdminAudit},
		{"audit_reversed_range", "/api/v1/admin/audit?from=2026-12-17T10:00:00Z&to=2026-12-16T10:00:00Z", s.handleAdminAudit},
		{"dead_letter_bad_time", "/api/v1/admin/dead-letters?to=bad", s.handleAdminDeadLetters},
		{"dead_letter_reversed_range", "/api/v1/admin/dead-letters?from=2026-12-17T10:00:00Z&to=2026-12-17T10:00:00Z", s.handleAdminDeadLetters},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handler(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
