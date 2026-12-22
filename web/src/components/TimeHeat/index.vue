<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import { mixHex, useChartTheme } from "@/utils/chartTheme";

defineOptions({ name: "TimeHeat" });

export interface HeatCell {
  x: string;
  y: string;
  value: number;
}

const props = withDefaults(
  defineProps<{
    cells: HeatCell[];
    /** Y 轴标签宽度（设备 IP 较长）。 */
    leftPad?: number;
    height?: number;
    fmt?: (value: number) => string;
  }>(),
  { leftPad: 96, height: 280, fmt: undefined }
);

const emit = defineEmits<{ select: [cell: HeatCell] }>();

const { palette, fg, text, splitLine, surface, tooltip } = useChartTheme();

const xLabels = computed(() => [...new Set(props.cells.map(cell => cell.x))]);
const yLabels = computed(() => [...new Set(props.cells.map(cell => cell.y))]);
const fmt = computed(() => props.fmt ?? (value => `${Math.round(value)}`));

const minMax = computed(() => {
  const values = props.cells.map(cell => cell.value).filter(value => Number.isFinite(value));
  if (!values.length) return { min: 0, max: 1 };
  return { min: 0, max: Math.max(...values, 1) };
});

const option = computed<EChartsCoreOption>(() => {
  const low = mixHex(surface.value, palette.value[0], 0.08);
  const high = mixHex(surface.value, palette.value[0], 0.9);
  return {
    tooltip: {
      ...tooltip.value,
      formatter: (params: { value: [number, number, number] }) => {
        const [xi, yi, value] = params.value;
        return `${yLabels.value[yi]} · ${xLabels.value[xi]}：${fmt.value(value)}`;
      }
    },
    grid: { top: 6, left: props.leftPad, right: 12, bottom: 30, containLabel: false },
    xAxis: {
      type: "category",
      data: xLabels.value,
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false },
      axisLabel: {
        color: text.value,
        fontSize: 10,
        interval: xLabels.value.length > 24 ? Math.ceil(xLabels.value.length / 12) - 1 : 0
      }
    },
    yAxis: {
      type: "category",
      data: yLabels.value,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: text.value, fontSize: 10 }
    },
    visualMap: {
      show: false,
      min: minMax.value.min,
      max: minMax.value.max,
      inRange: { color: [low, high] }
    },
    series: [
      {
        type: "heatmap",
        data: props.cells.map(cell => [
          xLabels.value.indexOf(cell.x),
          yLabels.value.indexOf(cell.y),
          cell.value
        ]),
        itemStyle: { borderColor: surface.value, borderWidth: 2, borderRadius: 2 },
        emphasis: { itemStyle: { borderColor: fg.value, borderWidth: 1 } }
      }
    ]
  };
});

function handleClick(params: unknown) {
  const value = (params as { value?: [number, number, number] }).value;
  if (!value) return;
  const cell = props.cells.find(
    item => xLabels.value.indexOf(item.x) === value[0] && yLabels.value.indexOf(item.y) === value[1]
  );
  if (cell) emit("select", cell);
}
</script>

<template>
  <ReChart :option="option" :height="`${height}px`" @chart-click="handleClick" />
</template>
