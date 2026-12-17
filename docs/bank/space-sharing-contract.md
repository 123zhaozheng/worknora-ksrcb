# 知识空间与共享权限契约（v1）

> 本文件是四个并行实现方共同遵守的唯一契约。后端照此实现，前端照此调用（`frontend/src/api/bankSpace.ts` 是它的 TS 映射）。
> 原生 WeKnora 的知识库、文档解析、嵌入、检索、对话链路**保持不变**；本契约只在「谁能访问、能做到哪一级」上做加法，并替换掉旧的受控库 / 策略 JSON 体系。

## 1. 核心模型

### 1.1 三层空间
| 空间 `space` | 物理归属 | 谁可见 |
| --- | --- | --- |
| `personal` 个人知识库 | 用户自己的原生租户（注册时已创建的「XX的个人资料」租户） | 本人 + 被授权的人/用户组 + 已共享到的部门 + 已发布到广场后的全行 |
| `department` 部门知识库 | 部门专属原生租户（`bank_departments.tenant_id`，首次需要时由后端创建，名为「<部门名>·部门空间」） | 部门管理员（管理）+ 部门成员（按默认级别）+ 额外授权 |
| `plaza` 共享知识广场 | 不搬家；仍在原租户，只是多了一条 `subject_type=plaza` 的授权 | 全行所有在职成员 |

「部门知识库」页面展示：部门租户里的库 **以及** 经审批共享到我所在部门的个人库。「广场」展示所有带 plaza 授权的库。

### 1.2 访问级别（从低到高，后者包含前者）
| `level` | 中文 | 能力 |
| --- | --- | --- |
| `search_only` | 仅检索 | 对话/检索可命中并引用切片；可看库名与文档标题列表；**不能**预览原文、查看文档全文/切片列表、下载 |
| `read` | 可阅读 | + 在线预览原文、文档详情 |
| `download` | 可下载 | 行内允许下载。实际下载还须通过原生租户角色、跨租户 Editor 校验与本库输出限制 |
| `edit` | 可编辑 | + 上传、修改、删除文档（原生 Editor） |
| `manage` | 管理（只出现在 `my_level`，不可授予） | 库主人 / 部门知识库的部门管理员：可改共享设置 |

附加开关：`watermark`（预览加水印，前端渲染）、`reshare`（被授权者可再授权给人/用户组，最高到自己的级别，且不能申请部门/广场）。

### 1.3 授权主体 `subject_type`
`user` · `group`（用户组，个人维护） · `department` · `plaza`。
- 授权给 `user` / `group`：库主人或 `reshare` 持有者直接生效，**无需审批**。
- 共享到 `department`：生成共享申请 → 目标部门的部门管理员审批。
- 发布到 `plaza`：勾选一篇或多篇文档，一次提交产生一条申请，系统管理员一次通过或驳回整批。仅批准的文档版本通过广场生效，后续新增或修订须另提申请；已有独立授权仍按其权限访问。广场不允许再次转授整库。广场级别不得高于管理员设置的 `plaza_max_level`；`plaza_watermark=true` 时广场授权强制加水印。
- 有效级别 = 该用户经由 user / 所在 group / 所在 department / plaza 各授权中的**最高**级别；库主人恒为 `manage`。

### 1.4 审批路由
- 注册：`registration_requires_approval=false` → 立即开通。为 `true` 时：`approver_rule=department_first` 且目标部门有管理员 → 部门管理员；否则 → 系统管理员。
- 部门共享：目标部门有管理员 → 部门管理员；没有 → 系统管理员。
- 广场发布：系统管理员。
- 超时转交：`escalate_after_days>0` 时，等待部门管理员超过 N 个**自然日**仍未处理的申请，同时出现在系统管理员的「待我审批」里（`escalated=true`），任一方处理即结束。读取时计算，不需要定时任务。
- 审批人可以**降低**申请的级别、关闭下载、强制水印后再通过；不能提高。
- 申请人可撤回 `pending` 的申请。

### 1.5 身份
- 系统管理员：`users.is_system_admin=true`（沿用）。
- 部门管理员：`bank_department_admins` 表，一个部门可多人，由系统管理员设置。
- 部门归属：`bank_members(user_id → department_id)`，注册时选择；系统管理员可调整。

## 2. 数据表（新迁移：PostgreSQL `migrations/versioned/000146_*`，SQLite `migrations/sqlite/000062_*`）
```
bank_settings(id=1, registration_requires_approval bool default true, approver_rule varchar default 'department_first',
  escalate_after_days int default 3, plaza_max_level varchar default 'read', plaza_watermark bool default true,
  department_default_level varchar default 'read', updated_at, updated_by)
bank_departments  + tenant_id BIGINT NULL            -- 部门空间租户
bank_department_admins(department_id, user_id, PK(department_id,user_id))
bank_members(user_id PK → users.id, department_id → bank_departments.id, joined_at)   -- 从已批准的 bank_enrollments 回填
bank_user_groups(id, owner_user_id, name, created_at, UNIQUE(owner_user_id,name))
bank_user_group_members(group_id, user_id, role 'maintainer'|'member', PK(group_id,user_id))
bank_kb_grants(id, kb_id, owner_tenant_id, subject_type, subject_id, level, watermark, reshare, category NULL,
  created_by, created_at, UNIQUE(kb_id,subject_type,subject_id))
bank_share_requests(id, kind 'department_share'|'plaza_publish', status 'pending'|'approved'|'rejected'|'withdrawn',
  kb_id, applicant_user_id, department_id NULL, level, watermark, reshare, category NULL, note NULL,
  decided_level NULL, comment NULL, created_at, decided_at NULL, decided_by NULL)
bank_enrollments  + comment NULL                       -- 注册申请沿用，审批人按 §1.4 计算
```
同一迁移删除旧体系表：`bank_access_libraries, bank_access_policies, bank_access_events, bank_enrolled_readers, bank_reader_changes` 及相关触发器/函数、`bank_publication*`。保留 `bank_installation, bank_departments, bank_enrollments` 与连接器表。旧受控库的原生 KB 行不删，迁移后作为其所在租户的普通库。

## 3. HTTP 接口
统一前缀 `/api/v1/bank/space`，需原生 Web 登录（不接受 API Key / MCP），返回 `{ "success": true, "data": ... }`；错误 `{success:false, message}`，403 无权限、404 不存在、409 状态已变化、400 参数错误。时间均为 RFC3339。

### 3.1 我
`GET /me` → `Me { user_id, name, email, department: Dept|null, is_system_admin, administered_departments: Dept[], pending_approvals: int }`

### 3.2 注册（不需登录，前缀 `/api/v1/bank/registration`）
- `GET /options` → `{ stage:'first_admin'|'employee'|'setup_locked', requires_approval: bool, departments: [{id,name,has_admin}] }`
- 注册仍走原生 `POST /api/v1/auth/register`（body 增加 `department_id`），返回 `{ success, registration_status: 'first_admin'|'active'|'pending', application_id?, approver?: {kind:'department_admin'|'system_admin', department_name?} }`。`active`/`first_admin` 时与原生注册一样可直接登录。
- `GET /applications/:id` → `{ id, status:'pending'|'approved'|'rejected', username, department_name, approver:{kind,department_name?}, created_at, decided_at?, comment? }`（id 为不可猜测 UUID）

### 3.3 知识库总览与列表
- `GET /libraries/overview` → `{ personal: Section, department: Section & {department: Dept|null}, plaza: Section, recent: LibrarySummary[] }`，`Section = {total, items: LibrarySummary[] /*最多5*/}`
- `GET /libraries?space=personal|department|plaza&q=&category=&sort=updated|popular|name&page=1&page_size=24` → `{ total, items: LibrarySummary[] }`
- `LibrarySummary { kb_id, name, description, type:'document'|'faq', space, owner:{user_id?, name, department_name?}, document_count, updated_at, my_level: AccessLevel, watermark, category?, share_state:{ grant_count, department:'none'|'pending'|'shared', plaza:'none'|'pending'|'published' } }`
- `POST /libraries/department` `{name, description?}` → `{kb_id}`；仅部门管理员；在本部门空间租户创建原生文档库，并自动加一条 `department` 授权（级别 = `department_default_level`）。
- 个人库创建沿用原生创建接口。

### 3.4 单库访问
- `GET /libraries/:kb_id/my-access` → `{ level: AccessLevel, watermark, can_preview, can_download, can_edit, can_manage, can_govern?, can_print, output?, parsed_only?, notices?, labels?, has_managed?, native_only? }`。`can_govern` 仅可管理文档库返回。`parsed_only` 表示原件受限。下载取行内授权、租户角色、原生下载校验和本库限制的交集。`native_only` 表示仅通过原生组织共享访问，沿用原有权限，不能管理行内治理。
- `GET /libraries/:kb_id/governance` 返回原有 `policy`、治理设置 `governance` 和有序密级 `labels`。只有管理者可读写。`PUT /libraries/:kb_id/documents/policy` 可附带完整的 `governance`，与原策略、可选的存量扫描和事件同事务保存。`expected` 或 `governance.revision` 过时返回 409。旧请求省略 `governance` 时保留已有配置。
- `POST /libraries/:kb_id/governance/documents` 按 `ids` 批量返回当前可见文档的标注与提示，每次最多 100 份。仅编辑和管理者收到敏感提示。`review_only` 用于周期队列，不触发敏感扫描。库摘要 `review_enabled` 仅开放给已启用周期提醒的可编辑库，`classified` 标识密级管理。
- `PUT /libraries/:kb_id/governance/documents/:doc` 接受 `revision`、`config_revision`、`updated_at` 以及 `classification` 或 `reviewed: true`，仅限编辑及以上。`POST /libraries/:kb_id/governance/documents/:doc/print` 携带阅读时的 `updated_at`，按现有访问级别、文档可见性和库策略重新校验应用内打印。
- `GET /libraries/:kb_id/access` → `{ kb_id, name, space, my_level, can_manage, can_reshare, grants: Grant[], department_request: ShareRequest|null, plaza_request: ShareRequest|null, policy:{ plaza_max_level, plaza_watermark } }`
  - `grants` 含 user/group/department/plaza 四类已生效授权；`*_request` 为最近一次该类申请（任意状态），没有则 null。
- `Grant { id, subject:{type, id, name, detail?}, level, watermark, reshare, category?, created_by_name, created_at }`（detail：用户的部门名 / 用户组人数 / 部门人数）
- `POST /libraries/:kb_id/grants` `{subject_type:'user'|'group', subject_id, level, watermark, reshare}` → Grant（存在则覆盖）
- `PATCH /libraries/:kb_id/grants/:grant_id` `{level?, watermark?, reshare?}` → Grant（department/plaza 授权仅库主人可降级/修改开关；不能升级超过审批级别）
- `DELETE /libraries/:kb_id/grants/:grant_id`（取消部门共享 / 下架广场也用它）
- `GET /libraries/:kb_id/plaza-documents` → `{id,title,revision,updated_at}[]`。仅库管理者可选；仅含当前可读、解析完成、尚未发布的版本。
- `POST /libraries/:kb_id/share-requests` `{target:'department'|'plaza', department_id?, level, watermark, reshare, category?, note?, documents?:{id,revision,updated_at}[]}` → ShareRequest。广场申请必传非空、不重复的版本清单；部门共享维持原语义。同一库同一目标已有 pending 则 409。提交与审批均复验，任何成员失效、修改、缺失或下架则整批 409，撤回或退回后重提。追加批次沿用已有授权，不改分类、权限或水印。
- 存量迁移：SQLite 71 / PostgreSQL 155 不推定历史已批范围。原广场授权、申请记录和文档保留，原广场读者看到库卡片但没有可读文档，直到管理者重提并由管理员通过具体批次；独立授权不受此迁移影响。历史待审无清单，须撤回或驳回后重提。见 [切换预检](plaza-batch-cutover.md)。
- `POST /share-requests/:id/withdraw` → ShareRequest

### 3.5 目录
- `GET /directory/users?q=&limit=20` → `[{user_id, name, email, department_name}]`（仅在职）
- `GET /directory/departments` → `[{id, name, member_count, admins:[{user_id,name}]}]`（仅启用）

### 3.6 用户组（个人维护）
- `GET /groups` → `[{id, name, member_count, my_role:'owner'|'maintainer'|'member', owner_name, updated_at}]`
- `POST /groups` `{name}` → 组；`PATCH /groups/:id` `{name}`（owner/maintainer）；`DELETE /groups/:id`（owner）
- `GET /groups/:id` → `{id, name, owner:{user_id,name,department_name?}, my_role, created_at, members:[{user_id,name,department_name?,role}], libraries:[{kb_id,name,level}]}`
  - 仅组主、维护者、组员可见。组主和成员均显示查询时的有效部门；未分配、部门停用或账号失效时省略部门，界面显示「—」，不以邮箱或当前登录人的资料代替。
- `POST /groups/:id/members` `{user_id, role}` → 更新后的组详情；`PATCH /groups/:id/members/:user_id` `{role}`；`DELETE /groups/:id/members/:user_id`（owner/maintainer；owner 本人恒在组内，不出现在可删列表）

### 3.7 审批中心
- `GET /approvals?box=todo|mine|done&kind=registration|department_share|plaza_publish&q=` → `{ counts:{todo, registration, department_share, plaza_publish}, items: ApprovalItem[] }`
  - `todo` 我有权处理的 pending；`mine` 我发起的；`done` 我处理过的。
- `ApprovalItem { id, kind, status, title, applicant:{user_id?, name, department_name?}, target_name?, level?, created_at, escalated }`
- `GET /approvals/:kind/:id` → `ApprovalDetail`：共享类 = `ShareRequest`；注册类 = `{ id, kind:'registration', status, username, email, department:{id,name}, approver, created_at, decided_at?, comment?, timeline }`
- `ShareRequest { id, kind, status, is_append?, documents?:{id,title,revision,updated_at}[], kb:{id, name, document_count, owner_name}, applicant:{user_id,name,department_name}, target:{department_id?, department_name?, member_count?}, level, watermark, reshare, category?, note?, decided_level?, comment?, approver:{kind, names:[]}, escalated, created_at, decided_at?, decided_by_name?, timeline: TimelineStep[] }`
- `TimelineStep { label, actor_name?, at?, state:'done'|'current'|'waiting'|'rejected' }`
- `POST /approvals/:kind/:id/approve` `{comment?, level?, watermark?, allow_download?}`（只能降级）；`POST /approvals/:kind/:id/reject` `{comment}`（必填）

### 3.8 系统管理（仅系统管理员，前缀 `/api/v1/bank/space/admin`）
- `GET|PUT /settings` ↔ `{ registration_requires_approval, approver_rule:'department_first'|'system_admin_only', escalate_after_days:0|1|2|3|5|7, plaza_max_level:'search_only'|'read'|'download', plaza_watermark, department_default_level:'search_only'|'read'|'download' }`
- `GET /departments` → `[{id, name, enabled, member_count, admins:[{user_id,name}]}]`；`POST /departments` `{name}`；`PATCH /departments/:id` `{name?, enabled?}`；`PUT /departments/:id/admins` `{user_ids: string[]}`
- `GET /members?q=&department_id=&roles=&status=&page=&page_size=` → `{total, items:[{user_id, name, email, department: Dept|null, is_system_admin, is_department_admin, active, created_at}]}`。角色 roles 可选 system、department、member（逗号分隔，任一匹配；member 指非系统管理员且未担任部门管理员）；状态 status 可选 active 或 inactive。角色、状态、所属部门及姓名/邮箱关键词以“且”组合，服务端先筛选再计数分页，同一人只计一次。`PATCH /members/:user_id` `{department_id?, active?}`

## 4. 权限落点（后端）
1. **原生共享解析装饰器**：包装 `KBShareLookup.CheckTenantKBPermission`（`service.NewKBShareService` 的实现），结果 = max(原生协作机构结果, 本契约授权映射)：`search_only|read|download → viewer`，`edit → editor`，`manage → admin`。这样原生的跨租户详情、检索、对话、编辑链路无需改动即可识别新授权。
2. **共享库枚举**：原生「全部知识库」检索 / 对话 fanout 用到的共享库列表（`ListSharedKnowledgeBases` 一类）必须包含经新授权可访问的库。
3. **级别闸门**：对非本租户的库，原文预览 / 文档详情正文 / 切片列表 / 原文件代理 → 需要 `read`；原文件下载 → 需要 `download`。`search_only` 用户调用返回 403 `{message:"仅检索权限，无法查看原文"}`。
4. **再授权**：只有 `manage` 或 `reshare=true` 的持有者可调用 §3.4 grants 写接口，授予级别 ≤ 自己的级别。
5. API Key / MCP / 委托执行路径：不因本契约获得任何新增访问（与旧约束一致）。连接器（`bankconnector`）的可选库改为「当前用户有效级别 ≥ read 的库」。

## 5. 前端路由名（由 Shell 负责注册，其他方直接 `router.push({name})`）
| name | path | 组件 | 负责方 |
| --- | --- | --- | --- |
| `home` | `/platform/home` | `views/home/HomeDashboard.vue` | Shell |
| `spaceLibraries` | `/platform/spaces/:space(personal|department)` | `views/spaces/SpaceLibraries.vue` | Shell |
| `plaza` | `/platform/plaza` | `views/plaza/KnowledgePlaza.vue` | Shell |
| `knowledgeBaseDetail` | 沿用 `/platform/knowledge-bases/:kbId`，`?tab=access` 打开访问与共享 | 原生 + `views/knowledge/access/KnowledgeAccessPanel.vue` | 共享 |
| `userGroups` | `/platform/groups/:groupId?` | `views/groups/UserGroups.vue` | 共享 |
| `approvals` | `/platform/approvals/:kind?/:id?` | `views/approvals/ApprovalCenter.vue` | 注册与管理 |
| `register` | `/register` | `views/auth/Register.vue` | 注册与管理 |
| `registrationStatus` | `/register/status/:id` | `views/auth/RegistrationStatus.vue` | 注册与管理 |
| `settings` | 沿用，`?section=bank-registration|bank-departments|bank-members` | `views/settings/bank/*` | 注册与管理 |

`/` 与旧 `knowledgeBaseList` 入口重定向到 `home`。

## 6. 视觉约定
- 只用 TDesign Vue Next 组件和 `tdesign-icons-vue-next` 的单色线性图标；**禁止彩色图标、emoji、渐变、插画式图标块**。状态与层级用组件表达：`t-tag`（variant light/outline）、状态点、`t-steps`、时间线、`t-radio-group variant="default-filled"` 分段控件、`t-switch`、描述列表、细分割线。
- 权限级别统一用 `components/bank/AccessLevelTag.vue`；共享状态统一用 `components/bank/ShareStateDot.vue`；空间统一用 `components/bank/SpaceLabel.vue`。不要另造同类组件。
- 颜色 / 间距 / 圆角只用 `theme.css` 里的 `--app-*` 与 `--td-*` 变量。
- 效果图的提示词（即页面规格）在 `.selftest/mockups/tasks.json`。效果图可能有幻觉：与本契约冲突时以契约为准。
