import { computed, ref } from "vue";

/** 时间范围与展示格式化工具。所有请求参数统一 RFC3339（UTC，带 Z）。 */

export type TimePreset = string;

/** 管理端配置的快捷时间范围（数字 + 单位）。 */
export interface QueryPreset {
  n: number;
  u: "minute" | "hour" | "day";
}

export interface PresetOption {
  label: string;
  value: TimePreset;
}

const FALLBACK_PRESETS: QueryPreset[] = [
  { n: 1, u: "hour" },
  { n: 12, u: "hour" },
  { n: 24, u: "hour" },
  { n: 7, u: "day" }
];

/** 全局快捷时间配置：由 /api/v1/query-settings 加载，失败回退默认四项。 */
export const queryPresets = ref<QueryPreset[]>(FALLBACK_PRESETS);

/** 管理员指定的默认快捷维度标识（如 "12h"）。 */
export const queryDefault = ref<string>("");

export function presetId(item: QueryPreset): string {
  const unit = item.u === "minute" ? "m" : item.u === "hour" ? "h" : "d";
  return `${item.n}${unit}`;
}

export function presetLabel(item: QueryPreset): string {
  const unit = item.u === "minute" ? "分钟" : item.u === "hour" ? "小时" : "天";
  return `近 ${item.n} ${unit}`;
}

/** 时间选择器的选项：配置项 + 固定的「自定义」。 */
export const TIME_PRESETS = computed<PresetOption[]>(() => [
  ...queryPresets.value.map(item => ({ label: presetLabel(item), value: presetId(item) })),
  { label: "自定义", value: "custom" }
]);

/** 首次加载默认选中管理员指定的快捷项；未指定或已失效时回退第一条。 */
export const defaultPresetId = computed<TimePreset>(() => {
  const ids = queryPresets.value.map(item => presetId(item));
  if (queryDefault.value && ids.includes(queryDefault.value)) return queryDefault.value;
  return ids[0] ?? "24h";
});

/** 解析 "30m" / "12h" / "7d" 为毫秒；无法解析时按 24 小时。 */
export function presetMs(preset: TimePreset): number {
  const match = /^(\d+)([mhd])$/.exec(preset);
  if (!match) return 24 * 60 * 60 * 1000;
  const unit = match[2] === "m" ? 60_000 : match[2] === "h" ? 3_600_000 : 86_400_000;
  return Number(match[1]) * unit;
}

/** 从后端加载快捷时间配置（main.ts 在挂载前 await）。 */
export async function loadTimePresets(): Promise<void> {
  try {
    const res = await fetch("/api/v1/query-settings", { headers: { Accept: "application/json" } });
    if (!res.ok) return;
    const data = (await res.json()) as { presets?: QueryPreset[]; default?: string };
    if (Array.isArray(data.presets) && data.presets.length) queryPresets.value = data.presets;
    if (typeof data.default === "string") queryDefault.value = data.default;
  } catch {
    // 读取失败时保留默认四项
  }
}

/** 本地 Date -> RFC3339（UTC） */
export function toRFC3339(value: Date | number | string): string {
  const date = value instanceof Date ? value : new Date(value);
  return date.toISOString();
}

/** 按快捷范围生成 from/to（RFC3339） */
export function presetRange(preset: TimePreset): { from: string; to: string } {
  const to = new Date();
  const from = new Date(to.getTime() - presetMs(preset === "custom" ? defaultPresetId.value : preset));
  return { from: toRFC3339(from), to: toRFC3339(to) };
}

/** 页面首次加载使用管理员定义的第一个快捷项。 */
export function defaultRange(): { from: string; to: string } {
  return presetRange(defaultPresetId.value);
}

/** 查询按钮使用：快捷范围以点击查询的时刻为基准重新计算；自定义范围保持固定。 */
export function resolveTimeRange(
  preset: TimePreset,
  range: { from: string; to: string }
): { from: string; to: string } {
  return preset === "custom" ? { ...range } : presetRange(preset);
}

/** 自定义 Date 区间 -> RFC3339；调用方保证两个值都存在 */
export function customRange(from: Date, to: Date): { from: string; to: string } {
  return { from: toRFC3339(from), to: toRFC3339(to) };
}

/** 字节数展示 */
export function formatBytes(value?: number | null): string {
  if (value === null || value === undefined) return "-";
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1);
  const num = n / Math.pow(1024, i);
  return `${num >= 100 || i === 0 ? num.toFixed(0) : num.toFixed(2)} ${units[i]}`;
}

/** 速率展示（bit/s） */
export function formatRate(bps?: number | null): string {
  if (bps === null || bps === undefined) return "-";
  const n = Number(bps);
  if (!Number.isFinite(n) || n <= 0) return "0 bps";
  const units = ["bps", "Kbps", "Mbps", "Gbps", "Tbps"];
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1000)), units.length - 1);
  const num = n / Math.pow(1000, i);
  return `${num >= 100 || i === 0 ? num.toFixed(0) : num.toFixed(2)} ${units[i]}`;
}

/** 整数/小数的易读展示 */
export function formatNumber(value?: number | null): string {
  const n = Number(value ?? 0);
  if (!Number.isFinite(n)) return "0";
  return n.toLocaleString("zh-CN");
}

/** 毫秒时长展示 */
export function formatDuration(ms?: number | null): string {
  const n = Number(ms ?? 0);
  if (!Number.isFinite(n) || n <= 0) return "0 ms";
  if (n < 1000) return `${n.toFixed(0)} ms`;
  if (n < 60_000) return `${(n / 1000).toFixed(2)} s`;
  if (n < 3_600_000) return `${(n / 60_000).toFixed(1)} min`;
  return `${(n / 3_600_000).toFixed(1)} h`;
}

/** unix 秒 / RFC3339 / 毫秒 -> 本地时间字符串 */
export function formatTimestamp(value?: number | string | null): string {
  if (value === null || value === undefined || value === "") return "-";
  let date: Date;
  if (typeof value === "number") {
    date = new Date(value < 1e12 ? value * 1000 : value);
  } else {
    date = new Date(value);
  }
  if (Number.isNaN(date.getTime())) return String(value);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(
    date.getDate()
  )} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(
    date.getSeconds()
  )}`;
}

/** 图表坐标轴时间标签 */
export function formatAxisTime(value: string | number): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return String(value);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours()
  )}:${pad(date.getMinutes())}`;
}
