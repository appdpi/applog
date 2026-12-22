<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import AdminPurge from "./AdminPurge.vue";
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  compressColumnstore,
  getAdminSettings,
  getAdminStorage,
  getColumnstoreStatus,
  getMaintenanceRuns,
  runMaintenance,
  saveAdminSettings,
  type AdminStorage,
  type ColumnstoreMode,
  type ColumnstoreSettings,
  type ColumnstoreStatus,
  type MaintenanceRun,
  type RetentionSettings,
  type TableStat
} from "@/api/admin";
import { formatBytes, formatNumber, formatTimestamp } from "@/utils/time";

const loading = ref(false);
const running = ref(false);
const saving = ref(false);
const refreshing = ref(false);
const dataError = ref("");
const settingsError = ref("");
const runsError = ref("");
const settingsLoaded = ref(false);
const data = ref<AdminStorage | null>(null);
const runs = ref<MaintenanceRun[]>([]);
const capGb = ref(0);

const columnstore = reactive<{
  mode: ColumnstoreMode;
  after_days: number;
  env_after_days: number;
}>({ mode: "env", after_days: 7, env_after_days: 0 });
const columnstoreStatus = ref<ColumnstoreStatus>({ status: "idle" });
const compressing = ref(false);
let pollTimer: number | undefined;

const retention = reactive<RetentionSettings>({
  flow_days: 30,
  dns_days: 30,
  traffic_days: 30,
  snapshot_days: 365,
  agg_1m_days: 7,
  agg_1h_days: 180,
  agg_1d_days: 730,
  qoe_days: 30,
  sess_1m_days: 7,
  sess_1h_days: 60,
  sess_1d_days: 365,
  batches_days: 30,
  dead_letter_days: 30,
  export_days: 30,
  audit_days: 365,
  max_query_span_days: 60,
  max_managed_bytes: 0,
  min_keep_days: 2,
  storage_warn_pct: 80,
  archive_before_delete: false
});

const totalPartitions = computed(() =>
  Object.values(data.value?.partitions ?? {}).reduce((sum, n) => sum + n, 0)
);

const tableStats = computed<TableStat[]>(() => data.value?.table_stats ?? []);
const tableStatByName = computed(() => new Map(tableStats.value.map(item => [item.table, item])));
const isTimescale = computed(() => data.value?.storage_engine === "timescaledb");
const compressedChunks = computed(() =>
  tableStats.value.reduce((sum, item) => sum + Number(item.compressed_chunks ?? 0), 0)
);
const effectiveColumnstoreDays = computed(() => {
  if (columnstore.mode === "custom") return columnstore.after_days;
  if (columnstore.mode === "env") return columnstore.env_after_days;
  return 0;
});

function applyColumnstore(settings?: ColumnstoreSettings | null) {
  if (!settings) return;
  columnstore.mode =
    settings.mode ??
    (settings.configured ? (settings.after_days === 0 ? "off" : "custom") : "env");
  columnstore.after_days = settings.after_days;
  columnstore.env_after_days = settings.env_after_days ?? 0;
}

function onColumnstoreModeChange() {
  if (columnstore.mode === "custom" && columnstore.after_days < 1) {
    columnstore.after_days = columnstore.env_after_days > 0 ? columnstore.env_after_days : 7;
  }
}
const unitName = computed(() => (isTimescale.value ? "分块" : "分区"));
const engineHint = computed(() => {
  const version = data.value?.timescale_version;
  if (isTimescale.value) return `TimescaleDB${version ? " " + version : ""}`;
  return data.value?.storage_engine === "native" ? "PostgreSQL 原生分区" : "";
});

function storageSize(...tables: string[]): string {
  if (!tableStats.value.length) return "—";
  const bytes = tables.reduce((sum, table) => sum + Number(tableStatByName.value.get(table)?.bytes ?? 0), 0);
  return formatBytes(bytes);
}

const usagePct = computed(() => {
  const max = retention.max_managed_bytes;
  if (!max || !data.value) return 0;
  return Math.min(100, Math.round((data.value.managed_bytes / max) * 100));
});

async function loadStorage() {
  dataError.value = "";
  try {
    data.value = await getAdminStorage();
  } catch (err) {
    data.value = null;
    dataError.value = err instanceof Error ? err.message : "加载存储信息失败";
  }
}

async function loadRuns() {
  runsError.value = "";
  try {
    const h = await getMaintenanceRuns(10);
    runs.value = h?.rows ?? [];
  } catch (err) {
    runs.value = [];
    runsError.value = err instanceof Error ? err.message : "加载维护记录失败";
  }
}

async function loadSettings() {
  settingsError.value = "";
  try {
    const settings = await getAdminSettings();
    if (!settings?.retention) throw new Error("保留设置读取失败");
    Object.assign(retention, settings.retention);
    applyColumnstore(settings.columnstore);
    capGb.value = Math.round((settings.retention.max_managed_bytes ?? 0) / 1024 / 1024 / 1024);
    settingsLoaded.value = true;
  } catch (err) {
    settingsLoaded.value = false;
    settingsError.value = err instanceof Error ? err.message : "保留设置读取失败";
  }
}

async function load() {
  loading.value = true;
  await Promise.allSettled([loadStorage(), loadSettings(), loadRuns()]);
  loading.value = false;
  if (isTimescale.value) await loadColumnstoreStatus();
}

function stopPolling() {
  if (pollTimer !== undefined) {
    window.clearTimeout(pollTimer);
    pollTimer = undefined;
  }
}

async function loadColumnstoreStatus() {
  try {
    const state = await getColumnstoreStatus();
    columnstoreStatus.value = state;
    if (state.status === "running") {
      stopPolling();
      pollTimer = window.setTimeout(async () => {
        await loadColumnstoreStatus();
        if (columnstoreStatus.value.status !== "running") await loadStorage();
      }, 2000);
    }
  } catch {
    /* 状态读取失败不影响存储设置 */
  }
}

async function compressNow() {
  const days = effectiveColumnstoreDays.value;
  if (!isTimescale.value || days < 1 || compressing.value || saving.value) return;
  try {
    await ElMessageBox.confirm(
      `将按 ${days} 天阈值更新压缩策略，并立即触发历史分块压缩。该操作不删除数据，但会占用 I/O，建议低峰执行。`,
      "立即压缩",
      { type: "warning", confirmButtonText: "开始压缩", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  compressing.value = true;
  try {
    const state = await compressColumnstore(
      columnstore.mode === "custom" ? columnstore.after_days : undefined
    );
    columnstoreStatus.value = state;
    ElMessage.success("压缩任务已开始");
    if (state.status === "running") {
      stopPolling();
      pollTimer = window.setTimeout(loadColumnstoreStatus, 2000);
    }
    await loadStorage();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "触发压缩失败");
  } finally {
    compressing.value = false;
  }
}

onBeforeUnmount(stopPolling);

async function refreshTables() {
  refreshing.value = true;
  await Promise.allSettled([loadStorage(), loadRuns()]);
  refreshing.value = false;
}

async function saveRetention() {
  if (!settingsLoaded.value || settingsError.value) return;
  saving.value = true;
  try {
    retention.max_managed_bytes = Math.round(capGb.value * 1024 * 1024 * 1024);
    const saved = await saveAdminSettings(
      { ...retention },
      isTimescale.value
        ? {
            mode: columnstore.mode,
            ...(columnstore.mode === "custom" ? { after_days: columnstore.after_days } : {})
          }
        : undefined
    );
    if (saved?.retention) {
      Object.assign(retention, saved.retention);
      capGb.value = Math.round((saved.retention.max_managed_bytes ?? 0) / 1024 / 1024 / 1024);
    }
    if (saved?.columnstore) applyColumnstore(saved.columnstore);
    ElMessage.success(isTimescale.value ? "已保存；列存阈值已更新，保留期按维护生效" : "已保存，下一次维护生效");
    await loadStorage();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "保存失败");
  } finally {
    saving.value = false;
  }
}

async function maintain() {
  try {
    await ElMessageBox.confirm(
      "将补建未来分区、按保留期清理各层数据、并在超过容量上限时删除最老数据。该操作不可撤销。",
      "立即维护",
      {
        type: "error",
        confirmButtonText: "执行维护",
        cancelButtonText: "取消",
        confirmButtonClass: "el-button--danger"
      }
    );
  } catch {
    return;
  }
  running.value = true;
  try {
    await runMaintenance();
    ElMessage.success("维护完成");
    await Promise.allSettled([loadStorage(), loadRuns()]);
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "维护失败");
  } finally {
    running.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="storage">
    <el-alert v-if="dataError" type="error" :title="dataError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="loadStorage">重试</el-button>
      </template>
    </el-alert>
    <div v-if="data" class="kpi-grid">
      <KpiCard
        label="数据库 / 托管"
        :value="formatBytes(data?.managed_bytes)"
        :hint="`库总大小 ${formatBytes(data?.db_size_bytes)} · ${formatNumber(totalPartitions)} 个${unitName}${engineHint ? ' · ' + engineHint : ''}`"
        color="var(--rp-c1)"
      />
      <KpiCard
        label="日增（托管）"
        :value="formatBytes(data?.daily_growth_bytes)"
        hint="按昨日分区与预聚合估算"
        color="var(--rp-c2)"
      />
      <KpiCard
        label="上限可存"
        :value="data?.projected_days_at_cap != null ? data.projected_days_at_cap + ' 天' : '未设置'"
        :hint="`上限 ${capGb > 0 ? capGb + ' GB' : '不限制'} · 当前 ${usagePct}%`"
        color="var(--rp-c4)"
      />
    </div>

    <div v-if="data" class="maintenance-bar">
      <div class="maintenance-copy">
        <span class="maintenance-title">维护操作</span>
        <span class="maintenance-hint">按当前保留期与容量上限执行一次维护；会删除过期数据，执行前会再次确认。</span>
      </div>
      <el-button type="danger" plain :loading="running" @click="maintain">立即维护</el-button>
    </div>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>保留与容量</span>
        </div>
      </template>
      <el-alert v-if="settingsError" type="error" :title="settingsError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadSettings">重新加载</el-button>
        </template>
      </el-alert>
      <template v-if="settingsLoaded">
      <div class="group-title"><span>原始日志（天）</span><span class="group-size">{{ storageSize("flow_events", "dns_events", "traffic_events", "snapshots_1m") }}</span></div>
      <div class="retention-grid">
        <div class="retention-item"><span class="retention-label">流量<small>{{ storageSize("flow_events") }}</small></span><el-input-number v-model="retention.flow_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">DNS<small>{{ storageSize("dns_events") }}</small></span><el-input-number v-model="retention.dns_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">策略事件<small>{{ storageSize("traffic_events") }}</small></span><el-input-number v-model="retention.traffic_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">设备快照<small>{{ storageSize("snapshots_1m") }}</small></span><el-input-number v-model="retention.snapshot_days" :min="1" :max="3650" size="small" /></div>
      </div>
      <div class="group-title"><span>预聚合（天）</span><span class="group-size">{{ storageSize("agg_1m", "agg_1h", "agg_1d", "agg_qoe_1m") }}</span></div>
      <div class="retention-grid">
        <div class="retention-item"><span class="retention-label">分钟<small>{{ storageSize("agg_1m") }}</small></span><el-input-number v-model="retention.agg_1m_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">小时<small>{{ storageSize("agg_1h") }}</small></span><el-input-number v-model="retention.agg_1h_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">天<small>{{ storageSize("agg_1d") }}</small></span><el-input-number v-model="retention.agg_1d_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">体验<small>{{ storageSize("agg_qoe_1m") }}</small></span><el-input-number v-model="retention.qoe_days" :min="1" :max="3650" size="small" /></div>
      </div>
      <div class="group-title"><span>会话聚合（天，含端口聚合）</span><span class="group-size">{{ storageSize("agg_sess_1m", "agg_sess_1h", "agg_sess_1d", "agg_sess_port_1h", "agg_sess_port_1d") }}</span></div>
      <div class="retention-grid">
        <div class="retention-item"><span class="retention-label">分钟<small>{{ storageSize("agg_sess_1m") }}</small></span><el-input-number v-model="retention.sess_1m_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">小时<small>{{ storageSize("agg_sess_1h") }}</small></span><el-input-number v-model="retention.sess_1h_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">天<small>{{ storageSize("agg_sess_1d") }}</small></span><el-input-number v-model="retention.sess_1d_days" :min="1" :max="3650" size="small" /></div>
      </div>
      <div class="group-title"><span>治理记录（天）</span><span class="group-size">{{ storageSize("ingest_batches", "ingest_errors") }}</span></div>
      <div class="retention-grid">
        <div class="retention-item"><span class="retention-label">接入批次<small>{{ storageSize("ingest_batches") }}</small></span><el-input-number v-model="retention.batches_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">死信<small>{{ storageSize("ingest_errors") }}</small></span><el-input-number v-model="retention.dead_letter_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">导出<small>未计入托管</small></span><el-input-number v-model="retention.export_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">审计<small>未计入托管</small></span><el-input-number v-model="retention.audit_days" :min="1" :max="3650" size="small" /></div>
        <div class="retention-item"><span class="retention-label">查询跨度<small>非容量项</small></span><el-input-number v-model="retention.max_query_span_days" :min="1" :max="400" size="small" /></div>
      </div>
      <div class="group-title"><span>资产与状态</span><span class="group-size">{{ storageSize("device_assets", "snapshot_state", "interfaces", "peer_geo") }}</span></div>
      <div class="group-size-line">设备资产 {{ storageSize("device_assets") }} · 快照状态 {{ storageSize("snapshot_state") }} · 接口 {{ storageSize("interfaces") }} · 对端地理 {{ storageSize("peer_geo") }}</div>
      <div class="group-title">容量（超过后按最老优先删除，保留最近 N 天）</div>
      <div class="retention-grid">
        <div class="retention-item"><span class="retention-label">上限</span><el-input-number v-model="capGb" :min="0" :max="10240" size="small" /><span class="unit">GB（0=不限）</span></div>
        <div class="retention-item"><span class="retention-label">最少保留</span><el-input-number v-model="retention.min_keep_days" :min="1" :max="30" size="small" /><span class="unit">天</span></div>
        <div class="retention-item"><span class="retention-label">水位预警</span><el-input-number v-model="retention.storage_warn_pct" :min="50" :max="99" size="small" /><span class="unit">%</span></div>
        <div class="retention-item"><span class="retention-label">淘汰前归档</span><el-switch v-model="retention.archive_before_delete" size="small" /><span class="unit">导出 CSV.GZ</span></div>
      </div>
      <div class="panel-hint">容量上限按“托管表”统计（原始数据 + 预聚合 + 接入/资产），不含审计与用户数据；无法达标时不会删除最近数据，并在维护记录里标记。</div>
      <template v-if="isTimescale">
        <div class="group-title"><span>TimescaleDB 列存</span><span class="group-size">{{ compressedChunks }} 个分块已压缩</span></div>
        <div class="retention-grid">
          <div class="retention-item">
            <span class="retention-label">压缩模式</span>
            <el-select
              v-model="columnstore.mode"
              size="small"
              class="columnstore-mode"
              data-testid="columnstore-mode"
              @change="onColumnstoreModeChange"
            >
              <el-option label="关闭" value="off" />
              <el-option label="遵循环境变量设置" value="env" />
              <el-option label="自定义" value="custom" />
            </el-select>
          </div>
          <div class="retention-item">
            <el-button
              type="primary"
              plain
              :loading="compressing || columnstoreStatus.status === 'running'"
              :disabled="!settingsLoaded || effectiveColumnstoreDays < 1 || columnstoreStatus.status === 'running' || saving"
              @click="compressNow"
            >立即压缩</el-button>
            <span class="unit">{{ columnstore.mode === "env" ? "按环境变量阈值立即压缩" : "按当前阈值立即压缩" }}</span>
          </div>
          <div v-if="columnstore.mode === 'custom'" class="retention-item columnstore-custom">
            <span class="retention-label">压缩阈值</span>
            <el-input-number v-model="columnstore.after_days" :min="1" :max="3650" size="small" />
            <span class="unit">天</span>
          </div>
        </div>
        <div class="panel-hint">
          当前环境变量 <code>APPLOG_TIMESCALE_COLUMNSTORE_AFTER_DAYS</code> 定义的压缩阈值：<b>{{ columnstore.env_after_days }} 天</b>（0=关闭）。
          只压缩早于阈值的分块，不删除数据；最近数据保持行存。保存会立即更新压缩策略，立即压缩会按当前模式/阈值触发后台任务。
        </div>
        <el-alert
          v-if="columnstoreStatus.status === 'running'"
          type="info"
          :closable="false"
          show-icon
          :title="`正在压缩 ${columnstoreStatus.after_days ?? effectiveColumnstoreDays} 天阈值以前的历史分块…`"
        />
        <el-alert
          v-else-if="columnstoreStatus.status === 'error'"
          type="error"
          :closable="false"
          show-icon
          :title="`最近一次压缩失败：${columnstoreStatus.error || '未知错误'}`"
        />
        <div v-else-if="columnstoreStatus.status === 'done'" class="panel-hint">
          最近一次压缩完成于 {{ columnstoreStatus.finished_at ? formatTimestamp(columnstoreStatus.finished_at) : '-' }}：
          新增压缩
          {{ Object.values(columnstoreStatus.newly_compressed ?? {}).reduce((sum, n) => sum + Number(n || 0), 0) }}
          个分块。
        </div>
      </template>
      </template>
      <div class="panel-actions">
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!settingsLoaded || !!settingsError || columnstoreStatus.status === 'running'"
          @click="saveRetention"
        >保存</el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>表容量</span>
          <el-button size="small" :loading="refreshing" @click="refreshTables">刷新数据表</el-button>
        </div>
      </template>
      <el-alert v-if="dataError" type="error" :title="dataError" :closable="false" show-icon />
      <AppTable :data="tableStats" size="small" max-height="360" :empty-text="dataError ? '表容量读取失败' : '暂无数据'">
        <vxe-column field="table" title="表" min-width="160" />
        <vxe-column field="partitions" :title="unitName" width="80" align="right" />
        <vxe-column v-if="isTimescale" title="列存" width="120" align="right">
          <template #default="{ row }">
            <span v-if="row.compressed_chunks" :title="`${row.compressed_chunks} 个 chunk 已压缩，压缩前 ${formatBytes(row.before_compression_bytes)}`">
              {{ formatBytes(row.columnstore_bytes) }}
            </span>
            <span v-else>-</span>
          </template>
        </vxe-column>
        <vxe-column title="范围" width="230">
          <template #default="{ row }">
            {{ row.oldest ? formatTimestamp(row.oldest).slice(0, 10) : "-" }} ~
            {{ row.newest ? formatTimestamp(row.newest).slice(0, 10) : "-" }}
          </template>
        </vxe-column>
        <vxe-column title="大小" width="110" align="right">
          <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
        </vxe-column>
        <vxe-column title="日增" width="110" align="right">
          <template #default="{ row }">{{ formatBytes(row.daily_bytes) }}</template>
        </vxe-column>
        <vxe-column field="description" title="说明" min-width="320" show-overflow />
      </AppTable>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>维护记录</span>
          <el-button size="small" :loading="refreshing" @click="refreshTables">刷新记录</el-button>
        </div>
      </template>
      <el-alert v-if="runsError" type="error" :title="runsError" :closable="false" show-icon />
      <AppTable :data="runs" size="small" max-height="320" :empty-text="runsError ? '维护记录读取失败' : '暂无维护记录'">
        <vxe-column field="started_at" title="开始" width="160">
          <template #default="{ row }">{{ formatTimestamp(row.started_at) }}</template>
        </vxe-column>
        <vxe-column title="触发" width="70">
          <template #default="{ row }">{{ row.trigger === "manual" ? "手动" : "定时" }}</template>
        </vxe-column>
        <vxe-column title="结果" width="80">
          <template #default="{ row }">
            <el-tag :type="row.ok ? 'success' : 'danger'" size="small">{{ row.ok ? "成功" : "失败" }}</el-tag>
            <el-tag v-if="row.capacity_unmet" type="warning" size="small" class="tag-gap">未达标</el-tag>
          </template>
        </vxe-column>
        <vxe-column title="删除分区/块" width="100" align="right">
          <template #default="{ row }">{{ row.dropped_partitions?.length ?? 0 }}</template>
        </vxe-column>
        <vxe-column title="释放" width="100" align="right">
          <template #default="{ row }">{{ formatBytes(row.freed_bytes) }}</template>
        </vxe-column>
        <vxe-column title="托管（前→后）" width="180" align="right">
          <template #default="{ row }">{{ formatBytes(row.managed_bytes_before) }} → {{ formatBytes(row.managed_bytes_after) }}</template>
        </vxe-column>
        <vxe-column title="淘汰" width="150" show-overflow>
          <template #default="{ row }">{{ (row.evicted ?? []).join(", ") || "-" }}</template>
        </vxe-column>
        <vxe-column field="error" title="错误" min-width="160" show-overflow />
      </AppTable>
    </el-card>
    <AdminPurge />
  </div>
</template>

<style scoped>
.storage { display: flex; flex-direction: column; gap: 12px; }
.kpi-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.maintenance-bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; padding: 10px 14px; border: 1px solid var(--rp-line); border-radius: var(--rp-radius-card); background: var(--rp-surface); }
.maintenance-copy { display: flex; flex-direction: column; gap: 2px; }
.maintenance-title { color: var(--app-title); font-size: 13px; font-weight: 600; }
.maintenance-hint { color: var(--app-muted); font-size: 12px; }
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; align-items: center; justify-content: space-between; }
.panel-actions { display: flex; justify-content: flex-start; margin-top: 12px; }
.panel-hint { margin-top: 8px; color: var(--app-muted); font-size: 12px; }
.group-title { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin: 10px 0 6px; color: var(--app-text-secondary); font-size: 12px; font-weight: 600; }
.group-size { color: var(--rp-subtle); font-size: 11px; font-weight: 400; white-space: nowrap; }
.group-size-line { margin: -2px 0 10px; color: var(--rp-subtle); font-size: 11px; }
.retention-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
.retention-item { display: flex; align-items: center; gap: 6px; }
.retention-label { display: flex; flex-direction: column; gap: 1px; color: var(--app-text-secondary); font-size: 12px; line-height: 1.25; white-space: nowrap; }
.retention-label small { color: var(--rp-subtle); font-size: 11px; font-weight: 400; }
.unit { color: var(--app-muted); font-size: 12px; }
.tag-gap { margin-left: 4px; }
.columnstore-mode { width: min(220px, 100%); }
.columnstore-custom { grid-column: 1 / -1; }

@media (max-width: 1100px) {
  .retention-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
}

@media (max-width: 760px) {
  .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .retention-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 520px) {
  .retention-grid { grid-template-columns: minmax(0, 1fr); }
}
</style>
