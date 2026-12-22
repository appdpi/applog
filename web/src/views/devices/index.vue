<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { useMediaQuery } from "@vueuse/core";
import {
  CircleCheckFilled,
  CircleCloseFilled,
  QuestionFilled
} from "@element-plus/icons-vue";
import AppPager from "@/components/AppPager/index.vue";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import FilterSuggestInput from "@/components/FilterSuggestInput/index.vue";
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
  getAssets,
  getDevices,
  getTop,
  type AssetRow,
  type DeviceRow,
  type TopRow,
  type TopSortField
} from "@/api/applog";
import {
  formatBytes,
  formatNumber,
  formatRate,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "Devices" });

const router = useRouter();
const loading = ref(false);
const bgExporting = ref(false);
const devices = ref<DeviceRow[]>([]);
const rows = ref<TopRow[]>([]);
const assets = ref<AssetRow[]>([]);
const total = ref(0);
const page = ref(1);
const pageSize = ref(20);
const range = ref(defaultRange());

const filters = reactive({
  sender: "",
  search: ""
});

const sortField = ref<TopSortField | "">("");
const sortOrder = ref<"asc" | "desc">("desc");
const mode = useViewMode("devices");
const narrow = useMediaQuery("(max-width: 768px)");
const { text: chartText, splitLine: chartSplit, tooltip: chartTooltip, semantic, palette } = useChartTheme();

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);

const assetsByDev = computed(() => {
  const map = new Map<string, AssetRow>();
  assets.value.forEach(asset => {
    const existing = map.get(asset.dev);
    if (!existing || asset.last_ts > existing.last_ts) {
      map.set(asset.dev, asset);
    }
  });
  return map;
});

function assetFor(row: TopRow): AssetRow | undefined {
  return assetsByDev.value.get(row.key);
}

function hasAssetField(field: keyof AssetRow): boolean {
  if (!rows.value.length) return false;
  if (field === "inblacklist") {
    return rows.value.some(row => assetFor(row)?.inblacklist === 1);
  }
  const filled = rows.value.filter(row => {
    const value = assetFor(row)?.[field];
    return value !== null && value !== undefined && value !== "";
  }).length;
  return filled / rows.value.length >= 0.2;
}

// 资产列按字段覆盖动态显示；把覆盖情况纳入 key，避免 VXE 在数据到达后
// 追加列导致列顺序漂移。
const assetColumnKey = computed(() =>
  ["hostname", "mac", "vlan", "live", "inblacklist"]
    .map(field => (hasAssetField(field as keyof AssetRow) ? "1" : "0"))
    .join("")
);

function isNew(row: TopRow): boolean {
  const first = assetFor(row)?.first_seen;
  if (!first) return false;
  return new Date(first).getTime() >= new Date(range.value.from).getTime();
}

function assetRate(row: TopRow, dir: "in" | "out"): number | undefined {
  const asset = assetFor(row);
  if (!asset) return undefined;
  const rate60 = dir === "in" ? asset.in_bps_60s : asset.out_bps_60s;
  const rate1 = dir === "in" ? asset.in_bps_1s : asset.out_bps_1s;
  const legacy = dir === "in" ? asset.in_bps : asset.out_bps;
  if (asset.rate_60s_valid === 1 && rate60 != null) return rate60;
  if (asset.rate_1s_valid === 1 && rate1 != null) return rate1;
  return legacy;
}

type AssetStatusKind = "online" | "offline" | "unknown";

interface AssetStatus {
  kind: AssetStatusKind;
  label: string;
  reason: string;
  tagType: "success" | "info" | "warning";
}

const SNAPSHOT_STALE_MS = 5 * 60 * 1000;
const FLOW_FRESH_MS = 5 * 60 * 1000;

function timestampMs(value?: string): number | null {
  if (!value) return null;
  const ms = new Date(value).getTime();
  return Number.isFinite(ms) ? ms : null;
}

function onlineDuration(ms?: number): string {
  if (ms == null) return "";
  const sec = Math.floor(ms / 1000);
  if (sec < 60) return `${sec} 秒`;
  if (sec < 3600) return `${Math.floor(sec / 60)} 分`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} 时`;
  return `${Math.floor(sec / 86400)} 天`;
}

/**
 * 在线判定不把 live=0 直接等同于离线：
 * - live=1 是采集端迟滞判定的权威在线信号；
 * - appdpi 某些版本/时刻 live 会滞后，活跃连接、有效 60s/1s 速率、
 *   最近一条 flow 都是“设备确实还在产生流量”的独立证据；
 * - last_ts 是资产快照更新时间，不是活动时间；快照过期时显示未知而不是离线；
 * - online_ms 是累计在线时长，不能拿来判断“此刻在线”。
 */
function computeAssetStatus(asset: AssetRow | undefined): AssetStatus {
  if (!asset) {
    return { kind: "unknown", label: "未知", reason: "没有该设备的资产快照", tagType: "warning" };
  }
  const snapshotMs = timestampMs(asset.last_ts);
  const now = Date.now();
  if (snapshotMs == null) {
    return { kind: "unknown", label: "未知", reason: "资产快照缺少更新时间", tagType: "warning" };
  }
  const snapshotAge = now - snapshotMs;
  if (snapshotAge > SNAPSHOT_STALE_MS) {
    return {
      kind: "unknown",
      label: "未知",
      reason: `资产快照已 ${onlineDuration(snapshotAge)} 未更新，无法判断当前状态`,
      tagType: "warning"
    };
  }

  const duration = onlineDuration(asset.online_ms);
  if (asset.live === 1) {
    return {
      kind: "online",
      label: "在线",
      reason: `采集端 live=1${duration ? `；累计在线 ${duration}` : ""}`,
      tagType: "success"
    };
  }
  if ((asset.conns ?? 0) > 0) {
    return {
      kind: "online",
      label: "在线",
      reason: `活跃连接 ${formatNumber(asset.conns)}，采集端 live 可能滞后${duration ? `；累计在线 ${duration}` : ""}`,
      tagType: "success"
    };
  }
  const rate60 =
    asset.rate_60s_valid === 1 &&
    ((asset.in_bps_60s ?? 0) > 0 || (asset.out_bps_60s ?? 0) > 0);
  const rate1 =
    asset.rate_1s_valid === 1 &&
    ((asset.in_bps_1s ?? 0) > 0 || (asset.out_bps_1s ?? 0) > 0);
  if (rate60 || rate1) {
    return {
      kind: "online",
      label: "在线",
      reason: `${rate60 ? "近 60 秒" : "近 1 秒"}有有效流量${duration ? `；累计在线 ${duration}` : ""}`,
      tagType: "success"
    };
  }
  const flowMs = timestampMs(asset.last_flow_ts);
  if (flowMs != null && now - flowMs <= FLOW_FRESH_MS) {
    return {
      kind: "online",
      label: "在线",
      reason: `近 ${Math.max(1, Math.ceil((now - flowMs) / 60000))} 分钟有 flow${duration ? `；累计在线 ${duration}` : ""}`,
      tagType: "success"
    };
  }

  if (asset.live === 0) {
    return {
      kind: "offline",
      label: "离线",
      reason: "live=0，且当前无活跃连接、有效速率或近 5 分钟 flow",
      tagType: "info"
    };
  }
  return {
    kind: "unknown",
    label: "未知",
    reason: "缺少 live 状态，且没有活跃连接/近期流量证据",
    tagType: "warning"
  };
}

const assetStatuses = computed(() => {
  const map = new Map<string, AssetStatus>();
  assetsByDev.value.forEach(asset => {
    map.set(asset.dev, computeAssetStatus(asset));
  });
  return map;
});

function assetStatus(row: TopRow): AssetStatus {
  return (
    assetStatuses.value.get(row.key) ?? {
      kind: "unknown",
      label: "未知",
      reason: "没有该设备的资产快照",
      tagType: "warning"
    }
  );
}

/** 在线状态环形（当前页有资产快照的设备）。 */
const statusDonut = computed<DonutRow[]>(() => {
  const counts = { online: 0, offline: 0, unknown: 0 };
  rows.value.forEach(row => {
    counts[assetStatus(row).kind] += 1;
  });
  const total = counts.online + counts.offline + counts.unknown;
  if (!total) return [];
  return [
    { name: "在线", value: counts.online, text: `${counts.online}（${((counts.online / total) * 100).toFixed(1)}%）`, color: semantic.value.foam },
    { name: "离线", value: counts.offline, text: `${counts.offline}（${((counts.offline / total) * 100).toFixed(1)}%）`, color: semantic.value.love },
    { name: "未知", value: counts.unknown, text: `${counts.unknown}（${((counts.unknown / total) * 100).toFixed(1)}%）`, color: semantic.value.muted }
  ].filter(part => part.value > 0);
});

/** 流量 Talker Top10（当前页）。 */
const talkerRank = computed<RankRow[]>(() => {
  const list = rows.value.slice(0, 10);
  const top = Math.max(...list.map(row => Number(row.bytes_total ?? 0)), 1);
  return list.map((row, idx) => ({
    key: row.key || String(idx),
    label: row.label || row.key,
    value: formatBytes(Number(row.bytes_total ?? 0)),
    pct: (Number(row.bytes_total ?? 0) / top) * 100,
    share: `↓ ${formatBytes(Number(row.bytes_in ?? 0))} · ↑ ${formatBytes(Number(row.bytes_out ?? 0))}`,
    color: "var(--rp-c1)"
  }));
});

/** 短连接占比 Top10：当前页设备的短连接数 / 总流数。 */
const shortRank = computed<RankRow[]>(() => {
  const ratio = (row: { short_flows?: number; flows?: number }) => {
    const flows = Number(row.flows ?? 0);
    const short = Number(row.short_flows ?? 0);
    return flows > 0 ? short / flows : 0;
  };
  const list = [...rows.value].filter(row => ratio(row) > 0).sort((a, b) => ratio(b) - ratio(a)).slice(0, 10);
  const max = Math.max(...list.map(ratio), 1);
  return list.map((row, idx) => ({
    key: row.key || String(idx),
    label: row.label || row.key,
    value: `${(ratio(row) * 100).toFixed(1)}%`,
    pct: (ratio(row) / max) * 100,
    share: `短连接 ${formatNumber(row.short_flows ?? 0)} / ${formatNumber(row.flows ?? 0)} 流`,
    color: "var(--rp-c2)"
  }));
});

/** 上下行 Top8 对比（当前页）。 */
const directionChart = computed<EChartsCoreOption>(() => {
  const list = [...rows.value]
    .sort((a, b) => Number(b.bytes_total ?? 0) - Number(a.bytes_total ?? 0))
    .slice(0, 8);
  return {
    grid: { top: 24, left: 8, right: 64, bottom: 4, containLabel: true },
    tooltip: { ...chartTooltip.value, trigger: "axis", axisPointer: { type: "shadow" } },
    legend: { top: 0, right: 0, icon: "circle", itemWidth: 8, itemHeight: 8, textStyle: { color: chartText.value, fontSize: 10 } },
    xAxis: {
      type: "value",
      axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => formatBytes(value), hideOverlap: true },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: list.map(row => row.label || row.key),
      axisLabel: { color: chartText.value, fontSize: 10 },
      axisLine: { show: false },
      axisTick: { show: false }
    },
    series: [
      { name: "下行", type: "bar", stack: "dir", barMaxWidth: 14, itemStyle: { color: palette.value[0], borderRadius: [4, 0, 0, 4] }, data: list.map(row => Number(row.bytes_in ?? 0)) },
      {
        name: "上行",
        type: "bar",
        stack: "dir",
        barMaxWidth: 14,
        itemStyle: { color: palette.value[3], borderRadius: [0, 4, 4, 0] },
        label: {
          show: true,
          position: "right",
          distance: 6,
          fontSize: 10,
          color: chartText.value,
          formatter: (p: { dataIndex?: number }) => formatBytes(Number(list[p.dataIndex ?? 0]?.bytes_total ?? 0))
        },
        data: list.map(row => Number(row.bytes_out ?? 0))
      }
    ]
  };
});

const pageInsights = computed<InsightItem[]>(() => {
  const list = rows.value;
  const pageTotal = list.reduce((sum, row) => sum + Number(row.bytes_total ?? 0), 0);
  const downBytes = list.reduce((sum, row) => sum + Number(row.bytes_in ?? 0), 0);
  const upBytes = list.reduce((sum, row) => sum + Number(row.bytes_out ?? 0), 0);
  const first = list[0];
  return [
    {
      label: "当前页设备",
      value: formatNumber(list.length),
      hint: `全部 ${formatNumber(total.value)} 台`,
      color: "var(--rp-c1)",
    },
    {
      label: "当前页流量",
      value: formatBytes(pageTotal),
      hint: `平均 ${formatBytes(list.length ? pageTotal / list.length : 0)}/台`,
      color: "var(--rp-c2)"
    },
    {
      label: "流量首位",
      value: first ? formatBytes(first.bytes_total) : "暂无",
      hint: first ? first.label || first.key : "暂无数据",
      color: "var(--rp-c4)",
    },
    {
      label: "上下行构成",
      value: downBytes >= upBytes ? "下行更多" : "上行更多",
      hint: `下行 ${formatBytes(downBytes)} · 上行 ${formatBytes(upBytes)}`,
      color: "var(--rp-c3)",
    }
  ];
});

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

async function load() {
  loading.value = true;
  try {
    const [res, assetRes] = await Promise.all([
      getTop({
        dim: "dev",
        metric: "bytes",
        from: range.value.from,
        to: range.value.to,
        sender: filters.sender,
        search: filters.search,
        page: page.value,
        limit: pageSize.value,
        sort: sortField.value || undefined,
        order: sortField.value ? sortOrder.value : undefined
      }),
      getAssets({ sender: filters.sender, limit: 500 }).catch(() => ({ rows: [] }))
    ]);
    rows.value = res?.rows ?? [];
    assets.value = assetRes?.rows ?? [];
    total.value = Number(res?.total ?? 0);
  } catch {
    rows.value = [];
    assets.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

function search() {
  page.value = 1;
  void load();
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  search();
}

function handleReset(payload: { from: string; to: string }) {
  range.value = { ...payload };
  filters.sender = "";
  filters.search = "";
  search();
}

function handleSortChange(payload: { field?: string; order?: string | null }) {
  if (!payload?.order || !payload.field) {
    sortField.value = "";
  } else {
    sortField.value = payload.field as TopSortField;
    sortOrder.value = payload.order === "asc" ? "asc" : "desc";
  }
  page.value = 1;
  void load();
}

function handlePageChange(payload: { currentPage: number; pageSize: number }) {
  page.value = payload.currentPage;
  pageSize.value = payload.pageSize;
  void load();
}

function openDetail(row: TopRow) {
  openProfileTab(router, "device", row.key, profileQuery());
}

function openDeviceKey(key: string) {
  if (key) openProfileTab(router, "device", key, profileQuery());
}

function onDirectionClick(params: unknown) {
  const name = (params as { name?: string })?.name;
  if (!name) return;
  const row = rows.value.find(item => (item.label || item.key) === name) ?? rows.value.find(item => item.key === name);
  if (row) openDeviceKey(row.key);
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    await createExportJob("devices", {
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      search: filters.search,
      sort: sortField.value || undefined,
      order: sortField.value ? sortOrder.value : undefined
    });
    ElMessage.success("后台导出任务已创建，可在「导出任务」查看");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建任务失败");
  } finally {
    bgExporting.value = false;
  }
}

onMounted(async () => {
  await loadDevices();
  await load();
});
</script>

<template>
  <div class="devices-page single-table-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
<QueryForm :loading="loading" @search="handleSearch" @reset="handleReset">
        <el-form-item label="设备">
          <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
            <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="搜索">
          <FilterSuggestInput v-model="filters.search" kind="device" placeholder="IP 模糊匹配" style="width: 200px" />
        </el-form-item>
        <el-form-item>
          <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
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
      >
        <template #hint>
          <ProfileLink
            v-if="card.label === '流量首位' && rows[0]"
            kind="device"
            :object-key="rows[0].key"
            :query="profileQuery()"
          >{{ card.hint }}</ProfileLink>
          <template v-else>{{ card.hint }}</template>
        </template>
      </KpiCard>
    </div>

    <template v-if="mode === 'chart'">
      <div class="viz-grid-2">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="在线状态"
              hint="快照判定"
              detail="在线判定：live=1、活跃连接 > 0、近 60 秒有效流量、近 5 分钟有 flow，任一成立即在线；live=0 不直接等于离线。资产快照超过 5 分钟未更新显示“未知”而不是“离线”；online_ms 是累计在线时长，不作为当前在线依据。"
            />
          </template>
          <DonutCard fill :rows="statusDonut" :height="240" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="流量排行" hint="总流量拆分" detail="按总流量取当前页前 10 台设备，条形长度为总流量，右侧拆分为上下行。" />
          </template>
          <RankBars :rows="talkerRank" :limit="10" @select="row => openDeviceKey(row.key)" />
        </el-card>
      </div>
      <div class="viz-grid-2">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="上下行构成" hint="当前页 · 堆叠" detail="按当前页设备展示上下行流量堆叠。" />
          </template>
          <ReChart :option="directionChart" :loading="loading" fill @chart-click="onDirectionClick" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="短连接占比 Top 10" hint="当前页占比" detail="按短连接数 / 总流数计算占比，取当前页前 10。" />
          </template>
          <RankBars :rows="shortRank" :limit="10" @select="row => openDeviceKey(row.key)" />
        </el-card>
      </div>
    </template>

    <el-card shadow="never" class="table-card">
      <div class="table-fill">
        <AppTable
        :column-config="{ minWidth: 96, resizable: true }"
          :key="assetColumnKey"
          :data="rows"
          :loading="loading"
          show-overflow
          height="100%"
          size="medium"
          :row-config="{ isHover: true, isCurrent: true }"
          :sort-config="{ trigger: 'cell', remote: true }"
          empty-text="暂无设备流量（检查 ip 快照日志是否开启）"
          @sort-change="handleSortChange"
          @cell-click="params => openDetail(params.row)"
        >
          <vxe-column field="key" title="内网 IP" min-width="180">
            <template #default="{ row }">
              <ProfileLink kind="device" :object-key="row.key" :query="profileQuery()">
                {{ row.key || "-" }}
              </ProfileLink>
            </template>
          </vxe-column>
          <vxe-column v-if="hasAssetField('hostname')" title="主机名" min-width="150">
            <template #default="{ row }">
              <ProfileLink
                v-if="assetFor(row)?.hostname"
                kind="device"
                :object-key="row.key"
                :query="profileQuery()"
              >{{ assetFor(row)?.hostname }}</ProfileLink>
              <span v-else>-</span>
            </template>
          </vxe-column>
          <vxe-column v-if="hasAssetField('mac')" title="MAC" width="150">
            <template #default="{ row }">{{ assetFor(row)?.mac || "-" }}</template>
          </vxe-column>
          <vxe-column v-if="hasAssetField('vlan')" title="VLAN" width="80" align="right">
            <template #default="{ row }">{{ assetFor(row)?.vlan ?? "-" }}</template>
          </vxe-column>
          <vxe-column v-if="hasAssetField('live')" title="资产状态" width="150">
            <template #default="{ row }">
              <el-tooltip :content="assetStatus(row).reason" placement="top">
                <el-tag :type="assetStatus(row).tagType" size="small" effect="light">
                  <el-icon v-if="assetStatus(row).kind === 'online'"><CircleCheckFilled /></el-icon>
                  <el-icon v-else-if="assetStatus(row).kind === 'offline'"><CircleCloseFilled /></el-icon>
                  <el-icon v-else><QuestionFilled /></el-icon>
                  {{ assetStatus(row).label }}
                </el-tag>
              </el-tooltip>
            </template>
          </vxe-column>
          <vxe-column v-if="hasAssetField('inblacklist')" title="黑名单" width="80" align="center">
            <template #default="{ row }">
              <el-tag v-if="assetFor(row)?.inblacklist === 1" type="danger" size="small">是</el-tag>
              <span v-else>-</span>
            </template>
          </vxe-column>
          <vxe-column field="bytes_total" title="总流量" align="right" width="130" sortable>
            <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
          </vxe-column>
          <vxe-column field="bytes_in" title="下行" align="right" width="130" sortable>
            <template #default="{ row }">{{ formatBytes(row.bytes_in) }}</template>
          </vxe-column>
          <vxe-column field="bytes_out" title="上行" align="right" width="130" sortable>
            <template #default="{ row }">{{ formatBytes(row.bytes_out) }}</template>
          </vxe-column>
          <vxe-column field="flows" title="流数" align="right" width="90">
            <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
          </vxe-column>
          <vxe-column field="peers" title="独立对端" align="right" width="100">
            <template #default="{ row }">{{ formatNumber(row.peers ?? 0) }}</template>
          </vxe-column>
          <vxe-column field="domains" title="独立域名" align="right" width="100">
            <template #default="{ row }">{{ formatNumber(row.domains ?? 0) }}</template>
          </vxe-column>
          <vxe-column field="short_flows" title="短连接" align="right" width="90">
            <template #default="{ row }">{{ formatNumber(row.short_flows ?? 0) }}</template>
          </vxe-column>
          <vxe-column title="新设备" width="100" align="center">
            <template #default="{ row }">
              <el-tag v-if="isNew(row)" size="small" type="success" effect="plain">新</el-tag>
              <span v-else>-</span>
            </template>
          </vxe-column>
          <vxe-column title="当前下行" align="right" width="110">
            <template #default="{ row }">
              {{ assetRate(row, "in") != null ? formatRate(assetRate(row, "in")) : "-" }}
            </template>
          </vxe-column>
          <vxe-column title="当前上行" align="right" width="110">
            <template #default="{ row }">
              {{ assetRate(row, "out") != null ? formatRate(assetRate(row, "out")) : "-" }}
            </template>
          </vxe-column>
          <vxe-column field="pkts" title="包数" align="right" width="100" sortable>
            <template #default="{ row }">{{ formatNumber(row.pkts) }}</template>
          </vxe-column>
          <vxe-column field="avg_in_bps" title="平均下行" align="right" width="120">
            <template #default="{ row }">{{ formatRate(row.avg_in_bps) }}</template>
          </vxe-column>
          <vxe-column field="avg_out_bps" title="平均上行" align="right" width="120">
            <template #default="{ row }">{{ formatRate(row.avg_out_bps) }}</template>
          </vxe-column>
          <vxe-column title="操作" :width="narrow ? 60 : 90" fixed="right" align="center">
            <template #default="{ row }">
              <el-button link type="primary" @click.stop="openDetail(row)">详情</el-button>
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
.table-toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
}

.table-title {
  font-size: 13px;
  font-weight: 600;
}

.head-scope {
  font-size: 13px;
  font-weight: 600;
  color: var(--rp-subtle);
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

.devices-page {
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

.pager-wrap {
  padding: 10px 0;
  border-top: 1px solid var(--el-border-color-lighter);
}

</style>
