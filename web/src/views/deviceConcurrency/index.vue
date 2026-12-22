<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import { openProfileTab } from "@/utils/profileTarget";
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import type { EChartsCoreOption } from "echarts/core";
import { useChartTheme } from "@/utils/chartTheme";
import { getDeviceConcurrency, type DeviceConcurrencyResult } from "@/api/applog";
import {
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";

defineOptions({ name: "DeviceConcurrency" });

const router = useRouter();
const loading = ref(false);
const range = ref(defaultRange());
const data = ref<DeviceConcurrencyResult | null>(null);
const page = ref(1);
const pageSize = ref(20);
const mode = useViewMode("device-concurrency");
const tableRows = computed(() => {
  const rows = data.value?.rows ?? [];
  const start = (page.value - 1) * pageSize.value;
  return rows.slice(start, start + pageSize.value);
});
const { text: chartText, splitLine: chartSplit, tooltip: chartTooltip, palette } = useChartTheme();

/** P95 并发分布直方图（活跃设备）：X=单设备 P95 并发分档，Y=设备数。 */
const distChart = computed<EChartsCoreOption>(() => {
  const list = (data.value?.rows ?? []).filter(row => Number(row.p95 ?? 0) > 0);
  const edges = [1, 3, 5, 10, 20, 40, 80, 160, 320, Infinity];
  const labels = ["1–3", "3–5", "5–10", "10–20", "20–40", "40–80", "80–160", "160–320", ">320"];
  const counts = new Array(edges.length - 1).fill(0);
  list.forEach(row => {
    const value = Number(row.p95);
    const idx = edges.findIndex((edge, position) => position > 0 && value < edge && value >= edges[position - 1]);
    counts[idx >= 0 ? idx : 0] += 1;
  });
  return {
    grid: { top: 12, left: 12, right: 16, bottom: 30, containLabel: true },
    tooltip: { ...chartTooltip.value, trigger: "axis", axisPointer: { type: "shadow" } },
    xAxis: {
      type: "category",
      data: labels,
      axisLabel: { color: chartText.value, fontSize: 10, interval: 0, hideOverlap: true },
      axisLine: { lineStyle: { color: chartSplit.value } },
      axisTick: { show: false },
      name: "单设备 P95 并发连接数（连接）",
      nameLocation: "middle",
      nameGap: 24,
      nameTextStyle: { color: chartText.value, fontSize: 10 }
    },
    yAxis: {
      type: "value",
      name: "设备数（台）",
      nameLocation: "middle",
      nameGap: 36,
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => formatNumber(value) },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    series: [
      {
        type: "bar",
        barWidth: 22,
        itemStyle: { color: palette.value[0], borderRadius: [6, 6, 0, 0] },
        data: counts
      }
    ]
  };
});

/** 并发画像：p50 / p95 / peak 三档对比，反映"平均低但尖峰高"的设备。 */
const spreadChart = computed<EChartsCoreOption>(() => {
  const rows = (data.value?.rows ?? [])
    .filter(row => Number(row.p95 ?? 0) > 0)
    .sort((a, b) => Number(b.peak ?? 0) - Number(a.peak ?? 0))
    .slice(0, 8)
    .reverse();
  return {
    grid: { top: 32, left: 12, right: 16, bottom: 28, containLabel: true },
    tooltip: { ...chartTooltip.value, trigger: "axis", axisPointer: { type: "shadow" } },
    legend: { top: 0, right: 0, icon: "circle", itemWidth: 8, itemHeight: 8, textStyle: { color: chartText.value, fontSize: 10 } },
    xAxis: {
      type: "log",
      min: 1,
      name: "并发连接数（对数刻度）",
      nameLocation: "middle",
      nameGap: 22,
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      data: rows.map(row => row.dev),
      name: "设备（内网 IP）",
      nameLocation: "end",
      nameGap: 8,
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      axisLine: { lineStyle: { color: chartSplit.value } },
      axisTick: { show: false }
    },
    series: [
      { name: "P50", type: "bar", barMaxWidth: 8, itemStyle: { color: palette.value[1] }, data: rows.map(row => Math.max(1, Math.round(Number(row.p50 ?? 0)))) },
      { name: "P95", type: "bar", barMaxWidth: 8, itemStyle: { color: palette.value[6] }, data: rows.map(row => Math.max(1, Math.round(Number(row.p95 ?? 0)))) },
      { name: "峰值", type: "bar", barMaxWidth: 8, itemStyle: { color: palette.value[3] }, data: rows.map(row => Math.max(1, Number(row.peak ?? 0))) }
    ]
  };
});

function profileQuery(): Record<string, string> {
  return { from: range.value.from, to: range.value.to };
}

function onSpreadClick(params: unknown) {
  const dev = (params as { name?: string })?.name;
  if (dev) openProfileTab(router, "device", dev, profileQuery());
}

function duration(ms?: number): string {
  if (!ms || ms <= 0) return "-";
  const min = Math.round(ms / 60000);
  if (min < 60) return `${min} 分钟`;
  const h = Math.floor(min / 60);
  return `${h} 小时 ${min % 60} 分`;
}

const insights = computed<InsightItem[]>(() => {
  const d = data.value;
  if (!d) return [];
  const activeRate = d.devices ? (d.active_devices / d.devices) * 100 : 0;
  return [
    {
      label: "设备数",
      value: formatNumber(d.devices),
      hint: `${formatNumber(d.total_samples)} 条 ip 快照`,
      color: "var(--rp-c1)"
    },
    {
      label: "活跃设备",
      value: formatNumber(d.active_devices),
      hint: `占 ${activeRate.toFixed(1)}% · conns > 0`,
      color: "var(--rp-foam)",
    },
    {
      label: "活跃并发 P95",
      value: formatNumber(Math.round(d.p95)),
      hint: `全局活跃样本 p50 ${formatNumber(Math.round(d.p50))}`,
      color: "var(--rp-c3)"
    },
    {
      label: "峰值连接数",
      value: formatNumber(d.peak),
      hint: "单设备单快照最大值",
      color: "var(--rp-c4)"
    }
  ];
});

async function load() {
  page.value = 1;
  loading.value = true;
  try {
    data.value = await getDeviceConcurrency({
      from: range.value.from,
      to: range.value.to,
      limit: 200
    });
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
}

function changePage(value: number) {
  page.value = value;
}

function changePageSize(value: number) {
  pageSize.value = value;
  page.value = 1;
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

function reset(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

onMounted(() => {
  load();
});
</script>

<template>
  <div class="concurrency-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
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
      <div class="viz-grid-2">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="P95 并发分布"
              hint="按P95分档"
              detail="横轴是单设备 P95 连接数分档（单位：连接），纵轴是落入该档的设备数（单位：台）；只统计 P95 > 0 的活跃设备。"
            />
          </template>
          <ReChart :option="distChart" :loading="loading" fill />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="并发画像"
              hint="P50/P95/峰值"
              detail="横轴为并发连接数（对数刻度，1、10、100 等刻度便于同时观察个位数和上百连接），纵轴为设备内网 IP；每台设备三根横条分别为 P50、P95 和峰值，横条越长并发越高，峰值明显高于 P50/P95 表示短时突发。"
            />
          </template>
          <ReChart :option="spreadChart" :loading="loading" fill @chart-click="onSpreadClick" />
        </el-card>
      </div>
    </template>

    <el-card shadow="never" class="table-card">
      <template #header>
        <ChartHead
          title="设备并发基线"
          hint="p50/p95 样本"
          detail="数据来自设备 ip 快照的 conns（当前连接数）。conns=0 表示设备当时离线或空闲，不是缺失值；P50/P95 只统计 conns > 0 的活跃样本。表格中「活跃样本 / 样本」= 有连接快照数 / 窗口内全部快照数。"
        />
      </template>
      <div class="table-fill">
        <AppTable
          :data="tableRows"
          :loading="loading"
          height="100%"
          size="small"
          show-overflow
          :row-config="{ isHover: true }"
          empty-text="暂无 ip 快照"
        >
          <vxe-column field="dev" title="内网 IP" min-width="150">
            <template #default="{ row }">
              <ProfileLink kind="device" :object-key="row.dev" :query="profileQuery()">{{ row.dev || "-" }}</ProfileLink>
            </template>
          </vxe-column>
          <vxe-column field="mac" title="MAC" width="150" />
          <vxe-column field="hostname" title="主机名" min-width="150">
            <template #default="{ row }">
              <ProfileLink v-if="row.hostname" kind="device" :object-key="row.dev" :query="profileQuery()">
                {{ row.hostname }}
              </ProfileLink>
              <span v-else>-</span>
            </template>
          </vxe-column>
          <vxe-column field="bridge" title="接口" width="120" />
          <vxe-column field="active_samples" title="活跃样本" width="140" align="right">
            <template #default="{ row }">
              {{ formatNumber(row.active_samples) }} / {{ formatNumber(row.samples) }}
            </template>
          </vxe-column>
          <vxe-column field="p50" title="P50" width="80" align="right">
            <template #default="{ row }">{{ Math.round(row.p50) }}</template>
          </vxe-column>
          <vxe-column field="p95" title="P95" width="80" align="right">
            <template #default="{ row }">{{ Math.round(row.p95) }}</template>
          </vxe-column>
          <vxe-column field="peak" title="峰值" width="90" align="right" />
          <vxe-column field="peak_ratio" title="峰值/P50" width="100" align="right">
            <template #default="{ row }">{{ row.peak_ratio ? `${row.peak_ratio.toFixed(1)}x` : "-" }}</template>
          </vxe-column>
          <vxe-column field="online_ms" title="在线时长" width="110">
            <template #default="{ row }">{{ duration(row.online_ms) }}</template>
          </vxe-column>
          <vxe-column field="last_seen" title="最近样本" width="160">
            <template #default="{ row }">{{ formatTimestamp(row.last_seen) }}</template>
          </vxe-column>
          <template #dock>
            <AppPager
              mode="offset"
              :page="page"
              :page-size="pageSize"
              :total="data?.rows?.length ?? 0"
              :page-sizes="[20, 50, 100]"
              @prev="changePage(page - 1)"
              @next="changePage(page + 1)"
              @page-change="changePage"
              @size-change="changePageSize"
            />
          </template>
        </AppTable>
      </div>
    </el-card>
  </div>
</template>

<style scoped>
.concurrency-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  padding: 16px;
  overflow: hidden;
  box-sizing: border-box;
}



.panel-title {
  font-size: 13px;
  font-weight: 600;
}

.panel-hint {
  font-size: 11px;
  color: var(--rp-subtle);
}

.panel :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

/* 首行两图统一卡片格式：左 P95 分布 / 右并发画像；高度由标准图表卡片规则统一 */
.concurrency-page .viz-grid-2 > .panel {
  display: flex;
  flex-direction: column;
}

.concurrency-page .viz-grid-2 > .panel :deep(.el-card__body) {
  flex: 1;
  min-height: 0;
  max-height: none;
}

.concurrency-page.viz-page .table-card {
  flex: none;
  height: 420px;
}

.table-card {
  flex: 1;
  min-height: 0;
  border-radius: var(--rp-radius-card);
}

.table-card :deep(.el-card__body) {
  height: calc(100% - 54px);
  padding: 0;
}

.table-fill {
  height: 100%;
}

.card-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
  font-size: 14px;
  font-weight: 600;
}

.card-head .muted {
  color: var(--app-text-secondary);
  font-size: 12px;
  font-weight: 400;
}
</style>
