<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ArrowDown, ArrowUp } from "@element-plus/icons-vue";
import { getQuerySettings, saveQuerySettings, type QueryPreset } from "@/api/applog";
import {
  getAnomalyThresholds,
  saveAnomalyThresholds,
  type AnomalyThresholds
} from "@/api/admin";
import { presetId, presetLabel } from "@/utils/time";

defineOptions({ name: "AdminQuery" });

const loading = ref(false);
const saving = ref(false);
const queryLoading = ref(false);
const thresholdsLoading = ref(false);
const queryError = ref("");
const thresholdsError = ref("");
const queryLoaded = ref(false);
const thresholdsLoaded = ref(false);
const presets = ref<QueryPreset[]>([]);
const excludeIngest = ref(false);
const defaultId = ref<string>("");
const querySnapshot = ref("");
const thresholdSnapshot = ref("");
const DEFAULT_THRESHOLDS: AnomalyThresholds = {
  retrans_pct: 2,
  retrans_base_mult: 2,
  rtt_missing_min_flows: 500,
  rtt_missing_pct: 80,
  rtt_min_us: 100000,
  rtt_base_mult: 2,
  dns_min_queries: 100,
  dns_timeout_pct: 5,
  dns_p95_ms: 1000,
  upstream_min_responses: 50,
  upstream_timeout_pct: 10,
  nxdomain_min_hits: 10,
  nxdomain_pct: 20,
  dns_pairing_min: 0.9,
  dns_noerror_min: 0.8,
  rst_pct: 10
};
const ADVANCED_KEYS = [
  "retrans_base_mult",
  "rtt_missing_min_flows",
  "rtt_base_mult",
  "dns_min_queries",
  "upstream_min_responses",
  "nxdomain_min_hits",
  "dns_pairing_min",
  "dns_noerror_min"
] as const;
const showAdvanced = ref(false);
const rttMinMs = ref(DEFAULT_THRESHOLDS.rtt_min_us / 1000);
const thresholds = reactive<AnomalyThresholds>({ ...DEFAULT_THRESHOLDS });
const advancedDirty = computed(() =>
  ADVANCED_KEYS.some(key => thresholds[key] !== DEFAULT_THRESHOLDS[key])
);

const UNIT_OPTIONS = [
  { label: "分钟", value: "minute" },
  { label: "小时", value: "hour" },
  { label: "天", value: "day" }
];

const FALLBACK: QueryPreset[] = [
  { n: 1, u: "hour" },
  { n: 12, u: "hour" },
  { n: 24, u: "hour" },
  { n: 7, u: "day" }
];

function queryState() {
  return JSON.stringify({
    presets: presets.value.map(item => ({ n: Number(item.n), u: item.u })),
    excludeIngest: excludeIngest.value,
    defaultId: defaultId.value
  });
}

function thresholdState() {
  return JSON.stringify({ ...thresholds, rtt_min_us: Math.round(rttMinMs.value * 1000) });
}

const queryDirty = computed(
  () => queryLoaded.value && queryState() !== querySnapshot.value
);
const thresholdsDirty = computed(
  () => thresholdsLoaded.value && thresholdState() !== thresholdSnapshot.value
);

async function loadQuery() {
  queryLoading.value = true;
  queryError.value = "";
  try {
    const res = await getQuerySettings();
    presets.value = res?.presets?.length
      ? res.presets.map(item => ({ ...item }))
      : FALLBACK.map(item => ({ ...item }));
    excludeIngest.value = Boolean(res?.exclude_ingest);
    defaultId.value = res?.default || presetId(presets.value[0] ?? FALLBACK[0]);
    queryLoaded.value = true;
    querySnapshot.value = queryState();
  } catch (err) {
    queryLoaded.value = false;
    queryError.value = err instanceof Error ? err.message : "读取快捷时间配置失败";
  } finally {
    queryLoading.value = false;
  }
}

async function loadThresholds() {
  thresholdsLoading.value = true;
  thresholdsError.value = "";
  try {
    const th = await getAnomalyThresholds();
    Object.assign(thresholds, th);
    rttMinMs.value = Math.round((th.rtt_min_us ?? 100000) / 1000);
    thresholdsLoaded.value = true;
    thresholdSnapshot.value = thresholdState();
    if (advancedDirty.value) showAdvanced.value = true;
  } catch (err) {
    thresholdsLoaded.value = false;
    thresholdsError.value = err instanceof Error ? err.message : "读取异常阈值失败";
  } finally {
    thresholdsLoading.value = false;
  }
}

async function load() {
  loading.value = true;
  await Promise.allSettled([loadQuery(), loadThresholds()]);
  loading.value = false;
}

async function reload() {
  const dirty = queryDirty.value || thresholdsDirty.value;
  if (dirty) {
    try {
      await ElMessageBox.confirm(
        "重新加载会放弃尚未保存的快捷时间或阈值修改，确定继续？",
        "重新加载配置",
        { type: "warning", confirmButtonText: "放弃修改", cancelButtonText: "取消" }
      );
    } catch {
      return;
    }
  }
  await load();
}

function addPreset() {
  if (presets.value.length >= 4) return;
  presets.value.push({ n: 6, u: "hour" });
}

function removePreset(index: number) {
  if (presets.value.length <= 1) return;
  presets.value.splice(index, 1);
}

function move(index: number, delta: number) {
  const target = index + delta;
  if (target < 0 || target >= presets.value.length) return;
  const [item] = presets.value.splice(index, 1);
  presets.value.splice(target, 0, item);
}

function validate(): string | null {
  if (!presets.value.length || presets.value.length > 4) return "快捷时间需要 1–4 条";
  const seen = new Set<string>();
  for (const item of presets.value) {
    const n = Number(item.n);
    if (!Number.isInteger(n) || n < 1 || n > 999) return "数值需要是 1–999 的整数";
    if (!["minute", "hour", "day"].includes(item.u)) return "单位只支持分钟/小时/天";
    const key = `${n}${item.u}`;
    if (seen.has(key)) return "存在重复的时间维度";
    seen.add(key);
  }
  return null;
}

function resetThresholds() {
  if (!thresholdsLoaded.value || thresholdsError.value) return;
  Object.assign(thresholds, DEFAULT_THRESHOLDS);
  rttMinMs.value = DEFAULT_THRESHOLDS.rtt_min_us / 1000;
}

async function saveThresholdsPayload() {
  const payload = { ...thresholds, rtt_min_us: Math.round(rttMinMs.value * 1000) };
  const saved = await saveAnomalyThresholds(payload);
  Object.assign(thresholds, saved);
  rttMinMs.value = Math.round(saved.rtt_min_us / 1000);
  thresholdSnapshot.value = thresholdState();
}

async function save() {
  if (!queryLoaded.value || !thresholdsLoaded.value || queryError.value || thresholdsError.value) return;
  if (!queryDirty.value && !thresholdsDirty.value) return;
  if (queryDirty.value) {
    const error = validate();
    if (error) {
      ElMessage.warning(error);
      return;
    }
  }
  saving.value = true;
  const savedParts: string[] = [];
  try {
    if (queryDirty.value) {
      const ids = presets.value.map(item => presetId(item));
      const picked = ids.includes(defaultId.value) ? defaultId.value : ids[0];
      defaultId.value = picked;
      await saveQuerySettings({
        presets: presets.value.map(item => ({ n: Number(item.n), u: item.u })),
        default: picked,
        exclude_ingest: excludeIngest.value
      });
      querySnapshot.value = queryState();
      savedParts.push("快捷时间");
    }
    if (thresholdsDirty.value) {
      await saveThresholdsPayload();
      savedParts.push("异常阈值");
    }
    ElMessage.success(`${savedParts.join("、")}已保存${savedParts.includes("快捷时间") ? "，快捷时间刷新页面后生效" : ""}`);
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "保存配置失败");
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="query-settings">
    <el-card shadow="never">
      <template #header>
        <div class="card-head">
          <span class="panel-title">快捷时间范围</span>
          <span class="panel-hint">最多 4 条，替换全站时间选择器的预设；「自定义」始终保留</span>
        </div>
      </template>
      <el-alert v-if="queryError" type="error" :title="queryError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadQuery">重试</el-button>
        </template>
      </el-alert>
      <template v-if="queryLoaded && !queryError">
      <div class="default-row">
        <span class="preset-label">默认时间范围</span>
        <el-select v-model="defaultId" class="default-select" placeholder="选择默认范围" :disabled="!queryLoaded || !!queryError">
          <el-option
            v-for="item in presets"
            :key="presetId(item)"
            :label="presetLabel(item)"
            :value="presetId(item)"
          />
        </el-select>
        <span class="panel-hint">打开或切换页面时默认选中该范围</span>
      </div>
      <div class="preset-list">
        <div v-for="(item, index) in presets" :key="index" class="preset-row">
          <span class="preset-index">#{{ index + 1 }}</span>
          <span class="preset-label">近</span>
          <el-input-number v-model="item.n" :min="1" :max="999" :step="1" step-strictly controls-position="right" />
          <el-select v-model="item.u" class="preset-unit">
            <el-option v-for="unit in UNIT_OPTIONS" :key="unit.value" :label="unit.label" :value="unit.value" />
          </el-select>
          <el-button text :disabled="index === 0" @click="move(index, -1)">上移</el-button>
          <el-button text :disabled="index === presets.length - 1" @click="move(index, 1)">下移</el-button>
          <el-button text type="danger" :disabled="presets.length <= 1" @click="removePreset(index)">删除</el-button>
        </div>
        <el-button :disabled="presets.length >= 4" @click="addPreset">添加一条</el-button>
      </div>
      </template>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div class="card-head">
          <span class="panel-title">applog 服务端点流量过滤</span>
          <span class="panel-hint">所有访问 applog 服务端点的流量（按目标 IP + 端口识别，端点由部署环境配置）</span>
        </div>
      </template>
      <div class="exclude-row">
        <el-switch v-model="excludeIngest" active-text="排除" inactive-text="计入" />
        <span class="exclude-hint">
          {{ excludeIngest ? "已开启：明细与图表都不包含访问 applog 服务端点的会话，占比按剩余会话重新归一" : "未开启：访问 applog 服务端点的会话计入明细与统计" }}
        </span>
      </div>
    </el-card>

    <el-card shadow="never">
      <template #header>
        <div class="card-head">
          <span class="panel-title">异常中心阈值</span>
          <el-button
            size="small"
            title="同时恢复常用阈值与高级阈值的默认值"
            :disabled="thresholdsLoading || !!thresholdsError || !thresholdsLoaded"
            @click="resetThresholds"
          >恢复默认值</el-button>
        </div>
      </template>
      <el-alert v-if="thresholdsError" type="error" :title="thresholdsError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadThresholds">重试</el-button>
        </template>
      </el-alert>
      <template v-if="thresholdsLoaded && !thresholdsError">
      <div class="th-section-title">常用阈值</div>
      <div class="th-group">
        <span class="th-title">重传</span>
        <span class="th-item">阈值 % <el-input-number v-model="thresholds.retrans_pct" :min="0.1" :max="100" :step="0.5" size="small" /></span>
      </div>
      <div class="th-group">
        <span class="th-title">RTT</span>
        <span class="th-item">缺样本占比 % <el-input-number v-model="thresholds.rtt_missing_pct" :min="1" :max="100" size="small" /></span>
        <span class="th-item">p95 下限 ms <el-input-number v-model="rttMinMs" :min="1" :max="60000" size="small" /></span>
      </div>
      <div class="th-group">
        <span class="th-title">DNS</span>
        <span class="th-item">超时率 % <el-input-number v-model="thresholds.dns_timeout_pct" :min="0.1" :max="100" size="small" /></span>
        <span class="th-item">p95 慢解析 ms <el-input-number v-model="thresholds.dns_p95_ms" :min="1" :max="60000" size="small" /></span>
        <span class="th-item">上游超时率 % <el-input-number v-model="thresholds.upstream_timeout_pct" :min="0.1" :max="100" size="small" /></span>
        <span class="th-item">NXDOMAIN 比例 % <el-input-number v-model="thresholds.nxdomain_pct" :min="0.1" :max="100" size="small" /></span>
      </div>
      <div class="th-group">
        <span class="th-title">TCP</span>
        <span class="th-item">RST 占比 % <el-input-number v-model="thresholds.rst_pct" :min="0.1" :max="100" size="small" /></span>
      </div>

      <div class="advanced-toggle">
        <el-button
          type="primary"
          plain
          :icon="showAdvanced ? ArrowUp : ArrowDown"
          :aria-expanded="showAdvanced"
          @click="showAdvanced = !showAdvanced"
        >
          {{ showAdvanced ? "收起高级阈值" : advancedDirty ? "展开高级阈值（已自定义）" : "展开高级阈值" }}
        </el-button>
        <span class="advanced-hint">采样下限、中位数倍数与配对/QoE 下限</span>
      </div>
      <template v-if="showAdvanced">
        <div class="th-section-title">高级阈值</div>
        <div class="th-group">
          <span class="th-title">重传</span>
          <span class="th-item">中位数倍数 <el-input-number v-model="thresholds.retrans_base_mult" :min="1" :max="20" :step="0.5" size="small" /></span>
        </div>
        <div class="th-group">
          <span class="th-title">RTT</span>
          <span class="th-item">最少流数 <el-input-number v-model="thresholds.rtt_missing_min_flows" :min="1" :max="100000" size="small" /></span>
          <span class="th-item">中位数倍数 <el-input-number v-model="thresholds.rtt_base_mult" :min="1" :max="20" :step="0.5" size="small" /></span>
        </div>
        <div class="th-group">
          <span class="th-title">DNS</span>
          <span class="th-item">最少查询 <el-input-number v-model="thresholds.dns_min_queries" :min="1" :max="1000000" size="small" /></span>
          <span class="th-item">上游最少响应 <el-input-number v-model="thresholds.upstream_min_responses" :min="1" :max="100000" size="small" /></span>
          <span class="th-item">NXDOMAIN 最少次数 <el-input-number v-model="thresholds.nxdomain_min_hits" :min="1" :max="1000000" size="small" /></span>
          <span class="th-item">配对率下限 <el-input-number v-model="thresholds.dns_pairing_min" :min="0.01" :max="1" :step="0.01" size="small" /></span>
          <span class="th-item">NOERROR 下限 <el-input-number v-model="thresholds.dns_noerror_min" :min="0.01" :max="1" :step="0.01" size="small" /></span>
        </div>
      </template>
      <div class="panel-hint">默认值与历史硬编码一致；保存后异常中心下一次查询生效（缓存 30s）。</div>
      </template>
    </el-card>

    <div class="actions">
      <el-button
        type="primary"
        :loading="saving"
        :disabled="queryLoading || thresholdsLoading || !!queryError || !!thresholdsError || (!queryDirty && !thresholdsDirty)"
        @click="save"
      >保存配置</el-button>
      <el-button :disabled="loading" @click="reload">重新加载</el-button>
      <el-tag v-if="queryDirty || thresholdsDirty" type="warning" size="small">有未保存修改</el-tag>
    </div>
  </div>
</template>

<style scoped>
.query-settings {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.card-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
}

.default-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.default-select {
  width: 160px;
}

.preset-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  align-items: flex-start;
}

.preset-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.preset-index {
  width: 24px;
  color: var(--rp-subtle);
  font-size: 12px;
}

.preset-label {
  font-size: 13px;
  color: var(--app-text-secondary);
}

.preset-unit {
  width: 96px;
}

.exclude-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.exclude-hint {
  font-size: 12px;
  color: var(--rp-subtle);
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.th-section-title { margin: 0 0 6px; color: var(--app-text-secondary); font-size: 12px; font-weight: 600; }
.advanced-toggle { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin: 2px 0 8px; }
.advanced-hint { color: var(--app-muted); font-size: 12px; }
.th-group {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.th-title {
  width: 54px;
  color: var(--app-text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.th-item {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: var(--app-muted);
}

.panel-hint {
  color: var(--app-muted);
  font-size: 12px;
}

@media (max-width: 760px) {
  .card-head { align-items: flex-start; flex-direction: column; }
  .default-select { width: 100%; }
  .preset-row { width: 100%; }
  .th-title { width: 100%; }
}
</style>
