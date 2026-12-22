<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage, ElMessageBox } from "element-plus";
import { getAdminJobs, type AdminJobs } from "@/api/admin";
import {
  deleteReport,
  downloadExportJob,
  type ExportJob,
  type ReportSchedule
} from "@/api/applog";
import { formatNumber, formatTimestamp } from "@/utils/time";
import { downloadReportMarkdown, reportMetricText } from "@/utils/reports";

const narrow = useMediaQuery("(max-width: 768px)");

const loading = ref(false);
const dataError = ref("");
const data = ref<AdminJobs>({ reports: [], exports: [] });
const viewing = ref<ReportSchedule | null>(null);
const dialogVisible = ref(false);
let timer: number | undefined;

const reportFailed = computed(
  () => data.value.reports.filter(r => r.last_status === "error" || r.last_status === "webhook_error").length
);
const exportPending = computed(
  () => data.value.exports.filter(j => j.status === "pending" || j.status === "running").length
);
const exportFailed = computed(() => data.value.exports.filter(j => j.status === "failed").length);

function reportStatus(row: ReportSchedule) {
  if (!row.last_status) return { label: "未运行", type: "info" as const };
  if (row.last_status === "ok") return { label: "正常", type: "success" as const };
  if (row.last_status === "error") return { label: "运行失败", type: "danger" as const };
  if (row.last_status === "webhook_error") return { label: "通知失败", type: "danger" as const };
  return { label: row.last_status, type: "danger" as const };
}

function kindLabel(kind: string) {
  return ({
    top: "排行",
    sessions: "会话",
    dns: "DNS",
    "domain-intel": "域名情报",
    traffic: "策略事件",
    devices: "内网设备"
  } as Record<string, string>)[kind] ?? kind;
}

function exportStatus(row: ExportJob) {
  const map: Record<string, { label: string; type: "info" | "warning" | "success" | "danger" }> = {
    pending: { label: "等待", type: "info" },
    running: { label: "运行中", type: "warning" },
    done: { label: "完成", type: "success" },
    failed: { label: "失败", type: "danger" }
  };
  return map[row.status] ?? { label: row.status, type: "info" };
}

async function load(silent = false) {
  if (!silent) loading.value = true;
  dataError.value = "";
  try {
    data.value = await getAdminJobs();
  } catch (err) {
    dataError.value = err instanceof Error ? err.message : "加载任务失败";
    if (!silent) data.value = { reports: [], exports: [] };
  } finally {
    if (!silent) loading.value = false;
  }
}

function viewReport(row: ReportSchedule) {
  viewing.value = row;
  dialogVisible.value = true;
}

function exportReport(row: ReportSchedule | null) {
  if (!row?.last_report) return;
  downloadReportMarkdown(`${row.name || "applog-report"}.md`, row.last_report);
}

async function removeReport(row: ReportSchedule) {
  try {
    await ElMessageBox.confirm(`删除报表任务「${row.name}」？`, "确认删除", {
      type: "warning",
      confirmButtonText: "删除",
      cancelButtonText: "取消"
    });
  } catch {
    return;
  }
  try {
    await deleteReport(row.id);
    ElMessage.success("已删除");
    await load();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "删除失败");
  }
}

async function download(row: ExportJob) {
  try {
    await downloadExportJob(row);
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "下载失败");
  }
}

onMounted(() => {
  load();
  timer = window.setInterval(() => {
    if (exportPending.value > 0) load(true);
  }, 5000);
});

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer);
});
</script>

<template>
  <div v-loading="loading" class="jobs">
    <div class="page-toolbar">
      <span class="page-hint">仅展示定时报表与导出任务；维护与范围删除在「存储与保留」。等待中的导出任务会自动刷新。</span>
      <el-button size="small" :loading="loading" @click="load()">刷新本页</el-button>
    </div>

    <el-alert v-if="dataError" type="error" :title="dataError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="load()">重试</el-button>
      </template>
    </el-alert>

    <div class="kpi-grid">
      <KpiCard
        label="报表任务"
        :value="dataError ? '—' : formatNumber(data.reports.length)"
        :hint="dataError ? '任务读取失败' : `失败 ${reportFailed}`"
        color="var(--rp-c1)"
      />
      <KpiCard
        label="导出任务"
        :value="dataError ? '—' : formatNumber(data.exports.length)"
        :hint="dataError ? '任务读取失败' : `等待 ${exportPending} · 失败 ${exportFailed}`"
        color="var(--rp-c2)"
      />
    </div>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>报表任务</span>
        </div>
      </template>
      <AppTable :data="data.reports" size="small" max-height="300" show-overflow :empty-text="dataError ? '报表任务读取失败' : '暂无报表任务'">
        <vxe-column field="name" title="名称" min-width="160" />
        <vxe-column title="指标" min-width="200">
          <template #default="{ row }">{{ reportMetricText(row.params) }}</template>
        </vxe-column>
        <vxe-column field="created_by" title="创建人" width="120" />
        <vxe-column field="interval_hours" title="间隔(h)" width="90" align="right" />
        <vxe-column field="last_run_at" title="最近运行" width="180">
          <template #default="{ row }">{{ formatTimestamp(row.last_run_at) }}</template>
        </vxe-column>
        <vxe-column title="状态" width="110">
          <template #default="{ row }">
            <el-tag :type="reportStatus(row).type" size="small">{{ reportStatus(row).label }}</el-tag>
          </template>
        </vxe-column>
        <vxe-column title="操作" :width="narrow ? 88 : 150" fixed="right" align="center">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="!row.last_report"
              :title="row.last_report ? '' : '尚无最近一次报表内容'"
              @click="viewReport(row)"
            >查看</el-button>
            <el-button link type="danger" @click="removeReport(row)">删除</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>导出任务（最近 200 条）</span>
        </div>
      </template>
      <AppTable :data="data.exports" size="small" max-height="300" show-overflow :empty-text="dataError ? '导出任务读取失败' : '暂无导出任务'">
        <vxe-column field="created_at" title="创建时间" width="180">
          <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
        </vxe-column>
        <vxe-column field="created_by" title="创建人" width="120" />
        <vxe-column field="kind" title="类型" width="100" :formatter="({ cellValue }) => kindLabel(cellValue)" />
        <vxe-column title="状态" width="110">
          <template #default="{ row }">
            <el-tag :type="exportStatus(row).type" size="small">{{ exportStatus(row).label }}</el-tag>
          </template>
        </vxe-column>
        <vxe-column field="filename" title="文件" min-width="220" />
        <vxe-column field="error" title="错误" min-width="180" />
        <vxe-column title="操作" :width="narrow ? 60 : 100" fixed="right" align="center">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="row.status !== 'done'"
              :title="row.status === 'done' ? '' : '仅已完成任务可下载'"
              @click="download(row)"
            >下载</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="viewing ? `最近报表 · ${viewing.name}` : '最近报表'"
      width="min(720px, calc(100vw - 24px))"
    >
      <div v-if="viewing" class="report-meta">
        <span>类型：{{ kindLabel(viewing.kind) }}</span>
        <span>指标：{{ reportMetricText(viewing.params) }}</span>
        <span>
          状态：
          <el-tag :type="reportStatus(viewing).type" size="small">{{ reportStatus(viewing).label }}</el-tag>
        </span>
        <span>周期：每 {{ viewing.interval_hours }} 小时</span>
        <span>最近运行：{{ viewing.last_run_at ? formatTimestamp(viewing.last_run_at) : "尚未运行" }}</span>
        <span>创建人：{{ viewing.created_by || "-" }}</span>
      </div>
      <pre class="report-text">{{ viewing?.last_report || "暂无内容" }}</pre>
      <template #footer>
        <el-button :disabled="!viewing?.last_report" @click="exportReport(viewing)">导出 Markdown</el-button>
        <el-button @click="dialogVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.jobs { display: flex; flex-direction: column; gap: 12px; }
.page-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.page-hint { color: var(--app-muted); font-size: 12px; }
.kpi-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; align-items: center; justify-content: space-between; }
.report-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 16px; margin-bottom: 10px; color: var(--app-text-secondary); font-size: 12px; }
.report-text { max-height: 60vh; overflow: auto; white-space: pre-wrap; font-size: 12px; line-height: 1.6; }
</style>
