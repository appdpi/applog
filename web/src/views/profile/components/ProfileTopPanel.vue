<script setup lang="ts">
import { computed, ref, watch } from "vue";
import type { EChartsCoreOption } from "echarts/core";
import ChartHead from "@/components/ChartHead/index.vue";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import type { ProfileRow, ProfileSection } from "@/api/applog";
import { formatMetric } from "../format";
import { sectionLabel } from "../labels";

defineOptions({ name: "ProfileTopPanel" });

const props = withDefaults(
  defineProps<{
    sections: ProfileSection[];
    title?: string;
    hint?: string;
  }>(),
  { title: "Top 10", hint: "横向条形" }
);

const { palette, text, splitLine, tooltip } = useChartTheme();
const selected = ref(0);

watch(
  () => props.sections.length,
  length => {
    if (selected.value >= length) selected.value = 0;
  }
);

const current = computed(() => props.sections[selected.value] ?? props.sections[0]);
const options = computed(() =>
  props.sections.map((section, index) => ({ label: sectionLabel(section), value: index }))
);
const rows = computed(() =>
  (current.value?.rows ?? [])
    .filter(row => !row.other && Number(row.value ?? 0) > 0)
    .sort((a, b) => Number(b.value ?? 0) - Number(a.value ?? 0))
    .slice(0, 10)
);
const directed = computed(() =>
  rows.value.some(row => Number(row.in ?? 0) > 0 || Number(row.out ?? 0) > 0)
);
const downColor = computed(() => palette.value[0]);
const upColor = computed(() => palette.value[3] ?? palette.value[1]);

const option = computed<EChartsCoreOption>(() => {
  const list = rows.value;
  const unit = current.value?.unit;
  const down = list.map(row => {
    const split = Number(row.in ?? 0) + Number(row.out ?? 0);
    // 有方向拆分时按上下行堆叠；无方向的数据（如 DNS 计数）回落到蓝色单条。
    return directed.value && split === 0 ? Number(row.value ?? 0) : Number(row.in ?? 0);
  });
  const up = list.map(row => Number(row.out ?? 0));
  const totals = list.map((row, index) =>
    directed.value ? down[index] + up[index] : Number(row.value ?? 0)
  );
  const label = {
    show: true,
    position: "right" as const,
    color: text.value,
    fontSize: 10,
    formatter: (params: { dataIndex?: number }) =>
      formatMetric(totals[params.dataIndex ?? 0] ?? 0, unit)
  };
  return {
    tooltip: {
      ...tooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: unknown) => {
        const items = Array.isArray(params) ? params : [params];
        const index = (items[0] as { dataIndex?: number } | undefined)?.dataIndex ?? 0;
        const row = list[index];
        if (!row) return "";
        const lines = [`<b>${row.label || "未知"}</b>`];
        if (directed.value) {
          lines.push(`下行：${formatMetric(down[index], unit)}`);
          lines.push(`上行：${formatMetric(up[index], unit)}`);
          lines.push(`合计：${formatMetric(totals[index], unit)}`);
        } else {
          lines.push(`合计：${formatMetric(totals[index], unit)}`);
        }
        if (Number(row.flows ?? 0) > 0) {
          lines.push(`流数：${formatMetric(row.flows, "count")}`);
        }
        return lines.join("<br/>");
      }
    },
    grid: { top: 6, left: 8, right: 78, bottom: 4, containLabel: true },
    xAxis: {
      type: "value",
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } },
      axisLabel: {
        color: text.value,
        fontSize: 10,
        formatter: (value: number) => formatMetric(value, unit),
        hideOverlap: true
      }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: list.map(row => row.label || "未知"),
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: text.value,
        fontSize: 11,
        formatter: (value: string) => (value.length > 20 ? `${value.slice(0, 20)}…` : value)
      }
    },
    series: directed.value
      ? [
          {
            name: "下行",
            type: "bar",
            stack: "flow",
            barMaxWidth: 14,
            itemStyle: { color: downColor.value },
            data: down
          },
          {
            name: "上行",
            type: "bar",
            stack: "flow",
            barMaxWidth: 14,
            itemStyle: { color: upColor.value, borderRadius: [0, 4, 4, 0] },
            label,
            data: up
          }
        ]
      : [
          {
            name: "合计",
            type: "bar",
            barMaxWidth: 14,
            itemStyle: { color: downColor.value, borderRadius: [0, 4, 4, 0] },
            label,
            data: totals
          }
        ]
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
      <div v-if="rows.length && directed" class="bar-legend">
        <span><i :style="{ background: downColor }" />下行</span>
        <span><i :style="{ background: upColor }" />上行</span>
      </div>
      <ReChart v-if="rows.length" :option="option" fill />
      <div v-else class="chart-empty">暂无 Top 数据</div>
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
  flex-direction: column;
}

.bar-legend {
  display: flex;
  flex: none;
  justify-content: flex-end;
  gap: 12px;
  padding-bottom: 2px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.bar-legend i {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 4px;
  border-radius: 2px;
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
