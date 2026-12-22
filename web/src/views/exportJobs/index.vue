<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import { computed, onMounted, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import DonutCard, { type DonutRow } from "@/components/DonutCard/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import { ElMessage } from "element-plus";
import {
  downloadExportJob,
  getExportJobs,
  type ExportJob
} from "@/api/applog";
import { formatTimestamp } from "@/utils/time";

defineOptions({ name: "ExportJobs" });
const narrow = useMediaQuery("(max-width: 768px)");

const loading = ref(false);
const rows = ref<ExportJob[]>([]);
const downloading = ref<number | null>(null);
const { palette: chartPalette, semantic } = useChartTheme();

function kindLabel(kind: string) {
  const labels: Record<string, string> = {
    top: "Top 排名",
    sessions: "会话",
    dns: "DNS",
    "domain-intel": "域名情报",
    traffic: "策略事件",
    devices: "内网设备"
  };
  return labels[kind] ?? kind;
}

const kindDonut = computed<DonutRow[]>(() => {
  const map: Record<string, string> = {
    top: "Top 排名",
    sessions: "会话",
    dns: "DNS",
    "domain-intel": "域名情报",
    traffic: "策略事件",
    devices: "内网设备"
  };
  const counts = new Map<string, number>();
  rows.value.forEach(row => counts.set(row.kind, (counts.get(row.kind) ?? 0) + 1));
  const total = rows.value.length || 1;
  return [...counts.entries()].map(([kind, value], index) => ({
    name: map[kind] ?? kind,
    value,
    text: `${value}（${((value / total) * 100).toFixed(1)}%）`,
    color: chartPalette.value[index % chartPalette.value.length]
  }));
});

const statusDonut = computed<DonutRow[]>(() => {
  // ECharts canvas 不能解析 CSS 变量，环形与图例必须使用已解析语义色。
  const map: Record<string, { label: string; color: string }> = {
    done: { label: "完成", color: semantic.value.foam },
    running: { label: "生成中", color: semantic.value.gold },
    pending: { label: "排队", color: semantic.value.pine },
    failed: { label: "失败", color: semantic.value.love }
  };
  const counts = new Map<string, number>();
  rows.value.forEach(row => counts.set(row.status, (counts.get(row.status) ?? 0) + 1));
  const total = rows.value.length;
  if (!total) return [];
  return [...counts.entries()].map(([status, value]) => ({
    name: map[status]?.label ?? status,
    value,
    text: `${value}（${((value / total) * 100).toFixed(1)}%）`,
    color: map[status]?.color ?? "var(--rp-hl-med)"
  }));
});

const statusMap: Record<string, { label: string; type: "info" | "warning" | "success" | "danger" }> = {
  pending: { label: "排队", type: "info" },
  running: { label: "生成中", type: "warning" },
  done: { label: "完成", type: "success" },
  failed: { label: "失败", type: "danger" }
};

async function load() {
  loading.value = true;
  try {
    const res = await getExportJobs(100);
    rows.value = res?.rows ?? [];
  } catch {
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

async function download(row: ExportJob) {
  downloading.value = row.id;
  try {
    await downloadExportJob(row);
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "下载失败");
  } finally {
    downloading.value = null;
  }
}

onMounted(load);
</script>

<template>
  <div class="export-page">
    <PageViewHead />
    <div class="filter-bar">
      <span class="hint">后台导出任务保留在服务端，生成完成后可重复下载。</span>
      <el-button type="primary" @click="load">刷新</el-button>
    </div>
    <div class="viz-grid-2">
      <el-card v-if="statusDonut.length" shadow="never" class="status-card">
        <template #header>
          <ChartHead title="任务状态构成" hint="最近 100 条" detail="按最近 100 条导出任务统计状态构成。" :fullscreen="false" />
        </template>
        <DonutCard :rows="statusDonut" :height="200" />
      </el-card>
      <el-card v-if="kindDonut.length" shadow="never" class="status-card">
        <template #header>
          <ChartHead title="任务类型构成" hint="按类型" detail="按最近 100 条导出任务统计类型构成。" :fullscreen="false" />
        </template>
        <DonutCard :rows="kindDonut" :height="200" />
      </el-card>
    </div>
    <el-card shadow="never" class="table-card">
      <AppTable
        :data="rows"
        :loading="loading"
        height="100%"
        size="medium"
        show-overflow
        empty-text="暂无后台导出任务"
      >
        <vxe-column field="id" title="#" width="80" />
        <vxe-column field="kind" title="类型" width="120">
          <template #default="{ row }">
            {{ kindLabel(row.kind) }}
          </template>
        </vxe-column>
        <vxe-column field="status" title="状态" width="110">
          <template #default="{ row }">
            <el-tag :type="statusMap[row.status]?.type ?? 'info'" size="small">
              {{ statusMap[row.status]?.label ?? row.status }}
            </el-tag>
          </template>
        </vxe-column>
        <vxe-column field="created_by" title="创建人" width="130" />
        <vxe-column field="created_at" title="创建时间" width="190">
          <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
        </vxe-column>
        <vxe-column field="filename" title="文件" min-width="220" />
        <vxe-column field="error" title="错误" min-width="200" />
        <vxe-column title="操作" :width="narrow ? 64 : 120" fixed="right" align="center">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="row.status !== 'done'"
              :loading="downloading === row.id"
              @click="download(row)"
            >
              下载
            </el-button>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>
  </div>
</template>

<style scoped>
.export-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  overflow: hidden;
  padding: 16px;
}
.status-card { border-radius: var(--rp-radius-card); }
.status-title { font-size: 13px; font-weight: 600; }
.status-hint { font-size: 11px; color: var(--rp-subtle); }
.status-card :deep(.el-card__header) { display: flex; gap: 10px; align-items: baseline; justify-content: space-between; }
.filter-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  background: var(--rp-surface);
  border-radius: var(--rp-radius-card);
}
.hint {
  color: var(--app-text-secondary);
  font-size: 13px;
}
.table-card {
  flex: 1;
  min-height: 0;
}
</style>
