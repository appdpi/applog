<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";

defineOptions({ name: "StripPlot" });

export interface StripPoint {
  /** 数值（毫秒轴等），参与对数分布。 */
  value: number;
  title: string;
  /** CSS 变量色。 */
  color?: string;
}

export interface StripRef {
  value: number;
  label: string;
}

/** 多行条带：每行一条车道（如按上游 DNS 服务器分行）。 */
export interface StripRow {
  label: string;
  points: StripPoint[];
  color?: string;
}

const props = withDefaults(
  defineProps<{
    points?: StripPoint[];
    rows?: StripRow[];
    refs?: StripRef[];
    height?: number;
    /** 每条车道的高度（多行模式）。 */
    rowHeight?: number;
    log?: boolean;
    fmt?: (value: number) => string;
  }>(),
  {
    points: () => [],
    rows: () => [],
    refs: () => [],
    height: 150,
    rowHeight: 30,
    log: true,
    fmt: undefined
  }
);

const emit = defineEmits<{ select: [point: StripPoint] }>();

const PAD = 10;
const container = ref<HTMLDivElement>();
const width = ref(0);
let observer: ResizeObserver | null = null;

onMounted(() => {
  if (!container.value) return;
  observer = new ResizeObserver(entries => {
    width.value = Math.round(entries[0]?.contentRect.width ?? 0);
  });
  observer.observe(container.value);
});

onBeforeUnmount(() => {
  observer?.disconnect();
  observer = null;
});

const defaultFmt = (value: number): string =>
  value >= 1000 ? `${(value / 1000).toFixed(value >= 10000 ? 0 : 1)}k` : `${Math.round(value)}`;

const fmt = computed(() => props.fmt ?? defaultFmt);

const laneList = computed(() =>
  props.rows.length
    ? props.rows.map((row, index) => ({
        label: row.label,
        color: row.color || "var(--rp-c3)",
        points: row.points
      }))
    : props.points.length
      ? [{ label: "", color: "var(--rp-c3)", points: props.points }]
      : []
);

const chartHeight = computed(() =>
  props.rows.length ? laneList.value.length * props.rowHeight + 26 : props.height
);

const domain = computed<[number, number]>(() => {
  const values = [
    ...props.points.map(p => p.value),
    ...props.rows.flatMap(row => row.points.map(p => p.value)),
    ...props.refs.map(r => r.value)
  ].filter(value => Number.isFinite(value) && value > 0);
  if (!values.length) return [1, 10];
  let lo = Math.min(...values);
  let hi = Math.max(...values);
  if (props.log) {
    lo = Math.max(lo / 1.6, 0.1);
    hi = hi * 1.6;
  } else {
    lo = Math.max(0, lo - (hi - lo) * 0.1);
    hi = hi + (hi - Math.max(lo, 0)) * 0.12 + 1e-9;
  }
  if (hi <= lo) hi = lo * 2 + 1;
  return [lo, hi];
});

function x(value: number): number {
  const [lo, hi] = domain.value;
  const w = Math.max(width.value - PAD * 2, 1);
  if (props.log) {
    const t =
      (Math.log10(Math.max(value, 0.1)) - Math.log10(lo)) / (Math.log10(hi) - Math.log10(lo) || 1);
    return PAD + Math.max(0, Math.min(1, t)) * w;
  }
  const t = (value - lo) / (hi - lo || 1);
  return PAD + Math.max(0, Math.min(1, t)) * w;
}

function laneY(index: number): number {
  return props.rows.length ? index * props.rowHeight + props.rowHeight / 2 : props.height / 2;
}
</script>

<template>
  <div ref="container" class="strip-plot" :style="{ height: `${chartHeight}px` }">
    <svg v-if="width > 40" :width="width" :height="chartHeight" class="strip-svg">
      <g v-for="(lane, index) in laneList" :key="index">
        <line
          v-if="rows.length"
          :x1="PAD"
          :x2="width - PAD"
          :y1="laneY(index)"
          :y2="laneY(index)"
          stroke="var(--rp-line)"
          stroke-dasharray="2 4"
        />
        <text v-if="rows.length" x="0" :y="laneY(index) + 3" class="row-label">
          {{ lane.label.length > 18 ? `${lane.label.slice(0, 17)}…` : lane.label }}
        </text>
        <circle
          v-for="(point, pi) in lane.points"
          :key="pi"
          class="strip-dot"
          :cx="x(point.value)"
          :cy="laneY(index)"
          r="4"
          :fill="point.color || lane.color"
          stroke="var(--rp-surface)"
          stroke-width="1.5"
        >
          <title>{{ point.title }}</title>
        </circle>
      </g>
      <line
        v-if="!rows.length"
        :x1="PAD"
        :x2="width - PAD"
        :y1="height / 2"
        :y2="height / 2"
        stroke="var(--rp-line)"
        stroke-dasharray="2 4"
      />
      <text v-if="!rows.length" :x="PAD" :y="height - 4" class="axis-label">{{ fmt(domain[0]) }}</text>
      <text v-if="!rows.length" :x="width - PAD" :y="height - 4" class="axis-label end">{{ fmt(domain[1]) }}</text>
      <g v-for="refLine in refs" :key="refLine.label">
        <line
          :x1="x(refLine.value)"
          :x2="x(refLine.value)"
          y1="8"
          :y2="chartHeight - 14"
          stroke="var(--rp-subtle)"
          stroke-dasharray="3 3"
        />
        <text :x="x(refLine.value)" y="10" text-anchor="middle" class="ref-label">
          {{ refLine.label }}
        </text>
      </g>
    </svg>
  </div>
</template>

<style scoped>
.strip-plot {
  width: 100%;
  min-width: 0;
}

.strip-svg {
  display: block;
}

.axis-label {
  font-size: 10px;
  fill: var(--rp-muted);
}

.axis-label.end {
  text-anchor: end;
}

.row-label {
  font-size: 10.5px;
  fill: var(--rp-subtle);
}

.ref-label {
  font-size: 10px;
  fill: var(--rp-subtle);
}

.strip-dot {
  cursor: pointer;
}

.strip-dot:hover {
  stroke-width: 2.5;
}
</style>
