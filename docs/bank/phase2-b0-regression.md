# 昆小知二期批次 0 · 一期基线与回归

2026 年 12 月 13 日，上海时间。父提交为 `bfb80efd9e9a`。本报告首次进入 Git 的提交就是批次 0，可用 `git log -1 --diff-filter=A --format=%H -- docs/bank/phase2-b0-regression.md` 定位。范围为可检出的代码基线与隔离回归。未执行现场数据升级。

## 基线归属

核对前暂存区为空。用 `git archive HEAD frontend/src frontend/index.html` 和 `.selftest/stone-1212/` 的四份归档按相对路径、文件内容比较，文本归一 CRLF。对删除也计数。同一文件跨阶段变更只在净差中算一次。

| 来源 | 差异 | 处理 |
| --- | ---: | --- |
| HEAD → `before-P0.tar` | 165 | 一期注册、空间与审批、文档管理、连接器、编辑器资源、暖石界面等历史前端 |
| `before-P0` → P0 → P1 → P2 | 26、24、22 | 按阶段依次核对 |
| `before-P0` → P2 | 59 | 新增 14、删除 3、修改 42，其中 40 个路径在 P0 前已变动 |
| P2 → 工作区对应范围 | 0 | 与归档一致。HEAD 到最终源码共 181 个路径，另有 `frontend/public` 下 3 个站点图标 |

精调路径清单按 `frontend/src` 归组，省略 Vue 或 TS 扩展名。前端历史改动和精调共同依赖 `api/bankSpace.ts`、原生权限和空间接口，单独取 59 个文件不能还原产品。

- 主题、控件与阅读包括 `assets/theme/{tdesign-overrides.less,theme.css}`、`components/{AppIconButton,ReadingDialog,css/markdown.less,doc-content,document-preview,empty-knowledge}`、`components/bank/{AccessLevelTag,ClassificationBadge,ReaderLayout,ShareStateDot,StatusBadge,WaterTown,classification,readerSource,reviewDates}`、`hooks/useKnowledgeBase`、`i18n/locales/zh-CN/{bankAdmin,bankHome}`。
- `views/home` 包括 `AnswerCard,HomeDashboard,KnowledgeSearch,answerHistory,evidence.test,evidence,searchFocus,useKnowledgeSearch`，删除 `components/ContinueGallery,components/SpaceCard,motion`。
- `views/knowledge` 包括 `DocumentManagement,DocumentReview,KnowledgeBase,access/KnowledgeAccessPanel` 及 `components/{DocumentCardView,DocumentFolderEntries.test,DocumentListView,KbFolderTree.test,KbFolderTree,KbNameButton}`。
- 其余 `views` 包括 `approvals/{ApprovalDetail,StatusPill}`、`auth/{AuthBrandPanel,Login}`、`connectors/Connectors`、`groups/UserGroups`、`platform/{AppSidebar,AppTopBar,index}`、`plaza/KnowledgePlaza`、`settings/{Settings,bank/GovernanceSettings,bank/governance.test,bank/governance,bankNavigation,settingsNavigation.test}`、`spaces/{SpaceLibraries,libraryDisplay}`。

后端没有相同时点的归档，按依赖与父提交核对，不推断具体作者。起始工作区 `internal` 共 152 个变更路径。`bankspace` 和 `document` 接替旧 `bankaccess`、`bankpublication`、`bankread`、`bankcompat`，配套纳入身份、连接器、原生文档生命周期与可见性、路由、容器、图谱可用性及测试。历史迁移为 SQLite 62、63 和 PostgreSQL 146、147 的上下行脚本。同步纳入一期契约、审查和二期方案。排除根目录压缩包、两个交互记录、设计提示词、`output/` 演示素材、本机镜像脚本、账号、环境文件、截图和构建结果。仅本地保留归档。

## 本批补正

1. 升级时先查旧记录、版本、请求、事件和全部 `bank_publication` 原生行，包含软删除和孤立行。发现存量、核对失败、危险版本脏标记时停止，阻止自动恢复。SQL 脚本另设拦截。应用启动也检查，包括关闭自动迁移和已升级的库。隔离单位是整个旧环境，旧原件、授权、索引和队列留在离线副本。盘点 SQL、恢复演练、批准后重建和逐 ID 零残留核对见[迁移操作单](legacy-publication-migration.md)。已经丢失的历史只能从备份核实。
2. 双库实测发现读者列表有 2 篇，详情、概览、空间却计 4 篇，包含送审稿与已替代版。按 `CurrentDocumentSQL` 统一读者可见计数，编辑者保留管理库存量，排除删除中记录。详情通过共享服务扩展读取，避免回传未过滤的处理量和切片量。审批摘要沿用现行口径。修后两库均为 2 篇。
3. 修复 `vectorstore_test.go` 的内存表缺少 `document_policy` 导致的 4 项失败，补齐旧测试表的渠道与文档字段。未放宽删除保护断言。

## 结果与边界

独立导出复跑 11 个 Go 包，顶层 1,993 项通过，0 失败。3 项跳过，分别缺 DuckDB 离线扩展、真实 OCR 样本、可替换的外部存储连接测试条件。另两个 PostgreSQL 队列子用例改用测试要求的专用临时库后单独通过。6 组新增权限回归全部通过，包括增强版首页请求测试。旧发布专项 SQLite、PostgreSQL 各 16 项通过。

| 检查 | 样本和结果 |
| --- | --- |
| 独立构建 | 临时索引导出目录中 `npm ci --prefer-offline --no-audit --no-fund` 后执行 `npm test`，1,323 通过。`npm run type-check` 和 `npm run build` 通过，有大分包提示。独立后端 `go build -tags sqlite_fts5 -o /tmp/kxz-server ./cmd/server` 通过。 |
| 资料权限 | `TestBankRegressionTitleSearch`、`TitleGrantChanges`、`VisibleCounts`、`SpaceCounts`。合成清算资料，库主、无权员工、仅检索、读、编辑、部门管理员、系统管理员，覆盖按人、组、部门、广场、审批、降级、退组、停用、撤回及上海日期切换。验证有权正例、分页和总数、无权无标题、仅检索不允许预览或下载、读者无下载权。 |
| 混合检索 | `TestBankRegressionHybridSearch` 走实际 HTTP 处理器、原生服务和 SQLite 向量与 FTS5 索引。权限库分别用 SQLite、PostgreSQL。固定向量和重排替身。无权库不进候选，撤权返回 403 且不调用检索器。送审与过期文档在一期仍可能进入同库的原始候选，在重排和响应前被剔除。重排输入中标题、章节、正文各一次，缺模型走降级。批次 1 要求原始候选也排除非现行文档。 |
| 一期主流程 | 双库注册审批、连接器矩阵及 `TestBankRegressionConnectorSharedSearch` 通过。覆盖建库、共享及撤销、组权限、广场水印策略、多库授权、字面搜索、应用草稿、连接断开。上传、解析任务、下载限制和授权水印按单元或接口测试验收，未接真实外部解析器、文件存储和打印机。 |
| 迁移 | SQLite 新装和 PostgreSQL 17 隔离库完整迁移，另在两种数据库用合成旧表核对正常升级、旧正文和事件保全、孤立行、升级后遗留、脏版本、外部迁移失败。`TestLegacyPublicationStopsStartup` 验证 SQLite 自动迁移开和关都阻止启动。未触碰共享数据库，未把合成演练当作行内存量签收。 |
| 浏览器 | 5199 的验收账号在 1440 和 390 像素检查登录、首页、个人、部门、广场、详情、搜索、审批、用户组和连接器，20 张截图无页面横向溢出。该环境样本库为空。另在隔离 SQLite 上以合成身份挂载真实组件和空间接口，跑通设置、扫描、两版对比、送审、首页待办、第二人复核和到期提示，断言现行只剩新版。其他 API 用空响应。 |

桌面和手机截图保留在 `.selftest/stone-1212/B0/`，文档流程截图与分轮日志在 `.selftest/phase2-1213/`。旧 `scripts/bank_*acceptance.py` 仍依赖已退出的读者路由，复验用当前路由的 Go 测试。无外部生产模型、外部向量引擎或真实旧库的验收结论。

## 复验与回退

在独立副本中用 Node 24 和 Go 1.26、CGO、SQLite FTS5。测试 PostgreSQL 只使用回环地址指向一次性数据库。`KXZ_TEST_PG_DSN`、`KXZ_CONNECTOR_TEST_PG_DSN` 为隔离架构，`WEKNORA_MIGRATION_TEST_POSTGRES_DSN` 和 `WEKNORA_REPOSITORY_TEST_POSTGRES_DSN` 各自使用独立临时库。队列测试另用 `WEKNORA_TEST_POSTGRES_DSN` 指向 `dbname=weknora_task_progress_test`。

```sh
go test -tags sqlite_fts5 -count=1 -v ./internal/bankspace ./internal/bankconnector ./internal/document ./internal/router ./internal/application/access ./internal/application/repository ./internal/application/service ./internal/handler ./internal/reranking ./internal/database ./internal/container
go test -tags sqlite_fts5 -count=1 -run 'TestBankRegression|TestLegacyPublication|TestBankRegistrationRoundTrip|TestConnectorMatrix' ./internal/router ./internal/bankspace ./internal/bankconnector ./internal/database ./internal/container
```

检出使用 `git clone --no-checkout <仓库> <空目录>` 和 `git -C <空目录> checkout --detach <批次0提交号>`。回退后续批次可检出本批提交，保留历史时按逆序 `git revert`。本批的父版本仍是旧发布体系。切回旧版前停止读写、连接器和任务，恢复匹配的数据库、原件、索引和队列快照，复核授权及新旧 ID 后再切流。反向 SQL 不能恢复已删除的发布历史。
