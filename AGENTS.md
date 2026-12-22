# AGENTS.md — applog

本文件面向在本仓库工作的 AI 代理与人类贡献者。**它不是建议，是验收前提。**
说“完成”之前，下面这些门禁必须真的跑过。

appdpi 仓库是 applog 的**只读依赖**：日志契约、字段语义和投递行为以它为准。除非发现 applog 无法消费的明确 bug，不要修改 appdpi；发现问题先写进本仓库文档，再做最小修复。

---

## 0. 文档入口

```text
接到任务
  → 读本文件（规则/门禁/边界）
    → docs/README.md（公开文档索引）
      → docs/architecture.md（架构与实现）
      → docs/features.md（功能与口径）
      → docs/api.md（HTTP 契约）
        → appdpi docs/design/log-records.md（字段语义）
        → appdpi docs/design/logx.md（投递/spool/采样）
```

文档与代码冲突时以实测为准，并把结论写回文档。开发过程中的研究、排期和审计资料归档在本地 `private/docs/`，仅维护者可见，不随公开仓库发布；面向使用者的内容写入 `docs/`。

---

## 1. 五条不可协商

### 1.1 数据契约为准，不猜字段

- 信封：`{"v":1,"t":"<type>","seq":N,"ts":epoch秒,"sender":"...","boot":epoch毫秒,...}`。
- 类型：`meta/ip/app/domain/peer/dns/flow/traffic`。
- 字段名、单位、语义以 appdpi `log-records.md` 为准；“没有这个字段”与“值为 0”
  是两件事，Go 侧用指针、数据库侧用 NULL，**不得把缺失字段补 0 参与统计**。
- `meta.capabilities_by_type` 声明每个类型实际能填的字段；账号/NAT/策略没有就不列，
  不要伪造。`meta.sampling` 声明 `flow/dns` 的 1/N 采样率，UI 与 API 必须原样暴露。
- appdpi 只发 HTTP，不支持 HTTPS；applog 自身也只监听 HTTP。需要 HTTPS 时由部署环境的反向代理/网关提供。

### 1.2 2xx 只代表已落库

`POST /v1/ingest` 必须在一个事务里完成解析结果落库；**只有 COMMIT 成功才返回 2xx**。
数据库失败返回 5xx（503），appdpi 会保留 spool 重试。

- 幂等键：`(sender, boot, t, seq)`；`snapshots_1m` 因四类快照同表，额外带 `kind`。
- 只有真正插入的记录才推进聚合，重放不能重复计数。
- 解析失败进 `ingest_errors` 死信，不阻塞整批；不要因为一条坏行让整个 spool 卡死。

### 1.3 速率从累计 counters 算

`ip/app/domain/peer` 是累计计数器，不是速率。峰值/均值必须由相邻 60 秒快照的
`Δcounter / Δt` 得到；**不要假设 appdpi 有独立峰值字段**，也不要直接拿
`in_bps`（5 秒窗口瞬时值）冒充窗口峰值。

- `boot` 变化（重启）或 counter 回绕按新基线处理。
- 首条快照只做基线，不产生速率。
- 采样数据不能外推成全量；Top N 截断要在 UI/文档说明。

### 1.4 分区、chunk 与保留期

本项目仅支持 TimescaleDB（PostgreSQL 18 + TimescaleDB 2.29），已移除原生 PostgreSQL 天分区支持，
也不再读取 `APPLOG_STORAGE_ENGINE`。事实表是 1 天 chunk 的 hypertable；保留期由应用通过
`drop_chunks` 唯一管理，不安装 Timescale retention policy。列存 policy 只压缩不删除。
原始 flow/dns/traffic 默认 30 天，快照 365 天。`snapshots_1m` 是峰值/均值的来源，
不能因为清理原始事件把它一起删掉。`APPLOG_SNAPSHOT_KINDS=ip` 只跳过非 ip 原表行，状态/聚合/
资产派生仍必须继续。旧的原生分区库不会自动转换，启动会被拒绝。

---

## 2. 门禁：说“完成”之前必须跑过

### 2.1 Go

```sh
gofmt -l cmd internal          # 必须无输出
go vet ./...
go test ./...
```

单元测试不需要数据库。**涉及 PG 的改动必须另跑集成测试**（无 `APPLOG_TEST_DSN`
时这些用例会 skip，skip 不等于通过）：

```sh
# 专用 TimescaleDB 测试库（先 CREATE EXTENSION timescaledb CASCADE）
APPLOG_TEST_DSN='postgres://applog@127.0.0.1:55433/applog_test_ts?sslmode=disable' \
  go test ./internal/store/ -run Integration -v
```

集成测试会 `TRUNCATE` 测试库中的 applog 表；**不要把它指向生产库或共享库**。

### 2.2 前端

```sh
cd web && pnpm install --frozen-lockfile && pnpm build
```

`pnpm build` 必须成功，产物在 `web/dist`。不要提交 `node_modules`、`dist`。

### 2.3 端到端

改动了 ingest / schema / 聚合时：

```sh
scripts/replay.sh http://127.0.0.1:8080/v1/ingest <token> tests/fixtures/real
scripts/replay.sh http://127.0.0.1:8080/v1/ingest <token> tests/fixtures/derived
# 再回放一遍，确认 duplicates 增加而总览数字不变
```

改动了 Docker 时（唯一部署栈在 `deploy/`，Compose 自动读取同目录 `.env`）：

```sh
cd deploy
./init-env.sh                 # 首次：生成 .env 并用 openssl rand 填随机密钥
docker compose config
docker compose build
docker compose up -d --wait
# 起栈后至少验 applog /healthz（含 mcp.ok）、/healthz/mcp、一次 gzip 回放、一次总览查询；
# 应用入口只发布 applog 8080 与 MCP 8081；无 nginx/TLS，数据库仅回环供迁移/测试。
```

### 2.4 文档

改了 API、schema、配置、保留期、采样口径，必须同步：

- `README.md`
- `docs/api.md`（HTTP 契约）
- `docs/features.md`（功能与口径）
- `docs/architecture.md`（架构与存储）
- `CHANGELOG.md`

---

## 3. 提交与 CHANGELOG

### 3.1 一个逻辑改动 = 一个提交

- 提交信息：`<type>: <一句话>`，`type ∈ feat/fix/perf/docs/test/refactor/chore`。
- 正文写“为什么、取舍、验证了什么”，不写过程叙述。
- 不提交 `.dev/`、`web/node_modules`、`web/dist`、`deploy/certs` 下的私钥。

### 3.2 CHANGELOG 规范

每次有使用者可感知的改动，在 `CHANGELOG.md` 顶部按日期追加；同一天同类合并。

分类固定顺序：`新增 → 优化 → 修复 → 调整 → 其他`。
一条一件事，一到两句，句末用句号；不写“我们”“这次终于”“踩坑”。
只陈述结果，不写内部函数名/行号/任务编号。

### 3.3 测试与 QA 通过后自动交付

每次完成测试和 QA（含用户要求的页面、接口、数据验收）且确认没有阻断问题后，
自动完成以下动作，不要把“已完成”停在口头汇报：

1. 按 3.2 更新 `CHANGELOG.md`；
2. `git add` 本次逻辑改动并提交（遵循 3.1，一个逻辑改动一个提交）；
3. `git push origin <当前分支>`，推送到 GitHub。

这是任务定义的一部分，无需用户再次提醒。只有用户明确要求“只改不提交/不推送”时才跳过。
测试或 QA 仍有阻断问题时不得提交/推送；推送因认证、网络或远端冲突失败时停止并报告，
不得使用 force push 覆盖远端。

---

## 4. 配置面与证据边界

跑绿只证明**当前夹具/配置**。交付时如果改了下列任一轴，必须对照生产默认，
并在交付说明里列出差异；没有被用例覆盖的差异保持为未知，不要用 green 扩大结论。

| 轴 | 开发/测试 | 生产默认 | 备注 |
|---|---|---|---|
| PostgreSQL | 本机 18 + TimescaleDB 2.29.3（集成测试） | deploy Compose 的 PostgreSQL 18.7 + TimescaleDB 2.29.3 | 唯一存储模式；原生分区支持已移除，旧卷不自动迁移 |
| 时钟 | 测试固定 `received_at` | 真实时钟 | 保留期/未来时间校验依赖时钟 |
| 采样 | fixture `sampling=1` | appdpi 可配 1/N | 采样 >1 的分支未做端到端 |
| flow/dns 开关 | fixture 全开 | 默认可关 | 关闭时页面为空属预期 |
| 体量 | 合成 50 万 flow、几十条真实记录 | 1000 条/秒量级 | 合成数据 P95 远低于目标；真实量级压测未做 |
| 网络 | 本机回环 + compose applog/MCP | appdpi/OpenWrt →（可选 HTTPS 网关）→ applog | applog `/mcp` 反代、请求头与健康探测已验；外部 HTTPS 网关未验证 |
| 保留期 | 集成测试不触发清理 | 30 天 / 365 天 | TimescaleDB chunk 删除已覆盖，压缩后 chunk 删除/备份恢复见历史验证记录 |
| 前端 | 构建通过 | 真实数据/浏览器 | 页面交互需人工验收 |

---

## 5. 语言

代码注释、提交信息、CHANGELOG、文档、测试用例名、面向用户的输出全部中文。
标识符、协议字段名、SQL 保持原文。

---

## 6. 完成定义

- [ ] `gofmt`、`go vet`、`go test ./...` 全绿
- [ ] 涉及 PG 的改动跑了集成测试
- [ ] 前端 `pnpm build` 通过
- [ ] 端到端回放通过，重复投递不重复计数
- [ ] 文档/CHANGELOG 已同步
- [ ] 测试和 QA 通过后已提交并推送当前分支到 origin（失败已说明）
- [ ] 交付说明里写清配置面差异与未验证项
