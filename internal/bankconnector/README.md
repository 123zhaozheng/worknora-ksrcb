# 昆小知：只授权一个个人知识库给一个应用

员工在连接器中选择自己创建的非临时普通文档库、输入应用名称、勾选工具。每条授权是一个新的应用凭据，而不是员工登录态、部门账号或已有的原生 MCP 密钥。有效期 7 天；凭据只显示一次，列表只返回授权记录。工具访问始终同时受**本次勾选项、当前有效员工/成员身份、当前所有权和库类型**约束。撤销、成员降级、账号停用、知识库被删除后，新请求不再放行。

| 个人应用工具 | 实际边界 |
|---|---|
| list_knowledge_bases | 只返回这次授权的一个库 |
| list_documents | 已启用且有已就绪文本块的文件/已发布笔记；不含草稿、禁用或解析失败记录 |
| grep_chunks | 字面关键词匹配；不是语义检索，不用外部模型 |
| read_document | 分页读取已就绪文本片段，不返回原始文件地址或完整原始附件 |
| add_document | 新建本次连接自己的纯文本 Markdown 草稿；不索引、不发布，不接受链接、资源或附件 |
| update_document | 须提交当前版本号；仅能改本连接创建、尚未被人工修改或发布的草稿内容 |
| delete_document | 须提交当前版本号；仅能撤掉上行同范围的草稿，不能删除员工或其他应用的资料 |

“应用名称”只是显示文字，持有授权密钥的一方才是此连接的实际进程。不要共享密钥。此功能不是企业 SSO、应用签名认证或委托员工访问全库。公开网络须启用 HTTPS。普通应用连接不提供部门受控库、原件、下载、Wiki/FAQ、策略配置、上传或公开发布。专用路径与旧的原生 16 项工具并存；对旧 /mcp 的部署级保护未移除。没有在真实昆小智或银行环境测试。

## 接口

- 仅 Web 登录员工：GET/POST /api/v1/bank/connector-grants；DELETE /api/v1/bank/connector-grants/:id。
- 创建 JSON：kb_id、app_name（1–40 字）、tools（至少一项，无默认授权）。响应 data 包含 grant、path、一次性 token。撤销记录可查但不能继续使用。每名员工同时最多持有 100 条生效授权。
- 外部工具进程用标准 Streamable HTTP POST /bank-mcp/:id；凭据仅通过 Authorization: Bearer 请求头。URL 参数、浏览器跨域及旧密钥不接受。无服务端 SSE 订阅、无持久协议会话。60 次/分钟/授权。
- 除创建草稿外，修改/删除需要 document_id 和 expected_revision；人类可从原生知识库页面查看或发布。所有成功发放、撤销与工具调用通过同一个事务落最小审计记录；不持久化查询、正文或明文密钥到这些记录。失败不返回先前读到的资料。已被外部应用读取的数据不会被撤回。
- 测试：go test ./internal/bankconnector；同时提供 KXZ_CONNECTOR_TEST_PG_DSN（测试 PostgreSQL URL，仅一次性环境并允许创建/清理独立 schema）可运行同一 PostgreSQL 矩阵。使用真实 GORM、Gin、MCP SDK，合成数据，不需要模型 Key。一体化浏览器及 Windows Docker 验证另计。

## 共享给我的知识库（只读授权，scope_kind = published）

可选库为：不在本人租户、且本人在知识空间（docs/bank/space-sharing-contract.md）中的有效级别 ≥ `read` 的普通文档库
（GET /api/v1/bank/connector-grants/eligible-libraries）。创建时发送 `scope_kind: "published"` 与下列只读工具；每次调用都重新核验当前有效级别，
授权被撤销、降为「仅检索」、账号停用或库被删除后，后续调用即被拒绝。
- `list_published_documents`：列出已就绪文本的文档标题（分页）。
- `search_published`：字面关键词检索派生文本片段。
- `read_published_excerpt`：按 document_id 与 page 读取派生文本片段。
- 不提供附件、原文件地址、下载与任何写操作。迁移 000146/000062 会撤销旧「已发布部门资料」授权（它们绑定已退役的已登记读者）。

## 多库连接（连接器页面使用）

一个连接对应一个应用、一个地址和一个令牌，可覆盖多个知识库（个人库与获准转授的已发布资料可混选）。每个所选库在库内仍是一条独立的子授权，沿用上面两种授权各自的校验；连接本身只保存共享的地址与令牌哈希，子授权的凭据由连接令牌派生，从不单独显示。

- 接口：GET /api/v1/bank/connector-grants/libraries（当前可见、可开放的库）；GET/POST /api/v1/bank/connector-grants/connections；DELETE /api/v1/bank/connector-grants/connections/:id（也可撤销旧的单库授权）。
- 创建 JSON：app_name、kb_ids（1–50 个）、tools（各类库只取适用的工具；每个库至少要有一项可读工具）。
- 调用：同样是 POST /bank-mcp/:id。每个工具多一个可选参数 kb_id；不填时，列表与检索覆盖全部同类库并按库分组返回，阅读与修改会找到文档所在的库；add_document 在有多个个人库时必须指定 kb_id。list_knowledge_bases 列出当前仍可用的库。
- 之后新建的库不会自动加入连接；某个库失去权限只影响该库，其余库照常可用。
