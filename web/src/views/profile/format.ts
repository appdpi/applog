import { formatBytes, formatDuration, formatNumber, formatRate } from "@/utils/time";

/** 画像聚合的统一单位格式化；后端 unit 与这些取值一一对应。 */
export function formatMetric(value: number | null | undefined, unit?: string): string {
  const n = Number(value ?? 0);
  if (!Number.isFinite(n)) return "-";
  switch (unit) {
    case "bytes":
      return formatBytes(n);
    case "rate":
      return formatRate(n);
    case "duration":
      return formatDuration(n);
    case "percent":
      return `${n.toFixed(1)}%`;
    case "count":
      return formatNumber(n);
    default:
      return formatNumber(n);
  }
}
