package mcpserver

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

type mcpSettingsCtxKey struct{}

func withMCPSettings(ctx context.Context, settings config.MCPRuntimeSettings) context.Context {
	return context.WithValue(ctx, mcpSettingsCtxKey{}, settings)
}

func mcpSettingsFromContext(ctx context.Context) (config.MCPRuntimeSettings, bool) {
	v, ok := ctx.Value(mcpSettingsCtxKey{}).(config.MCPRuntimeSettings)
	return v, ok
}

type tokenPrincipal struct {
	Key    string
	Source string
	ID     int64
}

type settingsLoader func(context.Context) (config.MCPRuntimeSettings, error)
type tokenLookup func(context.Context, string) (store.MCPToken, bool, error)

// Server 封装 MCP 协议处理器与 HTTP 安全边界。
type Server struct {
	cfg          config.MCPConfig
	defaults     config.MCPRuntimeSettings
	st           *store.Store
	logger       *log.Logger
	limiter      *tokenRateLimiter
	gate         *concurrencyGate
	schemaCache  *sdk.SchemaCache
	loadSettings settingsLoader
	lookupToken  tokenLookup
	mcpHandle    http.Handler
}

// New 构建独立只读 MCP 服务。调用方不要复用 applog 主 HTTP 进程的 server。
func New(cfg config.MCPConfig, st *store.Store, logger *log.Logger) (*Server, error) {
	if st == nil {
		return nil, errors.New("MCP 服务需要数据库 store")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	defaults, err := config.NormalizeMCPRuntimeSettings(cfg.MCPRuntimeSettings)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{
		cfg:         cfg,
		defaults:    defaults,
		st:          st,
		logger:      logger,
		limiter:     newTokenRateLimiter(),
		gate:        &concurrencyGate{},
		schemaCache: sdk.NewSchemaCache(),
	}
	s.loadSettings = func(ctx context.Context) (config.MCPRuntimeSettings, error) {
		loaded, configured, err := s.st.LoadMCPSettings(ctx)
		if err != nil {
			return config.MCPRuntimeSettings{}, err
		}
		if !configured {
			return s.defaults, nil
		}
		return loaded, nil
	}
	s.lookupToken = func(ctx context.Context, secret string) (store.MCPToken, bool, error) {
		return s.st.LookupMCPToken(ctx, secret)
	}
	s.mcpHandle = sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		settings, ok := mcpSettingsFromContext(r.Context())
		if !ok {
			settings = s.defaults
		}
		return s.newSDKServer(settings)
	}, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	return s, nil
}

// newSDKServer 按当前设置构建每次请求使用的 MCP server；只注册启用的工具。
func (s *Server) newSDKServer(settings config.MCPRuntimeSettings) *sdk.Server {
	sdkServer := sdk.NewServer(&sdk.Implementation{
		Name:        "applog",
		Title:       "applog MCP",
		Version:     "0.1.0",
		Description: "applog AI 流量分析只读查询",
		WebsiteURL:  "https://github.com/appdpi/applog",
	}, &sdk.ServerOptions{
		Instructions: "applog 只读流量查询。时间参数使用 RFC3339；结果中的 meta 声明采样、分页、裁剪和警告。",
		SchemaCache:  s.schemaCache,
	})
	enabled := make(map[string]bool, len(settings.EnabledTools))
	for _, name := range settings.EnabledTools {
		enabled[name] = true
	}
	s.registerTools(sdkServer, enabled)
	return sdkServer
}

// Handler 返回包含认证、Origin、限流、请求体限制和审计日志的 HTTP 处理器。
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type accessInfo struct {
	rpcMethod   string
	tool        string
	requestSize int
	tokenSource string
	tokenID     int64
}

// currentSettings 读取数据库覆盖设置（失败返回错误）；供每次 /mcp 请求调用。
func (s *Server) currentSettings(ctx context.Context) (config.MCPRuntimeSettings, error) {
	raw, err := s.loadSettings(ctx)
	if err != nil {
		return config.MCPRuntimeSettings{}, err
	}
	return config.NormalizeMCPRuntimeSettings(raw)
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusWriter{ResponseWriter: w, status: 0}
	info := accessInfo{}
	defer func() {
		s.writeAccessLog(r, sw, info, time.Since(start))
	}()

	switch r.URL.Path {
	case "/healthz":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSONError(sw, http.StatusMethodNotAllowed, "仅支持 GET/HEAD")
			return
		}
		sw.Header().Set("Content-Type", "application/json; charset=utf-8")
		sw.Header().Set("Cache-Control", "no-store")
		sw.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = sw.Write([]byte(`{"ok":true,"service":"applog-mcp"}`))
		}
		return
	case "/mcp":
		// 继续
	default:
		writeJSONError(sw, http.StatusNotFound, "not found")
		return
	}

	settings, err := s.currentSettings(r.Context())
	if err != nil {
		s.logger.Printf("mcp settings load failed: %v", err)
		writeJSONError(sw, http.StatusServiceUnavailable, "MCP 设置暂不可用")
		return
	}
	r = r.WithContext(withMCPSettings(r.Context(), settings))

	origin := r.Header.Get("Origin")
	if origin != "" {
		if !originAllowed(settings.AllowedOrigins, origin) {
			writeJSONError(sw, http.StatusForbidden, "Origin 不在允许列表")
			return
		}
		setCORSHeaders(sw.Header(), origin)
	}
	if r.Method == http.MethodOptions {
		sw.Header().Set("Allow", "POST, GET, DELETE, OPTIONS")
		if origin != "" {
			sw.Header().Set("Access-Control-Allow-Methods", "POST, GET, DELETE, OPTIONS")
			sw.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, Mcp-Session-Id, MCP-Protocol-Version")
			sw.Header().Set("Access-Control-Max-Age", "600")
		}
		sw.WriteHeader(http.StatusNoContent)
		return
	}
	if !settings.Enabled {
		writeJSONError(sw, http.StatusServiceUnavailable, "MCP 服务已在后台停用")
		return
	}

	candidate, ok := parseBearer(r.Header.Get("Authorization"))
	if !ok {
		sw.Header().Set("WWW-Authenticate", `Bearer realm="applog-mcp"`)
		writeJSONError(sw, http.StatusUnauthorized, "需要有效的 MCP Bearer token")
		return
	}
	principal, ok, err := s.authenticate(r.Context(), candidate, settings)
	if err != nil {
		s.logger.Printf("mcp token lookup failed: %v", err)
		writeJSONError(sw, http.StatusServiceUnavailable, "MCP 认证暂不可用")
		return
	}
	if !ok {
		sw.Header().Set("WWW-Authenticate", `Bearer realm="applog-mcp"`)
		writeJSONError(sw, http.StatusUnauthorized, "需要有效的 MCP Bearer token")
		return
	}
	info.tokenSource = principal.Source
	info.tokenID = principal.ID

	if allowed, retry := s.limiter.allow(principal.Key, settings.RateLimitPerMin, start); !allowed {
		sw.Header().Set("Retry-After", fmt.Sprintf("%d", retry))
		writeJSONError(sw, http.StatusTooManyRequests, "MCP 请求过于频繁，请稍后重试")
		return
	}

	if r.Method == http.MethodPost {
		if r.ContentLength > s.cfg.MaxRequestBytes {
			writeJSONError(sw, http.StatusRequestEntityTooLarge, "请求体超过上限")
			return
		}
		var body []byte
		if r.Body != nil {
			body, err = io.ReadAll(io.LimitReader(r.Body, s.cfg.MaxRequestBytes+1))
			_ = r.Body.Close()
		}
		if err != nil {
			writeJSONError(sw, http.StatusBadRequest, "读取请求体失败")
			return
		}
		if int64(len(body)) > s.cfg.MaxRequestBytes {
			writeJSONError(sw, http.StatusRequestEntityTooLarge, "请求体超过上限")
			return
		}
		info.requestSize = len(body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		var env struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &env) == nil {
			info.rpcMethod = env.Method
			if env.Method == "tools/call" {
				info.tool = env.Params.Name
			}
		}
	}
	s.mcpHandle.ServeHTTP(sw, r)
}

// authenticate 校验环境变量 token（可关闭）或数据库 token（启用、未过期、未撤销）。
// 返回 ok=false 表示凭证无效；error 表示认证后端不可用，HTTP 层返回 503。
func (s *Server) authenticate(ctx context.Context, candidate string, settings config.MCPRuntimeSettings) (tokenPrincipal, bool, error) {
	if settings.AllowEnvToken && s.cfg.Token != "" && secureTokenEqual(candidate, s.cfg.Token) {
		return tokenPrincipal{Key: "env", Source: "env"}, true, nil
	}
	if s.lookupToken == nil {
		return tokenPrincipal{}, false, nil
	}
	token, found, err := s.lookupToken(ctx, candidate)
	if err != nil {
		return tokenPrincipal{}, false, err
	}
	if !found || !token.ActiveAt(time.Now().UTC()) {
		return tokenPrincipal{}, false, nil
	}
	return tokenPrincipal{
		Key:    fmt.Sprintf("db:%d", token.ID),
		Source: "database",
		ID:     token.ID,
	}, true, nil
}

func parseBearer(header string) (string, bool) {
	fields := strings.Fields(header)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || fields[1] == "" {
		return "", false
	}
	return fields[1], true
}

func secureTokenEqual(candidate, want string) bool {
	if candidate == "" || want == "" {
		return false
	}
	wantHash := sha256.Sum256([]byte(want))
	gotHash := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) == 1
}

func originAllowed(allowed []string, origin string) bool {
	for _, item := range allowed {
		if origin == item {
			return true
		}
	}
	return false
}

func setCORSHeaders(h http.Header, origin string) {
	h.Set("Access-Control-Allow-Origin", origin)
	h.Add("Vary", "Origin")
	h.Set("Access-Control-Expose-Headers", "Mcp-Session-Id, MCP-Protocol-Version, WWW-Authenticate, Retry-After")
}

func (s *Server) writeAccessLog(r *http.Request, sw *statusWriter, info accessInfo, dur time.Duration) {
	status := sw.status
	if status == 0 {
		status = http.StatusOK
	}
	entry := map[string]any{
		"event":          "mcp_access",
		"time":           time.Now().UTC().Format(time.RFC3339Nano),
		"method":         r.Method,
		"path":           r.URL.Path,
		"status":         status,
		"duration_ms":    dur.Milliseconds(),
		"response_bytes": sw.bytes,
		"remote_ip":      remoteIP(r),
		"rpc_method":     info.rpcMethod,
		"tool":           info.tool,
		"request_bytes":  info.requestSize,
	}
	if info.tokenSource != "" {
		entry["token_source"] = info.tokenSource
	}
	if info.tokenID > 0 {
		entry["token_id"] = info.tokenID
	}
	buf, err := json.Marshal(entry)
	if err != nil {
		return
	}
	s.logger.Print(string(buf))
}

func remoteIP(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		return v
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		return host[:i]
	}
	return host
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// runtimeSettings 返回当前请求的运行期设置；直接调用 handler 的单元测试没有上下文时使用默认值。
func (s *Server) runtimeSettings(ctx context.Context) config.MCPRuntimeSettings {
	if settings, ok := mcpSettingsFromContext(ctx); ok {
		return settings
	}
	return s.defaults
}

// runQuery 在动态并发门控和单次查询超时内执行数据库查询；不向客户端泄露底层错误。
func (s *Server) runQuery(ctx context.Context, tool string, fn func(context.Context) error) error {
	settings := s.runtimeSettings(ctx)
	if !s.gate.tryAcquire(settings.MaxConcurrentQueries) {
		return errors.New("MCP 查询并发已满，请稍后重试")
	}
	defer s.gate.release()
	timeout := time.Duration(settings.QueryTimeoutSeconds) * time.Second
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := fn(qctx); err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(qctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("查询超时（%s）", timeout)
		}
		s.logger.Printf("mcp tool %s query failed: %v", tool, err)
		return fmt.Errorf("%s 查询失败", tool)
	}
	return nil
}
