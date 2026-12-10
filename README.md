# 昆小知 · 行内企业级知识库

昆小知是面向我行内部使用的知识库系统：按**部门**组织资料，按**人、部门、密级、动作**逐级授权，所有读取都留痕。它只做知识管理与检索，不内置聊天机器人；外部智能体通过受控的 MCP 连接器调用知识。

## 核心能力

| 模块 | 说明 |
| --- | --- |
| 部门与人员 | 员工注册时选择部门，经系统管理员审批后才能登录；部门管理员只管理本部门资料与查阅授权 |
| 权限模型 | 资料分「公开 / 内部 / 敏感 / 机密」四级；按库、目录、文档、版本逐层收窄；显式拒绝优先；跨部门使用须单独放行 |
| 受控资料库 | 部门库新建即受控，默认不授予任何内容权限；撰写、复核、发布分离，发布版本可追溯 |
| 个人库 | 员工自己的资料，与部门资料隔离 |
| 文档处理 | 上传、解析（含 OCR）、切片、向量 + 关键词混合检索、知识图谱、Wiki、FAQ |
| 审计 | 目录、检索、阅读、引用逐条记录回执；管理员可查近 7 天审计 |
| MCP 连接器 | 员工或部门为外部智能体签发有期限的授权：限定调用方、具体库、工具范围；受控库只开放已发布的派生内容，不提供原件与草稿 |
| 配置权限分离 | 只有系统管理员能配置模型、解析器、存储、向量库与 MCP 端点；系统管理员不因此获得部门资料阅读权 |

角色与接口的完整约定见 [docs/bank/permission-contract.md](docs/bank/permission-contract.md) 与 [docs/bank/configuration-authority.md](docs/bank/configuration-authority.md)；连接器协议见 [internal/bankconnector/README.md](internal/bankconnector/README.md)。

## 快速部署

依赖：Docker 与 Compose v2.24.4 及以上。

```sh
cp .env.example .env          # 填写数据库、加密密钥与模型配置；升级时不要覆盖原有密钥
docker compose up -d --build  # 默认服务：frontend、app、postgres、redis、docreader
docker compose ps
```

- **全新数据库**：首位管理员须在隔离入口完成开户，步骤见 [docs/bank/bank-first-install.md](docs/bank/bank-first-install.md)。
- **Windows 本机自测**：见 [docs/bank/windows-docker-selftest.md](docs/bank/windows-docker-selftest.md)，脚本为 `scripts/windows-selftest.ps1`。
- **部署说明**：见 [docs/bank/knowledge-profile.md](docs/bank/knowledge-profile.md)；子路径部署见 [docs/subpath-deployment.md](docs/subpath-deployment.md)。

## 目录结构

```
cmd/server          服务入口（固定以行内知识库模式运行）
internal/bank*      部门、权限、发布、阅读、连接器等行内模块
internal/…          知识库、检索、解析、模型、存储等基础能力
frontend/           Web 界面（Vue 3 + TDesign，简体中文）
docreader/          独立文档解析服务
migrations/         数据库迁移
docs/bank/          行内部署与权限文档
```

## 开发与测试

```sh
make build
go test ./internal/... ./cmd/...
cd frontend && npm ci && npm test && npm run type-check && npm run dev
```

## 致谢与许可

本项目基于腾讯开源的 [WeKnora](https://github.com/Tencent/WeKnora)（MIT 许可）二次开发：保留其文档解析、检索与知识图谱等基础能力，移除了对话、智能体、沙箱、外部数据源同步、联网搜索、多空间协作与桌面端等功能，新增部门权限、受控发布、审计与 MCP 连接器授权。上游版权与第三方声明见 [LICENSE](LICENSE) 与 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
