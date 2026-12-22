<script setup lang="ts">
import { computed } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ChartHead from "@/components/ChartHead/index.vue";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import type { ProfileSection } from "@/api/applog";
import { formatMetric } from "../format";

defineOptions({ name: "ProfileScatterPanel" });

const props = withDefaults(
  defineProps<{
    section?: ProfileSection;
    title?: string;
    hint?: string;
  }>(),
  { section: undefined, title: "应用散点", hint: "流量×时长" }
);

const { palette, text, splitLine, tooltip, legendPreset } = useChartTheme();
const scatter = computed(() => props.section?.scatter);
const rows = computed(() =>
  (scatter.value?.rows ?? []).filter(row => row.bytes > 0 && row.duration_ms > 0)
);

const option = computed<EChartsCoreOption>(() => {
  const list = rows.value;
  const maxFlows = Math.max(...list.map(row => row.flows), 1);
  const categories = [...new Set(list.map(row => row.category || "未分类"))];
  return {
    tooltip: {
      ...tooltip.value,
      formatter: (params: unknown) => {
        const p = params as { data?: { row?: (typeof list)[number] } };
        const row = p.data?.row;
        if (!row) return "";
        return [
          `<b>${row.label}</b>`,
          `分类：${row.category || "未分类"}`,
          `流量：${formatMetric(row.bytes, "bytes")}`,
          `会话时长合计：${formatMetric(row.duration_ms, "duration")}`,
          `流数：${formatMetric(row.flows, "count")}`
        ].join("<br/>");
      }
    },
    legend: {
      ...legendPreset(categories.length).value,
      data: categories
    },
    grid: { left: 70, right: 24, top: 40, bottom: 38 },
    xAxis: {
      type: "log",
      name: "流量",
      nameLocation: "middle",
      nameGap: 26,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } },
      axisLabel: {
        color: text.value,
        fontSize: 10,
        formatter: (value: number) => formatMetric(value, "bytes")
      }
    },
    yAxis: {
      type: "log",
      name: "会话时长合计",
      nameLocation: "middle",
      nameGap: 50,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } },
      axisLabel: {
        color: text.value,
        fontSize: 10,
        formatter: (value: number) => formatMetric(value, "duration")
      }
    },
    series: categories.map((category, index) => ({
      type: "scatter",
      name: category,
      data: list
        .filter(row => (row.category || "未分类") === category)
        .map(row => ({
          value: [row.bytes, row.duration_ms, row.flows],
          row,
          itemStyle: { color: palette.value[index % palette.value.length], opacity: 0.86 },
          symbolSize: 8 + Math.sqrt(row.flows / maxFlows) * 26
        }))
    }))
  };
});
</script>

<template>
  <el-card shadow="never" class="panel chart-panel">
    <template #header>
      <ChartHead :title="title" :hint="hint" :detail="section?.detail || section?.hint" />
    </template>
    <div class="chart-body">
      <ReChart v-if="rows.length" :option="option" fill />
      <div v-else class="chart-empty">
        {{ scatter?.total_flows ? "没有 dur_ms > 0 的样本" : "暂无会话时长样本" }}
      </div>
    </div>
    <div v-if="scatter" class="scatter-note">
      时长样本 {{ scatter.duration_flows }} / {{ scatter.total_flows }} 条流（{{
        (scatter.duration_coverage * 100).toFixed(1)
      }}%）；Y 是 flow.dur_ms 合计，不是活跃使用时间。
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
  padding: 10px 12px 8px;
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
  text-align: center;
}

.scatter-note {
  padding-top: 4px;
  font-size: 10.5px;
  line-height: 1.4;
  color: var(--rp-subtle);
}
</style>
