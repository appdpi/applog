<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage, ElMessageBox } from "element-plus";
import { useRoute } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import FilterSuggestInput from "@/components/FilterSuggestInput/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import type { EChartsCoreOption } from "echarts/core";
import { mixHex, useChartTheme } from "@/utils/chartTheme";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import {
  createExportJob,
  createSavedView,
  exportCSV,
  getDevices,
  getSessions,
  type DeviceRow,
  type SessionRow,
  getSessionStats,
  type SessionStats
} from "@/api/applog";
import {
  formatBytes,
  formatDuration,
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";

const { senderLabel } = useSenderNames();

defineOptions({ name: "Sessions" });

const PAGE_SIZE_DEFAULT = 50;
const route = useRoute();

function queryValue(key: string): string {
  const value = route.query[key];
  if (Array.isArray(value)) return value[0] ?? "";
  return value ?? "";
}

const initialFrom = queryValue("from");
const initialTo = queryValue("to");
const initialRange =
  initialFrom && initialTo ? { from: initialFrom, to: initialTo } : undefined;

const loading = ref(false);
const exporting = ref(false);
const bgExporting = ref(false);
const devices = ref<DeviceRow[]>([]);
const rows = ref<SessionRow[]>([]);
const range = ref(initialRange ?? defaultRange());
const page = ref(1);
const pageSize = ref(PAGE_SIZE_DEFAULT);
const cursor = ref("");
const cursorStack = ref<string[]>([""]);
const nextCursor = ref("");
const hasMore = ref(false);
const drawerVisible = ref(false);
const activeRow = ref<SessionRow | null>(null);
const mode = useViewMode("sessions");
const narrow = useMediaQuery("(max-width: 768px)");
const { palette, semantic, text, splitLine, tooltip, legendPreset } = useChartTheme();

const PROTO_META = [
  { proto: 6, label: "TCP", color: () => palette.value[0] },
  { proto: 17, label: "UDP", color: () => palette.value[1] },
  { proto: 1, label: "ICMP", color: () => semantic.value.gold },
  { proto: -1, label: "其他", color: () => palette.value[2] }
] as const;

/** 图表数据源：服务端全量聚合（按流量取前 300 个应用），不再基于采样。 */
const stats = ref<SessionStats | null>(null);

const statsNote = computed(() => {
  const current = stats.value;
  if (!current) return "全量聚合";
  return `全部会话 · ${formatNumber(current.app_total)} 个应用 · ${formatNumber(current.total)} 条`;
});

/** 统一工具提示：数值 + 占该点合计的比例。 */
function axisTip(unit: string) {
  return (
    params:
      | Array<{ marker?: string; seriesName?: string; value?: number | string; axisValueLabel?: string }>
      | { marker?: string; seriesName?: string; value?: number | string; axisValueLabel?: string }
  ) => {
    const list = Array.isArray(params) ? params : [params];
    const total = list.reduce((sum, item) => sum + Number(item?.value ?? 0), 0) || 1;
    const head = String(list[0]?.axisValueLabel ?? "");
    const lines = list
      .filter(item => Number(item?.value ?? 0) > 0)
      .map(item => {
        const value = Number(item?.value ?? 0);
        return `${item.marker ?? ""}${item.seriesName ?? ""}：${formatNumber(value)}${unit}（${((value / total) * 100).toFixed(1)}%）`;
      });
    return [head, ...lines].filter(Boolean).join("<br/>") || "无数据";
  };
}

/** 单系列直方提示：桶名 + 数量 + 占统计总量的比例。 */
function histTip(unit: string) {
  return (params: object | Array<object>) => {
    const item = (Array.isArray(params) ? params[0] : params) as { name?: string; value?: number | string };
    const value = Number(item?.value ?? 0);
    const total = Number(stats.value?.total || 0) || 1;
    return `${item?.name ?? ""}：${formatNumber(value)}${unit}（占 ${((value / total) * 100).toFixed(1)}%）`;
  };
}

const DUR_BUCKETS = ["<10ms", "10–100ms", "0.1–1s", "1–10s", "10–60s", "≥60s"] as const;
const SIZE_BUCKETS = ["<1KB", "1–10KB", "10–100KB", "0.1–1MB", "1–10MB", ">10MB"] as const;
const DUR_GROUPS = ["<100ms", "0.1–1s", "≥1s"] as const;

function durGroupOf(bucket: string): number {
  if (bucket === "<10ms" || bucket === "10–100ms") return 0;
  if (bucket === "0.1–1s") return 1;
  return 2;
}

/** 协议 × 时长分布：三类协议按短/中/长会话堆叠（全量计数）。 */
const protoAppChart = computed<EChartsCoreOption>(() => {
  const counts: Record<string, number[]> = { TCP: [0, 0, 0], UDP: [0, 0, 0], ICMP: [0, 0, 0] };
  (stats.value?.proto_dur ?? []).forEach(item => {
    const name = item.proto === 6 ? "TCP" : item.proto === 17 ? "UDP" : item.proto === 1 ? "ICMP" : "";
    if (!name) return;
    counts[name][durGroupOf(item.bucket)] += Number(item.count || 0);
  });
  const protos = ["TCP", "UDP", "ICMP"];
  const bar = (name: string, data: number[], color: string) => ({
    name,
    type: "bar" as const,
    stack: "dur",
    barMaxWidth: 40,
    itemStyle: { color, borderRadius: [3, 3, 0, 0] },
    data
  });
  return {
    grid: { top: 26, left: 8, right: 12, bottom: 4, containLabel: true },
    tooltip: { ...tooltip.value, trigger: "axis", axisPointer: { type: "shadow" }, formatter: axisTip(" 个会话") },
    legend: {
      top: 0,
      right: 0,
      itemWidth: 8,
      itemHeight: 8,
      data: [...DUR_GROUPS],
      textStyle: { fontSize: 10, color: text.value }
    },
    xAxis: {
      type: "category",
      data: protos,
      axisLabel: { color: text.value, fontSize: 10 },
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false }
    },
    yAxis: {
      type: "value",
      axisLabel: { color: text.value, fontSize: 10 },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } }
    },
    series: [
      bar(DUR_GROUPS[0], protos.map(p => counts[p][0]), palette.value[0]),
      bar(DUR_GROUPS[1], protos.map(p => counts[p][1]), palette.value[3]),
      bar(DUR_GROUPS[2], protos.map(p => counts[p][2]), palette.value[2])
    ]
  };
});

/** 端口会话（按会话数），取全量聚合的前 10 个端口。 */
const portRank = computed<RankRow[]>(() => {
  const list = stats.value?.port_top ?? [];
  const max = Math.max(...list.map(item => Number(item.count || 0)), 1);
  const total = Number(stats.value?.total || 0) || 1;
  return list.map(item => {
    const count = Number(item.count || 0);
    return {
      key: String(item.port),
      label: String(item.port),
      value: `${formatNumber(count)}`,
      pct: (count / max) * 100,
      share: `${((count / total) * 100).toFixed(1)}%`,
      color: "var(--rp-c5)"
    };
  });
});

/** 时长 × 流量联合分布：全量二维热力（对数分桶），替代原先的采样散点。 */
const scatterChart = computed<EChartsCoreOption>(() => {
  const heat = stats.value?.heat ?? [];
  const total = heat.reduce((sum, item) => sum + Number(item.count || 0), 0) || 1;
  const data = heat.map(item => [Number(item.dur || 0), Number(item.size || 0), Number(item.count || 0)]);
  const max = Math.max(...data.map(item => item[2] as number), 1);
  const faint = mixHex(splitLine.value, palette.value[0], 0.12);
  return {
    grid: { top: 26, left: 8, right: 30, bottom: 26, containLabel: true },
    tooltip: {
      ...tooltip.value,
      formatter: (raw: { value?: [number, number, number] }) => {
        const [dur, size, count] = raw?.value ?? [0, 0, 0];
        return `${DUR_BUCKETS[dur] ?? ""} 时长 · ${SIZE_BUCKETS[size] ?? ""} 流量<br/>${formatNumber(count)} 个会话（占 ${((count / total) * 100).toFixed(1)}%）`;
      }
    },
    xAxis: {
      type: "category",
      data: [...DUR_BUCKETS],
      name: "时长",
      nameLocation: "middle",
      nameGap: 22,
      axisLabel: { color: text.value, fontSize: 10, interval: 0 },
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false }
    },
    yAxis: {
      type: "category",
      data: [...SIZE_BUCKETS],
      name: "流量",
      axisLabel: { color: text.value, fontSize: 10, interval: 0 },
      axisLine: { lineStyle: { color: splitLine.value } },
      axisTick: { show: false },
      splitLine: { show: false }
    },
    visualMap: {
      show: false,
      min: 0,
      max,
      inRange: { color: [faint, mixHex(palette.value[0], "#ffffff", 0.45), palette.value[0]] }
    },
    series: [
      {
        type: "heatmap",
        data,
        itemStyle: { borderColor: "transparent", borderWidth: 2, borderRadius: 3 },
        emphasis: { itemStyle: { borderColor: text.value, borderWidth: 1 } }
      }
    ]
  };
});

/** 会话速率：按当前粒度归并的时间序列（分钟/小时/天，点数 ≤120）。 */
const rateChart = computed<EChartsCoreOption>(() => {
  const series = stats.value?.series ?? [];
  const formatBucket = (ts: string): string => {
    const date = new Date(ts.replace(" ", "T").replace(/\+00$/, "Z"));
    if (Number.isNaN(date.getTime())) return ts;
    const pad = (n: number) => String(n).padStart(2, "0");
    const span =
      series.length > 2
        ? new Date(series[1].ts.replace(" ", "T").replace(/\+00$/, "Z")).getTime() -
          new Date(series[0].ts.replace(" ", "T").replace(/\+00$/, "Z")).getTime()
        : 0;
    if (span >= 23 * 3600 * 1000) return `${date.getMonth() + 1}/${date.getDate()}`;
    if (span >= 3600 * 1000) return `${date.getMonth() + 1}/${date.getDate()} ${pad(date.getHours())}时`;
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  };
  return {
    grid: { top: 12, left: 8, right: 16, bottom: 4, containLabel: true },
    tooltip: {
      ...tooltip.value,
      trigger: "axis",
      axisPointer: { type: "line" },
      formatter: (params: Array<{ axisValueLabel?: string; value?: number }>) => {
        const item = Array.isArray(params) ? params[0] : params;
        return `${formatBucket(String(item?.axisValueLabel ?? ""))}　${formatNumber(Number(item?.value ?? 0))} 个新会话`;
      }
    },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: series.map(item => item.ts),
      axisLabel: {
        color: text.value,
        fontSize: 10,
        formatter: (value: string) => formatBucket(value),
        hideOverlap: true
      },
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
        type: "line",
        smooth: false,
        // 折线保持锋利转折；120 个点也保持圆点可见，颜色与曲线统一（绿色）
        showSymbol: true,
        symbol: "circle",
        symbolSize: 3,
        itemStyle: { color: palette.value[1] },
        lineStyle: { width: 1.8, color: palette.value[1] },
        areaStyle: { color: mixHex(splitLine.value, palette.value[1], 0.65) },
        data: series.map(item => Number(item.flows || 0))
      }
    ]
  };
});

const filters = reactive({
  sender: queryValue("sender"),
  dev: queryValue("dev"),
  peer: queryValue("peer"),
  domain: queryValue("domain"),
  ifname: queryValue("ifname"),
  app_id: queryValue("app_id"),
  proto: queryValue("proto"),
  sport: queryValue("sport"),
  dport: queryValue("dport"),
  flow_id: queryValue("flow_id"),
  close_reason: queryValue("close_reason"),
  app_source: queryValue("app_source"),
  domain_source: queryValue("domain_source"),
  vlan: queryValue("vlan"),
  min_bytes: queryValue("min_bytes")
});

const senders = computed(() =>
  devices.value.map(item => ({
    label: senderLabel(item.sender),
    value: item.sender
  }))
);

const pageInsights = computed<InsightItem[]>(() => {
  const current = stats.value;
  const total = Number(current?.total || 0);
  const allBytes = Number(current?.all_bytes || 0);
  const longFlows = (current?.dur_hist ?? [])
    .filter(item => item.label === "10–60s" || item.label === "≥60s")
    .reduce((sum, item) => sum + Number(item.count || 0), 0);
  const longShare = total ? (longFlows / total) * 100 : 0;
  return [
    {
      label: "总流量",
      value: formatBytes(allBytes),
      hint: `当前筛选窗口 · ${formatNumber(total)} 条会话`,
      color: "var(--rp-c1)"
    },
    {
      label: "会话数",
      value: formatNumber(total),
      hint: `覆盖 ${formatNumber(current?.app_total ?? 0)} 个应用`,
      color: "var(--rp-c2)"
    },
    {
      label: "长连接占比",
      value: `${longShare.toFixed(1)}%`,
      hint: `${formatNumber(longFlows)} 条 ≥10s 会话`,
      color: "var(--rp-c4)"
    },
    {
      label: "P95 会话时长",
      value: formatDuration(Number(current?.dur_p95 ?? 0)),
      hint: `P50 ${formatDuration(Number(current?.dur_p50 ?? 0))}`,
      color: "var(--rp-c3)"
    }
  ];
});

function closeReasonLabel(value?: string): string {
  return value === "fin" ? "FIN" : value === "rst" ? "RST" : value === "idle" ? "idle" : "-";
}

// 语义来自 appdpi log-records.md §14.4：struct flow.tcp_setup 的数值。
const tcpStates: Record<number, string> = {
  0: "中流",
  1: "SYN",
  2: "握手完成",
  3: "有数据",
  4: "FIN/RST"
};

function protocolLabel(proto?: number): string {
  if (proto === 6) return "TCP";
  if (proto === 17) return "UDP";
  if (proto === 1) return "ICMP";
  return proto === undefined || proto === null ? "-" : String(proto);
}

function formatMicros(value?: number): string {
  const n = Number(value ?? 0);
  if (!Number.isFinite(n) || n <= 0) return "-";
  return n >= 1000 ? `${(n / 1000).toFixed(2)} ms` : `${n.toFixed(0)} µs`;
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function appLabel(row?: SessionRow | null): string {
  if (!row) return "-";
  return row.app_name_zh || row.app_name || (row.app_id ? String(row.app_id) : "-");
}

function tcpStateLabel(value?: number): string {
  if (value === undefined || value === null) return "-";
  return `${tcpStates[value] ?? "未知"} (#${value})`;
}

function buildParams() {
  return {
    from: range.value.from,
    to: range.value.to,
    sender: filters.sender,
    dev: filters.dev,
    peer: filters.peer,
    domain: filters.domain,
    ifname: filters.ifname,
    app_id: filters.app_id,
    proto: filters.proto,
    sport: filters.sport,
    dport: filters.dport,
    flow_id: filters.flow_id,
    close_reason: filters.close_reason,
    app_source: filters.app_source,
    domain_source: filters.domain_source,
    vlan: filters.vlan,
    min_bytes: filters.min_bytes,
    limit: pageSize.value,
    cursor: cursor.value
  };
}

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

/** 图表数据：全量聚合（按流量取前 300 个应用），与表格分页完全解耦。 */
async function loadStats() {
  try {
    stats.value = await getSessionStats({ ...buildParams(), top: 300 });
  } catch {
    stats.value = null;
  }
}

async function fetchPage() {
  loading.value = true;
  try {
    const res = await getSessions(buildParams());
    rows.value = res?.rows ?? [];
    nextCursor.value = res?.next_cursor ?? "";
    hasMore.value = Boolean(res?.has_more);
  } catch {
    rows.value = [];
    nextCursor.value = "";
    hasMore.value = false;
  } finally {
    loading.value = false;
  }
  void loadStats();
}

/** 重新从第一页开始（清空游标栈） */
function resetAndLoad() {
  page.value = 1;
  cursor.value = "";
  cursorStack.value = [""];
  nextCursor.value = "";
  hasMore.value = false;
  fetchPage();
}

function nextPage() {
  if (!hasMore.value || !nextCursor.value || loading.value) return;
  cursorStack.value.push(nextCursor.value);
  cursor.value = nextCursor.value;
  page.value += 1;
  fetchPage();
}

function prevPage() {
  if (page.value <= 1 || loading.value) return;
  page.value -= 1;
  cursor.value = cursorStack.value[page.value - 1] ?? "";
  fetchPage();
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  resetAndLoad();
}

async function exportRows() {
  exporting.value = true;
  try {
    const { limit: _limit, cursor: _cursor, ...params } = buildParams();
    await exportCSV("/api/v1/export/sessions", params);
  } finally {
    exporting.value = false;
  }
}

async function saveView() {
  try {
    const { value } = await ElMessageBox.prompt("视图名称", "保存当前视图", {
      inputPlaceholder: "如：财务部 HTTP 会话",
      confirmButtonText: "保存",
      cancelButtonText: "取消"
    });
    const { limit: _limit, cursor: _cursor, ...params } = buildParams();
    await createSavedView(value, "/sessions", params);
    ElMessage.success("已保存，可在「保存视图」打开");
  } catch {
    /* 取消或失败不打扰 */
  }
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    const { limit: _limit, cursor: _cursor, ...params } = buildParams();
    await createExportJob("sessions", params);
    ElMessage.success("后台导出任务已创建，可在「导出任务」查看");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建任务失败");
  } finally {
    bgExporting.value = false;
  }
}

function handleReset(payload: { from: string; to: string }) {
  range.value = { ...payload };
  filters.sender = "";
  filters.dev = "";
  filters.peer = "";
  filters.domain = "";
  filters.ifname = "";
  filters.app_id = "";
  filters.proto = "";
  filters.sport = "";
  filters.dport = "";
  filters.flow_id = "";
  filters.close_reason = "";
  filters.app_source = "";
  filters.domain_source = "";
  filters.vlan = "";
  filters.min_bytes = "";
  resetAndLoad();
}

function handlePageSizeChange(size: number) {
  pageSize.value = size;
  resetAndLoad();
}

function openDetail(row: SessionRow) {
  activeRow.value = row;
  drawerVisible.value = true;
}

type SessionDetailItem = {
  key: string;
  label: string;
  value: string;
  profile?: { kind: "device" | "peer" | "domain" | "app"; key: string };
};

const SESSION_DETAIL_ORDER = [
  "id", "ts", "end_ts", "dur_ms", "first_seen_ms", "last_seen_ms",
  "dev", "hostname", "mac", "peer", "ipver", "proto", "sport", "dport",
  "app_id", "app_name", "app_name_zh", "app_category", "app_cat_id",
  "domain", "flow_id", "app_source", "domain_source", "sni", "host",
  "tls_version", "vlan", "close_reason", "pkts_c2s", "pkts_s2c",
  "bytes_c2s", "bytes_s2c", "bytes_total", "tcp_state", "rtt_us", "clnt_us",
  "mss", "retrans_c2s", "retrans_s2c", "ifname", "trunc",
  "country", "province", "city", "district", "isp", "asn", "sender"
];

const SESSION_DETAIL_LABELS: Record<string, string> = {
  id: "会话 ID", ts: "开始时间", end_ts: "结束时间", dur_ms: "用时",
  first_seen_ms: "首见时间戳（ms）", last_seen_ms: "末见时间戳（ms）", dev: "内网 IP",
  hostname: "主机名", mac: "MAC", peer: "对端 IP", ipver: "IP 版本",
  proto: "协议", sport: "源端口", dport: "目的端口", app_id: "应用 ID",
  app_name: "应用英文名", app_name_zh: "应用中文名", app_category: "应用分类",
  app_cat_id: "应用分类 ID", domain: "域名", flow_id: "Flow ID",
  app_source: "应用识别来源", domain_source: "域名识别来源", sni: "SNI",
  host: "Host", tls_version: "TLS 版本", vlan: "VLAN", close_reason: "结束原因",
  pkts_c2s: "上行包数", pkts_s2c: "下行包数", bytes_c2s: "上行字节",
  bytes_s2c: "下行字节", bytes_total: "总字节", tcp_state: "TCP 状态",
  rtt_us: "RTT", clnt_us: "客户端时延", mss: "MSS", retrans_c2s: "上行重传",
  retrans_s2c: "下行重传", ifname: "接口", trunc: "截断标记", country: "对端国家",
  province: "对端省份", city: "对端城市", district: "对端区县", isp: "对端运营商",
  asn: "ASN", sender: "发送端"
};

function sessionDetailValue(key: string, raw: unknown): string {
  if (raw === null || raw === undefined || raw === "") return "";
  switch (key) {
    case "ts":
    case "end_ts":
      return formatTimestamp(raw as string | number);
    case "dur_ms":
      return formatDuration(Number(raw));
    case "first_seen_ms":
    case "last_seen_ms":
      return `${formatNumber(Number(raw))} ms`;
    case "proto":
      return protocolLabel(Number(raw));
    case "tcp_state":
      return tcpStateLabel(Number(raw));
    case "rtt_us":
    case "clnt_us":
      return Number(raw) > 0 ? formatMicros(Number(raw)) : "";
    case "mss":
      return `${formatNumber(Number(raw))} B`;
    case "bytes_c2s":
    case "bytes_s2c":
    case "bytes_total":
      return formatBytes(Number(raw));
    case "pkts_c2s":
    case "pkts_s2c":
    case "retrans_c2s":
    case "retrans_s2c":
      return formatNumber(Number(raw));
    case "close_reason": {
      const value = String(raw);
      return value === "fin" ? "FIN" : value === "rst" ? "RST" : value === "idle" ? "idle" : value;
    }
    case "sender":
      return senderLabel(String(raw));
    default:
      return typeof raw === "object" ? JSON.stringify(raw) : String(raw);
  }
}

function sessionDetailProfile(key: string, row: SessionRow): SessionDetailItem["profile"] {
  if ((key === "dev" || key === "hostname") && row.dev) return { kind: "device", key: row.dev };
  if (key === "peer" && row.peer) return { kind: "peer", key: row.peer };
  if (key === "domain" && row.domain) return { kind: "domain", key: row.domain };
  if ((key === "app_id" || key === "app_name" || key === "app_name_zh") && row.app_id) {
    return { kind: "app", key: String(row.app_id) };
  }
  return undefined;
}

function sessionDetailItems(row: SessionRow): SessionDetailItem[] {
  const known = new Set(SESSION_DETAIL_ORDER);
  const keys = [...SESSION_DETAIL_ORDER, ...Object.keys(row).filter(key => !known.has(key) && !key.startsWith("_"))];
  const items: SessionDetailItem[] = [];
  for (const key of keys) {
    const value = sessionDetailValue(key, (row as unknown as Record<string, unknown>)[key]);
    if (!value) continue;
    const profile = sessionDetailProfile(key, row);
    items.push({ key, label: SESSION_DETAIL_LABELS[key] ?? key, value, ...(profile ? { profile } : {}) });
  }
  return items;
}

const detailItems = computed(() =>
  activeRow.value ? sessionDetailItems(activeRow.value) : []
);

onMounted(async () => {
  await loadDevices();
  await fetchPage();
});
</script>

<template>
  <div class="sessions-page single-table-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>

<QueryForm
      :loading="loading"
      :initial-range="initialRange"
      @search="handleSearch"
      @reset="handleReset"
    >
      <el-form-item label="设备">
        <el-select
          v-model="filters.sender"
          class="field-md"
          clearable
          filterable
          placeholder="全部采集端"
        >
          <el-option
            v-for="item in senders"
            :key="item.value"
            :label="item.label"
            :value="item.value"
          />
        </el-select>
      </el-form-item>
      <el-form-item label="内网 IP">
        <FilterSuggestInput v-model="filters.dev" kind="device" class="field-md" placeholder="如 192.168.1.10" />
      </el-form-item>
      <el-form-item label="对端 IP">
        <FilterSuggestInput v-model="filters.peer" kind="peer" class="field-md" placeholder="如 1.1.1.1" />
      </el-form-item>
      <el-form-item label="域名">
        <FilterSuggestInput v-model="filters.domain" kind="domain" class="field-md" placeholder="包含匹配" />
      </el-form-item>
      <el-form-item label="接口">
        <el-input
          v-model="filters.ifname"
          class="field-sm"
          clearable
          placeholder="如 eth0"
        />
      </el-form-item>
      <el-form-item label="应用">
        <FilterSuggestInput
          v-model="filters.app_id"
          kind="app"
          placeholder="APP 名称 / ID"
          style="width: 170px"
        />
      </el-form-item>
      <el-form-item label="协议">
        <el-select
          v-model="filters.proto"
          class="field-sm"
          clearable
          placeholder="全部协议"
        >
          <el-option label="TCP" value="6" />
          <el-option label="UDP" value="17" />
          <el-option label="ICMP" value="1" />
        </el-select>
      </el-form-item>
      <el-form-item label="源端口">
        <el-input
          v-model="filters.sport"
          class="field-sm"
          clearable
          placeholder="如 50000"
        />
      </el-form-item>
      <el-form-item label="目的端口">
        <el-input
          v-model="filters.dport"
          class="field-sm"
          clearable
          placeholder="如 443"
        />
      </el-form-item>
      <el-form-item label="Flow ID">
        <el-input v-model="filters.flow_id" class="field-md" clearable placeholder="来自策略事件" />
      </el-form-item>
      <el-form-item label="结束原因">
        <el-select v-model="filters.close_reason" class="field-sm" clearable placeholder="全部">
          <el-option label="FIN" value="fin" />
          <el-option label="RST" value="rst" />
          <el-option label="idle" value="idle" />
        </el-select>
      </el-form-item>
      <el-form-item label="VLAN">
        <el-input v-model="filters.vlan" class="field-sm" clearable placeholder="如 100" />
      </el-form-item>
      <el-form-item label="最小字节">
        <el-input
          v-model="filters.min_bytes"
          class="field-md"
          clearable
          placeholder="0"
        />
      </el-form-item>
      <el-form-item>
        <el-button :loading="exporting" @click="exportRows">导出 CSV</el-button>
        <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
        <el-button @click="saveView">保存视图</el-button>
      </el-form-item>
    </QueryForm>

    <div v-loading="loading" class="kpi-grid">
      <KpiCard
        v-for="card in pageInsights"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="sess-grid sess-grid--2">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="时长流量" hint="双对数轴" :detail="`${statsNote}。横轴为会话时长，纵轴为流量，双对数坐标；只统计有时长样本的会话。`" />
          </template>
          <ReChart :option="scatterChart" :loading="loading" fill />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="会话速率" hint="按时间粒度" :detail="`${statsNote}。按时间粒度聚合会话速率（流量 / 时长），折线为实际采样点连线。`" />
          </template>
          <ReChart :option="rateChart" :loading="loading" fill />
        </el-card>
      </div>

      <div class="sess-grid sess-grid--2">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="协议时长" hint="短/中/长会话" :detail="`${statsNote}。按协议统计短、中、长会话的构成。`" />
          </template>
          <ReChart :option="protoAppChart" :loading="loading" fill />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="端口会话" hint="按会话数" :detail="`${statsNote}。按会话数取前 10 个端口。`" />
          </template>
          <RankBars :rows="portRank" :limit="10" :clickable="false" />
        </el-card>
      </div>
    </template>

    <el-card shadow="never" class="table-card">
      
      <div class="table-fill">
      <AppTable
        :column-config="{ minWidth: 96, resizable: true }"
        :data="rows"
        :loading="loading"
        show-overflow
        height="100%"
        size="medium"
        :row-config="{ isHover: true, isCurrent: true }"
          :sort-config="{ trigger: 'cell' }"
        empty-text="暂无会话数据"
      >
        <vxe-column field="ts" title="开始时间" width="170" sortable>
          <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
        </vxe-column>
        <vxe-column field="dev" title="内网 IP" width="140"  sortable>
          <template #default="{ row }">
            <ProfileLink kind="device" :object-key="row.dev" :query="profileQuery()">
              {{ row.dev || "-" }}
            </ProfileLink>
          </template>
        </vxe-column>
        <vxe-column field="hostname" title="主机名" width="150" sortable>
          <template #default="{ row }">
            <ProfileLink v-if="row.hostname" kind="device" :object-key="row.dev" :query="profileQuery()">
              {{ row.hostname }}
            </ProfileLink>
            <span v-else>-</span>
          </template>
        </vxe-column>
        <vxe-column field="mac" title="MAC" width="150" sortable>
          <template #default="{ row }">{{ row.mac || "-" }}</template>
        </vxe-column>
        <vxe-column field="peer" title="对端 IP" width="140"  sortable>
          <template #default="{ row }">
            <ProfileLink kind="peer" :object-key="row.peer" :query="profileQuery()">
              {{ row.peer || "-" }}
            </ProfileLink>
          </template>
        </vxe-column>
        <vxe-column field="app_name_zh" title="应用" min-width="160" sortable>
          <template #default="{ row }">
            <ProfileLink kind="app" :object-key="row.app_id" :query="profileQuery()">
              {{ appLabel(row) }}
            </ProfileLink>
            <span v-if="row.app_id" class="muted">（{{ row.app_id }}）</span>
          </template>
        </vxe-column>
        <vxe-column field="proto" title="协议/端口" width="150" sortable>
          <template #default="{ row }">
            {{ protocolLabel(row.proto) }} · {{ row.sport ?? "-" }}→{{ row.dport ?? "-" }}
          </template>
        </vxe-column>
        <vxe-column field="bytes_total" title="总字节" width="120" align="right" sortable>
          <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
        </vxe-column>
        <vxe-column field="dur_ms" title="用时" width="110" align="right" sortable>
          <template #default="{ row }">{{ formatDuration(row.dur_ms) }}</template>
        </vxe-column>
        <vxe-column field="tcp_state" title="TCP 状态" width="130" sortable>
          <template #default="{ row }">
            {{ row.proto === 6 ? tcpStateLabel(row.tcp_state) : "-" }}
          </template>
        </vxe-column>
        <vxe-column field="close_reason" title="结束原因" width="90">
          <template #default="{ row }">{{ closeReasonLabel(row.close_reason) }}</template>
        </vxe-column>
        <vxe-column field="sender" title="发送端" min-width="150" :formatter="({ cellValue }) => senderLabel(cellValue)" sortable />
        <vxe-column title="操作" :width="narrow ? 60 : 90" fixed="right" align="center">
          <template #default="{ row }">
            <el-button link type="primary" @click.stop="openDetail(row)">
              详情
            </el-button>
          </template>
        </vxe-column>
            <template #dock>
      <AppPager
      mode="cursor"
      :page="page"
      :page-size="pageSize"
      :count="rows.length"
      :has-more="hasMore"
      :page-sizes="[50, 100, 200]"
      @prev="prevPage"
      @next="nextPage"
      @size-change="handlePageSizeChange"
      />
      </template>
    </AppTable>
      </div>

    </el-card>

    <el-dialog
      v-model="drawerVisible"
      title="会话详情"
      width="62vw"
      top="10vh"
      draggable
      append-to-body
      destroy-on-close
      class="detail-dialog"
    >
      <el-descriptions v-if="activeRow && detailItems.length" :column="1" border size="small">
        <el-descriptions-item v-for="item in detailItems" :key="item.key" :label="item.label">
          <ProfileLink
            v-if="item.profile"
            :kind="item.profile.kind"
            :object-key="item.profile.key"
            :query="profileQuery()"
          >{{ item.value }}</ProfileLink>
          <span v-else>{{ item.value }}</span>
        </el-descriptions-item>
      </el-descriptions>
      <div v-else class="muted">暂无详情</div>
    </el-dialog>
  </div>
</template>

<style scoped>
.head-scope {
  font-size: 13px;
  font-weight: 600;
  color: var(--rp-subtle);
}

.sess-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(420px, 100%), 1fr));
  gap: 16px;
}

.sess-grid--2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

/* 两行图表等高：取两行实测高度的均值 352px */
.sess-grid--2 > .el-card {
  height: 400px;
}

.sess-grid--2 > .el-card > :deep(.el-card__body) {
  height: 352px;
  min-height: 0;
}

@media (max-width: 1280px) {
  .sess-grid--2 {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 820px) {
  .sess-grid--2 {
    grid-template-columns: minmax(0, 1fr);
  }
}

.panel :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

.sessions-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  overflow: hidden;
  padding: 16px;
  box-sizing: border-box;
}

.page-head {
  margin-bottom: 14px;
}

.page-title {
  margin: 0;
  font-size: 24px;
  font-weight: 600;
}

.page-subtitle {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.field-md {
  width: 190px;
}

.field-sm {
  width: 120px;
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

.cursor-pager {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
  padding-top: 12px;
}

.pager-info {
  font-size: 13px;
  color: var(--el-text-color-secondary);
}

.pager-actions {
  display: flex;
  gap: 8px;
  align-items: center;
}

.page-size {
  width: 130px;
}

.muted {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

@media (width <= 768px) {
  .field-md,
  .field-sm {
    width: 100%;
  }
}
</style>
