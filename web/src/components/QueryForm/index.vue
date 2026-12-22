<script setup lang="ts">
import { ref } from "vue";
import { Refresh, Search } from "@element-plus/icons-vue";
import TimeRange from "@/components/TimeRange/index.vue";
import {
  presetRange,
  resolveTimeRange,
  type TimePreset,
  defaultRange,
  defaultPresetId
} from "@/utils/time";

defineOptions({ name: "QueryForm" });

const props = withDefaults(
  defineProps<{
    loading?: boolean;
    defaultPreset?: TimePreset;
    showTimeRange?: boolean;
    initialRange?: { from: string; to: string };
  }>(),
  {
    loading: false,
    defaultPreset: undefined,
    showTimeRange: true,
    initialRange: undefined
  }
);

const emit = defineEmits<{
  search: [payload: { from: string; to: string; preset?: TimePreset }];
  reset: [payload: { from: string; to: string; preset?: TimePreset }];
}>();

// 注意：props 默认值在模块加载时求值，defaultPresetId 那时还没拉到配置，
// 所以这里在 setup 内动态解析（调用方显式传入时以传入值为准）。
const fallbackPreset = (): TimePreset => props.defaultPreset ?? defaultPresetId.value;
const preset = ref<TimePreset>(props.initialRange ? "custom" : fallbackPreset());
const range = ref(
  props.initialRange
    ? { from: props.initialRange.from, to: props.initialRange.to }
    : presetRange(fallbackPreset())
);

function handleRange(payload: { preset: TimePreset; from: string; to: string }) {
  range.value = { from: payload.from, to: payload.to };
  preset.value = payload.preset;
  // 快捷档（1h/24h/7d/30d）切换即刻出结果，等效自动点「查询」；
  // 自定义区间需在面板确认后再查，避免拖拽日历时反复请求。其余筛选条件保持不变。
  if (payload.preset !== "custom") {
    range.value = resolveTimeRange(payload.preset, range.value);
    emit("search", { ...range.value, preset: payload.preset });
  }
}

function handleSearch() {
  // 快捷范围每次点击查询都以“现在”为终点重新计算，避免连续查询固定窗口。
  range.value = resolveTimeRange(preset.value, range.value);
  emit("search", { ...range.value, preset: preset.value });
}

function handleReset() {
  preset.value = fallbackPreset();
  range.value = presetRange(preset.value);
  emit("reset", { ...range.value, preset: preset.value });
}
</script>

<template>
  <div class="query-form">
    <el-form class="query-form-body" :inline="true" @submit.prevent>
      <el-form-item v-if="showTimeRange" label="时间范围" label-width="auto" class="time-item">
        <TimeRange
          v-model="preset"
          :default-preset="defaultPreset"
          :initial-range="initialRange"
          @change="handleRange"
        />
      </el-form-item>
      <slot />
      <el-form-item class="action-item">
        <el-button type="primary" :loading="loading" @click="handleSearch">
          <el-icon><Search /></el-icon>
          查询
        </el-button>
        <el-button :disabled="loading" @click="handleReset">
          <el-icon><Refresh /></el-icon>
          重置
        </el-button>
      </el-form-item>
    </el-form>
  </div>
</template>

<style scoped>
.query-form {
  padding: 10px 12px 0;
  margin-bottom: 0;
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: var(--rp-radius-card);
  box-shadow: none;
}

.query-form-body {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
}

.query-form-body :deep(.el-form-item) {
  margin-right: 8px;
  margin-bottom: 8px;
}

.query-form-body :deep(.el-form-item__label) {
  padding-right: 6px;
  font-size: 12px;
  color: var(--rp-subtle);
}

.query-form-body :deep(.el-button) {
  height: 30px;
  padding: 0 10px;
  font-size: 12px;
}

.time-item {
  flex: 0 0 auto;
}

.action-item {
  margin-left: auto;
}

@media (width <= 768px) {
  .action-item {
    margin-left: 0;
  }
}
</style>
