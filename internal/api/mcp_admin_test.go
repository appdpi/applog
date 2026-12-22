package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPTokenHelpers(t *testing.T) {
	if id, ok := parseMCPTokenID(" 42 "); !ok || id != 42 {
		t.Fatalf("id=%d ok=%v", id, ok)
	}
	for _, bad := range []string{"", "0", "-1", "abc", "1.5"} {
		if _, ok := parseMCPTokenID(bad); ok {
			t.Fatalf("%q 应非法", bad)
		}
	}
	if !validMCPTokenName("agent-1") || !validMCPTokenName("测试 token") {
		t.Fatal("合法名称不应被拒绝")
	}
	for _, bad := range []string{"", "   ", "a\nb", strings.Repeat("x", 65)} {
		if validMCPTokenName(strings.TrimSpace(bad)) {
			t.Fatalf("%q 应非法", bad)
		}
	}
}

func TestMCPAdminValidationErrors(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
		body    string
		pathVal string
	}{
		{"save_bad_json", s.handleSaveMCPAdmin, http.MethodPut, "/api/v1/admin/mcp", `{`, ""},
		{"save_unknown_field", s.handleSaveMCPAdmin, http.MethodPut, "/api/v1/admin/mcp", `{"unknown":1}`, ""},
		{"create_bad_name", s.handleCreateMCPToken, http.MethodPost, "/api/v1/admin/mcp/tokens", `{"name":"   ","expires_in_days":0}`, ""},
		{"create_bad_expiry", s.handleCreateMCPToken, http.MethodPost, "/api/v1/admin/mcp/tokens", `{"name":"ok","expires_in_days":3651}`, ""},
		{"update_missing_enabled", s.handleUpdateMCPToken, http.MethodPatch, "/api/v1/admin/mcp/tokens/1", `{}`, "1"},
		{"update_bad_id", s.handleUpdateMCPToken, http.MethodPatch, "/api/v1/admin/mcp/tokens/abc", `{"enabled":true}`, "abc"},
		{"revoke_bad_id", s.handleRevokeMCPToken, http.MethodDelete, "/api/v1/admin/mcp/tokens/abc", ``, "abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.pathVal != "" {
				req.SetPathValue("id", tc.pathVal)
			}
			rec := httptest.NewRecorder()
			tc.handler(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
