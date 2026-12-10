# Windows 上自测昆小知

适用 Docker Desktop 的 **Linux 容器**、Docker Compose v2（建议 v2.24 或更新）、Git 和 Windows PowerShell 5.1 或 PowerShell 7。第一次需联网下载构建工具、依赖及数据库镜像；Docker Desktop 的 Linux 磁盘、内存要能容纳 Go、前端和 DocReader/LibreOffice 的源码构建。本入口不是生产部署。

在一个**新目录**打开 PowerShell。已有同名测试目录时，请先核对其分支和改动，不要覆盖。不要在原来的工作目录里强制切换分支。

```powershell
git clone --branch main https://github.com/123zhaozheng/worknora-ksrcb.git D:\zzt\worknora-ksrcb-selftest
cd D:\zzt\worknora-ksrcb-selftest
powershell -NoProfile -ExecutionPolicy RemoteSigned -File .\scripts\windows-selftest.ps1
```

已有这份干净的自测克隆时，先 `git pull --ff-only`，再运行最后一行。脚本不会替你切分支、丢弃改动、清库或操作其他 Compose 项目。不要把真实行内文档、密钥放进构建目录。**只在自己的电脑上使用**：在有其他不受信任用户的共享机器上，loopback 和 Docker 控制权限并不能隔离用户。

**打开 [http://127.0.0.1:17860](http://127.0.0.1:17860)。** 首次注册时可使用脚本显示的随机测试邮箱，自选密码，领取本测试库的首个系统管理员身份；不是默认账号密码，其他邮箱不靠注册获得该身份。普通员工、部门管理员及可见库仍以当前租户成员和受信任的行内目录/授权为准；本入口不预置真实部门、伪造目录身份或授予全量访问。模型、向量化和外部解析器（例如 MinerU）请另行配置。启动后可先测试登录/退出、个人知识库和文件接收，不把“上传成功”当作“已向量化”。

| 启动内容 | 本机边界 |
| --- | --- |
| frontend、app、docreader 均从当前检出的源码构建；app 为 knowledge target，启用银行路由和角色校验 | 只有 Nginx 的 17860 绑定 127.0.0.1；不对局域网发布数据库、Redis、Go API 或解析端口 |
| PostgreSQL（含检索扩展）、Redis（含文档后台任务）、原件本地卷、DocReader 临时卷 | 独立项目 `kxz-selftest`，不用旧实例名称、端口或卷；当前入口不需要 S3 账号 |
| 独立 DocReader 提供原生解析，轻量构建不编入可选 Rust AnyDoc，不启动 Ollama、Claw、沙箱或独立 MCP 适配器 | 未挂载宿主 Docker socket；不会禁用银行授权或 MCP 的受控库保护 |

**脚本何时才显示 Ready？** 容器健康检查通过（包括数据库、Redis 和 DocReader），前端首页返回应用外壳，且从同一地址经 Nginx 访问的 `/api/v1/auth/config` 返回真实 JSON。它**没有**代用户走完部门授权、解析、语义检索或 MCP 联调。

```powershell
# 端口冲突时启动同一个测试项目，浏览器改用 17861
powershell -NoProfile -ExecutionPolicy RemoteSigned -File .\scripts\windows-selftest.ps1 -Port 17861
# 状态 / 停止（保留数据，后面再次运行启动命令即可）
.\scripts\windows-selftest.ps1 -Action status
.\scripts\windows-selftest.ps1 -Action stop
# 诊断：只看指定服务的最近日志。分享前先检查、脱敏；不要分享渲染后的完整 compose config
docker compose --project-name kxz-selftest --env-file .env.selftest -f compose.selftest.yml logs --tail=80 app docreader
```

每次启动复用本克隆根目录的 `.env.selftest`，不会读取通用 `.env`。它含本地随机生成的 JWT、数据库及 Redis 密码、加密/签名密钥，不提交、不打进 Docker 构建上下文；不要分享或删除。若已有测试卷但缺少密钥文件，脚本会停止，恢复原文件后重试。

**回退与保留数据**：自测启动由 Go 服务在独立 PostgreSQL 库执行迁移；不要接现网数据库。复制运行环境前应一起备份数据库、原件、队列和对应密钥，恢复到另一个隔离环境验证。旧代码会拒绝不认识的部门策略字段，新版本写入过这些字段后仅回退 Git 提交**不是数据库降级**。不要用 `down -v`、`docker volume prune` 当作修复。
