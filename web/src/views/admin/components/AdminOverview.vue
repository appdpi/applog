<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";
import { getAdminStatus, getAppCoverage, type AdminStatus, type AppCoverage } from "@/api/admin";
import { formatBytes, formatNumber, formatTimestamp } from "@/utils/time";

const router = useRouter();
const statusLoading = ref(false);
const coverageLoading = ref(false);
const statusError = ref("");
const coverageError = ref("");
const data = ref<AdminStatus | null>(null);
const apps = ref<AppCoverage | null>(null);

function pct(a?: number, b?: number): string {
  if (!b) return "-";
  return `${(((a ?? 0) / b) * 100).toFixed(1)}%`;
}

const PARTITION_LABELS: Record<string, string> = {
  flow_events: "流量日志",
  dns_events: "DNS 日志",
  traffic_events: "策略事件",
  snapshots_1m: "分钟快照",
  agg_1m: "1 分钟聚合",
  agg_1h: "1 小时聚合",
  agg_1d: "1 天聚合"
};

const PARTITION_GROUPS = [
  { label: "日志", names: ["flow_events", "dns_events", "traffic_events"] },
  { label: "快照", names: ["snapshots_1m"] },
  { label: "聚合", names: ["agg_1m", "agg_1h", "agg_1d"] }
];

function partitionLabel(name: string): string {
  return PARTITION_LABELS[name] ?? name;
}

const partitionGroups = computed(() => {
  const parts = data.value?.partitions ?? {};
  const used = new Set<string>();
  const groups: Array<{
    label: string;
    items: Array<{ name: string; label: string; count: number }>;
  }> = [];
  for (const group of PARTITION_GROUPS) {
    const items = group.names
      .filter(name => Object.prototype.hasOwnProperty.call(parts, name))
      .map(name => {
        used.add(name);
        return { name, label: partitionLabel(name), count: parts[name] };
      });
    if (items.length) groups.push({ label: group.label, items });
  }
  const extras = Object.entries(parts)
    .filter(([name]) => !used.has(name))
    .map(([name, count]) => ({ name, label: partitionLabel(name), count }));
  if (extras.length) groups.push({ label: "其他", items: extras });
  return groups;
});

function duration(seconds?: number): string {
  const n = Math.max(0, Math.floor(seconds ?? 0));
  const d = Math.floor(n / 86400);
  const h = Math.floor((n % 86400) / 3600);
  const m = Math.floor((n % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  return `${m} 分钟`;
}

async function loadStatus() {
  statusLoading.value = true;
  statusError.value = "";
  try {
    data.value = await getAdminStatus();
  } catch (err) {
    data.value = null;
    statusError.value = err instanceof Error ? err.message : "加载系统概览失败";
  } finally {
    statusLoading.value = false;
  }
}

async function loadCoverage() {
  coverageLoading.value = true;
  coverageError.value = "";
  try {
    apps.value = await getAppCoverage();
  } catch (err) {
    apps.value = null;
    coverageError.value = err instanceof Error ? err.message : "加载应用名覆盖失败";
  } finally {
    coverageLoading.value = false;
  }
}

function load() {
  return Promise.all([loadStatus(), loadCoverage()]);
}

function openSources() {
  router.push({ path: "/admin", query: { tab: "sources" } });
}

onMounted(load);
</script>

<template>
  <div v-loading="statusLoading" class="overview">
    <el-alert v-if="statusError" type="error" :title="statusError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="loadStatus">重试</el-button>
      </template>
    </el-alert>

    <div v-if="data" class="kpi-grid">
      <KpiCard
        label="发送端"
        :value="formatNumber(data?.senders.total)"
        :hint="`${formatNumber(data?.senders.active)} 台 24h 内有数据`"
        color="var(--rp-c1)"
      />
      <KpiCard
        label="累计接入错误"
        :value="formatNumber(data?.ingest.errors)"
        color="var(--rp-c4)"
        class="admin-kpi admin-kpi--wrappable"
      >
        <template #hint>
              <span>最近接收 {{ formatTimestamp(data?.ingest.last_received_at) }}</span>
              <el-button link type="primary" size="small" @click="openSources">查看死信历史</el-button>
        </template>
      </KpiCard>
      <KpiCard
        label="数据库"
        :value="formatBytes(data?.db_size_bytes)"
        :hint="`当前生效：流 ${data?.retention.flow_days ?? '-'} 天 / 快照 ${data?.retention.snapshot_days ?? '-'} 天`"
        color="var(--rp-c2)"
      />
      <KpiCard
        label="运行时长"
        :value="duration(data?.uptime_seconds)"
        :hint="`版本 ${data?.version ?? '-'}`"
        color="var(--rp-c5)"
      />
    </div>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>运行状态</span>
          <el-button size="small" :loading="statusLoading || coverageLoading" @click="load">刷新本页</el-button>
        </div>
      </template>
      <el-descriptions :column="4" border>
        <el-descriptions-item label="接入延迟">{{ data?.ingest.lag_seconds ?? "-" }} s</el-descriptions-item>
        <el-descriptions-item label="接入批次（累计）">{{ formatNumber(data?.ingest.batches) }}</el-descriptions-item>
        <el-descriptions-item label="用户">{{ data?.users.total ?? "-" }}（管理员 {{ data?.users.admins ?? "-" }}）</el-descriptions-item>
        <el-descriptions-item label="报表">{{ data?.reports.total ?? "-" }}（失败 {{ data?.reports.failed ?? "-" }}）</el-descriptions-item>
        <el-descriptions-item label="导出任务">{{ data?.export_jobs.total ?? "-" }}（等待 {{ data?.export_jobs.pending ?? "-" }}）</el-descriptions-item>
        <el-descriptions-item label="数据分块" :span="3">
          <div class="partition-list">
            <span v-for="group in partitionGroups" :key="group.label" class="partition-group">
              <span class="partition-family">{{ group.label }}</span>
              <span v-for="item in group.items" :key="item.name" class="partition" :title="item.name">
                <span class="partition-name">{{ item.label }}</span>
                <b>{{ item.count }}</b>
              </span>
            </span>
          </div>
        </el-descriptions-item>
      </el-descriptions>
    </el-card>

    <el-card v-loading="coverageLoading" shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>应用名覆盖</span>
          <span v-if="apps && !coverageError" class="muted">未登记 app_id（近 24h）{{ formatNumber(apps.unresolved_ids) }}</span>
        </div>
      </template>
      <el-alert v-if="coverageError" type="error" :title="coverageError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadCoverage">重试</el-button>
        </template>
      </el-alert>
      <template v-else>
      <div class="app-stats">
        <span>应用总数 <b>{{ formatNumber(apps?.total) }}</b></span>
        <span>英文名 <b>{{ formatNumber(apps?.named) }}</b>（{{ pct(apps?.named, apps?.total) }}）</span>
        <span>中文名 <b>{{ formatNumber(apps?.named_zh) }}</b>（{{ pct(apps?.named_zh, apps?.total) }}）</span>
        <span>中英都有 <b>{{ formatNumber(apps?.both) }}</b>（{{ pct(apps?.both, apps?.total) }}）</span>
        <span>都缺失 <b>{{ formatNumber(apps?.neither) }}</b>（{{ pct(apps?.neither, apps?.total) }}）</span>
      </div>
      <AppTable :data="apps?.rows ?? []" size="small" max-height="240" empty-text="没有缺失中文名的应用">
        <vxe-column field="app_id" title="App ID" width="90">
          <template #default="{ row }">
            <ProfileLink kind="app" :object-key="row.app_id">{{ row.app_id }}</ProfileLink>
          </template>
        </vxe-column>
        <vxe-column field="name" title="英文名" min-width="160" show-overflow>
          <template #default="{ row }">
            <ProfileLink kind="app" :object-key="row.app_id">{{ row.name || "-" }}</ProfileLink>
          </template>
        </vxe-column>
        <vxe-column field="name_zh" title="中文名" min-width="120" show-overflow>
          <template #default="{ row }">
            <ProfileLink kind="app" :object-key="row.app_id">{{ row.name_zh || "-" }}</ProfileLink>
          </template>
        </vxe-column>
        <vxe-column field="category" title="分类" width="140" show-overflow />
        <vxe-column title="最近出现" width="160">
          <template #default="{ row }">{{ formatTimestamp(row.last_seen) }}</template>
        </vxe-column>
      </AppTable>
      </template>
    </el-card>


  </div>
</template>

<style scoped>
.overview { display: flex; flex-direction: column; gap: 12px; }
.kpi-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.admin-kpi--wrappable :deep(.kpi-hint) { white-space: normal; overflow: visible; line-height: 1.5; }
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; align-items: center; justify-content: space-between; }
.partition-list { display: flex; flex-wrap: wrap; gap: 4px 14px; }
.partition-group { display: inline-flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
.partition-family { color: var(--app-muted); font-size: 11px; }
.partition { display: inline-flex; align-items: baseline; gap: 4px; white-space: nowrap; font-size: 12px; }
.partition-name { color: var(--app-text-secondary); }
.partition b { color: var(--app-text); font-weight: 600; }
.muted { color: var(--app-muted); font-size: 12px; }
.app-stats { display: flex; gap: 18px; flex-wrap: wrap; font-size: 13px; margin-bottom: 8px; }
@media (max-width: 900px) {
  .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

</style>
