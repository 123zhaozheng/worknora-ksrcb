# 昆小知二期批次 1 · 检索可信回归

2026 年 12 月 13 日，基于批次 0 `9fe831a6468c`。本批覆盖工作台、知识库检索、连接器授权及审计。继续采用已有治理规则，未启用定级、生成式归纳、额外写工具或全库重建。

## 验收结论

独立导出 Git 暂存内容，使用合成身份、临时 SQLite 和隔离 PostgreSQL。前端 1,323 项测试通过，类型检查和生产构建通过，Vite 仍提示部分产物超过 500 kB。Go 服务端编译通过。16 个包有 2,511 个顶层测试通过，零失败，4 个条件跳过。其中无 FTS5 的写入用例单独去掉构建标签后通过。另 3 项涉及 DuckDB spatial 扩展下载、外部 OCR 样本、上游测试未提供可替换的 `TestConnection`。测试补充后再跑空间、连接器和路由包，并单独复跑路由包核对审计。

### 50 题基准

题库见 [`bank_questions.tsv`](../../internal/router/testdata/bank_questions.tsv)，Git 对象 `605acffbcceb`。普通 15 题，表格、文号、版本冲突各 5 题，无依据 10 题中 5 题仅列相关文档，另有无权 10 题。每题记录身份、问题、来源文档、证据和预期。无权账号同时拥有另一座可查库，版本题同时写入已被替代的干扰文档。

| 权限与文档库 | 召回前五 | 原文及位置正确 | 无依据或无权时未摘答 | 误拒 | 无权或旧版暴露 | P95 |
| --- | --- | --- | --- | --- | --- | --- |
| SQLite | 30/30 | 30/30 | 20/20 | 0 | 0 | 7.97 ms |
| PostgreSQL | 30/30 | 30/30 | 20/20 | 0 | 0 | 16.51 ms |

以上取最后一轮独立路由复测。耗时含本地 HTTP 处理、检索、核对和审计，随并行负载变化。首轮完整回归的两组 P95 为 14.77 ms、36.10 ms。召回按核对可见性后的检索候选去重取前五，先排混合检索结果，再补标题命中，早于判定是否可以摘答。另测原始向量前五均为 30/30。引用核对文档、块、块序号、起止字符和逐字原文。暴露检查覆盖检索器返回、私有候选、对外文档和引用，另有权限专项核对计数、重排入参及字段。

两组都用 SQLite 的真实 `sqlite-vec` 和 FTS5 索引，嵌入为固定 256 维字符二元组测试替身，未配置重排模型。另用真实 PostgreSQL `vector` 和 `pg_search` 验证关键词及向量范围，用模型替身确认标题、章节和正文各进入重排一次。去掉 FTS5 构建标签后，测试库按纯向量配置另跑 50 题通过。若运行时声明启用全文但索引故障，系统会提示检索不完整或不可用。上述数字只适用于该组合成题，未测行内真实语料、在线模型准确率或并发容量。

## 核对的边界

| 检查面 | 实现与实测 |
| --- | --- |
| 权限前置 | `bankspace.WrapShares` 提供可选范围，复用原生库权限、有效期和 `KnowledgeIDs`。按租户、库、文档、请求范围和就绪块取交集，空集停止。限定每组最多 8,192 份文档，当前只接受可验证范围的 SQLite 和 PostgreSQL 引擎。超限、未知引擎及部分召回失败均不得扩大范围。原生未接入该策略的流程不受这个上限约束。 |
| 读者与检索者 | 标题分页、目录、批取、详情、文档块、下载及空间计数核对现行状态、禁用和草稿。编辑者保留管理视图。仅检索者只收标题等有限字段，混合结果每文档最多一段 200 字，摘答最多 100 字，无全文跳转。另测无授权员工、无资料权的系统管理员、组成员变化、多来源、跨租户、重排前撤销与重排后降级。 |
| 原文摘答 | `POST /api/v1/bank/space/answers` 在服务端按空间和模型分组，复用原生标题、混合检索和重排。重新读取现行文档和就绪原文，核对来源、版本及访问级别。最多 3 篇各引一句，记录库、文档、版本、块和字符位置。相关性不足只列文档或明确未找到依据。检索失败和重排降级另行提示。字面证据规则偏保守，复杂改写、跨段推理或多行表格可能没有摘答。 |
| 审计与隐私 | 复用 `AuditLogService`。同一请求的 `bank.search`、`bank.answer` 及私有详情同事务写入，反馈事件和反馈值同事务写入。模拟详情表故障时未返回答案、未留下成功记录。原生标题和混合检索只记事件，含失败结果，不存联想输入。测试覆盖日志脱敏、重新装配服务、换人、换版、撤权、反馈和级联清理。 |
| 连接器 | 保留工具名和原有逐库子授权。按调用人的实时身份与权限过滤，外部库至少需要阅读权。发放、发现、执行和写入提交前都核验共享状态。已共享个人库只读，未共享个人库只允许本子授权创建且未经人工修改的草稿。验证单库、多库、混合连接、共享后禁写、冲突、撤权及成功事件缺失时回滚。详见[连接器说明](../../internal/bankconnector/README.md)。 |

通用事件不携带答案正文。`bank_answer_audits` 单独保存问题、最多 10 篇可见检索候选、相关文档、原句引用、结果与反馈。邮箱和连续长数字等按规则掩码，未做通用敏感信息扫描。`GET /api/v1/bank/space/answers` 只从本人最近 20 条中返回当前仍可核对的记录，候选权限或版本变化也可能隐藏整条。管理身份不扩大可见范围。`audit.retention_days` 控制上游每日清理，省略整个 `audit` 配置时默认 90 天，设置为 0 则关闭清理。私有详情随对应问答事件级联删除。连接器仍使用独立事件表，失败事件在回滚后尽力写入，数据库整体不可写时无法保证落盘。

## 页面与复验

`localhost:5199` 持续热加载。登录、首页、个人、部门、广场、详情、搜索、审批、用户组、连接器在 1440 和 390 像素下共检查 20 张截图，未发现页面横向溢出。共享实例仍使用旧后端，搜索页出现“检索暂时不可用”，原有标题搜索可用。未替换该实例或迁移现场库。

另用同一前端的真实组件接入临时 Go 路由和 SQLite 合成文档，身份由测试夹具注入，无关接口返回空数据。检查仅输入不提交、回车提问、悬浮引文、反馈落库、答案历史、仅相关、无依据及手机仅检索者无原文按钮。截图保留在本机 `.selftest/stone-1212/B1/` 和 `.selftest/phase2-1213/b1-*.png`。未做生产账号、完整阅读器跳转高亮或双外部客户端实测。

按[批次 0 环境说明](phase2-b0-regression.md)准备独立空目录和一次性数据库。`KXZ_TEST_PG_DSN` 指向已安装 `vector`、`pg_search` 的临时库，`WEKNORA_RETRIEVER_TEST_POSTGRES_DSN` 另指向无 `pg_search` 的空库。设置其余测试 DSN 后在仓库根目录执行，缺失条件时检查 `SKIP` 行。

```sh
go test -tags sqlite_fts5 -count=1 -v ./internal/bankspace ./internal/bankconnector ./internal/document ./internal/router ./internal/application/access ./internal/application/repository ./internal/application/service ./internal/handler ./internal/reranking ./internal/database ./internal/container ./internal/application/service/retriever ./internal/application/repository/retriever/sqlite ./internal/application/repository/retriever/postgres ./internal/middleware ./internal/types
go test -tags sqlite_fts5 -count=1 -v -run 'TestBankAnswer|TestBankRegression|TestBankRetrieval|TestConnector|TestSharedPersonal|TestMixedPersonal|TestLegacyPublication' ./internal/router ./internal/bankspace ./internal/bankconnector ./internal/database ./internal/container
go test -count=1 -run 'TestSaveWorksWhenTheFTS5ModuleIsNotCompiledIn|TestBankAnswer' ./internal/application/repository/retriever/sqlite ./internal/router
go build -tags sqlite_fts5 -o /tmp/kxz-server ./cmd/server
cd frontend
npm ci --prefer-offline --no-audit --no-fund
npm test
npm run type-check
npm run build
```

## 上线与回退

沿用[旧发布隔离操作单](legacy-publication-migration.md)，先盘点、隔离、核对和备份。SQLite `000064`、PostgreSQL `000148` 只新增问答详情表和索引。升级后先在隔离环境验证授权、撤销、审计写入和保留期清理，再配套切换前后端。回退时停止读写及连接器，归档新增审计，检出 `9fe831a6468c` 并恢复匹配快照。反向 SQL 会删除问答详情。回退也会撤掉本批的召回前过滤和共享个人库写入限制，复核前保持相关入口停用。
