# applog 部署指南（Docker Compose + TimescaleDB）

本目录是 applog 的完整部署目录：Compose 只保留一套 **PostgreSQL 18 + TimescaleDB** 栈，
同时启动 applog 与只读 MCP 服务。项目不再支持原生 PostgreSQL 分区模式，也不包含 nginx/TLS。

- 应用入口：applog `8080`（ingest、管理 API、前端、`/mcp` 反向代理）与 MCP `8081`
- 数据库：`postgres` 容器，只绑定宿主机 `127.0.0.1` 的调试端口
- 数据卷：`timescaledb_pgdata`（数据库）、`export_data`（后台导出文件）

相关文件：

| 文件 | 作用 |
|---|---|
| [`docker-compose.yml`](docker-compose.yml) | 唯一部署栈：postgres、applog、mcp |
| [`.env.example`](.env.example) | 带详细注释的环境变量模板，不能提交真实密钥 |
| [`init-env.sh`](init-env.sh) | 复制模板生成 `.env`，并用 `openssl rand` 填入随机密钥 |
| `.env` | 本机实际部署配置，由脚本生成或手动创建；已被 git/docker 忽略 |

## 1. 前置条件

- Docker Engine（建议 24+）与 Docker Compose v2（`docker compose` 子命令）。
- `bash`、`openssl`、`awk`、`mktemp`（Linux、macOS 或 WSL 自带；至少 `openssl` 必须是可执行命令）。
- 从源码构建镜像需要可访问 Docker Hub、npm 与 Go 模块代理；**宿主机不需要安装 Go 或 Node**。
- 空闲端口：`8080`、`8081`；`55433` 仅用于宿主机访问数据库（可按需改端口或删除映射）。
- 如果访问 8080/8081 的机器不是本机，请确认主机防火墙/安全组放行对应端口。

不需要 nginx。applog 自身只提供 HTTP；需要 HTTPS 时，请在最外层已有的网关/反向代理上终止 TLS。

## 2. 用脚本生成 `.env`（推荐）

建议先进入 `deploy` 目录，再运行脚本。脚本**始终把 `.env` 写到脚本所在目录**
（也就是说即使从仓库根目录执行 `deploy/init-env.sh`，结果仍是 `deploy/.env`）。

```sh
cd deploy
chmod +x init-env.sh        # 仓库通常已带可执行权限，必要时执行一次
./init-env.sh
```

如果系统禁止执行本地脚本，也可以用：

```sh
bash init-env.sh
```

脚本成功后会显示 `.env` 路径和下一步命令。它做这些事：

1. 检查 `openssl` 与模板 `.env.example` 是否存在；
2. 如果 `.env` 已存在则**拒绝覆盖**，避免把现有密码和 token 冲掉；
3. 复制 `.env.example` 为 `deploy/.env`，并设为 `600` 权限；
4. 调用 `openssl rand -hex` 生成随机值，替换模板中所有 `change-me-*` 占位；
5. 再次检查没有遗留的 `change-me` 值，并提示启动命令。

### 2.1 脚本自动生成的密钥

| 环境变量 | 生成方式 | 用途 |
|---|---|---|
| `POSTGRES_PASSWORD` | `openssl rand -hex 24` | 数据库密码；同时用于 applog/MCP 连接数据库 |
| `APPLOG_ADMIN_PASSWORD` | `openssl rand -hex 16` | 首次启动创建管理员账号时的密码 |
| `APPLOG_INGEST_TOKEN` | `openssl rand -hex 32` | appdpi/发送端的全局入库 Bearer token |
| `APPLOG_JWT_SECRET` | `openssl rand -hex 32` | 管理端登录 JWT 签名密钥；换掉会使旧登录失效 |
| `APPLOG_MCP_TOKEN` | `openssl rand -hex 32` | MCP 部署环境 token；独立于入库/登录 token |

> 随机值都是十六进制字符，不需要在 URL、shell 或 `.env` 中转义。
> 脚本**不会打印这些值**；它们只保存在 `deploy/.env`。

### 2.2 查看管理员密码和其他凭证

请在私有终端执行（不要在共享屏幕、聊天或文档中粘贴输出）：

```sh
cd deploy
grep '^APPLOG_ADMIN_' .env
grep '^APPLOG_INGEST_TOKEN=' .env
grep '^APPLOG_MCP_TOKEN=' .env
```

管理员账号默认是 `APPLOG_ADMIN_USER=admin`。首次启动时，applog 用
`APPLOG_ADMIN_USER` / `APPLOG_ADMIN_PASSWORD` 创建管理员；**之后修改这两个环境变量不会覆盖已有管理员密码**。
需要改密请登录后台或使用改密接口。

### 2.3 已有 `.env` 怎么办

- 不想覆盖：保留现有 `.env`，只编辑需要修改的项即可，不再运行脚本。
- 想重新生成（例如模板升级或忘记旧值）：`./init-env.sh --force`。
  旧文件会先备份为 `.env.bak.<时间戳>.<pid>`；确认新文件可用后再自行删除备份。
- 手动从模板复制也可以：`cp .env.example .env`，然后逐一替换所有 `change-me-*` 值，
  并执行 `chmod 600 .env`。不要直接使用模板中的占位值启动生产环境。

### 2.4 脚本不会修改的配置

以下项目保留模板默认值，可按需编辑 `.env`：

- `APPLOG_TS_PORT=55433`（数据库仅回环端口）
- `APPLOG_HTTP_PORT=8080`、`APPLOG_MCP_PORT=8081`
- `APPLOG_RETENTION_FLOW_DAYS=30`、`APPLOG_RETENTION_SNAPSHOT_DAYS=365`
- `APPLOG_SNAPSHOT_KINDS=ip`
- `APPLOG_TIMESCALE_COLUMNSTORE_AFTER_DAYS=7`
- MCP 查询护栏、限流、Origin 白名单等

模板和 Compose 文件都有对应注释；完整变量说明见下文第 5 节。

## 3. 快速启动

### 3.1 启动

```sh
cd deploy
docker compose up -d --build --wait
docker compose ps
```

- `--build`：构建 applog 与 TimescaleDB 镜像；首次会拉取依赖，耗时取决于网络。
- `--wait`：等待各服务健康检查通过后返回（要求较新的 Compose v2）。
  如果当前 Compose 不支持 `--wait`，去掉它，然后反复执行 `docker compose ps` 观察 `healthy`。
- 所有服务都应为 `running/healthy`；`postgres` 使用 `pg_isready`，applog 使用 `/healthz`，
  mcp 使用 `/healthz`。

查看启动日志：

```sh
docker compose logs -f applog
docker compose logs -f mcp
docker compose logs -f postgres
```

健康检查：

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/healthz/mcp
```

`/healthz` 返回 applog 数据库状态与 `mcp.ok`；`/healthz/mcp` 在后端不可用时返回 503。

### 3.2 访问应用

- 前端与管理后台：`http://<宿主机IP>:8080/`
  管理后台路由为 `http://<宿主机IP>:8080/#/admin`（需要 admin 或 data_admin 角色）。
- 用 `.env` 中的管理员账号和密码登录（默认用户名为 `admin`，密码由脚本生成）。
- `viewer` 只读；`data_admin` 可进入后台处理存储保留/范围删除；`admin` 可管理用户、令牌与系统配置。

### 3.3 接入 appdpi

appdpi 的入库地址指向 applog 的 8080：

```sh
# 示例；token 使用 .env 中的 APPLOG_INGEST_TOKEN
uci set appdpi.log.http='http://<宿主机IP>:8080/v1/ingest'
uci set appdpi.log.token='<APPLOG_INGEST_TOKEN>'
uci set appdpi.log.gzip='1'
uci commit appdpi && /etc/init.d/appdpi restart
```

- applog 只提供 HTTP；appdpi 本身也通过 HTTP 发送。需要 TLS 时由外部反向代理提供，
  并让 appdpi 能信任对应证书。
- 后台「接入与数据源」页面会显示当前 `APPLOG_INGEST_TOKEN` 的实际值（仅 admin），可复制给发送端。

### 3.4 连接只读 MCP

MCP 通过 Streamable HTTP 提供只读查询，有两个入口：

- 经 applog 反向代理：`http://<宿主机IP>:8080/mcp`
- 直连 MCP 容器映射：`http://<宿主机IP>:8081/mcp`

鉴权使用 `Authorization: Bearer <token>`。可使用：

- `.env` 中的 `APPLOG_MCP_TOKEN`（部署期 token；后台可查看但不能在线轮换，且受
  「允许环境变量 token」开关控制）；
- 后台「MCP 服务」页签中创建的数据库 token（明文只显示一次，可独立启用/禁用/撤销、设置有效期和限流）。

后台「MCP 服务」页签的「使用帮助」提供工具说明、连接步骤、环境 token 与数据库 token 的区别、
数据库 token 的详细用途，以及可直接复制的 Agent 提示词。建议把 Origin 白名单留给需要的浏览器客户端；
普通 CLI/agent 通常不发送 Origin。

## 4. 日常操作

### 4.1 停止、重启、重建

```sh
docker compose stop                 # 停止容器，不删除容器/卷
docker compose start                # 重新启动
docker compose restart applog       # 只重启 applog；修改数据库/环境变量不一定生效
docker compose down                 # 删除容器和网络，不删除 postgres/export 数据卷
docker compose down -v              # 同时删除数据卷：会清空数据库和导出文件，谨慎使用
docker compose up -d --build        # 重新构建并启动
```

> 只改 `.env` 后，需要 `docker compose up -d` 让容器用新环境重建；`restart` 不会重新读取新的
> 容器环境变量。涉及数据库密码/JWT/管理员初始密码的修改请先阅读第 6 节。

### 4.2 升级应用

```sh
cd deploy
docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > applog-backup.dump
docker compose up -d --build --wait
```

先备份再更新是硬性建议。applog 启动时会自动执行 TimescaleDB 迁移；升级前请阅读对应版本的
[`CHANGELOG.md`](../CHANGELOG.md) 与迁移说明。不要复用旧原生 PostgreSQL 分区库的数据卷。

### 4.3 备份与恢复

数据库备份示例：

```sh
cd deploy
mkdir -p backups
docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' \
  > "backups/applog-$(date +%F-%H%M%S).dump"
```

恢复只能在**空数据库/确认可覆盖的环境**进行，先停 applog/MCP 写入，再使用 `pg_restore`；
恢复前请再次备份当前数据库。后台导出文件位于 Compose 的 `export_data` 卷，可用 `docker compose cp`
从 applog 容器复制 `/app/data/exports` 下的文件，或在停止写入后备份该卷。

### 4.4 查看数据和后台

- 后台「存储与保留」可查看保留期、表容量、列存压缩状态并执行范围删除；删除不可恢复。
- 列存压缩阈值支持「关闭 / 遵循环境变量设置 / 自定义」三种模式；页面会显示
  `APPLOG_TIMESCALE_COLUMNSTORE_AFTER_DAYS` 当前定义的值。
- 「审计日志」记录登录、设置修改、MCP token 操作等动作；「系统事件」记录通知和运行异常。

## 5. 环境变量说明

权威注释在 [`.env.example`](.env.example)；下表便于快速查阅。所有布尔/数值型变量由 applog
或 MCP 在启动时校验，非法值会导致容器启动失败。

### 5.1 数据库

| 变量 | 默认/生成 | 说明 |
|---|---|---|
| `POSTGRES_USER` | `applog` | 数据库用户名 |
| `POSTGRES_PASSWORD` | 必填；由脚本生成 | 数据库密码；通过 libpq 环境变量传给应用，可包含 URL 保留字符 |
| `POSTGRES_DB` | `applog` | 数据库名 |
| `TIMESCALEDB_IMAGE` | `timescale/timescaledb:2.29.3-pg18` | TimescaleDB 基础镜像；需自带 `timescaledb` 扩展，Compose 会构建并校验 |
| `APPLOG_TS_PORT` | `55433` | 宿主机回环端口 `127.0.0.1:<port>`；不需要宿主机直连数据库时可删掉 ports 映射 |

数据库数据在 `/var/lib/postgresql` 卷 `timescaledb_pgdata` 中；不要在已有生产库上验证升级镜像。

### 5.2 应用身份与鉴权

| 变量 | 默认/生成 | 说明 |
|---|---|---|
| `APPLOG_INGEST_TOKEN` | 必填；由脚本生成 | 全局入库 Bearer token；appdpi 的 `--log-token` 必须一致；后台可查看当前值 |
| `APPLOG_ADMIN_USER` | `admin` | 首次启动创建的管理员用户名 |
| `APPLOG_ADMIN_PASSWORD` | 必填；由脚本生成 | 首次启动创建管理员时的初始密码；之后改环境变量不会重置已有密码 |
| `APPLOG_JWT_SECRET` | 必填；由脚本生成 | 登录 JWT 签名密钥；留空时每次启动随机生成，重启后旧登录失效 |

### 5.3 保留、快照与列存

| 变量 | 默认 | 说明 |
|---|---|---|
| `APPLOG_RETENTION_FLOW_DAYS` | `30` | flow/dns/traffic 热数据保留天数（由应用维护） |
| `APPLOG_RETENTION_SNAPSHOT_DAYS` | `365` | 快照保留天数 |
| `APPLOG_SNAPSHOT_KINDS` | `ip` | 写快照原表的类型：空/all=四类；`ip`=只写 ip 快照原行（其他派生仍处理） |
| `APPLOG_MAX_BODY_MB` | `64` | ingest 请求体上限（MB）；大包回放才需调大 |
| `APPLOG_TIMESCALE_COLUMNSTORE_AFTER_DAYS` | `7` | 列存压缩阈值的环境默认值（天）；`0`=关闭；后台三态设置保存后优先 |

### 5.4 入口与代理

| 变量 | 默认 | 说明 |
|---|---|---|
| `APPLOG_HTTP_PORT` | `8080` | applog 宿主机端口（ingest/API/静态前端/`/mcp` 代理） |
| `APPLOG_MCP_PORT` | `8081` | MCP 宿主机端口（直连入口） |
| `APPLOG_MCP_BACKEND` | `http://mcp:8081` | applog 反向代理的 MCP 地址；Compose 内部默认即可，只有 MCP 部署到外部地址时才覆盖 |
| `APPLOG_SERVICE_ENDPOINTS` | 空 | 采集端视角下 applog 服务入口的 `IP:端口`，逗号分隔；开启“服务端点流量过滤”后排除所有访问这些端点的会话。Docker 不能自动推断宿主机 IP，生产环境应显式填写（例如 `192.168.1.10:8080,192.168.1.10:8081`）；留空时主进程回退本机 IP，`applog-mcp` 不应用排除 |

### 5.5 MCP

| 变量 | 默认 | 说明 |
|---|---|---|
| `APPLOG_MCP_TOKEN` | 必填；由脚本生成 | MCP 环境 token；不要复用入库/登录 token |
| `APPLOG_MCP_ALLOWED_ORIGINS` | 空 | 浏览器 Origin 白名单（逗号分隔、精确匹配 `scheme://host[:port]`）；留空拒绝带 Origin 的浏览器请求，CLI/agent 无 Origin 不受影响 |
| `APPLOG_MCP_RATE_LIMIT_PER_MIN` | `60` | 每个 token 每分钟请求上限；0=关闭限流 |
| `APPLOG_MCP_QUERY_TIMEOUT` | `10s` | 单次工具查询超时；后台可覆盖 |
| `APPLOG_MCP_MAX_SPAN_DAYS` | `7` | 单次查询最大跨度（天）；后台可覆盖 |
| `APPLOG_MCP_MAX_RESPONSE_BYTES` | `65536` | 单次工具响应字节预算；后台可覆盖 |
| `APPLOG_MCP_MAX_CONCURRENCY` | `2` | 工具查询并发上限；后台可覆盖 |
| `APPLOG_MCP_MAX_CONNS` | `2` | MCP 独立数据库连接池上限（1–32）；部署期参数，后台不可修改 |
| `APPLOG_MCP_LISTEN` | `:8081` | MCP 容器内监听地址；通常无需修改，应与 Compose 的 8081 映射一致 |

MCP 运行期设置（启停、Origin、工具开关、限流/护栏等）保存在数据库，后台保存后下次请求立即读取，
无需重启；`.env` 中的这些值只是首次/无数据库覆盖时的默认值。数据库 token 明文只在创建时显示，
服务端只保存 SHA-256 哈希和前缀。

## 6. 修改配置时的注意事项

- **数据库密码**：修改 `POSTGRES_PASSWORD` 只改 applog/MCP 的环境不会修改已有 PostgreSQL 用户的密码。
  已有数据卷需要先在数据库内 `ALTER USER` 改密，或按数据库迁移流程重建；不要只改 `.env` 后直接启动。
- **管理员密码**：只影响首次创建。已有管理员请在后台改密，或删除用户后重新创建。
- **JWT secret**：修改后应 `docker compose up -d` 重建 applog，旧登录立即失效（预期行为）。
- **MCP token**：修改环境变量后需要重建 applog 与 mcp 容器；如果使用后台数据库 token，则不需要重启。
- **端口**：修改 `APPLOG_HTTP_PORT`/`APPLOG_MCP_PORT` 后确认宿主机防火墙允许新端口；
  外部反向代理和 appdpi/agent 的连接地址也要同步修改。
- **Origin 白名单**：浏览器访问 MCP 时会带 `Origin`，需要显式加入；不要把通配符/任意源当作默认值。

## 7. 反向代理与 HTTPS（可选）

applog 只监听 HTTP，不包含 nginx/TLS。需要 HTTPS 时，在最外层已有的 Caddy/Nginx/Traefik 等
终止 TLS，再转发到 applog 的 8080（以及需要时的 MCP 8081）：

- 转发 `Host`、`X-Forwarded-Proto`、`X-Forwarded-For` 等请求头；
- MCP 端点可以只暴露 `/mcp` 由 applog 代理，也可以显式暴露 8081 直连；
- 若浏览器客户端访问 MCP，需把外部访问的精确 Origin（含 scheme/port）加入 MCP Origin 白名单；
- 不要把 `127.0.0.1:55433` 的数据库端口暴露到公网。

## 8. 故障排查

| 现象 | 排查 |
|---|---|
| `./init-env.sh` 报 `.env` 已存在 | 保留现有配置，或使用 `./init-env.sh --force`（先备份）；不要覆盖生产密钥 |
| 报 `openssl` 不存在 | 安装 `openssl`；或在可信环境手动生成并替换 `.env` 中的 5 个 `change-me-*` 值 |
| Compose 报变量未设置/为空 | 在 `deploy/.env` 补全 `POSTGRES_PASSWORD`、`APPLOG_INGEST_TOKEN`、`APPLOG_ADMIN_PASSWORD`、`APPLOG_JWT_SECRET`、`APPLOG_MCP_TOKEN` |
| 容器启动后 `unhealthy` | `docker compose logs postgres`、`docker compose logs applog`；先确认 postgres 健康、扩展存在 |
| 8080/8081/55433 端口占用 | 修改 `.env` 中对应端口；或停止占用端口的服务后 `docker compose up -d` |
| `/healthz/mcp` 返回 503 | 查看 `docker compose logs mcp`；确认 `APPLOG_MCP_BACKEND=http://mcp:8081`、mcp 容器健康，且 applog 能解析 `mcp` 服务名 |
| 管理员无法登录 | 确认用户名为 `APPLOG_ADMIN_USER`，初始密码在 `.env` 的 `APPLOG_ADMIN_PASSWORD`；密码只在首次创建时生效，改了环境变量但已有库不会更新 |
| MCP 返回 401/403/429/503 | 401 检查 token 是否有效/过期/被禁用；403 检查 Origin 白名单；429 检查该 token 限流；503 检查 MCP 是否启用及 `APPLOG_MCP_TOKEN` 是否配置 |
| 后台看不到 MCP 环境 token | 仅 admin 可见；确认登录权限，并确认 applog 与 mcp 两个容器配置了同一个 `APPLOG_MCP_TOKEN` |
| 数据库数据似乎为空 | 确认使用 `timescaledb_pgdata` 卷；不要用旧原生分区库或错误的 Compose project name；`down` 不删卷，`down -v` 会清空 |
| 升级后无法启动 | 先查看日志与 CHANGELOG；恢复上一版镜像/备份；TimescaleDB 镜像主版本不能随意降级或跨版本直接替换 |

更多排查和开发测试说明见仓库根目录 [`README.md`](../README.md)、[`docs/api.md`](../docs/api.md)
和 [`docs/architecture.md`](../docs/architecture.md)。

## 9. 安全清单

- [ ] `deploy/.env` 权限为 `600`，没有提交到 git，也没有贴到聊天/工单/日志中。
- [ ] `POSTGRES_PASSWORD`、`APPLOG_INGEST_TOKEN`、`APPLOG_ADMIN_PASSWORD`、`APPLOG_JWT_SECRET`、
      `APPLOG_MCP_TOKEN` 均为随机值，且互不复用。
- [ ] 数据库端口只绑定 `127.0.0.1`；不需要宿主机直连时删除 ports 映射。
- [ ] 只对外暴露需要的前端端口；通过 HTTPS 网关时确认 Origin 白名单和转发头。
- [ ] 首次登录后按需创建独立数据库 token，不复用环境 token 给多个 agent；离岗/回收时禁用或撤销 token。
- [ ] 定期备份数据库与 `export_data` 卷，并验证过恢复流程。
