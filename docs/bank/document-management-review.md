# 文档管理审查

**已提交的受控发布后端能稳妥地切换版本，但界面没有完整接通效期和续版。未提交的新实现更贴近 WeKnora，建议保留其主干，先解决旧数据重新可见、未来替代无法纠正和复核内容可能变化的问题，再用于正式制度库。**

| 优先级 | 主要发现 | 建议决策 |
| --- | --- | --- |
| 已提交 · 交付限制 | 界面只能从退回记录续版，不能设置效期。到达生效时刻后仍需人工核对索引。 | 若继续交付 HEAD，补齐入口并说明人工切换条件。若直接切换新实现，跳过旧界面改造。 |
| P0 · 有旧发布数据的升级 | 空间迁移删掉版本和审计表，保留原生知识与切片。SQLite 样本中，原先不可见的 3 条旧记录全部通过了新效期筛选。 | 迁移前拦截或隔离，不能依靠迁移后扫描补救。空库不受此项影响。 |
| P1 · 新实现 | 未来版一通过就锁住旧版的废止入口。提前废止未来版也不会取消已排定的替代。 | 分开处理“立即废止现行版”和“取消尚未生效的替代”。 |
| P1 · 新实现 | 审批修订号没有绑定正文。上传与改策略、删除与移动也存在不同的写入条件。 | 先修写入时的状态校验和并发保护，避免审错正文、漏管和部分删除。 |
| P1 · 新实现 | 图片资源代理和自动 Wiki 生成没有遵循同一套有效性规则。 | 补齐资源读取条件，正式制度库先限制自动派生。 |
| P2 · 检索与维护 | 混合检索在召回后剔除失效项，计数、提醒和部分历史查询口径也有差异。 | 二期复用原生检索参数和现有权限装配，集中收敛。 |

## 审查范围

审查日期为 2026 年 12 月 12 日。区分以下三份代码，避免把工作区风险归到某个已有提交。

- **已提交**以 `main` 的 `bfb80efd9e9a` 为准。最近五个提交 `222f27f8f..bfb80efd9` 主要涉及界面、图谱说明和多库连接器。`8c93cdc6d` 改了受控发布界面，`bfb80efd9` 给连接器增加选库。再往前的 `ef3d884f7`、`222f27f8f` 涉及复核人选择和跨工作区复核。实际版本逻辑追溯到 `a2c87df02`、`092d4adb3`、`e6fba9de2`、`e5f97e8bc`、`4f1b3266b` 等提交。
- **工作区**包括相对 HEAD 的修改和未跟踪文件。`internal/bankspace/documents.go`、`internal/types/document_control.go`、`internal/document/`、新管理界面及两组迁移均未提交。`docs/bank/document-management.md` 是这套实现的业务口径。`git log --all` 未找到上述新文档管理文件的提交记录。
- **上游对照**采用本仓库行内改造前的 `71c32af92`。下文“已提交”里的行号对应 `git show bfb80efd9:<路径>`，其余行号对应审查时的工作区。测试结果与根据代码推导的风险分列在文末。

## 已提交的受控发布

### 版本切换可靠，定时生效依赖人工

`bankpublication` 分开维护业务记录、递增版本号、当前生效指针和并发修订号。草稿支持幂等重试，退回后有改动可另建版本。提交、复核、索引就绪、正式发布分步进行。切换时锁记录头，校验版本、状态和修订号，在同一事务内替代旧版、更新指针并写事件。撤回当前版会清空指针，旧版不会复活。这些复杂度有实际用途。

时间按 UTC 时刻比较，精确到微秒，有效区间为 `[effective_at, expires_at)`。到达失效时刻即退出读取范围，即使存储状态仍为 `published`。新版通过复核只进入 `indexing`，到达生效时刻且原生索引就绪后，还要复核人执行 `reconcile`。如果没人操作，旧版在自身有效期内继续生效，旧版先到期则出现空档。原说明已明确不自动发布，业务上不能把这里的生效时间理解成无人值守的切换承诺。

依据见 `internal/bankpublication/domain.go:111`、`:203`，`internal/bankpublication/store.go:174`、`:226`、`:327`、`:382`，`internal/bankpublication/projection.go:36`、`:52`，`internal/router/routes_bank_publication.go:225` 和 `internal/bankpublication/README.md`。

### 界面无法完整维护已发布版本

后端允许对 `published`、`withdrawn` 等链尾用原 `record_id` 续版，也接受生效和失效时刻。前端虽然解析了这两个时间字段，创建文本和上传文件时均未提交它们。“新版本”按钮及 `revise()` 只允许已退回且可再次提交的记录。用户从空白表单重发已发布制度会建立另一条记录，原版不会随之被替代。两条记录各自发布后可以同时命中。

依据见 `internal/bankpublication/store.go:198`、`:226`，`frontend/src/api/bankControlled.ts:90`、`:240`，`frontend/src/views/knowledge/controlled/ControlledPublication.vue:150`、`:159`、`:263`。若还要交付 HEAD，应补齐原记录续版、时区和截止时刻输入，明确提示人工核对索引。若直接切换到工作区方案，无需补建将被移除的旧界面。

## 工作区的状态与时间

**保留按日期推导有效性的做法。** `document_state` 表示工作流，`parse_status` 表示解析进度。过期、待生效、已被替代按查询日计算，无需每天改状态。`DocumentRevision` 用于防止并发覆盖，`DocumentDetails.Version` 是业务名称，`Series` 与前后文档 ID 表示版本关系。三者用途不同。

| 场景 | 当前行为 | 判断 |
| --- | --- | --- |
| 普通文件、扫描存量 | 空状态与 `suggested` 保留原可见性。新受管文件为 `pending`，提交复核后为 `review`，退回回到 `pending`。 | 符合渐进纳管。扫描不会立即隐藏旧文件，退回后也不会自动重新公开。 |
| 已通过 | 按上海自然日计算。生效日和截止日均包含，替代日和废止日均排除。多个终止条件同时存在时，最早的边界生效。 | 适合按日发文。查询某天按登记日期判断，不重建当日权限或系统快照。 |
| 长期、未明确 | 均无自动截止日，`term` 区分两者。仅开版本管理且未填生效日时取通过日。 | 语义清楚，未明确需持续核对。关闭库开关后，原文件的策略快照和截止日继续有效。 |
| 版本替代 | 通过时才在同库查找并锁定旧版，要求旧版已通过、支持版本且没有后继。双向关联、替代日、修订号和事件同事务更新。 | 正常路径能防止两个新版同时接上同一旧版。允许旧版先过期形成空档，新版到期后不恢复旧版，符合说明。 |

依据见 `internal/types/document_control.go:13`、`:72`、`:92`、`:108`，`internal/bankspace/documents.go:107`、`:292`、`:330`、`:352`、`:385`，`internal/bankspace/documents_test.go:93`。`Current()` 与 `CurrentDocumentSQL()` 已有一致性测试。以下问题仍需单独处理。

### P0　升级后旧版本可能重新进入检索

旧版把核准文本存入发布表，用 `manual` 类型和 `bank_publication` 渠道创建原生知识行，另有原生切片。原读取范围依赖发布表的当前指针、状态、时刻和索引就绪条件。旧版撤回、替代、过期均不保证物理删除原生行。

SQLite `000062` 和 PostgreSQL `000146` 撤销旧发布连接器授权，删除 `bank_publication_*` 和旧权限表，保留原生库。随后 `000063` 和 `000147` 给存量知识默认写入空状态，新谓词直接放行。新扫描又只处理 `file`、`file_url`、`url`，无法接管旧 `manual` 行。**有库访问权的用户可能重新搜到已撤回、已替代、已过期的内容。** 即使原生行不可读，旧草稿正文、版本关系与发布事件也会随表删除。

依据见已提交的 `internal/application/service/knowledge_bank_publication.go:87`、`internal/bankpublication/projection.go:52`，工作区 `migrations/sqlite/000062_bank_spaces.up.sql:93`、`migrations/versioned/000146_bank_spaces.up.sql:93`、`migrations/sqlite/000063_document_management.up.sql:3`、`migrations/versioned/000147_document_management.up.sql:3`、`internal/bankspace/documents.go:97`、`internal/application/repository/knowledge.go:1139`。`docs/bank/document-management.md:35` 已提示备份，迁移本身没有数据检查。

**现在处理。** 在删除旧表前按租户、库、`native_id` 盘点。只要有旧记录或未归属的旧渠道行，就暂停破坏性步骤，保留版本、正文、事件及授权映射，并隔离原生行和派生索引。核对后只放行明确批准迁入的版本。旧的排他时刻不能直接截成包含当天的截止日，尤其是上海零点和日中失效。若迁移已经执行，先隔离旧渠道，再从备份核对恢复。仅补一条后续迁移无法重建已删历史。

### P1　预定替代后，现行版无法紧急废止

设 A 仍有效，B 已通过并定于 2027 年 1 月 1 日生效。批准 B 时已写入 `A.replaced_on` 和 `A.next`。2026 年 12 月 12 日若 OA 要求 A 立即废止，服务端会因 `replaced_on` 非空拒绝，界面也隐藏按钮。若此时撤销的是尚未生效的 B，系统只废止 B，A 到原定日期仍退出，届时两版都无效。A 已有后继，B 又已废止，二者均不能作为下一版的前驱。

依据见 `internal/bankspace/documents.go:189`、`:366`、`:380`、`:462` 和 `frontend/src/views/knowledge/DocumentReview.vue:222`。现有说明确实限制废止有后继的文件，问题在于缺少处理这两类 OA 变更的动作。

**现在处理。** 允许对尚在生效的 A 单独登记废止日，保留 B 的预定日。对未生效且无后继的 B 提供“取消预定替代”，同一事务锁定并校验双方，解除未来截断，保留取消事件。已经生效的 B 被废止时继续禁止 A 自动恢复。多级未来链先限制为从尾部取消，避免隐式重排。

### P1　审批修订号不能证明正文未变

管理页用独立请求读取切片正文，提交只检查 `document_revision` 和解析是否完成。待确认期间允许编辑切片。编辑甲打开正文后，编辑乙改完切片，甲仍可用旧修订号确认。未开复核时，新正文可以直接通过。另一个窗口是切片写请求先通过中间件，随后文档进入复核，最后切片事务只核对 `content_revision`，仍可能写入。重新解析也先读 `Locked()`，稍后才普通保存。`<-:create` 能保护管理字段，却不能把同一份正文绑定到审批决定。

依据见 `internal/bankspace/documents.go:231`、`:397`、`:423`、`:453`，`internal/middleware/kb_access.go:256`，`internal/application/service/chunk.go:502`、`:612`，`internal/application/repository/chunk.go:437`、`:463`，`internal/application/service/knowledge_process.go:3161`、`:3299`。

**现在处理。** 复用原生切片修订号和解析批次，给核对视图返回可校验的内容标识。正文变更与提交都在写入时检查同一父文档，变更时递增管理修订号并清除旧建议。确认、复核遇到内容变更应要求重读。短期也可先禁止受管文件直接编辑切片，同时保留失败重试并令旧核对结果失效。

### P1　策略切换和删除存在两处写入冲突

- **开启全库管理时可能漏管。** 上传先读取库策略，保存文件后才插入知识行。若管理员在中间开启全库复核并扫描存量，扫描看不到尚未插入的行，上传又可能按旧策略落为空状态。库设置的 `expected` 只保护两次设置更新。应在共同落库入口与改策略事务协调，写入前重读并确认库策略，文件存储和解析继续留在事务外。见 `internal/application/service/knowledge_create.go:68`、`:206`、`:219`，`internal/application/service/knowledge_create_helpers.go:35`，`internal/application/repository/knowledge.go:57`，`internal/bankspace/documents.go:118`。
- **移动限制误伤删除。** 计划层的 `Locked()` 不锁 `pending`、`suggested`，异步删除还以清理上下文执行。实际标记 `deleting` 复用 `UpdateKnowledgeForTransfer`，新增的 `document_state=''` 拒绝所有受管文件。待确认或解析失败的受管文件也会报变更冲突。混合批次逐条提交，前面的普通文件可能已进入 `deleting`。应在入队和执行时统一检查整批，把“可移动”和“可删除”分开，保留条件更新与受保护历史。见 `internal/handler/knowledge.go:1955`，`internal/application/service/knowledge_delete_plan.go:132`，`internal/application/service/knowledge_delete.go:489`、`:818`，`internal/application/repository/knowledge_transfer.go:26`。

### P1　失效控制未覆盖所有派生内容

- **图片。** 图库查询已过滤，库级资源代理仍以库授权和“绑定到未删除文档”为准。若只读用户曾保存某张图片的引用，唯一来源过期或废止后，绑定检查仍可能通过。应要求至少一个当前可读的绑定来源，单独保留已授权编辑者的历史查看能力。见 `internal/router/files.go:337`、`:372`，`internal/application/access/files.go:87`，`internal/application/repository/resource_references.go:18`，对照 `internal/application/repository/chunk_image_assets.go:165`。
- **Wiki。** 开启自动生成时，后处理在解析完成前就可把正文交给 Wiki，存活检查没有核对审批状态。待确认或未到生效日的文件也可能贡献页面。说明里已提示旧页面不会自动撤回，这里还涉及首次发布前的生成。正式制度库可先停用该组合，已有页面单独核对。二期按来源追踪生成、失效和重建，避免让“解析完成等待 Wiki、Wiki 等待审批、审批等待解析完成”形成循环。见 `internal/application/service/knowledge_post_process.go:207`、`:320`，`internal/application/service/wiki_ingest.go:3056`，`internal/handler/wiki_page.go:436`。

### P2　时间口径和版本规则仍有边界

| 边界 | 可观察结果与取舍 |
| --- | --- |
| 生效日留空 | 只有启用版本管理才补通过日。仅管日期的文件留空时，历史查询把空串当作无下界。若要表达“此前不详”，建议单列未知起始日，避免把未知当作历史有效。历史查询本身不承诺还原系统快照。见 `internal/bankspace/documents.go:193`、`:313`、`:354`。 |
| “失效日”与“有效至” | 提取规则把两者都填到含当日的 `through`。原文若指当天起失效，照单确认会多一天。保留原句，提示选择“当日起失效”或“含当日”，不统一减一天。见 `internal/document/extract.go:30`、`:89`，`frontend/src/views/knowledge/DocumentReview.vue:70`、`:160`。 |
| 补录历史与同日替代 | 允许与旧版同日生效，也允许有明确起止日的已过期新版截断仍在用的旧版。前者可使旧版按日有效区间为空，后者会让今天无现行版。保留历史补录能力，提交前显示受影响区间和空档，正式制度库要求确认影响。见 `internal/bankspace/documents.go:324`、`:373`、`:381`。 |
| 版本标识与规则降级 | 只检查相邻名称不同，`V1 → V2 → V1` 可成立，独立成文也可同名。库策略从“版本＋复核”改成“仅版本”后，新文件可以不经复核替代旧版。若要求同系列持续复核，应在关联时强制执行或要求管理员确认降级。名称唯一性取决于业务，现阶段不宜按标题或全库版本名设唯一键。见 `internal/bankspace/documents.go:370`、`:376`、`:435`。 |
| 提醒和计数 | 首页与到期筛选会排除截止日前已安排替代的记录，前端徽标只看是否进入 30 天。库卡片和目录统计也没有区分读者可见数与管理库存量。见 `internal/bankspace/document_tasks.go:54`，`internal/bankspace/documents.go:195`，`frontend/src/views/knowledge/documentPolicy.ts:33`，`internal/bankspace/libraries.go:249`，`internal/application/repository/knowledge.go:262`。 |

## 与 WeKnora 的结合

**复用做得较好，业务边界还可以更清楚。** 本地上游的 `ManualKnowledgeMetadata.Version` 服务于手写内容，`Chunk.ContentRevision` 服务于切片编辑，`ReplaceKnowledgeFile` 在原知识行上更换文件。这些能力都不能单独表达两份不同原件按日期交替生效。保留每版独立的 `Knowledge.ID`，另存关系和效期，是合理的扩展。对照 `71c32af92` 的 `internal/types/knowledge.go:320`、`internal/types/chunk.go:150`、`internal/application/service/knowledge_replace.go:41`。

| 位置 | 复用与代价 |
| --- | --- |
| 已提交的受控发布 | 独立表和状态机便于审计，复用手写知识任务。`internal/bankread/reader.go:324` 在召回前限定 ID、返回前复查，值得保留这种约束。但 `internal/bankread/native.go:49`、`:112` 自写了一套受限文本读取和匹配，`internal/application/service/knowledge_create.go:42`、`:1375` 与 `internal/application/service/knowledge_process.go:1042`、`:3964` 在通用流程判断专用渠道。旧文本通道的安全限制有其用途，长期并存会承担两套读取和入库规则的维护成本。 |
| 工作区的原生流程 | 沿用文件、网页、文件链接的创建、去重、存储、异步解析、切片和索引。标题检索在计数分页前过滤，图谱证据、图库和连接器复用有效性条件。`internal/container/container.go:183` 的 `WrapShares` 和 `internal/router/bank_space.go:18` 展示了已有装配方式。没有发现整套复制上游解析或向量检索流程。 |
| 工作区的耦合 | 行内策略和字段嵌入 `KnowledgeBase`、`Knowledge`，上海日期与 GORM 谓词进入 `types`。三个创建分支重复初始化，解析器直接识别受管状态，handler 和中间件重复决定历史查看资格。`bankspace/documents.go:231` 又直接按表拼正文。移动条件影响删除，已经体现了共用通道里加入专用规则的成本。 |
| 混合检索 | `internal/application/service/knowledgebase_search.go:269`、`:542`、`:572` 先取有限候选，仅透传传入的 `KnowledgeIDs`。`internal/application/service/knowledgebase_search_results.go:59` 才剔除非现行项。过期旧版可能占满候选，使现行版漏召回。`internal/application/service/knowledgebase_search_rerank.go:131` 在重排前已做这次过滤，不能据此断言失效正文已返回或已送给重排模型。 |

## 收敛顺序

| 时机 | 最小改动范围 | 风险与收益 |
| --- | --- | --- |
| 升级前 | 旧空间迁移前加数据检查、隔离与核对。保存旧记录到新文档的映射，核对历史事件、切片和索引。 | 数据不可逆风险最高。未运行旧发布的环境可凭空库核验通过。已执行的迁移走补偿流程。 |
| 正式启用前 | 在 `bankspace` 补齐废止和取消动作。复用 `persistKnowledgeForCreation`，把策略确认放到共同写入点。切片、重解析、删除分别校验父文档状态，修资源绑定并限制 Wiki 组合。 | 中等改动，重点回归普通文件的删除、解析重试、旧版只读和异步任务。无需重写工作流。 |
| 二期检索批次 | 从授权库与文档有效性生成范围，与调用方 `SearchParams.KnowledgeIDs` 求交，显式空集直接返回空。沿用原生分库、存储和模型调度，保留召回后复核。统一列表、目录、首页和读者计数。 | 多存储兼容性与大库 ID 数量需要压测。若业务要求失效内容不得进入任何召回候选，应提前到启用前。与 `docs/bank/phase2-plan.md:71` 一致。 |
| 二期治理批次 | 把状态转换和时间判断收在文档领域逻辑，权限与历史查看决策通过现有装配注入。查询侧统一封装 SQL 条件，解析侧只传递文本和来源，管理服务负责识别与缓存。 | 先收敛调用点，保留现有查询列和事件表。只有需要系列唯一约束、整链查询或复杂更正时，再把 JSON 关系提为带约束的独立表。现在拆全套旁表会增加联查、迁移与双写风险。 |

## 验证与限制

- **已运行。** 从 `git archive HEAD` 取已提交代码，在隔离容器中通过 7 项发布与原生读取测试，包含 `TestStoreApprovalSupersessionAndExpiry`。工作区只读挂载，启用 CGO 和 `sqlite_fts5`，9 个 Go 包的定向回归通过 98 项顶层测试，包含 `TestDocumentLifecycle`、`TestDocumentVisibilityInSearchAndParserUpdates`、`TestSearchResultsSkipNoncurrentPolicies`。前端 `documentPolicy.test.ts` 和 `DocumentReview.test.ts` 共 5 项通过。
- **已验证 SQL。** 在内存 SQLite 建最小依赖表，执行仓库的 `000055`、`000056`，放入已替代、已撤回、已过期各一条及其原生行和切片。旧指针、状态及时间条件命中 0 条，运行 `000062`、`000063` 后，实际 `CurrentDocumentSQL` 命中 3 条，切片保留 3 条，管理扫描可选 0 条。另用构造的文档状态验证了未来版提前废止后的空档、空起始日的历史命中及删除检查点的空状态条件。以上为数据层验证，未模拟完整用户访问。
- **未实测。** `TestConnectorMatrix/PostgreSQL` 和 `TestBankRegistrationRoundTrip/postgres` 因未提供隔离测试数据库而跳过。PostgreSQL 迁移只做静态核对。未跑真实并发交错、完整资源代理或 Wiki 生成、外部检索引擎及生产数据升级。现有顺序提交和旧修订号测试不能证明并发安全。
- **优先补验。** 两个新版同时替代同一前驱只能有一个成功，另一事务不能留下事件或单边关系。复核与编辑、重解析交错时必须拒绝过时决定。开启全库管理并扫描期间完成的上传不能漏管。混合删除失败不得留下部分 `deleting`。用同一读者核对临界日前后的标题、正文、图片、Wiki 和连接器结果，再以旧版占满候选池验证现行版召回。
