package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

func setRuntimeSettings(srv *Server, settings *config.MCPRuntimeSettings) {
	srv.loadSettings = func(context.Context) (config.MCPRuntimeSettings, error) {
		return *settings, nil
	}
}

func toolsCallBody(name string, args any) string {
	raw, _ := json.Marshal(args)
	return `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"` + name + `","arguments":` + string(raw) + `}}`
}

// callTool 返回 tools/call 的 isError 与文本；RPC 错误也算工具不可用。
func callTool(t *testing.T, handler http.Handler, token, name string, args map[string]any) (bool, string, int) {
	t.Helper()
	rec := doRequest(handler, http.MethodPost, "/mcp", token, "", toolsCallBody(name, args), nil)
	if rec.Code != http.StatusOK {
		return true, rec.Body.String(), rec.Code
	}
	var resp rpcResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析 JSON-RPC 失败: %v body=%s", err, rec.Body.String())
	}
	if resp.Error != nil {
		return true, resp.Error.Message, rec.Code
	}
	var call struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resp.Result, &call); err != nil {
		t.Fatalf("解析 tools/call 失败: %v result=%s", err, resp.Result)
	}
	text := ""
	if len(call.Content) > 0 {
		text = call.Content[0].Text
	}
	return call.IsError, text, rec.Code
}

func TestDynamicMCPDisabledAndOrigin(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	current := srv.defaults
	setRuntimeSettings(srv, &current)
	h := srv.Handler()

	rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("初始应可用: %d %s", rec.Code, rec.Body.String())
	}
	current.Enabled = false
	rec = doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "停用") {
		t.Fatalf("停用应返回 503: %d %s", rec.Code, rec.Body.String())
	}
	// 停用不依赖鉴权；无 token 也应返回 503 而非 401。
	if rec := doRequest(h, http.MethodPost, "/mcp", "", "", initBody, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("停用无 token 应为 503: %d", rec.Code)
	}

	current.Enabled = true
	current.AllowedOrigins = []string{"https://new.example"}
	rec = doRequest(h, http.MethodPost, "/mcp", testToken, "https://allowed.example", initBody, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("旧 Origin 应被拒绝: %d", rec.Code)
	}
	rec = doRequest(h, http.MethodPost, "/mcp", testToken, "https://new.example", initBody, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "https://new.example" {
		t.Fatalf("新 Origin 应放行: %d ACAO=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestDynamicToolFiltering(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	current := srv.defaults
	current.EnabledTools = []string{config.MCPToolListAssets, config.MCPToolSearchObjects}
	setRuntimeSettings(srv, &current)
	h := srv.Handler()

	rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, map[string]string{"MCP-Protocol-Version": "2025-06-18"})
	resp := decodeRPC(t, rec)
	if resp.Error != nil {
		t.Fatalf("tools/list error=%+v", resp.Error)
	}
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resp.Result, &list); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range list.Tools {
		got[tool.Name] = true
	}
	if len(got) != 2 || !got[config.MCPToolListAssets] || !got[config.MCPToolSearchObjects] {
		t.Fatalf("tools/list 应只含启用的 2 个工具: %+v", list.Tools)
	}
	if got[config.MCPToolGetProfile] {
		t.Fatal("未启用工具不应出现")
	}
	// 禁用工具调用应失败。
	isErr, text, _ := callTool(t, h, testToken, config.MCPToolGetProfile, map[string]any{"kind": "device", "key": "x"})
	if !isErr {
		t.Fatalf("禁用工具应拒绝调用，text=%q", text)
	}
	// 启用工具仍注册；校验错误说明进入了 handler。
	isErr, text, _ = callTool(t, h, testToken, config.MCPToolSearchObjects, map[string]any{"q": ""})
	if !isErr || !strings.Contains(text, "q 不能为空") {
		t.Fatalf("启用工具校验失败: isErr=%v text=%q", isErr, text)
	}
}

func TestDynamicSpanLimitFromSettings(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	current := srv.defaults
	current.MaxSpanDays = 3
	setRuntimeSettings(srv, &current)
	h := srv.Handler()
	isErr, text, code := callTool(t, h, testToken, config.MCPToolListSessions, map[string]any{
		"from": "2026-12-01T00:00:00Z", "to": "2026-12-10T00:00:00Z",
	})
	if !isErr || code != http.StatusOK || !strings.Contains(text, "超过 3 天") {
		t.Fatalf("应按动态 max_span_days 校验: code=%d isErr=%v text=%q", code, isErr, text)
	}
}

func TestEmitUsesDynamicResponseBudget(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	settings := srv.defaults
	settings.MaxResponseBytes = 4096
	ctx := withMCPSettings(context.Background(), settings)
	rows := make([]string, 200)
	for i := range rows {
		rows[i] = strings.Repeat("x", 100)
	}
	out := srv.emit(ctx, ToolOutput{Data: map[string]any{"rows": rows}}, time.Now())
	if !out.Meta.Truncated {
		t.Fatal("动态小预算应触发裁剪")
	}
	raw, _ := json.Marshal(out)
	if len(raw) > settings.MaxResponseBytes {
		t.Fatalf("响应 %d 字节超过动态预算", len(raw))
	}
}

type fakeTokens struct {
	bySecret map[string]store.MCPToken
	err      error
}

func (f *fakeTokens) lookup(_ context.Context, secret string) (store.MCPToken, bool, error) {
	if f.err != nil {
		return store.MCPToken{}, false, f.err
	}
	token, ok := f.bySecret[secret]
	return token, ok, nil
}

func TestEnvTokenToggleAndDBTokenStates(t *testing.T) {
	srv, logs := newTestServer(t, nil)
	current := srv.defaults
	setRuntimeSettings(srv, &current)
	now := time.Now().UTC()
	expired := now.Add(-time.Hour)
	revoked := now.Add(-time.Minute)
	fake := &fakeTokens{bySecret: map[string]store.MCPToken{
		"db-active":   {ID: 1, Name: "active", Enabled: true},
		"db-disabled": {ID: 2, Name: "disabled", Enabled: false},
		"db-expired":  {ID: 3, Name: "expired", Enabled: true, ExpiresAt: &expired},
		"db-revoked":  {ID: 4, Name: "revoked", Enabled: true, RevokedAt: &revoked},
	}}
	srv.lookupToken = fake.lookup
	h := srv.Handler()

	// 环境 token 默认允许。
	if rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("环境 token 应可用: %d %s", rec.Code, rec.Body.String())
	}
	current.AllowEnvToken = false
	if rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("关闭 allow_env_token 后环境 token 应为 401: %d", rec.Code)
	}
	// 数据库 token 状态。
	if rec := doRequest(h, http.MethodPost, "/mcp", "db-active", "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("有效数据库 token 应通过: %d %s", rec.Code, rec.Body.String())
	}
	for _, secret := range []string{"db-disabled", "db-expired", "db-revoked", "unknown", testToken} {
		if rec := doRequest(h, http.MethodPost, "/mcp", secret, "", initBody, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q 应为 401，实际 %d", secret, rec.Code)
		}
	}
	if strings.Contains(logs.String(), "db-active") || strings.Contains(logs.String(), testToken) {
		t.Fatalf("审计日志泄露 token 明文: %s", logs.String())
	}
	if !strings.Contains(logs.String(), `"token_source":"database"`) || !strings.Contains(logs.String(), `"token_id":1`) {
		t.Fatalf("审计日志缺少数据库 token 标识: %s", logs.String())
	}

	// 关闭环境 token 后数据库 token 仍可用；重新打开则可同时使用。
	if rec := doRequest(h, http.MethodPost, "/mcp", "db-active", "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("allow_env_token=false 不应影响数据库 token: %d", rec.Code)
	}
	current.AllowEnvToken = true
	if rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("重新允许环境 token 应可用: %d", rec.Code)
	}

	// 认证后端错误应返回 503，而不是 401。
	fake.err = errors.New("db unavailable")
	if rec := doRequest(h, http.MethodPost, "/mcp", "db-active", "", initBody, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("token 查询失败应为 503: %d", rec.Code)
	}
	if rec := doRequest(http.HandlerFunc(srv.serveHTTP), http.MethodGet, "/healthz", "", "", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("健康检查不应依赖认证/设置读取: %d", rec.Code)
	}
}

func TestPerTokenRateLimit(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	current := srv.defaults
	current.AllowEnvToken = false
	current.RateLimitPerMin = 2
	setRuntimeSettings(srv, &current)
	srv.lookupToken = (&fakeTokens{bySecret: map[string]store.MCPToken{
		"token-a": {ID: 11, Enabled: true},
		"token-b": {ID: 12, Enabled: true},
	}}).lookup
	h := srv.Handler()
	// 两个成功请求占用 token-a 限额。
	for i := 0; i < 2; i++ {
		rec := doRequest(h, http.MethodPost, "/mcp", "token-a", "", initBody, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("token-a 第 %d 次应通过: %d", i+1, rec.Code)
		}
	}
	// 第 3 次被限流。
	rec := doRequest(h, http.MethodPost, "/mcp", "token-a", "", initBody, nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("token-a 第 3 次应 429: %d", rec.Code)
	}
	// token-b 独立计数，不应受 token-a 影响。
	if rec := doRequest(h, http.MethodPost, "/mcp", "token-b", "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("token-b 应独立限流: %d %s", rec.Code, rec.Body.String())
	}
	// 动态调整限额（提高到 3）后 token-a 可继续。
	current.RateLimitPerMin = 3
	if rec := doRequest(h, http.MethodPost, "/mcp", "token-a", "", initBody, nil); rec.Code != http.StatusOK {
		t.Fatalf("提高限额后应放行: %d", rec.Code)
	}
}

func TestSettingsLoadFailureFailsClosed(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	srv.loadSettings = func(context.Context) (config.MCPRuntimeSettings, error) {
		return config.MCPRuntimeSettings{}, errors.New("db down")
	}
	h := srv.Handler()
	if rec := doRequest(h, http.MethodPost, "/mcp", testToken, "", initBody, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("设置读取失败应 503: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/healthz", "", "", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("healthz 不应读取设置: %d", rec.Code)
	}
}
