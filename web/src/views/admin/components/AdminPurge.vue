<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ElMessage } from "element-plus";
import {
  cancelPurgeJob,
  createPurgeJob,
  getPurgeJobs,
  getPurgeSenders,
  previewPurge,
  type PurgeJob,
  type PurgePreview,
  type PurgeRequest,
  type PurgeSenderOption
} from "@/api/admin";
import { formatBytes, formatNumber, formatTimestamp } from "@/utils/time";

const MODULES = [
  { value: "flow", label: "流量日志" },
  { value: "dns", label: "DNS 日志" },
  { value: "traffic", label: "策略事件" },
  { value: "snapshot", label: "设备快照" },
  { value: "qoe", label: "体验聚合" },
  { value: "agg", label: "趋势聚合" },
  { value: "session", label: "会话聚合" },
  { value: "meta", label: "设备元数据" }
] as const;

const scope = ref<"all" | "sender">("sender");
const sender = ref("");
const range = ref<[string, string] | null>(null);
const modules = ref<string[]>(["flow"]);
const archive = ref(false);
const senders = ref<PurgeSenderOption[]>([]);
const sendersError = ref("");
const preview = ref<PurgePreview | null>(null);
const previewRequest = ref<PurgeRequest | null>(null);
const previewKey = ref("");
const previewing = ref(false);
const jobs = ref<PurgeJob[]>([]);
const jobsError = ref("");
const loadingJobs = ref(false);
const cancellingJobId = ref<number | null>(null);
const submitting = ref(false);
const dialogVisible = ref(false);
const confirmText = ref("");
let timer: number | undefined;

const request = computed<PurgeRequest>(() => {
  const req: PurgeRequest = { scope: scope.value, modules: modules.value, archive: archive.value };
  if (scope.value === "sender") req.sender = sender.value;
  if (range.value) {
    req.from = `${range.value[0]}T00:00:00Z`;
    const end = new Date(`${range.value[1]}T00:00:00Z`);
    end.setUTCDate(end.getUTCDate() + 1);
    req.to = end.toISOString().replace(/\.\d{3}Z$/, "Z");
  }
  return req;
});

const requestKey = computed(() => JSON.stringify(request.value));

const scopeValid = computed(() => {
  if (!sender.value && scope.value === "sender") return false;
  if (!modules.value.length) return false;
  if (scope.value === "all" && !range.value) return false;
  if (scope.value === "sender" && modules.value.includes("session") && !modules.value.includes("flow"))
    return false;
  return true;
});

const previewCurrent = computed(
  () => Boolean(preview.value) && previewKey.value === requestKey.value
);

const canDelete = computed(() => scopeValid.value && previewCurrent.value);

watch(
  request,
  () => {
    preview.value = null;
    previewRequest.value = null;
    previewKey.value = "";
  },
  { deep: true }
);

const summary = computed(() => {
  if (!preview.value) return "";
  const mods = preview.value.modules
    .filter((m) => m.rows > 0 || m.fast_path)
    .map((m) => `${m.module}: ${formatNumber(m.rows)} 行`)
    .join("，");
  return `共 ${formatNumber(preview.value.total_rows)} 行，约 ${formatBytes(
    preview.value.estimated_bytes
  )}；${mods || "无匹配数据"}`;
});

async function loadSenders() {
  sendersError.value = "";
  try {
    const rows = await getPurgeSenders();
    senders.value = rows.rows;
  } catch (err) {
    senders.value = [];
    sendersError.value = err instanceof Error ? err.message : "加载发送端失败";
  }
}

async function runPreview() {
  if (!scopeValid.value) {
    ElMessage.warning("请补全删除范围（按发送端清理会话聚合必须同时选择流量日志）");
    return;
  }
  const req = request.value;
  const key = requestKey.value;
  preview.value = null;
  previewRequest.value = null;
  previewKey.value = "";
  previewing.value = true;
  try {
    const res = await previewPurge(req);
    if (requestKey.value !== key) {
      ElMessage.warning("预览期间条件已变化，请重新预览");
      return;
    }
    preview.value = res;
    previewRequest.value = req;
    previewKey.value = key;
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.error || "预览失败");
  } finally {
    previewing.value = false;
  }
}

function openDialog() {
  if (!scopeValid.value) {
    ElMessage.warning("请补全删除范围（按发送端清理会话聚合必须同时选择流量日志）");
    return;
  }
  if (!previewCurrent.value) {
    ElMessage.warning("请先预览当前删除条件，预览后条件变化需要重新预览");
    return;
  }
  confirmText.value = "";
  dialogVisible.value = true;
}

async function submit() {
  if (confirmText.value !== "DELETE") {
    ElMessage.warning('请输入 DELETE 确认');
    return;
  }
  if (!canDelete.value || !previewRequest.value) {
    ElMessage.warning("当前条件没有有效预览，请重新预览");
    return;
  }
  submitting.value = true;
  try {
    await createPurgeJob(previewRequest.value);
    ElMessage.success("删除任务已提交");
    dialogVisible.value = false;
    preview.value = null;
    previewRequest.value = null;
    previewKey.value = "";
    await loadJobs();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.error || "提交失败");
  } finally {
    submitting.value = false;
  }
}

async function loadJobs() {
  loadingJobs.value = true;
  jobsError.value = "";
  try {
    const rows = await getPurgeJobs(20);
    jobs.value = rows.rows;
  } catch (err) {
    jobsError.value = err instanceof Error ? err.message : "加载删除任务失败";
  } finally {
    loadingJobs.value = false;
  }
}

async function cancel(job: PurgeJob) {
  cancellingJobId.value = job.id;
  try {
    await cancelPurgeJob(job.id);
    ElMessage.success("已取消");
    await loadJobs();
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.error || "取消失败");
  } finally {
    cancellingJobId.value = null;
  }
}

function statusType(s: string) {
  if (s === "done") return "success";
  if (s === "failed") return "danger";
  if (s === "running") return "warning";
  return "info";
}

function statusLabel(s: string) {
  return ({ pending: "等待", running: "执行中", done: "完成", failed: "失败", cancelled: "已取消" } as Record<string, string>)[s] ?? s;
}

function moduleLabel(s: string) {
  return MODULES.find(m => m.value === s)?.label ?? s;
}

function senderName(s: string) {
  const row = senders.value.find(item => item.sender === s);
  return row?.display_name || s || "-";
}

onMounted(async () => {
  await Promise.all([loadSenders(), loadJobs()]);
  timer = window.setInterval(() => {
    if (jobs.value.some((j) => j.status === "pending" || j.status === "running")) loadJobs();
  }, 3000);
});

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer);
});
</script>

<template>
  <el-card shadow="never" class="panel">
    <template #header>
      <div class="panel-head">
        <span>范围删除</span>
        <el-button size="small" :loading="loadingJobs" @click="loadJobs">刷新任务</el-button>
      </div>
    </template>
    <div class="purge-form">
      <el-radio-group v-model="scope" size="small">
        <el-radio-button value="sender">按发送端</el-radio-button>
        <el-radio-button value="all">按时间范围</el-radio-button>
      </el-radio-group>
      <el-select
        v-if="scope === 'sender'"
        v-model="sender"
        filterable
        placeholder="选择发送端"
        size="small"
        style="width: 220px"
        :loading="!senders.length && !sendersError"
      >
        <el-option
          v-for="s in senders"
          :key="s.sender"
          :label="s.display_name || s.sender"
          :value="s.sender"
        />
      </el-select>
      <el-date-picker
        v-model="range"
        type="daterange"
        value-format="YYYY-MM-DD"
        size="small"
        start-placeholder="开始日期"
        end-placeholder="结束日期"
        title="结束日期包含当天"
        class="purge-date"
      />
      <el-button :loading="previewing" @click="runPreview">预览</el-button>
      <el-button
        type="danger"
        plain
        :disabled="!canDelete"
        :title="canDelete ? '' : '请先预览当前条件'"
        @click="openDialog"
      >删除…</el-button>
    </div>
    <el-alert v-if="sendersError" type="warning" :title="sendersError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="loadSenders">重新加载发送端</el-button>
      </template>
    </el-alert>
    <div class="modules">
      <el-checkbox-group v-model="modules" size="small">
        <el-checkbox v-for="m in MODULES" :key="m.value" :value="m.value" :label="m.label" />
      </el-checkbox-group>
      <el-checkbox v-model="archive" size="small" class="archive-check">范围删除前先归档（CSV.GZ，存到导出目录）</el-checkbox>
    </div>
    <div class="panel-hint">
      按发送端可不选日期（清空该发送端全部历史）；按时间范围必须选日期。整日范围在 native 模式会直接 DROP 分区，TimescaleDB 模式按行删除。删除 flow 会级联删除对应体验聚合并按剩余流量重建会话聚合；删除 snapshot 会级联删除趋势聚合。会话聚合无 sender 维度，按发送端删除时必须同时勾选流量日志。
    </div>
    <div v-if="preview && previewCurrent" class="preview">
      <div class="preview-summary">{{ summary }}</div>
      <ul v-if="preview.warnings?.length" class="warnings">
        <li v-for="w in preview.warnings" :key="w">{{ w }}</li>
      </ul>
      <AppTable :data="preview.modules" size="small" max-height="200" empty-text="无数据">
        <vxe-column field="module" title="模块" width="100" :formatter="({ cellValue }) => moduleLabel(cellValue)" />
        <vxe-column title="行数" width="120" align="right">
          <template #default="{ row }">{{ formatNumber(row.rows) }}</template>
        </vxe-column>
        <vxe-column title="估算大小" width="120" align="right">
          <template #default="{ row }">{{ formatBytes(row.bytes) }}</template>
        </vxe-column>
        <vxe-column title="方式" width="160">
          <template #default="{ row }">
            <el-tag v-if="row.fast_path" type="warning" size="small">DROP 分区</el-tag>
            <span v-else>{{ row.note || "按行删除" }}</span>
          </template>
        </vxe-column>
      </AppTable>
    </div>
    <div class="jobs">
      <div class="group-title">删除任务（最近 20 条）</div>
      <el-alert v-if="jobsError" type="error" :title="jobsError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadJobs">重新加载任务</el-button>
        </template>
      </el-alert>
      <AppTable :data="jobs" size="small" max-height="320" :empty-text="jobsError ? '删除任务读取失败' : '暂无删除任务'">
        <vxe-column field="id" title="#" width="60" />
        <vxe-column title="创建" width="150">
          <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
        </vxe-column>
        <vxe-column title="范围" min-width="200" show-overflow>
          <template #default="{ row }">
            {{ row.scope === "all" ? "全部发送端" : senderName(row.sender) }}
            <span class="muted">{{ (row.modules ?? []).map(moduleLabel).join("、") }}</span>
          </template>
        </vxe-column>
        <vxe-column title="状态" width="110">
          <template #default="{ row }">
            <el-tag :type="statusType(row.status)" size="small">{{ statusLabel(row.status) }}</el-tag>
            <el-button
              v-if="row.status === 'pending'"
              link
              type="danger"
              size="small"
              :loading="cancellingJobId === row.id"
              :disabled="cancellingJobId !== null"
              @click="cancel(row)"
            >取消</el-button>
          </template>
        </vxe-column>
        <vxe-column title="行数" width="100" align="right">
          <template #default="{ row }">{{ formatNumber(row.rows_deleted) }}</template>
        </vxe-column>
        <vxe-column title="托管（前→后）" width="180" align="right">
          <template #default="{ row }">{{ formatBytes(row.bytes_before) }} → {{ formatBytes(row.bytes_after) }}</template>
        </vxe-column>
        <vxe-column title="进度 / 错误" min-width="200" show-overflow>
          <template #default="{ row }">{{ row.error || row.progress || "-" }}</template>
        </vxe-column>
      </AppTable>
    </div>

    <el-dialog
    v-model="dialogVisible"
    title="确认删除数据"
    width="min(460px, calc(100vw - 24px))"
    :close-on-click-modal="!submitting"
    :close-on-press-escape="!submitting"
  >
      <div class="dialog-summary">{{ summary }}</div>
      <div class="panel-hint">删除不可撤销。请输入 DELETE 确认执行。</div>
      <el-input v-model="confirmText" size="small" placeholder="DELETE" class="confirm-input" />
      <template #footer>
        <el-button :disabled="submitting" @click="dialogVisible = false">取消</el-button>
        <el-button type="danger" :loading="submitting" @click="submit">确认删除</el-button>
      </template>
    </el-dialog>
  </el-card>
</template>

<style scoped>
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; align-items: center; justify-content: space-between; }
.panel-hint { margin-top: 8px; color: var(--app-muted); font-size: 12px; line-height: 1.6; }
.purge-form { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.purge-form :deep(.purge-date) { flex: 0 0 200px; width: 200px; }
.modules { margin-top: 10px; display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.archive-check { color: var(--app-text-secondary); }
.preview { margin-top: 12px; }
.preview-summary { font-size: 13px; }
.warnings { margin: 6px 0 0; padding-left: 18px; color: var(--el-color-warning); font-size: 12px; }
.jobs { margin-top: 14px; }
.group-title { margin: 10px 0 6px; color: var(--app-text-secondary); font-size: 12px; font-weight: 600; }
.muted { margin-left: 6px; color: var(--app-muted); font-size: 12px; }
.dialog-summary { font-size: 13px; margin-bottom: 8px; }
.confirm-input { margin-top: 8px; }
</style>
