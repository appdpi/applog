package mcpproxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewRejectsInvalidBackend(t *testing.T) {
	cases := []string{
		"",
		"not-a-url",
		"ftp://mcp:8081",
		"http://",
		"http://mcp:8081/base",
		"http://mcp:8081?x=1",
		"http://user@mcp:8081",
	}
	for _, raw := range cases {
		if _, err := New(raw); err == nil {
			t.Errorf("New(%q) 应报错", raw)
		}
	}
	if _, err := New("http://mcp:8081/"); err != nil {
		t.Fatalf("尾部斜杠应允许: %v", err)
	}
}

func TestProxyForwardsMCPRequestAndHeaders(t *testing.T) {
	type captured struct {
		method     string
		path       string
		query      string
		host       string
		body       string
		header     http.Header
		remoteAddr string
	}
	got := make(chan captured, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, host: r.Host, body: string(body), header: r.Header.Clone(), remoteAddr: r.RemoteAddr}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer backend.Close()

	proxy, err := New(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(proxy.Handler())
	defer front.Close()

	req, err := http.NewRequest(http.MethodPost, front.URL+"/mcp?x=1", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Origin", "http://applog.example:8080")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	req.Header.Set("Mcp-Session-Id", "session-abc")
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set("X-Forwarded-Proto", "https")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("代理响应码 = %d", resp.StatusCode)
	}
	responseBody, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(responseBody), `"result"`) {
		t.Fatalf("代理响应体 = %q", responseBody)
	}

	var c captured
	select {
	case c = <-got:
	case <-time.After(time.Second):
		t.Fatal("后端未收到请求")
	}
	frontHost := strings.TrimPrefix(front.URL, "http://")
	if c.method != http.MethodPost || c.path != "/mcp" || c.query != "x=1" {
		t.Fatalf("后端请求 = %s %s?%s", c.method, c.path, c.query)
	}
	if c.host != frontHost {
		t.Errorf("Host = %q，期望保留 %q", c.host, frontHost)
	}
	if c.body != `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` {
		t.Errorf("请求体 = %q", c.body)
	}
	for name, want := range map[string]string{
		"Authorization":        "Bearer secret",
		"Origin":               "http://applog.example:8080",
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2025-06-18",
		"X-Forwarded-Proto":    "https",
		"X-Forwarded-Host":     frontHost,
		"X-Real-IP":            "127.0.0.1",
	} {
		if got := c.header.Get(name); got != want {
			t.Errorf("后端请求头 %s = %q，期望 %q", name, got, want)
		}
	}
	if got := c.header.Get("X-Forwarded-For"); got != "203.0.113.9, 127.0.0.1" {
		t.Errorf("X-Forwarded-For = %q", got)
	}
}

func TestProxyReturnsJSONBadGatewayOnBackendFailure(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	backendURL := backend.URL
	backend.Close()

	proxy, err := New(backendURL)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(proxy.Handler())
	defer front.Close()

	resp, err := http.Post(front.URL+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("状态码 = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}
	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("错误响应不是 JSON: %v", err)
	}
	if payload["error"] == "" {
		t.Fatalf("错误响应缺少 error: %#v", payload)
	}
}

func TestHealthProbesBackendHealthz(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"service":"applog-mcp"}`))
	}))
	defer backend.Close()

	proxy, err := New(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	status, body, err := proxy.Health(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || string(body) != `{"ok":true,"service":"applog-mcp"}` {
		t.Fatalf("健康探测 = %d %q", status, body)
	}

	backend.Close()
	if _, _, err := proxy.Health(ctx); err == nil {
		t.Fatal("后端关闭后 Health 应报错")
	}
}
