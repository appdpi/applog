<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import ProfileLink from "@/components/ProfileLink/index.vue";

import { computed, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";
import QueryForm from "@/components/QueryForm/index.vue";
import KpiCard from "@/components/KpiCard/index.vue";
import StackBar, { type StackSegment } from "@/components/StackBar/index.vue";
import RankBars, { type RankRow } from "@/components/RankBars/index.vue";
import FactStrip from "@/components/FactStrip/index.vue";
import type { InsightItem } from "@/components/PageInsight/index.vue";
import PageViewHead from "@/components/PageViewHead/index.vue";
import ViewToggle from "@/components/ViewToggle/index.vue";
import { useViewMode } from "@/components/ViewToggle";
import {
  getDevices,
  getDNSHealth,
  getDNSRepeat,
  type DeviceRow,
  type DNSHealthResult,
  type DNSRepeatResult
} from "@/api/applog";
import type { EChartsCoreOption } from "echarts/core";
import ReChart from "@/components/ReChart/index.vue";
import ChartHead from "@/components/ChartHead/index.vue";
import {
  formatNumber,
  formatTimestamp,
  presetRange,
  defaultRange
} from "@/utils/time";
import { useChartTheme } from "@/utils/chartTheme";
import { statusColor, statusShort } from "@/utils/dnsSemantic";
import { useSenderNames } from "@/composables/useSenderNames";
import { openProfileTab } from "@/utils/profileTarget";

const { senderLabel } = useSenderNames();

defineOptions({ name: "DNSAnalysis" });

const router = useRouter();
const loading = ref(false);
const devices = ref<DeviceRow[]>([]);
const range = ref(defaultRange());
const filters = reactive({ sender: "" });
const health = ref<DNSHealthResult | null>(null);
const repeat = ref<DNSRepeatResult | null>(null);
const mode = useViewMode("dns-analysis");
const { palette, semantic, text, splitLine, tooltip, legend } = useChartTheme();

const senders = computed(() =>
  devices.value.map(item => ({ label: senderLabel(item.sender), value: item.sender }))
);

const qtypeLabels: Record<string, string> = {
  "1": "A",
  "2": "NS",
  "5": "CNAME",
  "12": "PTR",
  "15": "MX",
  "16": "TXT",
  "28": "AAAA",
  "65": "HTTPS",
  "255": "ANY"
};

const rcodeLabels: Record<string, string> = {
  "0": "NOERROR",
  "2": "SERVFAIL",
  "3": "NXDOMAIN",
  "4": "NOTIMP",
  "5": "REFUSED"
};

const statusLabels: Record<string, string> = {
  pending: "等待应答",
  ok: "成功",
  nxdomain: "NXDOMAIN",
  servfail: "SERVFAIL",
  refused: "REFUSED",
  notimp: "NOTIMP",
  timeout: "超时",
  other: "其他"
};

function onUpstreamChartClick(params: unknown) {
  const peer = (params as { name?: string })?.name;
  if (peer) openProfileTab(router, "peer", peer, profileQuery());
}

function onDomainRank(row: RankRow) {
  if (row.key) openProfileTab(router, "domain", row.key, profileQuery());
}

function profileQuery(): Record<string, string> {
  const query: Record<string, string> = { from: range.value.from, to: range.value.to };
  if (filters.sender) query.sender = filters.sender;
  return query;
}

function qtypeLabel(key?: string): string {
  return qtypeLabels[key ?? ""] ?? (key || "-");
}

function rcodeLabel(key?: string): string {
  return rcodeLabels[key ?? ""] ?? (key || "-");
}

function statusLabel(key?: string): string {
  return statusLabels[key ?? ""] ?? (key || "-");
}

function ms(value?: number): string {
  if (value === undefined || value === null) return "-";
  if (value >= 1000) return `${(value / 1000).toFixed(2)} s`;
  return `${Math.round(value)} ms`;
}

function pct(value: number, total: number): string {
  return total ? `${((value / total) * 100).toFixed(1)}%` : "0.0%";
}

function shortName(name?: string): string {
  if (!name) return "暂无数据";
  return name.length > 26 ? `${name.slice(0, 26)}…` : name;
}

function region(row: { country?: string; province?: string; city?: string }): string {
  // 区县在 DNS 样本中仅约 11% 有值，不进入聚合展示。
  return [row.country, row.province, row.city].filter(Boolean).join(" / ") || "未知";
}

/** 两个视图统一只保留 4 个磁贴：有答案、重复率、重复查询、重复解析对。 */
const answerTile = computed<InsightItem>(() => {
  const h = health.value;
  const answerRate = h?.answer_rate !== undefined ? h.answer_rate * 100 : 0;
  return {
    label: "有答案",
    value: `${answerRate.toFixed(1)}%`,
    hint: h ? `空应答 ${formatNumber(h.empty_answer ?? 0)} 条` : "-",
    color: answerRate >= 95 ? "var(--rp-foam)" : "var(--rp-gold)"
  };
});

const repeatTiles = computed<InsightItem[]>(() =>
  repeatInsights.value.filter(card => card.label === "重复查询" || card.label === "重复解析对")
);

const repeatInsights = computed<InsightItem[]>(() => {
  const r = repeat.value;
  if (!r) return [];
  const rate = r.repeat_rate * 100;
  const top = r.rows[0];
  return [
    {
      label: "重复查询占比",
      value: `${rate.toFixed(1)}%`,
      hint: `${formatNumber(r.repeat_queries)} / ${formatNumber(r.queries)} 次查询`,
      color: rate >= 10 ? "var(--rp-gold)" : "var(--rp-c2)",
    },
    {
      label: "重复查询",
      value: formatNumber(r.repeat_queries),
      hint: `${r.window_seconds}s 内同设备同域名同类型再次查询`,
      color: "var(--rp-c4)"
    },
    {
      label: "重复解析对",
      value: formatNumber(r.repeated_pairs),
      hint: `共 ${formatNumber(r.pairs)} 个 (设备 × 域名 × 类型)`,
      color: "var(--rp-c1)"
    },
    {
      label: "Top 重复域名",
      value: shortName(top?.qname),
      hint: top ? `${formatNumber(top.repeats)} 次重复 · ${top.dev}` : "暂无重复",
      color: "var(--rp-c3)"
    }
  ];
});

/** 语义色与 /dns 统计视图保持一致。 */
function dnsColor(key: string): string {
  switch (key) {
    case "ok":
    case "NOERROR":
      return "var(--rp-foam)";
    case "pending":
      return "var(--rp-hl-med)";
    case "nxdomain":
      return "var(--rp-gold)";
    case "servfail":
    case "timeout":
      return "var(--rp-love)";
    case "refused":
      return "var(--rp-rose)";
    default:
      return "var(--rp-c3)";
  }
}

function bucketShare(rows: Array<{ key?: string | number; hits?: number }>, value: number): string {
  const base = rows.reduce((sum, row) => sum + Number(row.hits ?? 0), 0);
  return `${formatNumber(value)}（${base ? Math.round((value / base) * 100) : 0}%）`;
}

/** 交叉分布交叉热力：行=查询类型（Top6），列=RCODE（Top5），格值为样本数。 */
const rcodeQtypeHeat = computed<EChartsCoreOption>(() => {
  const cross = health.value?.cross_rows ?? [];
  const qTotals = new Map<string, number>();
  const rTotals = new Map<string, number>();
  cross.forEach(item => {
    qTotals.set(item.qtype, (qTotals.get(item.qtype) ?? 0) + item.hits);
    rTotals.set(item.rcode, (rTotals.get(item.rcode) ?? 0) + item.hits);
  });
  const qTypes = [...qTotals.entries()].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([k]) => k);
  const rCodes = [...rTotals.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5).map(([k]) => k);
  const lookup = new Map(cross.map(item => [`${item.qtype}|${item.rcode}`, item.hits]));
  const data: [number, number, number][] = [];
  let max = 1;
  qTypes.forEach((qtype, y) => {
    rCodes.forEach((rcode, x) => {
      const hits = lookup.get(`${qtype}|${rcode}`) ?? 0;
      max = Math.max(max, hits);
      data.push([x, y, hits]);
    });
  });
  return {
    grid: { top: 8, left: 8, right: 12, bottom: 44, containLabel: true },
    tooltip: {
      ...tooltip.value,
      formatter: (p: { value?: number[] }) =>
        `${qtypeLabel(qTypes[p.value?.[1] ?? 0])} · ${rcodeLabel(rCodes[p.value?.[0] ?? 0])}<br/>${formatNumber(Number(p.value?.[2] ?? 0))} 条`
    },
    xAxis: {
      type: "category",
      data: rCodes.map(code => rcodeLabel(code)),
      axisLabel: { color: text.value, fontSize: 10, interval: 0, width: 70, overflow: "truncate", hideOverlap: true },
      axisLine: { lineStyle: { color: splitLine.value } }
    },
    yAxis: {
      type: "category",
      data: qTypes.map(code => qtypeLabel(code)),
      axisLabel: { color: text.value, fontSize: 10 },
      axisLine: { lineStyle: { color: splitLine.value } }
    },
    visualMap: {
      min: 0,
      max,
      orient: "horizontal",
      left: "right",
      right: 16,
      bottom: 2,
      itemWidth: 12,
      itemHeight: 240,
      precision: 0,
      text: ["多", "少"],
      textStyle: { color: text.value, fontSize: 10 },
      inRange: { color: ["#eef3fb", palette.value[0], palette.value[5]] }
    },
    series: [
      {
        type: "heatmap",
        data,
        label: {
          show: true,
          fontSize: 10,
          formatter: (p: { value?: number[] }) => formatNumber(Number(p.value?.[2] ?? 0))
        },
        itemStyle: { borderColor: "transparent", borderWidth: 1, borderRadius: 4 }
      }
    ]
  };
});

/** 失败构成：只看失败类（SERVFAIL/NXDOMAIN/超时/REFUSED），与全量 RCODE 不等价。 */
const failureStack = computed<StackSegment[]>(() => {
  const rows = (health.value?.status_rows ?? []).filter(
    row => !["ok", "pending", "noerror"].includes(String(row.key).toLowerCase())
  );
  const total = rows.reduce((sum, row) => sum + Number(row.hits ?? 0), 0) || 1;
  return rows
    .filter(row => Number(row.hits ?? 0) > 0)
    .map(row => ({
      label: statusShort(row.key),
      value: Number(row.hits ?? 0),
      text: `${formatNumber(Number(row.hits ?? 0))}（${((Number(row.hits ?? 0) / total) * 100).toFixed(1)}%）`,
      color: statusColor(row.key)
    }));
});

const statusStack = computed<StackSegment[]>(() => {
  const rows = health.value?.status_rows ?? [];
  return rows.map(row => ({
    label: statusLabel(row.key),
    value: Number(row.hits ?? 0),
    text: bucketShare(rows, Number(row.hits ?? 0)),
    color: dnsColor(statusLabel(row.key))
  }));
});

/** 上游堆叠条：应答/超时/NX/异常四段 + P95 标注，比表格更快看出坏上游。 */
const statusFacts = computed(() => {
  const h = health.value;
  return [
    { label: "查询", value: formatNumber(h?.queries ?? 0), tint: "var(--rp-c1)" },
    { label: "应答", value: formatNumber(h?.responses ?? 0), tint: "var(--rp-foam)" },
    { label: "超时", value: formatNumber(h?.timeouts ?? 0), tint: "var(--rp-love)" },
    { label: "空应答", value: formatNumber(h?.empty_answer ?? 0), tint: "var(--rp-gold)" }
  ];
});

const upstreamChart = computed<EChartsCoreOption>(() => {
  const rows = (health.value?.upstream_rows ?? [])
    .slice()
    .sort((a, b) => Number(b.hits ?? 0) - Number(a.hits ?? 0))
    .slice(0, 8)
    .reverse();
  return {
    grid: { top: 24, left: 8, right: 88, bottom: 4, containLabel: true },
    tooltip: {
      ...tooltip.value,
      trigger: "axis",
      axisPointer: { type: "shadow" },
      formatter: (params: Array<{ name: string; seriesName: string; value: number }>) => {
        const peer = params[0]?.name ?? "";
        const row = (health.value?.upstream_rows ?? []).find(item => item.peer === peer);
        const p95 = row?.p95_ms != null ? ` · P95 ${Math.round(row.p95_ms)}ms` : "";
        return `${peer}${p95}<br/>` + params.map(item => `${item.seriesName}　${formatNumber(Number(item.value ?? 0))}`).join("<br/>");
      }
    },
    legend: { ...legend.value, top: 0, right: 0, itemWidth: 8, itemHeight: 8 },
    xAxis: {
      type: "value",
      axisLabel: { color: text.value, fontSize: 10, formatter: (value: number) => formatNumber(value) },
      splitLine: { lineStyle: { color: splitLine.value, type: "dashed" } }
    },
    yAxis: {
      type: "category",
      data: rows.map(row => row.peer),
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: text.value, fontSize: 11 }
    },
    series: [
      { name: "应答", type: "bar", stack: "q", barMaxWidth: 14, itemStyle: { color: semantic.value.foam, borderRadius: [4, 0, 0, 4] }, data: rows.map(row => Number(row.responses ?? 0)) },
      { name: "超时", type: "bar", stack: "q", barMaxWidth: 14, itemStyle: { color: semantic.value.love }, data: rows.map(row => Number(row.timeouts ?? 0)) },
      { name: "NX", type: "bar", stack: "q", barMaxWidth: 14, itemStyle: { color: semantic.value.gold }, data: rows.map(row => Number(row.nxdomain ?? 0)) },
      { name: "异常", type: "bar", stack: "q", barMaxWidth: 14, itemStyle: { color: semantic.value.muted, borderRadius: [0, 4, 4, 0] }, data: rows.map(row => Number(row.other ?? 0)) }
    ]
  };
});

/** 失败域名排行：失败次数为主值，标注 NX/涉及设备。 */
const failureRank = computed<RankRow[]>(() => {
  const rows = health.value?.failure_rows ?? [];
  const max = Math.max(1, ...rows.map(row => Number(row.fails ?? 0)));
  return rows
    .slice()
    .sort((a, b) => Number(b.fails ?? 0) - Number(a.fails ?? 0))
    .slice(0, 10)
    .map(row => ({
      key: row.qname,
      label: row.qname,
      value: `${formatNumber(Number(row.fails ?? 0))} 次失败`,
      share: `NX ${formatNumber(Number(row.nxdomain ?? 0))} · ${formatNumber(Number(row.devices ?? 0))} 台`,
      pct: (Number(row.fails ?? 0) / max) * 100,
      color: "var(--rp-love)"
    }));
});

/** 重复解析按域名聚合：同一域名在多台设备重复时合并计数。 */
const repeatRank = computed<RankRow[]>(() => {
  const rows = repeat.value?.rows ?? [];
  const byQname = new Map<string, { repeats: number; hits: number; devs: Set<string> }>();
  rows.forEach(row => {
    const entry = byQname.get(row.qname) ?? { repeats: 0, hits: 0, devs: new Set<string>() };
    entry.repeats += Number(row.repeats ?? 0);
    entry.hits += Number(row.hits ?? 0);
    entry.devs.add(row.dev);
    byQname.set(row.qname, entry);
  });
  const list = [...byQname.entries()].sort((a, b) => b[1].repeats - a[1].repeats).slice(0, 10);
  const max = Math.max(1, ...list.map(([, entry]) => entry.repeats));
  return list.map(([qname, entry]) => ({
    key: qname,
    label: qname,
    value: `${formatNumber(entry.repeats)} 次重复`,
    share: `${entry.devs.size} 台 · ${formatNumber(entry.hits)} 查询`,
    pct: (entry.repeats / max) * 100,
    color: "var(--rp-gold)"
  }));
});

const repeatRate = computed(() => repeat.value?.repeat_rate ?? 0);

async function load() {
  loading.value = true;
  try {
    const [h, r] = await Promise.all([
      getDNSHealth({ from: range.value.from, to: range.value.to, sender: filters.sender, all: 1 }),
      getDNSRepeat({ from: range.value.from, to: range.value.to, sender: filters.sender, limit: 20 })
    ]);
    health.value = h;
    repeat.value = r;
  } catch {
    health.value = null;
    repeat.value = null;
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
  range.value = { ...payload };
  load();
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
  <div class="analysis-page" :class="{ 'viz-page': mode === 'chart', 'table-mode': mode === 'table' }">
    <PageViewHead>
      <template #toggle><ViewToggle v-model="mode" /></template>
    </PageViewHead>
    <QueryForm :loading="loading" @search="handleSearch" @reset="reset">
      <el-form-item label="设备">
        <el-select v-model="filters.sender" clearable placeholder="全部采集端" style="width: 210px">
          <el-option v-for="item in senders" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </el-form-item>
    </QueryForm>

    <el-alert
      v-if="health?.legacy_rows"
      type="warning"
      :closable="false"
      show-icon
      class="caveat"
      title="存在旧 DNS 数据"
      :description="`窗口内有 ${formatNumber(health.legacy_rows)} 条缺少 direction 的历史记录，未混入 query/response 比率；如需完整历史对比，请从字段上线时间开始看。`"
    />
    <div v-loading="loading" class="kpi-grid">
      <KpiCard
        :label="answerTile.label"
        :value="answerTile.value"
        :hint="answerTile.hint"
        :color="answerTile.color"
      />
      <KpiCard
        label="重复率"
        :value="`${(repeatRate * 100).toFixed(1)}%`"
        hint="60s内重复"
        :color="repeatRate >= 0.1 ? 'var(--rp-gold)' : 'var(--rp-c2)'"
      />
      <KpiCard
        v-for="card in repeatTiles"
        :key="card.label"
        :label="card.label"
        :value="card.value"
        :hint="card.hint"
        :color="card.color"
      />
    </div>

    <template v-if="mode === 'chart'">
      <div class="analysis-grid">
        <el-card shadow="never" class="stats-card">
          <template #header>
            <ChartHead
              title="交叉分布"
              hint="越深越多"
              detail="只统计可交叉的应答记录（RCODE × 查询类型）；查询数只统计 direction=query，应答/失败率只统计 direction=response。direction 为空的历史行按旧 response 兼容展示，不参与 query 口径。"
            />
          </template>
          <ReChart v-if="(health?.cross_rows ?? []).length" :option="rcodeQtypeHeat" :loading="loading" fill />
          <p v-else class="empty-fail">窗口内没有可交叉的应答数据</p>
        </el-card>
        <el-card shadow="never" class="stats-card">
          <template #header>
            <ChartHead
              title="上游服务器"
              hint="叠加看P95"
              detail="只统计 direction=response 的应答；timeout 的 elapsed_ms=3000 是合成值，不进入延迟分位数。direction 为空的历史行按旧 response 兼容展示。"
            />
          </template>
          <ReChart :option="upstreamChart" :loading="loading" fill @chart-click="onUpstreamChartClick" />
        </el-card>
      </div>
      <div class="analysis-grid">
      <el-card shadow="never" class="stats-card">
        <template #header>
          <ChartHead
            title="失败域名"
            hint="按失败次数"
            detail="失败率只统计 direction=response；timeout 的 elapsed_ms=3000 为合成值，不进入延迟分位数。"
          />
        </template>
        <RankBars :rows="failureRank" :limit="10" @select="onDomainRank" />
      </el-card>
        <el-card shadow="never" class="stats-card">
        <template #header>
          <ChartHead
            title="重复域名"
            hint="按重复次数聚合"
            detail="重复解析是 60 秒内同设备、同域名、同类型的再次 query，是缓存未命中/重试候选，不是 cache_hit。"
          />
        </template>
        <RankBars :rows="repeatRank" :limit="10" @select="onDomainRank" />
      </el-card>
      </div>
    </template>

    <template v-if="mode === 'table'">
    <section class="analysis-section">
      <div class="section-head">
        <h3>解析健康</h3>
        <span>按当前时间窗口聚合新 direction 数据；旧数据在下方标记，不混入比率</span>
      </div>
      <div class="analysis-grid">
        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="应答码分布" hint="按应答记录" detail="只统计 direction=response；旧数据按旧 response 兼容展示。" />
          </template>
          <div class="table-fill">
            <AppTable
              :data="health?.rcode_rows ?? []"
              :loading="loading"
              height="100%"
              size="small"
              show-overflow
              empty-text="暂无 DNS 数据"
            >
              <vxe-column field="key" title="RCODE" min-width="150">
                <template #default="{ row }">{{ rcodeLabel(row.key) }}</template>
              </vxe-column>
              <vxe-column field="hits" title="次数" width="100" align="right">
                <template #default="{ row }">{{ formatNumber(row.hits) }}</template>
              </vxe-column>
              <vxe-column title="占比" width="100" align="right">
                <template #default="{ row }">{{ pct(row.hits, health?.responses ?? health?.total ?? 0) }}</template>
              </vxe-column>
            </AppTable>
          </div>
        </el-card>

        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="查询类型分布" hint="按查询记录" detail="只统计 direction=query。" />
          </template>
          <div class="table-fill">
            <AppTable
              :data="health?.qtype_rows ?? []"
              :loading="loading"
              height="100%"
              size="small"
              show-overflow
              empty-text="暂无 DNS 数据"
            >
              <vxe-column field="key" title="QTYPE" min-width="150">
                <template #default="{ row }">{{ qtypeLabel(row.key) }}</template>
              </vxe-column>
              <vxe-column field="hits" title="次数" width="100" align="right">
                <template #default="{ row }">{{ formatNumber(row.hits) }}</template>
              </vxe-column>
              <vxe-column title="占比" width="100" align="right">
                <template #default="{ row }">{{ pct(row.hits, health?.queries ?? health?.total ?? 0) }}</template>
              </vxe-column>
            </AppTable>
          </div>
        </el-card>

        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="上游 DNS 服务器" hint="应答/超时/P95" detail="timeout 的 elapsed_ms=3000 为合成值，不进入延迟分位数。" />
          </template>
          <div class="table-fill">
            <AppTable
              :data="health?.upstream_rows ?? []"
              :loading="loading"
              height="100%"
              size="small"
              show-overflow
              empty-text="暂无 DNS 数据"
            >
              <vxe-column field="peer" title="DNS 服务器" width="180">
                <template #default="{ row }">
                  <ProfileLink kind="peer" :object-key="row.peer" :query="profileQuery()">{{ row.peer || "-" }}</ProfileLink>
                </template>
              </vxe-column>
              <vxe-column field="hits" title="查询" width="70" align="right">
                <template #default="{ row }">{{ formatNumber(row.hits) }}</template>
              </vxe-column>
              <vxe-column field="responses" title="应答" width="70" align="right">
                <template #default="{ row }">{{ formatNumber(row.responses) }}</template>
              </vxe-column>
              <vxe-column field="timeouts" title="超时" width="70" align="right">
                <template #default="{ row }">{{ formatNumber(row.timeouts) }}</template>
              </vxe-column>
              <vxe-column field="p95_ms" title="P95" width="90" align="right">
                <template #default="{ row }">{{ ms(row.p95_ms) }}</template>
              </vxe-column>
              <vxe-column field="nxdomain" title="NX" width="80" align="right" />
              <vxe-column field="other" title="异常" width="80" align="right" />
              <vxe-column title="地区" min-width="140">
                <template #default="{ row }">{{ region(row) }}</template>
              </vxe-column>
            </AppTable>
          </div>
        </el-card>

        <el-card shadow="never" class="panel">
          <template #header>
            <ChartHead title="失败域名" hint="按失败次数" detail="失败按 direction=response 统计。" />
          </template>
          <div class="table-fill">
            <AppTable
              :data="health?.failure_rows ?? []"
              :loading="loading"
              height="100%"
              size="small"
              show-overflow
              empty-text="当前窗口没有解析失败"
            >
              <vxe-column field="qname" title="域名" min-width="220">
                <template #default="{ row }">
                  <ProfileLink kind="domain" :object-key="row.qname" :query="profileQuery()">{{ row.qname || "-" }}</ProfileLink>
                </template>
              </vxe-column>
              <vxe-column field="hits" title="查询" width="70" align="right">
                <template #default="{ row }">{{ formatNumber(row.hits) }}</template>
              </vxe-column>
              <vxe-column field="fails" title="失败" width="70" align="right" />
              <vxe-column field="nxdomain" title="NX" width="80" align="right" />
              <vxe-column field="devices" title="设备" width="70" align="right" />
            </AppTable>
          </div>
        </el-card>
      </div>
    </section>
    </template>

  </div>
</template>

<style scoped>
.head-scope {
  font-size: 13px;
  font-weight: 600;
  color: var(--rp-subtle);
}

.kpi-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

/* 可视化卡片统一高度 384px（较 320px 增加 20%），内部图表按 fill 自适应 */
.analysis-grid .stats-card {
  display: flex;
  flex-direction: column;
  height: 384px;
}

.analysis-grid .stats-card :deep(.el-card__body) {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  min-height: 0;
}

.stats-card :deep(.el-card__header) {
  padding: 12px 16px;
  font-size: 13px;
  font-weight: 600;
}

.stats-card :deep(.el-card__body) {
  padding: 14px 16px;
}

.stats-card :deep(.el-card__header) {
  display: flex;
  gap: 10px;
  align-items: baseline;
  justify-content: space-between;
}

.empty-fail {
  margin: 0 0 4px;
  font-size: 12px;
  color: var(--rp-subtle);
}

.analysis-grid :deep(.el-card__body) {
  min-height: 160px;
}

.analysis-grid .stats-card {
  min-height: 236px;
}

.analysis-grid {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.status-block {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.analysis-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
  height: calc(100vh - var(--app-header-height, 52px));
  padding: 16px;
  overflow-y: auto;
  box-sizing: border-box;
}

.caveat {
  flex: none;
  height: auto;
  align-items: flex-start;
  border-radius: var(--rp-radius-card);
  padding: 14px 16px;
}

.caveat :deep(.el-alert__content) {
  min-width: 0;
}

.caveat :deep(.el-alert__description) {
  margin-top: 4px;
  line-height: 1.6;
  white-space: normal;
}

.analysis-section {
  display: flex;
  flex: none;
  flex-direction: column;
  gap: 12px;
}

.section-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  align-items: baseline;
}

.section-head h3 {
  margin: 0;
  font-size: 15px;
  font-weight: 650;
}

.section-head span {
  font-size: 12px;
  color: var(--app-text-secondary);
}

.analysis-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.panel {
  height: 500px;
  border-radius: var(--rp-radius-card);
}

.panel :deep(.el-card__header) {
  padding: 14px 16px;
  font-size: 13px;
  font-weight: 600;
}

.panel :deep(.el-card__body) {
  height: calc(100% - 42px);
  padding: 0;
}

.table-fill {
  height: 100%;
}

@media (max-width: 980px) {
  .analysis-grid {
    grid-template-columns: 1fr;
  }
}
</style>
