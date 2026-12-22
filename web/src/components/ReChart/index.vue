<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import echarts from "@/plugins/echarts";
import type { EChartsCoreOption } from "echarts/core";

defineOptions({ name: "ReChart" });

const emit = defineEmits<{ chartClick: [params: unknown] }>();

const props = withDefaults(
  defineProps<{
    option: EChartsCoreOption;
    height?: string;
    loading?: boolean;
    /** 撑满父容器（卡片高度由栅格或 flex 决定时用）。 */
    fill?: boolean;
    /** 切换口径导致系列数量减少时，移除多余旧系列。 */
    replaceMerge?: boolean;
  }>(),
  {
    height: "320px",
    loading: false,
    fill: false,
    replaceMerge: false
  }
);

const chartRef = ref<HTMLDivElement>();
const chart = shallowRef<ReturnType<typeof echarts.init> | null>(null);
let observer: ResizeObserver | null = null;

function render() {
  if (!chart.value) return;
  // notMerge=false：数据变化走更新过渡（时间维度/筛选切换），首屏仍有入场动画。
  chart.value.setOption(
    {
      animationDuration: 620,
      animationDurationUpdate: 420,
      animationEasing: "cubicOut",
      animationEasingUpdate: "cubicOut",
      ...(props.option ?? {})
    },
    props.replaceMerge
      ? { notMerge: false, lazyUpdate: false, replaceMerge: ["series"] }
      : { notMerge: false, lazyUpdate: false }
  );
}

function syncLoading() {
  if (!chart.value) return;
  if (props.loading) chart.value.showLoading("default", { text: "加载中..." });
  else chart.value.hideLoading();
}

onMounted(() => {
  if (!chartRef.value) return;
  chart.value = echarts.init(chartRef.value);
  // 图表元素点击统一从这里转发，供环形/热力图等做下钻。
  chart.value.on("click", (params: unknown) => emit("chartClick", params));
  render();
  syncLoading();
  observer = new ResizeObserver(() => chart.value?.resize());
  observer.observe(chartRef.value);
});

watch(
  () => props.option,
  () => render(),
  { deep: true }
);

watch(
  () => props.loading,
  () => syncLoading()
);

onBeforeUnmount(() => {
  observer?.disconnect();
  observer = null;
  chart.value?.dispose();
  chart.value = null;
});
</script>

<template>
  <div ref="chartRef" class="re-chart" :class="{ 'is-fill': fill }" :style="{ height: fill ? '100%' : height }"></div>
</template>

<style scoped>
.re-chart {
  width: 100%;
}

.re-chart.is-fill {
  flex: 1;
  min-height: 180px;
}
</style>
