# 银行版：首次开户与旧库升级

银行版没有预设管理员邮箱。第一个注册的账号不选部门、成为系统管理员，这是**一次性的安装步骤**，不是公共自助注册时的提权途径。员工注册须选部门并由管理员审批；不会因为声明了某个部门就获得文档权限。

## 全新数据库

1. 先配置独立的数据库和密钥。仅在部署负责人控制的机器和专用容器网络操作；暂时断开反向代理、负载均衡、SSH 转发及其他不受信任的网络入口。宿主回环不能隔离同机用户。正常对外的 `docker-compose.yml` 固定关闭首任开户；不要在它上面单独开放注册开关。
2. Compose **v2.24.4+**：首装覆盖文件移除 app 的宿主端口，仅将前端绑定到本机回环。不支持 `!override` 的旧版请升级；不要改成会追加公开端口的普通合并。全程使用最终部署相同的目录、项目名、数据库、密钥和卷。在 `.env` 中配置最终的 `COMPOSE_PROJECT_NAME` 或每次使用同一 `-p` 参数。
3. 首装前检查实际端口。不要把渲染的 Compose 配置发到日志中，它可能带密钥。
   ```sh
   docker compose -f docker-compose.yml -f compose.bank-bootstrap.yml config --quiet
   docker compose -f docker-compose.yml -f compose.bank-bootstrap.yml up -d --build
   docker compose -f docker-compose.yml -f compose.bank-bootstrap.yml ps
   ```
4. 在部署机打开 `http://127.0.0.1:17860`，用自己的邮箱和密码完成首任注册并登录。创建部门后，员工入口显示部门选择。完成后按正常配置重建容器，再开放受控业务入口：
   ```sh
   docker compose -f docker-compose.yml up -d
   ```
   已完成开户不能靠再次打开首装覆盖文件、换邮箱或删账号重领管理员。不要把首装覆盖文件留在持续部署命令中。

## 全行模型

单行独立部署时，首装前将 `config/bank-builtin-models.yaml.example` 复制为 `config/builtin_models.yaml`。按获批服务填写 `.env` 中 `BANK_TEXT_`、`BANK_VECTOR_`、`BANK_RERANK_` 各自的 `MODEL`、`PROVIDER`、`URL`，核对模板中的向量维度。模板不含凭据。每种用途保留一个默认项，ID 在部署内保持唯一、稳定。若更换向量空间，使用新 ID 并重新建库入库。

首装和正常启动的 Compose 命令均在 `-f docker-compose.yml` 后追加 `-f compose.bank-models.yml`。首装保留 `-f compose.bank-bootstrap.yml`，首次启动使用 `AUTO_MIGRATE=true`。关闭自动迁移时不会自动加载模板。启动后检查日志无内置模型加载警告，再用首任 Admin 登录模型设置，确认三张“全行使用”卡片，通过原生编辑和凭据入口配置并验证。普通新增只在当前工作区生效。开放员工注册前重启验证配置保留，使用一份非敏感测试文件核对摘要、向量维度和重排调用。

Admin 编辑过的内置项由界面接管，重启不会被模板覆盖。不要随意删除模板中仍由 YAML 管理的条目。新库优先沿用工作区明确指定的用途模型，其次使用全行默认项，未声明默认时仅可自动选择唯一可用的同类内置模型。缺少或冲突时请 Admin 核对配置。现有库绑定不变。部门首次建库仍由平台按需建立独立租户。

## 旧库

保留原有管理员/员工、密钥、知识库及内部资料分区；不根据邮件地址、首个登录顺序或库的创建者自动推断权限。升级前从备份恢复演练，并分别用原管理员、员工、未获授权者检查。旧库中如果有用户却没有合法管理员，联系原部署管理员按单位恢复流程处理；这个入口不会领取遗留账号或代替治理审批。

Windows 本机另起一套带名字的自测实例，见[自测指南](windows-docker-selftest.md)。不要清旧的 Docker 卷来体验首装。
