<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";

import { computed, nextTick, onMounted, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage, ElMessageBox } from "element-plus";
import QueryForm from "@/components/QueryForm/index.vue";
import FilterSuggestInput from "@/components/FilterSuggestInput/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import type { WaffleShare } from "@/components/WaffleGrid/index.vue";
import StackBar, { type StackSegment } from "@/components/StackBar/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import {
  createExportJob,
  createSavedView,
  exportCSV,
  getDNS,
  getDNSHealth,
  getDevices,
  type DeviceRow,
  type DnsAnswerIP,
  type DnsRow,
  type DNSHealthResult
} from "@/api/applog";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import type { EChartsCoreOption } from "echarts/core";
import { useChartTheme } from "@/utils/chartTheme";
import {
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useCursorPage } from "@/utils/useCursorPage";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "DNS" });

const router = useRouter();
const route = useRoute();

function queryValue(key: string): string {
  const value = route.query[key];
  return typeof value === "string" ? value : "";
}

const initialFrom = queryValue("from");
const initialTo = queryValue("to");
const initialRange =
  initialFrom && initialTo ? { from: initialFrom, to: initialTo } : undefined;

const PAGE_SIZE_DEFAULT = 50;
const devices = ref<DeviceRow[]>([]);
const range = ref(initialRange ?? defaultRange());
const qnameExact = ref(queryValue("qname_exact") === "1");
const pageSize = ref(PAGE_SIZE_DEFAULT);
const exporting = ref(false);
const bgExporting = ref(false);
const drawerVisible = ref(false);
const activeRow = ref<DnsRow | null>(null);
const tableRef = ref<InstanceType<typeof AppTable> | null>(null);
const expandedAnswers = reactive<Record<string, boolean>>({});
const mode = useViewMode("dns");
const narrow = useMediaQuery("(max-width: 768px)");
const health = ref<DNSHealthResult | null>(null);
const statsLoading = ref(false);
const {
  palette: chartPalette,
  text: chartText,
  splitLine: chartSplit,
  tooltip: chartTooltip,
  legendPreset: chartLegendPreset
} = useChartTheme();

const filters = reactive({
  sender: queryValue("sender"),
  dev: queryValue("dev"),
  qname: queryValue("qname"),
  qtype: queryValue("qtype"),
  rcode: queryValue("rcode"),
  direction: queryValue("direction"),
  status: queryValue("status"),
  app_id: queryValue("app_id")
});

const qtypes = [
  { label: "A (1)", value: "1" },
  { label: "NS (2)", value: "2" },
  { label: "CNAME (5)", value: "5" },
  { label: "PTR (12)", value: "12" },
  { label: "MX (15)", value: "15" },
  { label: "TXT (16)", value: "16" },
  { label: "AAAA (28)", value: "28" },
  { label: "HTTPS (65)", value: "65" }
];

const rcodes = [
  { label: "NOERROR (0)", value: "0" },
  { label: "SERVFAIL (2)", value: "2" },
  { label: "NXDOMAIN (3)", value: "3" },
  { label: "REFUSED (5)", value: "5" }
];

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function goDomain(row: DnsRow) {
  if (!row.qname) return;
  openProfileTab(router, "domain", row.qname, profileQuery());
}

function onUpstreamSelect(row: { key?: string }) {
  if (row.key) openProfileTab(router, "peer", row.key, profileQuery());
}

function onUpstreamLatencyClick(params: unknown) {
  const peer = (params as { name?: string })?.name;
  if (peer) openProfileTab(router, "peer", peer, profileQuery());
}

function qtypeLabel(value?: number): string {
  return qtypes.find(item => item.value === String(value))?.label ?? String(value ?? "-");
}

function rcodeLabel(value?: number): string {
  return rcodes.find(item => item.value === String(value))?.label ?? String(value ?? "-");
}

/** 图表用的短标签：不重复带数字，避免图例被撑长。 */
function rcodeShort(value?: number): string {
  const map: Record<string, string> = {
    "0": "NOERROR",
    "1": "FORMERR",
    "2": "SERVFAIL",
    "3": "NXDOMAIN",
    "4": "NOTIMP",
    "5": "REFUSED"
  };
  const key = String(value ?? "");
  return map[key] ?? (key ? `RCODE ${key}` : "无 RCODE");
}

/** RCODE 语义色：成功绿、格式错金、服务失败红、不存在金、未实现紫、拒绝橙。 */
function rcodeColor(value?: number): string {
  switch (String(value ?? "")) {
    case "0":
      return "var(--rp-foam)";
    case "2":
      return "var(--rp-love)";
    case "1":
    case "3":
      return "var(--rp-gold)";
    case "5":
      return "var(--rp-rose)";
    case "":
      return "var(--rp-hl-med)";
    default:
      return "var(--rp-c3)";
  }
}

function onPageSize(size: number) {
  pageSize.value = size;
  handlePageSize();
}

function answerIPs(row?: DnsRow | null): DnsAnswerIP[] {
  if (!row) return [];
  if (row.answer_ips?.length) return row.answer_ips;
  // 旧接口兼容：没有 answer_ips 时用首答 A/AAAA 还原列表；AAAA 不继承 A 的地理。
  const legacy: DnsAnswerIP[] = [];
  if (row.a) {
    legacy.push({
      ip: row.a,
      country: row.a_country,
      province: row.a_province,
      city: row.a_city,
      isp: row.a_isp
    });
  }
  if (row.aaaa && row.aaaa !== row.a) legacy.push({ ip: row.aaaa });
  return legacy;
}

function answerGeoText(answer: DnsAnswerIP): string {
  const parts = [answer.country || answer.geo_iso, answer.province, answer.city, answer.isp].filter(
    part => !!part
  );
  return parts.length ? parts.join(" / ") : "-";
}

function isExpanded(row: DnsRow): boolean {
  return !!expandedAnswers[String(row.id)];
}

async function toggleAnswer(row: DnsRow) {
  const key = String(row.id);
  expandedAnswers[key] = !expandedAnswers[key];
  await nextTick();
  // vxe 不会在固定行高模式下自动测量行内多行内容，需显式重算当前行。
  await tableRef.value?.recalcRowHeight(row);
}

function appLabel(row?: DnsRow | null): string {
  if (!row) return "-";
  return row.app_name_zh || row.app_name || (row.app_id ? String(row.app_id) : "-");
}

const { rows, loading: listLoading, page, hasMore, fetchPage, reset, next, prev, handlePageSize } =
  useCursorPage<DnsRow>(
    cursor =>
      getDNS({
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        dev: filters.dev,
        qname: filters.qname,
        qname_exact: qnameExact.value ? 1 : undefined,
        qtype: filters.qtype,
        rcode: filters.rcode,
        direction: filters.direction,
        status: filters.status,
        app_id: filters.app_id,
        limit: pageSize.value,
        cursor
      }),
    pageSize
  );

// 首次加载或切换回表格时，折叠态的应答/归属地也可能换行；先按实际内容重算行高，
// 否则 vxe 只按单行高度显示，加号与后续文字会被裁掉。
watch(
  [rows, mode],
  async () => {
    if (mode.value !== "table") return;
    await nextTick();
    await tableRef.value?.recalcRowHeights(rows.value);
  },
  { immediate: true }
);

/** 状态/RCODE 的语义色：成功绿、等待灰、不存在金、故障红、拒绝橙、其他紫。 */
function statusColor(key: string): string {
  switch (key) {
    case "ok":
    case "NOERROR":
      return "var(--rp-foam)";
    case "pending":
      return "var(--rp-hl-med)";
    case "nxdomain":
      return "var(--rp-gold)";
    case "servfail":
    case "timeout":
      return "var(--rp-love)";
    case "refused":
      return "var(--rp-rose)";
    default:
      return "var(--rp-c3)";
  }
}

/** 华夫饼/图例的百分比以行合计为分母（每条 query+response 各计一次），health.total 是记录数，两者不同。 */
function bucketPct(rows: Array<{ hits?: number }>, value: number): number {
  const base = rows.reduce((sum, row) => sum + Number(row.hits ?? 0), 0);
  return base ? Math.round((value / base) * 100) : 0;
}

const LAT_P50_TIP = "P50（中位时延）：一半查询快于此值、一半慢于此值，反映常态体验，基本不受少数极端慢查询干扰。";
const LAT_P95_TIP = "P95（尾部时延）：95% 的查询快于此值，最慢的 5% 超过它；用于发现偶发卡顿、重传与超时倾向。";

/** 上游时延对比：p50 与 p95 成对出现，比单看查询量更有信息量。 */
const upstreamLatencyChart = computed<EChartsCoreOption>(() => {
  const rows = (health.value?.upstream_rows ?? [])
    .filter(row => row.p95_ms != null)
    // 先按查询量挑 Top8，再按 max(P50,P95) 排序：yAxis 首个元素在底部，
    // 因此用升序排列 → 视觉上从上到下由大到小
    .sort((a, b) => Number(b.queries ?? 0) - Number(a.queries ?? 0))
    .slice(0, 8)
    .sort((a, b) => Math.max(Number(a.p50_ms ?? 0), Number(a.p95_ms ?? 0)) - Math.max(Number(b.p50_ms ?? 0), Number(b.p95_ms ?? 0)));
  return {
    // right 留白给 x 轴单位 "ms"，否则在窄卡片里会被裁掉
    grid: { top: 16, left: 8, right: 52, bottom: 26, containLabel: true },
    tooltip: { ...chartTooltip.value, trigger: "axis", axisPointer: { type: "shadow" } },
    xAxis: {
      type: "value",
      name: "ms",
      nameLocation: "middle",
      nameGap: 22,
      axisLabel: { color: chartText.value, fontSize: 10, hideOverlap: true },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      data: rows.map(row => row.peer),
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: chartText.value, fontSize: 10 }
    },
    series: [
      {
        name: "P50",
        type: "bar",
        barMaxWidth: 10,
        itemStyle: { color: chartPalette.value[2], borderRadius: [0, 4, 4, 0] },
        data: rows.map(row => Math.round(Number(row.p50_ms ?? 0)))
      },
      {
        name: "P95",
        type: "bar",
        barMaxWidth: 10,
        itemStyle: { color: chartPalette.value[5], borderRadius: [0, 4, 4, 0] },
        data: rows.map(row => Math.round(Number(row.p95_ms ?? 0)))
      }
    ]
  };
});

const statusShares = computed<WaffleShare[]>(() => {
  const rows = health.value?.status_rows ?? [];
  return rows.map(row => ({
    id: row.key,
    label: row.key,
    count: Number(row.hits ?? 0),
    text: `${formatNumber(Number(row.hits ?? 0))}（${bucketPct(rows, Number(row.hits ?? 0))}%）`,
    color: statusColor(row.key)
  }));
});

/** RCODE 两级展示：上层成功/失败真实占比条，下层失败构成（分母切到失败数）。 */
const rcodeBreakdown = computed(() => {
  const h = health.value;
  const responses = Number(h?.responses ?? 0);
  const ok = Number(h?.noerror ?? 0);
  const fail = Math.max(responses - ok, 0);
  const okRate = responses > 0 ? (ok / responses) * 100 : 0;
  const rows = (h?.rcode_rows ?? [])
    .filter(row => String(row.key ?? "") !== "0" && Number(row.hits ?? 0) > 0)
    .map(row => ({
      key: String(row.key ?? ""),
      // 空 key 表示应答没有 rcode（超时/未解析），不能 Number("")→0 误标成 NOERROR
      label: String(row.key ?? "") === "" ? "无 RCODE" : rcodeShort(Number(row.key)),
      count: Number(row.hits ?? 0),
      color: String(row.key ?? "") === "" ? "var(--rp-muted)" : rcodeColor(Number(row.key))
    }))
    .sort((a, b) => b.count - a.count);
  // 应答里有 RCODE 缺失（超时/无 rcode）时，差额单独成项，避免占比凑不满 100%
  const attributed = rows.reduce((sum, row) => sum + row.count, 0);
  const missing = Math.max(fail - attributed, 0);
  const list = missing > 0
    ? [...rows, { key: "missing", label: "超时 / 无 RCODE", count: missing, color: "var(--rp-muted)" }]
    : rows;
  return {
    responses,
    ok,
    fail,
    okRate,
    failRate: responses > 0 ? 100 - okRate : 0,
    rows: list.map(row => ({
      ...row,
      ofFail: fail > 0 ? (row.count / fail) * 100 : 0,
      ofTotal: responses > 0 ? (row.count / responses) * 100 : 0
    }))
  };
});

const statusStack = computed<StackSegment[]>(() =>
  (health.value?.status_rows ?? []).map(row => ({
    label: row.key,
    value: Number(row.hits ?? 0),
    text: formatNumber(Number(row.hits ?? 0)),
    color: statusColor(row.key)
  }))
);

const qtypeDonut = computed<DonutRow[]>(() =>
  (health.value?.qtype_rows ?? []).slice(0, 8).map((row, index) => ({
    name: qtypeLabel(Number(row.key)),
    value: Number(row.hits ?? 0),
    text: formatNumber(Number(row.hits ?? 0)),
    color: chartPalette.value[index % chartPalette.value.length]
  }))
);

const upstreamRank = computed(() =>
  (health.value?.upstream_rows ?? [])
    .slice()
    .sort((a, b) => Number(b.hits ?? 0) - Number(a.hits ?? 0))
    .slice(0, 10)
    .map(row => {
      const hits = Number(row.hits ?? 0);
      const max = Math.max(...(health.value?.upstream_rows ?? []).map(item => Number(item.hits ?? 0)), 1);
      return {
        key: row.peer,
        label: row.peer,
        value: formatNumber(hits),
        share: row.p95_ms != null ? `P95 ${Math.round(row.p95_ms)}ms` : undefined,
        pct: (hits / max) * 100,
        color: "var(--rp-c1)"
      };
    })
);

const kpiCards = computed(() => {
  const h = health.value;
  const queries = h?.queries ?? h?.total ?? 0;
  const responses = h?.responses ?? h?.total ?? 0;
  const noerrorRate = h?.noerror_rate != null ? h.noerror_rate * 100 : null;
  const pairing = h?.pairing_rate != null ? h.pairing_rate * 100 : null;
  return [
    {
      label: "查询数",
      value: formatNumber(queries),
      hint: `${formatNumber(responses)} 应答 · ${formatNumber(h?.unique_qnames ?? 0)} 域名`,
      color: "var(--rp-c1)"
    },
    {
      label: "NOERROR 率",
      value: noerrorRate != null ? `${noerrorRate.toFixed(1)}%` : "-",
      hint: h ? `空应答 ${formatNumber(h.empty_answer ?? 0)} 条` : "",
      color: noerrorRate != null && noerrorRate >= 95 ? "var(--rp-foam)" : "var(--rp-gold)"
    },
    {
      label: "应答配对率",
      value: pairing != null ? `${pairing.toFixed(1)}%` : "-",
      hint: h ? `超时 ${formatNumber(h.timeouts ?? 0)} 条` : "",
      color: pairing != null && pairing >= 99 ? "var(--rp-foam)" : "var(--rp-gold)"
    },
    {
      label: "P95 延迟",
      value: h?.p95_ms != null ? `${Math.round(h.p95_ms)} ms` : "-",
      hint: h?.p50_ms != null ? `P50 ${Math.round(h.p50_ms)} ms` : "",
      color: (h?.p95_ms ?? 0) > 1000 ? "var(--rp-gold)" : "var(--rp-c2)"
    }
  ];
});

async function loadHealth() {
  statsLoading.value = true;
  try {
    health.value = await getDNSHealth({
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender || undefined
    });
  } catch {
    health.value = null;
  } finally {
    statsLoading.value = false;
  }
}

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  reset();
  void loadHealth();
}

function exportQuery(): Record<string, unknown> {
  return {
    from: range.value.from,
    to: range.value.to,
    sender: filters.sender,
    dev: filters.dev,
    qname: filters.qname,
    qname_exact: qnameExact.value ? 1 : undefined,
    qtype: filters.qtype,
    rcode: filters.rcode,
    direction: filters.direction,
    status: filters.status,
    app_id: filters.app_id
  };
}

async function saveView() {
  try {
    const { value } = await ElMessageBox.prompt("视图名称", "保存当前视图", {
      inputPlaceholder: "如：财务部 NXDOMAIN",
      confirmButtonText: "保存",
      cancelButtonText: "取消"
    });
    await createSavedView(value, "/dns", {
      ...exportQuery(),
      qname_exact: qnameExact.value ? "1" : ""
    });
    ElMessage.success("已保存，可在「保存视图」打开");
  } catch {
    /* 取消或失败不打扰 */
  }
}

async function exportRows() {
  exporting.value = true;
  try {
    await exportCSV("/api/v1/export/dns", exportQuery());
  } finally {
    exporting.value = false;
  }
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    await createExportJob("dns", exportQuery());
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
  filters.qname = "";
  qnameExact.value = false;
  filters.qtype = "";
  filters.rcode = "";
  filters.direction = "";
  filters.status = "";
  filters.app_id = "";
  reset();
  void loadHealth();
}

function openDetail(row: DnsRow) {
  activeRow.value = row;
  drawerVisible.value = true;
}

type DnsDetailItem = {
  key: string;
  label: string;
  value: string;
  profile?: { kind: "device" | "peer" | "domain" | "app"; key: string };
};

const DNS_DETAIL_ORDER = [
  "id", "ts", "dev", "hostname", "mac", "peer", "qname", "qtype", "a", "aaaa", "answer_ips", "cname",
  "app_id", "app_name", "app_name_zh", "app_category", "app_cat_id", "rcode", "direction",
  "dns_id", "query_ts", "elapsed_ms", "status", "answers_count", "min_ttl",
  "query_size", "response_size", "tc", "trunc",
  "country", "province", "city", "district", "isp", "asn", "sender",
  "a_country", "a_province", "a_city", "a_isp"
];

const DNS_DETAIL_LABELS: Record<string, string> = {
  id: "记录 ID", ts: "时间", dev: "内网 IP", hostname: "主机名", mac: "MAC",
  peer: "DNS 服务器", qname: "域名", qtype: "查询类型", a: "解析结果 A",
  aaaa: "AAAA", answer_ips: "全部应答 IP", cname: "CNAME", app_id: "应用 ID", app_name: "应用英文名",
  app_name_zh: "应用中文名", app_category: "应用分类", app_cat_id: "应用分类 ID",
  rcode: "RCODE", direction: "方向", dns_id: "DNS 事务 ID", query_ts: "查询时间",
  elapsed_ms: "延迟", status: "状态", answers_count: "应答数", min_ttl: "最小 TTL",
  query_size: "查询报文大小", response_size: "应答报文大小", tc: "TC",
  trunc: "截断标记", country: "DNS 服务器国家", province: "DNS 服务器省份",
  city: "DNS 服务器城市", district: "DNS 服务器区县", isp: "DNS 服务器运营商",
  asn: "ASN", sender: "发送端", a_country: "解析 IP 国家", a_province: "解析 IP 省份",
  a_city: "解析 IP 城市", a_isp: "解析 IP 运营商"
};

function dnsDetailValue(key: string, raw: unknown): string {
  if (raw === null || raw === undefined || raw === "") return "";
  switch (key) {
    case "ts":
    case "query_ts":
      return formatTimestamp(raw as string | number);
    case "qtype":
      return qtypeLabel(Number(raw));
    case "rcode":
      return rcodeLabel(Number(raw));
    case "elapsed_ms":
      return `${formatNumber(Number(raw))} ms`;
    case "min_ttl":
      return `${formatNumber(Number(raw))}s`;
    case "query_size":
    case "response_size":
      return `${formatNumber(Number(raw))} B`;
    case "answers_count":
      return formatNumber(Number(raw));
    case "answer_ips": {
      const answers = raw as DnsAnswerIP[];
      return answers.map(item => `${item.ip}（${answerGeoText(item)}）`).join("；");
    }
    case "sender":
      return senderLabel(String(raw));
    default:
      return typeof raw === "object" ? JSON.stringify(raw) : String(raw);
  }
}

function dnsDetailProfile(key: string, row: DnsRow): DnsDetailItem["profile"] {
  if ((key === "dev" || key === "hostname") && row.dev) return { kind: "device", key: row.dev };
  if ((key === "peer" || key === "a") && (key === "peer" ? row.peer : row.a)) {
    return { kind: "peer", key: String(key === "peer" ? row.peer : row.a) };
  }
  if (key === "qname" && row.qname) return { kind: "domain", key: row.qname };
  if ((key === "app_id" || key === "app_name" || key === "app_name_zh") && row.app_id) {
    return { kind: "app", key: String(row.app_id) };
  }
  return undefined;
}

function dnsDetailItems(row: DnsRow): DnsDetailItem[] {
  const known = new Set(DNS_DETAIL_ORDER);
  const keys = [...DNS_DETAIL_ORDER, ...Object.keys(row).filter(key => !known.has(key) && !key.startsWith("_"))];
  const items: DnsDetailItem[] = [];
  for (const key of keys) {
    const value = dnsDetailValue(key, (row as unknown as Record<string, unknown>)[key]);
    if (!value) continue;
    const profile = dnsDetailProfile(key, row);
    items.push({ key, label: DNS_DETAIL_LABELS[key] ?? key, value, ...(profile ? { profile } : {}) });
  }
  return items;
}

const detailItems = computed(() =>
  activeRow.value ? dnsDetailItems(activeRow.value) : []
);

onMounted(async () => {
  await loadDevices();
  await Promise.all([fetchPage(), loadHealth()]);
});
</script>

<template>
  <div class="dns-page single-table-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
<PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="listLoading" :initial-range="initialRange" @search="handleSearch" @reset="handleReset">
        <el-form-item label="设备">
          <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
            <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="内网 IP">
          <FilterSuggestInput v-model="filters.dev" kind="device" placeholder="如 192.168.1.10" style="width: 150px" />
        </el-form-item>
        <el-form-item label="域名">
          <FilterSuggestInput v-model="filters.qname" kind="domain" placeholder="包含匹配" style="width: 220px" />
          <el-checkbox v-model="qnameExact" :disabled="!filters.qname" style="margin-left: 8px">精确匹配</el-checkbox>
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="filters.qtype" clearable placeholder="全部" style="width: 130px">
            <el-option v-for="item in qtypes" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="RCODE">
          <el-select v-model="filters.rcode" clearable placeholder="全部" style="width: 150px">
            <el-option v-for="item in rcodes" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="方向">
          <el-select v-model="filters.direction" clearable placeholder="全部" style="width: 110px">
            <el-option label="query" value="query" />
            <el-option label="response" value="response" />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.status" clearable placeholder="全部" style="width: 120px">
            <el-option label="ok" value="ok" />
            <el-option label="timeout" value="timeout" />
            <el-option label="nxdomain" value="nxdomain" />
            <el-option label="servfail" value="servfail" />
            <el-option label="refused" value="refused" />
          </el-select>
        </el-form-item>
        <el-form-item label="应用">
          <FilterSuggestInput
            v-model="filters.app_id"
            kind="app"
            placeholder="APP 名称 / ID"
            style="width: 170px"
          />
        </el-form-item>
        <el-form-item>
          <el-button :loading="exporting" @click="exportRows">导出 CSV</el-button>
          <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
          <el-button @click="saveView">保存视图</el-button>
        </el-form-item>
      </QueryForm>

    <div v-loading="statsLoading" class="kpi-grid">
      <KpiCard
        v-for="card in kpiCards"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="viz-grid-2">
        <el-card shadow="never" class="stats-card rcode-card">
          <template #header>
            <ChartHead
              title="RCODE 分布"
              hint="应答数"
              detail="按 direction=response 的应答记录统计 RCODE 分布和 NOERROR 成功率。"
            />
          </template>
          <div class="rcode-rate">
            <span class="rcode-rate-value">{{ rcodeBreakdown.okRate.toFixed(2) }}%</span>
            <span class="rcode-rate-label">NOERROR 成功率</span>
          </div>
          <div class="rcode-bar" :title="`成功 ${rcodeBreakdown.okRate.toFixed(2)}% · 失败 ${rcodeBreakdown.failRate.toFixed(2)}%`">
            <span class="rcode-bar-ok" :style="{ width: `${rcodeBreakdown.okRate}%` }" />
            <span class="rcode-bar-fail" :style="{ width: `${rcodeBreakdown.failRate}%` }" />
          </div>
          <div class="rcode-legend">
            <span><i style="background: var(--rp-foam)" />NOERROR {{ formatNumber(rcodeBreakdown.ok) }}</span>
            <span><i style="background: var(--rp-love)" />失败 {{ formatNumber(rcodeBreakdown.fail) }}</span>
          </div>
          <template v-if="rcodeBreakdown.fail > 0">
            <div class="rcode-subhead"><span>失败构成</span></div>
            <div class="rcode-rows">
              <div class="rcode-row rcode-row--head">
                <span class="rcode-row-label">RCODE</span>
                <span class="rcode-row-count">次数</span>
                <span />
                <span class="rcode-row-pct">失败请求占比</span>
                <span class="rcode-row-total">全部请求占比</span>
              </div>
              <div v-for="row in rcodeBreakdown.rows" :key="row.key" class="rcode-row">
                <span class="rcode-row-label">{{ row.label }}</span>
                <span class="rcode-row-count">{{ formatNumber(row.count) }}</span>
                <span class="rcode-row-bar"><i :style="{ width: `${Math.max(row.ofFail, 0.8)}%`, background: row.color }" /></span>
                <span class="rcode-row-pct">{{ row.ofFail.toFixed(1) }}%</span>
                <span class="rcode-row-total">{{ row.ofTotal.toFixed(2) }}%</span>
              </div>
            </div>
          </template>
          <div v-else class="rcode-empty">窗口内没有失败应答</div>
        </el-card>
        <el-card shadow="never" class="stats-card">
          <template #header>
            <ChartHead title="查询类型" hint="Top 8 · 占比" detail="按 direction=query 的查询记录统计查询类型，取前 8 类占比。" />
          </template>
          <DonutCard fill :rows="qtypeDonut" :height="230" />
        </el-card>
      </div>
      <div class="viz-grid-2">
        <el-card shadow="never" class="stats-card">
          <template #header>
            <ChartHead title="上游服务器" hint="按查询数" detail="按上游 DNS 服务器的查询数排列，并标注 P95 时延。" />
          </template>
          <RankBars :rows="upstreamRank" :limit="10" @select="onUpstreamSelect" />
        </el-card>
        <el-card shadow="never" class="stats-card">
          <template #header>
            <ChartHead title="上游时延对比" hint="按查询数" detail="选取查询量前 8 的上游服务器，对比 P50 与 P95 时延。" />
          </template>
          <div class="lat-legend">
            <el-tooltip :content="LAT_P50_TIP" placement="top" :show-after="120">
              <span class="lat-item"><i :style="{ background: chartPalette[2] }" />P50</span>
            </el-tooltip>
            <el-tooltip :content="LAT_P95_TIP" placement="top" :show-after="120">
              <span class="lat-item"><i :style="{ background: chartPalette[5] }" />P95</span>
            </el-tooltip>
          </div>
          <ReChart :option="upstreamLatencyChart" :loading="statsLoading" fill @chart-click="onUpstreamLatencyClick" />
        </el-card>
      </div>
    </template>

    <el-card v-show="mode === 'table'" shadow="never" class="table-card">
      <div class="table-fill">
        <!-- 关闭横向虚拟化，展开行高度才会同步到右侧固定操作列。 -->
        <AppTable
          ref="tableRef"
          :column-config="{ minWidth: 96, resizable: true }"
          :data="rows"
          :loading="listLoading"
          show-overflow
          :virtual-x="false"
          height="100%"
          size="medium"
          :row-config="{ isHover: true, isCurrent: true }"
          :sort-config="{ trigger: 'cell' }"
          empty-text="暂无 DNS 记录（检查 dns 日志是否开启）"
        >
          <vxe-column field="ts" title="时间" width="170" sortable>
            <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
          </vxe-column>
          <vxe-column field="dev" title="内网 IP" width="140"  sortable>
            <template #default="{ row }">
              <ProfileLink kind="device" :object-key="row.dev" :query="profileQuery()">
                {{ row.dev || "-" }}
              </ProfileLink>
            </template>
          </vxe-column>
          <vxe-column field="mac" title="MAC" width="150" sortable>
            <template #default="{ row }">{{ row.mac || "-" }}</template>
          </vxe-column>
          <vxe-column field="hostname" title="主机名" width="150" sortable>
            <template #default="{ row }">
              <ProfileLink v-if="row.hostname" kind="device" :object-key="row.dev" :query="profileQuery()">
                {{ row.hostname }}
              </ProfileLink>
              <span v-else>-</span>
            </template>
          </vxe-column>
          <vxe-column field="peer" title="DNS 服务器" width="150"  sortable>
            <template #default="{ row }">
              <ProfileLink kind="peer" :object-key="row.peer" :query="profileQuery()">
                {{ row.peer || "-" }}
              </ProfileLink>
            </template>
          </vxe-column>
          <vxe-column field="qname" title="域名" min-width="240" sortable>
            <template #default="{ row }">
              <ProfileLink kind="domain" :object-key="row.qname" :query="profileQuery()">
                {{ row.qname }}
              </ProfileLink>
            </template>
          </vxe-column>
          <vxe-column field="qtype" title="类型" width="90" sortable>
            <template #default="{ row }">{{ qtypeLabel(row.qtype) }}</template>
          </vxe-column>
          <vxe-column field="direction" title="方向" width="80">
            <template #default="{ row }">{{ row.direction || "legacy" }}</template>
          </vxe-column>
          <vxe-column field="status" title="状态" width="100">
            <template #default="{ row }">{{ row.status || "-" }}</template>
          </vxe-column>
          <vxe-column field="rcode" title="RCODE" width="120" sortable>
            <template #default="{ row }">{{ rcodeLabel(row.rcode) }}</template>
          </vxe-column>
          <vxe-column field="elapsed_ms" title="延迟" width="90" align="right">
            <template #default="{ row }">{{ row.elapsed_ms != null ? `${row.elapsed_ms} ms` : "-" }}</template>
          </vxe-column>
          <vxe-column field="answers_count" title="答案数" width="100" align="right">
            <template #header>
              <span
                class="answers-count-head"
                title="答案数是 DNS 应答报文 Answer 段的记录总数（ANCOUNT），可能包含 CNAME 等其他类别，不等于右侧的 IP 数。"
              >答案数</span>
            </template>
          </vxe-column>
          <vxe-column field="min_ttl" title="TTL" width="80" align="right">
            <template #default="{ row }">{{ row.min_ttl != null ? `${row.min_ttl}s` : "-" }}</template>
          </vxe-column>
          <vxe-column field="a" title="应答 IP" min-width="180" sortable :show-overflow="false">
            <template #default="{ row }">
              <div class="cell-lines">
                <template v-if="isExpanded(row)">
                  <div v-for="(item, i) in answerIPs(row)" :key="i" class="cell-line">
                    <ProfileLink kind="peer" :object-key="item.ip" :query="profileQuery()">{{ item.ip }}</ProfileLink>
                    <button
                      v-if="i === answerIPs(row).length - 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleAnswer(row)"
                    >−</button>
                  </div>
                </template>
                <template v-else>
                  <div class="cell-head">
                    <ProfileLink
                      v-if="answerIPs(row)[0]"
                      kind="peer"
                      :object-key="answerIPs(row)[0].ip"
                      :query="profileQuery()"
                    >{{ answerIPs(row)[0].ip }}</ProfileLink>
                    <span v-else>-</span>
                    <button
                      v-if="answerIPs(row).length > 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleAnswer(row)"
                    >+</button>
                  </div>
                </template>
              </div>
            </template>
          </vxe-column>
          <vxe-column title="应答 IP 归属地" min-width="240" :show-overflow="false">
            <template #default="{ row }">
              <div class="cell-lines">
                <template v-if="isExpanded(row)">
                  <div v-for="(item, i) in answerIPs(row)" :key="i" class="cell-line">
                    {{ answerGeoText(item) }}
                    <button
                      v-if="i === answerIPs(row).length - 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleAnswer(row)"
                    >−</button>
                  </div>
                </template>
                <template v-else>
                  <div class="cell-head">
                    <span>{{ answerIPs(row)[0] ? answerGeoText(answerIPs(row)[0]) : "-" }}</span>
                    <button
                      v-if="answerIPs(row).length > 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleAnswer(row)"
                    >+</button>
                  </div>
                </template>
              </div>
            </template>
          </vxe-column>
          <vxe-column field="app_category" title="分类" width="110" />
          <vxe-column field="app_name" title="应用" min-width="150" sortable>
            <template #default="{ row }">
              <ProfileLink kind="app" :object-key="row.app_id" :query="profileQuery()">
                {{ appLabel(row) }}
              </ProfileLink>
            </template>
          </vxe-column>
          <vxe-column field="sender" title="发送端" width="140" :formatter="({ cellValue }) => senderLabel(cellValue)" sortable />
          <vxe-column title="操作" :width="narrow ? 60 : 80" fixed="right" align="center">
            <template #default="{ row }">
              <el-button link type="primary" @click.stop="openDetail(row)">详情</el-button>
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
      @prev="prev"
      @next="next"
      @size-change="onPageSize"
      />
      </template>
    </AppTable>
      </div>

    </el-card>

    <el-dialog v-model="drawerVisible" title="DNS 详情" width="62vw" top="10vh" draggable append-to-body class="detail-dialog">
      <el-descriptions v-if="activeRow && detailItems.length" :column="1" border>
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
.table-toolbar { display: flex; gap: 12px; align-items: center; justify-content: space-between; padding: 0 0 8px; }
.table-title { font-size: 13px; font-weight: 600; }

.dns-page {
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

.page-subtitle {
  font-size: 12px;
  color: var(--el-text-color-secondary);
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
  padding: 12px 0;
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

.stats-head {
  display: flex;
  flex: none;
  gap: 12px;
  align-items: center;
}

.stats-scope {
  font-size: 11px;
  color: var(--rp-subtle);
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 12px;
}

.stats-card :deep(.el-card__header) {
  padding: 12px 16px;
}

.stats-card :deep(.el-card__body) {
  padding: 14px 16px;
}

@media (width <= 1100px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

/* RCODE 两级展示：上层真实占比条（不放大失败段），下层失败构成 */
.rcode-card :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  justify-content: center;
}

/* 可视化卡片统一放大 25%（基准 276px），内部图表按 fill 自适应 */
.viz-grid-2 .stats-card {
  display: flex;
  flex-direction: column;
  height: 345px;
}

.lat-legend {
  display: flex;
  justify-content: flex-end;
  gap: 14px;
  padding-bottom: 4px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.lat-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: help;
}

.lat-item i {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 999px;
}

.viz-grid-2 .stats-card :deep(.re-chart.is-fill) {
  flex: 1 1 auto;
  height: auto;
  min-height: 0;
}

.viz-grid-2 .stats-card :deep(.el-card__body) {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}
.rcode-rate {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.rcode-rate-value {
  font-size: 28px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--app-text);
}

.rcode-rate-label {
  font-size: 12px;
  color: var(--app-muted);
}

.rcode-bar {
  display: flex;
  height: 10px;
  margin: 10px 0 8px;
  overflow: hidden;
  background: var(--rp-overlay);
  border-radius: 999px;
}

.rcode-bar-ok {
  background: var(--rp-foam);
}

.rcode-bar-fail {
  background: var(--rp-love);
}

.rcode-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
  font-size: 12px;
  color: var(--app-muted);
}

.rcode-legend i {
  display: inline-block;
  width: 8px;
  height: 8px;
  margin-right: 6px;
  border-radius: 2px;
}

.rcode-subhead {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin: 14px 0 6px;
  font-size: 12px;
  font-weight: 500;
  color: var(--app-text-secondary);
}

.rcode-subhead .quiet {
  font-weight: 400;
  color: var(--rp-subtle);
}

.rcode-rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.rcode-row {
  display: grid;
  grid-template-columns: 92px 56px minmax(48px, 1fr) 82px 82px;
  gap: 8px;
  align-items: center;
  font-size: 12px;
}

.rcode-row--head {
  font-size: 11px;
  color: var(--rp-subtle);
}

.rcode-row--head .rcode-row-label,
.rcode-row--head .rcode-row-count {
  color: var(--rp-subtle);
  white-space: nowrap;
}

.rcode-row-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--app-text-secondary);
}

.rcode-row-count,
.rcode-row-pct,
.rcode-row-total {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.rcode-row-pct {
  color: var(--app-text);
}

.rcode-row-total {
  color: var(--rp-subtle);
}

.rcode-row-bar {
  height: 6px;
  overflow: hidden;
  background: var(--rp-overlay);
  border-radius: 999px;
}

.rcode-row-bar i {
  display: block;
  height: 100%;
  border-radius: 999px;
}

.rcode-empty {
  padding: 8px 0;
  font-size: 12px;
  color: var(--rp-subtle);
}

@media (max-width: 640px) {
  .rcode-row {
    grid-template-columns: 64px 40px minmax(28px, 1fr) 64px 64px;
    gap: 5px;
    font-size: 11px;
  }

  .rcode-row--head {
    font-size: 10px;
  }

  .rcode-rate-value {
    font-size: 24px;
  }
}

.answers-count-head {
  display: block;
  width: 100%;
}

.cell-lines {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  line-height: 1.5;
  white-space: normal;
}
.cell-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.cell-line {
  white-space: normal;
  overflow-wrap: anywhere;
}
.cell-toggle {
  border: 0;
  background: transparent;
  color: var(--el-color-primary);
  cursor: pointer;
  padding: 0 2px;
  font-size: 14px;
  line-height: 1;
}
.cell-toggle:hover {
  color: var(--el-color-primary-light-3);
}
</style>
