<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import { useChartTheme } from "@/utils/chartTheme";
import { getAnomalies, getDevices, type AnomalyItem, type DeviceRow } from "@/api/applog";
import {
  formatNumber,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab, type ProfileKind } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "Anomalies" });

const router = useRouter();
const loading = ref(false);
const devices = ref<DeviceRow[]>([]);
const items = ref<AnomalyItem[]>([]);
const range = ref(defaultRange());
const filters = reactive({ sender: "" });

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);
const criticalCount = computed(() => items.value.filter(i => i.severity === "critical").length);
const warnCount = computed(() => items.value.filter(i => i.severity === "warn").length);

const mode = useViewMode("anomalies");
const { semantic } = useChartTheme();

/** 严重度环形。 */
const severityDonut = computed<DonutRow[]>(() => {
  const counts = {
    critical: items.value.filter(item => item.severity === "critical").length,
    warn: items.value.filter(item => item.severity === "warn").length,
    info: items.value.filter(item => item.severity === "info").length
  };
  const total = counts.critical + counts.warn + counts.info;
  if (!total) return [];
  return [
    { name: "严重", value: counts.critical, text: `${counts.critical}（${((counts.critical / total) * 100).toFixed(1)}%）`, color: semantic.value.love },
    { name: "关注", value: counts.warn, text: `${counts.warn}（${((counts.warn / total) * 100).toFixed(1)}%）`, color: semantic.value.gold },
    { name: "提示", value: counts.info, text: `${counts.info}（${((counts.info / total) * 100).toFixed(1)}%）`, color: semantic.value.muted }
  ].filter(part => part.value > 0);
});

/** 类型分布排行。 */
const kindRank = computed<RankRow[]>(() => {
  const counts = new Map<string, number>();
  items.value.forEach(item => counts.set(item.kind, (counts.get(item.kind) ?? 0) + 1));
  const list = [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
  const top = Math.max(...list.map(([, value]) => value), 1);
  return list.map(([kind, value], idx) => ({
    key: kind || String(idx),
    label: kindLabel[kind] ?? kind,
    value: formatNumber(value),
    pct: (value / top) * 100,
    color: "var(--rp-c3)"
  }));
});

type AnomalyProfile = { kind: ProfileKind; key: string };
type EntityGroup = { key: string; label: string; count: number; critical: boolean; profile?: AnomalyProfile };

/** 对象 Top（异常次数）。有画像身份的对象按 kind+key 分组，避免同名对象被合并后跳到错误画像。 */
const entityGroups = computed<EntityGroup[]>(() => {
  const groups = new Map<string, EntityGroup>();
  items.value.forEach(item => {
    const profile = anomalyProfile(item);
    const key = profile ? `${profile.kind}:${profile.key}` : `entity:${item.entity}`;
    let group = groups.get(key);
    if (!group) {
      group = { key, label: item.entity || profile?.key || "", count: 0, critical: false, profile: profile ?? undefined };
      groups.set(key, group);
    }
    group.count += 1;
    group.critical = group.critical || item.severity === "critical";
  });
  return [...groups.values()];
});

const entityProfiles = computed(() => {
  const map = new Map<string, AnomalyProfile>();
  entityGroups.value.forEach(group => {
    if (group.profile) map.set(group.key, group.profile);
  });
  return map;
});

function onEntitySelect(row: RankRow) {
  const profile = entityProfiles.value.get(row.key);
  if (profile) openProfileTab(router, profile.kind, profile.key, profileQuery());
}

const entityRank = computed<RankRow[]>(() => {
  const list = [...entityGroups.value].sort((a, b) => b.count - a.count).slice(0, 10);
  const top = Math.max(...list.map(entry => entry.count), 1);
  return list.map((entry, idx) => ({
    key: entry.key || String(idx),
    label: entry.label,
    value: formatNumber(entry.count),
    pct: (entry.count / top) * 100,
    color: entry.critical ? "var(--rp-love)" : "var(--rp-gold)"
  }));
});

const pageInsights = computed<InsightItem[]>(() => {
  const counts = new Map<string, number>();
  items.value.forEach(item => {
    counts.set(item.kind, (counts.get(item.kind) ?? 0) + 1);
  });
    const kinds = [...counts.entries()].sort((a, b) => b[1] - a[1]);
  return [
    {
      label: "异常总数",
      value: formatNumber(items.value.length),
      hint: "当前窗口",
      color: "var(--rp-c1)"
    },
    {
      label: "需关注",
      value: formatNumber(criticalCount.value + warnCount.value),
      hint: criticalCount.value ? `${criticalCount.value} 条 critical，建议优先处理` : warnCount.value ? "建议优先处理" : "暂无高危项",
      color: "var(--rp-gold)"
    },
    {
      label: "类型分布",
      value: kinds[0] ? `${kindLabel[kinds[0][0]] ?? kinds[0][0]} 最多` : "暂无异常",
      hint: kinds.map(([kind, value]) => `${kindLabel[kind] ?? kind} ${value}`).join(" · ") || "当前窗口无数据",
      color: "var(--rp-c2)"
    },
    {
      label: "时间范围",
      value: range.value.from.slice(5, 16).replace("T", " "),
      hint: `至 ${range.value.to.slice(5, 16).replace("T", " ")}`,
      color: "var(--rp-c3)"
    }
  ];
});

const kindLabel: Record<string, string> = {
  retrans: "重传",
  rtt: "时延",
  fanout: "Fan-out",
  mac_conflict: "IP↔MAC",
  ip_conflict: "MAC↔IP",
  nxdomain: "NXDOMAIN",
  dns_timeout: "DNS 超时",
  dns_slow: "DNS 慢解析",
  dns_upstream_timeout: "上游 DNS 超时",
  dns_upstream_nx: "上游 NXDOMAIN",
  dns_failure: "DNS 失败",
  dns_pairing: "DNS 配对",
  dns_legacy_mixed: "DNS 旧数据",
  dns_client_fanout: "DNS 客户端扇出",
  tcp_rst: "TCP RST",
  qoe_missing: "QoE 缺失",
  traffic_flow_join: "策略↔flow",
  rate_validity: "速率有效性",
  identification_coverage: "识别覆盖"
};

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function anomalyProfile(item: AnomalyItem): AnomalyProfile | null {
  if (item.entity_kind && item.entity_key) {
    return { kind: item.entity_kind, key: item.entity_key };
  }
  const key = item.entity;
  if (!key) return null;
  if (item.kind === "fanout" || item.kind === "mac_conflict" || item.kind === "dns_client_fanout") {
    return { kind: "device", key };
  }
  if (item.kind === "nxdomain") return { kind: "domain", key };
  if (item.kind === "dns_upstream_timeout" || item.kind === "dns_upstream_nx") {
    return { kind: "peer", key };
  }
  return null;
}

function displayValue(item: AnomalyItem): string {
  const percent = ["retrans_rate", "nxdomain_rate", "timeout_rate", "rst_rate", "join_coverage",
    "rtt_missing_rate", "noerror_rate", "pairing_rate", "rate_1s_valid_rate"].includes(item.metric);
  if (percent) return `${(item.value * 100).toFixed(1)}%`;
  if (item.metric === "rtt_p95_us") return `${(item.value / 1000).toFixed(0)} ms`;
  if (item.metric === "p95_ms") return `${item.value.toFixed(0)} ms`;
  return formatNumber(item.value);
}

async function load() {
  loading.value = true;
  try {
    const res = await getAnomalies({ from: range.value.from, to: range.value.to, sender: filters.sender });
    items.value = res?.items ?? [];
  } catch {
    items.value = [];
  } finally {
    loading.value = false;
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

function reset(payload: { from: string; to: string }) {
  filters.sender = "";
  range.value = { ...payload };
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

onMounted(async () => {
  await loadDevices();
  await load();
});
</script>

<template>
  <div class="anomaly-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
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
        v-for="card in pageInsights"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="an-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="严重度构成" hint="当前窗口" detail="按当前窗口内的异常记录统计严重、关注、提示三级构成。" />
          </template>
          <DonutCard fill :rows="severityDonut" :height="240" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="类型分布 Top10" hint="异常次数" detail="按异常类型统计出现次数，取前 10 类。" />
          </template>
          <RankBars :rows="kindRank" :limit="10" :clickable="false" :columns="2" />
        </el-card>
      </div>
      <el-card shadow="never" class="panel ent-panel tall-card">
        <template #header>
          <ChartHead title="对象 Top10" hint="两列排行" detail="按异常对象的出现次数取前 10，critical 级别以红色标示。" />
        </template>
        <RankBars :rows="entityRank" :limit="10" :columns="2" @select="onEntitySelect" />
      </el-card>
    </template>

    <el-card shadow="never" class="table-card">
      <div class="table-fill">
        <AppTable :data="items" :loading="loading" height="100%" size="medium" show-overflow empty-text="当前窗口未发现异常">
          <vxe-column field="severity" title="级别" width="80">
            <template #default="{ row }">
              <el-tag :type="row.severity === 'critical' ? 'danger' : row.severity === 'warn' ? 'warning' : 'info'" size="small">
                {{ row.severity === "critical" ? "严重" : row.severity === "warn" ? "关注" : "提示" }}
              </el-tag>
            </template>
          </vxe-column>
          <vxe-column field="kind" title="类型" width="110">
            <template #default="{ row }">{{ kindLabel[row.kind] ?? row.kind }}</template>
          </vxe-column>
          <vxe-column field="entity" title="对象" min-width="220">
            <template #default="{ row }">
              <ProfileLink
                v-if="anomalyProfile(row)"
                :kind="anomalyProfile(row)!.kind"
                :object-key="anomalyProfile(row)!.key"
                :query="profileQuery()"
              >{{ row.entity }}</ProfileLink>
              <span v-else>{{ row.entity }}</span>
            </template>
          </vxe-column>
          <vxe-column title="数值" width="110" align="right">
            <template #default="{ row }">{{ displayValue(row) }}</template>
          </vxe-column>
          <vxe-column field="detail" title="说明" min-width="260" />
        </AppTable>
      </div>
    </el-card>
  </div>
</template>

<style scoped>
.anomaly-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - 52px);
  padding: 16px;
  overflow: hidden;
  box-sizing: border-box;
}
.an-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 820px) {
  .an-grid {
    grid-template-columns: minmax(0, 1fr);
  }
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

.anomaly-page.viz-page .table-card {
  flex: none;
  height: 420px;
}

.table-card { flex: 1; min-height: 0; }
.table-fill { height: 100%; }
</style>
