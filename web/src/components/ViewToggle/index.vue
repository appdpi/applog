<script setup lang="ts">
import { computed } from "vue";
import type { ViewMode } from "./index";

defineOptions({ name: "ViewToggle" });

const props = withDefaults(
  defineProps<{
    modelValue: ViewMode;
    chartLabel?: string;
    tableLabel?: string;
  }>(),
  { chartLabel: "可视化", tableLabel: "详细信息" }
);

const emit = defineEmits<{ "update:modelValue": [value: ViewMode] }>();

const options = computed(() => [
  { label: props.chartLabel, value: "chart" },
  { label: props.tableLabel, value: "table" }
]);

function change(value: string | number | boolean | undefined) {
  if (value === "chart" || value === "table") emit("update:modelValue", value);
}
</script>

<template>
  <el-segmented
    :model-value="modelValue"
    :options="options"
    @change="change($event as ViewMode)"
  />
</template>
