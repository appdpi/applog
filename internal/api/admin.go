package api

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/suling/applog/internal/store"
)

// handleAdminStatus 返回后台概览；只读，不包含业务明细和密钥。
func (s *Server) handleAdminStatus(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	m, err := s.st.Metrics(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询系统指标失败")
		return
	}
	counts, err := s.st.AdminCounts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询管理计数失败")
		return
	}
	senders, err := s.st.ListSenders(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询数据源失败")
		return
	}
	active := 0
	for _, sender := range senders {
		if sender.LastSeen != nil && now.Sub(*sender.LastSeen) <= 24*time.Hour {
			active++
		}
	}
	lastErrors, err := s.st.AdminLastErrors(r.Context(), 5)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询死信失败")
		return
	}
	retention, err := s.st.LoadRetention(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询保留设置失败")
		return
	}
	var lag int64
	if m.LastReceivedAt != nil {
		lag = int64(now.Sub(*m.LastReceivedAt).Seconds())
		if lag < 0 {
			lag = 0
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generated_at":   now,
		"version":        buildVersion(),
		"uptime_seconds": int64(now.Sub(s.startedAt).Seconds()),
		"db_size_bytes":  m.DBSizeBytes,
		"ingest": map[string]any{
			"batches":          m.IngestBatches,
			"errors":           m.IngestErrors,
			"last_received_at": m.LastReceivedAt,
			"lag_seconds":      lag,
			"recent_errors":    lastErrors,
		},
		"partitions": m.Partitions,
		"senders": map[string]any{
			"total":  len(senders),
			"active": active,
		},
		"users": map[string]any{
			"total":    counts.Users,
			"admins":   counts.Admins,
			"disabled": counts.DisabledUsers,
		},
		"reports": map[string]any{
			"total":  counts.Reports,
			"failed": counts.ReportsFailed,
		},
		"export_jobs": map[string]any{
			"total":   counts.ExportJobs,
			"pending": counts.ExportPending,
			"failed":  counts.ExportFailed,
		},
		"retention": map[string]any{
			"flow_days":     retention.FlowDays,
			"snapshot_days": retention.SnapshotDays,
		},
	})
}

// handleAdminJobs 返回所有用户的报表与导出任务；管理员视角。
func (s *Server) handleAdminJobs(w http.ResponseWriter, r *http.Request) {
	reports, err := s.st.ListReports(r.Context(), "", true)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询报表任务失败")
		return
	}
	exports, err := s.st.ListExportJobs(r.Context(), "", true, 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询导出任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": reports, "exports": exports})
}

func buildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// handleAdminStorage 返回分区覆盖范围、保留期与死信计数。
func (s *Server) handleAdminStorage(w http.ResponseWriter, r *http.Request) {
	spans, err := s.st.TableSpans(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询分区失败")
		return
	}
	m, err := s.st.Metrics(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询存储指标失败")
		return
	}
	counts, err := s.st.AdminCounts(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询死信计数失败")
		return
	}
	stats, err := s.st.StorageStats(r.Context(), time.Now().UTC())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询容量统计失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"db_size_bytes": m.DBSizeBytes,
		"partitions":    m.Partitions,
		"tables":        spans,
		"ingest_errors": counts.IngestErrors,
		"retention": map[string]any{
			"flow_days":     stats.Retention.FlowDays,
			"snapshot_days": stats.Retention.SnapshotDays,
		},
		"managed_bytes":         stats.ManagedBytes,
		"daily_growth_bytes":    stats.DailyGrowth,
		"projected_days_at_cap": stats.ProjectedDays,
		"table_stats":           stats.Tables,
		"storage_engine":        stats.StorageEngine,
		"timescale_version":     stats.TimescaleVersion,
	})
}

// handleAdminMaintenance 执行一次分区补齐/过期删除/死信清理；低频且只允许单实例。
func (s *Server) handleAdminMaintenance(w http.ResponseWriter, r *http.Request) {
	if !s.maintenanceMu.TryLock() {
		writeErr(w, http.StatusConflict, "维护任务正在执行")
		return
	}
	defer s.maintenanceMu.Unlock()
	now := time.Now().UTC()
	res, err := s.st.Maintained(r.Context(), now)
	res.Trigger = "manual"
	s.st.RecordMaintenanceRun(r.Context(), res, err)
	if err != nil {
		s.audit(r, "maintenance", "partitions,retention", "error", err.Error())
		_, _ = s.st.EmitSystemEvent(r.Context(), "error", "maintenance", "manual",
			"手动维护失败", map[string]any{"error": err.Error()})
		writeErr(w, http.StatusInternalServerError, "维护失败")
		return
	}
	s.audit(r, "maintenance", "partitions,retention", "ok",
		fmt.Sprintf("dropped=%d freed=%d batches=%d errors=%d audit=%d export=%d",
			len(res.Dropped), res.FreedBytes, res.Batches, res.Errors, res.Audit, res.ExportJobs))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ran_at": now, "result": res})
}

// handleMaintenanceRuns 返回最近维护记录（定时 + 手动）。
func (s *Server) handleMaintenanceRuns(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rows, err := s.st.ListMaintenanceRuns(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询维护记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// handleAdminAudit 返回管理操作；action、user、from、to 可选过滤，page/page_size 分页。
func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseOptionalTimeRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	page, pageSize := queryPage(r)
	out, err := s.st.ListAudit(r.Context(), store.AuditQuery{
		Action:   qstr(r, "action"),
		Username: qstr(r, "user"),
		From:     from,
		To:       to,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询审计失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAdminDeadLetters 返回完整死信历史；sender、from、to 可选过滤，page/page_size 分页。
func (s *Server) handleAdminDeadLetters(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseOptionalTimeRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	page, pageSize := queryPage(r)
	out, err := s.st.ListDeadLetters(r.Context(), store.DeadLetterQuery{
		Sender:   qstr(r, "sender"),
		From:     from,
		To:       to,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询死信历史失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) audit(r *http.Request, action, target, result, detail string) {
	c := claimsFrom(r)
	s.auditAs(c.Sub, clientIP(r), action, target, result, detail)
}

func (s *Server) auditAs(username, ip, action, target, result, detail string) {
	if username == "" {
		username = "-"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	e := store.AuditEntry{
		Username: username,
		Action:   action,
		Target:   target,
		IP:       ip,
		Result:   result,
		Detail:   detail,
	}
	if err := s.st.AddAudit(ctx, e); err != nil {
		log.Printf("写审计失败: %v", err)
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			xff = xff[:i]
		}
		if ip := strings.TrimSpace(xff); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
