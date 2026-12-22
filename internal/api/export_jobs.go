package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/suling/applog/internal/store"
)

// fileResponse 让现有同步 CSV handler 直接写文件，避免复制两份查询/序列化逻辑。
type fileResponse struct {
	f      *os.File
	header http.Header
	status int
}

func (w *fileResponse) Header() http.Header { return w.header }
func (w *fileResponse) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}
func (w *fileResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.f.Write(p)
}

func (s *Server) handleCreateExportJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind   string         `json:"kind"`
		Params map[string]any `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	req.Kind = strings.TrimSpace(req.Kind)
	switch req.Kind {
	case "top", "sessions", "dns", "domain-intel", "traffic", "devices":
	default:
		writeErr(w, http.StatusBadRequest, "kind 只能是 top/sessions/dns/domain-intel/traffic/devices")
		return
	}
	raw, err := json.Marshal(req.Params)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "params 不合法")
		return
	}
	job, err := s.st.CreateExportJob(r.Context(), claimsFrom(r).Sub, req.Kind, string(raw))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建导出任务失败")
		return
	}
	go s.runExportJob(job, req.Params)
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleListExportJobs(w http.ResponseWriter, r *http.Request) {
	c := claimsFrom(r)
	rows, err := s.st.ListExportJobs(r.Context(), c.Sub, c.Role == "admin", qint(r, "limit", 50))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询导出任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleDownloadExportJob(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	job, err := s.st.GetExportJob(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "导出任务不存在")
		return
	}
	c := claimsFrom(r)
	if c.Role != "admin" && job.CreatedBy != c.Sub {
		writeErr(w, http.StatusForbidden, "无权下载该导出任务")
		return
	}
	if job.Status != "done" {
		writeErr(w, http.StatusConflict, "导出任务尚未完成")
		return
	}
	name := fmt.Sprintf("job-%d.csv", job.ID)
	if job.Kind == "archive" {
		name = fmt.Sprintf("job-%d.csv.gz", job.ID)
	}
	path := filepath.Join(s.cfg.ExportDir, name)
	if _, err := os.Stat(path); err != nil {
		writeErr(w, http.StatusGone, "导出文件已不存在")
		return
	}
	dlName := job.Filename
	if dlName == "" {
		dlName = fmt.Sprintf("%s-%d.csv", job.Kind, job.ID)
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitizeFilename(dlName)))
	http.ServeFile(w, r, path)
}

func (s *Server) runExportJob(job store.ExportJob, params map[string]any) {
	ctx := context.Background()
	if err := s.st.StartExportJob(ctx, job.ID); err != nil {
		log.Printf("导出任务 %d 启动失败: %v", job.ID, err)
		return
	}
	if err := os.MkdirAll(s.cfg.ExportDir, 0o755); err != nil {
		_ = s.st.FinishExportJob(ctx, job.ID, "", "", "创建导出目录失败")
		return
	}
	tmp, err := os.CreateTemp(s.cfg.ExportDir, ".job-*.csv")
	if err != nil {
		_ = s.st.FinishExportJob(ctx, job.ID, "", "", "创建临时文件失败")
		return
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	q := make(map[string]string, len(params))
	for k, v := range params {
		if v == nil {
			continue
		}
		q[k] = fmt.Sprint(v)
	}
	url := "/api/v1/export/" + job.Kind
	req := httptest.NewRequest(http.MethodGet, url, nil).WithContext(ctx)
	query := req.URL.Query()
	for k, v := range q {
		query.Set(k, v)
	}
	req.URL.RawQuery = query.Encode()
	fw := &fileResponse{f: tmp, header: make(http.Header)}
	switch job.Kind {
	case "top":
		s.handleExportTop(fw, req)
	case "sessions":
		s.handleExportSessions(fw, req)
	case "dns":
		s.handleExportDNS(fw, req)
	case "domain-intel":
		s.handleExportDomainIntel(fw, req)
	case "traffic":
		s.handleExportTraffic(fw, req)
	case "devices":
		s.handleExportDevices(fw, req)
	}
	if fw.status == 0 {
		fw.status = http.StatusOK
	}
	if fw.status != http.StatusOK {
		_ = s.st.FinishExportJob(ctx, job.ID, "", "", fmt.Sprintf("导出失败：HTTP %d", fw.status))
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = s.st.FinishExportJob(ctx, job.ID, "", "", "写入导出文件失败")
		return
	}
	dst := filepath.Join(s.cfg.ExportDir, fmt.Sprintf("job-%d.csv", job.ID))
	if err := os.Rename(tmpName, dst); err != nil {
		_ = s.st.FinishExportJob(ctx, job.ID, "", "", "保存导出文件失败")
		return
	}
	name := ""
	if cd := fw.header.Get("Content-Disposition"); cd != "" {
		if i := strings.Index(cd, `filename="`); i >= 0 {
			name = strings.TrimSuffix(cd[i+len(`filename="`):], `"`)
		}
	}
	_ = s.st.FinishExportJob(ctx, job.ID, name, dst, "")
}
