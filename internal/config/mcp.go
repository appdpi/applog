package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// MCP 只读工具名。后台工具开关、默认值与管理 API 共用这一份清单。
const (
	MCPToolSearchObjects = "applog_search_objects"
	MCPToolGetSources    = "applog_get_sources"
	MCPToolGetOverview   = "applog_get_overview"
	MCPToolTop           = "applog_top"
	MCPToolListSessions  = "applog_list_sessions"
	MCPToolListDNS       = "applog_list_dns"
	MCPToolListTraffic   = "applog_list_traffic"
	MCPToolGetProfile    = "applog_get_profile"
	MCPToolListAssets    = "applog_list_assets"
)

var mcpToolNames = []string{
	MCPToolSearchObjects,
	MCPToolGetSources,
	MCPToolGetOverview,
	MCPToolTop,
	MCPToolListSessions,
	MCPToolListDNS,
	MCPToolListTraffic,
	MCPToolGetProfile,
	MCPToolListAssets,
}

// AllMCPToolNames 返回规范顺序的全部 MCP 工具名副本。
func AllMCPToolNames() []string {
	return append([]string(nil), mcpToolNames...)
}

// MCPRuntimeSettings 是可以在后台管理、由 MCP 每次请求读取的运行期设置。
// 数据库 app_settings key "mcp" 保存该结构；缺失时回退到环境变量默认值。
type MCPRuntimeSettings struct {
	Enabled              bool     `json:"enabled"`
	AllowedOrigins       []string `json:"allowed_origins"`
	RateLimitPerMin      int      `json:"rate_limit_per_min"`
	MaxSpanDays          int      `json:"max_span_days"`
	QueryTimeoutSeconds  int      `json:"query_timeout_seconds"`
	MaxResponseBytes     int      `json:"max_response_bytes"`
	MaxConcurrentQueries int      `json:"max_concurrent_queries"`
	EnabledTools         []string `json:"enabled_tools"`
	AllowEnvToken        bool     `json:"allow_env_token"`
}

// DefaultMCPRuntimeSettings 返回代码内置默认值（尚未应用环境变量）。
func DefaultMCPRuntimeSettings() MCPRuntimeSettings {
	return MCPRuntimeSettings{
		Enabled:              true,
		AllowedOrigins:       []string{},
		RateLimitPerMin:      60,
		MaxSpanDays:          7,
		QueryTimeoutSeconds:  10,
		MaxResponseBytes:     65536,
		MaxConcurrentQueries: 2,
		EnabledTools:         AllMCPToolNames(),
		AllowEnvToken:        true,
	}
}

// LoadMCPRuntimeDefaults 读取 APPLOG_MCP_* 运行期默认值（用于无数据库设置时）。
func LoadMCPRuntimeDefaults() (MCPRuntimeSettings, error) {
	s := DefaultMCPRuntimeSettings()
	origins := make([]string, 0)
	for _, origin := range strings.Split(os.Getenv("APPLOG_MCP_ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			origins = append(origins, origin)
		}
	}
	s.AllowedOrigins = origins
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_RATE_LIMIT_PER_MIN")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_RATE_LIMIT_PER_MIN 非法: %q", v)
		}
		s.RateLimitPerMin = n
	}
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_MAX_SPAN_DAYS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_MAX_SPAN_DAYS 非法: %q", v)
		}
		s.MaxSpanDays = n
	}
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_QUERY_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_QUERY_TIMEOUT 非法: %q", v)
		}
		if d%time.Second != 0 {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_QUERY_TIMEOUT 需为整秒: %q", v)
		}
		s.QueryTimeoutSeconds = int(d / time.Second)
	}
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_MAX_RESPONSE_BYTES")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_MAX_RESPONSE_BYTES 非法: %q", v)
		}
		s.MaxResponseBytes = n
	}
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_MAX_CONCURRENCY")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return MCPRuntimeSettings{}, fmt.Errorf("APPLOG_MCP_MAX_CONCURRENCY 非法: %q", v)
		}
		s.MaxConcurrentQueries = n
	}
	return NormalizeMCPRuntimeSettings(s)
}

// NormalizeMCPRuntimeSettings 清理 Origin/工具列表并校验。nil EnabledTools 视为全部工具，
// 空数组 [] 表示用户显式关闭了全部工具。
func NormalizeMCPRuntimeSettings(in MCPRuntimeSettings) (MCPRuntimeSettings, error) {
	out := in
	origins := make([]string, 0, len(in.AllowedOrigins))
	seenOrigins := make(map[string]bool, len(in.AllowedOrigins))
	for _, origin := range in.AllowedOrigins {
		origin = strings.TrimSpace(origin)
		if origin == "" || seenOrigins[origin] {
			continue
		}
		seenOrigins[origin] = true
		origins = append(origins, origin)
	}
	out.AllowedOrigins = origins

	if in.EnabledTools == nil {
		out.EnabledTools = AllMCPToolNames()
	} else {
		allowed := make(map[string]bool, len(mcpToolNames))
		for _, name := range mcpToolNames {
			allowed[name] = true
		}
		want := make(map[string]bool, len(in.EnabledTools))
		for _, name := range in.EnabledTools {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if !allowed[name] {
				return MCPRuntimeSettings{}, fmt.Errorf("enabled_tools 含未知工具: %q", name)
			}
			want[name] = true
		}
		tools := make([]string, 0, len(want))
		for _, name := range mcpToolNames {
			if want[name] {
				tools = append(tools, name)
			}
		}
		out.EnabledTools = tools
	}
	if err := out.Validate(); err != nil {
		return MCPRuntimeSettings{}, err
	}
	return out, nil
}

// Validate 校验运行期设置边界；Origin 必须是无路径、无通配符的 scheme://host[:port]。
func (s MCPRuntimeSettings) Validate() error {
	if s.RateLimitPerMin < 0 || s.RateLimitPerMin > 100000 {
		return fmt.Errorf("rate_limit_per_min 需在 0..100000")
	}
	if s.MaxSpanDays < 1 || s.MaxSpanDays > 60 {
		return fmt.Errorf("max_span_days 需在 1..60")
	}
	if s.QueryTimeoutSeconds < 1 || s.QueryTimeoutSeconds > 120 {
		return fmt.Errorf("query_timeout_seconds 需在 1..120")
	}
	if s.MaxResponseBytes < 4096 || s.MaxResponseBytes > 4<<20 {
		return fmt.Errorf("max_response_bytes 需在 4096..4194304")
	}
	if s.MaxConcurrentQueries < 1 || s.MaxConcurrentQueries > 8 {
		return fmt.Errorf("max_concurrent_queries 需在 1..8")
	}
	for _, origin := range s.AllowedOrigins {
		if err := validateMCPOrigin(origin); err != nil {
			return err
		}
	}
	allowed := make(map[string]bool, len(mcpToolNames))
	for _, name := range mcpToolNames {
		allowed[name] = true
	}
	seen := make(map[string]bool, len(s.EnabledTools))
	for _, name := range s.EnabledTools {
		if !allowed[name] {
			return fmt.Errorf("enabled_tools 含未知工具: %q", name)
		}
		if seen[name] {
			return fmt.Errorf("enabled_tools 含重复工具: %q", name)
		}
		seen[name] = true
	}
	if s.Enabled && len(s.EnabledTools) == 0 {
		return fmt.Errorf("启用 MCP 时 enabled_tools 不能为空")
	}
	return nil
}

func validateMCPOrigin(origin string) error {
	if origin == "" || strings.ContainsAny(origin, " \t\r\n") || strings.Contains(origin, "*") {
		return fmt.Errorf("allowed_origins 含非法 Origin: %q", origin)
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return fmt.Errorf("allowed_origins 含非法 Origin: %q（需为 scheme://host[:port]，不支持路径与通配符）", origin)
	}
	return nil
}

// MCPConfig 是只读 MCP 服务的部署期配置，内嵌运行期默认值。
type MCPConfig struct {
	Listen          string
	DSN             string
	Token           string
	MaxConns        int32
	MaxRequestBytes int64
	// ServiceEndpoints 与 applog 主进程共用 APPLOG_SERVICE_ENDPOINTS；
	// 只读查询按同一口径排除 applog 服务端点流量。
	ServiceEndpoints []ServiceEndpoint
	MCPRuntimeSettings
}

func loadMCPToken() (string, error) {
	token := strings.TrimSpace(os.Getenv("APPLOG_MCP_TOKEN"))
	if token != "" {
		return token, nil
	}
	tokenFile := strings.TrimSpace(os.Getenv("APPLOG_MCP_TOKEN_FILE"))
	if tokenFile == "" {
		return "", nil
	}
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		return "", fmt.Errorf("读取 APPLOG_MCP_TOKEN_FILE: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

// MCPTokenFromEnv 返回环境变量/文件提供的 MCP token 明文；调用方仅可在
// admin 管理接口中展示，不得写入日志或审计。未配置时返回空字符串。
func MCPTokenFromEnv() (string, error) {
	return loadMCPToken()
}

// MCPTokenConfiguredFromEnv 报告环境变量/文件是否提供了 MCP token（不返回明文）。
// applog 主进程用它展示环境变量 token 状态；未传递该环境变量时返回 false。
func MCPTokenConfiguredFromEnv() bool {
	token, err := loadMCPToken()
	return err == nil && token != ""
}

// LoadMCP 读取 APPLOG_MCP_* 配置。token 必填（可直接设置或从文件读取）。
func LoadMCP() (MCPConfig, error) {
	rt, err := LoadMCPRuntimeDefaults()
	if err != nil {
		return MCPConfig{}, err
	}
	c := MCPConfig{
		Listen:             env("APPLOG_MCP_LISTEN", ":8081"),
		DSN:                env("APPLOG_MCP_DSN", env("APPLOG_DSN", "postgres://applog@127.0.0.1:5432/applog?sslmode=disable")),
		MaxConns:           2,
		MaxRequestBytes:    1 << 20,
		MCPRuntimeSettings: rt,
	}
	token, err := loadMCPToken()
	if err != nil {
		return c, err
	}
	c.Token = token
	endpoints, err := parseServiceEndpoints(os.Getenv("APPLOG_SERVICE_ENDPOINTS"))
	if err != nil {
		return c, err
	}
	c.ServiceEndpoints = endpoints
	if v := strings.TrimSpace(os.Getenv("APPLOG_MCP_MAX_CONNS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return c, fmt.Errorf("APPLOG_MCP_MAX_CONNS 非法: %q", v)
		}
		c.MaxConns = int32(n)
	}
	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

// Validate 校验部署期配置与运行期默认值。
func (c MCPConfig) Validate() error {
	if c.Listen == "" {
		return fmt.Errorf("APPLOG_MCP_LISTEN 不能为空")
	}
	if c.DSN == "" {
		return fmt.Errorf("APPLOG_MCP_DSN/APPLOG_DSN 不能为空")
	}
	if c.Token == "" {
		return fmt.Errorf("APPLOG_MCP_TOKEN 不能为空")
	}
	if c.MaxConns < 1 || c.MaxConns > 32 {
		return fmt.Errorf("APPLOG_MCP_MAX_CONNS 需在 1..32")
	}
	if c.MaxRequestBytes < 1024 || c.MaxRequestBytes > 8<<20 {
		return fmt.Errorf("MCP 请求体上限需在 1024..8388608")
	}
	return c.MCPRuntimeSettings.Validate()
}
