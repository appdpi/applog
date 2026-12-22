package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/suling/applog/internal/store"
)

const (
	reportMetricTraffic    = "traffic"
	reportMetricExperience = "experience"
	reportMetricPolicy     = "policy"
)

var reportMetricOrder = []string{reportMetricTraffic, reportMetricExperience, reportMetricPolicy}

var reportMetricLabels = map[string]string{
	reportMetricTraffic:    "应用流量",
	reportMetricExperience: "网络体验",
	reportMetricPolicy:     "策略命中",
}

// reportData 是报表格式化所需的查询结果；按指标按需填充。
type reportData struct {
	TopApps    store.TopResult
	Experience store.Experience
	Policy     store.TrafficIntel
}

func allReportMetrics() []string {
	return append([]string(nil), reportMetricOrder...)
}

// normalizeReportMetrics 校验并去重指标，输出固定顺序；空输入沿用旧行为（全部指标）。
func normalizeReportMetrics(raw []string) ([]string, error) {
	selected := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		for _, part := range strings.Split(item, ",") {
			value := strings.ToLower(strings.TrimSpace(part))
			if value == "" {
				continue
			}
			if _, ok := reportMetricLabels[value]; !ok {
				return nil, fmt.Errorf("不支持的报表指标 %q", part)
			}
			selected[value] = struct{}{}
		}
	}
	if len(selected) == 0 {
		return allReportMetrics(), nil
	}
	out := make([]string, 0, len(selected))
	for _, metric := range reportMetricOrder {
		if _, ok := selected[metric]; ok {
			out = append(out, metric)
		}
	}
	return out, nil
}

// parseReportMetricsParams 解析 report_schedules.params 中保存的指标；旧任务的 "{}" 视为全部指标。
func parseReportMetricsParams(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return allReportMetrics(), nil
	}
	var payload struct {
		Metrics []string `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("报表指标参数非法: %w", err)
	}
	return normalizeReportMetrics(payload.Metrics)
}

// parseReportMetricsQuery 解析立即生成接口的逗号分隔指标参数。
func parseReportMetricsQuery(raw string) ([]string, error) {
	return normalizeReportMetrics([]string{raw})
}

func reportMetricNames(metrics []string) []string {
	out := make([]string, 0, len(metrics))
	for _, metric := range metrics {
		if label, ok := reportMetricLabels[metric]; ok {
			out = append(out, label)
		} else {
			out = append(out, metric)
		}
	}
	return out
}

// formatReportMarkdown 输出 Markdown 报表；所有明细区使用 Markdown 表格。
func formatReportMarkdown(name string, from, to, generated time.Time, metrics []string, data reportData) string {
	var b strings.Builder
	b.WriteString("# applog 报表\n\n")
	if task := strings.TrimSpace(name); task != "" {
		fmt.Fprintf(&b, "- 任务：%s\n", markdownLine(task))
	}
	fmt.Fprintf(&b, "- 窗口：%s ~ %s（UTC）\n", from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- 生成时间：%s（UTC）\n", generated.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- 指标：%s\n\n", strings.Join(reportMetricNames(metrics), "、"))

	for _, metric := range metrics {
		switch metric {
		case reportMetricTraffic:
			writeTrafficSection(&b, data.TopApps)
		case reportMetricExperience:
			writeExperienceSection(&b, data.Experience)
		case reportMetricPolicy:
			writePolicySection(&b, data.Policy)
		}
	}
	return b.String()
}

func writeTrafficSection(b *strings.Builder, top store.TopResult) {
	b.WriteString("## 应用流量\n\n")
	fmt.Fprintf(b, "- 应用总数：%d\n\n", top.Total)
	b.WriteString("| 排名 | 应用 | 流量（bytes） | 流数 |\n")
	b.WriteString("| ---: | --- | ---: | ---: |\n")
	for i, row := range top.Rows {
		fmt.Fprintf(b, "| %d | %s | %d | %d |\n", i+1, markdownCell(row.Label), row.BytesTotal, row.Flows)
	}
	if len(top.Rows) == 0 {
		b.WriteString("\n当前窗口无应用流量记录。\n")
	}
	b.WriteString("\n")
}

func writeExperienceSection(b *strings.Builder, exp store.Experience) {
	b.WriteString("## 网络体验\n\n")
	fmt.Fprintf(b, "- RTT p95：%.1f ms\n", float64(exp.RTTP95)/1000)
	fmt.Fprintf(b, "- 重传率：%.2f%%\n\n", exp.RetransRate*100)
	b.WriteString("| 排名 | 应用 | RTT p95（ms） | 重传率 | 流数 |\n")
	b.WriteString("| ---: | --- | ---: | ---: | ---: |\n")
	for i, row := range exp.Rows {
		fmt.Fprintf(b, "| %d | %s | %.1f | %.2f%% | %d |\n",
			i+1, markdownCell(row.Label), float64(row.RTTP95)/1000, row.RetransRate*100, row.Flows)
	}
	if len(exp.Rows) == 0 {
		b.WriteString("\n当前窗口无应用体验记录。\n")
	}
	b.WriteString("\n")
}

func writePolicySection(b *strings.Builder, policy store.TrafficIntel) {
	b.WriteString("## 策略命中\n\n")
	fmt.Fprintf(b, "- 命中次数：%d\n", policy.Total)
	fmt.Fprintf(b, "- 涉及设备：%d\n", policy.Devices)
	fmt.Fprintf(b, "- 匹配策略：%d\n", policy.Policies)
	fmt.Fprintf(b, "- dryrun：%d\n\n", policy.DryRun)
	b.WriteString("| 排名 | 策略 | 类型 | 模式 | 命中 | 设备 |\n")
	b.WriteString("| ---: | --- | --- | --- | ---: | ---: |\n")
	for i, row := range policy.PoliciesRows {
		label := row.RuleDesc
		if strings.TrimSpace(label) == "" {
			label = row.App
		}
		if strings.TrimSpace(label) == "" {
			label = "策略 #" + strconv.FormatInt(row.PolicyID, 10)
		}
		fmt.Fprintf(b, "| %d | %s | %s | %s | %d | %d |\n",
			i+1, markdownCell(label), markdownCell(row.Kind), markdownCell(row.Mode), row.Hits, row.Devices)
	}
	if len(policy.PoliciesRows) == 0 {
		b.WriteString("\n当前窗口无策略命中记录。\n")
	}
	b.WriteString("\n")
}

func markdownLine(value string) string {
	value = strings.ReplaceAll(value, "\r\n", " ")
	return strings.ReplaceAll(value, "\n", " ")
}

func markdownCell(value string) string {
	value = strings.TrimSpace(markdownLine(value))
	value = strings.ReplaceAll(value, "|", "\\|")
	if value == "" {
		return "-"
	}
	return value
}
