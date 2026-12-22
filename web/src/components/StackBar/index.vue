<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";

defineOptions({ name: "StackBar" });

export interface StackSegment {
  label: string;
  value: number;
  /** 精确展示文本。 */
  text: string;
  color?: string;
}

const props = defineProps<{
  segments: StackSegment[];
  height?: number;
}>();

const emit = defineEmits<{ select: [segment: StackSegment] }>();

const { text } = useChartTheme();

function cssVar(name: string, fallback: string): string {
  if (typeof document === "undefined") return fallback;
  const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return value || fallback;
}

function resolveColor(color: string | undefined, index: number): string {
  const fallback = cssVar(`--rp-c${(index % 8) + 1}`, "#4080ff");
  if (!color) return fallback;
  if (!color.startsWith("var(")) return color;
  return cssVar(color.slice(4, -1).trim(), fallback);
}

const total = computed(() => props.segments.reduce((sum, seg) => sum + seg.value, 0) || 1);

const option = computed<EChartsCoreOption>(() => {
  const positive = props.segments.filter(seg => seg.value > 0);
  const shown = props.segments;
  const textOf = new Map(shown.map(seg => [seg.label, seg.value > 0 ? seg.text : "0"]));

  return {
    animationDuration: 620,
    animationDurationUpdate: 420,
    animationEasing: "cubicOut",
    grid: { left: 0, right: 0, top: 4, bottom: 34, containLabel: false },
    xAxis: { type: "value", show: false, max: total.value },
    yAxis: { type: "category", show: false, data: ["all"] },
    legend: {
      show: true,
      type: "scroll",
      orient: "horizontal",
      left: "center",
      bottom: 0,
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 12,
      icon: "roundRect",
      data: shown.map(seg => ({ name: seg.label, icon: "roundRect", itemStyle: { color: resolveColor(seg.color, shown.indexOf(seg)) } })),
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
      formatter: (params: { seriesName: string }) => {
        const seg = shown.find(item => item.label === params.seriesName);
        if (!seg) return "";
        const pct = ((seg.value / total.value) * 100).toFixed(1);
        return `${seg.label}　${seg.text}（${pct}%）`;
      }
    },
    series: positive.map((seg, index) => ({
      type: "bar" as const,
      name: seg.label,
      stack: "total",
      barWidth: props.height ?? 18,
      itemStyle: {
        color: resolveColor(seg.color, props.segments.indexOf(seg)),
        borderRadius:
          index === 0 ? [4, 0, 0, 4] : index === positive.length - 1 ? [0, 4, 4, 0] : 0
      },
      label: { show: false },
      data: [seg.value]
    }))
  };
});

function handleClick(params: unknown) {
  const payload = params as { seriesName?: string };
  const seg = props.segments.find(item => item.label === payload.seriesName);
  if (seg) emit("select", seg);
}
</script>

<template>
  <div class="stack-bar-wrap">
    <ReChart :option="option" :height="`${(height ?? 18) + 48}px`" @chart-click="handleClick" />
  </div>
</template>

<style scoped>
.stack-bar-wrap {
  min-width: 0;
}
</style>
