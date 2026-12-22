export type ReportMetric = "traffic" | "experience" | "policy";

export interface ReportMetricOption {
  value: ReportMetric;
  label: string;
}

export const REPORT_METRICS: ReportMetricOption[] = [
  { value: "traffic", label: "应用流量" },
  { value: "experience", label: "网络体验" },
  { value: "policy", label: "策略命中" }
];

export const DEFAULT_REPORT_METRICS: ReportMetric[] = REPORT_METRICS.map(item => item.value);

function isReportMetric(value: unknown): value is ReportMetric {
  return typeof value === "string" && REPORT_METRICS.some(item => item.value === value);
}

/** 解析 report_schedules.params 中保存的指标；旧任务的 {} 或空参数表示全部指标。 */
export function parseReportMetrics(params?: string): ReportMetric[] {
  if (!params) return [...DEFAULT_REPORT_METRICS];
  try {
    const parsed = JSON.parse(params) as { metrics?: unknown };
    if (!Array.isArray(parsed.metrics)) return [...DEFAULT_REPORT_METRICS];
    const selected = parsed.metrics.filter(isReportMetric);
    const ordered = REPORT_METRICS.map(item => item.value).filter(value => selected.includes(value));
    return ordered.length ? ordered : [...DEFAULT_REPORT_METRICS];
  } catch {
    return [...DEFAULT_REPORT_METRICS];
  }
}

export function reportMetricLabels(metrics: string[]): string[] {
  return REPORT_METRICS.filter(item => metrics.includes(item.value)).map(item => item.label);
}

export function reportMetricText(params?: string): string {
  return reportMetricLabels(parseReportMetrics(params)).join("、");
}

function safeReportFilename(name: string): string {
  const cleaned = name
    .replace(/[\\/:*?"<>|]/g, "-")
    .replace(/\s+/g, "-")
    .replace(/^-+|-+$/g, "");
  return cleaned || "applog-report";
}

/** 浏览器端导出 Markdown 报表；内容直接使用服务端生成的 Markdown。 */
export function downloadReportMarkdown(name: string, markdown: string): void {
  if (!markdown) return;
  const filename = safeReportFilename(name).replace(/\.md$/i, "") + ".md";
  const blob = new Blob([markdown], { type: "text/markdown;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}
