# applog 文档

本目录面向 applog 的使用者、部署者和二次集成开发者。内容侧重功能、部署、接口和实现原理；项目开发过程中的内部研究、路线图和审计材料不在公开文档范围内。

## 当前公开文档

| 文档 | 内容 |
| --- | --- |
| [README.md](../README.md) | 项目简介、快速部署和文档入口 |
| [部署指南](../deploy/README.md) | Docker Compose 部署、环境变量、升级、备份与排障 |
| [架构与实现](architecture.md) | 组件、数据流、存储模型、速率口径与运行边界 |
| [功能与页面](features.md) | 各页面/模块用途、分析口径、报表、导出和后台功能 |
| [HTTP API](api.md) | 上报、查询、导出、报表和管理接口参考 |
| [MCP 服务](mcp.md) | 只读 MCP 的客户端连接、鉴权、工具与后台配置 |
| [界面与可视化设计](design.md) | 信息层级、表格、图表、交互和响应式设计原则 |
| [CHANGELOG](../CHANGELOG.md) | 使用者可感知的版本变更 |

## 阅读顺序

1. 先看 [README](../README.md)，完成部署并通过界面确认数据已接入。
2. 部署和运维参数见 [部署指南](../deploy/README.md)。
3. 选择 [功能与页面](features.md) 了解业务能力，或直接查 [HTTP API](api.md)。
4. 需要让 AI agent 查询数据时，按 [MCP 服务](mcp.md) 配置 token 与客户端。
5. 参与开发或二次修改界面时，从 [架构与实现](architecture.md) 和 [界面与可视化设计](design.md) 开始。
