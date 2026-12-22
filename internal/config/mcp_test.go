package config

import (
	"os"
	"path/filepath"
	"testing"
)

func clearMCPEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"APPLOG_MCP_LISTEN", "APPLOG_MCP_DSN", "APPLOG_DSN", "APPLOG_MCP_TOKEN",
		"APPLOG_MCP_TOKEN_FILE", "APPLOG_MCP_MAX_CONNS",
		"APPLOG_MCP_QUERY_TIMEOUT", "APPLOG_MCP_MAX_SPAN_DAYS", "APPLOG_MCP_MAX_RESPONSE_BYTES",
		"APPLOG_MCP_RATE_LIMIT_PER_MIN", "APPLOG_MCP_ALLOWED_ORIGINS", "APPLOG_MCP_MAX_CONCURRENCY",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadMCPDefaultsAndOverrides(t *testing.T) {
	clearMCPEnv(t)
	t.Setenv("APPLOG_MCP_TOKEN", "unit-test-token")
	t.Setenv("APPLOG_MCP_ALLOWED_ORIGINS", "https://one.example, https://two.example,")
	c, err := LoadMCP()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8081" || c.MaxConns != 2 || c.QueryTimeoutSeconds != 10 ||
		c.MaxSpanDays != 7 || c.MaxResponseBytes != 65536 || c.RateLimitPerMin != 60 ||
		c.MaxRequestBytes != 1<<20 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if len(c.AllowedOrigins) != 2 || c.AllowedOrigins[0] != "https://one.example" || c.AllowedOrigins[1] != "https://two.example" {
		t.Fatalf("origins=%v", c.AllowedOrigins)
	}
	t.Setenv("APPLOG_MCP_MAX_CONNS", "4")
	t.Setenv("APPLOG_MCP_QUERY_TIMEOUT", "3s")
	t.Setenv("APPLOG_MCP_MAX_SPAN_DAYS", "14")
	t.Setenv("APPLOG_MCP_MAX_RESPONSE_BYTES", "8192")
	t.Setenv("APPLOG_MCP_RATE_LIMIT_PER_MIN", "0")
	c, err = LoadMCP()
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxConns != 4 || c.QueryTimeoutSeconds != 3 || c.MaxSpanDays != 14 ||
		c.MaxResponseBytes != 8192 || c.RateLimitPerMin != 0 {
		t.Fatalf("overrides not applied: %+v", c)
	}
}

func TestLoadMCPTokenRequiredAndFromFile(t *testing.T) {
	clearMCPEnv(t)
	if _, err := LoadMCP(); err == nil {
		t.Fatal("缺少 token 应报错")
	}
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(" file-token-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPLOG_MCP_TOKEN_FILE", path)
	c, err := LoadMCP()
	if err != nil {
		t.Fatal(err)
	}
	if c.Token != "file-token-123" {
		t.Fatalf("token=%q", c.Token)
	}
	// 环境变量优先于文件。
	t.Setenv("APPLOG_MCP_TOKEN", "env-token-123")
	c, err = LoadMCP()
	if err != nil {
		t.Fatal(err)
	}
	if c.Token != "env-token-123" {
		t.Fatalf("token=%q", c.Token)
	}
}

func TestLoadMCPInvalidValues(t *testing.T) {
	cases := map[string]string{
		"APPLOG_MCP_MAX_CONNS":          "0",
		"APPLOG_MCP_QUERY_TIMEOUT":      "soon",
		"APPLOG_MCP_MAX_SPAN_DAYS":      "0",
		"APPLOG_MCP_MAX_RESPONSE_BYTES": "100",
		"APPLOG_MCP_RATE_LIMIT_PER_MIN": "-1",
	}
	for key, val := range cases {
		t.Run(key, func(t *testing.T) {
			clearMCPEnv(t)
			t.Setenv("APPLOG_MCP_TOKEN", "unit-test-token")
			t.Setenv(key, val)
			if _, err := LoadMCP(); err == nil {
				t.Fatalf("%s=%q 应报错", key, val)
			}
		})
	}
}

func TestLoadMCPRuntimeDefaultsAndNormalize(t *testing.T) {
	clearMCPEnv(t)
	t.Setenv("APPLOG_MCP_TOKEN", "unit-test-token")
	defaults, err := LoadMCPRuntimeDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if !defaults.Enabled || defaults.RateLimitPerMin != 60 || defaults.MaxSpanDays != 7 ||
		defaults.QueryTimeoutSeconds != 10 || defaults.MaxResponseBytes != 65536 ||
		defaults.MaxConcurrentQueries != 2 || !defaults.AllowEnvToken || len(defaults.EnabledTools) != len(AllMCPToolNames()) {
		t.Fatalf("unexpected runtime defaults: %+v", defaults)
	}
	t.Setenv("APPLOG_MCP_MAX_CONCURRENCY", "5")
	t.Setenv("APPLOG_MCP_RATE_LIMIT_PER_MIN", "0")
	t.Setenv("APPLOG_MCP_MAX_SPAN_DAYS", "14")
	t.Setenv("APPLOG_MCP_QUERY_TIMEOUT", "12s")
	t.Setenv("APPLOG_MCP_MAX_RESPONSE_BYTES", "8192")
	t.Setenv("APPLOG_MCP_ALLOWED_ORIGINS", " https://one.example , https://two.example, https://one.example ")
	got, err := LoadMCPRuntimeDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxConcurrentQueries != 5 || got.RateLimitPerMin != 0 || got.MaxSpanDays != 14 ||
		got.QueryTimeoutSeconds != 12 || got.MaxResponseBytes != 8192 ||
		len(got.AllowedOrigins) != 2 || got.AllowedOrigins[0] != "https://one.example" {
		t.Fatalf("runtime override mismatch: %+v", got)
	}
	t.Setenv("APPLOG_MCP_QUERY_TIMEOUT", "1500ms")
	if _, err := LoadMCPRuntimeDefaults(); err == nil {
		t.Fatal("非整秒查询超时应报错")
	}
	t.Setenv("APPLOG_MCP_ALLOWED_ORIGINS", "https://bad.example/path")
	if _, err := LoadMCPRuntimeDefaults(); err == nil {
		t.Fatal("带路径 Origin 应报错")
	}
}

func TestMCPRuntimeSettingsValidation(t *testing.T) {
	base, err := NormalizeMCPRuntimeSettings(DefaultMCPRuntimeSettings())
	if err != nil {
		t.Fatal(err)
	}
	if len(base.EnabledTools) != len(AllMCPToolNames()) {
		t.Fatalf("tools=%v", base.EnabledTools)
	}
	cases := []struct {
		name   string
		mutate func(*MCPRuntimeSettings)
	}{
		{"rate", func(s *MCPRuntimeSettings) { s.RateLimitPerMin = -1 }},
		{"rate_high", func(s *MCPRuntimeSettings) { s.RateLimitPerMin = 100001 }},
		{"span", func(s *MCPRuntimeSettings) { s.MaxSpanDays = 0 }},
		{"span_high", func(s *MCPRuntimeSettings) { s.MaxSpanDays = 61 }},
		{"timeout", func(s *MCPRuntimeSettings) { s.QueryTimeoutSeconds = 0 }},
		{"timeout_high", func(s *MCPRuntimeSettings) { s.QueryTimeoutSeconds = 121 }},
		{"bytes", func(s *MCPRuntimeSettings) { s.MaxResponseBytes = 4095 }},
		{"bytes_high", func(s *MCPRuntimeSettings) { s.MaxResponseBytes = 4<<20 + 1 }},
		{"concurrency", func(s *MCPRuntimeSettings) { s.MaxConcurrentQueries = 0 }},
		{"concurrency_high", func(s *MCPRuntimeSettings) { s.MaxConcurrentQueries = 9 }},
		{"origin_wildcard", func(s *MCPRuntimeSettings) { s.AllowedOrigins = []string{"https://*.example"} }},
		{"origin_http", func(s *MCPRuntimeSettings) { s.AllowedOrigins = []string{"http://example.com:8080"} }},
		{"origin_invalid", func(s *MCPRuntimeSettings) { s.AllowedOrigins = []string{"example.com"} }},
		{"unknown_tool", func(s *MCPRuntimeSettings) { s.EnabledTools = []string{"nope"} }},
		{"empty_tools_enabled", func(s *MCPRuntimeSettings) { s.EnabledTools = []string{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := base
			s.AllowedOrigins = append([]string(nil), base.AllowedOrigins...)
			s.EnabledTools = append([]string(nil), base.EnabledTools...)
			tc.mutate(&s)
			if tc.name == "origin_http" {
				if _, err := NormalizeMCPRuntimeSettings(s); err != nil {
					t.Fatalf("http origin should pass: %v", err)
				}
				return
			}
			if _, err := NormalizeMCPRuntimeSettings(s); err == nil {
				t.Fatalf("%s 应校验失败", tc.name)
			}
		})
	}
	// 禁用状态下允许空工具列表；nil 视为全部工具。
	disabled := base
	disabled.Enabled = false
	disabled.EnabledTools = []string{}
	if n, err := NormalizeMCPRuntimeSettings(disabled); err != nil || len(n.EnabledTools) != 0 {
		t.Fatalf("disabled empty tools: %+v err=%v", n, err)
	}
	nilTools := base
	nilTools.EnabledTools = nil
	if n, err := NormalizeMCPRuntimeSettings(nilTools); err != nil || len(n.EnabledTools) != len(AllMCPToolNames()) {
		t.Fatalf("nil tools should default to all: %+v err=%v", n, err)
	}
	// 重复/乱序工具归一化为规范顺序并去重。
	base.EnabledTools = []string{MCPToolListAssets, MCPToolTop, MCPToolListAssets}
	if n, err := NormalizeMCPRuntimeSettings(base); err != nil || len(n.EnabledTools) != 2 || n.EnabledTools[0] != MCPToolTop || n.EnabledTools[1] != MCPToolListAssets {
		t.Fatalf("canonical tools: %+v err=%v", n.EnabledTools, err)
	}
}

func TestMCPTokenConfiguredFromEnv(t *testing.T) {
	clearMCPEnv(t)
	if MCPTokenConfiguredFromEnv() {
		t.Fatal("未配置 token 应为 false")
	}
	t.Setenv("APPLOG_MCP_TOKEN", "  ")
	if MCPTokenConfiguredFromEnv() {
		t.Fatal("空白 token 应为 false")
	}
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPLOG_MCP_TOKEN_FILE", path)
	if !MCPTokenConfiguredFromEnv() {
		t.Fatal("token 文件应报告已配置")
	}
	t.Setenv("APPLOG_MCP_TOKEN", "env-token")
	if !MCPTokenConfiguredFromEnv() {
		t.Fatal("环境变量 token 应报告已配置")
	}
}
