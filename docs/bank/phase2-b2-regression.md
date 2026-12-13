# 昆小知二期批次 2 治理开关验收记录

2026 年 12 月 13 日，基线为批次 1 `5ecdf77f5d3aa33304e070b1ad50ee841c6c07fc`。本次从 Git 暂存区导出独立副本，在隔离数据库上验证。下列结果覆盖本批改动和原有权限、检索、文档与连接器回归。共享实例未迁移，也未更换镜像。

## 功能与权限核对

| 验收项 | 本轮核对结果 |
| --- | --- |
| 入口与存量 | 可管理文档库的编辑弹窗默认收起“文档治理”。文档管理页直达同一编辑器，新建保留轻量预设，默认全关，无新增必填。FAQ、普通读者和未提供治理能力的后端没有可操作开关。原生共享阅读权不授予行内治理权。 |
| 同库配置 | 个人、部门、广场按同一知识库读取设置。沿用 `DocumentOptions` 和 `changePolicy`，既有策略和新增配置同事务保存。缺省配置不改旧策略，旧客户端省略新增字段时保留配置。并发覆盖、过期配置版本和过期文档标注返回冲突。 |
| 密级 | 开启后读入有效旧标注，未匹配时提示未标注。编辑者可标注，读者不可写。答案按实际引用取最高已标密级，区分部分覆盖与未标注。历史答案重读当前状态。关闭隐藏，重新开启可读回标注。未引入密级准入或升降密审批。 |
| 敏感提示 | 仅在开启且编辑者或管理者查看列表、阅读时按需扫描解析文本和手写正文。关闭、普通读者、仅拉取周期队列时不扫描。身份证、银行卡只返回命中计数，验证了分块、全角字符、预算上限与错误。待解析、扫描不完整和失败有明确提示。没有上传前拦截或后台全库扫描。 |
| 周期复核 | 责任人优先取文档值，再取库内显示名。按上海自然日，从有效确认日、旧复核日期或创建日计算 1 至 3,650 天周期。到期次日打标，更新文档后旧确认失效。治理队列读取服务端逾期标记，取消固定 365 天推断。周期确认不替代入库审核，也不改变召回权重。 |
| 有效期与版本 | 沿用已有入库策略、按文档或全库纳管、存量处理与生效、废止、替代流程。关停后原文档历史状态不回写。过期、废止、已被替代的记录未重新出现在读者视图。 |
| 下载与打印 | 可分别限制为仅管理者下载和预览原件、仅管理者应用内打印，并强制水印。验证了单份和批量下载、原件预览、文件代理与应用签名链接、详情与列表字段、跨库文档、受限读者只看解析内容、打印时文档更新冲突。原有水印和广场约束保留。 |

以[接口约定](space-sharing-contract.md)为准。下载仍需同时通过行内授权、原生角色和库内限制。跨租户原生下载需要 Editor，单给 `download` 仍可能没有实际下载权。“我的权限”和操作按钮使用有效权限。应用内打印按当前文档重新验权，浏览器验证覆盖打印调用和打印样式，未连接实体打印机。水印覆盖应用视图，不改写下载文件。系统截屏、外部打印、已缓存文件和已发出的对象存储直签链接无法由本次开关收回。

密级顺序可用 `KXZ_CLASSIFICATION_LABELS` 设置，从低到高用英文逗号分隔。缺省或配置无效时使用公开、内部、秘密、机密。调整词表前应盘点旧值，不在当前词表内的标签将显示为未标注。

## 独立回归

| 检查 | 结果 |
| --- | --- |
| 后端 | 两轮独立副本回归通过。末轮 16 个包退出码为 0，2,524 个顶层测试通过，4 个跳过。另行去掉 FTS5 标签后补跑 1 个通过。Go 服务端构建通过。 |
| 前端 | 独立安装依赖后 `npm test` 通过 1,354 项，失败和跳过均为 0。类型检查与生产构建通过，Vite 提示部分分包超过 500 kB。 |
| 治理专项 | `TestGovernance*`、`TestSensitive*`、`TestBankGovernance`、`TestBankOriginalFiles`、`TestDocumentLifecycle`、`TestLevelGates` 通过。路由专项分别在 SQLite 和 PostgreSQL 执行。 |
| 检索与审计 | 复跑[批次 1 的 50 题](../../internal/router/testdata/bank_questions.tsv)、可见范围、标题与混合检索、阅读字段、审计、授权变更及连接器回归。 |

尚未验证的 3 项分别为 DuckDB `spatial` 离线不可用的合并表头测试、缺少 `WEKNORA_OCR_TEST_FIXTURE` 的实机 OCR 测试、上游 `TestConnection` 尚无替身的异端点同索引测试。第四项 `TestSaveWorksWhenTheFTS5ModuleIsNotCompiledIn` 只适用于未编译 FTS5 的构建，已单独通过。

| 权限与文档存储 | Recall@5 | 向量前五 | 引用正确 | 应拒未摘答 | 无依据摘答 / 误拒 / 暴露 | P95 |
| --- | --- | --- | --- | --- | --- | --- |
| SQLite | 30/30 | 30/30 | 30/30 | 20/20 | 0 / 0 / 0 | 15.04 ms |
| PostgreSQL | 30/30 | 30/30 | 30/30 | 20/20 | 0 / 0 / 0 | 31.49 ms |

两轮题库均使用 SQLite `sqlite-vec` 和 FTS5 真实索引、固定嵌入替身，未配置在线重排。表中为末轮完整回归数据。耗时和正确率仅反映本地合成样本。

## 页面验证与本机证据

- `localhost:5199` 保持 Vite 热加载。登录、首页、个人、部门、广场、详情、搜索、审批、用户组、连接器各检查 1440 和 390 像素两种宽度，共 20 张，未发现页面横向溢出。共享旧后端未提供批次 1 问答和批次 2 治理接口，此处只验兼容和布局。拼图在 `.selftest/stone-1212/B2-final/sheet-1440.png` 和 `sheet-390.png`。
- 新功能使用当前 Vue 组件、隔离 Go 路由和 SQLite，通过测试桥接请求，注入合成身份和正文，无关接口使用替身。验证默认折叠、直达设置、五项保存、列表与阅读标注、逾期确认、受限阅读无原件请求、打印与水印、答案引用、手机布局。未验证生产身份或实际客户资料。
- `.selftest/phase2-1213/` 保留 `b2-create.png`、`b2-closed.png`、`b2-groups.png`、`b2-review.png`、`b2-output.png`、`b2-list.png`、`b2-reader.png`、`b2-limited.png`、`b2-answer.png`、`b2-reviewed.png`、`b2-mobile.png`。对应日志为 `b2-ui3.log`、`b2-ui3-backend.log`、`b2-final-screens.log`、`b2-final.log`、`b2-final-backend-build.log`、`b2-final-test.log`、`b2-final-type.log`、`b2-final-build.log`。本机证据不纳入 Git。

## 复跑、上线与回退

按[批次 0 环境说明](phase2-b0-regression.md)准备一次性数据库与隔离检出目录，按[批次 1 回归命令](phase2-b1-regression.md)配置各测试 DSN，运行 16 个 Go 包、服务端构建及前端安装、测试、类型检查和构建。专项可单独运行以下命令，检查日志中两组 `bank-50` 和各数据库子测试，避免缺少 PostgreSQL 配置时遗漏。

```sh
go test -tags sqlite_fts5 -count=1 -v -run 'Test.*Governance|Test.*Sensitive|TestBankOriginalFiles|TestBankAnswer|TestBankRegression|TestBankRetrieval|TestDocumentLifecycle|TestLevelGates' ./internal/bankspace ./internal/router
go test -count=1 -v -run TestSaveWorksWhenTheFTS5ModuleIsNotCompiledIn ./internal/application/repository/retriever/sqlite
```

升级前沿用[旧发布隔离操作单](legacy-publication-migration.md)，盘点、隔离、核对并备份。按实际数据库选择 SQLite `000065` 或 PostgreSQL `000149`，仅新建 `bank_kb_governance`、`bank_document_marks` 和索引，不回填旧策略或文档历史。先升级后端并验证旧库、权限与文件访问，再切换前端。

回退会撤销本批新增的输出限制。应先停用相关输出入口并暂停写入，归档配置、标注及事件，检出批次 1 并恢复配套快照。反向迁移会删除两张新表，不应在未归档时直接执行。复核原件、打印和历史可见性后再恢复服务。
