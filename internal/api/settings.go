package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/suling/applog/internal/store"
)

// querySpanLimitDays 是 parseRange 的全局上限（查询护栏），由设置页更新。
var querySpanLimitDays atomic.Int64

func init() { querySpanLimitDays.Store(60) }

// loadQueryLimits 启动时把数据库设置读入内存护栏。
func (s *Server) loadQueryLimits(ctx context.Context) {
	ret, err := s.st.LoadRetention(ctx)
	if err != nil {
		return
	}
	if ret.MaxQuerySpanDays > 0 {
		querySpanLimitDays.Store(int64(ret.MaxQuerySpanDays))
	}
}

// handleGetAdminSettings 返回后台设置（当前为清理周期与查询护栏）。
func (s *Server) handleGetAdminSettings(w http.ResponseWriter, r *http.Request) {
	ret, err := s.st.LoadRetention(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取设置失败")
		return
	}
	mode, _ := s.st.IngestMode(r.Context())
	if mode == "" {
		mode = "compat"
	}
	columnstore, configured, colErr := s.effectiveColumnstoreSettings(r.Context())
	columnstoreResp := s.columnstorePayload(columnstore, configured, s.cfg.ColumnstoreAfterDays)
	// data_admin 只负责存储与保留，不暴露登录策略、通知密钥状态与令牌模式。
	if claimsFrom(r).Role != "admin" {
		resp := map[string]any{"retention": ret, "columnstore": columnstoreResp}
		if colErr != nil {
			resp["columnstore_error"] = colErr.Error()
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	notify, notifyErr := s.st.LoadNotifyStrict(r.Context())
	authCfg, authErr := s.st.LoadAuthSettingsStrict(r.Context())
	resp := map[string]any{
		"auth":        authCfg,
		"retention":   ret,
		"columnstore": columnstoreResp,
		"ingest": map[string]any{
			"mode":                    mode,
			"global_token_configured": s.cfg.IngestToken != "",
			"global_token":            s.cfg.IngestToken,
		},
		"notify": map[string]any{
			"webhook_url":       notify.WebhookURL,
			"enabled":           notify.Enabled,
			"events":            notify.Events,
			"secret_configured": notify.Secret != "",
			"deliveries":        0,
		},
	}
	if authErr != nil {
		resp["auth_error"] = authErr.Error()
	}
	if colErr != nil {
		resp["columnstore_error"] = colErr.Error()
	}
	if notifyErr != nil {
		resp["notify_error"] = notifyErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleUpdateAdminSettings 保存清理周期与查询护栏（缺省字段保持不变）。
func (s *Server) handleUpdateAdminSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Retention   *store.RetentionSettings `json:"retention"`
		Columnstore *columnstoreUpdate       `json:"columnstore"`
		Ingest      *struct {
			Mode string `json:"mode"`
		} `json:"ingest"`
		Notify *store.NotifySettings `json:"notify"`
		Auth   *store.AuthSettings   `json:"auth"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if req.Retention == nil && req.Columnstore == nil && req.Ingest == nil && req.Notify == nil && req.Auth == nil {
		writeErr(w, http.StatusBadRequest, "请求体需要 retention、columnstore、ingest、notify 或 auth 对象")
		return
	}
	var colMode string
	var colDays int
	if req.Columnstore != nil {
		var err error
		colMode, colDays, err = normalizeColumnstoreUpdate(*req.Columnstore)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if colMode == columnstoreModeEnv {
			colDays = s.cfg.ColumnstoreAfterDays
		}
		s.colstoreMu.Lock()
		compressing := s.colstore.Status == "running"
		s.colstoreMu.Unlock()
		if compressing {
			writeErr(w, http.StatusConflict, "压缩任务正在执行，请完成后再修改列存阈值")
			return
		}
	}
	if claimsFrom(r).Role != "admin" && (req.Ingest != nil || req.Notify != nil || req.Auth != nil) {
		writeErr(w, http.StatusForbidden, "data_admin 只能修改保留策略与列存压缩设置")
		return
	}
	if req.Ingest != nil {
		if req.Ingest.Mode != "compat" && req.Ingest.Mode != "strict" {
			writeErr(w, http.StatusBadRequest, "令牌模式只支持 compat/strict")
			return
		}
		if err := s.st.SaveIngestMode(r.Context(), req.Ingest.Mode); err != nil {
			s.audit(r, "settings_update", "ingest", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "保存令牌模式失败")
			return
		}
		s.audit(r, "settings_update", "ingest", "ok", "mode="+req.Ingest.Mode)
	}
	if req.Notify != nil {
		if u := strings.TrimSpace(req.Notify.WebhookURL); u != "" &&
			!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			writeErr(w, http.StatusBadRequest, "webhook 地址只支持 http/https")
			return
		}
		if err := s.st.SaveNotify(r.Context(), *req.Notify); err != nil {
			s.audit(r, "settings_update", "notify", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "保存通知设置失败")
			return
		}
		s.audit(r, "settings_update", "notify", "ok", "enabled="+strconv.FormatBool(req.Notify.Enabled))
	}
	if req.Auth != nil {
		if err := s.st.SaveAuthSettings(r.Context(), *req.Auth); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		s.audit(r, "settings_update", "auth", "ok",
			fmt.Sprintf("max_failed=%d lock_minutes=%d", req.Auth.MaxFailed, req.Auth.LockMinutes))
	}
	var savedColumnstore map[string]any
	if req.Columnstore != nil {
		var err error
		switch colMode {
		case columnstoreModeEnv:
			err = s.st.DeleteColumnstoreSettings(r.Context())
		case columnstoreModeOff:
			err = s.st.SaveColumnstoreSettings(r.Context(), store.ColumnstoreSettings{AfterDays: 0})
		default:
			err = s.st.SaveColumnstoreSettings(r.Context(), store.ColumnstoreSettings{AfterDays: colDays})
		}
		if err != nil {
			s.audit(r, "settings_update", "columnstore", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "保存列存设置失败")
			return
		}
		if err := s.st.EnsureTimescaleColumnstore(r.Context(), colDays); err != nil {
			s.audit(r, "settings_update", "columnstore", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "更新列存压缩策略失败")
			return
		}
		savedColumnstore = s.columnstorePayload(store.ColumnstoreSettings{AfterDays: colDays}, colMode != columnstoreModeEnv, s.cfg.ColumnstoreAfterDays)
		s.audit(r, "settings_update", "columnstore", "ok",
			"mode="+colMode+" after_days="+strconv.Itoa(colDays))
	}
	if req.Retention == nil {
		if savedColumnstore != nil {
			writeJSON(w, http.StatusOK, map[string]any{"columnstore": savedColumnstore})
			return
		}
		mode, _ := s.st.IngestMode(r.Context())
		writeJSON(w, http.StatusOK, map[string]any{"ingest": map[string]any{
			"mode": mode, "global_token_configured": s.cfg.IngestToken != "", "global_token": s.cfg.IngestToken,
		}})
		return
	}
	cur := *req.Retention
	cur.NormalizeForAdmin()
	if err := validateRetentionSettings(cur); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.st.SaveRetention(r.Context(), cur); err != nil {
		s.audit(r, "settings_update", "retention", "error", err.Error())
		writeErr(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	querySpanLimitDays.Store(int64(cur.MaxQuerySpanDays))
	s.audit(r, "settings_update", "retention", "ok", "batches="+strconv.Itoa(cur.BatchesDays)+
		",dead_letter="+strconv.Itoa(cur.DeadLetterDays)+
		",export="+strconv.Itoa(cur.ExportDays)+
		",audit="+strconv.Itoa(cur.AuditDays)+
		",max_span="+strconv.Itoa(cur.MaxQuerySpanDays))
	resp := map[string]any{"retention": cur}
	if savedColumnstore != nil {
		resp["columnstore"] = savedColumnstore
	}
	writeJSON(w, http.StatusOK, resp)
}

func validateRetentionSettings(r store.RetentionSettings) error {
	check := func(name string, v, max int) error {
		if v < 1 || v > max {
			return fmt.Errorf("%s需要 1–%d", name, max)
		}
		return nil
	}
	days := []struct {
		name string
		v    int
	}{
		{"流量保留天数", r.FlowDays},
		{"DNS 保留天数", r.DNSDays},
		{"策略事件保留天数", r.TrafficDays},
		{"快照保留天数", r.SnapshotDays},
		{"分钟聚合保留天数", r.Agg1mDays},
		{"小时聚合保留天数", r.Agg1hDays},
		{"天聚合保留天数", r.Agg1dDays},
		{"体验聚合保留天数", r.QoeDays},
		{"会话分钟聚合保留天数", r.Sess1mDays},
		{"会话小时聚合保留天数", r.Sess1hDays},
		{"会话天聚合保留天数", r.Sess1dDays},
		{"批次保留天数", r.BatchesDays},
		{"死信保留天数", r.DeadLetterDays},
		{"导出保留天数", r.ExportDays},
		{"审计保留天数", r.AuditDays},
	}
	for _, d := range days {
		if err := check(d.name, d.v, 3650); err != nil {
			return err
		}
	}
	if err := check("最大查询跨度", r.MaxQuerySpanDays, 400); err != nil {
		return err
	}
	if r.MaxManagedBytes < 0 || r.MaxManagedBytes > 10<<40 ||
		(r.MaxManagedBytes > 0 && r.MaxManagedBytes < 100<<20) {
		return fmt.Errorf("容量上限需要为 0（不限制）或至少 100 MB")
	}
	if err := check("最少保留天数", r.MinKeepDays, 30); err != nil {
		return err
	}
	if r.StorageWarnPct < 50 || r.StorageWarnPct > 99 {
		return fmt.Errorf("水位预警百分比需要 50–99")
	}
	return nil
}

// parseSpanLimit 供测试与提示复用。
func parseSpanLimit() int {
	return int(querySpanLimitDays.Load())
}
