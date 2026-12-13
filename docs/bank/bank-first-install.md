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

首装和正常启动的 Compose 命令均在 `-f docker-compose.yml` 后追加 `-f compose.bank-models.yml`。首装保留 `-f compose.bank-bootstrap.yml`，首次启动使用 `AUTO_MIGRATE=true`。关闭自动迁移时不会自动加载模板。启动后检查日志无内置模型加载警告，再用首任 Admin 登录“模型服务”，确认文本、向量和重排三个默认槽位，通过原生编辑和凭据入口逐项配置并检测。开放员工注册前重启验证配置保留，使用一份非敏感测试文件核对摘要、向量维度和重排调用。

Admin 编辑过的内置项由界面接管，重启不会被模板覆盖。不要随意删除模板中仍由 YAML 管理的条目。模型服务页区分全行可用与全行默认。管理员可以从已检测通过的同用途内置项中切换默认，普通新增模型仅限当前工作区。更改密钥后重新检测。首次切换前请核对三项选择，保存时三项一起生效。

昆小知快捷建库和首页提问优先使用已保存的全行策略。未指定的用途沿用原工作区规则，建库依次尝试工作区明确选择、模板默认或唯一活动内置项。缺少或冲突时请 Admin 核对配置。现有库的文本和向量绑定不变。部门首次建库仍由平台按需建立独立租户。向量模型或维度变化时请使用新的模型 ID 和新库重新入库。

## 获批网关发现

模型页和建库预览按需打包 `@lobehub/icons-static-svg` 1.107.0 的原始单色 SVG。品牌标识归各商标权利人所有，仅用于辨识，不表示合作或背书。自定义连接使用通用图标，浏览器无需访问图标 CDN。

发现功能默认关闭。运维人员先向网关方确认兼容的模型列表路径和 Bearer 认证方式，再将获批的服务前缀用英文逗号分隔，填入 `KXZ_MODEL_DISCOVERY_GATEWAYS`。标准 Compose 使用 `.env`。`compose.selftest.yml` 仅向 `app` 转发这个可选变量，默认值为空。Windows 自测使用当前实例的 `.env.selftest` 或 `.env.selftest.<实例名>`，保留原有密钥。配置变更后沿用原项目名、环境文件和覆盖文件，仅重新创建 `app` 容器。

以下示例中的两个前缀需要分别获批。

```dotenv
KXZ_MODEL_DISCOVERY_GATEWAYS=https://gateway.example.invalid,https://gateway.example.invalid/team-a/v1
```

第一项是 HTTPS 根地址，仅允许 `GET /models`。第二项只允许 `GET /team-a/v1/models`。服务端去掉前缀末尾的单个 `/` 再拼接 `/models`，不会自动补 `/v1` 或换路径重试。请勿在前缀中填写末尾的 `/models`、凭据、查询参数或片段。每项仍须符合部署的出站访问策略。正式环境使用 HTTPS。隔离测试中的 HTTP 地址必须带路径前缀，主机须在原生出站白名单内，且只能解析到内网或回环地址。

系统 Admin 可通过 `GET /api/v1/bank/space/admin/gateways` 核对生效名单。`data` 返回去重后的 `base_url` 和 `models_url` 对，顶层 `invalid_count` 统计未通过校验的非空配置项，不回显无效原文。读取名单不验证上游认证或连通性。

- `data` 为空且 `invalid_count` 为 0，表示未配置。检查 `app` 是否收到变量。
- `invalid_count` 大于 0，表示有无效项。核对前缀格式及出站策略。若 `data` 为空，表示全部无效，否则仍可使用列出的网关。

1. 系统 Admin 在「模型服务」核对获批的服务地址和完整发现路径，输入本次 API Key。`POST /api/v1/bank/space/admin/model-discovery` 仅接收 `base_url`、`models_url`、`api_key`。服务端重新核对两个地址与当前名单完全匹配后，仅用本次输入的 Key 请求一次，不读取已存凭据，不跟随重定向或自动翻页。
   请求超时为 10 秒，响应体上限为 1 MiB。`data.models` 返回最多 512 个去重后的有效模型 ID。若还有有效 ID 未返回，或上游用 `has_more: true`、非空字符串 `next`、`next_cursor`、`next_page_token` 提示有下一页，`data.truncated` 为 `true`。未列出某个 ID 时仍可手动配置并检测。
2. 逐项选用途，向量模型填写服务商声明的维度。列表仅表明有此模型，能力和维度以检测为准。只有第二次确认后才会通过原生接口为勾选的模型分别保存本次凭据并检测。保存成功而检测失败的项目仍在当前工作区，可修改、重测或删除。
3. 发现不会发布为全行模型或改默认。员工使用的全行模型仍按上节部署和选择。若要停用发现，移除该变量并重新创建应用容器。已保存的模型与凭据单独管理。

## 旧库

保留原有管理员/员工、密钥、知识库及内部资料分区；不根据邮件地址、首个登录顺序或库的创建者自动推断权限。升级前从备份恢复演练，并分别用原管理员、员工、未获授权者检查。旧库中如果有用户却没有合法管理员，联系原部署管理员按单位恢复流程处理；这个入口不会领取遗留账号或代替治理审批。

Windows 本机另起一套带名字的自测实例，见[自测指南](windows-docker-selftest.md)。不要清旧的 Docker 卷来体验首装。
