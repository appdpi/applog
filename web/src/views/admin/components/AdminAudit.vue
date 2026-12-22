<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { onMounted, reactive, ref } from "vue";
import { getAdminAudit, type AdminAudit } from "@/api/admin";
import { formatNumber, formatTimestamp } from "@/utils/time";

const PAGE_SIZE = 50;

const loading = ref(false);
const error = ref("");
const rows = ref<AdminAudit[]>([]);
const total = ref(0);
const page = ref(1);

const form = reactive({
  user: "",
  action: "",
  dateRange: null as [string, string] | null
});
const applied = reactive({
  user: "",
  action: "",
  from: "",
  to: ""
});

const actions = [
  { label: "全部", value: "" },
  { label: "登录", value: "login" },
  { label: "创建用户", value: "user_create" },
  { label: "更新用户", value: "user_update" },
  { label: "删除用户", value: "user_delete" },
  { label: "更新发送端", value: "sender_update" },
  { label: "删除发送端", value: "sender_delete" },
  { label: "签发令牌", value: "token_issue" },
  { label: "吊销令牌", value: "token_revoke" },
  { label: "创建 MCP Token", value: "mcp_token_create" },
  { label: "更新 MCP Token", value: "mcp_token_update" },
  { label: "撤销 MCP Token", value: "mcp_token_revoke" },
  { label: "修改设置", value: "settings_update" },
  { label: "修改查询配置", value: "update" },
  { label: "创建报表", value: "report_create" },
  { label: "删除报表", value: "report_delete" },
  { label: "维护", value: "maintenance" },
  { label: "压缩分块", value: "columnstore_compress" },
  { label: "范围删除", value: "purge" },
  { label: "标记事件", value: "event_ack" },
  { label: "测试通知", value: "notify_test" }
];

function actionLabel(value: string) {
  return actions.find(item => item.value === value)?.label ?? value;
}

function resultLabel(value: string) {
  return ({ ok: "成功", deny: "拒绝", error: "失败" } as Record<string, string>)[value] ?? value;
}

function localDayStart(value: string): Date {
  const [year, month, day] = value.split("-").map(Number);
  return new Date(year, (month || 1) - 1, day || 1, 0, 0, 0, 0);
}

function dateParams(range: [string, string] | null) {
  if (!range || range.length !== 2 || !range[0] || !range[1]) return { from: "", to: "" };
  const from = localDayStart(range[0]);
  const end = localDayStart(range[1]);
  end.setDate(end.getDate() + 1);
  return { from: from.toISOString(), to: end.toISOString() };
}

function requestParams() {
  return {
    action: applied.action || undefined,
    user: applied.user || undefined,
    from: applied.from || undefined,
    to: applied.to || undefined,
    page: page.value,
    page_size: PAGE_SIZE
  };
}

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const res = await getAdminAudit(requestParams());
    rows.value = res?.rows ?? [];
    total.value = res?.total ?? rows.value.length;
    if (res?.page && res.page > 0) page.value = res.page;
  } catch (err) {
    error.value = err instanceof Error ? err.message : "加载审计日志失败";
    rows.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

function applyFilters() {
  applied.user = form.user.trim();
  applied.action = form.action;
  const range = dateParams(form.dateRange);
  applied.from = range.from;
  applied.to = range.to;
  page.value = 1;
  load();
}

function resetFilters() {
  form.user = "";
  form.action = "";
  form.dateRange = null;
  applied.user = "";
  applied.action = "";
  applied.from = "";
  applied.to = "";
  page.value = 1;
  load();
}

function changePage(next: number) {
  if (next === page.value) return;
  page.value = next;
  load();
}

onMounted(load);
</script>

<template>
  <div class="audit">
    <div class="hint">记录登录及用户、令牌、发送端、报表、设置、查询、维护、删除、事件操作；不记录密码与完整 Token。</div>
    <div class="filters">
      <div class="filter-control">
        <span class="filter-label">用户</span>
        <el-input
          v-model="form.user"
          size="small"
          clearable
          placeholder="用户名（包含）"
          style="width: 160px"
          @keyup.enter="applyFilters"
        />
      </div>
      <div class="filter-control">
        <span class="filter-label">动作</span>
        <el-select v-model="form.action" size="small" placeholder="全部动作" style="width: 160px">
          <el-option v-for="item in actions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </div>
      <div class="filter-control">
        <span class="filter-label">日期</span>
        <el-date-picker
          v-model="form.dateRange"
          type="daterange"
          value-format="YYYY-MM-DD"
          size="small"
          start-placeholder="开始日期"
          end-placeholder="结束日期"
          title="结束日期包含当天"
          unlink-panels
          style="width: 260px"
        />
      </div>
      <div class="filter-actions">
        <el-button type="primary" :loading="loading" @click="applyFilters">查询</el-button>
        <el-button :disabled="loading" @click="resetFilters">重置</el-button>
      </div>
    </div>

    <el-card shadow="never" class="table-card admin-audit-table">
      <div class="table-fill">
        <el-alert v-if="error" type="error" :title="error" :closable="false" show-icon>
          <template #default>
            <el-button link type="primary" @click="load">重试</el-button>
          </template>
        </el-alert>
        <AppTable
          :data="rows"
          :loading="loading"
          height="100%"
          size="small"
          show-overflow
          :empty-text="error ? '审计日志读取失败' : '暂无审计记录'"
        >
          <vxe-column field="ts" title="时间" width="180">
            <template #default="{ row }">{{ formatTimestamp(row.ts) }}</template>
          </vxe-column>
          <vxe-column field="username" title="用户" width="120" />
          <vxe-column field="action" title="动作" width="140" :formatter="({ cellValue }) => actionLabel(cellValue)" />
          <vxe-column field="target" title="对象" min-width="150" />
          <vxe-column field="ip" title="IP" width="140" />
          <vxe-column field="result" title="结果" width="90">
            <template #default="{ row }">
              <el-tag :type="row.result === 'ok' ? 'success' : 'danger'" size="small">{{ resultLabel(row.result) }}</el-tag>
            </template>
          </vxe-column>
          <vxe-column field="detail" title="详情" min-width="220" />
        </AppTable>
      </div>
    </el-card>

    <div class="pager-bar">
      <span class="muted">共 {{ formatNumber(total) }} 条 · 每页 {{ PAGE_SIZE }} 条</span>
      <el-pagination
        :current-page="page"
        :page-size="PAGE_SIZE"
        :total="total"
        :pager-count="5"
        layout="prev, pager, next"
        size="small"
        :disabled="loading"
        @current-change="changePage"
      />
    </div>
  </div>
</template>

<style scoped>
.audit { display: flex; flex-direction: column; gap: 10px; height: calc(100vh - 230px); min-height: 360px; }
.hint { flex: 0 0 auto; color: var(--app-muted); font-size: 12px; line-height: 1.5; }
.filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.filter-control { display: flex; align-items: center; gap: 6px; min-width: 0; }
.filter-label { color: var(--app-text-secondary); font-size: 12px; white-space: nowrap; }
.filter-actions { display: flex; align-items: center; gap: 8px; }
.pager-bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px; flex: 0 0 auto; }
.muted { color: var(--app-muted); font-size: 12px; }
</style>
