<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { computed, onMounted, ref } from "vue";
import QueryForm from "@/components/QueryForm/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import TimeHeat, { type HeatCell } from "@/components/TimeHeat/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import { getQuality, type QualityResult } from "@/api/applog";
import { useSenderNames } from "@/composables/useSenderNames";
import {
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";

defineOptions({ name: "Quality" });

const { senderLabel } = useSenderNames();

const loading = ref(false);
const data = ref<QualityResult | null>(null);
const range = ref(defaultRange());
const mode = useViewMode("quality");

/** 字段覆盖热力：Sender×字段 填充率。 */
const heatCells = computed<HeatCell[]>(() =>
  (data.value?.field_coverage ?? []).map(row => ({
    x: row.field,
    y: row.sender,
    value: Math.round((row.fill_rate ?? 0) * 1000) / 10
  }))
);

const heatFmt = (value: number): string => `${value}%`;

/** 只有一个采集端时，矩阵退化成一条色带，改用字段排行更可读。 */
const singleSender = computed(() => {
  const senders = new Set((data.value?.field_coverage ?? []).map(row => row.sender));
  return senders.size <= 1;
});

const fieldRank = computed<RankRow[]>(() => {
  const rowsF = (data.value?.field_coverage ?? []).slice().sort((a, b) => Number(b.fill_rate ?? 0) - Number(a.fill_rate ?? 0)).slice(0, 10);
  return rowsF.map((row, index) => {
    const rate = Number(row.fill_rate ?? 0);
    return {
      key: `${row.field}-${index}`,
      label: `${row.type}.${row.field}`,
      value: `${(rate * 100).toFixed(1)}%`,
      pct: rate * 100,
      share: row.declared ? "已声明" : "未声明",
      color: rate < 0.2 ? "var(--rp-love)" : rate < 0.5 ? "var(--rp-gold)" : "var(--rp-foam)"
    };
  });
});

const errorRank = computed<RankRow[]>(() => {
  const counts = new Map<string, number>();
  (data.value?.recent_errors ?? []).forEach(item => {
    const key = String(item.reason || "未知原因").slice(0, 48);
    counts.set(key, (counts.get(key) ?? 0) + 1);
  });
  const list = [...counts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 10);
  const max = Math.max(...list.map(([, value]) => value), 1);
  return list.map(([key, value]) => ({ key, label: key, value: String(value), pct: (value / max) * 100, color: "var(--rp-c3)" }));
});

/** 接入滞后排行（越短越好，>300s 红）。 */
const lagRank = computed<RankRow[]>(() => {
  const list = (data.value?.devices ?? []).slice(0, 10);
  const max = Math.max(...list.map(row => Number(row.lag_seconds ?? 0)), 1);
  return list.map((row, idx) => ({
    key: row.sender || String(idx),
    label: row.sender,
    value: `${row.lag_seconds} s`,
    pct: 100 - (Number(row.lag_seconds ?? 0) / max) * 100,
    share: row.rulepack || "-",
    color: Number(row.lag_seconds ?? 0) > 300 ? "var(--rp-love)" : Number(row.lag_seconds ?? 0) > 60 ? "var(--rp-gold)" : "var(--rp-foam)"
  }));
});

function samplingText(sampling?: Record<string, number>): string {
  if (!sampling) return "-";
  const flow = sampling.flow ?? 1;
  const dns = sampling.dns ?? 1;
  return `flow 1/${flow} · dns 1/${dns}`;
}

function lagType(seconds?: number): "danger" | "warning" | "success" {
  if ((seconds ?? 0) > 300) return "danger";
  if ((seconds ?? 0) > 60) return "warning";
  return "success";
}

async function load() {
  loading.value = true;
  try {
    data.value = await getQuality({ from: range.value.from, to: range.value.to });
  } catch {
    data.value = null;
  } finally {
    loading.value = false;
  }
}

function handleSearch(payload: { from: string; to: string }) {
  range.value = { ...payload };
  void load();
}

onMounted(load);
</script>

<template>
  <div class="quality-page"  :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="handleSearch" />

    <div class="kpi-grid">
      <KpiCard label="Batch 数" :value="formatNumber(data?.batches)" hint="区间内 ingest 请求" color="var(--rp-c1)" />
      <KpiCard label="记录数" :value="formatNumber(data?.records)" :hint="`接收 ${formatNumber(data?.accepted)} 条`" color="var(--rp-c2)" />
      <KpiCard label="重复" :value="formatNumber(data?.duplicates)" hint="幂等键去重" color="var(--rp-c3)" />
      <KpiCard label="死信 / 过期" :value="`${formatNumber(data?.rejected)} / ${formatNumber(data?.expired)}`" hint="见最近死信" :color="(data?.rejected ?? 0) > 0 ? 'var(--rp-love)' : 'var(--rp-foam)'" />
      <KpiCard label="最后批次" :value="formatTimestamp(data?.last_batch_at)" hint="UTC 接收时间" color="var(--rp-gold)" />
    </div>

    <template v-if="mode === 'chart'">
      <div class="q-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead
              :title="singleSender ? '字段填充率' : '字段覆盖热力'"
              :hint="singleSender ? '单端填充率' : '多端热力'"
              detail="按发送端与字段统计已接收记录中的填充率；只看当前时间窗口。"
            />
          </template>
          <RankBars v-if="singleSender" :rows="fieldRank" :limit="10" :clickable="false" />
          <TimeHeat v-else :cells="heatCells" :height="300" :fmt="heatFmt" />
        </el-card>
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="接入滞后" hint=">300s 红" detail="统计各发送端最近批次时间与当前时间的滞后；数值越小越及时，超过 300 秒标红。" />
          </template>
          <RankBars :rows="lagRank" :limit="10" :clickable="false" />
        </el-card>
      </div>
      <el-card shadow="never" class="panel tall-card">
        <template #header>
          <ChartHead title="死信原因" hint="最近死信" detail="聚合最近死信记录的 reason 字段。" />
        </template>
        <RankBars :rows="errorRank" :limit="10" :clickable="false" :columns="2" />
      </el-card>
    </template>
    <template v-else>

    <el-card shadow="never" class="panel">
      <template #header>
        <ChartHead title="设备接入状态" hint="最近批次与滞后" detail="展示各发送端最近数据时间、接入滞后、规则库与采样率。" :fullscreen="false" />
      </template>
      <AppTable :data="data?.devices ?? []" show-overflow size="small" max-height="280"
          :sort-config="{ trigger: 'cell' }" empty-text="暂无设备">
        <vxe-column field="sender" title="发送端" min-width="160" :formatter="({ cellValue }) => senderLabel(cellValue)" sortable />
        <vxe-column field="last_seen" title="最后数据" width="180" sortable>
          <template #default="{ row }">{{ formatTimestamp(row.last_seen) }}</template>
        </vxe-column>
        <vxe-column field="lag_seconds" title="滞后" width="120" align="right" sortable>
          <template #default="{ row }">
            <el-tag :type="lagType(row.lag_seconds)" size="small">{{ row.lag_seconds }} s</el-tag>
          </template>
        </vxe-column>
        <vxe-column field="rulepack" title="规则库" min-width="170"  sortable />
        <vxe-column title="采样率" min-width="180">
          <template #default="{ row }">{{ samplingText(row.sampling) }}</template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <ChartHead
          title="字段可观测性"
          hint="声明来自能力"
          detail="声明来自 capabilities；NULL 表示旧数据/未采集，不是 0。填写率只统计当前窗口内有值记录占比。"
          :fullscreen="false"
        />
      </template>
      <AppTable :data="data?.field_coverage ?? []" show-overflow size="small" max-height="420"
          :sort-config="{ trigger: 'cell' }" empty-text="暂无字段覆盖数据">
        <vxe-column field="sender" title="发送端" width="150" :formatter="({ cellValue }) => senderLabel(cellValue)" sortable />
        <vxe-column field="type" title="类型" width="90" sortable />
        <vxe-column field="field" title="字段" width="150" sortable />
        <vxe-column field="rows" title="样本" width="100" align="right" sortable />
        <vxe-column field="filled" title="有值" width="100" align="right" sortable />
        <vxe-column field="fill_rate" title="填充率" width="110" align="right" sortable>
          <template #default="{ row }">{{ ((row.fill_rate ?? 0) * 100).toFixed(1) }}%</template>
        </vxe-column>
        <vxe-column field="declared" title="capability" width="110" align="center">
          <template #default="{ row }">
            <el-tag :type="row.declared ? 'success' : 'info'" size="small">
              {{ row.declared ? "已声明" : "未声明" }}
            </el-tag>
          </template>
        </vxe-column>
      </AppTable>
    </el-card>

    <el-card shadow="never" class="panel">
      <template #header>
        <ChartHead title="最近死信" hint="最近接收" detail="展示最近接收失败的记录及原因。" :fullscreen="false" />
      </template>
      <AppTable :data="data?.recent_errors ?? []" show-overflow size="small" max-height="240"
          :sort-config="{ trigger: 'cell' }" empty-text="没有死信，接入正常">
        <vxe-column field="received_at" title="接收时间" width="180" sortable>
          <template #default="{ row }">{{ formatTimestamp(row.received_at) }}</template>
        </vxe-column>
        <vxe-column field="sender" title="发送端" width="150" :formatter="({ cellValue }) => senderLabel(cellValue)" sortable />
        <vxe-column field="type" title="类型" width="100"  sortable />
        <vxe-column field="seq" title="Seq" width="90" align="right"  sortable />
        <vxe-column field="reason" title="原因" min-width="320"  sortable />
      </AppTable>
    </el-card>
    </template>
  </div>
</template>

<style scoped>
.quality-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
}

.q-grid {
  display: grid;
  grid-template-columns: 3fr 2fr;
  gap: 12px;
}

.panel-title {
  font-size: 13px;
  font-weight: 600;
}

.panel-hint {
  font-size: 11px;
  color: var(--rp-subtle);
}

.panel :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

.page-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
  margin-bottom: 8px;
}

.page-title {
  margin: 0;
  font-size: 24px;
  font-weight: 600;
}

.page-subtitle {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.panel {
  margin-bottom: 0;
  border-radius: var(--rp-radius-card);
}

.panel-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  align-items: baseline;
}

.panel-title {
  font-size: 14px;
  font-weight: 600;
}

.panel-sub {
  color: var(--app-text-secondary);
  font-size: 12px;
}

@media (max-width: 820px) {
  .q-grid {
    grid-template-columns: 1fr;
  }
}
</style>
