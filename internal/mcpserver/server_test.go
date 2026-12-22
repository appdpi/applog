package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

const testToken = "unit-test-mcp-token"

func testConfig() config.MCPConfig {
	return config.MCPConfig{
		Listen:          ":8081",
		DSN:             "postgres://applog@127.0.0.1:5432/applog?sslmode=disable",
		Token:           testToken,
		MaxConns:        2,
		MaxRequestBytes: 1 << 20,
		MCPRuntimeSettings: config.MCPRuntimeSettings{
			Enabled:              true,
			AllowedOrigins:       []string{"https://allowed.example"},
			RateLimitPerMin:      60,
			MaxSpanDays:          7,
			QueryTimeoutSeconds:  2,
			MaxResponseBytes:     65536,
			MaxConcurrentQueries: 2,
			EnabledTools:         config.AllMCPToolNames(),
			AllowEnvToken:        true,
		},
	}
}

func newTestServer(t *testing.T, mutate func(*config.MCPConfig)) (*Server, *bytes.Buffer) {
	t.Helper()
	cfg := testConfig()
	if mutate != nil {
		mutate(&cfg)
	}
	buf := &bytes.Buffer{}
	srv, err := New(cfg, &store.Store{}, log.New(buf, "", 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// 默认无数据库测试桩：后台无覆盖时使用配置默认值，数据库 token 不存在。
	srv.loadSettings = func(context.Context) (config.MCPRuntimeSettings, error) {
		return srv.defaults, nil
	}
	srv.lookupToken = func(context.Context, string) (store.MCPToken, bool, error) {
		return store.MCPToken{}, false, nil
	}
	return srv, buf
}

func doRequest(handler http.Handler, method, path, token, origin, body string, headers map[string]string) *httptest.ResponseRecorder {
	var rbody io.Reader
	if body != "" {
		rbody = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rbody)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"unit","version":"1.0"}}}`

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeRPC(t *testing.T, rec *httptest.ResponseRecorder) rpcResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 JSON-RPC 失败: %v body=%s", err, rec.Body.String())
	}
	return out
}

func TestHealthzAndNotFound(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	rec := doRequest(srv.Handler(), http.MethodGet, "/healthz", "", "", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("healthz status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(srv.Handler(), http.MethodPost, "/healthz", "", "", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("healthz POST status=%d", rec.Code)
	}
	if rec := doRequest(srv.Handler(), http.MethodGet, "/nope", "", "", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("not found status=%d", rec.Code)
	}
}

func TestMCPAuth(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	h := srv.Handler()
	if rec := doRequest(h, http.MethodPost, "/mcp", "", "", initBody, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token status=%d", rec.Code)
	} else if rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("401 应带 WWW-Authenticate")
	}
	if rec := doRequest(h, http.MethodPost, "/mcp", "wrong-token", "", initBody, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status=%d", rec.Code)
	}
	rec := doRequest(h, http.MethodPost, "/mcp", "", "", initBody, map[string]string{"Authorization": "Basic dXNlcjpwYXNz"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("basic auth status=%d", rec.Code)
	}
	rec = doRequest(h, http.MethodPost, "/mcp", "", "", initBody, map[string]string{"Authorization": "bearer " + testToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("valid lowercase bearer status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMCPOrigin(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	h := srv.Handler()
	// 预检不需要 token。
	rec := doRequest(h, http.MethodOptions, "/mcp", "", "https://allowed.example", "", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status=%d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "https://allowed.example" {
		t.Fatalf("ACAO=%q", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec.Header().Get("Access-Control-Allow-Headers") == "" {
		t.Fatal("预检缺少 Allow-Headers")
	}
	rec = doRequest(h, http.MethodPost, "/mcp", testToken, "https://evil.example", initBody, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bad origin status=%d", rec.Code)
	}
	rec = doRequest(h, http.MethodPost, "/mcp", testToken, "https://allowed.example", initBody, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "https://allowed.example" {
		t.Fatalf("allowed origin status=%d ACAO=%q body=%s", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"), rec.Body.String())
	}
	// 未配置白名单时任何 Origin 都拒绝。
	srvNoOrigin, _ := newTestServer(t, func(c *config.MCPConfig) { c.AllowedOrigins = nil })
	rec = doRequest(srvNoOrigin.Handler(), http.MethodPost, "/mcp", testToken, "https://allowed.example", initBody, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("empty allowlist status=%d", rec.Code)
	}
}

func TestMCPRateLimitAndBodyLimit(t *testing.T) {
	srv, _ := newTestServer(t, func(c *config.MCPConfig) {
		c.RateLimitPerMin = 2
		c.MaxRequestBytes = 1024
	})
	h := srv.Handler()
	for i := 0; i < 2; i++ {
		rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("第 %d 次请求不应被限流", i+1)
		}
	}
	rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("第三次 status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("429 应带 Retry-After")
	}

	srv2, _ := newTestServer(t, func(c *config.MCPConfig) { c.MaxRequestBytes = 1024 })
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("a", 2048) + `"}}`
	rec = doRequest(srv2.Handler(), http.MethodPost, "/mcp", testToken, "", big, nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("大请求体 status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMCPInitializeAndToolsList(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	rec := doRequest(srv.Handler(), http.MethodPost, "/mcp", testToken, "", initBody, nil)
	resp := decodeRPC(t, rec)
	if resp.Error != nil {
		t.Fatalf("initialize error=%+v", resp.Error)
	}
	if !strings.Contains(string(resp.Result), `"serverInfo"`) {
		t.Fatalf("initialize result=%s", resp.Result)
	}

	rec = doRequest(srv.Handler(), http.MethodPost, "/mcp", testToken, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	resp = decodeRPC(t, rec)
	if resp.Error != nil {
		t.Fatalf("tools/list error=%+v body=%s", resp.Error, rec.Body.String())
	}
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnlyHint    bool  `json:"readOnlyHint"`
				DestructiveHint *bool `json:"destructiveHint"`
				IdempotentHint  bool  `json:"idempotentHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &list); err != nil {
		t.Fatalf("解析 tools/list: %v result=%s", err, resp.Result)
	}
	want := []string{
		"applog_search_objects", "applog_get_sources", "applog_get_overview",
		"applog_top", "applog_list_sessions", "applog_list_dns",
		"applog_list_traffic", "applog_get_profile", "applog_list_assets",
	}
	if len(list.Tools) != len(want) {
		t.Fatalf("工具数量=%d，实际: %+v", len(list.Tools), list.Tools)
	}
	gotTools := map[string]bool{}
	for _, tool := range list.Tools {
		gotTools[tool.Name] = true
		if !tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Fatalf("%s annotations=%+v", tool.Name, tool.Annotations)
		}
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
			t.Fatalf("%s destructiveHint 应为 false", tool.Name)
		}
	}
	for _, name := range want {
		if !gotTools[name] {
			t.Fatalf("缺少工具 %s，实际: %+v", name, list.Tools)
		}
	}
}

func TestMCPToolValidationAndAuditLog(t *testing.T) {
	srv, logs := newTestServer(t, nil)
	h := srv.Handler()
	body := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"applog_get_overview","arguments":{"max_points":1}}}`
	rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", body, nil)
	resp := decodeRPC(t, rec)
	if resp.Error != nil {
		t.Fatalf("工具校验错误不应变成 JSON-RPC error: %+v", resp.Error)
	}
	var call struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resp.Result, &call); err != nil {
		t.Fatalf("解析 tools/call: %v result=%s", err, resp.Result)
	}
	if !call.IsError || len(call.Content) == 0 || !strings.Contains(call.Content[0].Text, "max_points") {
		t.Fatalf("校验结果=%+v body=%s", call, rec.Body.String())
	}
	logText := logs.String()
	if !strings.Contains(logText, `"event":"mcp_access"`) || !strings.Contains(logText, `"tool":"applog_get_overview"`) {
		t.Fatalf("审计日志缺少工具记录: %s", logText)
	}
	if strings.Contains(logText, testToken) {
		t.Fatalf("审计日志泄露 token: %s", logText)
	}
}

func TestMCPToolBusyConcurrency(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	if !srv.gate.tryAcquire(1) {
		t.Fatal("应能占用并发槽")
	}
	defer srv.gate.release()
	settings := srv.defaults
	settings.MaxConcurrentQueries = 1
	ctx := withMCPSettings(t.Context(), settings)
	_, _, err := srv.handleSearch(ctx, nil, searchInput{Q: "abc"})
	if err == nil || !strings.Contains(err.Error(), "并发") {
		t.Fatalf("并发已满应返回工具错误，实际 err=%v", err)
	}
}

func TestConcurrencyGateDynamicLimit(t *testing.T) {
	g := &concurrencyGate{}
	if !g.tryAcquire(2) || !g.tryAcquire(2) {
		t.Fatal("limit=2 应允许两次")
	}
	if g.tryAcquire(1) {
		t.Fatal("已有 2 个查询时 limit=1 应拒绝")
	}
	g.release()
	g.release()
	if !g.tryAcquire(1) {
		t.Fatal("释放后 limit=1 应允许")
	}
	g.release()
}

func TestRateLimiterWindow(t *testing.T) {
	rl := newTokenRateLimiter()
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if ok, _ := rl.allow("a", 2, t0.Add(time.Duration(i)*time.Second)); !ok {
			t.Fatal("窗口内前两次应放行")
		}
	}
	if ok, retry := rl.allow("a", 2, t0.Add(2*time.Second)); ok || retry < 1 {
		t.Fatalf("第三次应拒绝，ok=%v retry=%d", ok, retry)
	}
	if ok, _ := rl.allow("b", 2, t0.Add(3*time.Second)); !ok {
		t.Fatal("不同 token key 应独立计数")
	}
	if ok, _ := rl.allow("a", 2, t0.Add(61*time.Second)); !ok {
		t.Fatal("新窗口应放行")
	}
	if ok, _ := rl.allow("a", 0, t0); !ok {
		t.Fatal("limit=0 应关闭限流")
	}
}
