<script setup lang="ts">
import { computed } from "vue";

defineOptions({ name: "Sparkline" });

const props = withDefaults(
  defineProps<{
    values?: number[];
    color?: string;
    height?: number;
  }>(),
  {
    values: () => [],
    color: "var(--rp-c1)",
    height: 30
  }
);

let seed = 0;
const gradientId = `spark-${++seed}-${Math.random().toString(36).slice(2, 7)}`;

const geometry = computed(() => {
  const values = (props.values ?? []).map(value => Number(value) || 0);
  if (values.length === 0) return { line: "", area: "" };
  const max = Math.max(...values);
  const min = Math.min(...values);
  const span = max - min || 1;
  const points = values.map((value, index) => {
    const x = values.length === 1 ? 50 : (index / (values.length - 1)) * 100;
    const y = 28 - ((value - min) / span) * 24;
    return [Number(x.toFixed(2)), Number(y.toFixed(2))] as const;
  });
  const line = points
    .map(([x, y], index) => `${index === 0 ? "M" : "L"}${x} ${y}`)
    .join(" ");
  return {
    line,
    area: `${line} L100 32 L0 32 Z`
  };
});
</script>

<template>
  <svg
    class="sparkline"
    :viewBox="`0 0 100 32`"
    :style="{ height: `${height}px` }"
    preserveAspectRatio="none"
    aria-hidden="true"
  >
    <defs>
      <linearGradient :id="gradientId" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" :stop-color="color" stop-opacity="0.22" />
        <stop offset="100%" :stop-color="color" stop-opacity="0" />
      </linearGradient>
    </defs>
    <path :d="geometry.area" :fill="`url(#${gradientId})`" />
    <path
      :d="geometry.line"
      fill="none"
      :stroke="color"
      stroke-width="1.6"
      stroke-linecap="round"
      stroke-linejoin="round"
      vector-effect="non-scaling-stroke"
    />
  </svg>
</template>

<style scoped>
.sparkline {
  display: block;
  width: 100%;
  overflow: visible;
}
</style>
