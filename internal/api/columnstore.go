package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/suling/applog/internal/store"
)

// columnstoreRunState 是进程内的手动压缩状态；它不持久化，重启后回到 idle。
type columnstoreRunState struct {
	Status          string           `json:"status"`
	StartedAt       *time.Time       `json:"started_at,omitempty"`
	FinishedAt      *time.Time       `json:"finished_at,omitempty"`
	AfterDays       int              `json:"after_days,omitempty"`
	NewlyCompressed map[string]int64 `json:"newly_compressed,omitempty"`
	Error           string           `json:"error,omitempty"`
}

const (
	columnstoreModeEnv    = "env"
	columnstoreModeOff    = "off"
	columnstoreModeCustom = "custom"
)

// columnstoreUpdate 是后台保存列存设置的请求体。mode 为空时兼容旧的
// {"after_days":N} 请求：0 表示关闭，>0 表示自定义。
type columnstoreUpdate struct {
	Mode      string `json:"mode,omitempty"`
	AfterDays *int   `json:"after_days,omitempty"`
}

// normalizeColumnstoreUpdate 校验并归一化列存更新；返回的 days 仅对 off/custom 有意义。
func normalizeColumnstoreUpdate(req columnstoreUpdate) (mode string, days int, err error) {
	switch req.Mode {
	case columnstoreModeEnv:
		return columnstoreModeEnv, 0, nil
	case columnstoreModeOff:
		return columnstoreModeOff, 0, nil
	case columnstoreModeCustom:
		if req.AfterDays == nil {
			return "", 0, errors.New("自定义列存压缩需要 after_days")
		}
		if *req.AfterDays < 1 || *req.AfterDays > 3650 {
			return "", 0, errors.New("自定义列存压缩阈值需要 1–3650 天")
		}
		return columnstoreModeCustom, *req.AfterDays, nil
	case "":
		// 兼容旧客户端：只传 after_days。
		if req.AfterDays == nil {
			return "", 0, errors.New("列存设置需要 mode 或 after_days")
		}
		if *req.AfterDays == 0 {
			return columnstoreModeOff, 0, nil
		}
		if *req.AfterDays < 1 || *req.AfterDays > 3650 {
			return "", 0, errors.New("列存压缩阈值需要 0–3650 天")
		}
		return columnstoreModeCustom, *req.AfterDays, nil
	default:
		return "", 0, errors.New("列存模式只支持 off/env/custom")
	}
}

func columnstoreModeFor(configured bool, afterDays int) string {
	if !configured {
		return columnstoreModeEnv
	}
	if afterDays == 0 {
		return columnstoreModeOff
	}
	return columnstoreModeCustom
}

// columnstorePayload 是后台设置接口返回的列存视图：mode 表示用户选择，
// after_days 是生效阈值，env_after_days 是本进程环境变量阈值。
func (s *Server) columnstorePayload(settings store.ColumnstoreSettings, configured bool, envAfterDays int) map[string]any {
	return map[string]any{
		"mode":           columnstoreModeFor(configured, settings.AfterDays),
		"after_days":     settings.AfterDays,
		"configured":     configured,
		"env_after_days": envAfterDays,
	}
}

// effectiveColumnstoreSettings 返回生效阈值：数据库显式设置优先，否则用本进程环境变量。
func (s *Server) effectiveColumnstoreSettings(ctx context.Context) (store.ColumnstoreSettings, bool, error) {
	out, configured, err := s.st.StoredColumnstoreSettings(ctx)
	if err != nil {
		return out, configured, err
	}
	if !configured {
		out.AfterDays = s.cfg.ColumnstoreAfterDays
	}
	return out, configured, nil
}

func (s *Server) handleColumnstoreStatus(w http.ResponseWriter, r *http.Request) {
	s.colstoreMu.Lock()
	out := s.colstore
	s.colstoreMu.Unlock()
	if out.Status == "" {
		out.Status = "idle"
	}
	writeJSON(w, http.StatusOK, out)
}

// handleColumnstoreCompress 用当前阈值（或请求体中的新阈值）更新 policy，并立即执行
// 四条压缩 policy。压缩在后台单任务执行，避免 HTTP 长时间阻塞和并发锁竞争。
func (s *Server) handleColumnstoreCompress(w http.ResponseWriter, r *http.Request) {
	if s.st.Engine() != store.StorageEngineTimescale {
		writeErr(w, http.StatusBadRequest, "仅 TimescaleDB 模式支持手动压缩")
		return
	}
	var req struct {
		AfterDays *int `json:"after_days"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if req.AfterDays != nil && (*req.AfterDays < 1 || *req.AfterDays > 3650) {
		writeErr(w, http.StatusBadRequest, "列存压缩阈值需要 1–3650 天")
		return
	}
	if !s.maintenanceMu.TryLock() {
		writeErr(w, http.StatusConflict, "维护、删除或压缩任务正在执行")
		return
	}
	// 从这里开始，成功启动后锁的所有权交给后台 goroutine；失败路径必须手动 Unlock。
	s.colstoreMu.Lock()
	running := s.colstore.Status == "running"
	s.colstoreMu.Unlock()
	if running {
		s.maintenanceMu.Unlock()
		writeErr(w, http.StatusConflict, "压缩任务正在执行")
		return
	}

	days := 0
	if req.AfterDays != nil {
		days = *req.AfterDays
		if err := s.st.SaveColumnstoreSettings(r.Context(), store.ColumnstoreSettings{AfterDays: days}); err != nil {
			s.maintenanceMu.Unlock()
			s.audit(r, "columnstore_compress", "policy", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "保存列存阈值失败")
			return
		}
	} else {
		settings, _, err := s.effectiveColumnstoreSettings(r.Context())
		if err != nil {
			s.maintenanceMu.Unlock()
			s.audit(r, "columnstore_compress", "policy", "error", err.Error())
			writeErr(w, http.StatusInternalServerError, "读取列存阈值失败")
			return
		}
		days = settings.AfterDays
	}
	if days <= 0 {
		s.maintenanceMu.Unlock()
		writeErr(w, http.StatusBadRequest, "列存压缩已关闭，请先设置大于 0 的阈值")
		return
	}
	started := time.Now().UTC()
	state := columnstoreRunState{
		Status:    "running",
		StartedAt: &started,
		AfterDays: days,
	}
	s.colstoreMu.Lock()
	s.colstore = state
	s.colstoreMu.Unlock()
	username := claimsFrom(r).Sub
	ip := clientIP(r)

	go func() {
		defer s.maintenanceMu.Unlock()
		counts, err := s.st.RunColumnstoreCompression(context.Background(), days)
		finished := time.Now().UTC()
		s.colstoreMu.Lock()
		s.colstore.FinishedAt = &finished
		s.colstore.NewlyCompressed = counts
		if err != nil {
			s.colstore.Status = "error"
			s.colstore.Error = err.Error()
		} else {
			s.colstore.Status = "done"
		}
		s.colstoreMu.Unlock()
		if err != nil {
			s.auditAs(username, ip, "columnstore_compress", "policy", "error", err.Error())
			return
		}
		s.auditAs(username, ip, "columnstore_compress", "policy", "ok",
			fmt.Sprintf("after_days=%d newly_compressed=%v", days, counts))
	}()
	writeJSON(w, http.StatusAccepted, state)
}
