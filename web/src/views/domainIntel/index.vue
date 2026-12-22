<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import QnameCell from "./QnameCell.vue";
import AppPager from "@/components/AppPager/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";

import { computed, nextTick, onMounted, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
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
  getDevices,
  getDNSIntel,
  type DeviceRow,
  type DomainApp,
  type DomainIntelResult,
  type DomainIntelRow
} from "@/api/applog";
import {
  formatNumber,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab, profileTarget } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "DomainIntel" });

const router = useRouter();

const loading = ref(false);
const bgExporting = ref(false);
const devices = ref<DeviceRow[]>([]);
const data = ref<DomainIntelResult | null>(null);
const range = ref(defaultRange());
const filters = reactive({ sender: "" });
const page = ref(1);
const pageSize = ref(50);
const total = ref(0);
const tableRef = ref<InstanceType<typeof AppTable> | null>(null);
const expandedCells = reactive<Record<string, boolean>>({});
type ExpandCell = "apps" | "category" | "servers";

function cellKey(row: DomainIntelRow, cell: ExpandCell): string {
  return `${row.qname}|${cell}`;
}
function isExpanded(row: DomainIntelRow, cell: ExpandCell): boolean {
  return !!expandedCells[cellKey(row, cell)];
}
async function toggleCell(row: DomainIntelRow, cell: ExpandCell) {
  const next = !isExpanded(row, cell);
  if ((cell === "apps" || cell === "category") && hasMoreApps(row) && hasMoreCategories(row)) {
    // 同一行应用/分类都有多项时，任一列点击加号/减号都联动两列。
    expandedCells[cellKey(row, "apps")] = next;
    expandedCells[cellKey(row, "category")] = next;
  } else {
    expandedCells[cellKey(row, cell)] = next;
  }
  await nextTick();
  // vxe 不会在固定行高模式下自动测量行内多行内容，需显式重算当前行。
  await tableRef.value?.recalcRowHeight(row);
}

function onQnameResize(row: DomainIntelRow) {
  nextTick(() => tableRef.value?.recalcRowHeight(row));
}

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);
const rows = computed(() => data.value?.rows ?? []);
// 图表用全量 Top，不随表格分页变化。
const chartRows = computed(() => data.value?.top?.length ? data.value.top : rows.value);
const summary = computed(() => data.value?.summary);
const mode = useViewMode("domain-intel");
const { palette: chartPalette, semantic: chartSemantic, text: chartText, splitLine: chartSplit, tooltip: chartTooltip } = useChartTheme();

/** NX 率 × 查询量：定位"高频但解析失败"的域名，比排行更有判断价值。 */
const nxScatter = computed<EChartsCoreOption>(() => {
  const points = chartRows.value
    .filter(row => row.hits > 0)
    .slice(0, 40)
    .map(row => ({
      name: row.qname,
      value: [Math.max(1, row.hits), Number(((row.nxdomain / Math.max(1, row.hits)) * 100).toFixed(1)), row.devices],
      itemStyle: {
        color: row.nxdomain / Math.max(1, row.hits) > 0.3 ? chartPalette.value[5] : chartPalette.value[0],
        opacity: 0.8
      }
    }));
  return {
    grid: { top: 26, left: 8, right: 16, bottom: 26, containLabel: true },
    tooltip: {
      ...chartTooltip.value,
      formatter: (params: { name?: string; value: [number, number, number] }) =>
        `${params.name ?? ""}<br/>查询 ${formatNumber(params.value[0])}<br/>NX 率 ${params.value[1]}%<br/>设备 ${params.value[2]}`
    },
    xAxis: {
      type: "log",
      min: 1,
      name: "查询数",
      nameLocation: "middle",
      nameGap: 22,
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      splitLine: { show: false }
    },
    yAxis: {
      type: "value",
      max: 100,
      name: "NX 率 %",
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    series: [
      {
        type: "scatter",
        symbolSize: (value: number[]) => Math.max(8, Math.min(22, Math.sqrt(value[2]) * 4)),
        data: points
      }
    ]
  };
});

/** 趋势构成环形：新增/上升/下降/平稳。 */
const trendDonut = computed<DonutRow[]>(() => {
  const s = summary.value;
  if (!s || !s.total) return [];
  const created = s.created, up = s.up, down = s.down, flat = s.flat;
  const all = created + up + down + flat;
  if (!all) return [];
  return [
    { name: "新增", value: created, text: `${created}（${((created / all) * 100).toFixed(1)}%）`, color: chartSemantic.value.foam },
    { name: "上升", value: up, text: `${up}（${((up / all) * 100).toFixed(1)}%）`, color: chartSemantic.value.gold },
    { name: "下降", value: down, text: `${down}（${((down / all) * 100).toFixed(1)}%）`, color: chartSemantic.value.love },
    { name: "平稳", value: flat, text: `${flat}（${((flat / all) * 100).toFixed(1)}%）`, color: chartSemantic.value.muted }
  ].filter(part => part.value > 0);
});

const hotRank = computed<RankRow[]>(() => {
  const list = chartRows.value
    .slice()
    .sort((a, b) => Number(b.hits ?? 0) - Number(a.hits ?? 0))
    .slice(0, 10);
  const top = Math.max(...list.map(row => row.hits), 1);
  return list.map((row, idx) => ({
    key: row.qname || String(idx),
    label: row.qname,
    value: formatNumber(row.hits),
    pct: (row.hits / top) * 100,
    share: `${trend(row).text} · ${row.devices} 台设备`,
    color: row.prev_hits === 0 && row.hits > 0 ? "var(--rp-foam)" : row.change > 0.2 ? "var(--rp-gold)" : row.change < -0.2 ? "var(--rp-love)" : "var(--rp-c1)"
  }));
});

/** 查询变化 Top10：按相对上一窗口的查询量绝对变化取 Top，再按涨跌排序展示。 */
const movers = computed(() =>
  (data.value?.movers ?? [])
    .slice()
    .sort((a, b) => Number(b.delta ?? 0) - Number(a.delta ?? 0))
);

const moversChart = computed<EChartsCoreOption>(() => {
  const list = movers.value;
  return {
    grid: { top: 8, left: 8, right: 64, bottom: 4, containLabel: true },
    tooltip: {
      ...chartTooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: unknown) => {
        const item = (Array.isArray(params) ? params[0] : params) as { dataIndex?: number } | undefined;
        const row = list[item?.dataIndex ?? 0];
        if (!row) return "";
        const change = signedNumber(Number(row.delta ?? 0));
        const kind = row.prev_hits === 0 && row.hits > 0 ? "（新增）" : "";
        return `${row.qname}<br/>当前查询 ${formatNumber(row.hits)}<br/>上一窗口 ${formatNumber(row.prev_hits)}<br/>变化 ${change}${kind}`;
      }
    },
    xAxis: {
      type: "value",
      axisLabel: { color: chartText.value, fontSize: 10, formatter: (value: number) => signedNumber(value), hideOverlap: true },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: list.map(row => row.qname),
      axisLabel: {
        color: chartText.value,
        fontSize: 10,
        formatter: (value: string) => (value.length > 24 ? `${value.slice(0, 24)}…` : value)
      },
      axisLine: { show: false },
      axisTick: { show: false }
    },
    series: [
      {
        name: "查询变化",
        type: "bar",
        barMaxWidth: 14,
        data: list.map(row => ({
          value: Number(row.delta ?? 0),
          itemStyle: { color: deltaColor(row.delta) },
          label: {
            show: true,
            // 窄卡片里负值标签放左侧会压到域名，放在 0 轴右侧（负值条形右端）
            position: "right",
            color: chartText.value,
            fontSize: 10,
            formatter: signedNumber(Number(row.delta ?? 0))
          }
        }))
      }
    ]
  };
});

const counts = computed(() => ({
  created: summary.value?.created ?? 0,
  up: summary.value?.up ?? 0,
  down: summary.value?.down ?? 0
}));

const appSourceLabels: Record<string, string> = { domain: "域名库", feature: "特征库" };

function hasFeatureSource(app: DomainApp): boolean {
  return (app.sources ?? []).includes("feature");
}
function sortedApps(row: DomainIntelRow): DomainApp[] {
  return (row.apps ?? []).slice().sort((a, b) =>
    Number(hasFeatureSource(b)) - Number(hasFeatureSource(a)) ||
    b.hits - a.hits || b.flows - a.flows || a.app_id - b.app_id
  );
}
function topApp(row: DomainIntelRow): DomainApp | undefined {
  return sortedApps(row)[0];
}
function appName(row: DomainIntelRow): string {
  return topApp(row)?.app_name || "-";
}
function appCategory(row: DomainIntelRow): string {
  return topApp(row)?.app_category || "-";
}
function appExpansionItems(row: DomainIntelRow): Array<{ label: string; app_id: number }> {
  const apps = sortedApps(row);
  const items: Array<{ label: string; app_id: number }> = [];
  for (const [source, label] of [["feature", "特征库"], ["domain", "域名库"]]) {
    for (const app of apps) {
      if ((app.sources ?? []).includes(source)) items.push({ label: `${app.app_name || "-"} · ${label}`, app_id: app.app_id });
    }
  }
  for (const app of apps) {
    for (const source of app.sources ?? []) {
      if (source !== "feature" && source !== "domain") {
        items.push({ label: `${app.app_name || "-"} · ${appSourceLabels[source] ?? source}`, app_id: app.app_id });
      }
    }
  }
  return items;
}

function hasMoreApps(row: DomainIntelRow): boolean {
  return appExpansionItems(row).length > 1;
}
function categoryList(row: DomainIntelRow): string[] {
  const out: string[] = [];
  for (const app of sortedApps(row)) {
    const category = app.app_category || "-";
    if (!out.includes(category)) out.push(category);
  }
  return out;
}
function hasMoreCategories(row: DomainIntelRow): boolean {
  return categoryList(row).length > 1;
}
function serverText(row: DomainIntelRow): string {
  return row.dns_servers?.[0]?.peer || "-";
}
function hasMoreServers(row: DomainIntelRow): boolean {
  return (row.dns_servers?.length ?? 0) > 1;
}
function qtypeText(row: DomainIntelRow): string {
  const map: Record<number, string> = {
    1: "A", 2: "NS", 5: "CNAME", 6: "SOA", 12: "PTR", 15: "MX", 16: "TXT",
    28: "AAAA", 33: "SRV", 65: "HTTPS", 255: "ANY"
  };
  const names = (row.qtypes ?? []).map(q => map[q] ?? String(q));
  return names.length ? names.join(" / ") : "-";
}

function signedNumber(value: number): string {
  return `${value > 0 ? "+" : ""}${formatNumber(value)}`;
}

function deltaColor(value: number): string {
  return Number(value ?? 0) >= 0 ? chartSemantic.value.foam : chartSemantic.value.love;
}

function trend(row: { hits: number; prev_hits: number; change: number }): { text: string; type: "success" | "danger" | "info" | "warning" } {
  if (row.prev_hits === 0 && row.hits > 0) return { text: "新增", type: "success" };
  if (row.change > 0.2) return { text: `↑ ${(row.change * 100).toFixed(0)}%`, type: "warning" };
  if (row.change < -0.2) return { text: `↓ ${(Math.abs(row.change) * 100).toFixed(0)}%`, type: "danger" };
  return { text: "平稳", type: "info" };
}

function nxRate(row: { nxdomain: number; hits: number }): string {
  if (!row.hits) return "0%";
  return `${((row.nxdomain / row.hits) * 100).toFixed(1)}%`;
}

function linkRate(row: { linked: number; answers: number }): string {
  if (!row.answers) return "-";
  return `${((row.linked / row.answers) * 100).toFixed(0)}%`;
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function onDomainRank(row: { key?: string }) {
  if (row.key) openProfileTab(router, "domain", row.key, profileQuery());
}

function onNxScatterClick(params: unknown) {
  const qname = (params as { name?: string })?.name;
  if (qname) openProfileTab(router, "domain", qname, profileQuery());
}

function onMoversClick(params: unknown) {
  const item = (Array.isArray(params) ? params[0] : params) as { name?: string } | undefined;
  if (item?.name) openProfileTab(router, "domain", item.name, profileQuery());
}

function domainHref(row: DomainIntelRow): string {
  return router.resolve(profileTarget("domain", row.qname, profileQuery())).href;
}

function goDomain(row: DomainIntelRow) {
  if (!row.qname) return;
  openProfileTab(router, "domain", row.qname, profileQuery());
}

async function load() {
  loading.value = true;
  try {
    data.value = await getDNSIntel({
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      page: page.value,
      limit: pageSize.value
    });
    total.value = data.value?.total ?? 0;
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
  await nextTick();
  // 域名过长会换行，逐行测量避免固定行高导致换行文字压到下一行。
  await tableRef.value?.recalcRowHeights?.(rows.value);
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  page.value = 1;
  load();
}

function reset(payload: { from: string; to: string }) {
  filters.sender = "";
  range.value = { ...payload };
  page.value = 1;
  load();
}

function changePage(next: number) {
  page.value = next;
  load();
}

function changeSize(size: number) {
  pageSize.value = size;
  page.value = 1;
  load();
}

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

async function exportBackground() {
  bgExporting.value = true;
  try {
    await createExportJob("domain-intel", {
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender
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
  <div class="domain-page single-table-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="reset">
      <el-form-item label="设备">
        <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button :loading="bgExporting" @click="exportBackground">后台导出</el-button>
      </el-form-item>
    </QueryForm>

    <div class="kpi-grid">
      <KpiCard label="新增域名" :value="formatNumber(counts.created)" hint="上一窗口无查询" color="var(--rp-foam)" />
      <KpiCard label="上升域名" :value="formatNumber(counts.up)" hint="查询 +20% 以上" color="var(--rp-gold)" />
      <KpiCard label="下降域名" :value="formatNumber(counts.down)" hint="查询 −20% 以上" color="var(--rp-love)" />
      <KpiCard label="域名总数" :value="formatNumber(total)" hint="当前窗口全部域名" color="var(--rp-c1)" />
    </div>

    <template v-if="mode === 'chart'">
      <div class="dn-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="趋势构成" hint="vs 上一窗口" detail="对比当前窗口与上一等长窗口，将域名分为新增、上升、下降、平稳四类。" />
          </template>
          <DonutCard fill :rows="trendDonut" :height="230" />
        </el-card>
        <el-card shadow="never" class="panel rank-card">
          <template #header>
            <ChartHead
              title="域名排行"
              hint="颜色=趋势"
              detail="按查询次数排序取前 10；颜色表示趋势：新增、上升 >20%、下降 >20%、平稳。"
            />
          </template>
          <div class="rank-with-legend">
            <div class="trend-legend">
              <span><i style="background: var(--rp-foam)" />新增</span>
              <span><i style="background: var(--rp-gold)" />上升 &gt;20%</span>
              <span><i style="background: var(--rp-love)" />下降 &gt;20%</span>
              <span><i style="background: var(--rp-c1)" />平稳</span>
            </div>
            <div class="rank-chart">
              <RankBars :rows="hotRank" :limit="10" @select="onDomainRank" />
            </div>
          </div>
        </el-card>
      </div>
      <div class="quality-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="查询质量" hint="红点=NX>30%" detail="横轴为查询次数，纵轴为 NXDOMAIN 比例；红点表示 NX 率 >30%，泡泡大小表示设备数。" />
          </template>
          <ReChart :option="nxScatter" :loading="loading" fill @chart-click="onNxScatterClick" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="查询变化 Top 10" hint="对比上一窗口" detail="按当前窗口与上一窗口的查询量绝对变化取前 10；正值表示增加，负值表示减少，新增域名在提示中标注。" />
          </template>
          <ReChart v-if="movers.length" :option="moversChart" :loading="loading" fill @chart-click="onMoversClick" />
          <div v-else class="chart-empty">暂无可比较的变化数据</div>
        </el-card>
      </div>
    </template>

    <el-card shadow="never" class="table-card">
      <div class="table-fill">
        <AppTable ref="tableRef" :data="rows" :loading="loading" height="100%" size="medium" :show-overflow="false" :virtual-x="false" empty-text="暂无 DNS 数据">
          <vxe-column field="qname" title="域名" min-width="240" :show-overflow="false">
            <template #default="{ row }">
              <QnameCell :text="row.qname" :href="domainHref(row)" @resize="onQnameResize(row)" />
            </template>
          </vxe-column>
          <vxe-column title="应用" min-width="220" :show-overflow="false">
            <template #default="{ row }">
              <div class="cell-lines">
                <template v-if="isExpanded(row, 'apps')">
                  <div v-for="(item, i) in appExpansionItems(row)" :key="i" class="cell-line">
                    <ProfileLink kind="app" :object-key="item.app_id" :query="profileQuery()">
                      {{ item.label }}
                    </ProfileLink>
                    <button
                      v-if="i === appExpansionItems(row).length - 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleCell(row, 'apps')"
                    >−</button>
                  </div>
                </template>
                <template v-else>
                  <div class="cell-head">
                    <ProfileLink kind="app" :object-key="topApp(row)?.app_id" :query="profileQuery()">
                      {{ appName(row) }}
                    </ProfileLink>
                    <button v-if="hasMoreApps(row)" type="button" class="cell-toggle" @click.stop="toggleCell(row, 'apps')">+</button>
                  </div>
                </template>
              </div>
            </template>
          </vxe-column>
          <vxe-column title="分类" width="130" :show-overflow="false">
            <template #default="{ row }">
              <div class="cell-lines">
                <template v-if="isExpanded(row, 'category')">
                  <div v-for="(category, i) in categoryList(row)" :key="category" class="cell-line">
                    {{ category }}
                    <button
                      v-if="i === categoryList(row).length - 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleCell(row, 'category')"
                    >−</button>
                  </div>
                </template>
                <template v-else>
                  <div class="cell-head">
                    <span>{{ appCategory(row) }}</span>
                    <button v-if="hasMoreCategories(row)" type="button" class="cell-toggle" @click.stop="toggleCell(row, 'category')">+</button>
                  </div>
                </template>
              </div>
            </template>
          </vxe-column>
          <vxe-column title="DNS 服务器" min-width="280" :show-overflow="false">
            <template #default="{ row }">
              <div class="cell-lines">
                <template v-if="isExpanded(row, 'servers')">
                  <div v-for="(srv, i) in row.dns_servers ?? []" :key="srv.peer" class="cell-line">
                    <ProfileLink kind="peer" :object-key="srv.peer" :query="profileQuery()">{{ srv.peer }}</ProfileLink>
                    · {{ formatNumber(srv.hits) }} 次
                    <button
                      v-if="i === (row.dns_servers?.length ?? 0) - 1"
                      type="button"
                      class="cell-toggle"
                      @click.stop="toggleCell(row, 'servers')"
                    >−</button>
                  </div>
                </template>
                <template v-else>
                  <div class="cell-head">
                    <ProfileLink
                      v-if="row.dns_servers?.[0]?.peer"
                      kind="peer"
                      :object-key="row.dns_servers[0].peer"
                      :query="profileQuery()"
                    >{{ serverText(row) }}</ProfileLink>
                    <span v-else>-</span>
                    <button v-if="hasMoreServers(row)" type="button" class="cell-toggle" @click.stop="toggleCell(row, 'servers')">+</button>
                  </div>
                </template>
              </div>
            </template>
          </vxe-column>
          <vxe-column title="查询类型" width="200">
            <template #default="{ row }">{{ qtypeText(row) }}</template>
          </vxe-column>
          <vxe-column field="hits" title="当前查询" width="110" align="right">
            <template #default="{ row }">{{ formatNumber(row.hits) }}</template>
          </vxe-column>
          <vxe-column field="prev_hits" title="上一窗口" width="110" align="right">
            <template #default="{ row }">{{ formatNumber(row.prev_hits) }}</template>
          </vxe-column>
          <vxe-column title="趋势" width="110">
            <template #default="{ row }">
              <el-tag :type="trend(row).type" size="small">{{ trend(row).text }}</el-tag>
            </template>
          </vxe-column>
          <vxe-column field="devices" title="设备数" width="90" align="right" />
          <vxe-column title="NXDOMAIN" width="110" align="right">
            <template #default="{ row }">{{ nxRate(row) }}</template>
          </vxe-column>
          <vxe-column title="DNS→flow" width="110" align="right">
            <template #default="{ row }">{{ linkRate(row) }}</template>
          </vxe-column>
          <vxe-column field="answers" title="应答数" width="100" align="right">
            <template #default="{ row }">{{ formatNumber(row.answers) }}</template>
          </vxe-column>
          <vxe-column title="操作" width="80" fixed="right" align="center">
            <template #default="{ row }">
              <el-button link type="primary" @click.stop="goDomain(row)">画像</el-button>
            </template>
          </vxe-column>
          <template #dock>
            <AppPager
              :page="page"
              :page-size="pageSize"
              :total="total"
              :page-sizes="[50, 100, 200]"
              @prev="changePage(Math.max(1, page - 1))"
              @next="changePage(page + 1)"
              @page-change="changePage"
              @size-change="changeSize"
            />
          </template>
        </AppTable>
      </div>
    </el-card>
  </div>
</template>

<style scoped>
/* 图表卡片固定高度；表格卡片另行处理，不受此限。 */
.dn-grid > .el-card > :deep(.el-card__body) {
  flex: 0 0 332px;
  height: 332px;
  min-height: 0;
  max-height: 332px;
}

.dn-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.quality-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.quality-grid > .el-card > :deep(.el-card__body) {
  flex: 0 0 280px;
  height: 280px;
  min-height: 0;
  max-height: 280px;
}

.dn-grid > .rank-card > :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.rank-with-legend {
  display: flex;
  flex-direction: column;
  height: 100%;
  min-height: 0;
}

.trend-legend {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: center;
  margin-bottom: 6px;
  color: var(--rp-subtle);
  font-size: 11px;
}

.trend-legend span {
  display: inline-flex;
  gap: 4px;
  align-items: center;
  white-space: nowrap;
}

.trend-legend i {
  display: inline-block;
  width: 7px;
  height: 7px;
  border-radius: 2px;
}

.rank-chart {
  flex: 1;
  min-height: 0;
}

.rank-chart :deep(.re-chart) {
  height: 100% !important;
}

.chart-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  min-height: 180px;
  color: var(--app-text-secondary);
  font-size: 12px;
}

@media (max-width: 820px) {
  .dn-grid,
  .quality-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

.panel :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

.domain-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  /* 固定视口高、内部滚动：表格卡片才能拿到确定高度并填满 */
  height: calc(100vh - var(--app-header-height, 52px));
  min-height: 0;
  overflow-y: auto;
  padding: 16px;
}
.kpi-row {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.kpi-card {
  border-radius: var(--rp-radius-card);
}
.kpi-label {
  color: var(--app-text-secondary);
  font-size: 12px;
}
.kpi-value {
  margin-top: 6px;
  font-size: 22px;
  font-weight: 600;
}
/* 表格卡片填满剩余高度（图表卡片固定 332px，表格另算） */
.table-card {
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.table-card :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  flex: 1 1 auto;
  min-height: 0;
  padding-bottom: 0;
}

.table-fill {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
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
