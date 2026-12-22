<script setup lang="ts">
import { computed, ref, watch } from "vue";
import ChartHead from "@/components/ChartHead/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import type { ProfileSection } from "@/api/applog";
import { formatMetric } from "../format";
import { sectionLabel } from "../labels";

defineOptions({ name: "ProfileDonutPanel" });

const props = withDefaults(
  defineProps<{
    sections: ProfileSection[];
    title?: string;
    hint?: string;
  }>(),
  { title: "构成比例", hint: "对象合计" }
);

const { palette } = useChartTheme();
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
const rows = computed(() => current.value?.rows ?? []);
const total = computed(() => rows.value.reduce((sum, row) => sum + Number(row.value ?? 0), 0));

const donutRows = computed<DonutRow[]>(() =>
  rows.value.map((row, index) => ({
    name: row.label || "未知",
    value: Number(row.value ?? 0),
    text: total.value > 0 ? `${((row.value / total.value) * 100).toFixed(1)}%` : "",
    color: palette.value[index % palette.value.length]
  }))
);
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
      <DonutCard
        v-if="donutRows.length"
        fill
        :rows="donutRows"
        :center="{ label: '对象合计', value: formatMetric(total, current?.unit) }"
        :height="300"
      />
      <div v-else class="chart-empty">暂无构成数据</div>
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
  padding: 8px 12px 12px;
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
