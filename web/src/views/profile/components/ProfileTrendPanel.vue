<script setup lang="ts">
import { computed, ref, watch } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ChartHead from "@/components/ChartHead/index.vue";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import { formatTimestamp } from "@/utils/time";
import type { ProfileSection } from "@/api/applog";
import { formatMetric } from "../format";
import { trendLabel } from "../labels";

defineOptions({ name: "ProfileTrendPanel" });

const props = withDefaults(
  defineProps<{
    sections: ProfileSection[];
    title?: string;
    hint?: string;
  }>(),
  { title: "流量趋势", hint: "flow 样本" }
);

const { palette, text, splitLine, tooltip, legendPreset } = useChartTheme();
const selected = ref(0);

watch(
  () => props.sections.length,
  length => {
    if (selected.value >= length) selected.value = 0;
  }
);

const current = computed(() => props.sections[selected.value] ?? props.sections[0]);
const options = computed(() =>
  props.sections.map((section, index) => ({ label: trendLabel(section), value: index }))
);
const series = computed(() => current.value?.series ?? []);
const hasPoints = computed(() => series.value.some(item => (item.points?.length ?? 0) > 0));

/** 多条序列按时间戳对齐；切换口径时不会因为桶集合不同而错位。 */
const aligned = computed(() => {
  const stamps = new Map<number, string>();
  series.value.forEach(item => {
    (item.points ?? []).forEach(point => {
      const key = new Date(point.ts).getTime();
      if (Number.isFinite(key) && !stamps.has(key)) stamps.set(key, point.ts);
    });
  });
  const keys = [...stamps.keys()].sort((a, b) => a - b);
  return {
    labels: keys.map(key => formatTimestamp(stamps.get(key)).slice(5, 16)),
    data: series.value.map(item => {
      const byKey = new Map<number, number>();
      (item.points ?? []).forEach(point => {
        const key = new Date(point.ts).getTime();
        if (Number.isFinite(key)) byKey.set(key, Number(point.value ?? 0));
      });
      return keys.map(key => byKey.get(key) ?? 0);
    })
  };
});

const unitOf = (axis: number) =>
  series.value.find(item => (item.axis ?? 0) === axis)?.unit ?? series.value[0]?.unit ?? "count";

const option = computed<EChartsCoreOption>(() => {
  const list = series.value;
  const hasSecond = list.some(item => item.axis === 1);
  const leftUnit = unitOf(0);
  const rightUnit = unitOf(1);
  const legend = legendPreset(list.length).value;
  const percentOnly = list.length > 0 && list.every(item => item.unit === "percent");
  return {
    animation: false,
    color: palette.value,
    tooltip: {
      trigger: "axis",
      ...tooltip.value,
      formatter: (params: unknown) => {
        const rows = Array.isArray(params) ? params : [params];
        const ts = (rows[0] as { axisValue?: string }).axisValue ?? "";
        const lines = rows.map((raw, idx) => {
          const p = raw as { seriesName?: string; marker?: string; value?: number; data?: number };
          const item = list.find(entry => entry.label === p.seriesName) ?? list[idx];
          const value = Number(p.data ?? p.value ?? 0);
          return `${p.marker ?? ""}${p.seriesName ?? item?.label ?? ""}：${formatMetric(value, item?.unit)}`;
        });
        return [ts, ...lines].join("<br/>");
      }
    },
    legend,
    grid: { left: 64, right: hasSecond ? 70 : 24, top: 44, bottom: 34 },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: aligned.value.labels,
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: text.value, fontSize: 11, hideOverlap: true }
    },
    yAxis: [
      {
        type: "value",
        min: percentOnly ? 0 : undefined,
        max: percentOnly ? 100 : undefined,
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } },
        axisLabel: {
          color: text.value,
          fontSize: 11,
          formatter: (value: number) => formatMetric(value, leftUnit)
        }
      },
      ...(hasSecond
        ? [
            {
              type: "value",
              axisLine: { show: false },
              axisTick: { show: false },
              splitLine: { show: false },
              axisLabel: {
                color: text.value,
                fontSize: 11,
                formatter: (value: number) => formatMetric(value, rightUnit)
              }
            }
          ]
        : [])
    ],
    dataZoom: [{ type: "inside", start: 0, end: 100 }],
    series: list.map((item, idx) => ({
      name: item.label,
      type: "line",
      yAxisIndex: item.axis === 1 ? 1 : 0,
      smooth: false,
      showSymbol: false,
      symbolSize: 5,
      lineStyle: { width: 2 },
      areaStyle: item.unit === "bytes" ? { opacity: 0.08 } : undefined,
      data: aligned.value.data[idx]
    }))
  };
});
</script>

<template>
  <el-card shadow="never" class="panel chart-panel">
    <template #header>
      <ChartHead :title="title" :hint="hint" :detail="current?.detail || current?.hint">
        <el-segmented
          v-if="sections.length > 1"
          v-model="selected"
          :options="options"
          size="small"
        />
      </ChartHead>
    </template>
    <div class="chart-body">
      <ReChart v-if="hasPoints" :option="option" fill replace-merge />
      <div v-else class="chart-empty">暂无趋势数据</div>
    </div>
  </el-card>
</template>

<style scoped>
.chart-panel {
  display: flex;
  flex-direction: column;
  height: 400px;
}

.chart-panel :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  padding: 10px 12px 12px;
}

.chart-body {
  display: flex;
  flex: 1;
  min-height: 0;
}

.chart-empty {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--rp-subtle);
}
</style>
