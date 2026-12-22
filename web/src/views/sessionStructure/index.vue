<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import QueryForm from "@/components/QueryForm/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import { getSessionStructure, type SessionStructureResult } from "@/api/applog";
import type { EChartsCoreOption } from "echarts/core";
import {
  formatBytes,
  formatNumber,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useChartTheme } from "@/utils/chartTheme";

defineOptions({ name: "SessionStructure" });

const loading = ref(false);
const range = ref(defaultRange());
const data = ref<SessionStructureResult | null>(null);

const DUR_ORDER = ["unknown", "lt100ms", "lt1s", "lt10s", "lt60s", "lt5m", "gte5m"];
const DUR_LABEL: Record<string, string> = {
  unknown: "未知",
  lt100ms: "<100ms",
  lt1s: "<1s",
  lt10s: "<10s",
  lt60s: "<60s",
  lt5m: "<5m",
  gte5m: "≥5m"
};
const SIZE_ORDER = ["lt1k", "lt10k", "lt100k", "lt1m", "gte1m"];
const SIZE_LABEL: Record<string, string> = {
  lt1k: "<1KB",
  lt10k: "<10KB",
  lt100k: "<100KB",
  lt1m: "<1MB",
  gte1m: "≥1MB"
};

const tempoChartWrap = ref<HTMLElement | null>(null);
const tempoChartWidth = ref(0);
let tempoResizeObserver: ResizeObserver | null = null;
const tempoLegendLength = computed(() => Math.max(120, Math.round(tempoChartWidth.value / 3)));

/** 时长 × 大小联合分布：行=时长桶，列=大小桶，格值=会话数。 */
const tempoHeat = computed<EChartsCoreOption>(() => {
  const cells = data.value?.heat_cells ?? [];
  const lookup = new Map(cells.map(cell => [`${cell.dur_key}|${cell.size_key}`, Number(cell.flows ?? 0)]));
  const points: Array<[number, number, number]> = [];
  let max = 0;
  DUR_ORDER.forEach((dur, y) => {
    SIZE_ORDER.forEach((size, x) => {
      const value = lookup.get(`${dur}|${size}`) ?? 0;
      max = Math.max(max, value);
      points.push([x, y, value]);
    });
  });
  return {
    animation: false,
    grid: { top: 8, left: 8, right: 16, bottom: 46, containLabel: true },
    tooltip: {
      ...tooltip.value,
      formatter: (p: { value?: number[] }) => {
        const dur = DUR_ORDER[p.value?.[1] ?? 0] ?? "";
        const size = SIZE_ORDER[p.value?.[0] ?? 0] ?? "";
        return `${DUR_LABEL[dur] ?? dur} · ${SIZE_LABEL[size] ?? size}<br/>会话 ${formatNumber(Number(p.value?.[2] ?? 0))}`;
      }
    },
    xAxis: {
      type: "category",
      data: SIZE_ORDER.map(key => SIZE_LABEL[key] ?? key),
      splitArea: { show: true },
      axisLabel: { color: text.value, fontSize: 10 },
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: DUR_ORDER.map(key => DUR_LABEL[key] ?? key),
      splitArea: { show: true },
      axisLabel: { color: text.value, fontSize: 10 },
      axisLine: { show: false },
      axisTick: { show: false }
    },
    visualMap: {
      min: 0,
      max: Math.max(max, 1),
      calculable: false,
      orient: "horizontal",
      left: "right",
      right: 12,
      bottom: 4,
      itemWidth: 10,
      itemHeight: tempoLegendLength.value,
      precision: 0,
      text: ["多", "少"],
      textStyle: { color: text.value, fontSize: 10 },
      inRange: { color: [palette.value[0] + "1a", palette.value[0]] }
    },
    series: [
      {
        name: "会话",
        type: "heatmap",
        data: points,
        label: {
          show: true,
          fontSize: 10,
          color: text.value,
          formatter: (p: { value?: number[] }) => (Number(p.value?.[2] ?? 0) > 0 ? formatNumber(Number(p.value?.[2] ?? 0)) : "")
        },
        itemStyle: { borderColor: "transparent", borderWidth: 2, borderRadius: 4 },
        emphasis: { itemStyle: { shadowBlur: 6, shadowColor: "rgba(0,0,0,.2)" } }
      }
    ]
  };
});

const mode = useViewMode("session-structure");
const { palette, semantic, text, splitLine, tooltip } = useChartTheme();

function pct(value: number, total: number): string {
  return total ? `${((value / total) * 100).toFixed(1)}%` : "0.0%";
}

function closeLabel(key: string): string {
  return key === "fin" ? "FIN 正常关闭" : key === "rst" ? "RST 重置" : key === "idle" ? "idle 老化" : "旧数据/未知";
}

function duration(ms?: number): string {
  if (!ms || ms <= 0) return "-";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(1)} s`;
  return `${(ms / 60000).toFixed(1)} min`;
}

/** 结束原因环形：FIN 薄荷绿 / RST 糖果红 / idle 灰 / 未知紫。 */
const closeDonut = computed<DonutRow[]>(() => {
  const rows = data.value?.close_rows ?? [];
  const total = rows.reduce((sum, row) => sum + Number(row.flows ?? 0), 0) || 1;
  return rows.map(row => ({
    name: closeLabel(row.key),
    value: Number(row.flows ?? 0),
    text: `${formatNumber(Number(row.flows ?? 0))}（${((Number(row.flows ?? 0) / total) * 100).toFixed(1)}%）`,
    color:
      row.key === "fin" ? semantic.value.foam : row.key === "rst" ? semantic.value.love : row.key === "idle" ? semantic.value.muted : palette.value[2]
  }));
});

function bucketChart(rows: Array<{ label: string; flows: number; pct: number; bytes: number }>, color: string): EChartsCoreOption {
  return {
    grid: { top: 8, left: 8, right: 16, bottom: 4, containLabel: true },
    tooltip: {
      ...tooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: Array<{ name: string; value: number }>) => {
        const bucket = rows.find(item => item.label === params[0]?.name);
        return `${params[0]?.name ?? ""}<br/>会话 ${formatNumber(Number(params[0]?.value ?? 0))}（${bucket?.pct ?? "0"}%）<br/>流量 ${formatBytes(bucket?.bytes ?? 0)}`;
      }
    },
    xAxis: {
      type: "category",
      data: rows.map(row => row.label),
      axisLabel: { color: text.value, fontSize: 10, interval: 0, rotate: rows.length > 7 ? 24 : 0 },
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false }
    },
    yAxis: {
      type: "value",
      axisLabel: { color: text.value, fontSize: 10, formatter: (value: number) => formatNumber(value) },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } }
    },
    series: [
      {
        type: "bar",
        barWidth: 18,
        itemStyle: { color, borderRadius: [6, 6, 0, 0] },
        data: rows.map(row => Number(row.flows ?? 0))
      }
    ]
  };
}

const durationChart = computed(() => bucketChart(data.value?.duration_rows ?? [], palette.value[4]));
const sizeChart = computed(() => bucketChart(data.value?.size_rows ?? [], palette.value[3]));

const insights = computed<InsightItem[]>(() => {
  const d = data.value;
  if (!d) return [];
  const knownRate = d.flows ? (d.dur_known / d.flows) * 100 : 0;
  return [
    {
      label: "会话数",
      value: formatNumber(d.flows),
      hint: `${formatNumber(d.dur_known)} 条有时长 · ${knownRate.toFixed(1)}%`,
      color: "var(--rp-c1)"
    },
    {
      label: "短会话",
      value: pct(d.short_1s, d.flows),
      hint: `<1s · ${formatNumber(d.short_1s)} 条`,
      color: "var(--rp-c3)",
    },
    {
      label: "长会话",
      value: pct(d.long_60s, d.flows),
      hint: `≥60s · ${formatNumber(d.long_60s)} 条`,
      color: "var(--rp-gold)",
    },
    {
      label: "P95 时长",
      value: duration(d.p95),
      hint: `P50 ${duration(d.p50)} · 按有时长样本`,
      color: "var(--rp-c2)"
    }
  ];
});

async function load() {
  loading.value = true;
  try {
    data.value = await getSessionStructure({
      from: range.value.from,
      to: range.value.to,
      limit: 20
    });
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

function reset(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

watch(
  tempoChartWrap,
  el => {
    tempoResizeObserver?.disconnect();
    tempoResizeObserver = null;
    if (!el) return;
    tempoChartWidth.value = el.clientWidth;
    tempoResizeObserver = new ResizeObserver(entries => {
      const width = entries[0]?.contentRect.width ?? 0;
      if (width > 0) tempoChartWidth.value = width;
    });
    tempoResizeObserver.observe(el);
  },
  { flush: "post" }
);

onMounted(() => {
  load();
});

onBeforeUnmount(() => {
  tempoResizeObserver?.disconnect();
  tempoResizeObserver = null;
});
</script>

<template>
  <div class="session-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="reset" />
    <div v-loading="loading" class="kpi-grid">
      <KpiCard
        v-for="card in insights"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="structure-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="结束原因" hint="TCP 会话" detail="按 TCP 会话的结束原因统计：FIN 正常关闭、RST 重置、idle 老化或旧数据 / 未知。" />
          </template>
          <DonutCard fill :rows="closeDonut" :height="240" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="时长分布" hint="按会话数" detail="按会话时长分桶统计会话数。" />
          </template>
          <ReChart :option="durationChart" :loading="loading" fill />
        </el-card>
      </div>
      <div class="structure-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="大小分布" hint="单会话字节数" detail="按单会话字节数分桶统计会话数。" />
          </template>
          <ReChart :option="sizeChart" :loading="loading" fill />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="时长 × 大小" hint="越深越多" detail="行是时长桶，列是大小桶，格值是会话数；颜色越深表示会话越多。" />
          </template>
          <div ref="tempoChartWrap" class="tempo-chart-wrap">
            <ReChart :option="tempoHeat" :loading="loading" fill />
          </div>
        </el-card>
      </div>

    </template>

    <template v-if="mode === 'table'">

    <div class="structure-grid">
      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="各协议占比" hint="按会话数" detail="按协议统计会话数与流量占比。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable
            :data="data?.protocol_rows ?? []"
            :loading="loading"
            height="100%"
            size="small"
            show-overflow
            empty-text="暂无协议数据"
          >
            <vxe-column field="label" title="协议" width="120" />
            <vxe-column field="flows" title="会话数" width="110" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="pct" title="占比" width="100" align="right">
              <template #default="{ row }">{{ row.pct.toFixed(1) }}%</template>
            </vxe-column>
            <vxe-column field="bytes" title="流量" min-width="120" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>
      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="结束原因" hint="TCP 会话" detail="按 TCP 会话的结束原因统计。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable
            :data="data?.close_rows ?? []"
            :loading="loading"
            height="100%"
            size="small"
            show-overflow
            empty-text="暂无 close_reason 数据（flow 日志可能未开启或仍是旧版本）"
          >
            <vxe-column field="label" title="结束原因" min-width="150">
              <template #default="{ row }">{{ closeLabel(row.key) }}</template>
            </vxe-column>
            <vxe-column field="flows" title="TCP 会话" width="100" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="pct" title="占比" width="90" align="right">
              <template #default="{ row }">{{ row.pct.toFixed(1) }}%</template>
            </vxe-column>
            <vxe-column field="bytes" title="流量" width="120" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>

      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="时长分布" hint="按会话数" detail="按会话时长分桶统计会话数。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable
            :data="data?.duration_rows ?? []"
            :loading="loading"
            height="100%"
            size="small"
            show-overflow
            empty-text="暂无会话数据"
          >
            <vxe-column field="label" title="时长" min-width="130" />
            <vxe-column field="flows" title="会话" width="90" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="pct" title="占比" width="90" align="right">
              <template #default="{ row }">{{ row.pct.toFixed(1) }}%</template>
            </vxe-column>
            <vxe-column field="bytes" title="流量" width="110" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>

      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="大小分布" hint="单会话字节数" detail="按单会话字节数分桶统计会话数。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable
            :data="data?.size_rows ?? []"
            :loading="loading"
            height="100%"
            size="small"
            show-overflow
            empty-text="暂无会话数据"
          >
            <vxe-column field="label" title="单会话大小" min-width="130" />
            <vxe-column field="flows" title="会话" width="90" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="pct" title="占比" width="90" align="right">
              <template #default="{ row }">{{ row.pct.toFixed(1) }}%</template>
            </vxe-column>
            <vxe-column field="bytes" title="流量" width="110" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>
    </div>
    </template>
  </div>
</template>

<style scoped>
.session-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  padding: 16px;
  overflow-y: auto;
  box-sizing: border-box;
}

.data-note {
  padding: 0 2px;
  color: var(--app-text-secondary);
  font-size: 12px;
  line-height: 1.5;
}

.structure-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  flex: none;
}

.panel {
  height: 360px;
  border-radius: var(--rp-radius-card);
}

.panel :deep(.el-card__header) {
  padding: 14px 16px;
  font-size: 13px;
  font-weight: 600;
}

.panel :deep(.el-card__body) {
  height: calc(100% - 42px);
  padding: 0;
}

.table-fill {
  height: 100%;
}

/* 表格形态：四张表统一 432px，卡片定高、表体内部滚动 */
.table-mode .structure-grid .panel {
  height: 432px;
}

.head-scope {
  font-size: 13px;
  font-weight: 600;
  color: var(--rp-subtle);
}

.panel :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

.tempo-chart-wrap {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
}

.tempo-chart-wrap :deep(.re-chart.is-fill) {
  flex: 1 1 auto;
  height: auto;
}

.card-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
  font-size: 13px;
  font-weight: 600;
}

.card-head .muted {
  color: var(--app-text-secondary);
  font-size: 12px;
  font-weight: 400;
}

@media (max-width: 980px) {
  .data-note {
  padding: 0 2px;
  color: var(--app-text-secondary);
  font-size: 12px;
  line-height: 1.5;
}

.structure-grid {
    grid-template-columns: 1fr;
  }
}
</style>
