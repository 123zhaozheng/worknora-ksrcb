# 昆小知应用连接器

员工通过 Web 登录后，选择一个或多个普通文档库和允许应用使用的工具。每个连接有独立凭据，有效期 7 天。应用名称供员工辨认，持有凭据的进程才能调用。令牌只在发放时显示一次，服务端保存摘要。请使用 HTTPS，避免将令牌写入 URL、日志或工单。

## 每次调用的边界

| 库 | 可以授权的操作 |
|---|---|
| 本人创建、未共享的个人库 `personal` | 已勾选的个人库读工具及应用草稿工具 |
| 本人创建、已共享的个人库 `personal` | 已勾选的个人库读工具，库信息带 `read_only: true` |
| 其他租户共享给我的库 `published` | 知识空间当前有效权限至少为 `read` 时，可用已勾选的共享库读工具 |

**个人库只要有一项有效共享就禁止应用写入。** `bank_kb_grants` 中该库的用户、组、部门、广场授权都计入，包括 `search_only`。部门或广场申请本身不生效，以落地的授权为准。原生组织共享还要求 `kb_shares` 和组织均未删除，来源租户仍在组织中。原生组织共享在此用于限制写入，不增加可读取的外部库。

发放时，若没有可写的个人库却申请了写工具，服务端会拒绝。混合连接逐库分配工具，只给未共享的个人库发放申请的写工具。每个库至少需要一项适用的业务工具。后续共享会立即阻止下一次写入。全部共享解除后，只有原来已经获准的子授权才可能恢复写入。管理回执的 `tools` 记录发放范围，`read_only` 标记当前共享中的个人库，实际可用工具以实时检查为准。

`tools/list` 只展示目前至少有一个库允许使用的工具。执行时仍逐库核验连接、子授权、员工、租户、成员状态和库权限。个人库要求本人所属租户、本人创建、有效成员角色为 `owner`、`admin` 或 `contributor`。临时库、已删除库和非普通文档库均不开放。外部库按知识空间当前权限计算，退组、降级或撤权后若低于 `read`，该库立即退出可用范围。其他库仍可用。已被应用读走的数据无法追回。

## 工具与文档

| 个人库 | 外部共享库 | 行为 |
|---|---|---|
| `list_knowledge_bases` | 多库连接共用 | 多库连接可列出当前可用的已选库。旧单库授权只返回本库，须单独勾选 |
| `list_documents` | `list_published_documents` | 每页至多 30 条标题及文档 ID |
| `grep_chunks` | `search_published` | 用 `query` 在文本块中做字面检索，`%`、`_`、`!` 均按原字符匹配。每库每页至多 15 条，每条至多 1,000 字符 |
| `read_document` | `read_published_excerpt` | 按 `document_id` 读取派生文本，每页至多 5 段，每段至多 4,000 字符 |
| `add_document` | 无 | 用 `title` 和 `content` 新建纯文本 Markdown 草稿，初始版本为 1。草稿禁用，尚未索引或发布 |
| `update_document` | 无 | 提交 `document_id`、`expected_revision`、`title` 和 `content`，成功后版本加一 |
| `delete_document` | 无 | 提交 `document_id`、`expected_revision`，软删除草稿并移除归属记录 |

列文档、检索和阅读共用 `types.CurrentDocuments`，按上海日期在分页前过滤生效、失效、撤回和替代状态。只返回已启用、解析完成且有就绪文本块的文件和明确发布的手写文档。`page` 默认 1，最多 100。检索不调用模型。工具不提供原件、下载地址、附件、Wiki、FAQ、上传或发布。

修改和删除只允许操作本用户、本库、本次授权创建的草稿。相同应用名的另一条授权也不能接管。服务端用 `bank_connector_drafts` 核对授权 ID、版本和记录的修改时间，同时核对原生文档渠道、状态、版本及转移标记。人工修改、发布、转移或版本冲突后拒绝操作。草稿正文不接受链接、嵌入资源或 HTML。

## 接口与选库

管理接口前缀为 `/api/v1/bank/connector-grants`，仅接受员工 Web 身份。

- `GET /libraries` 返回可选库。`GET /eligible-libraries` 保留旧版外部共享库列表。装配 v2 工具运行时后，`/libraries` 返回逐库最大能力预览，供管理页展示；未装配时保持旧形状。
- `GET /connections` 包含多库连接和旧单库授权。`POST /connections` 接受旧版的 `app_name`、`kb_ids`（1 至 50 个不同的库）和 `tools`，也接受显式 `schema_version: 2` 的逐库授权请求。`DELETE /connections/:id` 可撤销两种授权。
- 旧单库接口仍在前缀根路径提供 `GET` 和 `POST`。创建参数为 `app_name`、`kb_id`、`tools` 和可选的 `scope_kind`，默认 `personal`。`DELETE /:id` 撤销单库授权。
- 应用用 Streamable HTTP `POST /bank-mcp/:id`，凭据仅放在 `Authorization: Bearer` 请求头。拒绝带 `Origin` 或 URL 查询参数的请求。每个授权每分钟限 60 次，不提供独立 SSE 订阅或持久会话。

多库连接只发放一个令牌，每库有独立子授权。工具可指定 `kb_id` 限定目标，未指定时列表和检索按同类库分组，阅读按文档定位，修改和删除按草稿归属定位。有多个个人库时，`add_document` 必须指定 `kb_id`，即使当前只有一个可写库也一样。新建的库不会自动加入已有连接。

## v2 逐库授权与工具运行时

只有通过 `NewWithTools(db, space, chunks)` 同时装配银行空间服务和正文块读取器时，才允许签发和运行 v2；`New(db)` 保留旧单库、旧多库路由及响应形状。旧连接没有 v2 标记，不会自动升级或获得新模式；v2 连接在 `bank_connector_connection_v2` 与 `bank_connector_grant_policies` 中保存显式协议版本和逐库意图，旧 `tools` 列只写不可识别的 `schema_version=2` 标记，使旧程序失败关闭。

`POST /connections` 的 v2 请求必须显式提交：

```json
{
  "schema_version": 2,
  "app_name": "分析助手",
  "libraries": [
    {
      "kb_id": "知识库 UUID",
      "actions": ["list_documents", "search_knowledge", "read_document"],
      "modes": ["keyword", "literal"],
      "allow_rerank": false
    }
  ]
}
```

旧建连请求体上限保持 8,192 字节；v2 请求体上限为 32,768 字节。拒绝重复 JSON 键、`schema_version: 1`、与 `kb_ids`/`tools` 混填、未知或大小写不符的字段、空动作、重复库或重复动作/模式、未知动作/模式、检索与模式不一致，以及不满足重排条件的请求。首版动作只有 `list_documents`、`search_knowledge`、`read_document`、`add_document`、`update_document`，`delete_document` 和原件动作不开放；`list_knowledge_bases` 为隐含目录动作。`scope_kind` 由服务端按真实来源判定，已发布库禁止写动作，已共享个人库也拒绝写入签发；共享发生后下一次执行立即去除写权。整单在事务中创建，任一库不合格则全部回滚。

`GET /libraries` 在 v2 装配后逐库返回 `schema_version: 2`、`allowed_actions`、`available_modes` 和 `rerank_available`，表示按当前身份与索引/模型条件、模拟最大授权意图计算出的可展示能力。`GET /connections` 对旧连接保留旧形状，对 v2 连接返回顶层 `schema_version: 2`，每库的 `actions`、`modes`、`allow_rerank` 是持久化意图，`allowed_actions`、`available_modes`、`rerank_available` 是本次读取时的实时能力；已撤销或到期的连接仍显示意图，实时能力为空。管理页展示不授权，执行时始终由服务端重核父连接、员工状态、子授权、实时库范围和输出条件。

v2 MCP 仍使用 `POST /bank-mcp/:id` 与 Bearer 凭据。认证后按落库协议版本分派：旧单库、旧多库和 v2 各自绑定旧 schema 或 `bankspace.ToolSession` 的四读 schema，同名 `read_document` 不会跨协议复用参数。`tools/list` 每次按当前实时有效子授权取并集，至少保留 `list_knowledge_bases`；`list_documents`、`search_knowledge`、`read_document` 直接交给 `bankspace.ToolSession`，参数、模式、句柄、检索和后续重核使用同一实现。读取请求不持有行锁，成功结果在交付前再次调用 `Verify` 并写入审计；期间撤销、降权、共享或文档变化都会使结果失败关闭。

v2 的 `add_document(kb_id, title, content)` 和 `update_document(document_id, expected_revision, title, content)` 默认关闭，只有明确授权且当前本人未共享个人库可用时才出现在发现清单中。`kb_id` 必须是 `list_knowledge_bases` 返回的短期库句柄。新建和更新复用旧草稿业务写入与 `bank_connector_drafts` 归属校验；返回的 `document_id` 是 10 分钟有效的 HMAC 句柄（`bkd1_`），绑定连接及其所属员工、子授权、库、原始文档和版本，不返回原始 UUID。更新严格核对句柄内版本、调用方 `expected_revision` 及落库修改时间，成功后返回绑定新版本的句柄；旧句柄、跨连接句柄、原始 UUID、共享后的库和已撤销连接均拒绝。写入与成功审计在同一事务提交，审计无法落库时草稿写入回滚。

## 服务端审计

`bank_connector_events` 沿用原表结构；v2 详细尝试同时写入 `bank_connector_tool_events`，记录连接、子授权、库、动作、模式、结果和脱敏 JSON 元数据，不记录查询词、正文、令牌或可兑换句柄。管理发放、撤销、MCP 工具发现和调用使用服务端生成的 `X-Connector-Request-ID`。为容纳同一请求逐库产生的事件，事件 ID 的前 32 个字符与请求 ID 相同，末 4 位为十六进制序号。请按前缀核对，回滚后写入的失败事件序号可能不为零。

成功的发放、撤销和工具操作与审计同事务提交。多库请求按实际访问的子授权记录成功事件，包含结果为空的检索。任一成功事件写入异常或影响行数不为 1，整次操作回滚，不返回已读内容。工具发现无法记录时返回空清单。

失败后单独尝试写入一条 `failed:` 开头的最小事件，关联单库授权或父连接。只记录受控动作名，未知工具统一为 `unknown`。只有能匹配凭据摘要的请求才能归到该应用。伪造令牌不会给其他用户记账。数据库或事件表本身不可写时，失败记录也可能无法保存。事件不存请求参数、查询词、正文、令牌、摘要或异常原文。连接器关闭 SQL 和 MCP 传输日志，宿主私密路由跳过请求与响应正文。

将下面的示例 UUID 换成响应头里的请求 ID，即可在 SQLite 或 PostgreSQL 核对用户、应用、连接和实际访问库。父连接级事件的 `kb_id` 为空。排查时保留授权和连接记录，避免丢失关联。

```sql
SELECT e.id, e.occurred_at, e.action, e.grant_id,
       COALESCE(g.tenant_id, p.tenant_id) AS tenant_id,
       COALESCE(g.user_id, p.user_id) AS user_id,
       COALESCE(g.app_name, p.app_name) AS app_name,
       COALESCE(g.connection_id, p.id) AS connection_id, g.kb_id
FROM bank_connector_events e
LEFT JOIN bank_connector_grants g ON g.id = e.grant_id
LEFT JOIN bank_connector_connections p ON p.id = e.grant_id
WHERE substr(e.id, 1, 32) = substr('11111111-1111-4111-8111-111111110000', 1, 32)
ORDER BY e.id;
```

## 验证

在仓库根目录执行 `go test -tags sqlite_fts5 -count=1 -v ./internal/bankconnector`。SQLite 使用临时文件。设置 `KXZ_CONNECTOR_TEST_PG_DSN` 指向允许创建和清理随机 schema 的隔离 PostgreSQL 测试库即可同时跑双库，未设置时跳过 PostgreSQL。测试使用合成资料、GORM、Gin 和 MCP SDK，无需外部模型或生产凭据。
