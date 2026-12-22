<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";

import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import QueryForm from "@/components/QueryForm/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import {
  getDevices,
  getOverview,
  getTop,
  getTrafficIntel,
  type DeviceRow,
  type OverviewResult,
  type TopRow
} from "@/api/applog";
import { useChartTheme } from "@/utils/chartTheme";
import {
  formatAxisTime,
  formatBytes,
  formatNumber,
  formatRate,
  resolveTimeRange,
  type TimePreset,
  defaultRange,
  defaultPresetId
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab, profileKeyOfDim, profileKindOfDim } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "Dashboard" });

const router = useRouter();
const loading = ref(false);
const devicesLoading = ref(false);
const devices = ref<DeviceRow[]>([]);
const sender = ref("");
const preset = ref<TimePreset>(defaultPresetId.value);
const range = ref(defaultRange());
const data = ref<OverviewResult | null>(null);
const policyRisk = ref({ total: 0, deny: 0, enforce: 0, dryrun: 0 });
const rankRows = ref<{
  apps: TopRow[];
  domains: TopRow[];
  peers: TopRow[];
  devs: TopRow[];
  protos: TopRow[];
}>({ apps: [], domains: [], peers: [], devs: [], protos: [] });
const {
  palette: chartPalette,
  text: chartText,
  splitLine: chartSplit,
  surface: chartSurface,
  onColor: chartOnColor,
  tooltip: chartTooltip,
  legend: chartLegend,
  semantic: chartSemantic
} = useChartTheme();

const senders = computed(() =>
  (devices.value || []).map(item => ({
    label: senderLabel(item.sender),
    value: item.sender
  }))
);

const kpi = computed(() => data.value?.kpi ?? {});
const trend = computed(() => data.value?.trend ?? []);

const peakRate = computed(() =>
  Math.max(Number(kpi.value.peak_in_bps ?? 0), Number(kpi.value.peak_out_bps ?? 0))
);

const intervalSeconds = computed(() => {
  const match = /^(\d+)([smhd])$/.exec(data.value?.interval || "");
  if (match) {
    const unit = { s: 1, m: 60, h: 3600, d: 86400 }[match[2]] ?? 3600;
    return Number(match[1]) * unit;
  }
  const span =
    (new Date(data.value?.to ?? Date.now()).getTime() -
      new Date(data.value?.from ?? Date.now()).getTime()) /
    1000;
  return trend.value.length ? span / trend.value.length : 3600;
});

const sparkSeries = computed(() => {
  const rows = trend.value;
  const perBucketRate = rows.map(
    item =>
      ((Number(item.bytes_in ?? 0) + Number(item.bytes_out ?? 0)) * 8) /
      Math.max(intervalSeconds.value, 1)
  );
  return {
    total: rows.map(item => Number(item.bytes_in ?? 0) + Number(item.bytes_out ?? 0)),
    inbound: rows.map(item => Number(item.bytes_in ?? 0)),
    outbound: rows.map(item => Number(item.bytes_out ?? 0)),
    conns: rows.map(item => Number(item.conns ?? 0)),
    rate: perBucketRate
  };
});

const kpiCards = computed(() => [
  {
    label: "总流量",
    value: formatBytes(kpi.value.bytes_total),
    hint: `${formatNumber(kpi.value.pkts)} 个包 / ${formatNumber(kpi.value.flows)} 条流`,
    values: sparkSeries.value.total,
    color: chartPalette.value[0],
    tone: "pine"
  },
  {
    label: "下行流量",
    value: formatBytes(kpi.value.bytes_in),
    hint: `平均 ${formatRate(kpi.value.avg_in_bps)}`,
    values: sparkSeries.value.inbound,
    color: chartPalette.value[3],
    tone: "rose"
  },
  {
    label: "上行流量",
    value: formatBytes(kpi.value.bytes_out),
    hint: `平均 ${formatRate(kpi.value.avg_out_bps)}`,
    values: sparkSeries.value.outbound,
    color: chartPalette.value[1],
    tone: "foam"
  },
  {
    label: "会话数",
    value: formatNumber(kpi.value.sessions),
    hint: `${formatNumber(kpi.value.devices)} 台设备 / ${formatNumber(kpi.value.apps)} 个应用`,
    values: sparkSeries.value.conns,
    color: chartPalette.value[2],
    tone: "iris"
  },
  {
    label: "峰值速率",
    value: formatRate(peakRate.value),
    hint: `下行 ${formatRate(kpi.value.peak_in_bps)} / 上行 ${formatRate(kpi.value.peak_out_bps)}`,
    values: sparkSeries.value.rate,
    color: chartPalette.value[6],
    tone: "gold"
  }
]);

const samplingDetail = computed(() => {
  const sampling = data.value?.sampling ?? {};
  const entries = Object.entries(sampling).filter(([, value]) => Number(value) > 1);
  return entries.map(([key, value]) => `${key}=${value}`).join("，");
});

const isSampled = computed(() => {
  if (data.value?.sampled) return true;
  const sampling = data.value?.sampling ?? {};
  return Object.entries(sampling).some(
    ([key, value]) => key !== "flow_min_bytes" && Number(value) > 1
  );
});

const trendMode = ref<"line" | "heatmap">("line");
const trendChartWrap = ref<HTMLElement | null>(null);
const trendChartWidth = ref(0);
let chartResizeObserver: ResizeObserver | null = null;
const heatLegendLength = computed(() => Math.max(120, Math.round(trendChartWidth.value / 3)));

function dayLabel(input: string): string {
  const d = new Date(input);
  return `${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

const heatmapOption = computed<EChartsCoreOption>(() => {
  const rows = trend.value;
  const days: string[] = [];
  const index = new Map<string, number>();
  const cells = new Map<string, number>();
  rows.forEach(item => {
    const d = new Date(item.ts);
    const day = dayLabel(item.ts);
    if (!index.has(day)) {
      index.set(day, days.length);
      days.push(day);
    }
    const hour = d.getHours();
    const key = `${day}:${hour}`;
    cells.set(key, (cells.get(key) ?? 0) + Number(item.bytes_in ?? 0) + Number(item.bytes_out ?? 0));
  });
  const data: Array<[number, number, number]> = [];
  let max = 0;
  days.forEach((day, y) => {
    for (let h = 0; h < 24; h++) {
      const v = cells.get(`${day}:${h}`) ?? 0;
      max = Math.max(max, v);
      data.push([h, y, v]);
    }
  });
  return {
    animation: false,
    tooltip: {
      ...chartTooltip.value,
      formatter: (p: any) =>
        `${days[p.value[1]]} ${String(p.value[0]).padStart(2, "0")}:00<br/>${formatBytes(p.value[2])}`
    },
    grid: { left: 56, right: 24, top: 16, bottom: 54 },
    xAxis: {
      type: "category",
      data: Array.from({ length: 24 }, (_, i) => `${i}`),
      splitArea: { show: true },
      axisLabel: { color: chartText.value, fontSize: 10, formatter: (v: string) => `${v}:00` }
    },
    yAxis: {
      type: "category",
      data: days,
      splitArea: { show: true },
      axisLabel: { color: chartText.value, fontSize: 10 }
    },
    visualMap: {
      min: 0,
      max: Math.max(max, 1),
      calculable: false,
      orient: "horizontal",
      right: 0,
      bottom: 0,
      itemWidth: 10,
      itemHeight: heatLegendLength.value,
      textStyle: { fontSize: 10, color: chartText.value },
      inRange: { color: [chartSurface.value, chartPalette.value[4]] }
    },
    series: [
      {
        name: "流量",
        type: "heatmap",
        data,
        label: { show: false },
        itemStyle: { borderColor: chartSurface.value, borderWidth: 2, borderRadius: 2 },
        emphasis: { itemStyle: { shadowBlur: 6, shadowColor: "rgba(0,0,0,.2)" } }
      }
    ]
  };
});

const trendOption = computed<EChartsCoreOption>(() => {
  const rows = trend.value;
  return {
    animation: false,
    color: [chartPalette.value[4], chartPalette.value[1], chartPalette.value[6]],
    tooltip: {
      trigger: "axis",
      ...chartTooltip.value,
      axisPointer: { type: "cross" },
      formatter: (params: any) => {
        const list = Array.isArray(params) ? params : [params];
        const head = list[0] ? formatAxisTime(list[0].axisValue) : "";
        const lines = list.map((item: any) => {
          const value =
            item.seriesName === "连接数"
              ? formatNumber(item.value)
              : formatBytes(item.value);
          return `${item.marker}${item.seriesName}: ${value}`;
        });
        return [head, ...lines].join("<br/>");
      }
    },
    legend: {
      data: ["下行", "上行", "连接数"],
      top: 0,
      left: 0,
      icon: "circle",
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 16,
      textStyle: { fontSize: 12, color: chartText.value }
    },
    grid: { left: 56, right: 56, top: 36, bottom: 28 },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: rows.map(item => item.ts),
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: {
        color: chartText.value,
        fontSize: 11,
        formatter: (value: string) => formatAxisTime(value),
        hideOverlap: true
      }
    },
    yAxis: [
      {
        type: "value",
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } },
        axisLabel: {
          color: chartText.value,
          fontSize: 11,
          formatter: (value: number) => formatBytes(value)
        }
      },
      {
        type: "value",
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { show: false },
        axisLabel: {
          color: chartText.value,
          fontSize: 11,
          formatter: (value: number) => formatNumber(value)
        }
      }
    ],
    dataZoom: [{ type: "inside", start: 0, end: 100 }],
    series: [
      {
        name: "下行",
        type: "line",
        smooth: false,
        showSymbol: rows.length <= 2,
        symbolSize: 5,
        lineStyle: { width: 2 },
        areaStyle: { opacity: 0.08 },
        data: rows.map(item => Number(item.bytes_in ?? 0))
      },
      {
        name: "上行",
        type: "line",
        smooth: false,
        showSymbol: rows.length <= 2,
        symbolSize: 5,
        lineStyle: { width: 2 },
        areaStyle: { opacity: 0.08 },
        data: rows.map(item => Number(item.bytes_out ?? 0))
      },
      {
        name: "连接数",
        type: "line",
        smooth: false,
        showSymbol: rows.length <= 2,
        symbolSize: 5,
        lineStyle: { width: 2 },
        yAxisIndex: 1,
        data: rows.map(item => Number(item.conns ?? 0))
      }
    ]
  };
});

const protocolRows = computed(() => {
  const rows = (data.value?.protocols ?? [])
    .filter(item => Number(item.bytes_total ?? 0) > 0)
    .sort((a, b) => Number(b.bytes_total ?? 0) - Number(a.bytes_total ?? 0));
  const head = rows.slice(0, 6);
  const rest = rows.slice(6).reduce((sum, item) => sum + Number(item.bytes_total ?? 0), 0);
  return rest > 0
    ? [...head, { key: "other", label: "其他", bytes_total: rest }]
    : head;
});

const protocolTotal = computed(() =>
  protocolRows.value.reduce((sum, item) => sum + Number(item.bytes_total ?? 0), 0)
);

const protocolDonut = computed<DonutRow[]>(() => {
  const total = protocolTotal.value || 1;
  const order = [4, 1, 2, 3, 5, 6, 7, 0];
  return protocolRows.value.map((item, index) => {
    const bytes = Number(item.bytes_total ?? 0);
    return {
      name: item.label || item.key,
      value: bytes,
      text: `${formatBytes(bytes)}（${((bytes / total) * 100).toFixed(1)}%）`,
      color: chartPalette.value[order[index % order.length]]
    };
  });
});

async function loadDevices() {
  devicesLoading.value = true;
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  } finally {
    devicesLoading.value = false;
  }
}

async function loadPolicyRisk() {
  try {
    const res = await getTrafficIntel({
      from: range.value.from,
      to: range.value.to,
      sender: sender.value,
      limit: 1
    });
    policyRisk.value = {
      total: Number(res?.total ?? 0),
      deny: Number(res?.deny ?? 0),
      enforce: Number(res?.enforce ?? 0),
      dryrun: Number(res?.dryrun ?? 0)
    };
  } catch {
    policyRisk.value = { total: 0, deny: 0, enforce: 0, dryrun: 0 };
  }
}

// 协议流量构成：可切换应用/协议/域名，圆环最多 10 项，第 11 名起归并成灰色。
const donutDim = ref<"app" | "proto" | "domain">("proto");

function buildDonut(list: Array<{ key?: string; label: string; value: number }>): DonutRow[] {
  const sorted = list.filter(item => item.value > 0).sort((a, b) => b.value - a.value);
  const top = sorted.slice(0, 10);
  const rest = sorted.slice(10);
  const total = sorted.reduce((sum, item) => sum + item.value, 0) || 1;
  const order = [4, 1, 2, 3, 5, 6, 7, 0];
  const rows: DonutRow[] = top.map((item, index) => ({
    key: item.key,
    name: item.label,
    value: item.value,
    text: `${((item.value / total) * 100).toFixed(1)}%`,
    color: chartPalette.value[order[index % order.length]]
  }));
  if (rest.length) {
    const value = rest.reduce((sum, item) => sum + item.value, 0);
    rows.push({
      name: "第 11 名及以后",
      value,
      text: `${((value / total) * 100).toFixed(1)}%`,
      color: chartSemantic.value.muted
    });
  }
  return rows;
}

const donutRows = computed<DonutRow[]>(() => {
  if (donutDim.value === "app") {
    return buildDonut(rankRows.value.apps.map(row => ({
      key: profileKeyOfDim("app", row),
      label: row.label || row.key,
      value: Number(row.bytes_total ?? 0)
    })));
  }
  if (donutDim.value === "domain") {
    return buildDonut(rankRows.value.domains.map(row => ({
      key: profileKeyOfDim("domain", row),
      label: row.label || row.key,
      value: Number(row.bytes_total ?? 0)
    })));
  }
  return buildDonut(protocolRows.value.map(row => ({ label: row.label || row.key, value: Number(row.bytes_total ?? 0) })));
});

const donutTotal = computed(() => donutRows.value.reduce((sum, row) => sum + row.value, 0));

async function loadRankings() {
  const params = {
    metric: "bytes" as const,
    from: range.value.from,
    to: range.value.to,
    sender: sender.value,
    page: 1,
    limit: 11
  };
  try {
    const [apps, domains, peers, devs, protos] = await Promise.all([
      getTop({ ...params, dim: "app" }),
      getTop({ ...params, dim: "domain" }),
      getTop({ ...params, dim: "peer" }),
      getTop({ ...params, dim: "dev" }),
      getTop({ ...params, dim: "proto" })
    ]);
    rankRows.value = {
      apps: apps?.rows ?? [],
      domains: domains?.rows ?? [],
      peers: peers?.rows ?? [],
      devs: devs?.rows ?? [],
      protos: protos?.rows ?? []
    };
  } catch {
    rankRows.value = { apps: [], domains: [], peers: [], devs: [], protos: [] };
  }
}

async function loadOverview() {
  range.value = resolveTimeRange(preset.value, range.value);
  loading.value = true;
  try {
    data.value = await getOverview({
      from: range.value.from,
      to: range.value.to,
      sender: sender.value
    });
    void loadRankings();
    void loadPolicyRisk();
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
}

function handleTimeChange(payload: {
  preset?: TimePreset;
  from: string;
  to: string;
}) {
  preset.value = payload.preset ?? preset.value;
  range.value = { from: payload.from, to: payload.to };
  loadOverview();
}

function handleSenderChange() {
  loadOverview();
}

function refresh() {
  ElMessage.info("正在刷新总览数据");
  loadOverview();
}

onMounted(async () => {
  chartResizeObserver = new ResizeObserver(entries => {
    const width = entries[0]?.contentRect.width ?? 0;
    if (width > 0) trendChartWidth.value = width;
  });
  if (trendChartWrap.value) chartResizeObserver.observe(trendChartWrap.value);
  await Promise.all([loadDevices(), loadOverview()]);
});

onBeforeUnmount(() => {
  chartResizeObserver?.disconnect();
  chartResizeObserver = null;
});

const rankings = computed(() => {
  const entries = [
    {
      title: "Top 应用",
      hint: "按总流量",
      detail: "当前窗口按总流量取前 10 名；点击条目在新标签打开对应画像。",
      dim: "app",
      rows: rankRows.value.apps.length ? rankRows.value.apps : data.value?.top_apps,
      color: chartPalette.value[0]
    },
    {
      title: "Top 域名",
      hint: "按总流量",
      detail: "当前窗口按总流量取前 10 名；点击条目在新标签打开对应画像。",
      dim: "domain",
      rows: rankRows.value.domains.length ? rankRows.value.domains : data.value?.top_domains,
      color: chartPalette.value[3]
    },
    {
      title: "Top 对端",
      hint: "按总流量",
      detail: "当前窗口按总流量取前 10 名；点击条目在新标签打开对应画像。",
      dim: "peer",
      rows: rankRows.value.peers.length ? rankRows.value.peers : data.value?.top_peers,
      color: chartPalette.value[1]
    },
    {
      title: "Top 设备",
      hint: "按总流量",
      detail: "当前窗口按总流量取前 10 名；点击条目在新标签打开对应画像。",
      dim: "dev",
      rows: rankRows.value.devs.length ? rankRows.value.devs : data.value?.top_devs,
      color: chartPalette.value[2]
    }
  ];
  return entries.map(entry => {
    const rows = (entry.rows ?? []).slice(0, 10);
    const max = Math.max(1, ...rows.map(row => Number(row.bytes_total ?? 0)));
    const bars: RankRow[] = rows.map(row => ({
      key: profileKeyOfDim(entry.dim, row) || row.key || row.label,
      label: row.label || row.key || "-",
      value: formatBytes(row.bytes_total),
      pct: (Number(row.bytes_total ?? 0) / max) * 100,
      color: entry.color
    }));
    return { ...entry, rows, max, bars };
  });
});

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (sender.value) query.sender = sender.value;
  return query;
}

function openDimensionProfile(dim: string, key: string) {
  const kind = profileKindOfDim(dim);
  if (kind) openProfileTab(router, kind, key, profileQuery());
}

function onRankSelect(rank: { dim: string }, row: RankRow) {
  openDimensionProfile(rank.dim, row.key);
}

function onDonutSelect(row: DonutRow) {
  if (donutDim.value !== "app" && donutDim.value !== "domain") return;
  if (!row.key) return;
  openDimensionProfile(donutDim.value, row.key);
}

</script>

<template>
  <div class="dashboard-page">
    <PageViewHead>
      <template #actions>
        <router-link v-if="policyRisk.total" to="/traffic-intel" class="policy-pill">
          <span class="policy-dot" :class="{ danger: policyRisk.deny > 0 }" />
          策略命中 {{ formatNumber(policyRisk.total) }}
          <em v-if="policyRisk.deny">· deny {{ formatNumber(policyRisk.deny) }}</em>
        </router-link>
        <span class="live-pill"><span class="live-dot" />数据视图</span>
        <el-button :loading="loading" @click="refresh">刷新</el-button>
      </template>
    </PageViewHead>

    <el-alert
      v-if="isSampled"
      class="sampling-alert"
      type="warning"
      show-icon
      :closable="false"
      title="当前展示为采样数据，非全量"
      :description="`采样参数：${samplingDetail || 'sampled=true'}。请以全量入库数据为准。`"
    />

    <QueryForm :loading="loading" @search="handleTimeChange" @reset="handleTimeChange">
      <el-form-item label="设备">
        <el-select
          v-model="sender"
          class="sender-select"
          clearable
          filterable
          :loading="devicesLoading"
          placeholder="全部设备"
          style="width: 210px"
          @change="handleSenderChange"
        >
          <el-option
            v-for="item in senders"
            :key="item.value"
            :label="item.label"
            :value="item.value"
          />
        </el-select>
      </el-form-item>
    </QueryForm>

    <div v-loading="loading" class="kpi-grid">
      <KpiCard
        v-for="card in kpiCards"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
        :spark="card.values"
        :spark-height="30"
      />
    </div>

    <div class="main-grid">
      <el-card shadow="never" class="panel trend-panel">
        <template #header>
          <ChartHead
            title="流量与连接趋势"
            hint="双轴趋势"
            detail="趋势视图展示下行/上行流量与连接数双轴；热力视图按日期 × 小时聚合流量，颜色越深表示该时段流量越大。"
          >
            <el-segmented
              v-model="trendMode"
              :options="[
                { label: '趋势', value: 'line' },
                { label: '热力', value: 'heatmap' }
              ]"
              size="small"
            />
          </ChartHead>
        </template>
        <div ref="trendChartWrap" class="trend-chart-wrap">
          <ReChart
            :key="trendMode"
            :option="trendMode === 'heatmap' ? heatmapOption : trendOption"
            :loading="loading"
            fill
          />
        </div>
      </el-card>

      <el-card shadow="never" class="panel donut-panel">
        <template #header>
          <ChartHead
            :title="`${donutDim === 'app' ? '应用' : donutDim === 'domain' ? '域名' : '协议'}流量构成`"
            hint="按字节 · Top 10"
            detail="按所选维度和总流量排序，展示 Top 10 占比；第 11 名及以后归入“第 11 名及以后”。点击应用/域名切片或图例在新标签打开对应画像。"
          >
            <el-segmented
              v-model="donutDim"
              :options="[
                { label: '应用', value: 'app' },
                { label: '协议', value: 'proto' },
                { label: '域名', value: 'domain' }
              ]"
              size="small"
            />
          </ChartHead>
        </template>
        <DonutCard
          fill
          :rows="donutRows"
          :center="{ label: '总流量', value: formatBytes(donutTotal) }"
          :height="260"
          @select="onDonutSelect"
        />
      </el-card>
    </div>

    <div class="rank-grid">
      <el-card
        v-for="rank in rankings"
        :key="rank.title"
        shadow="never"
        class="panel rank-card"
      >
        <template #header>
          <ChartHead
            :title="rank.title"
            :hint="rank.hint"
            :detail="rank.detail"
            :dot="rank.color"
          />
        </template>
        <RankBars
          v-if="rank.bars.length"
          :rows="rank.bars"
          :limit="10"
          @select="row => onRankSelect(rank, row)"
        />
        <div v-else class="rank-empty">暂无数据</div>
      </el-card>
    </div>
  </div>
</template>

<style scoped>
.dashboard-page {
  display: flex;
  flex-direction: column;
  gap: var(--viz-block-gap, 12px);
  width: 100%;
  max-width: var(--viz-max);
  padding: var(--viz-pad, 16px);
  margin: 0 auto;
}

.policy-pill {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  height: 26px;
  padding: 0 10px;
  font-size: 11px;
  color: var(--rp-subtle);
  text-decoration: none;
  background: var(--rp-overlay);
  border-radius: 999px;
}

.policy-pill:hover {
  color: var(--rp-text);
}

.policy-pill em {
  font-style: normal;
  color: var(--rp-love);
}

.policy-dot {
  width: 5px;
  height: 5px;
  background: var(--rp-gold);
  border-radius: 999px;
}

.policy-dot.danger {
  background: var(--rp-love);
}

.live-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 26px;
  padding: 0 10px;
  font-size: 11px;
  color: var(--rp-subtle);
  background: var(--rp-overlay);
  border-radius: 999px;
}

.live-dot {
  width: 5px;
  height: 5px;
  background: var(--rp-foam);
  border-radius: 999px;
}

.sampling-alert {
  margin: 0;
}

.sender-select {
  width: 220px;
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

.main-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  align-items: stretch;
}

/* 趋势卡片：body 是 flex-basis:0 的弹性项，需显式撑开再让图表 fill */
.main-grid .trend-panel {
  display: flex;
  flex-direction: column;
}

.main-grid .trend-panel :deep(.el-card__body) {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}

.trend-chart-wrap {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
}

.trend-chart-wrap :deep(.re-chart.is-fill) {
  flex: 1 1 auto;
  height: auto;
  min-height: 240px;
}

.panel {
  min-width: 0;
  border-radius: var(--rp-radius-card);
}

.panel :deep(.el-card__header) {
  min-height: 46px;
  padding: 10px 20px;
}

.panel :deep(.el-card__body) {
  padding: 8px 12px 12px;
}

.rank-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.rank-card {
  display: flex;
  flex-direction: column;
  height: 375px;
}

.rank-card :deep(.el-card__body) {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}

.rank-card :deep(.el-card__body > *) {
  flex: 1 1 auto;
  min-height: 0;
}

@media (width <= 1200px) {
  .kpi-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .main-grid {
    grid-template-columns: 1fr;
  }
}

@media (width <= 768px) {
  .dashboard-page {
    padding: 12px;
  }

  .kpi-grid,
  .rank-grid {
    grid-template-columns: 1fr;
  }

  .sender-select {
    width: 100%;
  }
}
</style>
