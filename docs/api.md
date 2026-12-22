# HTTP API

applog 提供三类 HTTP 入口：

- `POST /v1/ingest`：采集端上报日志。
- `/api/v1/*`：登录后的查询、导出、报表和后台管理接口。
- `/mcp`：只读 MCP 服务；客户端接入、工具和完整鉴权说明见 [MCP 服务](mcp.md)。

默认地址为 `http://<host>:8080`。本文中的参数如果省略 `from`/`to`，默认取最近 24 小时；时间可以是 RFC3339 或 epoch 秒，统一按 UTC 处理。

## 1. 通用约定

- 除登录接口、`GET /api/v1/query-settings`、健康检查和 `/metrics` 外，`/api/v1/*` 需要请求头 `Authorization: Bearer <登录令牌>`。
- 角色：`admin` 可访问全部功能；`data_admin` 只能访问存储与保留相关的后台接口；`viewer` 只能查询和导出。
- 请求与响应默认为 JSON。错误响应形如 `{"error":"说明"}`，HTTP 状态码表示错误类别（400 参数错误、401 未登录、403 无权限、404 不存在、409 冲突、429 限流、503 依赖不可用）。
- 查询接口中的 `sender`、`dev`、`from`、`to` 等过滤条件由服务端执行，不需要客户端先拉全量数据。
- 缺失字段与 0 不同：接口在缺失时返回 `null` 或省略字段，不会补 0。`sampled`、`sampling`、`warnings` 用于提示采样与数据质量。
- 列表接口的游标 `next_cursor` 是不透明字符串，下一页原样传入即可。

## 2. 认证与用户

### POST `/api/v1/auth/login`

请求 `{"username":"admin","password":"..."}`；成功返回登录 token 和用户信息：

```json
{"token":"...","expires_at":"2026-01-01T00:00:00Z","user":{"username":"admin","role":"admin"}}
```

### GET `/api/v1/auth/me`

返回当前用户 `{"username":"...","role":"..."}`。

### POST `/api/v1/auth/password`

请求 `{"old_password":"...","new_password":"..."}`，只修改当前 token 对应用户的密码。

### 用户管理（仅 admin）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/users` | 用户列表，不返回密码哈希 |
| POST | `/api/v1/users` | 创建用户：`{"username","password","role"}` |
| PATCH | `/api/v1/users/{username}` | 修改角色、禁用状态或密码，字段可选 |
| DELETE | `/api/v1/users/{username}` | 删除用户，保留审计日志 |

至少保留一个有效管理员；不能删除或禁用当前登录账号。用户被删除或禁用后，已签发的登录 token 立即失效。首个管理员由部署环境变量 `APPLOG_ADMIN_USER` / `APPLOG_ADMIN_PASSWORD` 在首次启动时创建，之后修改环境变量不会重置已有密码。

## 3. 采集上报

### POST `/v1/ingest`

请求头：

```text
Content-Type: application/x-ndjson
Content-Encoding: gzip        # 可选
Authorization: Bearer <令牌>
```

每行一个 JSON 记录。响应示例：

```json
{"accepted":8,"duplicates":0,"rejected":0,"expired":0,"batch_id":12}
```

- 只有数据库事务提交成功后才返回 200；数据库失败返回 5xx，采集端应保留 spool 并重试。
- 幂等键为 `(sender, boot, t, seq)`；快照记录额外带 `kind`。重复投递返回 200，`duplicates` 增加，不重复计数。
- 解析失败的行进入死信表；超过保留期的行计为 `expired`；它们不会阻塞同批其他行。
- 日志类型包括 `meta`、`ip`、`app`、`domain`、`peer`、`dns`、`flow`、`traffic`。字段定义以采集端契约和[架构与实现](architecture.md)为准。

令牌模式：

- **兼容模式（默认）**：全局令牌有值时，已配置独立令牌的发送端必须携带匹配令牌；未配置独立令牌的发送端可使用全局令牌。全局令牌为空时不校验令牌，仅适用于开发环境。
- **严格模式**：只接受发送端独立令牌；未配置令牌的发送端一律拒绝，全局令牌不作为兜底。
- 全局令牌由部署环境变量 `APPLOG_INGEST_TOKEN` 配置，修改后需要重启；后台可以查看和复制当前值，不能在线编辑。
- 独立令牌与 sender 绑定，生成和轮换接口见“发送端与令牌”。

## 4. 查询接口

### 4.1 接口一览

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/v1/overview` | 总览 KPI、趋势与 Top |
| GET | `/api/v1/top` | 按不同维度和指标的流量排行 |
| GET | `/api/v1/search` | 搜索应用、设备、域名、对端 |
| GET | `/api/v1/profile` | 设备/应用/域名/对端画像 |
| GET | `/api/v1/sessions` | 会话明细分页 |
| GET | `/api/v1/sessions/structure` | 会话时长、大小、协议和结束原因结构 |
| GET | `/api/v1/sessions/stats` | 会话统计、时间序列与分布 |
| GET | `/api/v1/dns` | DNS 记录分页 |
| GET | `/api/v1/dns/intel` | 域名查询变化 |
| GET | `/api/v1/dns/health` | DNS 查询/应答健康度 |
| GET | `/api/v1/dns/repeat` | 重复解析 |
| GET | `/api/v1/experience` | 网络体验聚合 |
| GET | `/api/v1/traffic` | 策略事件明细 |
| GET | `/api/v1/traffic/intel` | 策略聚合 |
| GET | `/api/v1/traffic/join` | 策略事件与 flow 的关联覆盖 |
| GET | `/api/v1/devices` | 发送端设备与能力信息 |
| GET | `/api/v1/devices/concurrency` | 设备并发基线 |
| GET | `/api/v1/assets` | 设备资产最新态 |
| GET | `/api/v1/identification/coverage` | 应用/域名识别覆盖 |
| GET | `/api/v1/anomalies` | 启发式异常 |
| GET | `/api/v1/quality` | 接入质量与字段覆盖 |

除特别说明外，查询接口都接受 `from`、`to`、`sender`。下面列出主要参数和返回内容；完整字段可在页面开发者工具或后端实现中查看。

### 4.2 总览

`GET /api/v1/overview?from=&to=&sender=&dev=`

返回：

- `kpi`：上下行字节、总字节、包、flows、sessions、dns、traffic、设备/应用/域名数、峰值与平均速率、峰值连接数。
- `trend`：按时间分桶的上下行与连接数。
- `top_apps`、`top_domains`、`top_peers`、`top_devs`：各维度 Top 5。
- `protocols`：协议流量分布。
- `sampling`、`sampled`：采样率与当前结果是否受采样影响。

### 4.3 流量排行

`GET /api/v1/top`

| 参数 | 取值 |
| --- | --- |
| `dim` | `app`、`domain`、`peer`、`dev`、`proto`、`port`、`ifname`、`vlan`；API 还支持 `country`、`district`、`isp` |
| `metric` | `bytes`（默认）、`bytes_in`、`bytes_out`、`pkts`、`flows`；`conns`、`rate` 是旧参数兼容别名，分别按流数、总字节处理 |
| `from` / `to` / `sender` / `dev` | 时间与过滤条件 |
| `search` | 名称/IP 模糊过滤 |
| `page` / `limit` | 页码从 1 开始；默认每页 20，最大 200 |
| `sort` / `order` | 排序字段与 `asc`/`desc`；缺省按 `metric` 降序 |

返回 `{total,page,limit,rows}`。`rows` 的通用字段包括 key、label、上下行/总字节、包数、流数；不同维度还会带应用 ID/分类、归属地、设备数等扩展字段。`bytes_in` 为下行（s2c），`bytes_out` 为上行（c2s）。Web 端当前提供 8 个维度（app/domain/peer/dev/proto/port/ifname/vlan）和 5 个流量指标；flow 排行不提供快照连接数/速率。

排行榜基于 flow 事件聚合，不使用快照 Top N 截断；如果 flow 被采样，它仍反映采集样本的排名。

### 4.4 会话

`GET /api/v1/sessions`

参数：`from`、`to`、`sender`、`dev`、`peer`、`domain`、`ifname`、`app_id`、`proto`、`sport`、`dport`、`min_bytes`、`flow_id`、`close_reason`、`app_source`、`domain_source`、`vlan`、`limit`（默认 50）、`cursor`。

`app_id` 可传数字 ID，也可传精确应用名（英文或中文）；应用名会由服务端解析为应用 ID。返回 `{rows,next_cursor,has_more}`，其中 `rows` 包含时间、设备、对端、协议、端口、应用/域名、上下行字节和包数、持续时间、结束原因、RTT、重传、VLAN 等当前记录中可用的字段。

`GET /api/v1/sessions/structure?from=&to=&sender=&limit=` 返回会话总数、时长分位与覆盖、上下行字节、协议/大小分布、结束原因和长连接 Top。

`GET /api/v1/sessions/stats` 接受与会话查询相同的过滤条件，返回汇总、P50/P95、应用分布、协议×时长、时长/大小直方图、端口 Top 和时间序列；`top` 默认 300，超出 1–1000 的有效范围时回退到 300。

### 4.5 DNS 与域名

`GET /api/v1/dns` 参数：`from`、`to`、`sender`、`dev`、`qname`、`qname_exact`、`qtype`、`rcode`、`app_id`、`limit`、`cursor`。`qname` 默认子串匹配，`qname_exact=1` 改为精确匹配。返回 `{rows,next_cursor,has_more}`。

DNS 行包括查询/应答方向、延迟、状态、应答数、TTL、A/AAAA/CNAME 等字段。`answer_ips` 表示一次 DNS response 的 Answer 段全部 A/AAAA 地址，每个 IP 可带自己的地理字段；没有该字段的旧行会按首个 A/AAAA 兼容补齐。DNS 顶层的地理字段表示 DNS 服务器归属，与应答 IP 的地理归属含义不同。

`GET /api/v1/dns/health` 返回查询数、应答数、超时、配对率、状态/类型/上游分布、延迟分位数、失败域名等。`all=1` 时返回窗口内全部分组行。超时记录的 `elapsed_ms` 是合成值，不进入延迟分位数。

`GET /api/v1/dns/intel` 对比当前与上一等长窗口，返回查询量趋势、Top 域名与变化 Top 10。`GET /api/v1/dns/repeat` 以同一设备、域名和类型在 60 秒内再次 query 作为重复解析，返回重复率与明细。

### 4.6 网络体验

`GET /api/v1/experience` 参数：`from`、`to`、`sender`、`dim=app|peer|ifname|domain`、`limit`（默认 50，最大 200）。

返回整体与分组行，包含流/字节/包、RTT P50/P95、MSS、重传率、有 RTT 的流数和缺失计数。RTT 只统计 `rtt_us>0` 的 TCP 流；重传率按包数计算，并给出两个方向的重传计数。

### 4.7 策略事件

`GET /api/v1/traffic` 参数：`from`、`to`、`sender`、`dev`、`dst`、`flow_id`、`type`、`action`、`phase`、`mode`、`policy_id`、`limit`、`cursor`。返回策略事件明细，包含策略/动作/阶段、关联 flow ID、字节/包数、RTT、重传、识别来源等当前可用字段。

`GET /api/v1/traffic/intel` 返回策略命中汇总、策略/设备/动作/应用/地区/阶段分布、dryrun 与命中/结束计数。`GET /api/v1/traffic/join` 统计策略事件的 `flow_id` 与 flow 的匹配覆盖；关联缺口可能来自采样或最小字节过滤。

### 4.8 设备、资产与并发

`GET /api/v1/assets` 返回 `ip` 快照最新态的设备资产：设备 IP、主机名、MAC、网桥、厂商、VLAN、在线时长、当前上下行字节和速率等。支持 `sender`、`search`、`limit`。缺失字段保持为空，不补 0。

`GET /api/v1/devices` 返回上报设备/发送端的信息：schema 版本、引擎版本、规则包、Top N 配置、采样率、能力声明、首次/最近上报时间。

`GET /api/v1/devices/concurrency` 从 `ip` 快照计算设备并发基线，返回设备数、活跃设备数、样本数、P50/P95/峰值和设备排行；`conns=0` 不计入并发分位数。

`GET /api/v1/quality` 返回接入批次/记录/接收/重复/拒绝/过期数量、设备上报状态、最近死信和字段覆盖率。字段覆盖率按 sender、类型、字段给出 `filled`、`fill_rate`、`declared`，用来区分采集端未声明与当前窗口无样本。

### 4.9 搜索、画像与识别

`GET /api/v1/search?q=&limit=&kind=` 搜索已建立画像的应用、设备、域名和对端。`kind` 可选；返回的 `items[].key` 可直接用于画像接口。

`GET /api/v1/profile?kind=&key=&from=&to=&sender=`：`kind` 为 `device`、`app`、`domain` 或 `peer`；`key` 为设备 IP、应用 ID、域名或对端 IP。返回身份信息、KPI、采样/数据源信息、警告和区块（趋势、构成、排行、散点或地图）。不存在的对象返回空区块而不是 404；非法格式返回 400。

`GET /api/v1/identification/coverage` 返回应用/域名识别率、来源构成、未知流量 Top、设备覆盖和 legacy 数据提示。`none` 与 NULL 是不同含义，不应合并。

`GET /api/v1/peers/structure` 返回对端流量结构、集中度和地理归属，地理来自最新对端快照；数据源没有 ASN 时不会伪造。

### 4.10 异常

`GET /api/v1/anomalies?from=&to=&sender=` 返回体验、设备和域名相关的启发式异常项，包含严重度、对象、指标、值和说明。该接口不保存告警状态，也不代替告警平台。

## 5. 导出

同步导出接口直接返回 CSV 文件（UTF-8 BOM）：

| 路径 | 说明 | 行数上限 |
| --- | --- | --- |
| `/api/v1/export/top` | 参数同 Top 接口，导出当前筛选下全部匹配行 | 10000 |
| `/api/v1/export/sessions` | 参数同会话查询，忽略 `cursor` | 100000 |
| `/api/v1/export/dns` | 参数同 DNS 查询，忽略 `cursor` | 100000 |
| `/api/v1/export/domain-intel` | 当前窗口域名情报全量行 | 100000 |
| `/api/v1/export/traffic` | 策略事件明细 | 100000 |
| `/api/v1/export/devices` | 设备维度排行 | 10000 |

后台异步导出：

- `POST /api/v1/export/jobs` 创建任务，`kind` 为上述导出类型，`params` 与对应同步接口参数一致。
- `GET /api/v1/export/jobs` 列出最近任务；admin 可看全部，普通用户只看自己的任务。
- `GET /api/v1/export/jobs/{id}/download` 下载已完成文件；未完成返回 409。

## 6. 保存视图与报表

- `GET/POST /api/v1/views`、`DELETE /api/v1/views/{id}`：按用户保存/删除视图。请求包含 `name`、`path` 和 `params`；`path` 必须以 `/` 开头。
- `GET /api/v1/reports`：admin 返回全部报表任务，viewer 只返回自己创建的。
- `POST /api/v1/reports`（admin）：请求 `{"name","interval_hours","webhook","metrics"}`；`metrics` 可选，值为 `traffic`、`experience`、`policy`，省略时为全部指标。
- `DELETE /api/v1/reports/{id}`（admin）：删除任务。
- `GET /api/v1/reports/preview?from=&to=&metrics=`（登录）：立即生成指定时间范围与指标的 Markdown 报表，不落库、不触发 Webhook。响应包含 `from`、`to`、`metrics`、`markdown`。

调度任务每分钟检查到期项，生成最近 24 小时报表；`last_report` 保存最近结果，`last_status` 为 `ok`、`error` 或 `webhook_error`。Webhook POST 的 JSON 包含 `name`、`generated_at`、`markdown`。

## 7. 后台管理接口

### 7.1 查询设置与异常阈值

- `GET /api/v1/query-settings`：公开读取快捷时间配置，返回 `presets`、`default`、`exclude_ingest`。`presets` 是 1–4 个 `{n,u}`，单位为 `minute`/`hour`/`day`；`default` 是默认项标识（如 `24h`）。`exclude_ingest` 为 true 时，所有访问 `APPLOG_SERVICE_ENDPOINTS` 所配置 applog 服务端点的流量都会从查询与统计中排除。
- `PUT /api/v1/admin/query-settings`（admin）：保存同一结构。切换 `exclude_ingest` 后，近 7 天的相关聚合会在后台重算。启动时如果 `APPLOG_SERVICE_ENDPOINTS` 相对上次记录发生变化且过滤开关已开启，applog 也会重算近 7 天聚合。
- `GET /api/v1/admin/anomaly-thresholds`、`PUT /api/v1/admin/anomaly-thresholds`（admin）：读取/保存异常中心阈值。字段包括重传率阈值、RTT/缺失样本阈值、DNS 超时/慢解析/上游超时/NXDOMAIN 阈值、配对率/NOERROR/RST 阈值等；后台表单和接口字段一一对应。

### 7.2 发送端与令牌

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| GET | `/api/v1/admin/senders` | 发送端列表 |
| PATCH | `/api/v1/admin/senders/{sender}` | 修改 `display_name`、`enabled`、`note`，字段可选 |
| GET | `/api/v1/admin/senders/{sender}/storage` | 估算该发送端存储占用 |
| DELETE | `/api/v1/admin/senders/{sender}` | 删除该发送端的业务数据和配置 |
| POST | `/api/v1/admin/senders/{sender}/token` | 生成/轮换独立令牌；可选 `grace_days` |
| DELETE | `/api/v1/admin/senders/{sender}/token` | 吊销独立令牌 |
| GET | `/api/v1/admin/senders/coverage` | 各发送端字段填充率 |
| GET | `/api/v1/admin/coverage/apps` | 应用命名覆盖与缺失样本 |

发送端独立令牌的明文只在生成/轮换响应中返回一次，字段为 `token`、`prefix`、`prev_token_expires_at`。部署级全局令牌只能通过环境变量配置。

### 7.3 设置、存储与维护

- `GET/PUT /api/v1/admin/settings`（admin、data_admin）：读取/保存保留、列存、登录策略、通知与采集令牌模式；`data_admin` 只能读写保留和列存字段。
- `GET /api/v1/admin/status`（admin）：概览计数与运行状态。
- `GET /api/v1/admin/storage`（admin、data_admin）：库大小、各表容量、压缩状态与保留设置。
- `GET /api/v1/admin/columnstore/status`、`POST /api/v1/admin/columnstore/compress`（admin、data_admin）：查看/触发手动列存压缩；同一时间只允许一个压缩任务。
- `POST /api/v1/admin/maintenance`（admin、data_admin）：执行过期 chunk 清理和维护；`GET /api/v1/admin/maintenance/runs` 查看维护记录。
- `GET /api/v1/admin/purge/senders`、`POST /api/v1/admin/purge/preview`、`POST /api/v1/admin/purge`、`GET /api/v1/admin/purge/jobs`、`GET /api/v1/admin/purge/jobs/{id}`、`POST /api/v1/admin/purge/jobs/{id}/cancel`（admin、data_admin）：范围删除的发送端列表、预览、创建、查询与取消。
- `GET /api/v1/admin/jobs`（admin）：全部报表与导出任务。

### 7.4 审计、事件与通知

- `GET /api/v1/admin/audit?action=&user=&from=&to=&page=&page_size=`（admin）：审计日志；`action` 精确匹配，`user` 为大小写不敏感子串，时间为半开区间，按时间倒序。默认 50 条，最大 200 条。
- `GET /api/v1/admin/dead-letters?sender=&from=&to=&page=&page_size=`（admin）：完整死信历史；默认 20 条，最大 100 条。
- `GET /api/v1/admin/events?limit=&unacked=&kind=&level=`、`POST /api/v1/admin/events/{id}/ack`、`POST /api/v1/admin/events/ack`（admin）：系统事件查询与已读标记。
- `POST /api/v1/admin/notify/test`（admin）：通过真实事件/Webhook 链路发送测试通知。
- `GET /api/v1/admin/notify/deliveries?limit=`（admin）：最近的 Webhook 投递记录，包含目标 URL、状态、HTTP 状态码和重试次数。

### 7.5 MCP 管理

MCP 设置和数据库 token 的管理接口（`/api/v1/admin/mcp` 及 `/api/v1/admin/mcp/tokens*`）由 admin 使用，说明见 [MCP 服务](mcp.md)。

## 8. 健康检查与指标

- `GET /healthz`：不需要鉴权，返回 `ok`、时间、存储引擎、TimescaleDB 版本、最近接入时间和 `mcp.ok`；数据库不可用时返回 503。
- `GET /healthz/mcp`：探测 MCP 后端；正常时返回 MCP 健康结果，不可达时返回 503。
- `GET /metrics`：Prometheus 文本指标，不鉴权；包含 `applog_up`、数据库大小、接入批次、死信数量、最近接收时间和分区数等，不包含业务明细或密钥。

术语与字段口径见[功能与页面](features.md)，实现原理见[架构与实现](architecture.md)。
