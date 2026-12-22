// Package api 提供 /api/v1 的 HTTP 接口。
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/suling/applog/internal/config"
	"github.com/suling/applog/internal/store"
)

// Server 是所有管理 API 的依赖集合。
type Server struct {
	cfg           config.Config
	st            *store.Store
	startedAt     time.Time
	maintenanceMu sync.Mutex
	colstoreMu    sync.Mutex
	colstore      columnstoreRunState
}

// New 构造 API。
func New(cfg config.Config, st *store.Store) *Server {
	s := &Server{cfg: cfg, st: st, startedAt: time.Now().UTC()}
	st.SetExportDir(cfg.ExportDir)
	s.loadQueryLimits(context.Background())
	return s
}

// Register 把路由注册到 mux。ingest 由 main 单独注册。
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("POST /api/v1/auth/password", s.requireAuth(s.handleChangePassword))
	mux.HandleFunc("GET /api/v1/overview", s.requireAuth(s.handleOverview))
	mux.HandleFunc("GET /api/v1/top", s.requireAuth(s.handleTop))
	mux.HandleFunc("GET /api/v1/search", s.requireAuth(s.handleSearch))
	mux.HandleFunc("GET /api/v1/peers/structure", s.requireAuth(s.handlePeerStructure))
	mux.HandleFunc("GET /api/v1/profile", s.requireAuth(s.handleProfile))
	mux.HandleFunc("GET /api/v1/sessions", s.requireAuth(s.handleSessions))
	mux.HandleFunc("GET /api/v1/sessions/structure", s.requireAuth(s.handleSessionStructure))
	mux.HandleFunc("GET /api/v1/sessions/stats", s.requireAuth(s.handleSessionStats))
	mux.HandleFunc("GET /api/v1/dns", s.requireAuth(s.handleDNS))
	mux.HandleFunc("GET /api/v1/dns/intel", s.requireAuth(s.handleDNSIntel))
	mux.HandleFunc("GET /api/v1/dns/health", s.requireAuth(s.handleDNSHealth))
	mux.HandleFunc("GET /api/v1/dns/repeat", s.requireAuth(s.handleDNSRepeat))
	mux.HandleFunc("GET /api/v1/identification/coverage", s.requireAuth(s.handleIdentification))
	mux.HandleFunc("GET /api/v1/traffic", s.requireAuth(s.handleTraffic))
	mux.HandleFunc("GET /api/v1/traffic/intel", s.requireAuth(s.handleTrafficIntel))
	mux.HandleFunc("GET /api/v1/traffic/join", s.requireAuth(s.handleTrafficJoin))
	mux.HandleFunc("GET /api/v1/devices", s.requireAuth(s.handleDevices))
	mux.HandleFunc("GET /api/v1/devices/concurrency", s.requireAuth(s.handleDeviceConcurrency))
	mux.HandleFunc("GET /api/v1/assets", s.requireAuth(s.handleAssets))
	mux.HandleFunc("GET /api/v1/quality", s.requireAuth(s.handleQuality))
	mux.HandleFunc("GET /api/v1/anomalies", s.requireAuth(s.handleAnomalies))
	mux.HandleFunc("GET /api/v1/views", s.requireAuth(s.handleListSavedViews))
	mux.HandleFunc("POST /api/v1/views", s.requireAuth(s.handleCreateSavedView))
	mux.HandleFunc("DELETE /api/v1/views/{id}", s.requireAuth(s.handleDeleteSavedView))
	mux.HandleFunc("GET /api/v1/reports", s.requireAuth(s.handleListReports))
	mux.HandleFunc("GET /api/v1/reports/preview", s.requireAuth(s.handlePreviewReport))
	mux.HandleFunc("POST /api/v1/reports", s.requireAuth(s.requireRole("admin", s.handleCreateReport)))
	mux.HandleFunc("DELETE /api/v1/reports/{id}", s.requireAuth(s.requireRole("admin", s.handleDeleteReport)))
	mux.HandleFunc("GET /api/v1/experience", s.requireAuth(s.handleExperience))
	mux.HandleFunc("GET /api/v1/export/top", s.requireAuth(s.handleExportTop))
	mux.HandleFunc("GET /api/v1/export/sessions", s.requireAuth(s.handleExportSessions))
	mux.HandleFunc("GET /api/v1/export/dns", s.requireAuth(s.handleExportDNS))
	mux.HandleFunc("GET /api/v1/export/domain-intel", s.requireAuth(s.handleExportDomainIntel))
	mux.HandleFunc("GET /api/v1/export/traffic", s.requireAuth(s.handleExportTraffic))
	mux.HandleFunc("GET /api/v1/export/devices", s.requireAuth(s.handleExportDevices))
	mux.HandleFunc("GET /api/v1/query-settings", s.handleQuerySettings)
	mux.HandleFunc("PUT /api/v1/admin/query-settings", s.requireAuth(s.requireRole("admin", s.handleSaveQuerySettings)))
	mux.HandleFunc("GET /api/v1/admin/settings", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleGetAdminSettings)))
	mux.HandleFunc("PUT /api/v1/admin/settings", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleUpdateAdminSettings)))
	mux.HandleFunc("GET /api/v1/admin/mcp", s.requireAuth(s.requireRole("admin", s.handleGetMCPAdmin)))
	mux.HandleFunc("PUT /api/v1/admin/mcp", s.requireAuth(s.requireRole("admin", s.handleSaveMCPAdmin)))
	mux.HandleFunc("DELETE /api/v1/admin/mcp", s.requireAuth(s.requireRole("admin", s.handleResetMCPAdmin)))
	mux.HandleFunc("POST /api/v1/admin/mcp/tokens", s.requireAuth(s.requireRole("admin", s.handleCreateMCPToken)))
	mux.HandleFunc("PATCH /api/v1/admin/mcp/tokens/{id}", s.requireAuth(s.requireRole("admin", s.handleUpdateMCPToken)))
	mux.HandleFunc("DELETE /api/v1/admin/mcp/tokens/{id}", s.requireAuth(s.requireRole("admin", s.handleRevokeMCPToken)))
	mux.HandleFunc("GET /api/v1/admin/events", s.requireAuth(s.requireRole("admin", s.handleListEvents)))
	mux.HandleFunc("POST /api/v1/admin/events/{id}/ack", s.requireAuth(s.requireRole("admin", s.handleAckEvents)))
	mux.HandleFunc("POST /api/v1/admin/events/ack", s.requireAuth(s.requireRole("admin", s.handleAckEvents)))
	mux.HandleFunc("POST /api/v1/admin/notify/test", s.requireAuth(s.requireRole("admin", s.handleNotifyTest)))
	mux.HandleFunc("GET /api/v1/admin/notify/deliveries", s.requireAuth(s.requireRole("admin", s.handleNotifyDeliveries)))
	mux.HandleFunc("GET /api/v1/admin/coverage/apps", s.requireAuth(s.requireRole("admin", s.handleAppCoverage)))
	mux.HandleFunc("GET /api/v1/admin/anomaly-thresholds", s.requireAuth(s.requireRole("admin", s.handleGetAnomalyThresholds)))
	mux.HandleFunc("PUT /api/v1/admin/anomaly-thresholds", s.requireAuth(s.requireRole("admin", s.handleSaveAnomalyThresholds)))
	mux.HandleFunc("GET /api/v1/admin/senders/coverage", s.requireAuth(s.requireRole("admin", s.handleSenderCoverage)))
	mux.HandleFunc("GET /api/v1/admin/purge/senders", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgeSenders)))
	mux.HandleFunc("POST /api/v1/admin/purge/preview", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgePreview)))
	mux.HandleFunc("POST /api/v1/admin/purge", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgeCreate)))
	mux.HandleFunc("GET /api/v1/admin/purge/jobs", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgeJobs)))
	mux.HandleFunc("GET /api/v1/admin/purge/jobs/{id}", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgeJob)))
	mux.HandleFunc("POST /api/v1/admin/purge/jobs/{id}/cancel", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handlePurgeCancel)))
	mux.HandleFunc("GET /api/v1/admin/maintenance/runs", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleMaintenanceRuns)))
	mux.HandleFunc("GET /api/v1/admin/senders", s.requireAuth(s.requireRole("admin", s.handleListSenders)))
	mux.HandleFunc("GET /api/v1/admin/senders/{sender}/storage", s.requireAuth(s.requireRole("admin", s.handleSenderStorage)))
	mux.HandleFunc("PATCH /api/v1/admin/senders/{sender}", s.requireAuth(s.requireRole("admin", s.handleUpdateSender)))
	mux.HandleFunc("DELETE /api/v1/admin/senders/{sender}", s.requireAuth(s.requireRole("admin", s.handleDeleteSender)))
	mux.HandleFunc("POST /api/v1/admin/senders/{sender}/token", s.requireAuth(s.requireRole("admin", s.handleIssueSenderToken)))
	mux.HandleFunc("DELETE /api/v1/admin/senders/{sender}/token", s.requireAuth(s.requireRole("admin", s.handleRevokeSenderToken)))
	mux.HandleFunc("GET /api/v1/admin/status", s.requireAuth(s.requireRole("admin", s.handleAdminStatus)))
	mux.HandleFunc("GET /api/v1/admin/columnstore/status", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleColumnstoreStatus)))
	mux.HandleFunc("POST /api/v1/admin/columnstore/compress", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleColumnstoreCompress)))
	mux.HandleFunc("GET /api/v1/admin/jobs", s.requireAuth(s.requireRole("admin", s.handleAdminJobs)))
	mux.HandleFunc("GET /api/v1/admin/storage", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleAdminStorage)))
	mux.HandleFunc("POST /api/v1/admin/maintenance", s.requireAuth(s.requireAnyRole([]string{"admin", "data_admin"}, s.handleAdminMaintenance)))
	mux.HandleFunc("GET /api/v1/admin/audit", s.requireAuth(s.requireRole("admin", s.handleAdminAudit)))
	mux.HandleFunc("GET /api/v1/admin/dead-letters", s.requireAuth(s.requireRole("admin", s.handleAdminDeadLetters)))
	mux.HandleFunc("GET /api/v1/users", s.requireAuth(s.requireRole("admin", s.handleListUsers)))
	mux.HandleFunc("POST /api/v1/users", s.requireAuth(s.requireRole("admin", s.handleCreateUser)))
	mux.HandleFunc("PATCH /api/v1/users/{username}", s.requireAuth(s.requireRole("admin", s.handleUpdateUser)))
	mux.HandleFunc("DELETE /api/v1/users/{username}", s.requireAuth(s.requireRole("admin", s.handleDeleteUser)))
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("POST /api/v1/export/jobs", s.requireAuth(s.handleCreateExportJob))
	mux.HandleFunc("GET /api/v1/export/jobs", s.requireAuth(s.handleListExportJobs))
	mux.HandleFunc("GET /api/v1/export/jobs/{id}/download", s.requireAuth(s.handleDownloadExportJob))
}

// ---------------------------------------------------------------- 鉴权

func (s *Server) requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		if token == "" {
			writeErr(w, http.StatusUnauthorized, "缺少 Authorization: Bearer token")
			return
		}
		c, err := verifyToken(s.cfg.JWTSecret, token)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "登录已过期或 token 无效")
			return
		}
		// JWT 本身不携带用户状态；删除/禁用账号后，旧 token 必须立即失效。
		if s.st != nil {
			active, err := s.st.UserActive(r.Context(), c.Sub)
			if err != nil {
				log.Printf("校验用户状态失败: %v", err)
				writeErr(w, http.StatusServiceUnavailable, "鉴权暂时不可用，请稍后重试")
				return
			}
			if !active {
				writeErr(w, http.StatusUnauthorized, "用户已删除或禁用，请重新登录")
				return
			}
		}
		h(w, r.WithContext(withClaims(r.Context(), c)))
	}
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	u, err := s.st.Authenticate(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, store.ErrLocked) {
			s.auditAs(req.Username, clientIP(r), "login", "auth", "deny", "账号锁定")
			writeErr(w, http.StatusTooManyRequests, "登录失败次数过多，账号已临时锁定，请稍后再试")
			return
		}
		// 账号不存在与密码错误返回同一句，避免枚举用户。
		s.auditAs(req.Username, clientIP(r), "login", "auth", "deny", "用户名或密码错误")
		writeErr(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	token, exp, err := signToken(s.cfg.JWTSecret, u.Username, u.Role, s.cfg.TokenTTL)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "签发 token 失败")
		return
	}
	s.auditAs(u.Username, clientIP(r), "login", "auth", "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      token,
		"expires_at": exp,
		"user":       u,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	c := claimsFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{"username": c.Sub, "role": c.Role})
}

// ---------------------------------------------------------------- 查询

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.Overview(r.Context(), from, to, qstr(r, "sender"), qstr(r, "dev"))
	if err != nil {
		log.Printf("总览查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTop(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	dim := qstr(r, "dim")
	if dim == "" {
		dim = "app"
	}
	metric := qstr(r, "metric")
	if metric == "" {
		metric = "bytes"
	}
	page := qint(r, "page", 1)
	limit := qint(r, "limit", 20)
	out, err := s.st.Top(r.Context(), store.TopQuery{
		Dim: dim, Metric: metric, From: from, To: to,
		Sender: qstr(r, "sender"), Dev: qstr(r, "dev"), Search: qstr(r, "search"),
		Sort: qstr(r, "sort"), Order: qstr(r, "order"),
		Page: page, Limit: limit,
	})
	if err != nil {
		log.Printf("Top 查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	curTS, curID, err := decodeCursor(qstr(r, "cursor"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	appID, err := s.appFilterID(r.Context(), qstr(r, "app_id"))
	if err != nil {
		log.Printf("解析应用筛选失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "应用筛选解析失败")
		return
	}
	f := store.SessionFilter{
		From: from, To: to, Sender: qstr(r, "sender"),
		Dev: qstr(r, "dev"), Peer: qstr(r, "peer"), Domain: qstr(r, "domain"),
		AppID: appID, Proto: qint(r, "proto", 0),
		Sport: qint(r, "sport", 0), Dport: qint(r, "dport", 0),
		IfName:       qstr(r, "ifname"),
		FlowID:       qstr(r, "flow_id"),
		CloseReason:  qstr(r, "close_reason"),
		AppSource:    qstr(r, "app_source"),
		DomainSource: qstr(r, "domain_source"),
		VLAN:         qint(r, "vlan", 0),
		MinBytes:     qint64(r, "min_bytes", 0),
		CursorTS:     curTS, CursorID: curID, Limit: qint(r, "limit", 50),
	}
	out, err := s.st.Sessions(r.Context(), f)
	if err != nil {
		log.Printf("会话查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	if out.HasMore && len(out.Rows) > 0 {
		last := out.Rows[len(out.Rows)-1]
		out.NextCursor = encodeCursor(last.TS, last.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDNS(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	curTS, curID, err := decodeCursor(qstr(r, "cursor"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	appID, err := s.appFilterID(r.Context(), qstr(r, "app_id"))
	if err != nil {
		log.Printf("解析应用筛选失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "应用筛选解析失败")
		return
	}
	f := store.DNSFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Dev: qstr(r, "dev"),
		QName: qstr(r, "qname"), QNameExact: qstr(r, "qname_exact") == "1", AppID: appID,
		QType: qint(r, "qtype", 0), RCode: qintPtr(r, "rcode"),
		Direction: qstr(r, "direction"), Status: qstr(r, "status"),
		CursorTS: curTS, CursorID: curID, Limit: qint(r, "limit", 50),
	}
	out, err := s.st.DNS(r.Context(), f)
	if err != nil {
		log.Printf("DNS 查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	if out.HasMore && len(out.Rows) > 0 {
		last := out.Rows[len(out.Rows)-1]
		out.NextCursor = encodeCursor(last.TS, last.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTraffic(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	curTS, curID, err := decodeCursor(qstr(r, "cursor"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	f := store.TrafficFilter{
		From: from, To: to, Sender: qstr(r, "sender"), Dev: qstr(r, "dev"),
		Dst: qstr(r, "dst"), FlowID: qstr(r, "flow_id"),
		Kind: qstr(r, "type"), Action: qstr(r, "action"),
		Phase: qstr(r, "phase"), Mode: qstr(r, "mode"),
		PolicyID: qint(r, "policy_id", 0), CursorTS: curTS, CursorID: curID,
		Limit: qint(r, "limit", 50),
	}
	out, err := s.st.Traffic(r.Context(), f)
	if err != nil {
		log.Printf("traffic 查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	if out.HasMore && len(out.Rows) > 0 {
		last := out.Rows[len(out.Rows)-1]
		out.NextCursor = encodeCursor(last.TS, last.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Devices(r.Context())
	if err != nil {
		log.Printf("设备查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Assets(r.Context(), qstr(r, "sender"), qstr(r, "search"), qint(r, "limit", 500))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询设备资产失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleQuality(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.st.Quality(r.Context(), from, to)
	if err != nil {
		log.Printf("质量查询失败: %v", err)
		writeErr(w, http.StatusInternalServerError, "查询失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- 参数解析

const defaultRange = 24 * time.Hour

func parseRange(r *http.Request) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	to := now
	from := to.Add(-defaultRange)
	if v := qstr(r, "to"); v != "" {
		t, err := parseTime(v)
		if err != nil {
			return from, to, fmt.Errorf("to 参数非法: %v", err)
		}
		to = t
	}
	if v := qstr(r, "from"); v != "" {
		t, err := parseTime(v)
		if err != nil {
			return from, to, fmt.Errorf("from 参数非法: %v", err)
		}
		from = t
	}
	if !from.Before(to) {
		return from, to, fmt.Errorf("from 必须早于 to")
	}
	if limit := querySpanLimitDays.Load(); limit > 0 && to.Sub(from) > time.Duration(limit)*24*time.Hour {
		return from, to, fmt.Errorf("查询范围超过 %d 天上限，可在后台「系统设置」调整", limit)
	}
	if from.Year() < 2000 || to.Year() > 2100 {
		return from, to, fmt.Errorf("时间范围非法")
	}
	return from, to, nil
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n > 1e12 { // 毫秒
			return time.UnixMilli(n).UTC(), nil
		}
		return time.Unix(n, 0).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("无法解析时间 %q", s)
}

func qstr(r *http.Request, key string) string {
	return strings.TrimSpace(r.URL.Query().Get(key))
}

func qint(r *http.Request, key string, def int) int {
	v := qstr(r, key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// queryPage 读取 page/page_size；旧的 limit 继续作为 page_size 别名。
func queryPage(r *http.Request) (int, int) {
	page := qint(r, "page", 1)
	size := qint(r, "page_size", 0)
	if size == 0 {
		size = qint(r, "limit", 0)
	}
	return page, size
}

// parseOptionalTimeRange 解析可选的半开时间区间 [from, to)，未传的一侧不设界限。
func parseOptionalTimeRange(r *http.Request) (*time.Time, *time.Time, error) {
	var from, to *time.Time
	if v := qstr(r, "from"); v != "" {
		t, err := parseTime(v)
		if err != nil {
			return nil, nil, fmt.Errorf("from 参数非法: %v", err)
		}
		from = &t
	}
	if v := qstr(r, "to"); v != "" {
		t, err := parseTime(v)
		if err != nil {
			return nil, nil, fmt.Errorf("to 参数非法: %v", err)
		}
		to = &t
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, nil, fmt.Errorf("from 必须早于 to")
	}
	return from, to, nil
}

func qint64(r *http.Request, key string, def int64) int64 {
	v := qstr(r, key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func qintPtr(r *http.Request, key string) *int {
	v := qstr(r, key)
	if v == "" {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return nil
	}
	return &n
}

// ---------------------------------------------------------------- 输出

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// SPAHandler 提供 web/dist 静态文件，未知路径回退 index.html。
func SPAHandler(root string) http.Handler {
	fs := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/"), "/")
		if p == "" {
			http.ServeFile(w, r, root+"/index.html")
			return
		}
		if strings.Contains(p, "..") {
			http.NotFound(w, r)
			return
		}
		if fileExists(root + "/" + p) {
			if strings.Contains(r.URL.Path, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fs.ServeHTTP(w, r)
			return
		}
		// 静态资源缺失必须 404，不能回退 index.html：
		// 动态 import 拿到 HTML 会报 “Failed to fetch dynamically imported module”。
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/assets/") {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, root+"/index.html")
	})
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
