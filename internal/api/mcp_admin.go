package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

// mcpAdminSnapshot 汇总 MCP 设置、默认值、token 元数据与工具清单；不包含数据库
// token 的明文/哈希。仅 admin 可访问，额外返回部署环境变量 token 明文供页面展示与复制。
func (s *Server) mcpAdminSnapshot(ctx context.Context) (map[string]any, error) {
	defaults, err := config.LoadMCPRuntimeDefaults()
	if err != nil {
		return nil, fmt.Errorf("读取 MCP 环境默认值: %w", err)
	}
	stored, configured, err := s.st.LoadMCPSettings(ctx)
	if err != nil {
		return nil, err
	}
	effective := defaults
	source := "env"
	if configured {
		effective = stored
		source = "database"
	}
	tokens, err := s.st.ListMCPTokens(ctx)
	if err != nil {
		return nil, err
	}
	if tokens == nil {
		tokens = []store.MCPToken{}
	}
	envToken, tokenErr := config.MCPTokenFromEnv()
	if tokenErr != nil {
		envToken = ""
	}
	return map[string]any{
		"settings":             effective,
		"defaults":             defaults,
		"configured":           configured,
		"source":               source,
		"env_token_configured": tokenErr == nil && envToken != "",
		"env_token":            envToken,
		"tokens":               tokens,
		"available_tools":      config.AllMCPToolNames(),
		"endpoint":             "/mcp",
		"read_only":            true,
	}, nil
}

func (s *Server) writeMCPAdminSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.mcpAdminSnapshot(r.Context())
	if err != nil {
		log.Printf("读取 MCP 后台设置失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "读取 MCP 设置失败")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// handleGetMCPAdmin 返回 MCP 运行期设置、环境默认值、token 列表与工具清单（仅 admin）。
func (s *Server) handleGetMCPAdmin(w http.ResponseWriter, r *http.Request) {
	s.writeMCPAdminSnapshot(w, r)
}

// handleSaveMCPAdmin 整体保存 MCP 运行期设置，立即覆盖环境变量默认值（仅 admin）。
func (s *Server) handleSaveMCPAdmin(w http.ResponseWriter, r *http.Request) {
	var in config.MCPRuntimeSettings
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON 或包含未知字段")
		return
	}
	normalized, err := config.NormalizeMCPRuntimeSettings(in)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.st.SaveMCPSettings(r.Context(), normalized); err != nil {
		s.audit(r, "settings_update", "mcp", "error", err.Error())
		log.Printf("保存 MCP 设置失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "保存 MCP 设置失败")
		return
	}
	s.audit(r, "settings_update", "mcp", "ok", fmt.Sprintf(
		"enabled=%t rate=%d span=%d timeout_s=%d bytes=%d concurrency=%d tools=%d origins=%d allow_env_token=%t",
		normalized.Enabled, normalized.RateLimitPerMin, normalized.MaxSpanDays,
		normalized.QueryTimeoutSeconds, normalized.MaxResponseBytes, normalized.MaxConcurrentQueries,
		len(normalized.EnabledTools), len(normalized.AllowedOrigins), normalized.AllowEnvToken))
	s.writeMCPAdminSnapshot(w, r)
}

// handleResetMCPAdmin 删除数据库覆盖，恢复环境变量默认值（仅 admin）。
func (s *Server) handleResetMCPAdmin(w http.ResponseWriter, r *http.Request) {
	if err := s.st.DeleteMCPSettings(r.Context()); err != nil {
		s.audit(r, "settings_update", "mcp", "error", err.Error())
		log.Printf("重置 MCP 设置失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "重置 MCP 设置失败")
		return
	}
	s.audit(r, "settings_update", "mcp", "ok", "reset=env")
	s.writeMCPAdminSnapshot(w, r)
}

func parseMCPTokenID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	return id, err == nil && id > 0
}

func validMCPTokenName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// handleCreateMCPToken 创建数据库 MCP token；明文 secret 只在本次响应返回一次。
func (s *Server) handleCreateMCPToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON 或包含未知字段")
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validMCPTokenName(name) {
		writeErr(w, http.StatusBadRequest, "token 名称不能为空、不能包含控制字符，且不超过 64 个字符")
		return
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		writeErr(w, http.StatusBadRequest, "expires_in_days 需在 0..3650（0 表示永不过期）")
		return
	}
	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	secret, token, err := s.st.CreateMCPToken(r.Context(), name, expiresAt, claimsFrom(r).Sub)
	if err != nil {
		s.audit(r, "mcp_token_create", "mcp_token", "error", err.Error())
		log.Printf("创建 MCP token 失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "创建 MCP token 失败")
		return
	}
	s.audit(r, "mcp_token_create", fmt.Sprintf("mcp_token:%d", token.ID), "ok",
		fmt.Sprintf("name=%q prefix=%s expires_days=%d", name, token.Prefix, req.ExpiresInDays))
	writeJSON(w, http.StatusCreated, map[string]any{"secret": secret, "token": token})
}

// handleUpdateMCPToken 启用/禁用数据库 MCP token；已撤销 token 返回 409。
func (s *Server) handleUpdateMCPToken(w http.ResponseWriter, r *http.Request) {
	id, ok := parseMCPTokenID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "MCP token id 非法")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON 或包含未知字段")
		return
	}
	if req.Enabled == nil {
		writeErr(w, http.StatusBadRequest, "enabled 必填")
		return
	}
	token, err := s.st.SetMCPTokenEnabled(r.Context(), id, *req.Enabled)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrMCPTokenNotFound):
			writeErr(w, http.StatusNotFound, "MCP token 不存在")
		case errors.Is(err, store.ErrMCPTokenRevoked):
			writeErr(w, http.StatusConflict, "已撤销的 MCP token 不能重新启用")
		default:
			s.audit(r, "mcp_token_update", fmt.Sprintf("mcp_token:%d", id), "error", err.Error())
			log.Printf("更新 MCP token 失败: %v", err)
			writeErr(w, http.StatusInternalServerError, "更新 MCP token 失败")
		}
		return
	}
	s.audit(r, "mcp_token_update", fmt.Sprintf("mcp_token:%d", id), "ok",
		fmt.Sprintf("enabled=%t", *req.Enabled))
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

// handleRevokeMCPToken 软撤销数据库 MCP token；重复撤销幂等。
func (s *Server) handleRevokeMCPToken(w http.ResponseWriter, r *http.Request) {
	id, ok := parseMCPTokenID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "MCP token id 非法")
		return
	}
	token, err := s.st.RevokeMCPToken(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrMCPTokenNotFound) {
			writeErr(w, http.StatusNotFound, "MCP token 不存在")
			return
		}
		s.audit(r, "mcp_token_revoke", fmt.Sprintf("mcp_token:%d", id), "error", err.Error())
		log.Printf("撤销 MCP token 失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "撤销 MCP token 失败")
		return
	}
	s.audit(r, "mcp_token_revoke", fmt.Sprintf("mcp_token:%d", id), "ok", "prefix="+token.Prefix)
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}
