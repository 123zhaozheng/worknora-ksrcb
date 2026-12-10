# 在 Windows 上自测昆小知

使用 Docker Desktop（Linux 容器）、Compose v2.24.4 或更新、Git、Windows PowerShell 5.1 或 PowerShell 7。首次需要联网拉取依赖和基础镜像；不要把真实行内数据或密钥放进克隆目录。

## 新建一个不会动旧数据的测试实例

在新的 PowerShell 窗口运行。如果同名克隆已存在，先核对分支、改动和版本；只有干净的测试克隆才用 `git pull --ff-only`。不要覆盖工作目录或切换未提交的分支。

```powershell
git clone --branch main https://github.com/123zhaozheng/worknora-ksrcb.git D:\zzt\worknora-ksrcb-selftest
cd D:\zzt\worknora-ksrcb-selftest
.\scripts\windows-selftest.ps1 -Instance bank-review -Port 17861
```

打开 **http://127.0.0.1:17861**。在自己的单用户电脑上操作，不做端口转发。脚本不会创建账号，也没有预留的管理员邮箱或固定密码。

1. **第一位注册者**自己填写邮箱、密码，不选部门，成为系统管理员。同一个空库即使并发提交也只能产生一位首任管理员。
2. 管理员登录，建一个用于测试的部门。员工再注册，必须选择可用部门；管理员批准前不能登录。选择部门本身不等于获得该部门的文档阅读权。
3. 旧库继续使用原有账号、密钥、原件及授权。升级不是重新初始化：用已有管理员登录，不会把下一个注册者提升为管理员。不要为了试首注清理旧卷，另起有名字的实例即可。

| 你想检查 | 入口或判断依据 |
| --- | --- |
| 查看/停止此实例（不删卷） | `.\scripts\windows-selftest.ps1 -Instance bank-review -Port 17861 -Action status` 或 `-Action stop` |
| 回到原默认实例 | 用不带 `-Instance` 的脚本；原项目仍叫 `kxz-selftest`，默认端口仍是 17860；换端口不等于换数据库 |
| 验证正在运行的是银行版 | 脚本先检查容器健康，再检查首页和真实 `/api/v1/auth/config` 是否给出银行注册阶段。提示 `setup_locked` 时检查管理员/旧库，不用清库解锁 |
| 缺少 LLM、Embedding 或 MinerU 密钥 | 可以测试账户、审批和文件接收；上传成功、DocReader 健康或模拟解析结果不等于真实向量检索、OCR 或代理连通 |

启动 frontend、app（knowledge）、DocReader 三个源码镜像及 PostgreSQL、Redis；只有 Nginx 的指定端口绑定 `127.0.0.1`，数据库、队列、API、解析器不对局域网公开。不挂宿主 Docker socket，不需要 S3 或真实银行账号。复制克隆不代表复制卷。默认项目使用 `.env.selftest`，上面的具名实例使用 `.env.selftest.bank-review` 和 `kxz-selftest-bank-review` 的卷；这些文件包含实例独有的数据库、队列、加密及签名密钥。**不要提交、删除、共享或重新生成。** 旧设置文件中的测试邮箱无需清理，也不能用来提升现有账号。若已有卷但对应的密钥文件丢失，脚本会在生成新密钥前停止。查日志时指定项目和设置文件，不分享完整的 Compose 渲染结果。

**回退和升级演练：** 先备份数据库、原件、队列及对应的密钥，把备份恢复到另一个离线隔离实例再演练；只回退 Git 不是数据库降级。禁止使用 `down -v`、`volume prune` 或改库内角色绕过注册。正式行内首装见[首任管理员配置](bank-first-install.md)。
