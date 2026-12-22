<script setup lang="ts">
import KpiCard from "@/components/KpiCard/index.vue";

defineOptions({ name: "PageInsight" });

export interface InsightItem {
  label: string;
  value: string;
  hint?: string;
  color?: string;
}

withDefaults(
  defineProps<{
    items?: InsightItem[];
  }>(),
  { items: () => [] }
);
</script>

<template>
  <!-- 洞察块与 KPI 磁贴共用同一套外观：同尺寸、同间距、数值同色，避免两处风格分叉 -->
  <div v-if="items.length" class="kpi-grid">
    <KpiCard
      v-for="item in items"
      :key="item.label"
      :label="item.label"
      :value="item.value"
      :hint="item.hint"
      :color="item.color"
    />
  </div>
</template>
