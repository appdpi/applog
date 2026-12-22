package config

import "testing"

func TestLoadMCPBackend(t *testing.T) {
	t.Setenv("APPLOG_MCP_BACKEND", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPBackend != "http://127.0.0.1:8081" {
		t.Fatalf("默认 MCPBackend = %q", cfg.MCPBackend)
	}

	t.Setenv("APPLOG_MCP_BACKEND", "http://mcp:8081")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPBackend != "http://mcp:8081" {
		t.Fatalf("覆盖后 MCPBackend = %q", cfg.MCPBackend)
	}
}
