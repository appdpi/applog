<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";

defineOptions({ name: "WaffleGrid" });

export interface WaffleShare {
  id: string;
  label: string;
  count: number;
  /** 精确展示文本，如 "44 (44%)"。 */
  text: string;
  color: string;
}

const props = withDefaults(
  defineProps<{
    shares: WaffleShare[];
    legendLimit?: number;
    /** 方阵边长（px）：10 列等分，控制整块华夫饼的视觉尺寸。 */
    size?: number;
  }>(),
  { legendLimit: 8, size: 267 }
);

const emit = defineEmits<{ select: [share: WaffleShare] }>();

const { text } = useChartTheme();

function cssVar(name: string, fallback: string): string {
  if (typeof document === "undefined") return fallback;
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return value || fallback;
}

function resolveColor(color?: string): string {
  if (!color) return cssVar("--rp-c1", "#4080ff");
  if (!color.startsWith("var(")) return color;
  const name = color.slice(4, -1).trim();
  return cssVar(name, "#4080ff");
}

/**
 * 偏态守卫：主导类别 ≥90% 时整块华夫饼几乎单色（如 NOERROR 96%），
 * 没有信息量。此时隐去主导项，只画剩余类别的构成，并在副标题说明。
 */
const dominant = computed(() => {
  const total = props.shares.reduce((sum, share) => sum + Number(share.count ?? 0), 0);
  if (!total) return null;
  const top = [...props.shares].sort((a, b) => b.count - a.count)[0];
  if (!top) return null;
  const ratio = top.count / total;
  return ratio >= 0.9 ? { share: top, ratio } : null;
});

const shown = computed(() => (dominant.value ? props.shares.filter(s => s !== dominant.value?.share) : props.shares));

/** doona 同款分配：先按份额向下取整，余数给小数部分最大的项；非零份额至少画 1 格。 */
function waffleCells(counts: number[]): number[] {
  const cells = 100;
  const total = counts.reduce((sum, count) => sum + count, 0);
  if (!total) return counts.map(() => 0);
  const exact = counts.map(count => (count / total) * cells);
  const whole = exact.map(Math.floor);
  let left = cells - whole.reduce((sum, count) => sum + count, 0);
  const order = exact
    .map((value, index) => ({ index, rest: value - whole[index] }))
    .sort((a, b) => b.rest - a.rest || a.index - b.index);
  for (const { index } of order) {
    if (!left) break;
    whole[index]++;
    left--;
  }
  for (let index = 0; index < counts.length; index++)
    if (counts[index] > 0 && whole[index] === 0) {
      const largest = whole.indexOf(Math.max(...whole));
      whole[largest]--;
      whole[index] = 1;
    }
  return whole;
}

const cells = computed(() => {
  const counts = waffleCells(shown.value.map(share => share.count));
  return shown.value.flatMap((share, index) => Array.from({ length: counts[index] }, () => share));
});

const option = computed<EChartsCoreOption>(() => {
  const surface = cssVar("--rp-surface", "#ffffff");
  const legendData = shown.value.slice(0, props.legendLimit);
  const textOf = new Map(legendData.map(share => [share.label, share.text]));

  return {
    animation: true,
    animationDuration: 620,
    animationEasing: "cubicOut",
    grid: { left: 0, top: 0, bottom: 34, right: 0 },
    xAxis: { type: "category", show: false, data: Array.from({ length: 10 }, (_, i) => i) },
    yAxis: { type: "category", show: false, inverse: true, data: Array.from({ length: 10 }, (_, i) => i) },
    legend: {
      show: true,
      type: "scroll",
      orient: "horizontal",
      left: "center",
      bottom: 0,
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 10,
      icon: "roundRect",
      data: legendData.map(share => ({
        name: share.label,
        icon: "roundRect",
        itemStyle: { color: resolveColor(share.color) }
      })),
      textStyle: { fontSize: 11, color: text.value },
      formatter: (name: string) => {
        const value = textOf.get(name);
        return value ? `${name}  ${value}` : name;
      }
    },
    tooltip: {
      trigger: "item",
      confine: true,
      backgroundColor: "rgba(29, 33, 41, 0.92)",
      borderWidth: 0,
      textStyle: { color: "#fff", fontSize: 12 },
      formatter: (params: { dataIndex: number }) => {
        const share = cells.value[params.dataIndex];
        return share ? `${share.label}　${share.text}` : "";
      }
    },
    series: [
      {
        type: "heatmap",
        data: cells.value.map((share, index) => ({
          value: [index % 10, Math.floor(index / 10), 1],
          itemStyle: { color: resolveColor(share.color) }
        })),
        itemStyle: { borderColor: surface, borderWidth: 2, borderRadius: 3 },
        emphasis: { disabled: true },
        animationDuration: 620
      },
      {
        // 只为图例提供条目：半径 0 不可见，静默
        type: "pie",
        radius: 0,
        center: ["99%", "99%"],
        silent: true,
        label: { show: false },
        labelLine: { show: false },
        data: legendData.map(share => ({
          name: share.label,
          value: share.count,
          itemStyle: { color: resolveColor(share.color) }
        }))
      }
    ]
  };
});

function handleClick(params: unknown) {
  const payload = params as { componentType?: string; seriesIndex?: number; dataIndex?: number };
  if (payload.componentType !== "series" || payload.seriesIndex !== 0) return;
  const share = cells.value[payload.dataIndex ?? 0];
  if (share) emit("select", share);
}
</script>

<template>
  <div class="waffle">
    <p v-if="dominant" class="skew-note">
      {{ dominant.share.label }} 占 {{ (dominant.ratio * 100).toFixed(1) }}%，已隐去，下图仅示其余类别
    </p>
    <div class="body" :style="{ minHeight: `${size}px` }">
      <div class="canvas" :style="{ width: `min(100%, ${size}px)`, aspectRatio: '1 / 1' }">
        <ReChart :option="option" height="100%" @chart-click="handleClick" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.waffle {
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.skew-note {
  margin: 0 0 8px;
  font-size: 11px;
  line-height: 1.5;
  color: var(--rp-subtle);
}

.body {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  min-height: 0;
}

.canvas {
  flex: 0 0 auto;
  min-width: 0;
}
</style>
