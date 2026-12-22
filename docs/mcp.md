# MCP 服务（只读）

applog 提供一个独立的只读 MCP 服务，让支持 Streamable HTTP 的 AI agent 或 MCP 客户端查询流量、DNS、会话、策略事件、设备和画像数据。MCP 不提供写入、删除、管理或导出工具。

## 1. 连接方式

客户端配置因产品而异，通常需要以下信息：

```text
传输方式：Streamable HTTP
URL：      http://<applog 主机>:8080/mcp
请求头：   Authorization: Bearer <MCP token>
```

也可以使用 Compose 暴露的 MCP 直连端口 `http://<主机>:8081/mcp`；两条入口共用相同的鉴权、限流和查询逻辑，并与 applog 主进程共用 `APPLOG_SERVICE_ENDPOINTS` 的服务端点过滤口径。直连端口的主要用途是排障或在 applog 外层网关上单独暴露 MCP。

最小协议测试：

```sh
curl http://127.0.0.1:8080/mcp \
  -H "Authorization: Bearer $APPLOG_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

调用一个工具：

```sh
curl http://127.0.0.1:8080/mcp \
  -H "Authorization: Bearer $APPLOG_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"applog_get_sources","arguments":{}}}'
```

传输为无状态 Streamable HTTP，支持 2024-11-05 至 2026-07-28 的协议版本，返回 JSON 响应。

## 2. 鉴权与令牌

MCP 与后台登录、`/v1/ingest` 使用完全不同的凭证，不能互相复用。支持两类 MCP token：

- **环境变量 Token**：部署时由 `APPLOG_MCP_TOKEN`（或 `APPLOG_MCP_TOKEN_FILE`）提供。管理员可以在后台查看当前值并复制，但服务端不回显哈希；后台的“允许环境变量 token”开关可以决定是否接受它。它不能通过界面轮换，修改环境变量后需要重建容器。
- **数据库 Token**：在“系统管理 → MCP 服务”创建。明文只在创建时显示一次，服务端只保存 SHA-256 哈希和前缀；可以独立启用/禁用、设置过期时间（0 为永不过期，最长 3650 天）和撤销。撤销后不能重新启用。

请求头使用 `Authorization: Bearer <token>`。没有有效凭证返回 401；MCP 被停用、设置或认证后端不可用返回 503。当前版本使用静态 token，不提供 OAuth 2.0/2.1 授权。

任何有效 token 都可以读取全部 sender 的数据；当前没有按 token 限制 sender 或资源范围的能力。为不同调用方创建独立数据库 token，有助于撤销、过期和限流，但不构成数据隔离。

## 3. 浏览器 Origin 与限流

- 带 `Origin` 的浏览器请求只有在白名单中精确匹配 `scheme://host[:port]` 时才放行；默认白名单为空，因此默认拒绝带 Origin 的请求。普通 CLI/agent 请求通常不带 Origin，不受影响。
- `OPTIONS /mcp` 预检不需要鉴权。
- 限流按 token 主体分别计数，默认每分钟 60 次；超限返回 429 并带 `Retry-After`。设为 0 可关闭限流。查询超时、最大跨度、响应预算、并发查询数、工具开关和 Origin 白名单是全局设置，对所有 token 生效。
- 请求体上限为 1 MiB。
- 每次请求都读取生效设置；后台保存后无需重启即可生效。设置读取或校验失败时按失败关闭处理，不回退到无限制配置。

## 4. 工具清单

所有工具只读。`tools/list` 只返回当前启用的工具；后台可以按需关闭工具，但启用 MCP 时至少保留一个工具。

| 工具 | 用途 | 主要参数（完整 schema 以 `tools/list` 为准） |
| --- | --- | --- |
| `applog_search_objects` | 搜索画像对象，得到可用于画像的 key | `q`（必填，≤128 字符）、`kind?`（app/device/domain/peer）、`limit?` |
| `applog_get_sources` | 发送端、存储引擎和能力/采样信息 | `sender?` |
| `applog_get_overview` | 总览 KPI、Top 5 和可选趋势 | 时间、`sender?`、`dev?`、`include_trend?`、`max_points?` |
| `applog_top` | 按维度排行 | 时间、`dim`、`metric`、过滤、`page?`（1–10）、`limit?`（最大 50） |
| `applog_list_sessions` | 会话明细分页 | 时间、sender/设备/对端/域名/应用/协议/端口/flow ID/结束原因/VLAN 等、`cursor?`、`limit?` |
| `applog_list_dns` | DNS 明细分页 | 时间、sender/设备/域名/应用/类型/响应码/方向/状态、`cursor?`、`limit?` |
| `applog_list_traffic` | 策略事件分页 | 时间、sender/设备/目的/flow ID/类型/动作/阶段/模式/策略 ID、`cursor?`、`limit?` |
| `applog_get_profile` | 设备/应用/域名/对端画像 | `kind`、`key`、时间、`sender?`、`sections?`、`max_points?`、`include_geo?` |
| `applog_list_assets` | 设备资产列表 | `sender?`、`search?`、`limit?`（默认 50，最大 200） |

`applog_top` 的 `dim` 为 flow 聚合维度（app/domain/peer/dev），与 Web 端 Top 页面的全量维度不完全相同。带游标的 `applog_list_sessions`、`applog_list_dns`、`applog_list_traffic` 把上一次返回的 `meta.next_cursor` 原样作为 `cursor` 传入，并保持相同的时间和过滤条件；`applog_list_assets` 没有游标，结果达到上限时通过 `meta.truncated` 提示。

## 5. 返回结构

工具结果的 MCP `structuredContent` 使用统一包络：

```json
{
  "data": { "...": "..." },
  "meta": {
    "from": "2026-01-01T00:00:00Z",
    "to": "2026-01-02T00:00:00Z",
    "interval": "hour",
    "sender": "abc",
    "sampled": false,
    "sampling": null,
    "row_count": 20,
    "truncated": false,
    "warnings": [],
    "query_ms": 12
  }
}
```

- `meta` 始终包含 `sampled`、`truncated` 和 `query_ms`；其余字段按工具返回的数据类型出现。
- 时间缺省为最近 24 小时；`from`/`to` 必须合法且 `from` 早于 `to`。
- 单次查询最大跨度默认 7 天；`applog_get_overview` 和 `applog_top` 放宽到 `min(30, 4 × max_span_days)` 天。
- 响应超过当前字节预算（默认 65536 字节）时，工具会按数组减半并设置 `meta.truncated=true`，同时追加 warning；调用方应按提示缩小时间范围或改用分页工具。
- 参数校验失败或查询超出限制以 `isError: true` 的 `CallToolResult` 返回，不会静默回退到全量数据。
- 查询超时默认 10 秒，最大跨度、响应预算、并发查询数和启用工具都可在后台调整。
- 采样数据在 `sampled`/`sampling` 中标识；工具返回的排名和比例仍然是样本口径。

## 6. 后台配置

登录管理员账号后进入“系统管理 → MCP 服务”可以管理：

- MCP 总开关。
- 是否接受环境变量 token。
- 允许的浏览器 Origin。
- 限流（按 token 分别计数），以及全局的查询超时、最大跨度、响应预算和最大并发查询。
- 启用哪些工具。
- 创建、禁用、撤销数据库 token；查看环境 token 当前值并复制（仅 admin）。
- 页内“使用帮助”包含工具说明、连接步骤、两类 token 的区别和可复制的 Agent 提示词。

管理员也可以直接使用 REST API（仅 admin）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/admin/mcp` | 返回生效设置、环境默认值、配置来源、环境 token 状态/当前值、数据库 token 列表、可用工具和端点 |
| PUT | `/api/v1/admin/mcp` | 保存 MCP 运行期设置（`enabled`、`allowed_origins`、`rate_limit_per_min`、`max_span_days`、`query_timeout_seconds`、`max_response_bytes`、`max_concurrent_queries`、`enabled_tools`、`allow_env_token`） |
| DELETE | `/api/v1/admin/mcp` | 删除数据库中的 MCP 覆盖设置，恢复环境变量默认值；数据库 token 不受影响 |
| POST | `/api/v1/admin/mcp/tokens` | 创建数据库 token：`{"name","expires_in_days"}`；明文 token 仅在本次响应返回 |
| PATCH | `/api/v1/admin/mcp/tokens/{id}` | 启用/禁用未撤销的 token |
| DELETE | `/api/v1/admin/mcp/tokens/{id}` | 撤销 token；重复撤销幂等 |

默认值和生效规则：

| 变量/设置 | 默认 | 说明 |
| --- | --- | --- |
| `APPLOG_MCP_TOKEN` 或 `APPLOG_MCP_TOKEN_FILE` | 部署时必填 | 环境 token；文件用于 secret 挂载，环境变量优先 |
| `APPLOG_MCP_ALLOWED_ORIGINS` | 空 | 精确 Origin 白名单 |
| `APPLOG_MCP_RATE_LIMIT_PER_MIN` | 60 | 每 token 每分钟请求数；0 关闭 |
| 查询超时 | 10 秒 | 1–120 秒；后台可覆盖 |
| 最大跨度 | 7 天 | 1–60 天；后台可覆盖 |
| 最大响应字节 | 65536 | 4096–4194304；后台可覆盖 |
| 最大并发查询 | 2 | 1–8；后台可覆盖 |
| 独立连接池 | 2 | `APPLOG_MCP_MAX_CONNS`，部署期设置，后台不可修改 |
| 监听地址 | `:8081` | `APPLOG_MCP_LISTEN`，部署期设置 |

`APPLOG_MCP_DSN` 可以指向只读数据库角色；未设置时回退到 `APPLOG_DSN`。MCP 不执行迁移、管理员初始化或维护任务。

## 7. 部署与排障

相关环境变量、Compose 服务和端口说明见[部署指南](../deploy/README.md)。应用入口的 `/healthz` 会带上 `mcp.ok`，`/healthz/mcp` 单独探测 MCP 后端：

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/healthz/mcp
```

常见错误：

| 状态 | 排查 |
| --- | --- |
| 401 | token 是否有效、过期、被禁用或已撤销；环境 token 开关是否关闭 |
| 403 | 浏览器 `Origin` 是否在精确白名单中 |
| 429 | 该 token 是否触发每分钟限流 |
| 503 | MCP 是否启用、MCP 后端是否健康、数据库/设置是否可用 |
| 200 但工具返回 `isError` | 检查时间范围、过滤条件、跨度或参数格式 |

MCP 服务只提供只读查询；页面、REST API 和管理后台中的写入/管理能力不会通过 MCP 暴露。需要 HTTPS 或 OAuth 的外部部署应由外层网关处理 TLS；当前版本本身不实现 OAuth。
