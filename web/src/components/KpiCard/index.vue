<script setup lang="ts">
import Sparkline from "@/components/Sparkline/index.vue";

defineOptions({ name: "KpiCard" });

withDefaults(
  defineProps<{
    label: string;
    value: string;
    hint?: string;
    /** CSS 变量色（DOM 渲染，可直接用 var(--rp-c1)）。 */
    color?: string;
    spark?: number[];
    sparkHeight?: number;
  }>(),
  { color: "var(--rp-c1)", spark: () => [], sparkHeight: 34 }
);
</script>

<template>
  <div class="kpi-card">
    <div class="kpi-head">
      <span class="kpi-dot" :style="{ background: color }" />
      <span class="kpi-label">{{ label }}</span>
    </div>
    <div class="kpi-value" :style="{ color }"><slot name="value">{{ value }}</slot></div>
    <div v-if="spark && spark.length > 1" class="kpi-spark">
      <Sparkline :values="spark" :color="color" :height="sparkHeight" />
    </div>
    <div v-if="$slots.hint || hint" class="kpi-hint"><slot name="hint">{{ hint }}</slot></div>
  </div>
</template>

<style scoped>
.kpi-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  padding: 12px 14px;
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: var(--rp-radius-card);
}

.kpi-head {
  display: flex;
  gap: 6px;
  align-items: center;
  overflow: hidden;
  font-size: 11px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.kpi-dot {
  flex: 0 0 auto;
  width: 5px;
  height: 5px;
  border-radius: 999px;
}

.kpi-value {
  margin-top: 6px;
  overflow: hidden;
  font-size: 22px;
  font-weight: 650;
  line-height: 1.15;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.kpi-spark {
  margin-top: 6px;
}

.kpi-hint {
  margin-top: 3px;
  overflow: hidden;
  font-size: 11px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
