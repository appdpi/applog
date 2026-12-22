package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/suling/applog/internal/store"
)

func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	c := claimsFrom(r)
	rows, err := s.st.ListReports(r.Context(), c.Sub, c.Role == "admin")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "查询报表任务失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

func (s *Server) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string   `json:"name"`
		IntervalHours int      `json:"interval_hours"`
		Webhook       string   `json:"webhook"`
		Metrics       []string `json:"metrics"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "名称不能为空")
		return
	}
	if req.IntervalHours < 1 {
		req.IntervalHours = 24
	}
	if req.Webhook != "" && !strings.HasPrefix(req.Webhook, "http://") && !strings.HasPrefix(req.Webhook, "https://") {
		writeErr(w, http.StatusBadRequest, "webhook 必须是 http(s) URL")
		return
	}
	metrics, err := normalizeReportMetrics(req.Metrics)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	params, _ := json.Marshal(map[string]any{"metrics": metrics})
	item, err := s.st.CreateReport(r.Context(), claimsFrom(r).Sub, req.Name, "summary", string(params), req.IntervalHours, req.Webhook)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "创建报表任务失败")
		return
	}
	s.audit(r, "report_create", item.Name, "ok", "")
	writeJSON(w, http.StatusCreated, item)
}

// handlePreviewReport 立即生成指定时间范围与指标的 Markdown 报表；只读，不落库。
func (s *Server) handlePreviewReport(w http.ResponseWriter, r *http.Request) {
	from, to, err := parseRange(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	metrics, err := parseReportMetricsQuery(qstr(r, "metrics"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	report, err := s.buildReport(r.Context(), "", metrics, from, to, time.Now().UTC())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "生成报表失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "metrics": metrics, "markdown": report,
	})
}

func (s *Server) handleDeleteReport(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c := claimsFrom(r)
	if err := s.st.DeleteReport(r.Context(), id, c.Sub, c.Role == "admin"); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrReportNotFound) {
			status = http.StatusNotFound
		}
		writeErr(w, status, "删除报表任务失败")
		return
	}
	s.audit(r, "report_delete", strconv.FormatInt(id, 10), "ok", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// StartReportScheduler 每分钟检查到期报表；生成 Markdown 摘要，可选 POST webhook。
func (s *Server) StartReportScheduler(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			due, err := s.st.DueReports(ctx, now.UTC())
			if err != nil {
				log.Printf("报表调度查询失败: %v", err)
				continue
			}
			for _, job := range due {
				nowUTC := now.UTC()
				metrics, metricErr := parseReportMetricsParams(job.Params)
				status := "ok"
				var report string
				if metricErr != nil {
					status = "error"
					report = "生成失败: " + metricErr.Error()
				} else {
					from := nowUTC.Add(-24 * time.Hour)
					report, err = s.buildReport(ctx, job.Name, metrics, from, nowUTC, nowUTC)
					if err != nil {
						status = "error"
						report = "生成失败: " + err.Error()
					} else if job.Webhook != "" {
						if err := postWebhook(ctx, job.Webhook, job.Name, report); err != nil {
							status = "webhook_error"
							report += "\n\nwebhook 失败: " + err.Error()
						}
					}
				}
				if err := s.st.FinishReport(ctx, job.ID, status, report); err != nil {
					log.Printf("报表任务 %d 状态写入失败: %v", job.ID, err)
				}
			}
		}
	}
}

func (s *Server) buildReport(ctx context.Context, name string, metrics []string, from, to, generated time.Time) (string, error) {
	data := reportData{}
	for _, metric := range metrics {
		switch metric {
		case reportMetricTraffic:
			top, err := s.st.Top(ctx, store.TopQuery{Dim: "app", Metric: "bytes", From: from, To: to, Limit: 10})
			if err != nil {
				return "", fmt.Errorf("流量 Top 查询: %w", err)
			}
			data.TopApps = top
		case reportMetricExperience:
			exp, err := s.st.Experience(ctx, store.ExperienceFilter{From: from, To: to, Dim: "app", Limit: 10})
			if err != nil {
				return "", fmt.Errorf("体验查询: %w", err)
			}
			data.Experience = exp
		case reportMetricPolicy:
			policy, err := s.st.TrafficIntel(ctx, store.TrafficIntelFilter{From: from, To: to, Limit: 10})
			if err != nil {
				return "", fmt.Errorf("策略命中查询: %w", err)
			}
			data.Policy = policy
		default:
			return "", fmt.Errorf("不支持的报表指标 %q", metric)
		}
	}
	return formatReportMarkdown(name, from, to, generated, metrics, data), nil
}

func postWebhook(ctx context.Context, url, name, report string) error {
	payload, _ := json.Marshal(map[string]any{
		"name": name, "generated_at": time.Now().UTC(), "markdown": report,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
