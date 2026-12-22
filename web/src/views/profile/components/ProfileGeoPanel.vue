<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useElementSize, useMediaQuery } from "@vueuse/core";
import type { EChartsCoreOption } from "echarts/core";
import ChartHead from "@/components/ChartHead/index.vue";
import ReChart from "@/components/ReChart/index.vue";
import { useChartTheme } from "@/utils/chartTheme";
import { formatNumber } from "@/utils/time";
import echarts from "@/plugins/echarts";
import type { ProfileGeo, ProfileGeoRow, ProfileSection } from "@/api/applog";
import { formatMetric } from "../format";

defineOptions({ name: "ProfileGeoPanel" });

const props = withDefaults(
  defineProps<{
    section?: ProfileSection;
    title?: string;
    hint?: string;
  }>(),
  { section: undefined, title: "地理分布", hint: "公网 IP" }
);

const geo = computed<ProfileGeo | undefined>(() => props.section?.geo);
const narrow = useMediaQuery("(max-width: 767px)");
const mapWrap = ref<HTMLElement | null>(null);
const { width: mapWrapWidth, height: mapWrapHeight } = useElementSize(mapWrap);
const legendLength = computed(() => Math.max(110, Math.round(mapWrapWidth.value / 3)));
const scope = ref<"world" | "china">("world");
const mapSideWidth = computed(() => (narrow.value ? 126 : 158));
// 国内地图放大后需要给右侧排行留出空间；窄卡片单独收窄排行，世界地图保持原布局。
const rankingWidth = computed(() => {
  if (narrow.value) return 120;
  if (scope.value === "china" && mapWrapWidth.value < 600) return 126;
  return 148;
});
// 国内地图按可用宽度等比放大，同时给右侧排行和底部图例留出空间。
// 以当前尺寸为基准再放大 20%；窄卡片收窄排行，保证地图不压到排行。
const chinaMapSize = computed(() => {
  const width = mapWrapWidth.value;
  const height = mapWrapHeight.value;
  if (!width || !height) return 280;
  const baseSide = narrow.value ? 126 : 158;
  const byRanking = 2 * ((narrow.value ? 0.67 : 0.63) * width - baseSide);
  const byHeight = (height - 48) * 1.27;
  const byWidth = width - baseSide - 16;
  const base = Math.max(180, Math.min(byRanking, byHeight, byWidth));
  const target = narrow.value ? base : base * 1.2;
  const rankingLimit = 2 * ((narrow.value ? 0.67 : 0.63) * width - rankingWidth.value);
  return Math.max(180, Math.min(target, rankingLimit, width - 8));
});
// 图表区的纵向布局：国内地图在基准位置再下移 10px，避免顶部贴边。
const chinaCenterY = computed(() => {
  const height = mapWrapHeight.value;
  if (!height) return narrow.value ? "46%" : "47%";
  const base = narrow.value ? 0.46 : 0.47;
  return `${(((base * height) + 10) / height) * 100}%`;
});
const { palette, text, splitLine, isDark } = useChartTheme();

const metric = ref("bytes");
const mapReady = ref(false);
const mapLoading = ref(false);
const mapError = ref("");
const mapCache = new Map<string, Promise<unknown>>();
/** 地图资源中的 name/name_en/iso2/iso3 -> 中文 feature name，兼容英文国家名与 ISO 代码。 */
const nameLookup = ref<Record<string, string>>({});

const scopeOptions = [
  { label: "全球", value: "world" },
  { label: "国内", value: "china" }
];
const metricOptions = computed(() =>
  (geo.value?.metrics ?? []).map(item => ({ label: item.label, value: item.key }))
);
const metricOption = computed(
  () => geo.value?.metrics?.find(item => item.key === metric.value) ?? geo.value?.metrics?.[0]
);

const view = computed(() => geo.value?.scopes?.[scope.value] ?? geo.value?.scopes?.world);
const sortedRows = computed(() =>
  [...(view.value?.rows ?? [])].sort(
    (a, b) => metricValue(b, metric.value) - metricValue(a, metric.value)
  )
);

const mapName = computed(() => (scope.value === "china" ? "profile-china" : "profile-world"));
const showMap = computed(() => view.value?.mode === "world" || view.value?.mode === "china");

function metricValue(row: ProfileGeoRow, key: string): number {
  switch (key) {
    case "flows":
      return Number(row.flows ?? 0);
    case "peers":
      return Number(row.peers ?? 0);
    case "queries":
      return Number(row.queries ?? 0);
    case "answers":
      return Number(row.answers ?? 0);
    default:
      return Number(row.bytes ?? 0);
  }
}

function rowName(row: ProfileGeoRow): string {
  if (scope.value === "china") return row.province || "";
  if (view.value?.mode === "list") return row.country || "未知";
  const country = row.country || "";
  const iso = row.geo_iso || "";
  return (
    (country && nameLookup.value[country.toLowerCase()]) ||
    (iso && nameLookup.value[iso.toLowerCase()]) ||
    country ||
    iso ||
    "未知"
  );
}

function valueText(row: ProfileGeoRow, key = metric.value): string {
  return formatMetric(metricValue(row, key), metricOption.value?.unit);
}

function coverageText(): string {
  const c = view.value?.coverage;
  if (!c) return "";
  const parts = [
    `对象合计 ${formatNumber(c.total)}`,
    `进入地图 ${formatNumber(c.mapped)}`,
    `内网/非公网 ${formatNumber(c.internal)}`,
    `无地理 ${formatNumber(c.nogeo)}`
  ];
  if (c.no_province > 0) parts.push(`无省级 ${formatNumber(c.no_province)}`);
  return parts.join(" · ");
}

function coverageValueText(): string {
  const c = view.value?.coverage;
  if (!c) return "";
  if (view.value?.mode === "list") return "省级信息缺失，已用区域列表展示";
  const item = c.metrics?.find(entry => entry.key === metric.value);
  if (!item) return "";
  return `展示值 ${formatMetric(item.mapped, item.unit)} / 对象合计 ${formatMetric(item.total, item.unit)}`;
}

async function loadMap(currentScope: "world" | "china") {
  if (!showMap.value) return;
  const name = currentScope === "china" ? "profile-china" : "profile-world";
  const path = currentScope === "china" ? "/maps/china.json" : "/maps/world.zh.json";
  mapLoading.value = true;
  mapError.value = "";
  mapReady.value = false;
  try {
    let promise = mapCache.get(name);
    if (!promise) {
      promise = fetch(path).then(async response => {
        if (!response.ok) throw new Error("地图资源加载失败");
        return response.json();
      });
      mapCache.set(name, promise);
    }
    const json = (await promise) as {
      features?: Array<{ properties?: Record<string, string> }>;
    };
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    echarts.registerMap(name, json as any);
    if (currentScope === "world") {
      const lookup: Record<string, string> = {};
      for (const feature of json.features ?? []) {
        const properties = feature.properties ?? {};
        const featureName = properties.name;
        if (!featureName) continue;
        for (const key of [featureName, properties.name_en, properties.iso2, properties.iso3]) {
          if (key) lookup[key.toLowerCase()] = featureName;
        }
      }
      nameLookup.value = lookup;
    }
    mapReady.value = true;
  } catch {
    mapReady.value = false;
    mapError.value = "地图资源加载失败，请稍后重试";
  } finally {
    mapLoading.value = false;
  }
}

watch(
  () => geo.value?.default_scope,
  value => {
    scope.value = value === "china" ? "china" : "world";
  },
  { immediate: true }
);

watch(
  () => geo.value?.default_metric,
  value => {
    const keys = (geo.value?.metrics ?? []).map(item => item.key);
    if (value && keys.includes(value)) metric.value = value;
  },
  { immediate: true }
);

watch(
  [scope, showMap],
  () => {
    if (showMap.value) void loadMap(scope.value);
    else {
      mapReady.value = false;
      mapLoading.value = false;
    }
  },
  { immediate: true }
);

const option = computed<EChartsCoreOption>(() => {
  const rows = sortedRows.value;
  const max = Math.max(...rows.map(row => metricValue(row, metric.value)), 1);
  const isChina = scope.value === "china";
  const dark = isDark.value;
  return {
    tooltip: {
      trigger: "item",
      confine: true,
      formatter: (params: unknown) => {
        const p = params as { name?: string; data?: { row?: ProfileGeoRow } };
        const row = p.data?.row;
        if (!row) return `${p.name ?? ""}<br/>暂无画像数据`;
        const topMetric =
          metric.value === "peers" ? "flows" : metric.value === "answers" ? "queries" : metric.value;
        const topUnit = geo.value?.metrics?.find(item => item.key === topMetric)?.unit;
        const topRows = row.top_by_metric?.[topMetric] ?? row.top ?? [];
        const top = topRows
          .slice(0, 3)
          .map(item => `${item.label}：${formatMetric(metricValue(item as unknown as ProfileGeoRow, topMetric), topUnit)}`)
          .join("<br/>");
        return [
          `<b>${p.name ?? rowName(row)}</b>`,
          `${metricOption.value?.label ?? "值"}：${valueText(row)}`,
          top ? `Top：<br/>${top}` : ""
        ]
          .filter(Boolean)
          .join("<br/>");
      }
    },
    visualMap: {
      min: 0,
      max,
      show: true,
      calculable: false,
      orient: "horizontal",
      right: 0,
      bottom: 0,
      itemWidth: 10,
      itemHeight: legendLength.value,
      text: ["高", "低"],
      textStyle: { color: text.value, fontSize: 10 },
      inRange: { color: ["#e8f1ff", "#b7d5ff", "#77aaff", "#3b7cff", "#1b4fc0"] }
    },
    series: [
      {
        type: "map",
        map: mapName.value,
        roam: true,
        scaleLimit: { min: 0.8, max: 8 },
        selectedMode: false,
        aspectScale: isChina ? 0.75 : 1,
        ...(isChina
          ? {
              boundingCoords: [[73, 17], [136, 54]],
              layoutCenter: [narrow.value ? "33%" : "37%", chinaCenterY.value],
              layoutSize: chinaMapSize.value
            }
          : {
              left: "3%",
              right: mapSideWidth.value,
              top: 36,
              bottom: 34
            }),
        label: {
          show: isChina,
          color: text.value,
          fontSize: 9,
          formatter: (params: { name?: string }) => params.name?.replace(/(省|市|自治区|特别行政区)$/u, "") ?? ""
        },
        itemStyle: {
          areaColor: dark ? "#242a36" : "#f1f4f9",
          borderColor: dark ? "#3a4252" : "#ffffff",
          borderWidth: 0.8
        },
        emphasis: {
          label: { show: isChina },
          itemStyle: { areaColor: palette.value[1] }
        },
        data: rows.map(row => ({
          name: rowName(row),
          value: metricValue(row, metric.value),
          row
        }))
      }
    ]
  };
});
</script>

<template>
  <el-card shadow="never" class="panel chart-panel geo-panel">
    <template #header>
      <ChartHead :title="title" :hint="hint" :detail="section?.detail || section?.hint">
        <el-segmented v-model="scope" :options="scopeOptions" size="small" />
        <el-segmented
          v-if="metricOptions.length > 1"
          v-model="metric"
          :options="metricOptions"
          size="small"
        />
      </ChartHead>
    </template>

    <div class="geo-body">
      <template v-if="view">
        <el-empty
          v-if="view.mode === 'none'"
          :image-size="62"
          description="当前视角没有可入图的公网 IP"
        />
        <div v-else-if="view.mode === 'list'" class="geo-list">
          <div class="geo-note">省级信息缺失，地图降级为区域列表。</div>
          <div v-for="row in sortedRows" :key="rowName(row)" class="geo-list-row">
            <span class="geo-list-name">{{ rowName(row) }}</span>
            <span class="geo-list-value">{{ valueText(row) }}</span>
            <span class="geo-list-extra">
              流量 {{ formatMetric(row.bytes, "bytes") }} · 流 {{ formatNumber(row.flows) }}
            </span>
          </div>
        </div>
        <div v-else ref="mapWrap" class="geo-map-wrap">
          <div class="geo-map">
            <div v-if="mapError" class="geo-error">{{ mapError }}</div>
            <div v-else-if="mapLoading || !mapReady" class="geo-loading">地图加载中…</div>
            <ReChart v-else :option="option" fill />
          </div>
          <div class="geo-side" :style="{ width: `${rankingWidth}px` }">
            <div class="geo-side-title">区域排行</div>
            <div v-for="row in sortedRows.slice(0, 10)" :key="rowName(row)" class="geo-side-row">
              <span class="geo-side-name">{{ rowName(row) }}</span>
              <span class="geo-side-value">{{ valueText(row) }}</span>
            </div>
            <div v-if="!sortedRows.length" class="geo-side-empty">暂无区域数据</div>
          </div>
        </div>
      </template>
      <el-empty v-else :image-size="62" description="地图数据不可用" />
    </div>

    <div v-if="view" class="geo-coverage">
      <span>{{ coverageText() }}</span>
      <span>{{ coverageValueText() }}</span>
    </div>
  </el-card>
</template>

<style scoped>
.chart-panel {
  display: flex;
  flex-direction: column;
  height: 400px;
}

.chart-panel :deep(.el-card__body) {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
  padding: 6px 12px 8px;
}

.geo-body {
  flex: 1;
  min-height: 0;
}

.geo-map-wrap {
  position: relative;
  height: 100%;
}

.geo-map {
  position: absolute;
  inset: 0;
  min-width: 0;
}

.geo-side {
  position: absolute;
  top: 4px;
  right: 0;
  z-index: 1;
  width: 148px;
  max-height: calc(100% - 28px);
  min-width: 0;
  padding-top: 4px;
  overflow-y: auto;
  border-left: 1px solid var(--rp-line);
}

.geo-side-title {
  margin-bottom: 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--rp-text);
}

.geo-side-row {
  display: flex;
  gap: 6px;
  align-items: baseline;
  justify-content: space-between;
  padding: 4px 0 4px 10px;
  font-size: 11px;
}

.geo-side-name {
  min-width: 0;
  overflow: hidden;
  color: var(--rp-subtle);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.geo-side-value {
  flex: none;
  color: var(--rp-text);
  font-variant-numeric: tabular-nums;
}

.geo-side-empty {
  padding-left: 10px;
  font-size: 11px;
  color: var(--rp-subtle);
}

.geo-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 290px;
  overflow-y: auto;
}

.geo-note {
  margin-bottom: 4px;
  font-size: 12px;
  color: var(--rp-subtle);
}

.geo-list-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: baseline;
  padding: 7px 10px;
  background: var(--rp-surface-2, var(--rp-fill-2));
  border-radius: 6px;
}

.geo-list-name {
  font-size: 13px;
  font-weight: 600;
}

.geo-list-value {
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}

.geo-list-extra {
  width: 100%;
  font-size: 11px;
  color: var(--rp-subtle);
}

.geo-loading,
.geo-error {
  display: flex;
  align-items: center;
  justify-content: center;
  height: 240px;
  font-size: 12px;
  color: var(--rp-subtle);
}

.geo-coverage {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 12px;
  justify-content: space-between;
  padding-top: 2px;
  font-size: 10.5px;
  line-height: 1.4;
  color: var(--rp-subtle);
}

@media (max-width: 767px) {
  .geo-side {
    width: 120px;
  }

  .geo-side-row {
    padding-left: 6px;
  }
}
</style>
