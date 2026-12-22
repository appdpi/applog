<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import { formatBytes, formatNumber } from "@/utils/time";

defineOptions({ name: "RankBars" });

export interface RankRow {
  key: string;
  label: string;
  /** 已格式化的精确值，如 "738 MiB"。 */
  value: string;
  share?: string;
  /** 占 Top1 的百分比 0–100。 */
  pct: number;
  /** 颜色：hex 或 CSS 变量（var(--rp-*)）。 */
  color?: string;
}

const props = withDefaults(
  defineProps<{
    rows: RankRow[];
    limit?: number;
    clickable?: boolean;
    /** 宽卡里分多列排列，避免单列长条。 */
    columns?: number;
  }>(),
  { limit: 10, clickable: true, columns: 1 }
);

const emit = defineEmits<{ select: [row: RankRow] }>();

const { palette, text, splitLine } = useChartTheme();

function cssVar(name: string, fallback: string): string {
  if (typeof document === "undefined") return fallback;
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return value || fallback;
}

/** 把 var(--rp-x) 解析成实际色值：canvas 不认 CSS 变量。 */
function resolveColor(color?: string): string | undefined {
  if (!color) return undefined;
  if (!color.startsWith("var(")) return color;
  const name = color.slice(4, -1).trim();
  const value = cssVar(name, "");
  return value || undefined;
}

/**
 * 条形只在"能比较"时有意义：条目 ≤2 或所有值相同（长条全满）时
 * 退化为事实行，避免满屏等长条的假对比。事实行不是图表，保持 DOM。
 */
const sparse = computed(() => {
  const rows = props.rows;
  if (!rows.length) return false;
  if (rows.length <= 2) return true;
  const values = new Set(rows.map(row => String(row.value)));
  if (values.size <= 2) return true;
  const pcts = rows.map(row => Math.round(Number(row.pct ?? 0)));
  return new Set(pcts).size === 1;
});

const visibleRows = computed(() => props.rows.slice(0, props.limit));

const cols = computed(() => Math.max(1, Math.min(3, props.columns || 1)));

const UNIT_BYTES: Record<string, number> = { B: 1, KiB: 1024, MiB: 1024 ** 2, GiB: 1024 ** 3, TiB: 1024 ** 4, PiB: 1024 ** 5 };

type MetricKind = "bytes" | "count" | "percent";

/**
 * 行上的 value 已经是格式化字符串（"3,018" / "16.68 MiB" / "58.6%"），
 * 这里解析回数值与量纲，用来画真实数值轴——调用方无需额外传 raw。
 */
function parseMetric(row: RankRow): { value: number; kind: MetricKind } | null {
  const matched = /^([\d,.]+)\s*(B|KiB|MiB|GiB|TiB|PiB|%)?$/.exec(String(row.value ?? "").trim());
  if (!matched) return null;
  const num = Number(matched[1].replace(/,/g, ""));
  if (!Number.isFinite(num)) return null;
  const unit = matched[2] ?? "";
  if (unit === "%") return { value: num, kind: "percent" };
  if (unit) return { value: num * (UNIT_BYTES[unit] ?? 1), kind: "bytes" };
  return { value: num, kind: "count" };
}

/** 整组行都能解析且量纲一致时才使用真实数值轴，否则退回 Top1 百分比。 */
const scale = computed<{ kind: MetricKind; values: number[] } | null>(() => {
  const parsed = visibleRows.value.map(parseMetric);
  if (parsed.some(item => !item)) return null;
  const kinds = new Set(parsed.map(item => item!.kind));
  if (kinds.size !== 1) return null;
  return { kind: [...kinds][0] as MetricKind, values: parsed.map(item => item!.value) };
});

function axisText(value: number, kind: MetricKind): string {
  if (kind === "percent") return `${Math.round(value)}%`;
  if (kind === "bytes") return formatBytes(value);
  return formatNumber(value);
}

const chunks = computed(() => {
  const rows = visibleRows.value;
  const n = cols.value;
  if (n === 1) return [rows];
  const per = Math.ceil(rows.length / n);
  return Array.from({ length: n }, (_, i) => rows.slice(i * per, (i + 1) * per));
});

const option = computed<EChartsCoreOption>(() => {
  const labelColor = text.value;
  const n = chunks.value.length;
  const colWPct = 100 / n;

  const grids = chunks.value.map((_, i) => {
    if (n === 1) {
      // 单列铺满整卡片，右侧留足数值标签宽度（如 "10.73 GiB"），避免末位被裁
      return { left: 0, right: scale.value ? 64 : 40, top: 4, bottom: 4, containLabel: true };
    }
    // 每列右侧留出数值标签宽度，否则末列标签会被卡片裁掉
    return { left: `${i * colWPct}%`, width: `${colWPct - 10}%`, top: 4, bottom: 4, containLabel: true };
  });

  const yAxes = chunks.value.map((chunk, i) => ({
    type: "category" as const,
    inverse: true,
    position: "left",
    gridIndex: i,
    data: chunk.map(row => row.label),
    axisTick: { show: false },
    axisLine: { show: false },
    axisLabel: {
      margin: 8,
      color: labelColor,
      fontSize: 12,
      lineHeight: 12,
      formatter: (_value: string, index: number) => {
        const row = chunk[index];
        if (!row) return "";
        return row.label.length > 24 ? `${row.label.slice(0, 24)}…` : row.label;
      }
    },
    splitLine: { show: false }
  }));

  const series = chunks.value.map((chunk, i) => ({
    type: "bar" as const,
    xAxisIndex: i,
    yAxisIndex: i,
    barMaxWidth: 14,
    showBackground: false,
    itemStyle: { borderRadius: 4 },
    label: {
      show: true,
      position: "right" as const,
      distance: 8,
      color: labelColor,
      fontSize: 11,
      formatter: (params: { dataIndex: number }) => chunk[params.dataIndex]?.value ?? ""
    },
    data: chunk.map((row, index) => {
      const color = resolveColor(row.color) ?? palette.value[index % palette.value.length];
      // 能解析出真实数值时用原值，条形长度才是等距可比的
      const parsed = scale.value ? parseMetric(row) : null;
      const value = parsed ? parsed.value : Math.max(0, Math.min(100, Number(row.pct) || 0));
      return { value, itemStyle: { color } };
    })
  }));

  return {
    animationDuration: 620,
    animationDurationUpdate: 420,
    animationEasing: "cubicOut",
    animationEasingUpdate: "cubicOut",
    animationDelay: (idx: number) => idx * 40,
    animationDelayUpdate: (idx: number) => idx * 12,
    tooltip: {
      // axis 触发才会出现贯穿整行的 axisPointer 阴影带
      trigger: "axis",
      axisPointer: { type: "shadow" },
      confine: true,
      backgroundColor: "rgba(29, 33, 41, 0.92)",
      borderWidth: 0,
      textStyle: { color: "#fff", fontSize: 12 },
      formatter: (params: unknown) => {
        const item = (Array.isArray(params) ? params[0] : params) as
          | { seriesIndex?: number; dataIndex?: number }
          | undefined;
        const row = chunks.value[item?.seriesIndex ?? 0]?.[item?.dataIndex ?? 0];
        if (!row) return "";
        return `${row.label}<br/>${row.value}${row.share ? `　${row.share}` : ""}`;
      }
    },
    grid: grids,
    xAxis: chunks.value.map((_, i) => {
      const current = scale.value;
      const maxValue = current ? Math.max(...current.values, 1) * 1.02 : 100;
      return {
        type: "value" as const,
        gridIndex: i,
        min: 0,
        max: maxValue,
        axisLine: { show: false },
        axisTick: { show: false },
        axisLabel: current
          ? {
              show: true,
              color: labelColor,
              fontSize: 10,
              formatter: (value: number) => axisText(value, current.kind),
              hideOverlap: true
            }
          : { show: false },
        splitLine: { show: true, lineStyle: { color: splitLine.value, type: "dashed" } }
      };
    }),
    yAxis: yAxes,
    series
  };
});

function handleClick(params: unknown) {
  if (!props.clickable) return;
  const payload = params as { seriesIndex?: number; dataIndex?: number };
  const chunk = chunks.value[payload.seriesIndex ?? 0];
  const row = chunk?.[payload.dataIndex ?? 0];
  if (row) emit("select", row);
}
</script>

<template>
  <div v-if="!rows.length" class="rank-empty">暂无数据</div>
  <div v-else-if="sparse" class="rank-facts" :style="{ gridTemplateColumns: `repeat(${columns}, minmax(0, 1fr))` }">
    <component
      :is="clickable ? 'button' : 'div'"
      v-for="(row, idx) in visibleRows"
      :key="idx"
      class="rank-fact"
      :type="clickable ? 'button' : undefined"
      @click="clickable && emit('select', row)"
    >
      <span class="l" :title="row.label">{{ row.label }}</span>
      <b class="v">{{ row.value }}</b>
      <span v-if="row.share" class="p">{{ row.share }}</span>
    </component>
  </div>
  <ReChart v-else :option="option" fill height="100%" @chart-click="handleClick" />
</template>

<style scoped>
.rank-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  min-height: 160px;
  color: var(--rp-subtle);
  font-size: 12px;
}

.rank-facts {
  display: grid;
  gap: 6px 16px;
  height: 100%;
  align-content: start;
  overflow-y: auto;
}

.rank-fact {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 2px 12px;
  padding: 6px 2px;
  border: 0;
  background: transparent;
  text-align: left;
  color: inherit;
  font: inherit;
  cursor: default;
}

.rank-fact .l {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  color: var(--app-text-secondary);
}

.rank-fact .v {
  font-size: 13px;
  font-weight: 600;
  color: var(--app-text);
  font-variant-numeric: tabular-nums;
}

.rank-fact .p {
  grid-column: 1 / -1;
  font-size: 11px;
  color: var(--rp-subtle);
}
</style>
