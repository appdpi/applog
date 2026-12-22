# applog

## 项目简介

applog 是一个自托管的流量日志平台：接收采集端上报的会话、DNS 与策略日志，提供可视化分析、定时报表和只读 MCP 查询。

## 主要能力

- 流量总览、排行、会话查询与多维度画像。
- DNS 查询与解析质量、应用/域名识别覆盖、网络体验和异常中心。
- 策略事件、内网设备、并发基线和数据质量监控。
- 管理员自定义指标的定时报表、即时 Markdown 报表与 CSV 导出。
- 面向 AI agent 的只读 MCP 服务，支持环境 token 和可撤销的数据库 token。

## 界面截图

界面截图见 [screenshots/](screenshots/)，覆盖全局总览、网络体验、流量排行、会话查询、会话结构、策略事件、域名情报、域名查询、解析分析、识别覆盖、内网设备与并发基线等页面的可视化与详细信息视图。

## 快速开始

### 环境要求

- Docker Engine 24+ 与 Docker Compose v2（`docker compose`）。
- 默认需要空闲端口 `8080`（应用/API/前端/MCP 代理）和 `8081`（MCP 直连）；数据库调试端口 `55433` 只绑定本机回环。
- 从源码构建镜像需要访问 Docker Hub、npm 和 Go 模块代理，宿主机不需要安装 Go 或 Node。

### 启动

```sh
git clone https://github.com/appdpi/applog.git
cd applog/deploy
./init-env.sh
docker compose up -d --build --wait
docker compose ps
```

`init-env.sh` 会从模板生成 `deploy/.env` 并写入随机数据库密码、管理员密码、入库 token、JWT 密钥和 MCP token；已有 `.env` 不会被覆盖。`docker compose up --wait` 会等待 `postgres`、`applog` 和 `mcp` 的健康检查通过。

启动后访问：

- 前端：`http://<服务器IP>:8080/`
- 系统管理：`http://<服务器IP>:8080/#/admin`
- 管理员用户名默认为 `admin`，初始密码在 `deploy/.env` 的 `APPLOG_ADMIN_PASSWORD` 中。

查看初始管理员密码（请只在私有终端执行，不要把输出发到公开渠道）：

```sh
cd deploy
grep '^APPLOG_ADMIN_PASSWORD=' .env
```

### 接入采集端

把采集端的上报地址指向 `http://<服务器IP>:8080/v1/ingest`，并携带 `deploy/.env` 中的 `APPLOG_INGEST_TOKEN`：

```text
URL:      http://<服务器IP>:8080/v1/ingest
Token:    <APPLOG_INGEST_TOKEN>
Encoding: gzip NDJSON
```

例如 appdpi 采集端的配置和重启示例见[部署指南](deploy/README.md)的“接入 appdpi”一节。管理后台的“接入与数据源”页面也可以查看当前全局令牌、创建发送端独立令牌和切换严格/兼容模式。

### 服务端点流量过滤（可选）

如果查询中需要排除访问 applog 服务端点的流量，在 `deploy/.env` 设置 `APPLOG_SERVICE_ENDPOINTS`（采集端视角的 `IP:端口`，例如 `192.168.1.10:8080,192.168.1.10:8081`），重启后到“系统管理 → 查询与异常”开启过滤。详见[部署指南](deploy/README.md)。

### MCP（可选）

Compose 会同时启动只读 MCP 服务。客户端可使用 `http://<服务器IP>:8080/mcp`（经 applog 反向代理）或 `http://<服务器IP>:8081/mcp`（直连），请求头为 `Authorization: Bearer <MCP token>`。环境 token 位于 `deploy/.env` 的 `APPLOG_MCP_TOKEN`；也可以在“系统管理 → MCP 服务”创建独立的数据库 token。完整配置见 [MCP 服务](docs/mcp.md)。

完整的部署、环境变量、升级、备份、反向代理和排障说明见[部署指南](deploy/README.md)。

## 项目设计文档

- [架构与实现](docs/architecture.md)：组件、数据流、存储模型、速率口径和运行边界。
- [功能与页面](docs/features.md)：各页面用途、指标口径、报表、导出和系统管理。
- [HTTP API](docs/api.md)：日志上报、查询、导出、报表和管理接口。
- [MCP 服务](docs/mcp.md)：只读 MCP 的连接、鉴权、工具和后台配置。
- [界面与可视化设计](docs/design.md)：信息层级、图表、表格、交互和响应式原则。
- [文档索引](docs/README.md)：全部公开文档入口。
- [CHANGELOG](CHANGELOG.md)：版本变更记录。

## 说明

- 唯一支持的存储后端是 PostgreSQL 18 + TimescaleDB；不再支持原生 PostgreSQL 分区模式。
- applog 只提供 HTTP；需要 HTTPS 时在部署环境最外层通过反向代理或网关终止 TLS。
- 当前版本按单实例运行设计，不支持多节点集群；MCP token 不按发送端隔离数据范围。
- `deploy/.env` 和生成的凭证属于敏感信息，请勿提交到版本库或公开分享。

## 许可证

[MIT](LICENSE)
