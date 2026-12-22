<script setup lang="ts">
import { computed } from "vue";

defineOptions({ name: "RatioMeter" });

const props = withDefaults(
  defineProps<{
    label: string;
    /** 0–100 的百分比值。 */
    value: number;
    /** 已格式化的精确文本，如 "96.6%"。 */
    valueText?: string;
    hint?: string;
    /** 阈值（超过变 warn/err），可只给 warn。 */
    warnAt?: number;
    errAt?: number;
    /** 语义反转：值越低越好时用（如失败率、重复率）。 */
    lowerBetter?: boolean;
    color?: string;
  }>(),
  { valueText: undefined, hint: "", warnAt: undefined, errAt: undefined, lowerBetter: false, color: "var(--rp-pine)" }
);

const tone = computed(() => {
  const v = props.value;
  const bad = (threshold?: number) =>
    threshold != null && (props.lowerBetter ? v >= threshold : v <= threshold);
  if (bad(props.errAt)) return "var(--rp-love)";
  if (bad(props.warnAt)) return "var(--rp-gold)";
  return props.color;
});
</script>

<template>
  <div class="ratio-meter">
    <div class="top">
      <span class="l" :title="label">{{ label }}</span>
      <span class="v" :style="{ color: tone }">{{ valueText ?? `${value.toFixed(1)}%` }}</span>
    </div>
    <div class="track">
      <div class="fill" :style="{ width: `${Math.max(0, Math.min(100, value))}%`, background: tone }" />
    </div>
    <div v-if="hint" class="hint">{{ hint }}</div>
  </div>
</template>

<style scoped>
.ratio-meter {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.ratio-meter .top {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
  font-size: 13px;
}

.ratio-meter .l {
  min-width: 0;
  overflow: hidden;
  color: var(--rp-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ratio-meter .v {
  flex: none;
  font-size: 14px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}

.ratio-meter .track {
  height: 6px;
  overflow: hidden;
  background: var(--rp-hl-high);
  border-radius: 3px;
}

.ratio-meter .fill {
  height: 100%;
  border-radius: 3px;
  transition: width 0.3s ease;
}

.ratio-meter .hint {
  font-size: 11px;
  color: var(--rp-subtle);
}
</style>
