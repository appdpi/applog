<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage, ElMessageBox } from "element-plus";
import { useRoute, useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import FilterSuggestInput from "@/components/FilterSuggestInput/index.vue";
import TimeRange from "@/components/TimeRange/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import DrillDrawer from "@/components/DrillDrawer/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import {
  createExportJob,
  createSavedView,
  exportCSV,
  getAssets,
  getDevices,
  getPeerStructure,
  getTop,
  type AssetRow,
  type DeviceRow,
  type GlobalSearchKind,
  type PeerStructureResult,
  type PeerStructureRow,
  type TopDim,
  type TopMetric,
  type TopRow,
  type TopSortField
} from "@/api/applog";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import {
  formatBytes,
  formatNumber,
  formatRate,
  presetRange,
  resolveTimeRange,
  type TimePreset,
  defaultRange,
  defaultPresetId
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import {
  openProfileTab,
  profileKeyOfDim,
  profileKindOfDim,
  type ProfileKind
} from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "TopRank" });

const router = useRouter();
const route = useRoute();
const queryText = (key: string): string => {
  const value = route.query[key];
  return typeof value === "string" ? value : "";
};
const loading = ref(false);
const devices = ref<DeviceRow[]>([]);
const assets = ref<AssetRow[]>([]);
const rows = ref<TopRow[]>([]);
const peerSummary = ref<PeerStructureResult | null>(null);
const mode = useViewMode("top");
const narrow = useMediaQuery("(max-width: 768px)");
const chartRows = ref<TopRow[]>([]);
/** 包流分布专用：取 Top 50，不影响其余图表沿用的 Top 20 口径。 */
const pktsFlowRows = ref<TopRow[]>([]);
const drawerRow = ref<TopRow | null>(null);
const drawerOpen = ref(false);
/** 当前指标对应的行数值与展示文本；榜单图和表格共用一套口径。 */
function metricValue(row: TopRow): number {
  switch (filters.metric) {
    case "bytes_in":
      return Number(row.bytes_in ?? 0);
    case "bytes_out":
      return Number(row.bytes_out ?? 0);
    case "pkts":
      return Number(row.pkts ?? 0);
    case "flows":
      return Number(row.flows ?? 0);
    default:
      return Number(row.bytes_total ?? 0);
  }
}

function metricText(value: number): string {
  return filters.metric === "pkts" || filters.metric === "flows"
    ? formatNumber(value)
    : formatBytes(value);
}

const metricColor = computed(() => {
  switch (filters.metric) {
    case "bytes_in":
      return "var(--rp-c4)";
    case "bytes_out":
      return "var(--rp-c2)";
    case "pkts":
      return "var(--rp-c3)";
    case "flows":
      return "var(--rp-c5)";
    default:
      return "var(--rp-c1)";
  }
});

const {
  palette: chartPalette, semantic: chartSemantic,
  text: chartText,
  splitLine: chartSplit,
  tooltip: chartTooltip,
  legend: chartLegend
} = useChartTheme();

const rankRows = computed<RankRow[]>(() => {
  const max = Math.max(1, ...chartRows.value.map(row => metricValue(row)));
  return chartRows.value.map(row => {
    const down = Number(row.bytes_in ?? 0);
    const up = Number(row.bytes_out ?? 0);
    const split = down || up ? `↓ ${formatBytes(down)} · ↑ ${formatBytes(up)}` : undefined;
    return {
      key: profileKind.value ? profileKey(row) : row.key,
      label: row.label || row.key,
      value: metricText(metricValue(row)),
      pct: (metricValue(row) / max) * 100,
      share: split,
      color: metricColor.value
    };
  });
});

/**
 * 应用维度「总流量」：同一条形按上行/下行拆成两段，
 * 让「总流量」也能看出方向构成（其余指标保持单色排行）。
 */
const appFlowChart = computed<EChartsCoreOption>(() => {
  const rows = [...chartRows.value]
    .sort((a, b) => metricValue(b) - metricValue(a))
    .slice(0, 8);
  const keys = rows.map(row => profileKey(row));
  const down = rows.map(row => Number(row.bytes_in ?? 0));
  const up = rows.map(row => Number(row.bytes_out ?? 0));
  const totals = rows.map((row, i) => down[i] + up[i]);
  return {
    // 入场动画只沿数值轴（从左到右）生长，且不设行间延迟，
    // 避免出现"从上往下逐条展开"的观感
    animationDuration: 620,
    animationDurationUpdate: 420,
    animationEasing: "cubicOut",
    animationEasingUpdate: "cubicOut",
    grid: { top: 6, left: 8, right: 74, bottom: 4, containLabel: true },
    tooltip: {
      ...chartTooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (items: unknown) => {
        const list = Array.isArray(items) ? items : [items];
        const first = list[0] as { dataIndex?: number } | undefined;
        const index = first?.dataIndex ?? 0;
        const row = rows[index];
        if (!row) return "";
        return [
          `<strong>${row.label || row.key}</strong>`,
          `下行：${formatBytes(down[index])}`,
          `上行：${formatBytes(up[index])}`,
          `合计：${formatBytes(totals[index])}`
        ].join("<br/>");
      }
    },
    xAxis: {
      type: "value",
      axisLabel: {
        color: chartText.value,
        fontSize: 10,
        formatter: (value: number) => formatBytes(value),
        hideOverlap: true
      },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: rows.map(row => row.label || row.key),
      axisTick: { show: false },
      axisLine: { show: false },
      axisLabel: {
        color: chartText.value,
        fontSize: 11,
        formatter: (value: string) => (value.length > 20 ? `${value.slice(0, 20)}…` : value)
      }
    },
    series: [
      {
        name: "下行",
        type: "bar",
        stack: "flow",
        barMaxWidth: 14,
        itemStyle: { color: chartPalette.value[0] },
        data: down.map((value, index) => ({ value, key: keys[index] }))
      },
      {
        name: "上行",
        type: "bar",
        stack: "flow",
        barMaxWidth: 14,
        itemStyle: { color: chartPalette.value[3], borderRadius: [0, 4, 4, 0] },
        label: {
          show: true,
          position: "right",
          fontSize: 10,
          color: chartText.value,
          formatter: (p: { dataIndex?: number }) => formatBytes(totals[p.dataIndex ?? 0] ?? 0)
        },
        data: up.map((value, index) => ({ value, key: keys[index] }))
      }
    ]
  };
});

function profileKeyFromParams(params: unknown): string {
  const data = (Array.isArray(params) ? params[0] : params) as
    | { name?: string; data?: { key?: string } }
    | undefined;
  if (data?.data?.key) return data.data.key;
  const name = data?.name;
  if (!name) return "";
  const row = chartRows.value.find(item => (item.label || item.key) === name);
  return row ? profileKey(row) : "";
}

function onAppFlowClick(params: unknown) {
  const key = profileKeyFromParams(params);
  if (!key) return;
  if (profileKind.value) openProfileTab(router, profileKind.value, key, profileQuery());
}

function onRankSelect(row: RankRow) {
  if (profileKind.value) {
    openProfileTab(router, profileKind.value, row.key, profileQuery());
    return;
  }
  const source = chartRows.value.find(item => item.key === row.key);
  if (source) openRowDrawer(source);
}

function onDonutSelect(row: DonutRow) {
  if (!profileKind.value || !row.key) return;
  openProfileTab(router, profileKind.value, row.key, profileQuery());
}

function onParetoClick(params: unknown) {
  const index = Number((params as { dataIndex?: number })?.dataIndex ?? -1);
  const row = chartRows.value[index];
  if (row && profileKind.value) goProfile(row);
}

function onPktsFlowClick(params: unknown) {
  let key = profileKeyFromParams(params);
  if (!key) {
    // 包流分布取 Top 50，其余图表仍只保留 Top 20；20 名后的点单独兜底查找。
    const data = (Array.isArray(params) ? params[0] : params) as { name?: string } | undefined;
    const row = pktsFlowRows.value.find(item => (item.label || item.key) === data?.name);
    if (row) key = profileKey(row);
  }
  if (key && profileKind.value) openProfileTab(router, profileKind.value, key, profileQuery());
}

const donutRows = computed<DonutRow[]>(() => {
  const top = chartRows.value.slice(0, 10);
  const rest = chartRows.value.slice(10);
  const rows = top.map((row, index) => ({
    key: profileKind.value ? profileKey(row) : undefined,
    name: row.label || row.key,
    value: metricValue(row),
    text: metricText(metricValue(row)),
    color: chartPalette.value[index % chartPalette.value.length]
  }));
  const restValue = rest.reduce((sum, row) => sum + metricValue(row), 0);
  if (restValue > 0) {
    rows.push({ key: undefined, name: "第 11 名及以后", value: restValue, text: metricText(restValue), color: chartSemantic.value.muted });
  }
  return rows;
});

const top20Total = computed(() =>
  chartRows.value.reduce((sum, row) => sum + metricValue(row), 0)
);

const top10Total = computed(() =>
  chartRows.value.slice(0, 10).reduce((sum, row) => sum + metricValue(row), 0)
);

const pktsFlowChart = computed<EChartsCoreOption>(() => ({
  grid: { top: 14, left: 8, right: 16, bottom: 4, containLabel: true },
  tooltip: {
    ...chartTooltip.value,
    formatter: (params: { name?: string; value?: number[] }) =>
      `${params.name ?? ""}<br/>流数 ${formatNumber(Number(params.value?.[0] ?? 0))} · 包数 ${formatNumber(Number(params.value?.[1] ?? 0))}`
  },
  xAxis: {
    type: "log",
    nameTextStyle: { color: chartText.value, fontSize: 10 },
    axisLabel: { color: chartText.value, fontSize: 10 },
    splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } },
    min: 1
  },
  yAxis: {
    type: "log",
    nameTextStyle: { color: chartText.value, fontSize: 10 },
    axisLabel: { color: chartText.value, fontSize: 10 },
    splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } },
    min: 1
  },
  series: [
    {
      type: "scatter",
      symbolSize: 12,
      data: pktsFlowRows.value.slice(0, 50).map((row, index) => ({
        name: row.label || row.key,
        key: profileKey(row),
        value: [Math.max(1, Number(row.flows ?? 0)), Math.max(1, Number(row.pkts ?? 0))],
        itemStyle: { color: chartPalette.value[index % chartPalette.value.length], opacity: 0.85 }
      }))
    }
  ]
}));

/** 帕累托累计曲线：回答"头部有多集中、长尾有多长"，与环形不重复。 */
const paretoChart = computed<EChartsCoreOption>(() => {
  const rows = chartRows.value.slice(0, 20);
  const total = rows.reduce((sum, row) => sum + metricValue(row), 0) || 1;
  let acc = 0;
  const cumulative = rows.map(row => {
    acc += metricValue(row);
    return Number(((acc / total) * 100).toFixed(1));
  });
  return {
    grid: { top: 24, left: 8, right: 16, bottom: 26, containLabel: true },
    tooltip: {
      ...chartTooltip.value,
      trigger: "axis",
      formatter: (params: Array<{ dataIndex: number; value: number; seriesName: string }>) => {
        const idx = params[0]?.dataIndex ?? 0;
        const row = rows[idx];
        return `第 ${idx + 1} 名 ${row?.label || row?.key || ""}<br/>累计占比 ${cumulative[idx] ?? 0}%<br/>本条 ${metricText(metricValue(row))}`;
      }
    },
    legend: { top: 0, right: 0, icon: "circle", itemWidth: 8, itemHeight: 8, textStyle: { color: chartText.value, fontSize: 10 } },
    xAxis: {
      type: "category",
      data: rows.map((_, index) => `${index + 1}`),
      name: "排名",
      nameLocation: "middle",
      nameGap: 22,
      axisLabel: { color: chartText.value, fontSize: 10, hideOverlap: true },
      axisLine: { lineStyle: { color: chartSplit.value } },
      axisTick: { show: false }
    },
    yAxis: [
      {
        type: "value",
        min: 0,
        max: 100,
        name: "累计 %",
        axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => `${value}%` },
        splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
      },
      {
        type: "log",
        min: Math.max(1, Math.min(...rows.map(row => metricValue(row) || 1))),
        axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => metricText(value) },
        splitLine: { show: false }
      }
    ],
    series: [
      {
        name: "单条贡献",
        type: "bar",
        yAxisIndex: 1,
        barWidth: 12,
        itemStyle: { color: chartPalette.value[4], borderRadius: [4, 4, 0, 0] },
        data: rows.map(row => metricValue(row))
      },
      {
        name: "累计占比",
        type: "line",
        smooth: true,
        showSymbol: false,
        lineStyle: { width: 2.4, color: chartPalette.value[0] },
        itemStyle: { color: chartPalette.value[0] },
        areaStyle: { opacity: 0.08, color: chartPalette.value[0] },
        data: cumulative,
        markLine: {
          silent: true,
          symbol: "none",
          lineStyle: { type: "dashed", color: chartSplit.value },
          label: { show: false },
          data: [{ xAxis: 9 }]
        }
      }
    ]
  };
});

function openRowDrawer(row: TopRow) {
  drawerRow.value = row;
  drawerOpen.value = true;
}

const kpiCards = computed(() => {
  if (filters.dim === "peer" && peerSummary.value) {
    const p = peerSummary.value;
    return [
      { label: "对端数", value: formatNumber(p.peers), hint: `${formatNumber(p.total_flows)} 条流 · 窗口聚合`, color: "var(--rp-c1)" },
      { label: "Top1 集中度", value: `${p.top1_share.toFixed(1)}%`, hint: `Top5 ${p.top5_share.toFixed(1)}% · Top10 ${p.top10_share.toFixed(1)}%`, color: "var(--rp-c4)" },
      { label: "总流量", value: formatBytes(p.total_bytes), hint: "窗口内对端聚合", color: "var(--rp-c2)" },
      { label: "下行占比", value: `${p.in_pct.toFixed(1)}%`, hint: `上行 ${(100 - p.in_pct).toFixed(1)}%`, color: "var(--rp-foam)" }
    ];
  }
  const list = chartRows.value;
  const pageTotal = list.reduce((sum, row) => sum + Number(row.bytes_total ?? 0), 0);
  const first = list[0];
  const firstShare = pageTotal ? (Number(first?.bytes_total ?? 0) / pageTotal) * 100 : 0;
  return [
    { label: "窗口总流量", value: formatBytes(pageTotal), hint: `Top ${Math.min(20, list.length)} 合计`, color: "var(--rp-c1)" },
    {
      label: "首位占比",
      value: `${firstShare.toFixed(1)}%`,
      hint: first ? first.label || first.key : "暂无数据",
      color: "var(--rp-c4)",
      profile: first && profileKind.value
        ? { kind: profileKind.value as ProfileKind, key: profileKey(first) }
        : undefined
    },
    { label: "榜单条目", value: formatNumber(total.value), hint: metricTitle.value + " 排名", color: "var(--rp-c2)" },
    { label: "平均每条", value: formatBytes(list.length ? pageTotal / list.length : 0), hint: `Top ${Math.min(20, list.length)} 均值`, color: "var(--rp-c3)" }
  ];
});

const total = ref(0);
const page = ref(1);
const pageSize = ref(20);
const preset = ref<TimePreset>(defaultPresetId.value);
const range = ref(
  queryText("from") && queryText("to")
    ? { from: queryText("from"), to: queryText("to") }
    : defaultRange()
);

const filters = reactive({
  dim: (queryText("dim") || "app") as TopDim,
  metric: (queryText("metric") || "bytes") as TopMetric,
  sender: queryText("sender"),
  search: queryText("search")
});
/** 搜索框按当前榜单维度限定联想对象；非画像维度不提供联想。 */
const topSuggestKind = computed<GlobalSearchKind | undefined>(() => {
  switch (filters.dim) {
    case "app":
      return "app";
    case "domain":
      return "domain";
    case "peer":
      return "peer";
    case "dev":
      return "device";
    default:
      return undefined;
  }
});
const sortField = ref<TopSortField | "">("");
const sortOrder = ref<"asc" | "desc">("desc");
const exporting = ref(false);
const bgExporting = ref(false);

const dimOptions: Array<{ label: string; value: TopDim }> = [
  { label: "应用", value: "app" },
  { label: "域名", value: "domain" },
  { label: "对端", value: "peer" },
  { label: "设备", value: "dev" },
  { label: "协议", value: "proto" },
  { label: "端口", value: "port" },
  { label: "接口", value: "ifname" },
  { label: "VLAN", value: "vlan" }
];

const metricOptions: Array<{ label: string; value: TopMetric }> = [
  { label: "总流量", value: "bytes" },
  { label: "下行流量", value: "bytes_in" },
  { label: "上行流量", value: "bytes_out" },
  { label: "包数", value: "pkts" },
  { label: "流数", value: "flows" }
];

const senders = computed(() =>
  devices.value.map(item => ({
    label: senderLabel(item.sender),
    value: item.sender
  }))
);

const dimTitle = computed(
  () => dimOptions.find(item => item.value === filters.dim)?.label ?? "维度"
);

const tableDimTitle = computed(() => (filters.dim === "peer" ? "对端 IP" : dimTitle.value));
const profileKind = computed(() => profileKindOfDim(filters.dim));
const profileKey = (row: TopRow) => profileKeyOfDim(filters.dim, row);

/** 对端地理位置：优先展示国家/省/市，附带运营商；缺失时显示短横线。 */
function peerGeo(row: TopRow): string {
  return [row.country, row.province, row.city, row.isp].filter(Boolean).join(" / ") || "-";
}

/** 设备资产索引：同一设备可能出现在多个采集端，优先匹配当前筛选的采集端，否则取最近一条。 */
const assetIndex = computed(() => {
  const latest = new Map<string, AssetRow>();
  const bySender = new Map<string, AssetRow>();
  for (const asset of assets.value) {
    if (!asset.dev) continue;
    const senderKey = `${asset.sender}\u0000${asset.dev}`;
    const currentBySender = bySender.get(senderKey);
    if (!currentBySender || String(asset.last_ts) > String(currentBySender.last_ts)) {
      bySender.set(senderKey, asset);
    }
    const current = latest.get(asset.dev);
    if (!current || String(asset.last_ts) > String(current.last_ts)) {
      latest.set(asset.dev, asset);
    }
  }
  return { latest, bySender };
});

function assetFor(dev: string): AssetRow | undefined {
  const index = assetIndex.value;
  if (filters.sender) {
    const matched = index.bySender.get(`${filters.sender}\u0000${dev}`);
    if (matched) return matched;
  }
  return index.latest.get(dev);
}

// flow 全量榜单没有 snapshot 的 conns/rate 指标，指标菜单只保留可验证的流量/包/流。
const availableMetrics = computed(() => metricOptions);

const metricTitle = computed(
  () => metricOptions.find(item => item.value === filters.metric)?.label ?? "指标"
);

const totalLabel = computed(() => `共 ${formatNumber(total.value)} 条`);

async function loadDevices() {
  const [res, assetRes] = await Promise.all([
    getDevices().catch(() => null),
    getAssets({ limit: 2000 }).catch(() => null)
  ]);
  devices.value = res?.rows ?? [];
  assets.value = assetRes?.rows ?? [];
}

async function loadTop() {
  // 区间由 QueryForm/TimeRange 解析后传入；这里不能再用本地 preset 覆盖，
  // 否则切换时间范围会被拼回上一次的窗口（表现为图表与表格数据不变）。
  if (!range.value.from || !range.value.to) {
    range.value = resolveTimeRange(preset.value, range.value);
  }
  loading.value = true;
  try {
    const peerRequest =
      filters.dim === "peer"
        ? getPeerStructure({
            from: range.value.from,
            to: range.value.to,
            sender: filters.sender,
            limit: 500
          })
        : Promise.resolve(null);
    const [res, peer, chartRes] = await Promise.all([
      getTop({
        dim: filters.dim,
        metric: filters.metric,
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        search: filters.search,
        page: page.value,
        limit: pageSize.value,
        sort: sortField.value || undefined,
        order: sortField.value ? sortOrder.value : undefined
      }),
      peerRequest,
      getTop({
        dim: filters.dim,
        metric: filters.metric,
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        search: filters.search,
        page: 1,
        limit: 50
      })
    ]);
    const chartData = chartRes?.rows ?? [];
    chartRows.value = chartData.slice(0, 20);
    pktsFlowRows.value = chartData;
    peerSummary.value = peer;
    const peerMap = new Map<string, PeerStructureRow>(
      (peer?.rows ?? []).map((row): [string, PeerStructureRow] => [row.peer, row])
    );
    rows.value = (res?.rows ?? []).map(row => {
      const merged: TopRow = { ...row };
      if (filters.dim === "peer") {
        const meta = peerMap.get(row.key);
        if (meta) {
          Object.assign(merged, {
            country: meta.country,
            province: meta.province,
            city: meta.city,
            isp: meta.isp,
            geo_iso: meta.geo_iso,
            devices: meta.devices,
            share: meta.share,
            in_pct: meta.in_pct
          });
        }
      }
      if (filters.dim === "dev") {
        const asset = assetFor(row.key);
        merged.hostname = asset?.hostname || "";
        merged.mac = asset?.mac || "";
      }
      return merged;
    });
    total.value = Number(res?.total ?? 0);
  } catch {
    rows.value = [];
    chartRows.value = [];
    pktsFlowRows.value = [];
    peerSummary.value = null;
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

function search() {
  page.value = 1;
  loadTop();
}

function handleTimeChange(payload: {
  preset: TimePreset;
  from: string;
  to: string;
}) {
  preset.value = payload.preset;
  range.value = { from: payload.from, to: payload.to };
  search();
}

/** QueryForm 触发：同步区间后按当前筛选重新查询。 */
function handleQuerySearch(payload: { from: string; to: string; preset?: TimePreset }) {
  if (payload.preset) preset.value = payload.preset;
  range.value = { from: payload.from, to: payload.to };
  search();
}

function handleQueryReset(payload: { from: string; to: string; preset?: TimePreset }) {
  if (payload.preset) preset.value = payload.preset;
  range.value = { from: payload.from, to: payload.to };
  search();
}

function handleDimChange() {
  if (!availableMetrics.value.some(item => item.value === filters.metric)) {
    filters.metric = "bytes";
  }
  search();
}

function handleMetricChange() {
  search();
}

function handleSortChange(payload: { field?: string; order?: string | null }) {
  if (!payload?.order || !payload.field) {
    sortField.value = "";
  } else {
    sortField.value = payload.field as TopSortField;
    sortOrder.value = payload.order === "asc" ? "asc" : "desc";
  }
  search();
}

async function exportTopRows() {
  exporting.value = true;
  try {
    await exportCSV("/api/v1/export/top", {
      dim: filters.dim,
      metric: filters.metric,
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      search: filters.search,
      sort: sortField.value,
      order: sortField.value ? sortOrder.value : undefined
    });
  } finally {
    exporting.value = false;
  }
}

async function saveView() {
  try {
    const { value } = await ElMessageBox.prompt("视图名称", "保存当前视图", {
      inputPlaceholder: "如：财务部 Top 应用",
      confirmButtonText: "保存",
      cancelButtonText: "取消"
    });
    await createSavedView(value, "/top", {
      dim: filters.dim,
      metric: filters.metric,
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      search: filters.search
    });
    ElMessage.success("已保存，可在「保存视图」打开");
  } catch {
    /* 取消或失败不打扰 */
  }
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    await createExportJob("top", {
      dim: filters.dim,
      metric: filters.metric,
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      search: filters.search,
      sort: sortField.value,
      order: sortField.value ? sortOrder.value : undefined
    });
    ElMessage.success("后台导出任务已创建，可在「导出任务」查看");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建任务失败");
  } finally {
    bgExporting.value = false;
  }
}

function handlePageChange(payload: { currentPage: number; pageSize: number }) {
  page.value = payload.currentPage;
  pageSize.value = payload.pageSize;
  loadTop();
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function goProfile(row: TopRow) {
  const kind = profileKind.value;
  if (!kind) {
    goSessions(row);
    return;
  }
  openProfileTab(router, kind, profileKey(row), profileQuery());
}

function goSessions(row: TopRow) {
  const query: Record<string, string> = {
    from: range.value.from,
    to: range.value.to
  };
  if (filters.sender) query.sender = filters.sender;
  switch (filters.dim) {
    case "app":
      query.app_id = String(row.app_id ?? row.key);
      break;
    case "domain":
      query.domain = row.label || row.key;
      break;
    case "peer":
      query.peer = row.label || row.key;
      break;
    case "dev":
      query.dev = row.label || row.key;
      break;
    case "proto": {
      const proto = (row.label || row.key).toUpperCase();
      query.proto = proto === "TCP" ? "6" : proto === "UDP" ? "17" : proto === "ICMP" ? "1" : "";
      break;
    }
    case "port":
      query.dport = row.label || row.key;
      break;
    case "ifname":
      query.ifname = row.label || row.key;
      break;
    case "vlan":
      query.vlan = row.label || row.key;
      break;
  }
  router.push({ path: "/sessions", query });
}

function handleCellClick(params: { row: TopRow; column: { field?: string } }) {
  if (!params?.row) return;
  goSessions(params.row);
}

onMounted(async () => {
  await loadDevices();
  await loadTop();
});
</script>

<template>
  <div class="top-page single-table-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleQuerySearch" @reset="handleQueryReset">
      <el-form-item label="维度">
        <el-select v-model="filters.dim" class="dim-select" style="width: 120px" @change="handleDimChange">
          <el-option v-for="item in dimOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item label="指标">
        <el-select v-model="filters.metric" class="dim-select" style="width: 120px" @change="handleMetricChange">
          <el-option v-for="item in availableMetrics" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item label="设备">
        <el-select
          v-model="filters.sender"
          class="sender-select"
          clearable
          filterable
          placeholder="全部设备"
          style="width: 190px"
          @change="search"
        >
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item label="搜索">
        <FilterSuggestInput
          :key="filters.dim"
          v-model="filters.search"
          :kind="topSuggestKind"
          placeholder="名称 / IP"
          style="width: 190px"
          @keyup.enter="search"
          @clear="search"
        />
      </el-form-item>
      <el-form-item>
        <el-button :loading="exporting" @click="exportTopRows">导出 CSV</el-button>
        <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
        <el-button @click="saveView">保存视图</el-button>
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
      >
        <template #hint>
          <ProfileLink
            v-if="card.profile"
            :kind="card.profile.kind"
            :object-key="card.profile.key"
            :query="profileQuery()"
          >{{ card.hint }}</ProfileLink>
          <template v-else>{{ card.hint }}</template>
        </template>
      </KpiCard>
    </div>

    <template v-if="mode === 'chart'">
      <div class="viz-top-grid">
        <el-card shadow="never" class="viz-rank-card">
          <template #header>
            <ChartHead
              :title="`${dimTitle}排行`"
              hint="点图形打开画像"
              detail="榜单按所选时间范围内的 flow 事件聚合全部记录：应用要求 app_id≠0，域名/对端/设备去除空值；端口/接口包含未知项。峰值/连接数/采样数来自快照，无快照时显示“-”。"
            />
          </template>
          <template v-if="filters.dim === 'app' && filters.metric === 'bytes'">
            <div class="flow-legend">
              <span><i :style="{ background: chartPalette[0] }" />下行</span>
              <span><i :style="{ background: chartPalette[3] }" />上行</span>
            </div>
            <ReChart :option="appFlowChart" :loading="loading" fill @chart-click="onAppFlowClick" />
          </template>
          <RankBars
            v-else
            :rows="rankRows"
            :limit="10"
            @select="onRankSelect"
          />
        </el-card>
        <el-card shadow="never" class="viz-side-card">
          <template #header>
            <ChartHead
              title="占比构成"
              hint="点切片打开画像"
              detail="按总流量排序取 Top 10；第 11 名及以后合并展示。悬停切片可查看精确数值。"
            />
          </template>
          <DonutCard
            fill
            :rows="donutRows"
            :center="{ label: 'Top10 合计', value: metricText(top10Total) }"
            :height="230"
            @select="onDonutSelect"
          />
        </el-card>
      </div>

      <div class="viz-grid">
        <el-card shadow="never" class="viz-metric-card">
          <template #header>
            <ChartHead
              title="集中曲线"
              hint="累计占比"
              detail="按当前指标排序取前 20；条形表示单条贡献，折线表示累计占比。条形取青色，累计占比线取蓝色。"
            />
          </template>
          <ReChart :option="paretoChart" :loading="loading" fill @chart-click="onParetoClick" />
        </el-card>
        <el-card shadow="never" class="viz-metric-card">
          <template #header>
            <ChartHead
              title="包流分布"
              hint="Top50 双对数"
              detail="按当前指标排序取前 50，在双对数坐标上展示包数与流数的关系。"
            />
          </template>
          <ReChart :option="pktsFlowChart" :loading="loading" fill @chart-click="onPktsFlowClick" />
        </el-card>
      </div>
    </template>

    <el-card v-show="mode === 'table'" shadow="never" class="table-card">

      <div class="table-fill">
              <AppTable
        :column-config="{ minWidth: 96, resizable: true }"
        :key="filters.dim"
        :data="rows"
        :loading="loading"
        show-overflow
        height="100%"
        size="medium"
        :row-config="{ isHover: true, isCurrent: true }"
        :sort-config="{ trigger: 'cell', remote: true }"
        empty-text="暂无数据"
        @sort-change="handleSortChange"
        @cell-click="handleCellClick"
      >
        <vxe-column type="seq" width="60" title="#" />
        <vxe-column field="label" :title="tableDimTitle" min-width="180">
          <template #default="{ row }">
            <ProfileLink
              v-if="profileKind"
              :kind="profileKind"
              :object-key="profileKey(row)"
              :query="profileQuery()"
            >{{ row.label || row.key || "-" }}</ProfileLink>
            <span v-else class="row-label" @click.stop="goProfile(row)">{{ row.label || row.key || "-" }}</span>
          </template>
        </vxe-column>
        <vxe-column v-if="filters.dim === 'peer'" field="peer_geo" title="归属地" min-width="190">
          <template #default="{ row }">{{ peerGeo(row) }}</template>
        </vxe-column>
        <vxe-column v-if="filters.dim === 'dev'" field="hostname" title="主机名" min-width="160">
          <template #default="{ row }">
            <ProfileLink v-if="row.hostname" kind="device" :object-key="row.key" :query="profileQuery()">
              {{ row.hostname }}
            </ProfileLink>
            <span v-else>-</span>
          </template>
        </vxe-column>
        <vxe-column v-if="filters.dim === 'dev'" field="mac" title="MAC" width="160">
          <template #default="{ row }">{{ row.mac || "-" }}</template>
        </vxe-column>
        <vxe-column
          v-if="filters.dim === 'app'"
          field="app_id"
          title="App ID"
          width="100"
          align="right"
        />
        <vxe-column
          v-if="filters.dim === 'app'"
          field="app_category"
          title="分类"
          width="130"
        />
        <vxe-column field="bytes_in" title="下行" width="120" align="right" sortable>
          <template #default="{ row }">{{ formatBytes(row.bytes_in) }}</template>
        </vxe-column>
        <vxe-column field="bytes_out" title="上行" width="120" align="right" sortable>
          <template #default="{ row }">{{ formatBytes(row.bytes_out) }}</template>
        </vxe-column>
        <vxe-column field="bytes_total" title="总流量" width="130" align="right" sortable>
          <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
        </vxe-column>
        <vxe-column field="pkts" title="包数" width="100" align="right" sortable>
          <template #default="{ row }">{{ formatNumber(row.pkts) }}</template>
        </vxe-column>
        <vxe-column field="flows" title="流数" width="100" align="right" sortable>
          <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
        </vxe-column>
        <vxe-column field="avg_in_bps" title="平均下行速率" width="140" align="right">
          <template #default="{ row }">{{ formatRate(row.avg_in_bps) }}</template>
        </vxe-column>
        <vxe-column field="avg_out_bps" title="平均上行速率" width="140" align="right">
          <template #default="{ row }">{{ formatRate(row.avg_out_bps) }}</template>
        </vxe-column>
        <vxe-column title="操作" :width="narrow ? 84 : 120" fixed="right" align="center">
          <template #default="{ row }">
            <el-button link type="primary" @click.stop="goSessions(row)">
              查看会话
            </el-button>
          </template>
        </vxe-column>
            <template #dock>
      <AppPager
      :page="page"
      :page-size="pageSize"
      :total="total"
      :page-sizes="[20, 50, 100, 200]"
      @prev="handlePageChange({ currentPage: page - 1, pageSize })"
      @next="handlePageChange({ currentPage: page + 1, pageSize })"
      @page-change="p => handlePageChange({ currentPage: p, pageSize })"
      @size-change="size => handlePageChange({ currentPage: 1, pageSize: size })"
      />
      </template>
    </AppTable>
      </div>

    </el-card>
  </div>
</template>

<style scoped>
.table-toolbar { display: flex; gap: 12px; align-items: center; justify-content: space-between; padding: 0 0 8px; }
.table-title { font-size: 13px; font-weight: 600; }

.top-page {

  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  overflow: hidden;
  padding: 16px;
  box-sizing: border-box;
}

.page-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
  margin-bottom: 8px;
}

.page-title {
  margin: 0;
  font-size: 24px;
  font-weight: 600;
}

.page-head > div:first-child {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
}

.page-subtitle {
  margin: 0;
  font-size: 13px;
  color: var(--app-muted);
}

/* 与其他板块的 QueryForm 视觉一致：同一底色、描边、圆角与内边距 */
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 12px;
  align-items: center;
  padding: 10px 12px;
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: var(--rp-radius-card);
}

.dim-select {
  width: 140px;
}

.sender-select {
  width: 220px;
}

.search-input {
  width: 220px;
}

.table-card {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  border-radius: var(--rp-radius-card);
}

.table-card :deep(.el-card__body) {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-height: 0;
  padding-bottom: 0;
}

.table-fill {
  flex: 1;
  min-height: 0;
}

.row-label {
  color: var(--rp-text);
  cursor: pointer;
  transition: color 0.15s ease;
}

.row-label:hover {
  color: var(--rp-pine);
  text-decoration: underline;
  text-underline-offset: 3px;
}

@media (width <= 768px) {
  .dim-select,
  .sender-select,
  .search-input {
    width: 100%;
  }
}

.view-toggle {
  margin-left: auto;
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.viz-top-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

/* 固定卡片高度：body 是 flex-basis:0 的弹性项，只设 height 会被 flex 吞掉，
   导致图表首次渲染时随动画长高、整行抖动 */
.viz-top-grid > .el-card {
  height: 368px;
}

.viz-top-grid > .el-card :deep(.el-card__body) {
  min-height: 0;
}

.viz-metric-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
  gap: 12px;
  margin-top: 12px;
}

.side-divider {
  margin: 10px 0;
}

.side-label {
  margin: 0 0 8px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.viz-metric-card :deep(.el-card__body) {
  height: 272px;
  min-height: 272px;
  padding: 12px 16px;
}

.flow-legend {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
  padding-bottom: 2px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.flow-legend i {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 4px;
  border-radius: 2px;
}

.viz-rank-card :deep(.el-card__body) {
  height: 320px;
  max-height: 320px;
}

.viz-cat-card :deep(.el-card__body) {
  min-height: 360px;
}

.viz-cat-card {
  margin-top: 12px;
}

.view-head-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--rp-subtle);
}

.viz-side {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}

.viz-side-card :deep(.el-card__body) {
  min-height: 256px;
  max-height: 400px;
  padding: 12px 16px;
}

.stack-bar {
  display: flex;
  height: 18px;
  overflow: hidden;
  background: var(--rp-overlay);
  border-radius: 9px;
}

.stack-seg {
  min-width: 2px;
}

.stack-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  margin-top: 10px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.stack-item {
  display: inline-flex;
  gap: 5px;
  align-items: center;
}

.stack-item i {
  width: 8px;
  height: 8px;
  border-radius: 2px;
}

.stack-item b {
  font-weight: 500;
  color: var(--rp-text);
  font-variant-numeric: tabular-nums;
}

@media (width <= 1200px) {
  .viz-top-grid {
    grid-template-columns: 1fr;
  }

  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
