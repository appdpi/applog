<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { onMounted, reactive, ref } from "vue";
import { ElMessage } from "element-plus";
import {
  ackAllSystemEvents,
  ackSystemEvent,
  getAdminSettings,
  getNotifyDeliveries,
  getSystemEvents,
  saveNotifySettings,
  testNotify,
  type NotifyDelivery,
  type NotifySettings,
  type SystemEvent
} from "@/api/admin";
import { formatTimestamp } from "@/utils/time";

const KINDS = [
  { value: "storage", label: "容量水位" },
  { value: "maintenance", label: "维护" },
  { value: "ingest_lag", label: "入库滞后" },
  { value: "sender_silent", label: "发送端停报" },
  { value: "dead_letter", label: "死信" },
  { value: "purge", label: "范围删除" },
  { value: "token_reject", label: "令牌拒绝" },
  { value: "test", label: "测试" }
] as const;

const events = ref<SystemEvent[]>([]);
const unacked = ref(0);
const loading = ref(false);
const eventsError = ref("");
const onlyUnacked = ref(false);
const level = ref("");
const kind = ref("");
const acking = ref(false);
const ackingId = ref<number | null>(null);

const notify = reactive<NotifySettings>({
  webhook_url: "",
  enabled: false,
  events: [],
  secret_configured: false
});
const secret = ref("");
const notifyLoading = ref(false);
const notifyError = ref("");
const notifyLoaded = ref(false);
const deliveriesError = ref("");
const saving = ref(false);
const testing = ref(false);
const deliveries = ref<NotifyDelivery[]>([]);
const detailVisible = ref(false);
const detailEvent = ref<SystemEvent | null>(null);

const LEVEL_LABEL: Record<string, string> = {
  info: "信息",
  warning: "警告",
  error: "错误",
  critical: "严重"
};

function levelLabel(value: string) {
  return LEVEL_LABEL[value] ?? value;
}

function kindLabel(value: string) {
  return KINDS.find(k => k.value === value)?.label ?? value;
}

function deliverStatusLabel(value: string) {
  return ({ ok: "成功", error: "失败", failed: "失败" } as Record<string, string>)[value] ?? value;
}

function levelType(l: string) {
  if (l === "error" || l === "critical") return "danger";
  if (l === "warning") return "warning";
  return "info";
}

async function loadEvents() {
  loading.value = true;
  eventsError.value = "";
  try {
    const data = await getSystemEvents({
      limit: 100,
      unacked: onlyUnacked.value,
      level: level.value,
      kind: kind.value
    });
    events.value = data.rows;
    unacked.value = data.unacked;
  } catch (err) {
    eventsError.value = err instanceof Error ? err.message : "加载事件失败";
  } finally {
    loading.value = false;
  }
}

async function loadNotify() {
  notifyLoading.value = true;
  notifyError.value = "";
  try {
    const s = await getAdminSettings();
    if (s?.notify_error) throw new Error(s.notify_error);
    if (!s?.notify) throw new Error("通知配置读取失败");
    notify.webhook_url = s.notify.webhook_url ?? "";
    notify.enabled = s.notify.enabled;
    notify.events = s.notify.events ?? [];
    notify.secret_configured = s.notify.secret_configured ?? false;
    notifyLoaded.value = true;
  } catch (err) {
    notifyLoaded.value = false;
    notifyError.value = err instanceof Error ? err.message : "通知配置读取失败";
  } finally {
    notifyLoading.value = false;
  }
}

async function loadDeliveries() {
  deliveriesError.value = "";
  try {
    const d = await getNotifyDeliveries(10);
    deliveries.value = d.rows;
  } catch (err) {
    deliveriesError.value = err instanceof Error ? err.message : "加载投递记录失败";
  }
}

async function saveNotify() {
  if (!notifyLoaded.value || notifyError.value) return;
  if (notify.enabled && !notify.webhook_url.trim()) {
    ElMessage.warning("启用通知前请填写 Webhook URL");
    return;
  }
  if (notify.enabled && !notify.events.length) {
    ElMessage.warning("启用通知前至少选择一类投递事件");
    return;
  }
  saving.value = true;
  try {
    await saveNotifySettings({
      webhook_url: notify.webhook_url,
      enabled: notify.enabled,
      events: notify.events,
      secret: secret.value
    });
    secret.value = "";
    ElMessage.success("已保存");
    await Promise.allSettled([loadNotify(), loadDeliveries()]);
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.error || "保存失败");
  } finally {
    saving.value = false;
  }
}

async function sendTest() {
  testing.value = true;
  try {
    const r = await testNotify();
    ElMessage.success(r.created ? "测试事件已创建，投递结果见下方" : "事件已存在（6h 冷却），未重复创建");
    await Promise.allSettled([loadEvents(), loadNotify(), loadDeliveries()]);
  } catch (e: any) {
    ElMessage.error(e?.response?.data?.error || "测试失败");
  } finally {
    testing.value = false;
  }
}

async function ack(row: SystemEvent) {
  ackingId.value = row.id;
  try {
    await ackSystemEvent(row.id);
    await loadEvents();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "标记已读失败");
  } finally {
    ackingId.value = null;
  }
}

async function ackAll() {
  acking.value = true;
  try {
    const r = await ackAllSystemEvents();
    ElMessage.success(`已标记 ${r.count} 条`);
    await loadEvents();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "全部标为已读失败");
  } finally {
    acking.value = false;
  }
}

function detailPretty(e: SystemEvent | null) {
  if (!e?.detail) return "";
  try {
    return JSON.stringify(e.detail, null, 2);
  } catch {
    return "";
  }
}

function openDetail(e: SystemEvent) {
  detailEvent.value = e;
  detailVisible.value = true;
}

onMounted(() => {
  loadEvents();
  loadNotify();
  loadDeliveries();
});
</script>

<template>
  <div class="events">
    <el-card v-loading="notifyLoading" shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>通知（Webhook）</span>
          <el-button
            size="small"
            :loading="testing"
            :disabled="notifyLoading || !!notifyError"
            @click="sendTest"
          >测试发送</el-button>
        </div>
      </template>
      <el-alert v-if="notifyError" type="error" :title="notifyError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadNotify">重新加载</el-button>
        </template>
      </el-alert>
      <template v-if="notifyLoaded && !notifyError">
      <div class="notify-form">
        <div class="notify-field notify-field--switch">
          <span class="field-label">通知开关</span>
          <el-switch v-model="notify.enabled" active-text="启用" />
        </div>
        <div class="notify-field notify-field--url">
          <span class="field-label">Webhook 地址</span>
          <el-input
            v-model="notify.webhook_url"
            size="small"
            placeholder="https://example.com/applog-hook"
          />
        </div>
        <div class="notify-field notify-field--secret">
          <span class="field-label">签名密钥（可选）</span>
          <el-input
            v-model="secret"
            size="small"
            type="password"
            show-password
            :placeholder="notify.secret_configured ? '已配置，留空保持不变' : '留空则不签名'"
          />
        </div>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="notifyLoading || !!notifyError"
          @click="saveNotify"
        >保存通知</el-button>
      </div>
      <div class="events-picker">
        <span class="label">投递事件</span>
        <el-checkbox-group v-model="notify.events" size="small">
          <el-checkbox v-for="k in KINDS" :key="k.value" :value="k.value" :label="k.label" />
        </el-checkbox-group>
      </div>
      <div class="panel-hint">
        投递带 <code>X-Applog-Event</code> 与 HMAC-SHA256 签名 <code>X-Applog-Signature: sha256=…</code>；5 秒超时，失败按 1/2/3 秒退避重试 3 次。
        测试发送使用已保存的配置，表单修改后请先保存。
      </div>
      <div class="group-title">最近投递</div>
      <el-alert v-if="deliveriesError" type="warning" :title="deliveriesError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadDeliveries">重试</el-button>
        </template>
      </el-alert>
      <AppTable :data="deliveries" size="small" max-height="200" :empty-text="deliveriesError ? '投递记录读取失败' : '暂无投递记录'">
        <vxe-column field="ts" title="时间" width="160">
          <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
        </vxe-column>
        <vxe-column field="event_id" title="事件" width="180" show-overflow>
          <template #default="{ row }">
            <span :title="row.event_title || '事件记录不可用'">{{ row.event_title || `#${row.event_id}` }}</span>
          </template>
        </vxe-column>
        <vxe-column field="url" title="目标 URL" min-width="240" show-overflow />
        <vxe-column title="结果" width="100">
          <template #default="{ row }">
            <el-tag :type="row.status === 'ok' ? 'success' : 'danger'" size="small">{{ deliverStatusLabel(row.status) }}</el-tag>
          </template>
        </vxe-column>
        <vxe-column field="http_status" title="HTTP" width="70" />
        <vxe-column field="attempts" title="尝试" width="70" />
        <vxe-column field="error" title="错误" min-width="200" show-overflow />
      </AppTable>
      </template>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <div class="panel-head">
          <span>系统事件 <el-badge v-if="unacked" :value="unacked" type="danger" /></span>
          <div class="head-actions">
            <el-button size="small" :loading="acking" :disabled="!unacked" @click="ackAll">全部已读</el-button>
            <el-button size="small" @click="loadEvents">刷新</el-button>
          </div>
        </div>
      </template>
      <el-alert v-if="eventsError" type="error" :title="eventsError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadEvents">重试</el-button>
        </template>
      </el-alert>
      <div class="filters">
        <el-select v-model="level" size="small" placeholder="级别" clearable style="width: 110px" @change="loadEvents">
          <el-option label="信息" value="info" />
          <el-option label="警告" value="warning" />
          <el-option label="错误" value="error" />
          <el-option label="严重" value="critical" />
        </el-select>
        <el-select v-model="kind" size="small" placeholder="类型" clearable style="width: 150px" @change="loadEvents">
          <el-option v-for="k in KINDS" :key="k.value" :label="k.label" :value="k.value" />
        </el-select>
        <el-switch v-model="onlyUnacked" active-text="仅未读" size="small" @change="loadEvents" />
      </div>
      <AppTable :data="events" size="small" max-height="480" :loading="loading" :empty-text="eventsError ? '系统事件读取失败' : '暂无事件'">
        <vxe-column field="ts" title="时间" width="160">
          <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
        </vxe-column>
        <vxe-column title="级别" width="80">
          <template #default="{ row }">
            <el-tag :type="levelType(row.level)" size="small">{{ levelLabel(row.level) }}</el-tag>
          </template>
        </vxe-column>
        <vxe-column field="kind" title="类型" width="120" :formatter="({ cellValue }) => kindLabel(cellValue)" />
        <vxe-column field="key" title="对象" width="140" show-overflow />
        <vxe-column field="title" title="标题" min-width="220" show-overflow />
        <vxe-column title="详情" min-width="220" show-overflow>
          <template #default="{ row }">
            <el-button v-if="row.detail" link type="primary" size="small" @click="openDetail(row)">查看</el-button>
            <span v-else>-</span>
          </template>
        </vxe-column>
        <vxe-column title="通知" width="80">
          <template #default="{ row }">{{ row.notified_at ? "已投递" : "-" }}</template>
        </vxe-column>
        <vxe-column title="状态" width="100">
          <template #default="{ row }">
            <el-tag v-if="row.acked_at" type="info" size="small">已读</el-tag>
            <el-button
              v-else
              link
              type="primary"
              size="small"
              :loading="ackingId === row.id"
              :disabled="ackingId !== null || acking"
              @click="ack(row)"
            >标记已读</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-dialog v-model="detailVisible" title="事件详情" width="min(640px, calc(100vw - 24px))">
      <template v-if="detailEvent">
        <div class="detail-meta">
          <span>{{ formatTimestamp(detailEvent.ts) }}</span>
          <el-tag :type="levelType(detailEvent.level)" size="small">{{ levelLabel(detailEvent.level) }}</el-tag>
          <el-tag size="small">{{ kindLabel(detailEvent.kind) }}</el-tag>
        </div>
        <div class="detail-title">{{ detailEvent.title }}</div>
        <pre v-if="detailPretty(detailEvent)" class="detail-json">{{ detailPretty(detailEvent) }}</pre>
        <div v-else class="muted">无附加详情</div>
      </template>
      <template #footer>
        <el-button @click="detailVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.events { display: flex; flex-direction: column; gap: 12px; }
.panel { border-radius: var(--rp-radius-card); }
.panel-head { display: flex; align-items: center; justify-content: space-between; }
.head-actions { display: flex; align-items: center; gap: 6px; }
.panel-hint { margin-top: 8px; color: var(--app-muted); font-size: 12px; }
.panel-hint code { padding: 1px 4px; color: var(--app-text); background: var(--rp-surface); border-radius: 4px; font-family: var(--app-font-mono, monospace); }
.notify-form { display: flex; align-items: flex-end; gap: 10px 12px; flex-wrap: wrap; }
.notify-field { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.notify-field--switch { min-width: 88px; }
.notify-field--url { flex: 1 1 280px; max-width: 420px; }
.notify-field--secret { flex: 1 1 220px; max-width: 320px; }
.field-label { color: var(--app-text-secondary); font-size: 12px; font-weight: 600; }
.events-picker { display: flex; align-items: center; gap: 10px; margin-top: 10px; flex-wrap: wrap; }
.events-picker .label { color: var(--app-text-secondary); font-size: 12px; }
.group-title { margin: 12px 0 6px; color: var(--app-text-secondary); font-size: 12px; font-weight: 600; }
.filters { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin-bottom: 8px; }
.detail-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; color: var(--app-muted); font-size: 12px; }
.detail-title { margin: 10px 0; color: var(--app-title); font-size: 13px; font-weight: 600; }
.detail-json { margin: 0; padding: 12px; max-height: 55vh; overflow: auto; white-space: pre-wrap; word-break: break-all; border: 1px solid var(--rp-line); border-radius: 6px; background: var(--rp-surface-2, var(--rp-surface)); font-size: 12px; line-height: 1.6; }
</style>
