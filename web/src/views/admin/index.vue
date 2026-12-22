<script setup lang="ts">
import PageViewHead from "@/components/PageViewHead/index.vue";
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useUserStoreHook } from "@/store/modules/user";
import AdminOverview from "./components/AdminOverview.vue";
import AdminUsers from "./components/AdminUsers.vue";
import AdminSources from "./components/AdminSources.vue";
import AdminJobs from "./components/AdminJobs.vue";
import AdminQuery from "./components/AdminQuery.vue";
import AdminStorage from "./components/AdminStorage.vue";
import AdminAudit from "./components/AdminAudit.vue";
import AdminEvents from "./components/AdminEvents.vue";
import AdminMCP from "./components/AdminMCP.vue";

defineOptions({ name: "Admin" });

const route = useRoute();
const router = useRouter();
const userStore = useUserStoreHook();

const allTabs = [
  { name: "overview", label: "概览", component: AdminOverview },
  { name: "users", label: "用户与权限", component: AdminUsers },
  { name: "sources", label: "接入与数据源", component: AdminSources },
  { name: "mcp", label: "MCP 服务", component: AdminMCP },
  { name: "query", label: "查询与异常", component: AdminQuery },
  { name: "jobs", label: "报表与导出", component: AdminJobs },
  { name: "storage", label: "存储与保留", component: AdminStorage },
  { name: "events", label: "事件与通知", component: AdminEvents },
  { name: "audit", label: "审计日志", component: AdminAudit }
] as const;

const isAdmin = computed(() => userStore.roles.includes("admin"));
const allowedTabs = computed(() =>
  isAdmin.value ? allTabs : allTabs.filter(tab => tab.name === "storage")
);

function queryTab(): string {
  const value = route.query.tab;
  return Array.isArray(value) ? String(value[0] ?? "") : String(value ?? "");
}

function resolveTab(name: string): string {
  return allowedTabs.value.some(tab => tab.name === name)
    ? name
    : (allowedTabs.value[0]?.name ?? "storage");
}

const tab = ref(resolveTab(queryTab()));

watch(
  () => route.query.tab,
  value => {
    const next = resolveTab(Array.isArray(value) ? String(value[0] ?? "") : String(value ?? ""));
    if (next !== tab.value) tab.value = next;
  }
);

watch(tab, name => {
  if (queryTab() === name) return;
  router.replace({ query: { ...route.query, tab: name } });
});

if (queryTab() !== tab.value) {
  router.replace({ query: { ...route.query, tab: tab.value } });
}
</script>

<template>
  <div class="admin-page">
    <PageViewHead>
      <span v-if="!isAdmin">数据管理员 · 可访问存储与保留</span>
      <span v-else>用户、数据与运行配置</span>
    </PageViewHead>

    <el-tabs v-model="tab" class="admin-tabs">
      <el-tab-pane
        v-for="item in allowedTabs"
        :key="item.name"
        lazy
        :label="item.label"
        :name="item.name"
      >
        <component :is="item.component" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.admin-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - 56px);
  padding: 16px 16px 32px;
  overflow: auto;
}

.admin-tabs {
  /* 内容超出可视高度时允许页面滚动，避免内容盖住页面底部留白。 */
  flex: 1 0 auto;
  min-height: 0;
}

.admin-tabs :deep(.el-tabs__header) {
  margin-bottom: 12px;
}

.admin-tabs :deep(.el-tabs__content) {
  overflow: visible;
}
</style>
