<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import QueryForm from "@/components/QueryForm/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import AppTable from "@/components/AppTable/index.vue";
import AppPager from "@/components/AppPager/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import ProfileTrendPanel from "./components/ProfileTrendPanel.vue";
import ProfileDonutPanel from "./components/ProfileDonutPanel.vue";
import ProfileTopPanel from "./components/ProfileTopPanel.vue";
import ProfileGeoPanel from "./components/ProfileGeoPanel.vue";
import ProfileScatterPanel from "./components/ProfileScatterPanel.vue";
import {
  getDevices,
  getDNS,
  getProfile,
  getSessions,
  type DeviceRow,
  type DnsRow,
  type ProfileKind,
  type ProfileResponse,
  type SessionRow,
  type SessionsParams
} from "@/api/applog";
import { useSenderNames } from "@/composables/useSenderNames";
import {
  defaultRange,
  formatBytes,
  formatDuration,
  formatTimestamp
} from "@/utils/time";
import { formatMetric } from "./format";

defineOptions({ name: "ProfilePage" });

const route = useRoute();
const router = useRouter();
const { senderLabel } = useSenderNames();

const kind = computed<ProfileKind>(() => (route.meta.profileKind as ProfileKind) || "device");
const key = computed(() => {
  switch (kind.value) {
    case "device":
      return String(route.params.dev ?? "");
    case "app":
      return String(route.params.id ?? "");
    case "domain":
      return String(route.params.qname ?? "");
    case "peer":
      return String(route.params.ip ?? "");
    default:
      return "";
  }
});
const profile = ref<ProfileResponse | null>(null);
/** 后端规范化后的对象标识（域名大小写/尾点由后端统一），明细和跳转都用它。 */
const dataKey = computed(() => profile.value?.key || key.value);
const devices = ref<DeviceRow[]>([]);
const loading = ref(false);
const loadError = ref("");
const sender = ref(String(route.query.sender ?? ""));
const mode = useViewMode(`profile-${kind.value}`, "chart");

const queryFrom = () => String(route.query.from ?? "");
const queryTo = () => String(route.query.to ?? "");
const hasQueryRange = () => Boolean(queryFrom() && queryTo());
const range = ref(hasQueryRange() ? { from: queryFrom(), to: queryTo() } : defaultRange());
const initialRange = computed(() => (hasQueryRange() ? range.value : undefined));

const sessions = ref<SessionRow[]>([]);
const dnsRows = ref<DnsRow[]>([]);
const recordsLoading = ref(false);
const recordsError = ref("");
const recordsPage = ref(1);
const recordsPageSize = ref(50);
const recordsCursor = ref("");
const recordsCursorStack = ref<string[]>([""]);
const nextCursor = ref("");
const hasMore = ref(false);

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);
const trendSections = computed(
  () => (profile.value?.sections ?? []).filter(section => section.type === "trend")
);
const APP_TREND_KEYS = new Set(["device-app-trend", "device-category-trend"]);
const flowTrendSections = computed(() =>
  trendSections.value.filter(section => !APP_TREND_KEYS.has(section.key))
);
const appTrendSections = computed(() =>
  trendSections.value.filter(section => APP_TREND_KEYS.has(section.key))
);
const dimensionSections = computed(() =>
  (profile.value?.sections ?? []).filter(
    section => section.type === "composition" || section.type === "rank"
  )
);
const mapSection = computed(
  () => (profile.value?.sections ?? []).find(section => section.type === "map") ?? undefined
);
const scatterSection = computed(
  () => (profile.value?.sections ?? []).find(section => section.type === "scatter") ?? undefined
);
const trendTitle = computed(() => (kind.value === "domain" ? "DNS 趋势" : "流量趋势"));
const trendHint = computed(() => {
  if (kind.value === "domain") return "DNS 日志";
  if (kind.value === "device" || kind.value === "peer") return "快照";
  return "flow 样本";
});

const backTarget = computed(() => {
  switch (kind.value) {
    case "app":
      return { path: "/top", query: { dim: "app" } };
    case "peer":
      return { path: "/top", query: { dim: "peer" } };
    case "domain":
      return { path: "/top", query: { dim: "domain" } };
    default:
      return { path: "/devices" };
  }
});
const backLabel = computed(() => {
  switch (kind.value) {
    case "app":
      return "流量排行";
    case "peer":
      return "流量排行";
    case "domain":
      return "流量排行";
    default:
      return "内网设备";
  }
});
const recordsTitle = computed(() => (kind.value === "domain" ? "DNS 记录明细" : "会话明细"));
const recordsBtnLabel = computed(() => (kind.value === "domain" ? "全部 DNS 查询" : "查看全部会话"));
const recordsLoadedText = computed(
  () => `第 ${recordsPage.value} 页 · ${kind.value === "domain" ? dnsRows.value.length : sessions.value.length} 条`
);
const recordsEmpty = computed(() =>
  kind.value === "domain"
    ? recordsError.value || "当前窗口没有该域名的 DNS 记录（DNS 日志可能未开启）"
    : recordsError.value || "当前窗口没有相关会话（flow 日志可能未开启）"
);


function kpiValue(kpi: ProfileResponse["kpi"][number]): string {
  if (kpi.missing) return kpi.unit === "text" ? kpi.text || "—" : "不可用";
  if (kpi.text) return kpi.text;
  return formatMetric(kpi.value, kpi.unit);
}

function kpiHint(kpi: ProfileResponse["kpi"][number]): string {
  return kpi.hint || kpi.source || "";
}

async function loadDevices() {
  try {
    devices.value = (await getDevices())?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

async function loadRecords(reset: boolean) {
  if (!key.value) return;
  if (reset) {
    sessions.value = [];
    dnsRows.value = [];
    recordsPage.value = 1;
    recordsCursor.value = "";
    recordsCursorStack.value = [""];
    nextCursor.value = "";
    hasMore.value = false;
  }
  recordsLoading.value = true;
  recordsError.value = "";
  try {
    if (kind.value === "domain") {
      const base = {
        from: range.value.from,
        to: range.value.to,
        sender: sender.value || undefined,
        qname: dataKey.value,
        qname_exact: 1,
        limit: recordsPageSize.value,
        cursor: recordsCursor.value || undefined
      };
      const res = await getDNS(base);
      dnsRows.value = res.rows ?? [];
      nextCursor.value = res.next_cursor ?? "";
      hasMore.value = Boolean(res.has_more);
    } else {
      const base: SessionsParams = {
        from: range.value.from,
        to: range.value.to,
        sender: sender.value || undefined,
        limit: recordsPageSize.value,
        cursor: recordsCursor.value || undefined
      };
      if (kind.value === "device") base.dev = dataKey.value;
      if (kind.value === "app") base.app_id = dataKey.value;
      if (kind.value === "peer") base.peer = dataKey.value;
      const res = await getSessions(base);
      sessions.value = res.rows ?? [];
      nextCursor.value = res.next_cursor ?? "";
      hasMore.value = Boolean(res.has_more);
    }
  } catch {
    recordsError.value = "加载明细失败，请稍后重试";
  } finally {
    recordsLoading.value = false;
  }
}

function recordsNext() {
  if (!hasMore.value || !nextCursor.value || recordsLoading.value) return;
  recordsCursorStack.value.push(nextCursor.value);
  recordsCursor.value = nextCursor.value;
  recordsPage.value += 1;
  void loadRecords(false);
}

function recordsPrev() {
  if (recordsPage.value <= 1 || recordsLoading.value) return;
  recordsPage.value -= 1;
  recordsCursor.value = recordsCursorStack.value[recordsPage.value - 1] ?? "";
  void loadRecords(false);
}

function recordsSizeChange(size: number) {
  recordsPageSize.value = size;
  void loadRecords(true);
}

async function load() {
  if (!key.value) return;
  loading.value = true;
  loadError.value = "";
  try {
    profile.value = await getProfile({
      kind: kind.value,
      key: key.value,
      from: range.value.from,
      to: range.value.to,
      sender: sender.value || undefined
    });
    if (mode.value === "table") await loadRecords(true);
  } catch {
    profile.value = null;
    loadError.value = "画像加载失败，请确认登录状态和查询范围后重试";
  } finally {
    loading.value = false;
  }
}

function applyRouteQuery() {
  sender.value = String(route.query.sender ?? "");
  if (hasQueryRange()) {
    range.value = { from: queryFrom(), to: queryTo() };
  } else {
    range.value = defaultRange();
  }
}

function handleQuerySearch(payload: { from: string; to: string }) {
  range.value = { from: payload.from, to: payload.to };
  void load();
}

function handleQueryReset(payload: { from: string; to: string }) {
  range.value = { from: payload.from, to: payload.to };
  void load();
}

function handleSenderChange() {
  void load();
}

function goBack() {
  router.push(backTarget.value);
}


function toRecordsPage() {
  const query: Record<string, string> = {
    from: range.value.from,
    to: range.value.to
  };
  if (sender.value) query.sender = sender.value;
  if (kind.value === "domain") {
    query.qname = dataKey.value;
    query.qname_exact = "1";
    router.push({ path: "/dns", query });
    return;
  }
  if (kind.value === "device") query.dev = dataKey.value;
  if (kind.value === "app") query.app_id = dataKey.value;
  if (kind.value === "peer") query.peer = dataKey.value;
  router.push({ path: "/sessions", query });
}

function sessionApp(row: SessionRow): string {
  return row.app_name_zh || row.app_name || (row.app_id ? `应用 #${row.app_id}` : "-");
}

function bytesOf(row: SessionRow): string {
  const bytes = Number(row.bytes_total ?? (Number(row.bytes_c2s ?? 0) + Number(row.bytes_s2c ?? 0)));
  return formatBytes(bytes);
}

function protoLabel(proto?: number): string {
  if (proto === 6) return "TCP";
  if (proto === 17) return "UDP";
  if (proto === 1) return "ICMP";
  if (proto === 58) return "ICMPv6";
  return proto == null ? "-" : String(proto);
}

function qtypeLabel(value?: number): string {
  const map: Record<number, string> = {
    1: "A",
    2: "NS",
    5: "CNAME",
    12: "PTR",
    15: "MX",
    16: "TXT",
    28: "AAAA",
    65: "HTTPS"
  };
  return value == null ? "-" : map[value] ?? String(value);
}

function dnsStatus(row: DnsRow): string {
  if (row.direction === "query") return "—";
  if (row.status) {
    return (
      {
        ok: "成功",
        nxdomain: "NXDOMAIN",
        timeout: "超时",
        servfail: "SERVFAIL",
        refused: "REFUSED"
      }[row.status] ?? row.status
    );
  }
  if (row.rcode != null) {
    return row.rcode === 0 ? "NOERROR" : `RCODE ${row.rcode}`;
  }
  return row.direction === "query" ? "查询" : row.direction === "response" ? "应答" : "-";
}

function dnsDirection(row: DnsRow): string {
  if (row.direction === "query") return "查询";
  if (row.direction === "response") return "应答";
  return row.direction || "legacy";
}

onMounted(async () => {
  await loadDevices();
  await load();
});

watch(mode, value => {
  if (value === "table" && profile.value) void loadRecords(true);
});

watch([kind, key], () => {
  applyRouteQuery();
  profile.value = null;
  sessions.value = [];
  dnsRows.value = [];
  recordsPage.value = 1;
  recordsCursor.value = "";
  recordsCursorStack.value = [""];
  nextCursor.value = "";
  hasMore.value = false;
  void load();
});
</script>

<template>
  <div class="profile-page single-table-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead :title="profile?.title || key">
      <template #default>
        <span v-if="profile?.subtitle" class="profile-subtitle">{{ profile.subtitle }}</span>
      </template>
      <template #actions>
        <el-button link @click="goBack">← {{ backLabel }}</el-button>
      </template>
      <template #toggle>
        <ViewToggle v-model="mode" />
      </template>
    </PageViewHead>

    <QueryForm
      :key="`${kind}:${key}:${route.fullPath}`"
      :loading="loading"
      :initial-range="initialRange"
      @search="handleQuerySearch"
      @reset="handleQueryReset"
    >
      <el-form-item label="采集端">
        <el-select
          v-model="sender"
          clearable
          filterable
          placeholder="全部采集端"
          style="width: 190px"
          @change="handleSenderChange"
        >
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
      <el-form-item>
        <el-button @click="toRecordsPage">{{ recordsBtnLabel }}</el-button>
      </el-form-item>
    </QueryForm>

    <el-alert
      v-if="loadError"
      class="profile-alert"
      type="error"
      show-icon
      :closable="false"
      :title="loadError"
    />
    <el-alert
      v-else-if="profile?.sampled"
      class="profile-alert"
      type="warning"
      show-icon
      :closable="false"
      title="当前展示为采样数据，非全量；计数按样本口径展示"
    />
    <el-alert
      v-for="(warning, index) in profile?.warnings ?? []"
      :key="`warning-${index}`"
      class="profile-alert"
      type="warning"
      show-icon
      :closable="false"
      :title="warning"
    />

    <div v-if="profile?.kpi?.length" class="kpi-grid">
      <KpiCard
        v-for="(kpi, index) in profile.kpi"
        :key="kpi.key"
        :label="kpi.label"
        :value="kpiValue(kpi)"
        :hint="kpiHint(kpi)"
        :color="`var(--rp-c${(index % 8) + 1})`"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="chart-grid">
        <ProfileTrendPanel :sections="flowTrendSections" :title="trendTitle" :hint="trendHint" />
        <ProfileTrendPanel
          v-if="appTrendSections.length"
          :sections="appTrendSections"
          title="应用趋势"
          hint="flow 样本"
        />
        <ProfileDonutPanel :sections="dimensionSections" title="构成比例" hint="对象合计" />
        <ProfileTopPanel
          v-if="kind !== 'peer'"
          :sections="dimensionSections"
          title="Top 10"
          hint="横向条形"
        />
        <ProfileScatterPanel
          v-if="kind === 'device'"
          :section="scatterSection"
          title="应用散点"
          hint="流量×时长"
        />
        <ProfileGeoPanel
          v-if="kind !== 'peer'"
          :section="mapSection"
          title="地理分布"
          hint="公网 IP"
        />
      </div>
    </template>

    <template v-else>
      <el-card shadow="never" class="table-card records-card">
        <template #header>
          <ChartHead
            :title="recordsTitle"
            :hint="recordsLoadedText"
            :detail="
              kind === 'domain'
                ? '按 qname 精确过滤；query/response 分开展示，DNS 日志关闭或超采样时按日志实际口径。'
                : '按对象过滤的 flow 明细，时间倒序；使用 keyset 游标分页。'
            "
          >
            <el-button link type="primary" @click="toRecordsPage">{{ recordsBtnLabel }}</el-button>
          </ChartHead>
        </template>

        <el-alert
          v-if="recordsError"
          class="profile-alert"
          type="error"
          show-icon
          :closable="false"
          :title="recordsError"
        />
        <div v-else-if="!recordsLoading && !(kind === 'domain' ? dnsRows.length : sessions.length)" class="records-empty">
          {{ recordsEmpty }}
        </div>

        <div class="table-fill">
        <template v-if="kind === 'domain'">
          <AppTable
            v-if="dnsRows.length"
            :data="dnsRows"
            border
            show-overflow
            size="small"
            height="100%"
            :sort-config="{ trigger: 'cell' }"
            empty-text="暂无 DNS 记录"
          >
            <vxe-column field="ts" title="时间" width="170" sortable>
              <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
            </vxe-column>
            <vxe-column field="dev" title="客户端" min-width="130" sortable />
            <vxe-column field="hostname" title="主机名" min-width="150" sortable />
            <vxe-column title="方向" width="80">
              <template #default="{ row }">{{ dnsDirection(row) }}</template>
            </vxe-column>
            <vxe-column title="类型" width="80">
              <template #default="{ row }">{{ qtypeLabel(row.qtype) }}</template>
            </vxe-column>
            <vxe-column title="状态" width="120">
              <template #default="{ row }">{{ dnsStatus(row) }}</template>
            </vxe-column>
            <vxe-column field="a" title="应答 IP" min-width="150" sortable />
            <vxe-column field="peer" title="解析器 peer" min-width="140" sortable />
            <vxe-column field="elapsed_ms" title="耗时" width="100" align="right" sortable>
              <template #default="{ row }">{{ formatDuration(row.elapsed_ms) }}</template>
            </vxe-column>
            <vxe-column title="应用" min-width="130" sortable>
              <template #default="{ row }">{{ row.app_name_zh || row.app_name || (row.app_id ? `应用 #${row.app_id}` : "-") }}</template>
            </vxe-column>
            <template #dock>
              <AppPager
                mode="cursor"
                :page="recordsPage"
                :page-size="recordsPageSize"
                :page-sizes="[50, 100, 200]"
                :count="dnsRows.length"
                :has-more="hasMore"
                @prev="recordsPrev"
                @next="recordsNext"
                @size-change="recordsSizeChange"
              />
            </template>
          </AppTable>
        </template>
        <template v-else>
          <AppTable
            v-if="sessions.length"
            :data="sessions"
            border
            show-overflow
            size="small"
            height="100%"
            :sort-config="{ trigger: 'cell' }"
            empty-text="暂无会话"
          >
            <vxe-column field="ts" title="时间" width="170" sortable>
              <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
            </vxe-column>
            <vxe-column v-if="kind !== 'device'" field="dev" title="设备" min-width="130" sortable />
            <vxe-column field="hostname" title="主机名" min-width="150" sortable />
            <vxe-column v-if="kind !== 'peer'" field="peer" title="对端" min-width="140" sortable />
            <vxe-column v-if="kind !== 'app'" title="应用" min-width="140" sortable>
              <template #default="{ row }">{{ sessionApp(row) }}</template>
            </vxe-column>
            <vxe-column field="domain" title="域名" min-width="180" sortable />
            <vxe-column title="协议/端口" width="140">
              <template #default="{ row }">
                {{ protoLabel(row.proto) }} · {{ row.sport ?? "-" }}→{{ row.dport ?? "-" }}
              </template>
            </vxe-column>
            <vxe-column field="bytes_total" title="字节" width="110" align="right" sortable>
              <template #default="{ row }">{{ bytesOf(row) }}</template>
            </vxe-column>
            <vxe-column field="dur_ms" title="用时" width="100" align="right" sortable>
              <template #default="{ row }">{{ formatDuration(row.dur_ms) }}</template>
            </vxe-column>
            <template #dock>
              <AppPager
                mode="cursor"
                :page="recordsPage"
                :page-size="recordsPageSize"
                :page-sizes="[50, 100, 200]"
                :count="sessions.length"
                :has-more="hasMore"
                @prev="recordsPrev"
                @next="recordsNext"
                @size-change="recordsSizeChange"
              />
            </template>
          </AppTable>
        </template>
        </div>

      </el-card>
    </template>
  </div>
</template>

<style scoped>
.profile-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  overflow: hidden;
  padding: 16px;
  box-sizing: border-box;
}

.profile-subtitle {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.profile-alert {
  margin-bottom: 10px;
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 16px;
}

.chart-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.chart-grid > * {
  min-width: 0;
}

.records-empty {
  padding: 36px 12px;
  font-size: 13px;
  color: var(--rp-subtle);
  text-align: center;
}

@media (max-width: 1100px) {
  .chart-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 1280px) {
  .kpi-grid {
    gap: 12px;
  }
}

@media (max-width: 820px) {
  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }
}
</style>
