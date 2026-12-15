# 昆小知模型服务重构方案（服务商式管理 + 向量保护）

> **实施状态（2026-12-15 补充）**
>
> - M5（`f6e39b404`）、M6（`f5464d1bd`）、M7（`885ca4262`）已提交。M8 已取消，当前没有存量库向量迁移实现或入口。
> - D2 已完成 `bank_model_profile` 的温度、Top-P 持久化与回显。温度和 Top-P 仅对昆小知员工问答生效，回答基于授权引用及全行默认对话模型生成，原文摘答仍保留，模型未生成回答时以原文摘答回退。视觉模型支持保存前合成图候选检测（兼容受支持的 Chat Completions 或 OpenAI Responses 视觉协议），保存后使用实际视觉客户端复测，请求成功且返回非空文本判定通过。
> - 空连接保存密钥时，即使尚无模型也会以 AES-GCM 加密落库；`SYSTEM_AES_KEY` 须为 32 字节并在重启和实例间保持一致。旧版本仅在进程内存中暂存的密钥升级时不会迁移，如已丢失需重新保存；建首个模型后使用同地址模型凭据。已配置密钥后，管理界面会锁定地址，防止跨地址复用。下文为定版历史方案原文，实施口径以当前代码及首装、权限文档为准。

2026-12-15 · 基线 `756a51faf` · 输入：bee-a/b/c 验收报告、本仓库代码只读复核 · 本文只含方案，未改代码 · 第九节四项决策已于 12-15 定版，实施交由 pi 蜂群按 M0–M9 分批

**一句话：** 把模型页改成「顶部用途槽位 + 左侧服务商列表 + 右侧服务商详情」三段式。服务商（连接）成为昆小知层的一等对象，统一管理地址、密钥、启用状态和其下模型；向量模型的身份字段一旦被知识库使用即锁定，换全行默认向量模型必须二次确认，存量库只能走「新库 + 重新嵌入」迁移，绝不原地静默改写。

> 参考图 `D:/zzt/aws-quick-study/model-service-reference.png` 在本机不存在（该目录下只有 `round4`–`round12`、`e2e-20261215`、`sendq`），本文按需求描述与 Cherry Studio 的通用布局设计。拿到图后在 M5 批次开工前对齐一次视觉细节即可，结构不受影响。

---

## 一、ABC 报告核对结论

核对方式：用 Serena 读三份报告，对其中的代码断言逐条回到源码确认（行号为当前 HEAD，0 基转 1 基后与报告一致）。

**级别：** P0 必须先修、阻断上线；P1 本轮重构前或首批修；P2 随重构修；P3 记录、择机处理。

### 1.1 bee-a（端到端点击）

| 编号 | 报告结论 | 核对 | 级别 / 去向 |
| --- | --- | --- | --- |
| A1 | 登录、注册页交互正常，263 条响应全 2xx，无控制台错误 | 属实（未复测，报告证据完整） | — |
| A2 | 模型页、lobe 图标 25+32 个静态模块均 200 | 属实，但只是静态可达，**未登录、未打开模型页**，不能当作模型页验收 | 覆盖缺口，M9 补登录后 E2E |
| A3 | 登录页首屏即加载 `api/model`、`ModelSelector.vue`、i18n `model.ts` | 属实（上游路由与全局组件的既有加载方式） | P3，不在本轮 |
| A4 | 路由守卫未登录时会 `POST /auth/auto-setup` | 属实，`frontend/src/router/index.ts:274-278` 有该调用，为上游逻辑，非 756a51faf 引入 | P3，单列核对服务端在非 Lite 部署下是否拒绝且无副作用 |
| A5 | 登录页无忘记密码 / 主题切换 | 属实，属行内产品取舍 | 不处理 |

### 1.2 bee-b（代码审查）

| 编号 | 报告结论 | 核对 | 级别 / 去向 |
| --- | --- | --- | --- |
| B1 | 默认模式由「必须命中获批名单」变为「手填可用」，旧部署升级后名单限制静默失效 | **属实**。`validate()` 只有 `discoveryApprovedOnly()` 为真才拒绝名单外地址 | **P1**，M0 修：`KXZ_MODEL_DISCOVERY_GATEWAYS` 非空且未显式设置 `APPROVED_ONLY` 时按「仅名单」处理（保持旧语义 fail-closed），启动日志提示迁移 |
| B2 | `compose.selftest.yml` 未转发 `KXZ_MODEL_DISCOVERY_APPROVED_ONLY` | **属实**，第 62 行只有 `KXZ_MODEL_DISCOVERY_GATEWAYS` | **P1**，M0 补转发并改首装文档 |
| B3 | `discoveryApprovedOnly()` 用 `ParseBool` 丢错误，`yes`/`on`/拼错 → false（fail-open） | **属实** | **P1**，M0 改为非空且不可解析视为 true，并记告警 |
| B4 | `dialPrivateGateway` 不查 `restrictedPorts`；白名单主机在 `SSRFSafeDialContext` 中先于端口检查早退 | **属实**（`security.go:678-691` 白名单分支在端口检查前返回；`dialPrivateGateway` 无端口检查） | **P1**，M0 在 bankspace 的 `dialPrivateGateway` 与发现入口补端口黑名单；不改上游 `security.go` |
| B5 | `validDiscoveryBase` 与运行时出站策略不一致，`https://localhost` 等通过输入层、运行时才阻断 → 502 | 属实，非绕过，属错误分类问题 | P2，M0 输入层对齐受限主机名与解析检查，补传输层阻断测试 |
| B6 | 候选检测 `model-candidate-check` 同步放宽 | 属实，**有意**（检测与发现同一地址规则），文档未写明 | P2，M0 文档写明 |
| B7 | 凭据写入走 `repository.Update` 的 `.Debug()`，可能把参数打进日志 | **属实**，`internal/application/repository/model.go:67`。`SYSTEM_AES_KEY` 存在时参数为密文，缺失时为明文 JSON | **P1**，M0 单独一个最小上游补丁删 `.Debug()`（单行、无行为变化），并在昆小知部署检查中强制要求 `SYSTEM_AES_KEY` |
| B8 | `UpdateModelCredentials` 不校验长度 / 控制字符；500 回显 `err.Error()` | 属实（`model_credentials.go:87,139`） | P2，昆小知层在 `auditModelWrite` 拦截里校验 Key 格式（复用 `discoveryKey`），不改上游 Handler |
| B9 | `ModelEditorDialog.vue`、`ModelDebugDrawer.vue` 仍在源码；3 个父级保存测试动态 skip；死 i18n | 属实。保留组件是**有意**（上游组件，删除会扩大与上游的差异），skip 方式不够明确 | P2，M9：组件保留不删，测试改为显式说明「昆小知模型页不挂载」；昆小知死 i18n 键清理 |
| B10 | 失去 BaseURL、维度、上下文、extra_config、app_secret、本地模型、调试等编辑能力 | **属实** | 本次重构的核心需求，M5–M6 以「模型参数编辑」补回（见第三节字段表） |
| B11 | 非系统管理员的 Admin 失去新增入口 | 部分属实：代码确实只给 `isSystemAdmin`；但 `bankNavigation.ts` 中 `models` 分区本来只对系统管理员可见，**昆小知内实际无影响** | 不处理，文档说明 |
| B12 | 测试缺口：传输层 SSRF、重定向、DNS 重绑定、受限端口、APPROVED_ONLY 解析、行内换 Key 组件测试 | 属实 | P1/P2，按批次补，列入各批验证项 |

### 1.3 bee-c（模型图标）

| 编号 | 报告结论 | 核对 | 级别 / 去向 |
| --- | --- | --- | --- |
| C1 | 后端 31 个内置 provider，17 个非 generic 项在 `BankModelIcon` 无映射，落通用兜底 | **属实**，与 `internal/models/providers/builtin.go` 31 项逐一比对一致 | **P1**，M3（见第五节） |
| C2 | `BankModelDiscovery.vue` 对 `generic` 传 `provider=undefined`，候选行按模型名冒充原厂图标 | **属实**，第 477 行 | P2，M6 重写候选列表时修；M3 先在图标组件加 `generic` 禁止回退的约束 |
| C3 | 两套图标体系：卡片用前端 lobe 表，编辑器用后端 `/models/providers` 的内嵌 SVG；overlay 自定义图标卡片看不到 | 属实。`providersStore.iconFor()` 已存在可复用 | P2，M3：`BankModelIcon` 增加后端图标兜底 |
| C4 | Cohere 后端用通用图标、前端有品牌 | 属实 | P3，前端以 lobe 为准即可 |
| C5 | `frontend/dist` 为 12-11 旧产物 | 属实，但 5199 为 Vite 热加载、镜像从源码构建，**不影响验收** | P3，验收约定不使用 `dist` / `vite preview` |
| C6 | 文档称「按需打包」不准确（16 个静态导入） | 属实 | P3，M9 改文档 |

**汇总：** 三份报告的代码断言全部属实，无错报；B11 影响面被高估，A2 不能作为模型页通过的证据。**必须先修的是 B1–B4、B7（M0 批）**，其余随重构解决。

---

## 二、现状与约束（设计依据）

- WeKnora 没有「服务商」实体，只有 `models` 表，每个模型自带 `parameters.provider / base_url / api_key`。当前页面按 `(provider, host)` 前端临时分组（`groupConnections`），所以无法有「服务商启用开关」「服务商级密钥」。
- 上游 `modelService.UpdateModel` **不检查使用情况**：向量模型在已被知识库使用时，`PUT /api/v1/models/:id` 仍可改远端模型名、地址、维度，存量向量会与新查询向量不一致，这是最大的静默风险。
- 上游已有的保护：知识库有文件后禁止改 `embedding_model_id`（`knowledgebase.go:rejectEmbeddingModelChange`）；删除被引用模型返回 `ModelInUseError`；建库时昆小知 `validateLibraryBinding` 校验所用模型与全行策略一致。
- 全行默认 `bank_model_policy` 只影响**新建库**，存量库保留原绑定（`saveModelPolicy` 仅改三槽 ID）。
- 模型级可调参数（`types.ModelParameters`）：显示名、`base_url`、`provider`、`embedding_parameters.dimension`、`supports_vision`、`context_window`、`max_output_tokens`、`max_concurrency`、`extra_config`、`custom_headers`、`spec`（协议 / 能力覆盖）、凭据 `api_key`/`app_secret`。**没有温度字段**，温度在 WeKnora 中属于智能体 / 会话配置。
- 昆小知已有的拦截点：`bankspace/http.go:75` 的 `v1.Use(s.auditModelWrite, s.validateLibraryBinding)`，可以在不改上游 Handler 的前提下拦截 `PUT /models/:id`、`/credentials`。
- 迁移能力：`POST /api/v1/knowledge/move` 支持 `mode=reparse`（换库后按目标库向量模型重新解析嵌入），以及 `reuse_vectors`（同模型才允许）。

---

## 三、新交互形态

### 3.1 页面结构

```
┌ 模型服务 ───────────────────────────────────────────────────────────────┐
│ 用途槽位条（全行默认，新建库生效）                                          │
│ [对话与摘要 ▾ GLM-4.6 · 智谱 ✓]  [向量 🔒 bge-m3 · 1024 维 ✓]  [重排 ▾ 未配置] │
├──────────────────┬──────────────────────────────────────────────────────┤
│ 🔍 搜索服务商      │ [图标] 智云网关                         启用 [●──]     │
│ ── 已启用 ──       │ 工作区私有 · 3 个模型 · 上次获取 12-15 14:20          │
│ ▣ 智云网关   [●]  │                                                      │
│ ▣ 智谱 GLM   [●]  │ API 密钥   [••••••••••••]  [检测]  已配置 · 12-15      │
│ ── 未启用 ──       │ API 地址   [https://zy.example/v1        ]           │
│ ▣ DeepSeek   [ ]  │            将请求 https://zy.example/v1/models       │
│ ▣ 硅基流动   [ ]  │                                                      │
│ ▣ OpenRouter [ ]  │ 模型                    [获取模型列表] [+ 手动添加]   │
│ …                 │ ── 对话 ──                                           │
│ [+ 添加自定义服务商]│ ▣ glm-4.6   200K 上下文  ✓检测通过  默认:对话 [⚙][🗑] │
│                   │ ── 向量 ──                                           │
│                   │ ▣ bge-m3 1024 维  🔒被 22 个库使用  ✓   [⚙]          │
│                   │ ── 重排 ──                                           │
│                   │ ▣ bge-reranker-v2  ✓                     [⚙][🗑]     │
└──────────────────┴──────────────────────────────────────────────────────┘
```

- **左栏：** 内置厂商目录（来自 `/models/providers`）+ 已建的自定义连接，各项为图标、名称、启用开关。已启用置顶。同一厂商不同地址是不同连接（例如两个智谱网关），名称后带主机。
- **右栏头部：** 服务商名称、范围（全行内置 / 工作区私有）、启用开关、模型数。
- **API 密钥：** 密码框，只显示「已配置 / 未配置 + 更新时间」，从不回显。「检测」用合成请求测当前地址的列表接口或首个模型。
- **API 地址：** 可编辑；实时显示将请求的 `<地址>/models`。已有模型被知识库作为向量使用时，地址锁定（见第四节），改地址的正确做法是「新建连接」。
- **获取模型列表：** 用已保存密钥或本次输入密钥调用发现接口，弹出候选面板：搜索、全选 / 反选、每项可选用途（对话 / 向量 / 重排 / 视觉 / 忽略），已存在的项标「已添加」，向量项自动实测维度。确认后批量创建，失败项单独标注不阻断其他项。
- **模型行：** 用途分组；显示维度 / 上下文、检测状态、「全行默认：对话」之类的徽标；向量模型被使用时显示 🔒 和使用库数。
- **⚙ 参数抽屉（逐模型编辑）：**

| 字段 | 对话 | 向量 | 重排 | 视觉 | 存储位置 | 被库使用后 |
| --- | --- | --- | --- | --- | --- | --- |
| 显示名称 | ✓ | ✓ | ✓ | ✓ | `display_name` | 可改 |
| 远端模型 ID | ✓ | ✓ | ✓ | ✓ | `name` | 向量锁定；其他用途改后需重测 |
| 用途 | ✓ | ✓ | ✓ | ✓ | `type` | 已保存的模型不可改用途（等同新建） |
| 上下文窗口 / 最大输出 | ✓ | — | — | ✓ | `context_window` / `max_output_tokens` | 可改 |
| 支持图像输入 | ✓ | ○ | — | 固定 | `supports_vision` | 可改 |
| 向量维度 | — | ✓ | — | — | `embedding_parameters.dimension` | **锁定**，只能实测回填 |
| 后台并发上限 | ✓ | ✓ | — | ✓ | `max_concurrency` | 可改 |
| 温度 / Top-P | ✓ | — | — | — | 昆小知层 `bank_model_profile`（见 4.3 说明） | 可改 |
| 协议覆盖 / 请求头 / 厂商字段 | 高级折叠 | 高级折叠 | 高级折叠 | 高级折叠 | `spec` / `custom_headers` / `extra_config` | 向量的协议锁定 |
| 单独密钥（覆盖连接密钥） | 高级折叠 | 同 | 同 | 同 | `/models/:id/credentials` | 可改 |

  保存走昆小知包装接口，保存后对改动的模型自动复测，检测结果按模型版本记录（沿用 `model-check`）。

- **用途槽位条（顶部）：** 对话与摘要、向量、重排三槽（视觉可作为第四槽留作后续）。下拉只列「启用的服务商 + 已检测通过 + 全行内置」的模型，按服务商分组带图标。对话 / 重排选中即进入草稿，点「保存默认」生效；**向量槽默认锁定（🔒）**，点击后进入「更换向量模型」确认流程，不能在下拉里直接切。工作区私有模型在下拉中灰显并提示「需先配置为全行内置」（沿用现有发布清单）。

### 3.2 组件拆分（`frontend/src/views/settings/modelService/`）

| 组件 / 模块 | 职责 | 来源 |
| --- | --- | --- |
| `ModelServicePage.vue` | 三段布局、加载、选中连接、路由参数 `?connection=`/`?model_id=` | 替换 `ModelSettings.vue` 主体；`ModelSettings.vue` 保留为 5 行包装，`Settings.vue` 不动 |
| `UsageSlotBar.vue` | 三槽快速指定、草稿 / 保存 / 撤销、检测状态 | 由 `BankModelDefaults.vue` 演进 |
| `EmbeddingSwitchDialog.vue` | 更换全行向量模型的影响说明与二次确认 | 新增 |
| `ProviderList.vue` | 搜索、启用开关、添加自定义服务商 | 新增 |
| `ProviderDetail.vue` | 密钥、地址、启用、检测 | 新增 |
| `ProviderModelList.vue` | 按用途分组的模型行、锁定徽标、删除 | 新增 |
| `ModelFetchPanel.vue` | 获取候选、勾选、用途、维度实测、批量保存 | 由 `BankModelDiscovery.vue` 候选部分演进，后者在 M9 退役 |
| `ModelParamsDrawer.vue` | 逐模型参数编辑（上表） | 新增，不复用上游 `ModelEditorDialog` |
| `useModelService.ts` | 状态：连接列表、选中、草稿、请求代次（丢弃迟到响应）、密钥只在提交瞬间存在 | 新增 |
| `frontend/src/api/bankModelService.ts` | 第四节接口的类型与调用 | 新增 |
| `providerIcons.ts` + `BankModelIcon.vue` | 图标解析（第五节） | 扩展 |

### 3.3 数据流

```
GET /bank/space/admin/model-connections ──► useModelService.connections
   （服务端聚合：昆小知连接表 + WeKnora models 按 connection_id 归属 + 厂商目录 + 使用计数 + 检测结果）
选中连接 ─► ProviderDetail
   保存地址/密钥 ─► PUT /model-connections/:id  ─► 重新拉取该连接
   获取模型列表 ─► POST /model-connections/:id/discover ─► ModelFetchPanel 候选
      检测候选 ─► POST /model-connections/:id/candidate-check
      批量保存 ─► POST /model-connections/:id/models ─► 逐项 model-check ─► 刷新
   ⚙ 参数   ─► PATCH /bank/space/admin/models/:id（白名单字段 + 向量锁）─► 自动复测
槽位条 ─► GET/PUT /bank/space/admin/model-policy（向量变更需 acknowledge）
```

- 密钥：前端只在提交请求体时读取输入框，提交后立即清空，不进 store、不进 URL / 本地存储。
- 并发：沿用现有「请求代次 + AbortController」模式，切换连接时丢弃迟到响应。

---

## 四、后端接口改动（全部在 `internal/bankspace`，只调用 WeKnora service 公开方法）

### 4.1 新表（迁移 `migrations/versioned/000152_bank_model_connection`、`migrations/sqlite/000068_bank_model_connection`）

```sql
CREATE TABLE bank_model_connection (
  id            VARCHAR(36) PRIMARY KEY,
  scope         VARCHAR(16) NOT NULL,      -- 'bank'（全行内置）| 'workspace'
  tenant_id     BIGINT,                    -- workspace 时必填
  provider      VARCHAR(64) NOT NULL,      -- WeKnora vendor id，自定义为 generic
  display_name  VARCHAR(100) NOT NULL,
  base_url      VARCHAR(2048) NOT NULL,
  enabled       BOOLEAN NOT NULL DEFAULT TRUE,
  key_set_at    TIMESTAMP,                 -- 只记时间，不存明文；密钥见 4.2
  last_fetch_at TIMESTAMP,
  created_by, updated_by, created_at, updated_at, deleted_at
);
CREATE TABLE bank_model_connection_member (  -- 模型归属，避免改 WeKnora models 表
  model_id VARCHAR(64) PRIMARY KEY, connection_id VARCHAR(36) NOT NULL
);
CREATE TABLE bank_model_profile (          -- 昆小知层的模型调用默认值（温度等）
  model_id VARCHAR(64) PRIMARY KEY, temperature REAL, top_p REAL, updated_at TIMESTAMP
);
```

- 首次启动回填：按现有 `(provider, 规范化 base_url, is_builtin)` 把已有模型归入自动生成的连接，结果与当前前端分组一致；不可识别的（本地 Ollama 等）归入「本地」只读连接。
- 内置 YAML 模型归入 `scope=bank` 连接，YAML 仍是内置项生命周期来源；连接表只做分组、启用和展示。

### 4.2 接口（均需网页会话 + 系统管理员，审计只记操作类别、数量、结果）

| 方法与路径 | 作用 | 要点 |
| --- | --- | --- |
| `GET /admin/model-connections` | 聚合列表 | 每个连接带模型、用途、维度、检测、`usage`（知识库数、是否全行默认）、`locked` 标志；从不返回密钥 |
| `POST /admin/model-connections` | 新建自定义连接 | 地址按发现规则校验（M0 修后的版本）；`APPROVED_ONLY` 下仅允许名单 |
| `PUT /admin/model-connections/:id` | 改名称、地址、启用、密钥 | 地址变更：连接内若有被使用的向量模型 → 409 并返回使用清单；密钥变更：返回将同步的模型清单，需 `confirm_models` 与清单一致才写（逐个调 `UpdateModelCredentials`；上游无跨模型事务，单项失败不阻断其余项，返回逐项结果，失败项单独标注原因并可只重试失败项，未成功项保持原密钥）；禁用：含全行默认或被使用向量模型 → 409 |
| `DELETE /admin/model-connections/:id` | 删除连接 | 仅当无模型或模型全部可删（沿用上游 `ModelInUseError`） |
| `POST /admin/model-connections/:id/discover` | 获取模型列表 | 请求体可带本次 `api_key`；不带时使用**该连接自身模型**的已存密钥，且仅向该连接当前地址发送，绝不跨地址复用 |
| `POST /admin/model-connections/:id/candidate-check` | 候选检测 | 复用 `probeModelCandidate` |
| `POST /admin/model-connections/:id/models` | 批量新增 | 逐项调 `modelService.CreateModel`，写入 member 表；向量项必须带实测维度 |
| `PATCH /admin/models/:id` | 参数编辑 | 字段白名单（见 3.1 表）；向量锁校验；读出原模型合并后调 `UpdateModel`；温度写 `bank_model_profile` |
| `GET /admin/models/:id/usage` | 使用详情 | 知识库列表（名称、空间、文档数、向量维度）、全行默认槽位、长期记忆配置 |
| `PUT /admin/model-policy`（改） | 槽位保存 | 新增 `embedding_change: { from, to, acknowledged: true }`；向量槽变化时必须带且 from 与当前一致 |
| `POST /admin/libraries/:id/embedding-migration` | 存量库迁移（M8） | 见 4.4 |

**直接调用上游接口的兜底拦截：** 在 `auditModelWrite` 中对 `PUT /api/v1/models/:id` 与 `/credentials` 增加：Key 格式校验（B8）、向量身份锁（4.3）。这样即使有人绕过新页面直接调 WeKnora 接口，保护依然生效，上游代码不改。

**发现安全修复（M0，先于上述接口）：** B1 旧部署兼容、B2 透传、B3 fail-closed、B4 受限端口、B5 输入层对齐、B7 删 `.Debug()`。

### 4.3 温度的处理说明

WeKnora 模型表没有温度，温度属于智能体 / 会话配置。方案：存昆小知层 `bank_model_profile`，**只在昆小知自己的问答链路**（`bankspace/answer.go` 调用对话模型时）作为默认值注入；上游智能体仍按其自身配置。参数抽屉中明确写「仅用于昆小知员工问答」。**已定版：做**，由 M6 实现（`bank_model_profile` 表随 M1 迁移一起建）。

---

## 五、向量模型保护机制

### 5.1 定义

- **向量身份字段：** `provider`、规范化 `base_url`、远端模型 ID（`name`）、`embedding_parameters.dimension`、`supports_dimension_override`、`spec` 中的向量协议、`source`。任何一项变化，都可能使新查询向量与库内存量向量不在同一空间。
- **被使用：** 任一未删除知识库 `embedding_model_id` 指向该模型；或任一知识条目 `embedding_model_id` 指向它；或为全行默认向量槽；或被长期记忆 / 对话历史配置引用。同为 1024 维的两个模型**不视为兼容**。

### 5.2 规则

| # | 规则 | 落点 |
| --- | --- | --- |
| V1 | 被使用的向量模型，身份字段一律锁定。后端返回 409 和使用清单；前端参数抽屉中这些字段只读，显示「被 N 个库使用，修改会使存量向量失效，请新建模型」 | `PATCH /admin/models/:id` + `auditModelWrite` 拦截上游 `PUT /models/:id` |
| V2 | 连接地址变更、禁用、删除：连接内有被使用的向量模型时拒绝 | `PUT/DELETE /admin/model-connections/:id` |
| V3 | 密钥轮换允许（不属于身份），轮换后自动复测；复测失败时提示「该向量模型当前不可用，影响 N 个库的上传与检索」，但不改绑定 | 连接 / 模型密钥接口 |
| V4 | 换全行默认向量模型：槽位锁定，必须走 `EmbeddingSwitchDialog`。弹窗列出：原模型与新模型的维度、存量库数量与名单、「只影响此后新建的库」、迁移入口；需要勾选确认并输入新模型名称；后端要求 `embedding_change.acknowledged` 且 `from` 与当前一致，否则 400；审计记录 from/to | `UsageSlotBar` + `saveModelPolicy` |
| V5 | 不提供「替换向量模型」的就地编辑。换模型 = 新建模型（新 ID）+ 迁移；旧模型保留直到无库使用 | 产品规则，页面文案统一 |
| V6 | 新增向量模型必须实测维度，声明值与实测不符禁止保存（已有逻辑，保留） | `ModelFetchPanel`、`/models` 批量接口 |
| V7 | 知识库侧：设置页与建库预览显示「本库向量模型：X · 1024 维」；若与全行默认不同，显示「与全行默认不同，可迁移」，不自动跟随 | `LibraryModelSummary.vue`、`KBModelConfig.vue`（只读展示，上游已禁止有文件后改） |
| V8 | 检索与问答时若库的向量模型被禁用或检测失败，回答页提示「本库向量模型不可用」，不回退到其他向量模型（禁止跨空间查询） | `bankspace/answer.go` 现有错误分类补一类 |

### 5.3 存量库迁移路径（M8）

1. 管理员在模型页或库设置点「迁移到新向量模型」，选目标向量模型（必须检测通过）。
2. 服务端预检：源库文档数、预估嵌入调用量（按分块数）、目标模型维度、向量存储容量；返回预估并要求确认（可能计费）。
3. 创建**影子库**：复制源库的空间、部门、读者、分享、检索设置，绑定新向量模型，标记 `migrating_from=<源库>`，对员工不可见。
4. 调用已有 `POST /api/v1/knowledge/move`（`mode=reparse`）把文档逐批移入影子库并重新解析嵌入；进度复用 `/knowledge/move/progress/:task_id`。
5. 完成校验：文档数、分块数一致；抽样合成查询召回非空；失败项列出，可重试。
6. 切换（**二期**自动化；首版由管理员手动完成，见下注）：影子库接管源库名称、权限与引用（收藏、广场发布记录），源库改为只读归档保留 N 天，可一键回退。切换前任意步骤失败，源库不受影响。
7. 全程审计，员工侧仅在切换瞬间看到库名称不变、来源引用重建。

> **已定版：** 首版 M8 做到第 5 步，迁移完成后由管理员手动切换：页面给出源库与影子库的对照清单（名称、空间、读者、分享、广场发布状态）和操作指引，管理员核对后手动调整权限并归档源库；系统只负责校验与审计。第 6 步「自动接管权限与引用」列入二期，开工前单独核对 `bankspace` 库、分享、广场相关表结构。

---

## 六、图标补全（17 个缺映射）

**实现：** `BankModelIcon` 新增可选 `icon` 属性。解析顺序：前端 lobe 品牌表 → 后端 `/models/providers` 返回的厂商图标（`providersStore.iconFor`，含 overlay 自定义图标）→ 通用兜底。`provider` 为 `generic` 或自定义连接时**禁止按模型名回退**原厂图标（修 C2）。映射表抽到 `providerIcons.ts`，测试按 `builtin.go` 的 31 个 ID 表驱动断言「均非兜底（generic 除外）」。

| 后端 provider | lobe 文件（已在 1.107.0 包内核实） | 方案 |
| --- | --- | --- |
| `hunyuan` | `hunyuan.svg` | lobe |
| `minimax` | `minimax.svg` | lobe；模型名前缀 `minimax` 同步加入 |
| `qianfan` | `baiducloud.svg`（模型族 `ernie` 可用 `wenxin.svg`） | lobe |
| `mimo` | `xiaomimimo.svg` | lobe |
| `modelscope` | `modelscope.svg` | lobe |
| `qiniu` | `qiniu.svg` | lobe |
| `longcat` | `longcat.svg` | lobe |
| `lkeap` | `tencentcloud.svg` | lobe |
| `nvidia` | `nvidia.svg` | lobe |
| `novita` | `novita.svg` | lobe |
| `huggingface_tei` | `huggingface.svg` | lobe |
| `litellm` | 包内无 | 后端内嵌 `assets/litellm.svg` |
| `gpustack` | 包内无 | 后端内嵌 |
| `requesty` | 包内无 | 后端内嵌 |
| `runcrate` | 包内无 | 后端内嵌 |
| `pinecone` | 包内无 | 后端内嵌 |
| `weknoracloud` | 包内无 | 后端内嵌 |

另：模型名前缀表补 `minimax`、`hunyuan`、`ernie`、`doubao`、`llama`/`meta`、`mistral`、`o1/o3/o4`（单独正则），仅在 provider 为空时使用。11 个 lobe 新增文件均小于 6 KB，继续静态导入，不另分包。

---

## 七、分批实施计划（多个 pi 并发，文件边界互斥）

### 7.1 文件所有权总表

| 文件 / 目录 | 唯一所有批次 |
| --- | --- |
| `internal/bankspace/model_discovery*.go`、`compose.selftest.yml`、`internal/application/repository/model.go`（仅删 `.Debug()`） | M0 |
| `internal/bankspace/model_connection*.go`、`migrations/*/000152|000068_bank_model_connection*`、`internal/bankspace/http.go`（注册路由，一处） | M1 |
| `internal/bankspace/model_policy*.go`、新 `internal/bankspace/model_embedding_guard*.go` | M2 |
| `frontend/src/components/BankModelIcon.vue`、`bankModelIcon.test.ts`、新 `providerIcons.ts` | M3 |
| 新 `frontend/src/api/bankModelService.ts`、新 `views/settings/modelService/useModelService.ts` 及测试 | M4 |
| `views/settings/modelService/{ModelServicePage,ProviderList,ProviderDetail}.vue`、`ModelSettings.vue`（改为包装） | M5 |
| `views/settings/modelService/{ProviderModelList,ModelFetchPanel,ModelParamsDrawer}.vue`、`internal/bankspace/answer.go`（仅温度 / Top-P 注入，D2） | M6 |
| `views/settings/modelService/{UsageSlotBar,EmbeddingSwitchDialog}.vue`、`LibraryModelSummary.vue`、`KBModelConfig.vue`（只读展示） | M7 |
| `internal/bankspace/library_migration*.go`、迁移向导组件 | M8 |
| 退役 `BankModelDiscovery.vue`/`BankModelDefaults.vue`/`BankModelRelease.vue` 及其测试、`i18n/zh-CN/model.ts`、`bankAdmin.ts`、`docs/bank/*.md` | M9 |

共享冲突点只有三个，各指定一个所有者：`http.go`（M1）、`Settings.vue`（不改）、i18n（M9 统一收口，前面批次文案先写在组件内常量，M9 再抽）。

### 7.2 批次

| 批次 | 并发波次 | 范围 | 依赖 | 验证 |
| --- | --- | --- | --- | --- |
| **M0 发现安全修复** | 波次 0（单独先行） | B1–B5、B7；文档写明 B6 | 无 | Docker `kxz-gobuilder` 跑 `go test -tags sqlite_fts5 ./internal/bankspace`；新增 APPROVED_ONLY 解析表、旧变量兼容、受限端口、传输层阻断（解析到回环 / 元数据）、重定向不跟随测试；`compose config` 确认变量透传 |
| **M1 连接模型与接口** | 波次 1 | 4.1 表与回填、4.2 除 policy / 迁移外全部接口 | M0 | 后端单测：回填分组与现前端分组一致；密钥同步需确认清单、部分失败回滚；`discover` 不跨地址用密钥；权限 403；响应与审计无密钥 |
| **M2 向量保护后端** | 波次 1 | V1–V4 后端部分、`auditModelWrite` 拦截、policy `embedding_change` | M0 | 单测：被使用的向量改 name / base_url / dimension → 409；未使用可改；直接调上游 `PUT /models/:id` 同样被拦；policy 缺确认或 from 不符 → 400；对话 / 重排不受影响 |
| **M3 图标** | 波次 1 | 第六节 | 无 | 表驱动测试 31 个 ID；generic + `gpt-4` 仍兜底；组件矩阵截图 |
| **M4 前端数据层** | 波次 1 | API 客户端、`useModelService`；按第 4.2 节契约用 mock 开发 | 契约冻结（本文） | `tsx --test`：代次丢弃、密钥不入状态、409 使用清单解析 |
| **M5 页面骨架** | 波次 2 | 三段布局、服务商列表、详情（地址 / 密钥 / 启用 / 检测） | M1、M4 | 组件测试 + 5199：添加自定义服务商、开关、改密钥、地址锁定提示 |
| **M6 模型列表与参数** | 波次 2 | 获取列表、候选勾选、批量保存、参数抽屉、修 C2 | M1、M4（M5 提供插槽即可并行） | 组件测试 + 5199：用替身网关拉取 4 个模型 → 勾选 3 个 → 保存 → 编辑上下文 / 温度 → 自动复测；向量字段锁定显示 |
| **M7 槽位与向量切换** | 波次 2 | 槽位条、`EmbeddingSwitchDialog`、库侧展示 V7 | M2、M4 | 5199：对话槽直接切换保存；向量槽必须经弹窗、取消不改、确认后只影响新建库（新建库绑定新模型，旧库不变，数据库只读核对） |
| **M8 存量库迁移** | 波次 3 | 5.3 第 1–5 步 + 手动切换对照清单；第 6 步自动接管列入二期 | M2、M7 | 隔离库端到端：合成文档迁移后分块数一致、召回非空、源库只读不变；中途失败可重试 |
| **M9 收口** | 波次 3 | 退役旧组件、i18n、文档、B9 测试改写、登录后全流程 E2E（补 A2 缺口） | M5–M7 | 全量前端测试、`vue-tsc`、后端相关包测试、三角色 5199 走查截图 |

每批一个独立提交，提交前跑相关测试并复核暂存差异；M1/M2/M3/M4 可由四个 pi 同时进行，M5/M6/M7 三个 pi 同时进行。

### 7.3 接口契约冻结（供 M4 与 M1/M2 并行）

```ts
type Connection = {
  id: string; scope: 'bank' | 'workspace'; provider: string; display_name: string
  base_url: string; models_url: string; enabled: boolean; key_configured: boolean
  key_set_at?: string; last_fetch_at?: string; editable: boolean
  models: ConnectionModel[]
}
type ConnectionModel = {
  id: string; name: string; display_name: string
  type: 'KnowledgeQA' | 'Embedding' | 'Rerank' | 'VLLM'
  dimension?: number; context_window?: number; max_output_tokens?: number
  temperature?: number; status: string
  check?: { ok: boolean; at: string; latency_ms: number }
  usage: { libraries: number; default_for: ('text' | 'embedding' | 'rerank')[] }
  locked_fields: string[]   // 例如 ['name','base_url','dimension']
}
type InUseConflict = { code: 'embedding_in_use'; libraries: { id: string; name: string; documents: number }[]; total: number }
```

---

## 八、风险

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 连接级密钥同步属于「一次输入分发到多个模型」，与此前方案「不静默分发」相悖；且上游无跨模型事务 | 一把 Key 改错影响整组模型；中途失败出现部分更新 | 仅同一连接（同地址）内同步；保存前列出受影响模型并需确认；保留逐模型单独密钥；内置连接仅系统管理员；逐项返回结果，失败项单独标注可重试 |
| 回填分组与现有数据不一致 | 模型归错连接 | 回填规则与现前端 `groupConnections` 共用测试样例；回填结果在首次进入页面时可人工拆分 / 合并 |
| 向量锁误判（漏统计引用） | 静默失效 | 引用统计覆盖库、知识条目、全行策略、长期记忆四类，单测逐类；拦截同时覆盖新接口与上游 `PUT /models/:id` |
| 迁移重新嵌入成本与时长 | 计费、上游限流 | 预估确认、按批、复用上游并发上限 `max_concurrency`、可暂停 / 重试；迁移期间源库可读 |
| 影子库接管权限涉及多张昆小知表 | 实现复杂、易漏 | 已定：首版到第 5 步 + 管理员手动切换；自动接管二期单独评审 |
| 温度只在昆小知问答生效 | 管理员误以为全局生效 | 参数抽屉与文档明确「仅昆小知员工问答」，智能体仍按自身配置 |
| 重构期间旧页面与新页面并存 | 用户混淆 | M5 起直接替换 `ModelSettings.vue` 主体，不并存两套入口；M9 前旧组件仅作代码保留 |
| 上游最小补丁（删 `.Debug()`） | 与上游合并冲突 | 单行、单独提交、提交信息标注可随上游同步撤回 |

## 九、已定决策（2026-12-15 定版）

| # | 议题 | 结论 | 落点 |
| --- | --- | --- | --- |
| D1 | 连接级密钥 | **做。** 同一连接（同地址）内的模型共用密钥；保存前列出受影响模型，`confirm_models` 与清单一致才写；逐项执行，失败项单独标注原因、可只重试失败项，未成功项保持原密钥；仍保留逐模型单独密钥（高级） | M1 接口、M5 `ProviderDetail` |
| D2 | 温度 | **做。** 存 `bank_model_profile`（同时含 Top-P），只在昆小知员工问答链路作为默认值注入，上游智能体 / 会话不受影响；界面标注「仅用于昆小知员工问答」 | M1 建表、M6 参数抽屉、问答注入随 M6（`bankspace/answer.go` 归 M6 所有） |
| D3 | 存量库迁移首版范围 | **首版到「迁移完成 + 管理员手动切换」**：影子库重新嵌入、校验、对照清单与操作指引；自动接管权限与引用列入二期 | M8 |
| D4 | 获取模型默认策略 | **认可：** 未配置 `KXZ_MODEL_DISCOVERY_GATEWAYS` 时允许手填地址（受出站策略约束）；配置了名单即只允许名单内地址；`KXZ_MODEL_DISCOVERY_APPROVED_ONLY` 显式为真时同样只允许名单，非空且无法解析按真处理 | M0 |

**实施分工：** 后续代码实施由 pi 蜂群按第七节 M0–M9 分批执行，每批独立提交报号，遵守 7.1 文件所有权表；本方案作者不再改代码。D2 新增了 `internal/bankspace/answer.go` 的修改，归属 M6，其他批次不得改该文件。
