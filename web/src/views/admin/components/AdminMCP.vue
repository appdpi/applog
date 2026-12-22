<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  createMCPToken,
  getMCPAdmin,
  resetMCPAdmin,
  revokeMCPToken,
  saveMCPAdmin,
  updateMCPToken,
  type MCPAdminResponse,
  type MCPRuntimeSettings,
  type MCPToken
} from "@/api/admin";
import { formatTimestamp } from "@/utils/time";

defineOptions({ name: "AdminMCP" });

const TOOL_META: Record<string, { label: string; description: string }> = {
  applog_search_objects: {
    label: "搜索对象",
    description: "把应用/设备/域名/对端输入解析为画像 key"
  },
  applog_get_sources: {
    label: "数据源状态",
    description: "列出 sender、引擎与最近入库时间"
  },
  applog_get_overview: {
    label: "总览",
    description: "KPI、Top 5 与可选趋势"
  },
  applog_top: {
    label: "Top 排名",
    description: "按应用/域名/对端/设备聚合 flow"
  },
  applog_list_sessions: {
    label: "会话明细",
    description: "会话过滤与游标分页"
  },
  applog_list_dns: {
    label: "DNS 明细",
    description: "DNS 查询/应答过滤与游标分页"
  },
  applog_list_traffic: {
    label: "策略事件",
    description: "traffic 策略命中/拒绝明细"
  },
  applog_get_profile: {
    label: "对象画像",
    description: "设备/应用/域名/对端的画像区块"
  },
  applog_list_assets: {
    label: "设备资产",
    description: "IP/主机名/MAC/在线与流量快照"
  }
};

const FALLBACK_SETTINGS: MCPRuntimeSettings = {
  enabled: true,
  allowed_origins: [],
  rate_limit_per_min: 60,
  max_span_days: 7,
  query_timeout_seconds: 10,
  max_response_bytes: 65536,
  max_concurrent_queries: 2,
  enabled_tools: Object.keys(TOOL_META),
  allow_env_token: true
};

const loading = ref(false);
const saving = ref(false);
const resetting = ref(false);
const loaded = ref(false);
const error = ref("");

const form = reactive<MCPRuntimeSettings>({
  ...FALLBACK_SETTINGS,
  allowed_origins: [],
  enabled_tools: [...FALLBACK_SETTINGS.enabled_tools]
});
const originsText = ref("");
const availableTools = ref<string[]>(Object.keys(TOOL_META));
const tokens = ref<MCPToken[]>([]);
const envTokenConfigured = ref(false);
const envToken = ref("");
const envTokenCopied = ref(false);
const endpoint = ref("/mcp");
const helpVisible = ref(false);
const promptCopied = ref(false);
const snapshot = ref("");

const createdSecret = ref("");
const newTokenName = ref("");
const newTokenExpiresDays = ref(0);
const creatingToken = ref(false);
const tokenActionId = ref<number | null>(null);

function cloneSettings(src: MCPRuntimeSettings): MCPRuntimeSettings {
  return {
    ...src,
    allowed_origins: [...(src.allowed_origins ?? [])],
    enabled_tools: [...(src.enabled_tools ?? [])]
  };
}

function parsedOrigins(): string[] {
  const out: string[] = [];
  for (const part of originsText.value.split(/[\n,]+/)) {
    const value = part.trim();
    if (value && !out.includes(value)) out.push(value);
  }
  return out;
}

function formPayload(): MCPRuntimeSettings {
  const known = availableTools.value.length ? availableTools.value : Object.keys(TOOL_META);
  return {
    enabled: form.enabled,
    allowed_origins: parsedOrigins(),
    rate_limit_per_min: Number(form.rate_limit_per_min),
    max_span_days: Number(form.max_span_days),
    query_timeout_seconds: Number(form.query_timeout_seconds),
    max_response_bytes: Number(form.max_response_bytes),
    max_concurrent_queries: Number(form.max_concurrent_queries),
    enabled_tools: known.filter(name => form.enabled_tools.includes(name)),
    allow_env_token: form.allow_env_token
  };
}

function serializeForm(): string {
  return JSON.stringify(formPayload());
}

function fillForm(settings: MCPRuntimeSettings) {
  const next = cloneSettings(settings);
  form.enabled = next.enabled;
  form.allowed_origins = [...next.allowed_origins];
  form.rate_limit_per_min = next.rate_limit_per_min;
  form.max_span_days = next.max_span_days;
  form.query_timeout_seconds = next.query_timeout_seconds;
  form.max_response_bytes = next.max_response_bytes;
  form.max_concurrent_queries = next.max_concurrent_queries;
  form.enabled_tools = [...next.enabled_tools];
  form.allow_env_token = next.allow_env_token;
  originsText.value = next.allowed_origins.join("\n");
  snapshot.value = serializeForm();
}

function applySnapshot(res: MCPAdminResponse, replaceForm: boolean) {
  availableTools.value = res.available_tools?.length
    ? [...res.available_tools]
    : Object.keys(TOOL_META);
  tokens.value = res.tokens ? [...res.tokens] : [];
  envTokenConfigured.value = Boolean(res.env_token_configured);
  envToken.value = res.env_token ?? "";
  endpoint.value = res.endpoint || "/mcp";
  if (replaceForm) {
    fillForm(res.settings ?? FALLBACK_SETTINGS);
    loaded.value = true;
  }
}

const dirty = computed(() => loaded.value && serializeForm() !== snapshot.value);
const endpointUrl = computed(() => {
  const path = endpoint.value || "/mcp";
  if (typeof window === "undefined") return path;
  return `${window.location.origin}${path}`;
});
const toolList = computed(() => {
  const names = availableTools.value.length ? availableTools.value : Object.keys(TOOL_META);
  return names.map(name => ({
    name,
    ...(TOOL_META[name] ?? { label: name, description: "" })
  }));
});
const helpPrompt = computed(() => {
  const token = envToken.value || "<MCP_TOKEN>";
  const tools = toolList.value
    .map(tool => `- ${tool.name}（${tool.label}）：${tool.description}`)
    .join("\n");
  return `你正在连接 applog 的只读 MCP 服务，用于查询内网流量日志。请不要尝试写入、删除或修改数据。

连接信息：
- 端点：${endpointUrl.value}
- 传输：Streamable HTTP
- 鉴权：Authorization: Bearer ${token}

可用工具：
${tools}

工作方式：
1. 首次连接先调用 tools/list 确认工具和参数，再按需调用 tools/call。
2. 先调用 applog_get_sources 确认 sender、存储引擎和最近入库时间；用 applog_search_objects 把应用、设备、域名或对端名称解析为画像 key。
3. 概览与排名用 applog_get_overview / applog_top；会话用 applog_list_sessions；DNS 用 applog_list_dns；策略事件用 applog_list_traffic；设备资产用 applog_list_assets；对象画像用 applog_get_profile。
4. 查询尽量带上 sender 和较小的时间范围；注意后台配置的最大跨度、超时、响应预算、并发与限流。若返回结果被截断或参数报错，请缩小范围或减少 limit。
5. 回答时说明查询时间范围、sender、筛选条件以及是否经过采样或截断；不要编造未返回的数据。
6. 该服务只读，不能写库、导出文件、管理用户或修改设置。`;
});

async function copyEnvToken() {
  if (!envToken.value) return;
  try {
    await navigator.clipboard.writeText(envToken.value);
    envTokenCopied.value = true;
    ElMessage.success("环境变量 Token 已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择 Token 文本复制");
  }
}

async function copyHelpPrompt() {
  try {
    await navigator.clipboard.writeText(helpPrompt.value);
    promptCopied.value = true;
    ElMessage.success("Agent 提示词已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择提示词文本复制");
  }
}

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const res = await getMCPAdmin();
    applySnapshot(res, true);
  } catch (err) {
    loaded.value = false;
    error.value = err instanceof Error ? err.message : "读取 MCP 设置失败";
    tokens.value = [];
  } finally {
    loading.value = false;
  }
}

async function reload() {
  if (dirty.value) {
    try {
      await ElMessageBox.confirm("重新加载会放弃尚未保存的修改，确定继续？", "重新加载", {
        type: "warning",
        confirmButtonText: "放弃修改",
        cancelButtonText: "取消"
      });
    } catch {
      return;
    }
  }
  createdSecret.value = "";
  await load();
}

async function save() {
  if (!loaded.value || error.value) return;
  const payload = formPayload();
  if (payload.enabled && payload.enabled_tools.length === 0) {
    ElMessage.warning("启用 MCP 时至少保留一个工具，或先关闭 MCP");
    return;
  }
  saving.value = true;
  try {
    const res = await saveMCPAdmin(payload);
    applySnapshot(res, true);
    ElMessage.success("MCP 设置已保存并立即生效");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "保存 MCP 设置失败");
  } finally {
    saving.value = false;
  }
}

async function resetDefaults() {
  if (!loaded.value) return;
  try {
    await ElMessageBox.confirm(
      "恢复环境变量默认值会删除后台保存的 MCP 设置覆盖；数据库 Token 不受影响。确定继续？",
      "恢复环境默认",
      { type: "warning", confirmButtonText: "恢复默认", cancelButtonText: "取消" }
    );
  } catch {
    return;
  }
  resetting.value = true;
  try {
    const res = await resetMCPAdmin();
    applySnapshot(res, true);
    ElMessage.success("已恢复环境变量默认设置");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "恢复默认失败");
  } finally {
    resetting.value = false;
  }
}

function tokenStatusLabel(status: string): string {
  return (
    { active: "有效", disabled: "已禁用", expired: "已过期", revoked: "已撤销" } as Record<string, string>
  )[status] ?? status;
}

function tokenStatusType(status: string): "success" | "warning" | "info" | "danger" {
  if (status === "active") return "success";
  if (status === "disabled") return "warning";
  if (status === "revoked") return "danger";
  return "info";
}

function replaceToken(token: MCPToken) {
  tokens.value = tokens.value.map(item => (item.id === token.id ? token : item));
}

async function submitCreateToken() {
  const name = newTokenName.value.trim();
  if (!name) {
    ElMessage.warning("请输入 Token 名称");
    return;
  }
  const days = Number(newTokenExpiresDays.value);
  if (!Number.isInteger(days) || days < 0 || days > 3650) {
    ElMessage.warning("有效期需为 0–3650 天（0 表示永不过期）");
    return;
  }
  creatingToken.value = true;
  try {
    const res = await createMCPToken({ name, expires_in_days: days });
    tokens.value = [res.token, ...tokens.value];
    createdSecret.value = res.secret;
    newTokenName.value = "";
    newTokenExpiresDays.value = 0;
    ElMessage.success("MCP Token 已创建，明文只显示一次");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建 MCP Token 失败");
  } finally {
    creatingToken.value = false;
  }
}

async function copySecret() {
  if (!createdSecret.value) return;
  try {
    await navigator.clipboard.writeText(createdSecret.value);
    ElMessage.success("Token 已复制");
  } catch {
    ElMessage.error("复制失败，请手动选择 Token 文本复制");
  }
}

function clearSecret() {
  createdSecret.value = "";
}

async function toggleToken(row: MCPToken, enabled: boolean) {
  tokenActionId.value = row.id;
  try {
    const res = await updateMCPToken(row.id, { enabled });
    replaceToken(res.token);
    ElMessage.success(enabled ? "MCP Token 已启用" : "MCP Token 已禁用");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "更新 MCP Token 失败");
  } finally {
    tokenActionId.value = null;
  }
}

async function revokeToken(row: MCPToken) {
  try {
    await ElMessageBox.confirm(
      `撤销 MCP Token「${row.name}」后将立即失效，且不能重新启用。确定撤销？`,
      "撤销 MCP Token",
      {
        type: "warning",
        confirmButtonText: "撤销",
        cancelButtonText: "取消",
        confirmButtonClass: "el-button--danger"
      }
    );
  } catch {
    return;
  }
  tokenActionId.value = row.id;
  try {
    const res = await revokeMCPToken(row.id);
    replaceToken(res.token);
    ElMessage.success("MCP Token 已撤销");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "撤销 MCP Token 失败");
  } finally {
    tokenActionId.value = null;
  }
}

onMounted(load);
</script>

<template>
  <div class="mcp-admin">
    <div class="toolbar">
      <div class="hint">
        只读 MCP 服务通过 HTTP `/mcp` 提供（默认由 applog 8080 反向代理）；后台设置保存后立即生效，无需重启 MCP。
      </div>
    </div>

    <el-alert v-if="error" type="error" :title="error" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="load">重新加载</el-button>
      </template>
    </el-alert>

    <template v-if="loaded">
      <div class="token-policy">
        <div class="token-policy__title">
          <span>MCP 端点：<code>{{ endpointUrl }}</code></span>
          <el-button size="small" @click="helpVisible = true">使用帮助</el-button>
        </div>
        <div>
          当前环境变量 Token：
          <template v-if="envTokenConfigured">
            <code class="env-token">{{ envToken || "（服务端未返回）" }}</code>
            <el-button
              v-if="envToken"
              link
              type="primary"
              size="small"
              @click="copyEnvToken"
            >{{ envTokenCopied ? "已复制" : "复制" }}</el-button>
          </template>
          <template v-else>未配置</template>
        </div>
        <div>环境变量 Token 由部署环境提供、不能在后台轮换；是否接受它由下方开关控制，数据库 Token 独立生效。</div>
        <div>只读服务；listen / DSN / 数据库连接数仍由部署环境决定。</div>
      </div>

      <el-card shadow="never" class="config-card">
        <template #header>
          <div class="card-head">
            <span>访问控制</span>
            <span class="hint">未保存修改会一直保留，保存后所有改动同时生效</span>
          </div>
        </template>
        <el-form label-position="left" label-width="150px" class="form-grid">
          <el-form-item label="启用 MCP">
            <el-switch v-model="form.enabled" />
            <span class="field-hint">
              关闭后 /mcp 返回 503；容器保持 healthy，/healthz 仍可用。
            </span>
          </el-form-item>
          <el-form-item label="允许环境变量 Token">
            <el-switch v-model="form.allow_env_token" />
            <span class="field-hint">
              关闭后 APPLOG_MCP_TOKEN 不再被接受，仅数据库 Token 可用。
            </span>
          </el-form-item>
          <el-form-item label="每分钟请求上限">
            <el-input-number
              v-model="form.rate_limit_per_min"
              :min="0"
              :max="100000"
              :step="1"
              controls-position="right"
            />
            <span class="field-hint">0 表示关闭限流；按 Token 分别计数。</span>
          </el-form-item>
          <el-form-item label="Origin 白名单" class="full-row">
            <el-input
              v-model="originsText"
              type="textarea"
              :autosize="{ minRows: 3, maxRows: 6 }"
              placeholder="https://your.domain.com&#10;http://127.0.0.1:3000"
            />
            <div class="field-hint">
              每行一个或逗号分隔，精确匹配 scheme://host[:port]，不支持路径和通配符；
              留空拒绝所有带 Origin 的浏览器请求（非浏览器 MCP 客户端不受影响）。
            </div>
          </el-form-item>
        </el-form>
      </el-card>

      <el-card shadow="never" class="config-card">
        <template #header>
          <div class="card-head">
            <span>查询护栏</span>
            <span class="hint">约束单次工具调用的时间跨度、耗时、响应和并发</span>
          </div>
        </template>
        <el-form label-position="left" label-width="150px" class="form-grid">
          <el-form-item label="最大时间跨度（天）">
            <el-input-number
              v-model="form.max_span_days"
              :min="1"
              :max="60"
              :step="1"
              controls-position="right"
            />
            <span class="field-hint">
              列表/画像使用该上限；总览和 Top 放宽为 min(30, 4×此值) 天。
            </span>
          </el-form-item>
          <el-form-item label="单次查询超时（秒）">
            <el-input-number
              v-model="form.query_timeout_seconds"
              :min="1"
              :max="120"
              :step="1"
              controls-position="right"
            />
          </el-form-item>
          <el-form-item label="响应上限（字节）">
            <el-input-number
              v-model="form.max_response_bytes"
              :min="4096"
              :max="4194304"
              :step="1024"
              controls-position="right"
            />
            <span class="field-hint">超限时工具包络按数组裁剪并标记 meta.truncated。</span>
          </el-form-item>
          <el-form-item label="工具并发上限">
            <el-input-number
              v-model="form.max_concurrent_queries"
              :min="1"
              :max="8"
              :step="1"
              controls-position="right"
            />
          </el-form-item>
        </el-form>
      </el-card>

      <el-card shadow="never" class="config-card">
        <template #header>
          <div class="card-head">
            <span>工具开关</span>
            <span class="hint">
              禁用后 tools/list 不返回该工具，tools/call 也会被拒绝；启用 MCP 时至少保留一个工具。
            </span>
          </div>
        </template>
        <el-checkbox-group v-model="form.enabled_tools" class="tool-grid">
          <el-checkbox v-for="tool in toolList" :key="tool.name" :value="tool.name" class="tool-check">
            <span class="tool-line">
              <strong>{{ tool.label }}</strong>
              <code>{{ tool.name }}</code>
            </span>
            <span class="tool-desc">{{ tool.description }}</span>
          </el-checkbox>
        </el-checkbox-group>
      </el-card>

      <el-card shadow="never" class="config-card">
        <template #header>
          <div class="card-head">
            <span>数据库 Token</span>
            <span class="hint">仅 admin 可管理；服务端只保存 SHA-256 哈希和前缀</span>
          </div>
        </template>
        <div class="token-create">
          <div class="token-field token-field--name">
            <span class="field-label">Token 名称</span>
            <el-input
              v-model="newTokenName"
              placeholder="例如 ops-agent"
              maxlength="64"
              clearable
              class="token-name"
            />
          </div>
          <div class="token-field token-field--expiry">
            <span class="field-label">有效期（天，0 = 永不过期）</span>
            <el-input-number
              v-model="newTokenExpiresDays"
              :min="0"
              :max="3650"
              :step="1"
              controls-position="right"
            />
          </div>
          <el-button type="primary" :loading="creatingToken" @click="submitCreateToken">
            创建 Token
          </el-button>
        </div>
        <div class="field-hint token-tip">
          创建后明文只显示一次；离开页面或重新加载后无法再查看。撤销会立即让 Token 失效且不可恢复。
        </div>

        <el-alert
          v-if="createdSecret"
          type="warning"
          :closable="false"
          show-icon
          title="新 MCP Token 明文（仅显示一次，请立即复制保存）"
          class="secret-alert"
        >
          <div class="secret-row">
            <code class="secret">{{ createdSecret }}</code>
            <el-button @click="copySecret">复制</el-button>
            <el-button @click="clearSecret">我已保存</el-button>
          </div>
        </el-alert>

        <el-table
          :data="tokens"
          size="small"
          empty-text="暂无数据库 Token"
          class="token-table"
        >
          <el-table-column prop="name" label="名称" min-width="140" show-overflow-tooltip />
          <el-table-column label="前缀" min-width="190">
            <template #default="{ row }">
              <code>{{ row.prefix }}…</code>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="96">
            <template #default="{ row }">
              <el-tag :type="tokenStatusType(row.status)" size="small">
                {{ tokenStatusLabel(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="created_by" label="创建人" width="110" />
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="过期时间" width="180">
            <template #default="{ row }">
              {{ row.expires_at ? formatTimestamp(row.expires_at) : "永不过期" }}
            </template>
          </el-table-column>
          <el-table-column label="操作" width="140" fixed="right">
            <template #default="{ row }">
              <template v-if="row.status !== 'revoked'">
                <el-button
                  v-if="row.status === 'active'"
                  link
                  type="warning"
                  :loading="tokenActionId === row.id"
                  @click="toggleToken(row, false)"
                >
                  禁用
                </el-button>
                <el-button
                  v-else-if="row.status === 'disabled'"
                  link
                  type="primary"
                  :loading="tokenActionId === row.id"
                  @click="toggleToken(row, true)"
                >
                  启用
                </el-button>
                <el-button
                  link
                  type="danger"
                  :loading="tokenActionId === row.id"
                  @click="revokeToken(row)"
                >
                  撤销
                </el-button>
              </template>
              <span v-else class="field-hint">
                已撤销{{ row.revoked_at ? " · " + formatTimestamp(row.revoked_at) : "" }}
              </span>
            </template>
          </el-table-column>
        </el-table>
      </el-card>
    </template>

    <div class="toolbar-actions mcp-page-actions">
      <el-button :loading="loading" @click="reload">重新加载</el-button>
      <el-button :loading="resetting" :disabled="!loaded" @click="resetDefaults">
        恢复环境默认
      </el-button>
      <el-button
        type="primary"
        :loading="saving"
        :disabled="!loaded || !dirty"
        @click="save"
      >
        保存设置
      </el-button>
    </div>

    <el-dialog
      v-model="helpVisible"
      title="MCP 服务使用帮助"
      width="min(860px, calc(100vw - 24px))"
      append-to-body
      class="mcp-help-dialog"
    >
      <div class="mcp-help">
        <h4>这是什么</h4>
        <p>
          applog 的只读 MCP（Model Context Protocol）服务把内网流量日志的查询能力暴露给 AI agent。
          agent 通过 Streamable HTTP 连接后，可以按工具参数查询数据源、概览、Top 排名、会话、DNS、策略事件、
          设备资产与对象画像。服务是只读的：不提供写库、删除、导出文件、用户管理、修改设置或任意 SQL。
        </p>

        <h4>连接信息</h4>
        <ul>
          <li>端点：<code>{{ endpointUrl }}</code>（经 applog 主进程的 <code>/mcp</code> 反向代理）。</li>
          <li>直连（可选）：同主机 8081 端口的 <code>/mcp</code>，与代理共用鉴权/限流/审计。</li>
          <li>传输：Streamable HTTP；请求头 <code>Authorization: Bearer &lt;token&gt;</code>，并带上
            <code>Accept: application/json, text/event-stream</code> 与 <code>Content-Type: application/json</code>。</li>
          <li>支持 2024-11-05 至 2026-07-28 协议版本；后台停用 MCP、Token 无效或设置读取失败时会返回 503/401。</li>
        </ul>

        <h4>能提供什么</h4>
        <ul>
          <li v-for="tool in toolList" :key="tool.name">
            <strong>{{ tool.label }}</strong> <code>{{ tool.name }}</code>：{{ tool.description }}
          </li>
        </ul>
        <p>
          所有工具只读，查询受「查询护栏」中的最大时间跨度、单次超时、响应字节预算、并发与每 Token 限流约束；
          超过预算时可能被裁剪并标记 <code>meta.truncated</code>，请缩小时间范围或减少 limit。
          当前版本不支持按 Token 限制 sender 数据范围（P2）。
        </p>

        <h4>怎么使用</h4>
        <ol>
          <li><strong>准备 Token：</strong>可使用上方展示的环境变量 Token，或在本页「数据库 Token」中创建独立 Token。</li>
          <li><strong>配置 agent：</strong>在 agent 服务中添加一个 MCP server，URL 填上面的端点，传输选 Streamable HTTP，
            并配置 <code>Authorization: Bearer &lt;token&gt;</code> 请求头。</li>
          <li><strong>先发现再调用：</strong>连接后先调用 <code>tools/list</code>，再用 <code>tools/call</code> 调用所需的只读工具。</li>
          <li><strong>浏览器访问时：</strong>需要把页面 Origin（例如 <code>http://host:8080</code>）加入「Origin 白名单」；
            非浏览器的 agent/CLI 通常不发送 Origin。</li>
        </ol>

        <h4>环境变量 Token 与数据库 Token 有什么区别</h4>
        <ul>
          <li>
            <strong>环境变量 Token</strong>：由部署环境 <code>APPLOG_MCP_TOKEN</code>（或 <code>APPLOG_MCP_TOKEN_FILE</code>）
            提供，启动时读取；不保存在数据库，不能在后台轮换；修改它需要修改部署环境并重启 MCP。
            「允许环境变量 Token」关闭后它会立即被拒绝；它适合作为部署期引导/共享凭证，审计中记为
            <code>token_source=env</code>。
          </li>
          <li>
            <strong>数据库 Token</strong>：在后台临时签发并保存在数据库中的独立凭证，服务端只保存 SHA-256 哈希和前缀，
            明文只在创建成功的弹窗中显示一次。它可以命名、设置有效期、启用/禁用、撤销，且撤销不可恢复；
            修改/撤销立即生效，无需重启 MCP。每个 Token 独立计算限流，审计中记录 <code>token_id</code>/<code>token_source=db</code>，
            适合给不同 agent、人员或环境分别发放和回收。
          </li>
          <li>
            两种 Token 当前拥有相同的只读工具权限；差异主要在来源、轮换方式和按 Token 隔离的限流/审计。
            推荐给每个 agent 使用独立的数据库 Token；如果误把 Token 放进共享文档，可立即禁用或撤销。
          </li>
        </ul>

        <h4>数据库 Token 是干什么的</h4>
        <p>
          数据库 Token 不是数据库账号，也不能用来登录后台或访问 PostgreSQL；它只是 applog 签发的一把 MCP 访问钥匙。
          它解决的是「多个 agent/多个人如何各自连接、分别回收、分别限流和审计」的问题：
        </p>
        <ul>
          <li><strong>创建：</strong>填写名称与有效期（0 天=永不过期），保存后立即复制明文；离开弹窗后无法再次查看。</li>
          <li><strong>使用：</strong>把明文放进 <code>Authorization: Bearer &lt;token&gt;</code>，与配置环境变量 Token 一样使用。</li>
          <li><strong>生命周期：</strong>有效 →（可选）禁用 ↔ 启用 → 过期/撤销。撤销是软删除记录，保留审计追踪且不能重新启用。</li>
          <li><strong>边界：</strong>不提供写操作、导出、管理功能；不按 Token 限制 sender 数据范围；不受「允许环境变量 Token」开关影响。</li>
        </ul>

        <h4>Agent 提示词（可复制）</h4>
        <p v-if="envToken">
          下面的提示词已使用当前环境变量 Token；如改用数据库 Token，请替换 <code>Authorization</code> 的值。
        </p>
        <p v-else>
          下面的提示词使用 <code>&lt;MCP_TOKEN&gt;</code> 占位符，请替换为环境变量 Token 或数据库 Token。
        </p>
        <div class="help-prompt-head">
          <strong>推荐提示词</strong>
          <el-button @click="copyHelpPrompt">{{ promptCopied ? "已复制" : "复制提示词" }}</el-button>
        </div>
        <pre class="help-prompt">{{ helpPrompt }}</pre>

        <h4>常见状态与排查</h4>
        <ul>
          <li><code>401</code>：Token 格式/值无效或已过期、已撤销；<code>403</code>：浏览器 Origin 不在白名单。</li>
          <li><code>429</code>：超过该 Token 的每分钟限流；<code>502</code>：MCP 后端不可用；<code>503</code>：MCP 已停用或设置/认证读取失败。</li>
          <li>每次调用后可在「工具开关」中确认该工具未被禁用；后台保存设置后立即生效。</li>
        </ul>
      </div>
      <template #footer>
        <el-button @click="helpVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.mcp-admin {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.toolbar,
.card-head,
.toolbar-actions,
.meta-line,
.token-create,
.secret-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.toolbar,
.card-head {
  justify-content: space-between;
}
.mcp-page-actions {
  justify-content: flex-start;
}
.hint,
.field-hint,
.tool-desc {
  color: var(--app-muted);
  font-size: 12px;
  line-height: 1.5;
}
.field-hint {
  margin-left: 8px;
}
.token-policy {
  margin: 0;
  padding: 10px 12px;
  color: var(--app-text-secondary);
  font-size: 12px;
  line-height: 1.7;
  background: var(--rp-hl-low);
  border: 1px solid var(--rp-line);
  border-radius: 8px;
}
.token-policy__title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 2px;
  color: var(--app-title);
  font-size: 13px;
  font-weight: 600;
}
.token-policy code {
  padding: 1px 4px;
  color: var(--app-text);
  background: var(--rp-surface);
  border-radius: 4px;
  font-family: var(--app-font-mono, monospace);
}
.env-token {
  display: inline-block;
  max-width: 100%;
  overflow-wrap: anywhere;
  word-break: break-all;
}
.mcp-help {
  max-height: 68vh;
  padding-right: 6px;
  overflow-y: auto;
  color: var(--app-text-secondary);
  font-size: 12px;
  line-height: 1.7;
}
.mcp-help h4 {
  margin: 14px 0 6px;
  color: var(--app-title);
  font-size: 13px;
  font-weight: 600;
}
.mcp-help h4:first-child { margin-top: 0; }
.mcp-help p { margin: 0 0 8px; }
.mcp-help ul,
.mcp-help ol { margin: 0 0 8px; padding-left: 18px; }
.mcp-help li { margin-bottom: 4px; }
.mcp-help code {
  padding: 1px 4px;
  color: var(--app-text);
  background: var(--rp-hl-low);
  border-radius: 4px;
  font-family: var(--app-font-mono, monospace);
}
.help-prompt-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin: 8px 0 6px;
}
.help-prompt {
  margin: 0 0 10px;
  padding: 10px 12px;
  color: var(--app-text);
  font-family: var(--app-font-mono, monospace);
  font-size: 11.5px;
  line-height: 1.65;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  background: var(--rp-hl-low);
  border: 1px solid var(--rp-line);
  border-radius: 8px;
}
.meta-line {
  margin-top: 4px;
  font-size: 12px;
  color: var(--app-muted);
}
.config-card :deep(.el-card__body) {
  padding: 16px 20px;
}
.form-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 0 20px;
}
.form-grid :deep(.el-form-item) {
  margin-bottom: 14px;
}
.form-grid :deep(.full-row) {
  grid-column: 1 / -1;
}
.form-grid :deep(.el-form-item__content) {
  flex-wrap: wrap;
}
.tool-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 8px 16px;
}
.tool-check {
  height: auto;
  margin-right: 0;
  padding: 6px 0;
  align-items: flex-start;
  white-space: normal;
}
.tool-check :deep(.el-checkbox__label) {
  display: flex;
  flex-direction: column;
  gap: 2px;
  white-space: normal;
  line-height: 1.4;
}
.tool-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}
.tool-line strong {
  color: var(--app-title);
}
.tool-line code,
.token-table code {
  font-size: 11px;
  color: var(--app-muted);
}
.tool-desc {
  font-size: 11px;
}
.token-create {
  margin-bottom: 6px;
  align-items: flex-end;
}
.token-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.field-label {
  color: var(--app-text-secondary);
  font-size: 12px;
  font-weight: 600;
}
.token-name {
  width: 240px;
}
.token-tip {
  margin-left: 0;
  margin-bottom: 10px;
}
.secret-alert {
  margin: 10px 0;
}
.secret-row code.secret {
  flex: 1 1 320px;
  padding: 6px 8px;
  overflow-wrap: anywhere;
  background: var(--el-fill-color-light);
  border-radius: 4px;
  font-size: 12px;
}
.token-table {
  margin-top: 8px;
}
</style>
