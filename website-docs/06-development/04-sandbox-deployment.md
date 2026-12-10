# 知识库版不部署沙箱

昆小知接入外部 Agent 的入口是**连接器**，不需要为上传、解析、检索、发布知识启动执行沙箱。此发行版不构建或发布通用、Cube、桌面或桌面 Cube 沙箱，不要挂载宿主 Docker socket。

知识版请看[部署说明](../../docs/bank/knowledge-profile.md)。历史上游沙箱的原理与部署手册保存在 [WeKnora v0.9.1](https://github.com/Tencent/WeKnora/tree/v0.9.1)；它们不是本项目的安装步骤。
