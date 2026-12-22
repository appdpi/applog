<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";

import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import QueryForm from "@/components/QueryForm/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import {
  getDevices,
  getExperience,
  type DeviceRow,
  type ExperienceResult
} from "@/api/applog";
import {
  formatBytes,
  formatNumber,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useChartTheme } from "@/utils/chartTheme";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab, profileKindOfDim } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "Experience" });

const router = useRouter();
const loading = ref(false);
const devices = ref<DeviceRow[]>([]);
const range = ref(defaultRange());
const data = ref<ExperienceResult | null>(null);
const filters = reactive({ sender: "", dim: "app" as "app" | "peer" | "domain" });

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);
const rows = computed(() => data.value?.rows ?? []);

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function profileKeyOf(row: { key?: string; label?: string }): string {
  const key = String(row.key ?? row.label ?? "");
  return filters.dim === "app" ? key.replace(/^app:/, "") : key;
}

function openExperienceRow(row: { key?: string; label?: string }) {
  const kind = profileKindOfDim(filters.dim);
  if (!kind) return;
  const key = profileKeyOf(row);
  if (key) openProfileTab(router, kind, key, profileQuery());
}

function keyFromChartParams(params: unknown): string {
  const data = (Array.isArray(params) ? params[0] : params) as
    | { name?: string; data?: { key?: string } }
    | undefined;
  if (data?.data?.key) return data.data.key;
  const row = rows.value.find(item => item.label === data?.name);
  return row ? profileKeyOf(row) : "";
}

function onScatterClick(params: unknown) {
  const key = keyFromChartParams(params);
  if (key) openExperienceRow({ key });
}

function onDirectionClick(params: unknown) {
  const key = keyFromChartParams(params);
  if (key) openExperienceRow({ key });
}
const {
  palette: chartPalette,
  semantic: chartSemantic,
  text: chartText,
  splitLine: chartSplit,
  tooltip: chartTooltip
} = useChartTheme();

const scatterOption = computed<EChartsCoreOption>(() => {
  const points = rows.value
    .filter(row => row.rtt_p95_us > 0 && row.flows > 0)
    .map(row => ({
      name: row.label,
      key: profileKeyOf(row),
      value: [row.rtt_p95_us / 1000, row.retrans_rate * 100, row.flows]
    }));
  return {
    animation: false,
    tooltip: {
      ...chartTooltip.value,
      formatter: (p: any) =>
        `${p.marker}${p.name}<br/>RTT p95: ${formatNumber(p.value[0])} ms<br/>重传率: ${p.value[1].toFixed(2)}%<br/>流数: ${formatNumber(p.value[2])}`
    },
    grid: { left: 58, right: 24, top: 28, bottom: 48 },
    xAxis: {
      type: "log",
      min: 1,
      name: "RTT p95 / ms（对数）",
      nameLocation: "middle",
      nameGap: 26,
      nameTextStyle: { color: chartText.value, fontSize: 11 },
      axisLabel: {
        color: chartText.value,
        fontSize: 10,
        formatter: (value: number) => (value >= 1000 ? `${Math.round(value / 1000)}s` : `${value}`)
      },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "value",
      name: "重传率 / %",
      nameTextStyle: { color: chartText.value, fontSize: 11 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    visualMap: {
      show: false,
      dimension: 1,
      pieces: [
        { lt: 0.5, color: chartPalette.value[1] },
        { gte: 0.5, lt: 2, color: chartPalette.value[6] },
        { gte: 2, color: chartPalette.value[3] }
      ]
    },
    series: [
      {
        type: "scatter",
        data: points,
        markLine: {
          silent: true,
          symbol: "none",
          label: { color: chartText.value, fontSize: 10, position: "insideEndTop" },
          lineStyle: { type: "dashed", color: chartSplit.value },
          data: [{ yAxis: 0.5, label: { formatter: "0.5%" } }, { yAxis: 2, label: { formatter: "2%" } }]
        },
        symbolSize: (value: number[]) => Math.max(6, Math.min(20, Math.sqrt(value[2]) * 1.35)),
        itemStyle: {
          opacity: 0.48,
          borderWidth: 0
        },
        emphasis: {
          scale: 1.2,
          itemStyle: { opacity: 0.9 },
          label: { show: true, formatter: "{b}", position: "top", fontSize: 11 }
        },
        label: { show: false }
      }
    ]
  };
});

/** 重传方向构成 Top8：按重传包数排序，堆叠客户端/服务端两个方向。 */
const retransDirTop = computed(() =>
  rows.value
    .filter(row => row.key !== "0" && row.label && row.label !== "0" && row.label !== "未知应用")
    .map(row => {
      const c2s = Number(row.retrans_c2s ?? 0);
      const s2c = Number(row.retrans_s2c ?? 0);
      return {
        key: profileKeyOf(row),
        label: row.label === "0" || !row.label ? "未知应用" : row.label,
        c2s,
        s2c,
        total: c2s + s2c
      };
    })
    .filter(row => row.total > 0)
    .sort((a, b) => b.total - a.total || b.c2s - a.c2s)
    .slice(0, 8)
);

const retransDirOption = computed<EChartsCoreOption>(() => {
  const list = retransDirTop.value;
  const labelColor = chartText.value;
  return {
    animationDuration: 620,
    animationDurationUpdate: 420,
    animationEasing: "cubicOut",
    grid: { top: 28, left: 8, right: 62, bottom: 4, containLabel: true },
    legend: {
      top: 0,
      right: 8,
      icon: "circle",
      itemWidth: 8,
      itemHeight: 8,
      itemGap: 12,
      textStyle: { color: labelColor, fontSize: 10 }
    },
    tooltip: {
      ...chartTooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: unknown) => {
        const item = (Array.isArray(params) ? params[0] : params) as { dataIndex?: number } | undefined;
        const row = list[item?.dataIndex ?? 0];
        if (!row) return "";
        const share = (value: number) => (row.total > 0 ? ((value / row.total) * 100).toFixed(1) : "0.0");
        return `${row.label}<br/>客户端→服务端：${formatNumber(row.c2s)}（${share(row.c2s)}%）<br/>服务端→客户端：${formatNumber(row.s2c)}（${share(row.s2c)}%）<br/>合计：${formatNumber(row.total)}`;
      }
    },
    xAxis: {
      type: "value",
      axisLabel: { color: labelColor, fontSize: 10, formatter: (value: number) => formatNumber(value) },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      inverse: true,
      data: list.map(row => row.label),
      axisLabel: {
        color: labelColor,
        fontSize: 10,
        formatter: (value: string) => (value.length > 24 ? `${value.slice(0, 24)}…` : value)
      },
      axisLine: { show: false },
      axisTick: { show: false }
    },
    series: [
      {
        name: "客户端→服务端",
        type: "bar",
        stack: "dir",
        barMaxWidth: 14,
        itemStyle: { color: chartPalette.value[3], borderRadius: [4, 0, 0, 4] },
        data: list.map(row => ({ value: row.c2s, key: row.key }))
      },
      {
        name: "服务端→客户端",
        type: "bar",
        stack: "dir",
        barMaxWidth: 14,
        itemStyle: { color: chartPalette.value[0], borderRadius: [0, 4, 4, 0] },
        data: list.map(row => ({ value: row.s2c, key: row.key })),
        label: {
          show: true,
          position: "right",
          distance: 6,
          color: labelColor,
          fontSize: 10,
          formatter: (params: { dataIndex?: number }) => formatNumber(list[params.dataIndex ?? 0]?.total ?? 0)
        }
      }
    ]
  };
});

/** 重传率分档配色：<2% 浅金 / 2–5% 黄 / 5–10% 橙 / ≥10% 红。 */
function retransTone(ratePct: number): string {
  if (ratePct >= 10) return "var(--rp-love)";
  if (ratePct >= 5) return "var(--rp-c4)";
  if (ratePct >= 2) return "var(--rp-c7)";
  return "var(--rp-gold-soft)";
}

const retransRank = computed<RankRow[]>(() => {
  const list = rows.value
    .filter(row => row.retrans_rate > 0)
    .sort((a, b) => b.retrans_rate - a.retrans_rate)
    .slice(0, 10);
  const top = Math.max(...list.map(row => row.retrans_rate), 0.0001);
  return list.map((row, idx) => {
    const ratePct = row.retrans_rate * 100;
    return {
      key: profileKeyOf(row) || String(idx),
      label: row.label,
      value: pct(row.retrans_rate),
      pct: (row.retrans_rate / top) * 100,
      share: `${ratePct >= 2 ? "⚠ " : ""}${formatNumber(row.flows)} 流 · p95 ${us(row.rtt_p95_us)}`,
      color: retransTone(ratePct)
    };
  });
});

/** 重传率分布：看整体质量形状，而非再排一次序。 */
const retransDistChart = computed<EChartsCoreOption>(() => {
  const buckets = [
    { label: "<0.2%", test: (r: number) => r < 0.002 },
    { label: "0.2–0.5%", test: (r: number) => r < 0.005 },
    { label: "0.5–1%", test: (r: number) => r < 0.01 },
    { label: "1–2%", test: (r: number) => r < 0.02 },
    { label: "2–5%", test: (r: number) => r < 0.05 },
    { label: "≥5%", test: () => true }
  ];
  const counts = buckets.map(() => 0);
  rows.value.forEach(row => {
    if (!row.flows) return;
    const idx = buckets.findIndex(bucket => bucket.test(Number(row.retrans_rate ?? 0)));
    if (idx >= 0) counts[idx] += 1;
  });
  const toneOf = (idx: number) =>
    idx >= 4 ? chartSemantic.value.love : idx === 3 ? chartSemantic.value.gold : chartPalette.value[1];
  return {
    grid: { top: 28, left: 8, right: 16, bottom: 4, containLabel: true },
    tooltip: { ...chartTooltip.value, trigger: "axis", axisPointer: { type: "shadow" } },
    xAxis: {
      type: "category",
      data: buckets.map(bucket => bucket.label),
      axisLabel: { color: chartText.value, fontSize: 10, interval: 0 },
      axisLine: { lineStyle: { color: chartSplit.value } },
      axisTick: { show: false }
    },
    yAxis: {
      type: "value",
      name: "维度条目数",
      nameTextStyle: { color: chartText.value, fontSize: 10 },
      axisLabel: { color: chartText.value, fontSize: 10 },
      splitLine: { lineStyle: { color: chartSplit.value, type: "dashed" } }
    },
    series: [
      {
        type: "bar",
        barMaxWidth: 34,
        data: counts.map((value, idx) => ({
          value,
          itemStyle: { color: toneOf(idx), borderRadius: [6, 6, 0, 0] }
        }))
      }
    ]
  };
});

const kpiCards = computed(() => [
  { label: "会话数", value: formatNumber(data.value?.flows), hint: "当前维度合计", color: "var(--rp-c1)" },
  { label: "RTT p95", value: us(data.value?.rtt_p95_us), hint: "全维度 p95", color: "var(--rp-c2)" },
  { label: "重传率", value: pct(data.value?.retrans_rate), hint: "≥0.5% 预警", color: (data.value?.retrans_rate ?? 0) >= 0.5 ? "var(--rp-love)" : "var(--rp-foam)" },
  { label: "平均 MSS", value: formatNumber(data.value?.mss_avg), hint: "字节", color: "var(--rp-c3)" },
  { label: "流量", value: formatBytes(data.value?.bytes), hint: "样本估算", color: "var(--rp-gold)" }
]);

async function load() {
  loading.value = true;
  try {
    data.value = await getExperience({
      from: range.value.from,
      to: range.value.to,
      sender: filters.sender,
      dim: filters.dim,
      limit: 200
    });
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  load();
}

function reset(payload: { from: string; to: string }) {
  filters.sender = "";
  filters.dim = "app";
  range.value = { ...payload };
  load();
}

function pctOf(value: number, top: number): number {
  return top > 0 ? (value / top) * 100 : 0;
}

function pct(value?: number): string {
  return `${((value ?? 0) * 100).toFixed(2)}%`;
}

function us(value?: number): string {
  const v = value ?? 0;
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)} s`;
  if (v >= 1000) return `${(v / 1000).toFixed(1)} ms`;
  return `${v} µs`;
}

async function loadDevices() {
  try {
    const res = await getDevices();
    devices.value = res?.rows ?? [];
  } catch {
    devices.value = [];
  }
}

onMounted(async () => {
  await loadDevices();
  await load();
});
</script>

<template>
  <div class="experience-page viz-page">
    <PageViewHead>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="reset">
      <el-form-item label="维度">
        <el-segmented
          v-model="filters.dim"
          :options="[
            { label: '应用', value: 'app' },
            { label: '对端', value: 'peer' },
            { label: '域名', value: 'domain' }
          ]"
          @change="load"
        />
      </el-form-item>
      <el-form-item label="设备">
        <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </QueryForm>

      <div v-loading="loading" class="kpi-grid">
        <KpiCard
          v-for="card in kpiCards"
          :key="card.label"
          :label="card.label"
          :value="card.value"
          :hint="card.hint"
          :color="card.color"
        />
      </div>

      <div class="main-grid">
        <el-card shadow="never" class="panel chart-panel">
          <template #header>
            <ChartHead
              title="体验象限"
              hint="颜色=重传率"
              detail="横轴为 RTT p95（对数），纵轴为重传率；气泡大小代表流数，颜色按重传率分档。只显示 RTT>0 的 TCP 握手样本。"
            />
          </template>
          <ReChart :option="scatterOption" :loading="loading" fill @chart-click="onScatterClick" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              title="重传率 Top"
              hint="阈值见问号"
              detail="按所选维度聚合重传率并取前 10；≥10% 红、5–10% 橙、2–5% 黄、<2% 浅金。悬浮条目时，重传率 ≥2% 会显示警告符号。"
            />
          </template>
          <RankBars :rows="retransRank" :limit="10" @select="row => openExperienceRow({ key: row.key, label: row.label })" />
        </el-card>
      </div>

      <div class="viz-grid-2">
      <el-card shadow="never" class="panel">
        <template #header>
          <ChartHead
            title="重传率分布"
            hint="按条目数"
            detail="统计所选维度的条目在重传率各分档中的数量；分档阈值与体验象限一致。"
          />
        </template>
        <ReChart :option="retransDistChart" :loading="loading" fill />
      </el-card>

      <el-card shadow="never" class="panel">
        <template #header>
        <ChartHead
          title="重传方向构成 Top 8"
          hint="按重传包数"
          detail="按重传包数取前 8，剔除未知应用；堆叠展示客户端→服务端与服务端→客户端两个方向，按所选维度聚合。"
        />
      </template>
        <ReChart v-if="loading || retransDirTop.length" :option="retransDirOption" :loading="loading" fill @chart-click="onDirectionClick" />
        <div v-else class="chart-empty">暂无数据</div>
      </el-card>
      </div>
  </div>
</template>

<style scoped>
.experience-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  /* 卡片最小高度 +50% 后一屏放不下时允许页面滚动，图表仍自适应生长 */
  overflow-y: auto;
  padding: 16px;
}
.kpi-row {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}
.kpi-card {
  border-radius: var(--rp-radius-card);
}
.kpi-label {
  color: var(--app-text-secondary);
  font-size: 12px;
}
.kpi-value {
  margin-top: 6px;
  font-size: 22px;
  font-weight: 600;
}
.main-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
  flex: 1 0 auto;
  min-height: 468px;
}
/* 覆盖全局 .viz-page .el-card:has(canvas) 的 240px 保底，四张图统一提高 50%。 */
.experience-page .panel {
  border-radius: var(--rp-radius-card);
  min-height: 468px;
}
.chart-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 100%;
  min-height: 180px;
  color: var(--app-text-secondary);
  font-size: 12px;
}
.table-panel :deep(.el-card__body) {
  height: 100%;
}
.table-fill {
  height: calc(100% - 0px);
}
.rank-col {
  display: grid;
  grid-template-rows: 1fr 1fr;
  gap: 12px;
  min-height: 0;
}

.rank-col .panel {
  min-height: 0;
  overflow: auto;
}

.table-panel {
  height: 300px;
  flex: none;
}

@media (max-width: 1100px) {
  .kpi-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .main-grid {
    grid-template-columns: 1fr;
  }
}
</style>
