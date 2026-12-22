<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";

import { computed, onMounted, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { useMediaQuery } from "@vueuse/core";
import { useRoute, useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import FilterSuggestInput from "@/components/FilterSuggestInput/index.vue";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import type { EChartsCoreOption } from "echarts/core";
import { useChartTheme } from "@/utils/chartTheme";
import {
  createExportJob,
  createSavedView,
  getDevices,
  getTraffic,
  getTrafficIntel,
  getTrafficJoin,
  type DeviceRow,
  type TrafficRow,
  type TrafficIntelResult,
  type TrafficJoinResult
} from "@/api/applog";
import {
  formatBytes,
  formatDuration,
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useCursorPage } from "@/utils/useCursorPage";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "TrafficIntel" });

const router = useRouter();
const route = useRoute();
function queryValue(key: string): string {
  const value = route.query[key];
  if (Array.isArray(value)) return value[0] ?? "";
  return value ?? "";
}
const initialFrom = queryValue("from");
const initialTo = queryValue("to");
const initialRange = initialFrom && initialTo ? { from: initialFrom, to: initialTo } : undefined;
const loading = ref(false);
const bgExporting = ref(false);
const devices = ref<DeviceRow[]>([]);
const data = ref<TrafficIntelResult | null>(null);
const join = ref<TrafficJoinResult | null>(null);
const range = ref(initialRange ?? defaultRange());
const filters = reactive({
  sender: queryValue("sender"),
  dev: queryValue("dev"),
  dst: queryValue("dst"),
  flow_id: queryValue("flow_id"),
  type: queryValue("type"),
  action: queryValue("action"),
  phase: queryValue("phase"),
  mode: queryValue("mode"),
  policy_id: queryValue("policy_id")
});
const mode = useViewMode("traffic-intel");
const routeMode = queryValue("view");
if (routeMode === "table" || routeMode === "chart") mode.value = routeMode;
const narrow = useMediaQuery("(max-width: 768px)");
const { text: chartText, splitLine: chartSplit, tooltip: chartTooltip, semantic, palette } = useChartTheme();

const actionDonut = computed<DonutRow[]>(() => {
  const d = data.value;
  if (!d) return [];
  const parts = [
    { name: "allow", value: Number(d.allow ?? 0), color: semantic.value.foam },
    { name: "deny", value: Number(d.deny ?? 0), color: semantic.value.love },
    { name: "shape", value: Number(d.shape ?? 0), color: semantic.value.gold },
    { name: "其他", value: Math.max(0, Number(d.total ?? 0) - Number(d.allow ?? 0) - Number(d.deny ?? 0) - Number(d.shape ?? 0)), color: palette.value[2] }
  ].filter(part => part.value > 0);
  const total = parts.reduce((sum, part) => sum + part.value, 0) || 1;
  return parts.map(part => ({ ...part, text: `${formatNumber(part.value)}（${((part.value / total) * 100).toFixed(1)}%）` }));
});

const policyRank = computed<RankRow[]>(() => {
  const list = (data.value?.policy_rows ?? []).slice(0, 10);
  const top = Math.max(...list.map(row => Number(row.hits ?? 0)), 1);
  return list.map((row, idx) => ({
    key: String(row.policy_id ?? idx),
    label: `策略 ${row.policy_id ?? "-"}`,
    value: formatNumber(Number(row.hits ?? 0)),
    pct: (Number(row.hits ?? 0) / top) * 100,
    share: `${row.kind || "-"} · ${formatNumber(Number(row.devices ?? 0))} 台设备`,
    color: row.action === "deny" ? "var(--rp-love)" : row.action === "shape" ? "var(--rp-gold)" : "var(--rp-foam)"
  }));
});

const appRank = computed<RankRow[]>(() => {
  const list = (data.value?.app_rows ?? []).slice(0, 10);
  const top = Math.max(...list.map(row => Number(row.hits ?? 0)), 1);
  return list.map((row, idx) => ({
    key: row.app_id ? String(row.app_id) : "",
    label: row.app || String(idx),
    value: formatNumber(Number(row.hits ?? 0)),
    pct: (Number(row.hits ?? 0) / top) * 100,
    share: `${row.category || "-"} · ${formatBytes(Number(row.bytes ?? 0))}`,
    color: "var(--rp-c5)"
  }));
});

const regionRank = computed<RankRow[]>(() => {
  const list = (data.value?.region_rows ?? []).slice(0, 10);
  const top = Math.max(...list.map(row => Number(row.hits ?? 0)), 1);
  return list.map((row, idx) => ({
    key: `${row.country}-${idx}`,
    label: [row.country, row.province, row.city].filter(Boolean).join(" / ") || "未知",
    value: formatNumber(Number(row.hits ?? 0)),
    pct: (Number(row.hits ?? 0) / top) * 100,
    color: "var(--rp-c3)"
  }));
});

/** 策略命中 ↔ 会话覆盖：匹配 / 未匹配 水平堆叠。 */
const joinChart = computed<EChartsCoreOption>(() => {
  const rowsJ = (join.value?.rows ?? []).slice(0, 8).reverse();
  return {
    grid: { top: 8, left: 8, right: 24, bottom: 4, containLabel: true },
    tooltip: {
      ...chartTooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: Array<{ seriesName: string; value: number; name: string }>) =>
        `${params[0]?.name ?? ""}<br/>${params.map(item => `${item.seriesName} ${formatNumber(Number(item.value ?? 0))}`).join(" · ")}`
    },
    legend: { top: 0, right: 0, icon: "circle", itemWidth: 8, itemHeight: 8, textStyle: { color: chartText.value, fontSize: 10 } },
    xAxis: {
      type: "value",
      axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => formatNumber(value) },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      data: rowsJ.map(row => `策略 ${row.policy_id}`),
      axisLabel: { color: chartText.value, fontSize: 10 },
      axisLine: { lineStyle: { color: chartSplit.value } },
      axisTick: { show: false }
    },
    series: [
      { name: "匹配 flow", type: "bar", stack: "join", barWidth: 12, itemStyle: { color: semantic.value.foam }, data: rowsJ.map(row => Number(row.matched ?? 0)) },
      { name: "未匹配", type: "bar", stack: "join", barWidth: 12, itemStyle: { color: "rgba(150,150,150,0.35)" }, data: rowsJ.map(row => Math.max(0, Number(row.flows ?? 0) - Number(row.matched ?? 0))) }
    ]
  };
});

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);

const pageSize = ref(50);
const { rows: eventRows, loading: eventLoading, page: eventPage, hasMore: eventHasMore, fetchPage, reset: resetEvents, next: nextEvents, prev: prevEvents, handlePageSize: handleEventPageSize } =
  useCursorPage<TrafficRow>(
    cursor =>
      getTraffic({
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        dev: filters.dev,
        dst: filters.dst,
        flow_id: filters.flow_id,
        type: filters.type,
        action: filters.action,
        phase: filters.phase,
        mode: filters.mode,
        policy_id: filters.policy_id,
        limit: pageSize.value,
        cursor
      }),
    pageSize
  );

function onEventPageSize(size: number) {
  pageSize.value = size;
  handleEventPageSize();
}

function protoLabel(proto?: number): string {
  if (proto === 6) return "TCP";
  if (proto === 17) return "UDP";
  if (proto === 1) return "ICMP";
  return proto === undefined || proto === null ? "-" : String(proto);
}

function appLabel(row: TrafficRow): string {
  return row.appcname || row.appname || "-";
}

function onAppRankSelect(row: { key?: string }) {
  if (row.key) openProfileTab(router, "app", row.key, profileQuery());
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function actionLabel(row: TrafficRow): string {
  return row.action || (row.type === "permit" ? "allow" : row.type === "ratelimit" ? "shape" : "deny");
}

function actionTone(label: string): "success" | "danger" | "warning" | "info" {
  if (label === "allow") return "success";
  if (label === "deny") return "danger";
  if (label === "shape") return "warning";
  return "info";
}

const insights = computed<InsightItem[]>(() => {
  const d = data.value;
  const total = Number(d?.total ?? 0);
  const deny = Number(d?.deny ?? 0);
  const dryrunPct = total ? (Number(d?.dryrun ?? 0) / total) * 100 : 0;
  return [
    {
      label: "策略命中",
      value: formatNumber(total),
      hint: `${formatNumber(d?.devices)} 台设备 · ${formatNumber(d?.policies)} 条策略`,
      color: "var(--rp-c1)"
    },
    {
      label: "策略流量",
      value: formatBytes(d?.total_bytes),
      hint: `平均 ${formatBytes(total ? Number(d?.total_bytes ?? 0) / total : 0)}/事件`,
      color: "var(--rp-c3)"
    },
    {
      label: "命中 → 会话",
      value: join.value ? `${(join.value.coverage * 100).toFixed(1)}%` : "暂无数据",
      hint: join.value
        ? `${formatNumber(join.value.matched)} / ${formatNumber(join.value.with_flow_id)} 带 flow_id`
        : "v2 traffic 有 flow_id 后才可关联",
      color: (join.value?.coverage ?? 0) >= 0.8 ? "var(--rp-foam)" : "var(--rp-gold)"
    },
    {
      label: "Dryrun 占比",
      value: total ? `${(Math.floor(dryrunPct * 10) / 10).toFixed(1)}%` : "0.0%",
      hint: deny ? `${formatNumber(deny)} 条 deny · ${formatNumber(d?.enforce)} 条 enforce` : "无阻断",
      color: "var(--rp-gold)",
    }
  ];
});

const eventInsights = computed<InsightItem[]>(() => {
  const list = eventRows.value;
  const bytes = list.reduce(
    (sum, row) => sum + Number(row.bytes_c2s ?? 0) + Number(row.bytes_s2c ?? 0),
    0
  );
  const devices = new Set(list.map(row => row.dev).filter(Boolean)).size;
  const policies = new Set(list.map(row => row.policy_id).filter(Boolean)).size;
  const counts = new Map<string, number>();
  list.forEach(row => {
    const action = actionLabel(row);
    counts.set(action, (counts.get(action) ?? 0) + 1);
  });
  const actionColors: Record<string, string> = {
    allow: "var(--rp-c2)",
    deny: "var(--rp-c5)",
    shape: "var(--rp-c4)",
    其他: "var(--rp-c1)"
  };
  const segments = [...counts.entries()]
    .sort((a, b) => b[1] - a[1])
    .map(([label, value]) => ({
      label,
      value,
      color: actionColors[label] ?? "var(--rp-c3)"
    }));
  const deny = counts.get("deny") ?? 0;
  return [
    {
      label: "当前页策略事件",
      value: formatNumber(list.length),
      hint: `${formatNumber(devices)} 台设备 · ${formatNumber(policies)} 条策略`,
      color: "var(--rp-c1)"
    },
    {
      label: "当前页策略流量",
      value: formatBytes(bytes),
      hint: `平均 ${formatBytes(list.length ? bytes / list.length : 0)}/事件`,
      color: "var(--rp-c3)"
    },
    {
      label: "动作构成",
      value: segments[0] ? `${segments[0].label} 为主` : "暂无事件",
      hint: segments.map(item => `${item.label} ${item.value}`).join(" · ") || "当前窗口无策略事件",
      color: "var(--rp-c2)",
      segments
    },
    {
      label: "阻断占比",
      value: list.length ? `${((deny / list.length) * 100).toFixed(1)}%` : "0.0%",
      hint: deny ? `${formatNumber(deny)} 条 deny` : "当前页无阻断",
      color: deny ? "var(--rp-love)" : "var(--rp-foam)"
    }
  ];
});

const activeRow = ref<TrafficRow | null>(null);
const drawerVisible = ref(false);

function openDetail(row: TrafficRow) {
  activeRow.value = row;
  drawerVisible.value = true;
}

function viewFlow(row: TrafficRow) {
  if (!row.flow_id) return;
  void router.push({ path: "/sessions", query: { flow_id: row.flow_id } });
}

async function load() {
  loading.value = true;
  try {
    const [intel, joined] = await Promise.all([
      getTrafficIntel({
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        limit: 100
      }),
      getTrafficJoin({
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender
      })
    ]);
    data.value = intel;
    join.value = joined;
  } catch {
    data.value = null;
    join.value = null;
  } finally {
    loading.value = false;
  }
}

function trafficQuery(): Record<string, string> {
  return {
    from: range.value.from,
    to: range.value.to,
    sender: filters.sender,
    dev: filters.dev,
    dst: filters.dst,
    flow_id: filters.flow_id,
    type: filters.type,
    action: filters.action,
    phase: filters.phase,
    mode: filters.mode,
    policy_id: filters.policy_id
  };
}

async function saveView() {
  try {
    const { value } = await ElMessageBox.prompt("视图名称", "保存当前视图", {
      inputPlaceholder: "如：财务部策略阻断",
      confirmButtonText: "保存",
      cancelButtonText: "取消"
    });
    await createSavedView(value, "/traffic-intel", { ...trafficQuery(), view: "table" });
    ElMessage.success("已保存，可在「保存视图」打开");
  } catch {
    /* 取消或失败不打扰 */
  }
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    await createExportJob("traffic", trafficQuery());
    ElMessage.success("后台导出任务已创建，可在「导出任务」查看");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建任务失败");
  } finally {
    bgExporting.value = false;
  }
}

function reloadCurrentMode() {
  if (mode.value === "chart") {
    void load();
  } else {
    resetEvents();
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  reloadCurrentMode();
}

function handleReset(payload: { from: string; to: string }) {
  filters.sender = "";
  filters.dev = "";
  filters.dst = "";
  filters.flow_id = "";
  filters.type = "";
  filters.action = "";
  filters.phase = "";
  filters.mode = "";
  filters.policy_id = "";
  range.value = { ...payload };
  reloadCurrentMode();
}

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

// 只有当前视图需要的数据才请求：可视化取策略聚合与 flow 覆盖，明细取事件列表。
watch(mode, next => {
  if (next === "chart") {
    void load();
  } else {
    resetEvents();
  }
});

onMounted(async () => {
  await loadDevices();
  if (mode.value === "chart") {
    await load();
  } else {
    await fetchPage();
  }
});
</script>

<template>
  <div class="traffic-intel-page single-table-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm
      :loading="mode === 'chart' ? loading : eventLoading"
      :initial-range="initialRange"
      @search="handleSearch"
      @reset="handleReset"
    >
      <el-form-item label="设备">
        <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <template v-if="mode === 'table'">
        <el-form-item label="内网 IP">
          <FilterSuggestInput v-model="filters.dev" kind="device" placeholder="如 192.168.1.10" style="width: 150px" />
        </el-form-item>
        <el-form-item label="目的">
          <FilterSuggestInput v-model="filters.dst" kind="peer" placeholder="目的 IP" style="width: 160px" />
        </el-form-item>
        <el-form-item label="Flow ID">
          <el-input v-model="filters.flow_id" clearable placeholder="16 位 hex" style="width: 130px" />
        </el-form-item>
        <el-form-item label="事件类型">
          <el-input v-model="filters.type" clearable placeholder="如 pktdrop" style="width: 120px" />
        </el-form-item>
        <el-form-item label="动作">
          <el-select v-model="filters.action" clearable placeholder="动作" style="width: 100px">
            <el-option label="allow" value="allow" />
            <el-option label="deny" value="deny" />
            <el-option label="shape" value="shape" />
          </el-select>
        </el-form-item>
        <el-form-item label="阶段">
          <el-select v-model="filters.phase" clearable placeholder="阶段" style="width: 80px">
            <el-option label="hit" value="hit" />
            <el-option label="end" value="end" />
          </el-select>
        </el-form-item>
        <el-form-item label="模式">
          <el-input v-model="filters.mode" clearable placeholder="模式" style="width: 120px" />
        </el-form-item>
        <el-form-item label="策略 ID">
          <el-input v-model="filters.policy_id" clearable placeholder="如 1001" style="width: 100px" />
        </el-form-item>
        <el-form-item>
          <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
          <el-button @click="saveView">保存视图</el-button>
        </el-form-item>
      </template>
    </QueryForm>
    <template v-if="mode === 'chart'">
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

      <div class="grid">
        <el-card shadow="never" class="viz-card">
          <template #header>
            <ChartHead
              title="动作构成"
              hint="窗口合计"
              detail="可视化按时间与采集端聚合全量策略命中；设备 / 目的 / Flow ID / 动作 / 策略等事件级筛选在「详细信息」视图生效。"
            />
          </template>
          <DonutCard :rows="actionDonut" fill />
        </el-card>
        <el-card shadow="never" class="viz-card">
          <template #header>
            <ChartHead title="策略命中" hint="动作着色" detail="按策略统计命中次数，条形颜色区分动作类型。" />
          </template>
          <RankBars :rows="policyRank" :limit="10" :clickable="false" />
        </el-card>
        <el-card shadow="never" class="viz-card">
          <template #header>
            <ChartHead title="应用分布" hint="命中次数" detail="按应用统计策略命中次数，取前 10。" />
          </template>
          <RankBars :rows="appRank" :limit="10" @select="onAppRankSelect" />
        </el-card>
        <el-card shadow="never" class="viz-card">
          <template #header>
            <ChartHead title="地区分布" hint="命中次数" detail="按地区统计策略命中次数，取前 10。" />
          </template>
          <RankBars :rows="regionRank" :limit="10" :clickable="false" />
        </el-card>
      </div>

      <el-card shadow="never" class="join-card">
        <template #header>
          <ChartHead
            title="策略命中 ↔ 会话覆盖"
            hint="匹配覆盖"
            detail="将策略命中通过 flow_id 与会话关联，展示匹配与未匹配的数量。"
          />
        </template>
        <ReChart :option="joinChart" :loading="loading" fill />
      </el-card>
    </template>

    <template v-else>
      <div v-if="eventRows.length" v-loading="eventLoading" class="kpi-grid">
        <KpiCard
          v-for="card in eventInsights.slice(0, 4)"
          :key="card.label"
          :label="card.label"
          :value="card.value"
          :hint="card.hint"
          :color="card.color"
        />
      </div>

      <el-card shadow="never" class="table-card">
        <div class="table-fill">
          <AppTable
            :data="eventRows"
            :loading="eventLoading"
            show-overflow
            height="100%"
            size="medium"
            :row-config="{ isHover: true, isCurrent: true }"
            :sort-config="{ trigger: 'cell' }"
            empty-text="暂无策略事件（策略/阻断日志未产生或未开启）"
          >
            <vxe-column field="ts" title="时间" width="150" sortable>
              <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
            </vxe-column>
            <vxe-column title="动作" width="100" sortable>
              <template #default="{ row }">
                <el-tag size="small" :type="actionTone(actionLabel(row))" effect="plain">
                  {{ actionLabel(row) }}
                </el-tag>
                <span class="muted-cell">{{ row.phase || "-" }}</span>
              </template>
            </vxe-column>
            <vxe-column field="dev" title="内网 IP" width="150" :show-overflow="false">
              <template #default="{ row }">
                <ProfileLink kind="device" :object-key="row.dev" :query="profileQuery()">{{ row.dev || "-" }}</ProfileLink>
              </template>
            </vxe-column>
            <vxe-column field="src_host" title="主机名" width="150">
              <template #default="{ row }">
                <ProfileLink v-if="row.src_host" kind="device" :object-key="row.dev" :query="profileQuery()">
                  {{ row.src_host }}
                </ProfileLink>
                <span v-else>-</span>
              </template>
            </vxe-column>
            <vxe-column field="src_mac" title="MAC" width="150">
              <template #default="{ row }">{{ row.src_mac || "-" }}</template>
            </vxe-column>
            <vxe-column field="dst" title="目的" width="135">
              <template #default="{ row }">
                <ProfileLink kind="peer" :object-key="row.dst" :query="profileQuery()">{{ row.dst || "-" }}</ProfileLink>
              </template>
            </vxe-column>
            <vxe-column title="应用 / 域名" min-width="200">
              <template #default="{ row }">
                <div class="cell-main">
                  <ProfileLink kind="app" :object-key="row.app_id" :query="profileQuery()">{{ appLabel(row) }}</ProfileLink>
                </div>
                <div class="cell-sub">
                  <ProfileLink v-if="row.domain" kind="domain" :object-key="row.domain" :query="profileQuery()">
                    {{ row.domain }}
                  </ProfileLink>
                  <span v-else>-</span>
                </div>
              </template>
            </vxe-column>
            <vxe-column title="策略 / 规则" min-width="220">
              <template #default="{ row }">
                <div class="cell-main">{{ row.policy_id ?? "-" }} · {{ row.rule_desc || row.desc || "-" }}</div>
                <div class="cell-sub">{{ row.sched || row.mode || "-" }} · {{ row.type || "-" }}</div>
              </template>
            </vxe-column>
            <vxe-column title="流量" width="90" align="right">
              <template #default="{ row }">
                {{ formatBytes(Number(row.bytes_c2s ?? 0) + Number(row.bytes_s2c ?? 0)) }}
              </template>
            </vxe-column>
            <vxe-column title="地区" min-width="160">
              <template #default="{ row }">
                {{ [row.country, row.province, row.city, row.district].filter(Boolean).join(" / ") || "-" }}
              </template>
            </vxe-column>
            <vxe-column title="操作" :width="narrow ? 90 : 110" fixed="right" align="center">
              <template #default="{ row }">
                <el-button link type="primary" @click.stop="openDetail(row)">详情</el-button>
                <el-button v-if="row.flow_id" link type="primary" @click.stop="viewFlow(row)">会话</el-button>
              </template>
            </vxe-column>
            <template #dock>
              <AppPager
                mode="cursor"
                :page="eventPage"
                :page-size="pageSize"
                :count="eventRows.length"
                :has-more="eventHasMore"
                :page-sizes="[50, 100, 200]"
                @prev="prevEvents"
                @next="nextEvents"
                @size-change="onEventPageSize"
              />
            </template>
          </AppTable>
        </div>
      </el-card>

      <el-dialog
        v-model="drawerVisible"
        title="策略事件详情"
        width="62vw"
        top="10vh"
        draggable
        append-to-body
        class="detail-dialog traffic-detail-dialog"
      >
        <el-descriptions v-if="activeRow" :column="2" border size="small">
          <el-descriptions-item label="时间">{{ formatTimestamp(activeRow.ts) }}</el-descriptions-item>
          <el-descriptions-item label="原始时间">{{ activeRow.time || "-" }}</el-descriptions-item>
          <el-descriptions-item label="阶段 / 动作">
            {{ activeRow.phase || "-" }} / {{ actionLabel(activeRow) }}
          </el-descriptions-item>
          <el-descriptions-item label="事件类型">{{ activeRow.type || "-" }}</el-descriptions-item>
          <el-descriptions-item label="命中时间">{{ activeRow.hit_ts ? formatTimestamp(activeRow.hit_ts) : "-" }}</el-descriptions-item>
          <el-descriptions-item label="Flow ID">{{ activeRow.flow_id || "-" }}</el-descriptions-item>
          <el-descriptions-item label="内网 IP">
            <ProfileLink kind="device" :object-key="activeRow.dev" :query="profileQuery()">{{ activeRow.dev || "-" }}</ProfileLink>
          </el-descriptions-item>
          <el-descriptions-item label="目的 / 地址族">
            <ProfileLink kind="peer" :object-key="activeRow.dst" :query="profileQuery()">{{ activeRow.dst || "-" }}</ProfileLink> / IPv{{ activeRow.ipver || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="协议 / 端口">
            {{ protoLabel(activeRow.proto) }} · {{ activeRow.sport ?? "-" }}→{{ activeRow.dport ?? "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="接口">{{ activeRow.ifname || "-" }}</el-descriptions-item>
          <el-descriptions-item label="策略 / 模式">
            {{ activeRow.policy_id ?? "-" }} / {{ activeRow.mode || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="规则 / 时段">{{ activeRow.rule_desc || "-" }} / {{ activeRow.sched || "-" }}</el-descriptions-item>
          <el-descriptions-item label="说明">{{ activeRow.desc || "-" }}</el-descriptions-item>
          <el-descriptions-item label="应用 / 分类">
            <ProfileLink kind="app" :object-key="activeRow.app_id" :query="profileQuery()">{{ appLabel(activeRow) }}</ProfileLink> / {{ activeRow.app_category || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="应用 ID / Flags">{{ activeRow.app_id ?? "-" }} / {{ activeRow.app_flags ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="应用来源">{{ activeRow.app_source || "-" }}</el-descriptions-item>
          <el-descriptions-item label="域名 / 来源">
            <ProfileLink v-if="activeRow.domain" kind="domain" :object-key="activeRow.domain" :query="profileQuery()">{{ activeRow.domain }}</ProfileLink>
            <span v-else>-</span> / {{ activeRow.domain_source || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="源 MAC / 主机">{{ activeRow.src_mac || "-" }} / {{ activeRow.src_host || "-" }}</el-descriptions-item>
          <el-descriptions-item label="上下行流量">
            {{ formatBytes(activeRow.bytes_c2s) }} / {{ formatBytes(activeRow.bytes_s2c) }}
          </el-descriptions-item>
          <el-descriptions-item label="上下行包数">
            {{ formatNumber(activeRow.pkts_c2s) }} / {{ formatNumber(activeRow.pkts_s2c) }}
          </el-descriptions-item>
          <el-descriptions-item label="持续 / 首末 (ms)">{{ formatDuration(activeRow.duration_ms ?? 0) }} / {{ activeRow.first_seen_ms ?? "-" }} → {{ activeRow.last_seen_ms ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="RTT / 客户端 / MSS (μs)">{{ activeRow.rtt_us ?? "-" }} / {{ activeRow.clnt_us ?? "-" }} / {{ activeRow.mss ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="重传 上行 / 下行">{{ activeRow.retrans_c2s ?? "-" }} / {{ activeRow.retrans_s2c ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="TCP 状态 / JA3">{{ activeRow.tcp_state ?? "-" }} / {{ activeRow.ja3_known ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="国家 / 省 / 市 / 区县">
            {{ [activeRow.country, activeRow.province, activeRow.city, activeRow.district].filter(Boolean).join(" / ") || "-" }}
          </el-descriptions-item>
          <el-descriptions-item label="运营商 / ASN">{{ activeRow.isp || "-" }} / {{ activeRow.asn ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="地理库 / ISO">{{ activeRow.geo_source || "-" }} / {{ activeRow.geo_iso || "-" }}</el-descriptions-item>
          <el-descriptions-item label="通道 / TTL">{{ activeRow.pipe_name || activeRow.pipe || "-" }} / {{ activeRow.ttl_s ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="优先级 / TOS">{{ activeRow.pri ?? "-" }} / {{ activeRow.tos ?? "-" }}</el-descriptions-item>
          <el-descriptions-item label="Schema / 规则库">{{ activeRow.schema ?? "-" }} / {{ activeRow.rulepack || "-" }}</el-descriptions-item>
          <el-descriptions-item label="Sender">{{ activeRow.sender || "-" }}</el-descriptions-item>
        </el-descriptions>
      </el-dialog>
    </template>
  </div>
</template>


<style scoped>
.traffic-intel-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  padding: 16px;
  overflow-y: auto;
  box-sizing: border-box;
}
.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  flex: none;
}
.table-card { border-radius: var(--rp-radius-card); min-height: 0; }
.viz-card {
  border-radius: var(--rp-radius-card);
  display: flex;
  flex-direction: column;
}
.viz-card :deep(.el-card__body),
.join-card :deep(.el-card__body) {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}
.panel-title { font-size: 13px; font-weight: 600; }
.viz-card :deep(.el-card__header), .join-card :deep(.el-card__header) { display: flex; gap: 10px; align-items: baseline; justify-content: space-between; }
.join-card {
  border-radius: var(--rp-radius-card);
  display: flex;
  flex-direction: column;
}
.cell-main {
  overflow: hidden;
  font-size: 12px;
  color: var(--rp-text);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cell-sub,
.muted-cell {
  overflow: hidden;
  margin-left: 6px;
  font-size: 10px;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}
.cell-sub {
  margin-top: 2px;
  margin-left: 0;
}

@media (max-width: 820px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
