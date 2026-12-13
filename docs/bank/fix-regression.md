# 昆小知 F1 至 F5 修复验收

2026 年 12 月 13 日。基线 `16feb72a8`。本轮保留 WeKnora 的租户、模型服务、入库、混合检索和权限接口，未迁移开发数据、开放新角色权限或调整连接器工具清单。

**验收结论**　隔离首装、原生 PostgreSQL 检索、双库基准和页面回归通过。指定用例中无权暴露和无依据正式结论均为 0。真实材料仅在本机隔离环境内使用。模型联调用本地替身，验证了选型、鉴权、调用、索引和回退，实际供应商质量与生产网络尚未验收。

## 各批次

| 批次 | 提交 | 验证与边界 |
| --- | --- | --- |
| F1 | `abe024dae` | 新连接默认空选，重开清空，移除可写范围时清除草稿能力。3 项定向测试，覆盖空列表及 1、10、50、51 库。5199 实测 10 库、手动全选、取消重开、单库创建和撤销。 |
| F2 | `1c1f19efe` | 内置模型模板、Admin 配置提示、个人与部门建库默认绑定。26 项后端、41 项前端定向测试。独立首装确认租户隔离和新库绑定，F5 再验页面配置、重启和新员工。 |
| F3 | `5f015bca7` | 按主体和字段核对原句、表格及复合问题，区分相关、缺依据、失败与重排降级。31 项后端、7 项前端定向测试，双库 50 题和下述样本回放。 |
| F4 | `b74b08e62` | 答案卡与审计共用来源交互。39 项前端测试及类型检查。普通文本、表格和 TXT 首次与再开共 6 次，DOCX 8 次，另测触屏、跨页、撤权。 |
| F5 | 本报告所在提交 | 按需提示缺失格式，配置返回保留上传批次，按引擎能力拆分格式，保留未展示规则。设置和阅读页解释号码校验。全量前端、后端专项和页面验收见下。 |

F5 提交号可用 `git log -1 --format=%h -- docs/bank/fix-regression.md` 核对。各批次在提交前复核暂存内容。F5 从暂存树独立导出源代码，使用同一依赖缓存，重跑最终前端测试、类型检查和生产构建。后端自 F3 后无业务代码变更。

## 空库、模型与权限

1. 从 `template0` 创建独立 PostgreSQL 17 数据库，业务表数为 0，使用新数据卷、文件卷和独立 Redis。启用 `vector` 与 `pg_search`。按照[全行模型首装说明](bank-first-install.md)挂载三项内置声明。自动迁移到 149，`dirty=false`。注册前用户、知识库、文档均为 0。没有复制开发库账号、资料或旧模型。
2. 页面注册首任 Admin，关闭首装入口后重启。通过内置卡片为文本、向量、重排逐项设置凭据并保存。后台通过公开接口建立两个演练部门并任命管理员，页面审核注册和共享。甲部门管理员审核本部门普通用户，乙部门看不到待办。再重启并换新账号，三类默认配置保留，员工无需再配置。
3. 使用 5199 热加载前端，浏览器将 API 请求定向到隔离服务，禁止访问其他站点。普通员工和部门管理员分别建个人库、部门自建库、上传 TXT，员工按权提问。个人库共享获批后，发布人仍为 `manage`，审批人仅为 `read`。员工和部门管理员进入模型设置仅见个人设置，向模型创建接口提交空对象均返回 403，读内置模型无凭据或网关地址。重启后新员工另建库、上传、提问、打开引用，并复查连接器默认空选。
4. 五个账号和一个部门工作区共 6 个租户。7 个演练库绑定同一对文本、向量 ID。验收时 174 条向量实存均为 1024 维。模型端记录三类请求携带鉴权，三份真实 DOCX 均有本地固定摘要返回值，23 个回放问题的重排状态均为 `ok`。问答只摘原文，不使用固定摘要生成答案。
5. 模型替身位于禁止外网访问的隔离网络，向量和重排均为确定性测试实现。强制重排返回 503，页面提示回退，引用保留；阻断一次提问后可重试。5199 原有日志中有 `qwen3-rerank` 调用超时及降级。本轮未将真实资料发给智云或其他外部服务，未把开发机网络问题列为生产缺陷。

## 质量与页面证据

| 检查 | 结果 |
| --- | --- |
| SQLite FTS5 与 PostgreSQL 业务分支 | 每个分支均为召回 30/30、向量 30/30、引用 30/30、应拒 20/20。无依据结论、误拒、无权暴露均为 0。审计、失败、变体、注册、治理、混合检索均有实际 `PASS`。 |
| 数据库与索引区分 | `TestBankAnswerEvaluation` 的 PostgreSQL 分支仍使用 SQLite 检索索引。另跑 `TestBankRegressionHybridSearch/postgres/native_postgres`，并在首装 PostgreSQL 实例完成实际入库和提问。配置权限单测使用 SQLite，另以首装环境的 403 和脱敏响应补证。`TestSensitivePostgresQueries` 是 SQL 模拟，另有真实 PostgreSQL 页面验证。 |
| 真实资料与对照 | 3 份 DOCX、2 份 MD 和 TXT 对照均完成解析。11 条历史问题、6 条逐篇原句或短句、6 条补充问题共 23 次，含重复历史问法。20 次有摘句、2 次仅列相关文档、1 次无依据。22 处引用按文档、切片、字符位置与原句逐一核对通过。包含只回答有依据子问的情况，两条分析或比较题未生成归纳。 |
| 隔离与引用 | 乙部门对 3 个无权问题均无文档和引用，部门库计数为 0。标题、计数、撤权与版本另有专项。撤销阅读后旧入口返回 403，审计不再返回该条。仅检索不跳全文。长文第 46 个切片的证据从第 433 字开始，超出仅检索的 200 字摘录，两个问法均无依据，授予阅读后均能引用。保留现有边界。 |
| 定位与键盘 | 引用悬停、点击、关闭后再次通过键盘打开、审计两处入口、第二页高亮和 412 像素触屏均通过。检查高亮文字和可视区域。输入法组词不提交，选中结果回车打开，普通回车提问。 |
| 格式提示 | 文档列表无常驻格式数。管理员的解析设置仍列 7 个缺引擎格式。混选 DOCM 和 TXT 仅提示 DOCM，返回原批次后 TXT 可继续入库。员工无平台配置入口。管理员和员工均能看到受损 PDF 的真实解析失败。纯文本改后缀和空白 TXT 可被解析器接受，不能用来断言失败。 |
| 治理 | 关闭时不返回扫描结果。开启后使用合成号码，合规校验样本各命中 1 处，非法日期、错误校验位及错误 Luhn 未计入，列表与阅读页可核对。再次关闭不返回结果。扫描失败、不完整和等待状态通过后端及组件测试，未在页面伪造故障。 |

本机证据在忽略目录 `.selftest/fix-1213/`，不随仓库分发。可查 `f1-empty.png`、`f5-configured.png`、`f5-approve-registration-DeptLead.png`、`f5-after-answer.png`、`f5-plain-second.png`、`f5-audit-reader-1.png`、`f5-no-access.png`、`f5-degraded.png`、`f5-upload-mixed.png`、`f5-admin-return.png`、`f5-bad-user.png` 和 `f5-governance-help.png`。真实原文、问题、截图、凭据和原始日志均不入 Git。

## 重跑与回退

- 前端在 `frontend` 下执行 `npm test`、`npm run type-check` 和 `npm run build-only`。1,380 项通过，0 跳过。构建成功，仍有部分包超过 500 kB 的提示。
- 后端以独立回环测试库配置 `KXZ_TEST_PG_DSN` 和 `KXZ_CONNECTOR_TEST_PG_DSN`，另用独立空测试库配置 `WEKNORA_RETRIEVER_TEST_POSTGRES_DSN`，启用 `sqlite_fts5`。使用专用测试库，不指向业务数据库。第一次专项 104 项，补跑文档、访问、PostgreSQL 检索仓储与连接器包 61 项，两轮含重复，均无失败或跳过。可在仓库根目录执行以下命令复核日志，缺少目标分支或指标不合格时返回非零。日志核验不代替页面检查。

```sh
npm --prefix frontend test > frontend-test.log
go test -tags sqlite_fts5 -count=1 -v -run 'Test(Bank|Department|Governance|Sensitive|.*Registration|.*BuiltinModel|.*DefaultModel|.*Rerank|.*Citation|.*ModelCredentials)' ./internal/router ./internal/bankspace ./internal/bankconnector ./internal/reranking ./internal/types ./internal/handler ./internal/application/service ./internal/middleware > bank-go.log
go test -tags sqlite_fts5 -count=1 -v ./internal/document ./internal/application/access ./internal/application/repository/retriever/postgres ./internal/bankconnector > bank-extra.log
node scripts/bank-fix-acceptance.mjs frontend-test.log bank-go.log bank-extra.log
```

5199 仍使用原开发库和模型绑定。旧 8 维索引不自动重建，Admin 私有模型不自动发布。全行默认须按首装说明配置。刷新前已在仓库外保留 PostgreSQL 备份并用 `pg_restore -l` 检查目录。保留原后端镜像 `kxz-ui-app:16feb72a8` 和原卷。如需回退，先停止新版本写入，切回原镜像及对应前端版本，核对健康检查、迁移 149 和账号数量。本轮无表结构变更，正常回退无需恢复数据库。按代码批次撤销时从 F5 向前逆序处理。
