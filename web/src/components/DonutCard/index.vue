<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";

defineOptions({ name: "DonutCard" });

export interface DonutRow {
  /** 对象 key；用于扇区/图例点击后定位画像，合并项可不填。 */
  key?: string;
  name: string;
  value: number;
  /** 图例展示文本，可为数值或占比（如 "738 MiB" / "38.4%"）。 */
  text: string;
  /** 已解析的具体色值（canvas 渲染），来自 useChartTheme().palette。 */
  color: string;
}

const props = withDefaults(
  defineProps<{
    rows: DonutRow[];
    center?: { label?: string; value?: string };
    height?: number;
    /** 撑满卡片剩余高度（卡片被栅格拉高时用）。 */
    fill?: boolean;
  }>(),
  { center: undefined, height: 220, fill: false }
);

const emit = defineEmits<{ select: [row: DonutRow] }>();

const { palette, fg, text, surface, tooltip } = useChartTheme();

const option = computed<EChartsCoreOption>(() => {
  const filled = props.rows.filter(row => row.value > 0);
  const colors =
    filled.length === props.rows.length && props.rows.every(row => row.color)
      ? filled.map(row => row.color)
      : filled.map((row, index) => row.color || palette.value[index % palette.value.length]);
  return {
    tooltip: {
      ...tooltip.value,
      trigger: "item",
      formatter: (params: { name?: string; data?: { text?: string }; percent?: number }) => {
        const text = params.data?.text ?? "";
        const pct = `${params.percent ?? 0}%`;
        return `${params.name ?? ""}　${text}${text.includes("%") ? "" : ` · ${pct}`}`;
      }
    },
    title: props.center
      ? {
          text: props.center.value ?? "",
          subtext: props.center.label ?? "",
          left: "center",
          top: "middle",
          itemGap: 4,
          textStyle: { fontSize: 18, fontWeight: 650, color: fg.value },
          subtextStyle: { fontSize: 10.5, color: text.value }
        }
      : undefined,
    series: [
      {
        type: "pie",
        radius: ["58%", "82%"],
        center: ["50%", "50%"],
        padAngle: 1.5,
        data: filled.map((row, index) => ({
          key: row.key,
          name: row.name,
          value: row.value,
          text: row.text,
          itemStyle: { color: colors[index] }
        })),
        label: { show: false },
        labelLine: { show: false },
        itemStyle: { borderColor: surface.value, borderWidth: 2 },
        emphasis: { scale: true, scaleSize: 3 }
      }
    ]
  };
});

function onChartClick(params: unknown) {
  const p = params as { name?: string; data?: { key?: string; name?: string } };
  const key = p.data?.key;
  const name = p.data?.name ?? p.name;
  const row = key ? props.rows.find(item => item.key === key) : props.rows.find(item => item.name === name);
  if (row) emit("select", row);
}
</script>

<template>
  <div v-if="!rows.length" class="donut-empty" :style="{ height: fill ? '100%' : `${height}px` }">暂无数据</div>
  <div
    v-else
    class="donut-card"
    :class="{ 'is-fill': fill, single: rows.length <= 6 }"
    :style="{ height: fill ? '100%' : `${height}px` }"
  >
    <div class="donut-chart">
      <ReChart :option="option" :fill="fill" :height="`${height}px`" @chart-click="onChartClick" />
    </div>
    <ul v-if="rows.length" class="donut-legend" :class="{ 'many': rows.length > 6 }">
      <li v-for="row in rows" :key="row.key ?? row.name" @click="emit('select', row)">
        <i class="sw" :style="{ background: row.color }" />
        <span :title="row.name">{{ row.name }}</span>
        <b>{{ row.text }}</b>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.viz-anim,
.viz-anim * {
  transition: opacity 0.3s ease, transform 0.3s ease;
}

.donut-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--rp-subtle);
}

.donut-card.is-fill {
  flex: 1;
  min-height: 200px;
}

.donut-card {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: center;
  min-width: 0;
}

.donut-card.single .donut-chart {
  flex: 0 1 55%;
}

.donut-card.single .donut-legend {
  max-width: 38%;
}

.donut-chart {
  flex: 1 1 auto;
  min-width: 0;
  height: 100%;
}

.donut-legend.many {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 10px;
  align-content: center;
  /* 两列排布需要更多横向空间，否则应用名会被取值挤没 */
  max-width: 62%;
}

.donut-legend.many li {
  grid-template-columns: 8px minmax(0, 1fr) auto;
  gap: 6px;
}

.donut-legend.many .sw {
  width: 8px;
  height: 8px;
  border-radius: 2px;
}

.donut-legend.many b {
  white-space: nowrap;
  font-size: 11px;
}

.donut-legend {
  display: flex;
  flex: none;
  flex-direction: column;
  gap: 7px;
  max-width: 46%;
  margin: 0;
  padding: 0;
  font-size: 12px;
  list-style: none;
}

.donut-legend li {
  display: grid;
  grid-template-columns: 12px minmax(0, 1fr) auto;
  gap: 8px;
  align-items: center;
  cursor: pointer;
}

.donut-legend li:hover span {
  color: var(--rp-pine);
}

.donut-legend .sw {
  width: 12px;
  height: 12px;
  border-radius: 4px;
}

.donut-legend span {
  overflow: hidden;
  color: var(--rp-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.donut-legend b {
  font-weight: 500;
  color: var(--rp-subtle);
  font-variant-numeric: tabular-nums;
}
</style>
