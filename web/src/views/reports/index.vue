<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import TimeRange from "@/components/TimeRange/index.vue";
import { computed, onMounted, reactive, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import { ElMessage } from "element-plus";
import {
  createReport,
  deleteReport,
  getReportPreview,
  getReports,
  type ReportPreview,
  type ReportSchedule
} from "@/api/applog";
import { useChartTheme } from "@/utils/chartTheme";
import {
  defaultPresetId,
  defaultRange,
  formatTimestamp,
  resolveTimeRange,
  type TimePreset
} from "@/utils/time";
import {
  DEFAULT_REPORT_METRICS,
  REPORT_METRICS,
  downloadReportMarkdown,
  reportMetricText,
  type ReportMetric
} from "@/utils/reports";
import { useUserStoreHook } from "@/store/modules/user";

defineOptions({ name: "Reports" });
const narrow = useMediaQuery("(max-width: 768px)");
const userStore = useUserStoreHook();
const isAdmin = computed(() => userStore.roles.includes("admin"));

const loading = ref(false);
const saving = ref(false);
const rows = ref<ReportSchedule[]>([]);
const form = reactive({
  name: "",
  interval_hours: 24,
  webhook: "",
  metrics: [...DEFAULT_REPORT_METRICS] as ReportMetric[]
});
const viewing = ref<ReportSchedule | null>(null);
const dialogVisible = ref(false);

const generateVisible = ref(false);
const reportPreset = ref<TimePreset>(defaultPresetId.value);
const reportRange = ref(defaultRange());
const generateMetrics = ref<ReportMetric[]>([...DEFAULT_REPORT_METRICS]);
const generating = ref(false);
const generated = ref<ReportPreview | null>(null);

const { semantic } = useChartTheme();

const runDonut = computed<DonutRow[]>(() => {
  const counts = { ok: 0, warn: 0, none: 0 };
  rows.value.forEach(row => {
    if (row.last_status === "ok") counts.ok += 1;
    else if (row.last_status) counts.warn += 1;
    else counts.none += 1;
  });
  const total = rows.value.length;
  if (!total) return [];
  return [
    // ECharts canvas 不能解析 CSS 变量，使用已解析主题语义色。
    { name: "成功", value: counts.ok, text: `${counts.ok}（${((counts.ok / total) * 100).toFixed(1)}%）`, color: semantic.value.foam },
    { name: "异常", value: counts.warn, text: `${counts.warn}（${((counts.warn / total) * 100).toFixed(1)}%）`, color: semantic.value.gold },
    { name: "未运行", value: counts.none, text: `${counts.none}（${((counts.none / total) * 100).toFixed(1)}%）`, color: semantic.value.muted }
  ].filter(part => part.value > 0);
});

async function load() {
  loading.value = true;
  try {
    const res = await getReports();
    rows.value = res?.rows ?? [];
  } catch {
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

function metricSummary(row: ReportSchedule) {
  return reportMetricText(row.params);
}

async function add() {
  if (!form.name.trim()) {
    ElMessage.warning("请填写报表名称");
    return;
  }
  if (!form.metrics.length) {
    ElMessage.warning("请至少选择一个指标");
    return;
  }
  saving.value = true;
  try {
    await createReport(form.name.trim(), Number(form.interval_hours) || 24, form.webhook.trim(), form.metrics);
    ElMessage.success("已创建定时报表");
    form.name = "";
    form.webhook = "";
    form.interval_hours = 24;
    form.metrics = [...DEFAULT_REPORT_METRICS];
    load();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建失败");
  } finally {
    saving.value = false;
  }
}

async function remove(row: ReportSchedule) {
  try {
    await deleteReport(row.id);
    load();
  } catch {
    ElMessage.error("删除失败");
  }
}

function openGenerate() {
  reportPreset.value = defaultPresetId.value;
  reportRange.value = defaultRange();
  generateMetrics.value = [...DEFAULT_REPORT_METRICS];
  generated.value = null;
  generateVisible.value = true;
}

function handleReportRange(payload: { preset: TimePreset; from: string; to: string }) {
  reportPreset.value = payload.preset;
  reportRange.value = { from: payload.from, to: payload.to };
}

async function generateNow() {
  if (!generateMetrics.value.length) {
    ElMessage.warning("请至少选择一个指标");
    return;
  }
  generating.value = true;
  try {
    const range = resolveTimeRange(reportPreset.value, reportRange.value);
    generated.value = await getReportPreview({
      from: range.from,
      to: range.to,
      metrics: generateMetrics.value
    });
    ElMessage.success("报表已生成");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "生成失败");
  } finally {
    generating.value = false;
  }
}

function fileStamp(value: string) {
  return value.slice(0, 16).replace(/[-:]/g, "").replace("T", "-");
}

function exportGenerated() {
  if (!generated.value) return;
  downloadReportMarkdown(
    `applog-report-${fileStamp(generated.value.from)}-${fileStamp(generated.value.to)}.md`,
    generated.value.markdown
  );
}

function exportViewed() {
  if (!viewing.value?.last_report) return;
  downloadReportMarkdown(`${viewing.value.name || "applog-report"}.md`, viewing.value.last_report);
}

onMounted(load);
</script>

<template>
  <div class="reports-page">
    <PageViewHead>
      <template #actions>
        <el-button type="primary" @click="openGenerate">立即生成报表</el-button>
      </template>
    </PageViewHead>
    <div class="viz-grid-2" :class="{ 'viz-grid-single': !isAdmin }">
      <el-card v-if="isAdmin" shadow="never" class="create-card">
        <div class="create-row">
          <el-input v-model="form.name" placeholder="报表名称，如：每日流量摘要" style="width: 240px" />
          <el-input-number v-model="form.interval_hours" :min="1" :max="720" controls-position="right" />
          <span class="unit">小时</span>
          <el-input v-model="form.webhook" placeholder="Webhook URL（可选）" style="width: 320px" />
          <el-button type="primary" :loading="saving" @click="add">创建</el-button>
          <el-button @click="load">刷新</el-button>
        </div>
        <div class="metric-row">
          <span class="field-label">指标</span>
          <el-checkbox-group v-model="form.metrics">
            <el-checkbox v-for="item in REPORT_METRICS" :key="item.value" :value="item.value">
              {{ item.label }}
            </el-checkbox>
          </el-checkbox-group>
          <span class="field-hint">至少选择一项；调度器生成的任务使用所选指标。</span>
        </div>
        <div class="hint">调度器每分钟检查到期任务，生成最近 24 小时报表（Markdown 表格）；配置 webhook 时 POST JSON。</div>
      </el-card>

      <el-card v-if="runDonut.length" shadow="never" class="status-card">
        <template #header>
          <ChartHead title="最近运行状态" hint="全部报表" detail="按全部定时报表的最近一次运行结果统计状态构成。" :fullscreen="false" />
        </template>
        <DonutCard :rows="runDonut" :height="200" />
      </el-card>
    </div>
    <el-card shadow="never" class="table-card">
      <AppTable :data="rows" :loading="loading" height="100%" size="medium" show-overflow empty-text="暂无定时报表">
        <vxe-column field="name" title="名称" min-width="180" />
        <vxe-column title="指标" min-width="200">
          <template #default="{ row }">{{ metricSummary(row) }}</template>
        </vxe-column>
        <vxe-column field="interval_hours" title="间隔(小时)" width="110" align="right" />
        <vxe-column field="webhook" title="Webhook" min-width="240" />
        <vxe-column field="last_run_at" title="最近运行" width="180">
          <template #default="{ row }">{{ formatTimestamp(row.last_run_at) }}</template>
        </vxe-column>
        <vxe-column field="last_status" title="状态" width="120">
          <template #default="{ row }">
            <el-tag v-if="row.last_status" :type="row.last_status === 'ok' ? 'success' : 'warning'" size="small">{{ row.last_status }}</el-tag>
            <span v-else>-</span>
          </template>
        </vxe-column>
        <vxe-column title="操作" :width="narrow ? 88 : 150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" :disabled="!row.last_report" @click="viewing = row; dialogVisible = true">查看</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-dialog
      v-model="generateVisible"
      title="立即生成报表"
      width="min(920px, calc(100vw - 24px))"
      destroy-on-close
    >
      <div class="generate-form">
        <div class="generate-line">
          <span class="field-label">时间范围</span>
          <TimeRange v-model="reportPreset" @change="handleReportRange" />
        </div>
        <div class="generate-line">
          <span class="field-label">指标</span>
          <el-checkbox-group v-model="generateMetrics">
            <el-checkbox v-for="item in REPORT_METRICS" :key="item.value" :value="item.value">
              {{ item.label }}
            </el-checkbox>
          </el-checkbox-group>
        </div>
        <div class="generate-actions">
          <el-button type="primary" :loading="generating" :disabled="!generateMetrics.length" @click="generateNow">生成报表</el-button>
          <el-button :disabled="!generated" @click="exportGenerated">导出 Markdown</el-button>
        </div>
        <div class="hint">按所选指标生成指定时间范围的 Markdown 报表，明细以表格呈现；结果不会保存为定时任务。</div>
      </div>
      <pre v-if="generated" class="report-preview">{{ generated.markdown }}</pre>
    </el-dialog>

    <el-dialog v-model="dialogVisible" :title="viewing?.name || '报表'" width="min(720px, calc(100vw - 24px))">
      <pre class="report-text">{{ viewing?.last_report }}</pre>
      <template #footer>
        <el-button :disabled="!viewing?.last_report" @click="exportViewed">导出 Markdown</el-button>
        <el-button @click="dialogVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.reports-page { display: flex; flex-direction: column; gap: 12px; height: calc(100vh - var(--app-header-height, 52px)); overflow: hidden; padding: 16px; }
.status-card { border-radius: var(--rp-radius-card); }
.status-title { font-size: 13px; font-weight: 600; }
.status-hint { font-size: 11px; color: var(--rp-subtle); }
.status-card :deep(.el-card__header) { display: flex; gap: 10px; align-items: baseline; justify-content: space-between; }
.status-card :deep(.el-card__body) { padding: 8px 16px; }
.create-card { border-radius: var(--rp-radius-card); }
.create-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.metric-row { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 12px; margin-top: 10px; }
.metric-row .field-label { margin-right: 2px; }
.metric-row .field-hint { margin-left: 0; }
.unit { color: var(--app-text-secondary); font-size: 13px; }
.hint { margin-top: 8px; color: var(--app-text-secondary); font-size: 12px; }
.field-label { color: var(--app-text-secondary); font-size: 12px; white-space: nowrap; }
.field-hint { color: var(--app-muted); font-size: 12px; }
.table-card { flex: 1; min-height: 0; }
.viz-grid-single { grid-template-columns: minmax(0, 1fr); }
.report-text { white-space: pre-wrap; font-size: 12px; line-height: 1.6; }
.generate-form { display: flex; flex-direction: column; gap: 12px; }
.generate-line { display: flex; align-items: flex-start; gap: 10px; flex-wrap: wrap; }
.generate-line .field-label { padding-top: 7px; }
.generate-actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.report-preview { max-height: 45vh; margin: 14px 0 0; padding: 12px; overflow: auto; white-space: pre-wrap; font-size: 12px; line-height: 1.65; background: var(--rp-hl-low); border: 1px solid var(--rp-line); border-radius: 8px; }
</style>
