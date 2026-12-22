<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import StackBar, { type StackSegment } from "@/components/StackBar/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import {
  getDevices,
  getIdentification,
  type DeviceRow,
  type IdentificationResult,
  type IdentificationSourceRow
} from "@/api/applog";
import {
  formatBytes,
  formatNumber,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "IdentificationCoverage" });

const router = useRouter();
const loading = ref(false);
const devices = ref<DeviceRow[]>([]);
const range = ref(defaultRange());
const filters = reactive({ sender: "" });
const data = ref<IdentificationResult | null>(null);
const mode = useViewMode("identification");

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);

const rate = (value?: number) => `${((value ?? 0) * 100).toFixed(1)}%`;

function sourceLabel(source?: string): string {
  const labels: Record<string, string> = {
    legacy: "旧数据",
    none: "未识别",
    sni: "SNI",
    host: "Host",
    dns: "DNS",
    quic: "QUIC",
    url: "URL",
    ipmap: "IP 映射"
  };
  return labels[source ?? ""] ?? (source || "-");
}

function sourceColor(source: string): string {
  const map: Record<string, string> = {
    sni: "var(--rp-c1)",
    host: "var(--rp-c2)",
    dns: "var(--rp-c3)",
    quic: "var(--rp-c4)",
    url: "var(--rp-c5)",
    ipmap: "var(--rp-c6)",
    none: "var(--rp-love)",
    legacy: "var(--rp-hl-med)"
  };
  return map[source] ?? "var(--rp-c7)";
}

function sourceStack(rows: IdentificationSourceRow[]): StackSegment[] {
  const total = rows.reduce((sum, row) => sum + Number(row.flows ?? 0), 0) || 1;
  return rows.map(row => ({
    label: sourceLabel(row.source),
    value: Number(row.flows ?? 0),
    text: `${formatNumber(Number(row.flows ?? 0))}（${rate(row.share)}）`,
    color: sourceColor(String(row.source))
  }));
}

const appStack = computed(() => sourceStack(data.value?.app_sources ?? []));
const domainStack = computed(() => sourceStack(data.value?.domain_sources ?? []));

const unknownRank = computed(() => {
  const rows = [...(data.value?.unknown_top ?? [])].sort(
    (a, b) => Number(b.flows ?? 0) - Number(a.flows ?? 0)
  );
  const total = rows.reduce((sum, row) => sum + Number(row.flows ?? 0), 0) || 1;
  const top = Math.max(...rows.map(row => Number(row.flows ?? 0)), 1);
  return rows.slice(0, 10).map((row, idx) => ({
    key: row.key || String(idx),
    label: row.label || row.key,
    value: formatNumber(Number(row.flows ?? 0)),
    pct: (Number(row.flows ?? 0) / top) * 100,
    share: `${formatBytes(Number(row.bytes_total ?? 0))} · ${((Number(row.flows ?? 0) / total) * 100).toFixed(1)}%`,
    color: "var(--rp-c1)"
  }));
});

/** 设备识别覆盖率配色：≥50% 蓝、30–50% 绿、10–30% 橙、<10% 黄。 */
function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function onDeviceChart(row: RankRow) {
  if (row.key) openProfileTab(router, "device", row.key, profileQuery());
}

function coverageColor(rate: number): string {
  if (rate >= 0.5) return "var(--rp-c1)";
  if (rate >= 0.3) return "var(--rp-c2)";
  if (rate >= 0.1) return "var(--rp-c4)";
  return "var(--rp-c7)";
}

/** 设备识别覆盖：按流量取前 10 台，右侧标注双未知条数。 */
const deviceCoverRank = computed(() =>
  [...(data.value?.devices ?? [])]
    .sort((a, b) => Number(b.flows ?? 0) - Number(a.flows ?? 0))
    .slice(0, 10)
    .map((row, index) => {
      const rate = Number(row.app_rate ?? 0);
      return {
        key: row.dev || String(index),
        label: row.dev,
        value: `${(rate * 100).toFixed(1)}%`,
        pct: rate * 100,
        share: `双未知 ${formatNumber(Number(row.double_unknown ?? 0))}`,
        color: coverageColor(rate)
      };
    })
    // Top8 按流量挑选，展示时按识别率从大到小排列，条形长度即排序
    .sort((a, b) => b.pct - a.pct)
);

/** 双未知设备：按双未知会话数排序，与「设备识别覆盖」形成率 / 量的互补视角。 */
const unknownDeviceRank = computed(() => {
  const rows = [...(data.value?.devices ?? [])].filter(row => Number(row.double_unknown ?? 0) > 0);
  rows.sort((a, b) => Number(b.double_unknown ?? 0) - Number(a.double_unknown ?? 0));
  const top = Math.max(...rows.map(row => Number(row.double_unknown ?? 0)), 1);
  return rows.slice(0, 10).map((row, index) => ({
    key: row.dev || String(index),
    label: row.dev,
    value: formatNumber(Number(row.double_unknown ?? 0)),
    pct: (Number(row.double_unknown ?? 0) / top) * 100,
    share: `识别率 ${(Number(row.app_rate ?? 0) * 100).toFixed(1)}% · ${formatNumber(Number(row.flows ?? 0))} 会话`,
    color: "var(--rp-c5)"
  }));
});

const insights = computed<InsightItem[]>(() => {
  const d = data.value;
  if (!d) return [];
  return [
    {
      label: "总会话",
      value: formatNumber(d.flows),
      hint: `${formatBytes(d.bytes_total)} · 样本`,
      color: "var(--rp-c1)"
    },
    {
      label: "应用识别率",
      value: rate(d.app_rate),
      hint: `${formatNumber(d.app_covered)} / ${formatNumber(d.modern_flows)} 条有 source`,
      color: d.app_rate >= 0.8 ? "var(--rp-foam)" : "var(--rp-gold)"
    },
    {
      label: "域名识别率",
      value: rate(d.domain_rate),
      hint: `${formatNumber(d.domain_covered)} / ${formatNumber(d.modern_flows)} 条有 source`,
      color: d.domain_rate >= 0.8 ? "var(--rp-foam)" : "var(--rp-gold)"
    },
    {
      label: "双未知",
      value: rate(d.double_unknown_rate),
      hint: `${formatNumber(d.double_unknown)} 条有效 source · 旧数据 ${formatNumber(d.legacy)} 条`,
      color: "var(--rp-c3)"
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
    data.value = await getIdentification({
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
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
  void load();
}

function reset(payload: { from: string; to: string }) {
  filters.sender = "";
  range.value = { ...payload };
  void load();
}

onMounted(async () => {
  await loadDevices();
  await load();
});
</script>

<template>
  <div class="identification-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="reset">
      <el-form-item label="设备">
        <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </QueryForm>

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
        <el-card shadow="never" class="panel src-panel">
          <template #header>
            <ChartHead
              title="来源构成"
              hint="100%堆叠"
              detail="识别覆盖率按 flow 事件统计：app_source/domain_source 为 none 表示明确未识别，NULL 表示旧数据没有该字段，两者不能合并。flow 可能按 1/N 采样且受 flow_min_bytes 过滤，绝对数是样本估算；页面目标是看清未知流量去向，不是追求 100% 识别率。"
            />
          </template>
          <div class="src-block">
            <p class="side-label">应用识别</p>
            <StackBar :segments="appStack" :height="20" />
            <p class="side-label">域名识别</p>
            <StackBar :segments="domainStack" :height="20" />
          </div>
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="设备识别覆盖"
              hint="应用识别率"
              detail="按设备统计应用、域名识别覆盖率（已识别会话数 / 该设备全部会话数）。可视化取应用识别率，按总会话量取 Top10；条形长度=应用识别率，右侧展示双未知会话数；颜色为 ≥50% 蓝、30%–50% 绿、10%–30% 橙、<10% 黄。"
            />
          </template>
          <RankBars :rows="deviceCoverRank" :limit="10" @select="onDeviceChart" />
        </el-card>
      </div>

      <div class="viz-grid-2">
        <el-card shadow="never" class="panel unknown-panel">
          <template #header>
            <ChartHead
              title="未知流量"
              hint="双未知会话"
              detail="双未知：同一条 flow 的应用和域名都没有识别结果，即 app_source 与 domain_source 均明确为 none；NULL 是旧数据没有该字段，不混入双未知。"
            />
          </template>
          <RankBars :rows="unknownRank" :limit="10" :clickable="false" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="双未知设备"
              hint="双未知会话"
              detail="双未知率 = 双未知会话数 / 有 app_source 或 domain_source 的现代会话数；这里按双未知会话数取前 10 台设备。"
            />
          </template>
          <RankBars :rows="unknownDeviceRank" :limit="10" @select="onDeviceChart" />
        </el-card>
      </div>
    </template>

    <template v-if="mode === 'table'">

    <div class="grid">
      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="应用识别来源" hint="flow 事件" detail="按 app_source 统计；none 表示明确未识别，NULL 表示旧数据没有该字段。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable :data="data?.app_sources ?? []" :loading="loading" height="100%" size="small" show-overflow
            empty-text="暂无来源数据">
            <vxe-column field="source" title="来源" min-width="150">
              <template #default="{ row }">{{ sourceLabel(row.source) }}</template>
            </vxe-column>
            <vxe-column field="flows" title="会话" width="100" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="bytes_total" title="流量" width="110" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
            </vxe-column>
            <vxe-column title="占比" width="90" align="right">
              <template #default="{ row }">{{ rate(row.share) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>

      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="域名识别来源" hint="flow 事件" detail="按 domain_source 统计；none 表示明确未识别，NULL 表示旧数据没有该字段。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable :data="data?.domain_sources ?? []" :loading="loading" height="100%" size="small" show-overflow
            empty-text="暂无来源数据">
            <vxe-column field="source" title="来源" min-width="150">
              <template #default="{ row }">{{ sourceLabel(row.source) }}</template>
            </vxe-column>
            <vxe-column field="flows" title="会话" width="100" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="bytes_total" title="流量" width="110" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
            </vxe-column>
            <vxe-column title="占比" width="90" align="right">
              <template #default="{ row }">{{ rate(row.share) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>
    </div>

    <div class="grid">
      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="未知流量（proto / dport）" hint="按会话数" detail="同一条 flow 的应用和域名均明确未识别的会话，按 proto / dport 汇总。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable :data="data?.unknown_top ?? []" :loading="loading" height="100%" size="small" show-overflow
            empty-text="没有未知流量">
            <vxe-column field="label" title="协议 / 端口" min-width="180" />
            <vxe-column field="flows" title="会话" width="100" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column field="bytes_total" title="流量" width="120" align="right">
              <template #default="{ row }">{{ formatBytes(row.bytes_total) }}</template>
            </vxe-column>
          </AppTable>
        </div>
      </el-card>

      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead title="设备识别覆盖" hint="按设备" detail="应用、域名识别覆盖率 = 已识别会话数 / 该设备全部会话数。" :fullscreen="false" />
        </template>
        <div class="table-fill">
          <AppTable :data="data?.devices ?? []" :loading="loading" height="100%" size="small" show-overflow
            empty-text="暂无设备数据">
            <vxe-column field="dev" title="内网 IP" min-width="140">
              <template #default="{ row }">
                <ProfileLink kind="device" :object-key="row.dev" :query="profileQuery()">{{ row.dev || "-" }}</ProfileLink>
              </template>
            </vxe-column>
            <vxe-column field="flows" title="会话" width="80" align="right">
              <template #default="{ row }">{{ formatNumber(row.flows) }}</template>
            </vxe-column>
            <vxe-column title="应用覆盖" width="100" align="right">
              <template #default="{ row }">{{ rate(row.app_rate) }}</template>
            </vxe-column>
            <vxe-column title="域名覆盖" width="100" align="right">
              <template #default="{ row }">{{ rate(row.domain_rate) }}</template>
            </vxe-column>
            <vxe-column field="double_unknown" title="双未知" width="90" align="right" />
          </AppTable>
        </div>
      </el-card>
    </div>
    </template>
  </div>
</template>

<style scoped>
.identification-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  padding: 16px;
  overflow-y: auto;
  box-sizing: border-box;
}

.caveat {
  flex: none;
  align-items: flex-start;
  border-radius: var(--rp-radius-card);
  padding: 14px 16px;
}

.caveat :deep(.el-alert__description) {
  margin-top: 4px;
  line-height: 1.6;
  white-space: normal;
}

.grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  flex: none;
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

.src-panel {
  height: auto;
  min-height: 260px;
}

.src-block {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 16px;
  justify-content: center;
  padding: 8px 20px;
}

.side-label {
  margin: 0;
  font-size: 11px;
  color: var(--rp-subtle);
}

/* 可视化卡片放大 25%（基准 300px），图表按容器高度自适应 */
.viz-grid-2 .panel,
.unknown-panel {
  height: 375px;
}

.panel {
  height: 300px;
  border-radius: var(--rp-radius-card);
}

.panel :deep(.el-card__header) {
  padding: 14px 16px;
  font-size: 13px;
  font-weight: 600;
}

.panel :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  height: calc(100% - 42px);
  min-height: 0;
  padding: 0;
}

.table-fill {
  height: 100%;
}

@media (max-width: 980px) {
  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
