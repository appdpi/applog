<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { getQuality, type QualityError, type QualityResult } from "@/api/applog";
import {
  deleteAdminSender,
  getAdminDeadLetters,
  getAdminSenders,
  getAdminSettings,
  getSenderCoverage,
  getSenderStorage,
  issueSenderToken,
  revokeSenderToken,
  saveIngestMode,
  updateAdminSender,
  type IngestSettings,
  type SenderConfig,
  type SenderCoverage
} from "@/api/admin";
import { formatBytes, formatNumber, formatTimestamp, defaultRange } from "@/utils/time";
import { useSenderNames } from "@/composables/useSenderNames";

const { senderLabel } = useSenderNames();
const loading = ref(false);
const saving = ref(false);
const sendersError = ref("");
const qualityError = ref("");
const settingsError = ref("");
const coverageError = ref("");
const ingestLoaded = ref(false);
const sendersLoaded = ref(false);
const senders = ref<SenderConfig[]>([]);
const storageLoading = reactive<Record<string, boolean>>({});
const quality = ref<QualityResult | null>(null);
const ingest = ref<IngestSettings>({ mode: "compat", global_token_configured: false, global_token: "" });
const modeDraft = ref<"compat" | "strict">("compat");
const modeSaving = ref(false);
const coverage = ref<Record<string, SenderCoverage>>({});
const range = defaultRange();
const DEAD_LETTER_PAGE_SIZE = 20;
const DEAD_LETTER_RANGES = [
  { label: "全部时间", value: "" },
  { label: "最近 24 小时", value: "24h" },
  { label: "最近 7 天", value: "7d" },
  { label: "最近 30 天", value: "30d" }
] as const;
const DEAD_LETTER_RANGE_MS: Record<string, number> = {
  "24h": 24 * 60 * 60 * 1000,
  "7d": 7 * 24 * 60 * 60 * 1000,
  "30d": 30 * 24 * 60 * 60 * 1000
};
const deadLetterLoading = ref(false);
const deadLetterError = ref("");
const deadLetters = ref<QualityError[]>([]);
const deadLetterTotal = ref(0);
const deadLetterPage = ref(1);
const deadLetterSender = ref("");
const deadLetterRange = ref<(typeof DEAD_LETTER_RANGES)[number]["value"]>("");
const deadLetterFrom = ref("");
const modeDirty = computed(() => modeDraft.value !== ingest.value.mode);
const unconfiguredEnabled = computed(
  () => senders.value.filter(s => s.enabled && !s.token_prefix).length
);

const activeCount = computed(() => {
  const now = Date.now();
  return senders.value.filter(
    s => s.last_seen && now - new Date(s.last_seen).getTime() <= 86400000
  ).length;
});

type CovField = "hostname_pct" | "mac_pct" | "app_name_pct" | "peak_pct";
type CovSamples = "devices" | "app_samples" | "peak_samples";

function covPct(sender: string, field: CovField, samplesField?: CovSamples) {
  const c = coverage.value[sender];
  if (!c) return null;
  if (samplesField && Number(c[samplesField]) === 0) return null;
  const v = Number(c[field]);
  return Number.isFinite(v) ? v : null;
}

function covType(v: number | null) {
  if (v === null) return "info";
  if (v >= 80) return "success";
  if (v >= 20) return "warning";
  return "danger";
}

function covText(v: number | null) {
  if (v === null) return "-";
  return `${Math.round(v)}%`;
}

const dialog = reactive({
  visible: false,
  sender: "",
  display_name: "",
  note: "",
  enabled: true
});

const tokenDialog = reactive({
  visible: false,
  sender: "",
  token: "",
  prefix: "",
  prevUntil: "",
  graceDays: 7,
  hasToken: false
});

function openEdit(row: SenderConfig) {
  dialog.sender = row.sender;
  dialog.display_name = row.display_name ?? "";
  dialog.note = row.note ?? "";
  dialog.enabled = row.enabled;
  dialog.visible = true;
}

async function save() {
  saving.value = true;
  try {
    await updateAdminSender(dialog.sender, {
      display_name: dialog.display_name.trim(),
      note: dialog.note.trim(),
      enabled: dialog.enabled
    });
    ElMessage.success("已保存");
    dialog.visible = false;
    await loadSenders();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "保存失败");
  } finally {
    saving.value = false;
  }
}

async function saveMode() {
  if (!ingestLoaded.value || settingsError.value || !modeDirty.value) return;
  const mode = modeDraft.value;
  const impact = mode === "strict"
    ? (sendersLoaded.value
        ? `严格模式只接受发送端独立令牌，全局令牌不兜底；当前已启用发送端中有 ${unconfiguredEnabled.value} 台未配置独立令牌，切换后会被拒绝。`
        : "严格模式只接受发送端独立令牌，全局令牌不兜底；当前发送端配置尚未成功加载，无法确认影响范围。")
    : (ingest.value.global_token_configured
        ? "兼容模式下，已配置独立令牌的发送端必须匹配；未配置独立令牌的发送端可使用全局令牌。"
        : "兼容模式下，当前全局令牌为空，实现上不会校验令牌（仅开发环境）；请勿在生产依赖此状态。");
  try {
    await ElMessageBox.confirm(
      `切换为${mode === "strict" ? "严格" : "兼容"}模式会立即影响后续入库要求：${impact}确认保存？`,
      "保存令牌模式",
      { type: "warning", confirmButtonText: "保存", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  modeSaving.value = true;
  try {
    await saveIngestMode(mode);
    ingest.value.mode = mode;
    ElMessage.success("令牌模式已保存");
  } catch (err) {
    modeDraft.value = ingest.value.mode;
    ElMessage.error(err instanceof Error ? err.message : "切换失败");
  } finally {
    modeSaving.value = false;
  }
}

function openToken(row: SenderConfig) {
  tokenDialog.sender = row.sender;
  tokenDialog.token = "";
  tokenDialog.prefix = row.token_prefix ?? "";
  tokenDialog.prevUntil = row.prev_token_expires_at ?? "";
  tokenDialog.hasToken = Boolean(row.token_prefix);
  tokenDialog.graceDays = 7;
  tokenDialog.visible = true;
}

const tokenSaving = ref(false);
const tokenCopied = ref(false);
const globalTokenCopied = ref(false);
const removingSender = ref("");

async function copyGlobalToken() {
  if (!ingest.value.global_token) return;
  try {
    await navigator.clipboard.writeText(ingest.value.global_token);
    globalTokenCopied.value = true;
    ElMessage.success("全局令牌已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择令牌文本复制");
  }
}

async function removeSender(row: SenderConfig) {
  try {
    await ElMessageBox.confirm(
      `删除发送端「${row.display_name || row.sender}」会永久删除它的流量/DNS/策略/快照、预聚合、设备资产和令牌配置；接入批次、审计与导出记录保留。确定删除？`,
      "删除发送端",
      {
        type: "error",
        confirmButtonText: "删除",
        cancelButtonText: "取消",
        confirmButtonClass: "el-button--danger"
      }
    );
  } catch {
    return;
  }
  removingSender.value = row.sender;
  try {
    await deleteAdminSender(row.sender);
    ElMessage.success("发送端已删除");
    if (deadLetterSender.value === row.sender) {
      deadLetterSender.value = "";
      deadLetterPage.value = 1;
    }
    await Promise.all([loadSenders(), loadCoverage(), loadDeadLetters()]);
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "删除发送端失败");
  } finally {
    removingSender.value = "";
  }
}

async function copyToken() {
  if (!tokenDialog.token) return;
  try {
    await navigator.clipboard.writeText(tokenDialog.token);
    tokenCopied.value = true;
    ElMessage.success("令牌已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择令牌文本复制");
  }
}

async function confirmCloseToken(): Promise<boolean> {
  if (!tokenDialog.token || tokenCopied.value) return true;
  try {
    await ElMessageBox.confirm(
      "新令牌只显示一次，关闭后将无法再次查看。确定已保存好令牌了吗？",
      "关闭令牌弹窗",
      { type: "warning", confirmButtonText: "仍要关闭", cancelButtonText: "继续保留" }
    );
    return true;
  } catch {
    return false;
  }
}

async function beforeCloseToken(done: () => void) {
  if (tokenSaving.value) return;
  if (await confirmCloseToken()) done();
}

async function closeTokenDialog() {
  if (tokenSaving.value) return;
  if (await confirmCloseToken()) tokenDialog.visible = false;
}

function clearTokenSecret() {
  tokenDialog.token = "";
  tokenCopied.value = false;
}

async function generateToken() {
  try {
    await ElMessageBox.confirm(
      tokenDialog.hasToken
        ? `将轮换 ${tokenDialog.sender} 的令牌，旧令牌在宽限期后失效。`
        : `为 ${tokenDialog.sender} 生成令牌后，该发送端将按兼容/严格模式校验令牌。`,
      tokenDialog.hasToken ? "轮换令牌" : "生成令牌",
      { type: "warning", confirmButtonText: "生成", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  tokenSaving.value = true;
  try {
    const res = await issueSenderToken(tokenDialog.sender, tokenDialog.graceDays);
    tokenDialog.token = res.token;
    tokenDialog.prefix = res.prefix;
    tokenDialog.prevUntil = res.prev_token_expires_at ?? "";
    tokenDialog.hasToken = true;
    tokenCopied.value = false;
    ElMessage.success("令牌已生成，请立即复制保存（只显示一次）");
    await loadSenders();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "生成令牌失败");
  } finally {
    tokenSaving.value = false;
  }
}

async function revokeToken() {
  try {
    await ElMessageBox.confirm(
      `吊销 ${tokenDialog.sender} 的令牌后，该采集端立即无法入库。`,
      "吊销令牌",
      { type: "warning", confirmButtonText: "吊销", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  tokenSaving.value = true;
  try {
    await revokeSenderToken(tokenDialog.sender);
    tokenDialog.token = "";
    tokenDialog.prefix = "";
    tokenDialog.prevUntil = "";
    tokenDialog.hasToken = false;
    tokenCopied.value = false;
    ElMessage.success("已吊销");
    await loadSenders();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "吊销失败");
  } finally {
    tokenSaving.value = false;
  }
}

async function calculateStorage(row: SenderConfig) {
  if (storageLoading[row.sender]) return;
  storageLoading[row.sender] = true;
  try {
    const res = await getSenderStorage(row.sender);
    row.storage_bytes = res.storage_bytes;
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "计算占用失败");
  } finally {
    storageLoading[row.sender] = false;
  }
}

async function loadSenders() {
  sendersError.value = "";
  sendersLoaded.value = false;
  try {
    const s = await getAdminSenders();
    senders.value = s?.rows ?? [];
    sendersLoaded.value = true;
  } catch (err) {
    sendersError.value = err instanceof Error ? err.message : "加载发送端失败";
  }
}

async function loadQuality() {
  qualityError.value = "";
  try {
    quality.value = await getQuality({ from: range.from, to: range.to });
  } catch (err) {
    qualityError.value = err instanceof Error ? err.message : "加载入库质量失败";
  }
}

async function loadDeadLetters() {
  deadLetterLoading.value = true;
  deadLetterError.value = "";
  try {
    const res = await getAdminDeadLetters({
      sender: deadLetterSender.value || undefined,
      from: deadLetterFrom.value || undefined,
      page: deadLetterPage.value,
      page_size: DEAD_LETTER_PAGE_SIZE
    });
    deadLetters.value = res?.rows ?? [];
    deadLetterTotal.value = res?.total ?? 0;
    if (res?.page && res.page > 0) deadLetterPage.value = res.page;
  } catch (err) {
    deadLetterError.value = err instanceof Error ? err.message : "加载死信历史失败";
    deadLetters.value = [];
    deadLetterTotal.value = 0;
  } finally {
    deadLetterLoading.value = false;
  }
}

function applyDeadLetterFilters() {
  const ms = DEAD_LETTER_RANGE_MS[deadLetterRange.value];
  deadLetterFrom.value = ms ? new Date(Date.now() - ms).toISOString() : "";
  deadLetterPage.value = 1;
  loadDeadLetters();
}

function changeDeadLetterPage(next: number) {
  if (next === deadLetterPage.value) return;
  deadLetterPage.value = next;
  loadDeadLetters();
}

async function loadSettings() {
  settingsError.value = "";
  try {
    const settings = await getAdminSettings();
    if (!settings?.ingest) throw new Error("令牌模式读取失败");
    ingest.value = settings.ingest;
    modeDraft.value = settings.ingest.mode;
    ingestLoaded.value = true;
  } catch (err) {
    ingestLoaded.value = false;
    settingsError.value = err instanceof Error ? err.message : "令牌模式读取失败";
  }
}

async function loadCoverage() {
  coverageError.value = "";
  try {
    const cov = await getSenderCoverage();
    coverage.value = Object.fromEntries((cov?.rows ?? []).map(r => [r.sender, r]));
  } catch (err) {
    coverageError.value = err instanceof Error ? err.message : "字段覆盖读取失败";
  }
}

async function load() {
  loading.value = true;
  await Promise.allSettled([loadSenders(), loadQuality(), loadSettings(), loadCoverage(), loadDeadLetters()]);
  loading.value = false;
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="sources">
    <div class="kpi-grid">
      <KpiCard
        label="发送端"
        :value="sendersError ? '—' : formatNumber(senders.length)"
        :hint="sendersError ? '发送端读取失败' : `${activeCount} 台 24h 内有数据`"
        color="var(--rp-c1)"
      />
      <KpiCard
        label="窗口内批次"
        :value="qualityError ? '—' : formatNumber(quality?.batches)"
        :hint="qualityError ? '入库质量读取失败' : `接收 ${formatNumber(quality?.accepted)} 条`"
        color="var(--rp-c2)"
      />
      <KpiCard
        label="窗口内重复 / 死信"
        :value="qualityError ? '—' : `${formatNumber(quality?.duplicates)} / ${formatNumber(quality?.rejected)}`"
        :hint="qualityError ? '入库质量读取失败' : '幂等去重不重复计数'"
        color="var(--rp-c4)"
      />
      <KpiCard
        label="最后批次"
        :value="qualityError ? '—' : formatTimestamp(quality?.last_batch_at)"
        hint="UTC 接收时间"
        color="var(--rp-c5)"
      />
    </div>

    <el-alert v-if="qualityError" type="error" :title="qualityError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="loadQuality">重试</el-button>
      </template>
    </el-alert>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>发送端与令牌</span>
          <div class="mode-row">
            <span class="panel-hint">
              令牌模式
              <el-tooltip
                content="严格模式：只接受发送端独立令牌，未配置令牌的发送端一律拒绝，全局令牌不作为兜底。兼容模式：全局令牌有值时，已配置独立令牌的发送端必须匹配，未配置独立令牌的发送端可使用全局令牌；全局令牌为空时不校验令牌。"
                placement="top"
              >
                <el-icon class="hint-icon">?</el-icon>
              </el-tooltip>
            </span>
            <el-select
              v-model="modeDraft"
              size="small"
              style="width: 110px"
              :disabled="!ingestLoaded || modeSaving || !!settingsError"
            >
              <el-option label="兼容" value="compat" />
              <el-option label="严格" value="strict" />
            </el-select>
            <el-button
              v-if="modeDirty && ingestLoaded && !settingsError"
              type="primary"
              size="small"
              :loading="modeSaving"
              @click="saveMode"
            >保存模式</el-button>
            <el-tag v-if="modeDirty && ingestLoaded && !settingsError" type="warning" size="small">
              未保存
            </el-tag>
            <el-tag v-if="!ingest.global_token_configured" type="warning" size="small">
              未配置全局令牌
            </el-tag>
            <el-tag v-if="coverageError" type="warning" size="small" :title="coverageError">
              字段覆盖不可用
            </el-tag>
          </div>
        </div>
      </template>
      <el-alert v-if="settingsError" type="error" :title="settingsError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadSettings">重试</el-button>
        </template>
      </el-alert>
      <div class="token-policy">
        <div class="token-policy__title">令牌校验口径</div>
        <div>
          <b>当前全局令牌</b>：
          <template v-if="ingest.global_token_configured">
            <code class="global-token">{{ ingest.global_token || "（服务端未返回）" }}</code>
            <el-button
              v-if="ingest.global_token"
              link
              type="primary"
              size="small"
              class="global-token-copy"
              @click="copyGlobalToken"
            >{{ globalTokenCopied ? "已复制" : "复制" }}</el-button>
          </template>
          <template v-else>未配置</template>
        </div>
        <div><b>全局令牌</b>：由部署环境变量 <code>APPLOG_INGEST_TOKEN</code> 配置，修改后需重启服务；本页面显示当前值，不提供在线编辑或轮换。</div>
        <div><b>严格模式</b>：只接受发送端独立令牌；未配置令牌的发送端一律拒绝，全局令牌不作为兜底。</div>
        <div><b>兼容模式</b>：全局令牌有值时，已配置独立令牌的发送端必须匹配；未配置独立令牌的发送端可使用全局令牌。若全局令牌为空，当前实现不会校验令牌，仅适用于开发环境。</div>
      </div>
      <el-alert v-if="sendersError" type="error" :title="sendersError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadSenders">重试</el-button>
        </template>
      </el-alert>
      <div class="panel-hint">占用列为按发送端行数占比估算，不含全局会话聚合与共享接入批次；删除发送端会清空可归属数据及配置/令牌。</div>
      <AppTable :data="senders" size="small" max-height="360" show-overflow :empty-text="sendersError ? '发送端列表加载失败' : '暂无发送端'">
        <vxe-column title="名称" min-width="150">
          <template #default="{ row }">
            <span v-if="row.display_name">{{ row.display_name }}</span>
            <span v-else class="muted">未命名</span>
          </template>
        </vxe-column>
        <vxe-column field="sender" title="Sender" width="150" />
        <vxe-column title="状态" width="80">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">
              {{ row.enabled ? "启用" : "停用" }}
            </el-tag>
          </template>
        </vxe-column>
        <vxe-column field="last_seen" title="最后上报" width="160">
          <template #default="{ row }">{{ formatTimestamp(row.last_seen) }}</template>
        </vxe-column>
        <vxe-column field="devices" title="设备数" width="80" align="right" />
        <vxe-column title="占用估算" width="170" align="right">
          <template #default="{ row }">
            <span v-if="row.storage_bytes != null">约 {{ formatBytes(row.storage_bytes) }}</span>
            <el-button
              link
              type="primary"
              size="small"
              :loading="storageLoading[row.sender]"
              @click="calculateStorage(row)"
            >{{ row.storage_bytes == null ? "计算占用" : "重新计算" }}</el-button>
          </template>
        </vxe-column>
        <vxe-column title="字段覆盖" width="230">
          <template #default="{ row }">
            <div class="cov-tags">
              <el-tooltip content="设备主机名填充率" placement="top">
                <el-tag :type="covType(covPct(row.sender, 'hostname_pct', 'devices'))" size="small">主机名 {{ covText(covPct(row.sender, 'hostname_pct', 'devices')) }}</el-tag>
              </el-tooltip>
              <el-tooltip content="设备 MAC 填充率" placement="top">
                <el-tag :type="covType(covPct(row.sender, 'mac_pct', 'devices'))" size="small">MAC {{ covText(covPct(row.sender, 'mac_pct', 'devices')) }}</el-tag>
              </el-tooltip>
              <el-tooltip content="应用中文名填充率（近 24h app_id>0）" placement="top">
                <el-tag :type="covType(covPct(row.sender, 'app_name_pct', 'app_samples'))" size="small">应用名 {{ covText(covPct(row.sender, 'app_name_pct', 'app_samples')) }}</el-tag>
              </el-tooltip>
              <el-tooltip content="IP 快照峰值字段填充率（近 24h）" placement="top">
                <el-tag :type="covType(covPct(row.sender, 'peak_pct', 'peak_samples'))" size="small">峰值 {{ covText(covPct(row.sender, 'peak_pct', 'peak_samples')) }}</el-tag>
              </el-tooltip>
            </div>
          </template>
        </vxe-column>
        <vxe-column title="令牌" width="150">
          <template #default="{ row }">
            <div v-if="row.token_prefix">
              <div class="mono">{{ row.token_prefix }}…</div>
              <div class="token-meta">
                {{ row.token_last_used_at ? "使用于 " + formatTimestamp(row.token_last_used_at) : "尚未使用" }}
              </div>
            </div>
            <span v-else class="muted">未配置</span>
          </template>
        </vxe-column>
        <vxe-column title="操作" width="180" fixed="right" align="center">
          <template #default="{ row }">
            <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
            <el-button link type="primary" @click="openToken(row)">令牌</el-button>
            <el-button
              link
              type="danger"
              :loading="removingSender === row.sender"
              :disabled="!!removingSender"
              @click="removeSender(row)"
            >删除</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>死信历史</span>
          <span class="panel-hint">完整历史 · 按接收时间倒序</span>
        </div>
      </template>
      <div class="dead-letter-filters">
        <div class="filter-control">
          <span class="filter-label">发送端</span>
          <el-select
            v-model="deadLetterSender"
            size="small"
            clearable
            placeholder="全部发送端"
            style="width: 180px"
            @change="applyDeadLetterFilters"
          >
            <el-option v-for="item in senders" :key="item.sender" :label="item.display_name || item.sender" :value="item.sender" />
          </el-select>
        </div>
        <div class="filter-control">
          <span class="filter-label">时间范围</span>
          <el-select
            v-model="deadLetterRange"
            size="small"
            placeholder="全部时间"
            style="width: 140px"
            @change="applyDeadLetterFilters"
          >
            <el-option v-for="item in DEAD_LETTER_RANGES" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </div>
      </div>
      <el-alert v-if="deadLetterError" type="error" :title="deadLetterError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadDeadLetters">重试</el-button>
        </template>
      </el-alert>
      <AppTable
        :data="deadLetters"
        :loading="deadLetterLoading"
        size="small"
        max-height="260"
        show-overflow
        :empty-text="deadLetterError ? '死信历史读取失败' : '没有死信'"
      >
        <vxe-column field="received_at" title="接收时间" width="180">
          <template #default="{ row }">{{ formatTimestamp(row.received_at) }}</template>
        </vxe-column>
        <vxe-column field="sender" title="发送端" width="150" :formatter="({ cellValue }) => senderLabel(cellValue)" />
        <vxe-column field="type" title="类型" width="100" />
        <vxe-column field="reason" title="原因" min-width="320" />
      </AppTable>
      <div class="dead-letter-pager">
        <span class="muted">共 {{ formatNumber(deadLetterTotal) }} 条 · 每页 {{ DEAD_LETTER_PAGE_SIZE }} 条</span>
        <el-pagination
          :current-page="deadLetterPage"
          :page-size="DEAD_LETTER_PAGE_SIZE"
          :total="deadLetterTotal"
          :pager-count="5"
          layout="prev, pager, next"
          size="small"
          :disabled="deadLetterLoading"
          @current-change="changeDeadLetterPage"
        />
      </div>
    </el-card>

    <el-dialog v-model="dialog.visible" title="编辑发送端" width="min(420px, calc(100vw - 24px))">
      <div class="dialog-form">
        <div class="field">
          <div class="field-label">Sender</div>
          <div class="field-value mono">{{ dialog.sender }}</div>
        </div>
        <el-input v-model="dialog.display_name" maxlength="40" show-word-limit placeholder="例如：客厅 OpenWrt" />
        <el-input v-model="dialog.note" maxlength="120" show-word-limit placeholder="备注（可选）" />
        <div class="field-row">
          <span>启用（停用后拒绝该发送端的数据）</span>
          <el-switch v-model="dialog.enabled" />
        </div>
      </div>
      <template #footer>
        <el-button @click="dialog.visible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="tokenDialog.visible"
      title="发送端令牌"
      width="min(460px, calc(100vw - 24px))"
      :before-close="beforeCloseToken"
      :close-on-click-modal="!tokenSaving"
      :close-on-press-escape="!tokenSaving"
      @closed="clearTokenSecret"
    >
      <div class="dialog-form">
        <div class="field">
          <div class="field-label">Sender</div>
          <div class="field-value mono">{{ tokenDialog.sender }}</div>
        </div>
        <div v-if="tokenDialog.token" class="token-box">
          <div class="field-label">新令牌（只显示一次，请立即复制）</div>
          <el-input :model-value="tokenDialog.token" readonly class="mono" />
          <el-button type="primary" plain @click="copyToken">复制令牌</el-button>
          <div v-if="tokenDialog.prevUntil" class="token-meta">
            旧令牌可用至 {{ formatTimestamp(tokenDialog.prevUntil) }}
          </div>
        </div>
        <div v-else-if="tokenDialog.hasToken" class="token-meta">
          当前令牌前缀 {{ tokenDialog.prefix }}…
        </div>
        <div v-else class="token-meta">该发送端尚未配置令牌，将使用全局令牌（兼容模式）。</div>
        <div class="field-row">
          <span>轮换宽限期</span>
          <el-input-number v-model="tokenDialog.graceDays" :min="0" :max="30" size="small" />
          <span class="token-meta">天</span>
        </div>
      </div>
      <template #footer>
        <el-button v-if="tokenDialog.hasToken" type="danger" plain :disabled="tokenSaving" @click="revokeToken">吊销</el-button>
        <el-button :disabled="tokenSaving" @click="closeTokenDialog">关闭</el-button>
        <el-button type="primary" :loading="tokenSaving" :disabled="tokenSaving" @click="generateToken">
          {{ tokenDialog.hasToken ? "轮换" : "生成" }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.sources { display: flex; flex-direction: column; gap: 12px; }
.kpi-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; }
.panel-hint { color: var(--app-muted); font-size: 12px; }
.token-policy { margin: 0 0 12px; padding: 10px 12px; color: var(--app-text-secondary); font-size: 12px; line-height: 1.7; background: var(--rp-hl-low); border: 1px solid var(--rp-line); border-radius: 8px; }
.token-policy__title { margin-bottom: 2px; color: var(--app-title); font-size: 13px; font-weight: 600; }
.token-policy code { padding: 1px 4px; color: var(--app-text); background: var(--rp-surface); border-radius: 4px; font-family: var(--app-font-mono, monospace); }
.token-policy code.global-token { display: inline-block; max-width: 100%; overflow-wrap: anywhere; word-break: break-all; }
.global-token-copy { margin-left: 4px; vertical-align: baseline; }
.mode-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.cov-tags { display: flex; flex-wrap: wrap; gap: 3px; }
.muted { color: var(--app-muted); }
.token-meta { color: var(--app-muted); font-size: 12px; }
.token-box { display: flex; flex-direction: column; gap: 6px; }
.dialog-form { display: flex; flex-direction: column; gap: 10px; }
.field-label { color: var(--app-text-secondary); font-size: 12px; }
.field-value { font-size: 13px; }
.mono { font-family: var(--app-font-mono, monospace); }
.dead-letter-filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin-bottom: 8px; }
.filter-control { display: flex; align-items: center; gap: 6px; min-width: 0; }
.filter-label { color: var(--app-text-secondary); font-size: 12px; white-space: nowrap; }
.dead-letter-pager { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; margin-top: 10px; }
.dead-letter-pager .muted { font-size: 12px; }
.field-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 13px; }

@media (max-width: 760px) {
  .kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

</style>
