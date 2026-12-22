// Package mcpproxy 为 applog 主进程提供 /mcp 到只读 MCP 后端的 HTTP 反向代理与健康探测。
package mcpproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

const healthCheckTimeout = 2 * time.Second

// Proxy 将浏览/AI agent 的 /mcp 请求转发至 applog-mcp，并补齐来源/协议请求头。
type Proxy struct {
	target       *url.URL
	healthURL    string
	healthClient *http.Client
	handler      http.Handler
}

// New 解析 MCP 后端地址（仅 http(s)，不允许路径/查询/片段）。
func New(raw string) (*Proxy, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("APPLOG_MCP_BACKEND 不能为空")
	}
	target, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("APPLOG_MCP_BACKEND 非法: %w", err)
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("APPLOG_MCP_BACKEND 需为 http(s)://host[:port]")
	}
	if target.User != nil {
		return nil, errors.New("APPLOG_MCP_BACKEND 不支持 userinfo")
	}
	if target.Path != "" && target.Path != "/" {
		return nil, errors.New("APPLOG_MCP_BACKEND 不能包含路径")
	}
	if target.RawQuery != "" || target.Fragment != "" {
		return nil, errors.New("APPLOG_MCP_BACKEND 不能包含查询参数或片段")
	}
	target.Path = ""
	target.RawQuery = ""
	target.Fragment = ""
	healthURL := *target
	healthURL.Path = "/healthz"

	p := &Proxy{
		target:       target,
		healthURL:    healthURL.String(),
		healthClient: &http.Client{Timeout: healthCheckTimeout},
	}
	p.handler = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = pr.In.Host
			client := remoteHost(pr.In.RemoteAddr)
			if prior := strings.TrimSpace(pr.In.Header.Get("X-Forwarded-For")); prior != "" {
				pr.Out.Header.Set("X-Forwarded-For", prior+", "+client)
			} else {
				pr.Out.Header.Set("X-Forwarded-For", client)
			}
			pr.Out.Header.Set("X-Real-IP", client)
			pr.Out.Header.Set("X-Forwarded-Host", pr.In.Host)
			proto := strings.TrimSpace(pr.In.Header.Get("X-Forwarded-Proto"))
			if proto != "http" && proto != "https" {
				proto = "http"
				if pr.In.TLS != nil {
					proto = "https"
				}
			}
			pr.Out.Header.Set("X-Forwarded-Proto", proto)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			log.Printf("MCP 反向代理错误: %v", err)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "MCP 服务暂不可用"})
		},
	}
	return p, nil
}

// Handler 返回 /mcp 反向代理处理器。
func (p *Proxy) Handler() http.Handler { return p.handler }

// Health 探测 MCP 后端 /healthz，返回状态码与响应体；调用方可用 context 控制超时。
func (p *Proxy) Health(ctx context.Context) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.healthURL, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := p.healthClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func remoteHost(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}
