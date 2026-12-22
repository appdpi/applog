<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import { computed, onMounted, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import { useRouter } from "vue-router";
import { ElMessage } from "element-plus";
import { deleteSavedView, getSavedViews, type SavedView } from "@/api/applog";
import { formatNumber, formatTimestamp } from "@/utils/time";

defineOptions({ name: "SavedViews" });
const narrow = useMediaQuery("(max-width: 768px)");

const router = useRouter();
const loading = ref(false);

/** 按天聚合的保存次数，看视图积累节奏。 */
const monthRank = computed<RankRow[]>(() => {
  const counts = new Map<string, number>();
  rows.value.forEach(row => {
    const day = String(row.created_at ?? "").slice(0, 10) || "未知";
    counts.set(day, (counts.get(day) ?? 0) + 1);
  });
  const list = [...counts.entries()].sort((a, b) => (a[0] < b[0] ? 1 : -1)).slice(0, 8);
  const max = Math.max(...list.map(([, value]) => value), 1);
  return list.map(([day, value]) => ({
    key: day,
    label: day,
    value: String(value),
    pct: (value / max) * 100,
    color: "var(--rp-c2)"
  }));
});
const rows = ref<SavedView[]>([]);

/** 视图页面分布排行。 */
const pathRank = computed<RankRow[]>(() => {
  const counts = new Map<string, number>();
  rows.value.forEach(row => counts.set(row.path, (counts.get(row.path) ?? 0) + 1));
  const total = rows.value.length || 1;
  const list = [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 8);
  return list.map(([path, value], idx) => ({
    key: path || String(idx),
    label: path,
    value: formatNumber(value),
    pct: (value / total) * 100,
    share: `${((value / total) * 100).toFixed(0)}%`,
    color: "var(--rp-c3)"
  }));
});

async function load() {
  loading.value = true;
  try {
    const res = await getSavedViews();
    rows.value = res?.rows ?? [];
  } catch {
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

function open(row: SavedView) {
  let query: Record<string, string> = {};
  try {
    const params = JSON.parse(row.params || "{}") as Record<string, unknown>;
    Object.entries(params).forEach(([key, value]) => {
      if (value !== undefined && value !== null && value !== "") query[key] = String(value);
    });
  } catch {
    query = {};
  }
  router.push({ path: row.path, query });
}

async function remove(row: SavedView) {
  try {
    await deleteSavedView(row.id);
    ElMessage.success("已删除");
    load();
  } catch {
    ElMessage.error("删除失败");
  }
}

onMounted(load);
</script>

<template>
  <div class="views-page">
    <PageViewHead />
    <div class="filter-bar">
      <span class="hint">保存的查询视图按当前登录用户隔离。</span>
      <el-button @click="load">刷新</el-button>
    </div>
    <div class="viz-grid-2">
    <el-card v-if="pathRank.length" shadow="never" class="rank-card">
      <template #header>
        <ChartHead title="视图页面分布" hint="按保存条数" detail="按用户保存视图所在页面的条数统计。" :fullscreen="false" />
      </template>
      <RankBars :rows="pathRank" :limit="8" :clickable="false" :columns="2" />
    </el-card>
    <el-card v-if="monthRank.length" shadow="never" class="rank-card">
      <template #header>
        <ChartHead title="保存时间分布" hint="按天" detail="按保存日期统计视图条数。" :fullscreen="false" />
      </template>
      <RankBars :rows="monthRank" :limit="8" :clickable="false" />
    </el-card>
    </div>
    <el-card shadow="never" class="table-card">
      <AppTable :data="rows" :loading="loading" height="100%" size="medium" show-overflow empty-text="暂无保存视图">
        <vxe-column field="name" title="名称" min-width="180" />
        <vxe-column field="path" title="页面" width="160" />
        <vxe-column field="params" title="参数" min-width="300" />
        <vxe-column field="created_at" title="保存时间" width="180">
          <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
        </vxe-column>
        <vxe-column title="操作" :width="narrow ? 88 : 150" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" @click="open(row)">打开</el-button>
            <el-button link type="danger" @click="remove(row)">删除</el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>
  </div>
</template>

<style scoped>
.views-page { display: flex; flex-direction: column; gap: 12px; height: calc(100vh - var(--app-header-height, 52px)); overflow: hidden; padding: 16px; }
.filter-bar { display: flex; justify-content: space-between; align-items: center; padding: 12px 16px; background: var(--rp-surface); border-radius: var(--rp-radius-card); }
.hint { color: var(--app-text-secondary); font-size: 13px; }
.table-card { flex: 1; min-height: 0; }
.rank-card { flex: none; border-radius: var(--rp-radius-card); }
.rank-title { font-size: 13px; font-weight: 600; }
.rank-hint { font-size: 11px; color: var(--rp-subtle); }
.rank-card :deep(.el-card__header) { display: flex; gap: 10px; align-items: baseline; justify-content: space-between; }
.rank-card :deep(.el-card__body) { padding: 12px 16px; }
</style>
