# 旧受控发布升级前的隔离与核对

SQLite `000062` 和 PostgreSQL `000146` 会撤销发布授权并删除旧发布、权限、读者表。紧随的 `000063` 和 `000147` 会让存量知识以空文档状态进入新流程。**先停流量与写入，保留旧库和索引，只让核对通过的新环境对外服务。** 本批不自动转换、删行、软删除或放行任何旧版本。

## 先隔离

1. 停旧版、新版所有副本、连接器、解析和索引任务、定时任务及读取这些库的其他服务。切断检索和导出入口，使旧队列无法投递到新环境。已升级的环境立即执行同样的隔离，保存可能暴露期间的访问日志。
2. 对数据库、原件、索引、图谱、Wiki 和任务队列取一致快照。SQLite 用在线备份接口或完整停机后的数据库快照，不能只复制仍有 WAL 的主文件。PostgreSQL 保存可恢复的备份和对应时间点。记录来源、时间、版本、校验和和保管人。在隔离网络做恢复演练，保留原库只读，禁止应用账号连入。
3. 在恢复副本上盘点。SQLite 用 `sqlite3 -readonly` 并启用 `.bail on`，PostgreSQL 用只读账号、`psql -X -v ON_ERROR_STOP=1` 和 `BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY`，结束时 `ROLLBACK`。核实目标库、PostgreSQL `search_path` 与服务配置一致。使用能核对全部租户的账号。清单按受限审计资料保存，不输出正文、标题、凭证或令牌散列。

## 判断路径

```sql
SELECT version, dirty FROM schema_migrations;
```

| 情况 | 处置 |
| --- | --- |
| 正常新装，无既有业务表及迁移历史 | 直接跑完整迁移。 |
| 已有旧发布表，空间迁移尚未执行 | 跑下方原生与旧表两组查询。四张旧发布表和旧渠道均为空才可原地升级。即使发布记录为空，仍应备份即将退出的旧授权和审计数据。 |
| 已执行空间迁移，含仅到 `62` 或 `146` 的环境 | 先跑原生查询，再在迁移前备份上跑全部查询。旧表消失不能证明旧数据为空。确认原来用过发布而没有可核对备份时保持隔离，登记无法恢复的范围。 |
| 版本与表结构不符、查询失败、版本多行或脏标记 | 停止升级，核实最后一次成功的版本和物理结构，从一致快照恢复到隔离库再核对。不要执行 `force`、手改版本、改渠道、清空表或用 `down` 补历史。 |

Go 在 `Up` 和自动修复前检查。`legacy_publication_blocked` 表示禁止上线，包括发现旧行或无法完成检查。正常预检命中不会推进迁移版本。直接跑迁移文件必须使用整文件事务、首错即停，不能逐句忽略错误。外部迁移驱动可能先把目标版本写为 `dirty` 再遇到 SQL 拦截。两个数据库的空间、文档迁移即便查不到旧行也禁止自动清除这两个版本的脏标记。停写核对后从升级前快照重新执行。关闭自动迁移不会解除启动检查。

## 原生清单

两库通用。按租户、库、原生 ID 导出，包含软删除、禁用、非 `manual` 及解析失败的行。切片按原生 ID 计数，跨租户或跨库的切片单列复核。

```sql
SELECT k.tenant_id, k.knowledge_base_id AS kb_id, k.id AS native_id,
       k.type, k.deleted_at, k.parse_status, k.enable_status,
       (SELECT COUNT(*) FROM chunks c WHERE c.knowledge_id=k.id) AS chunks_total,
       (SELECT COUNT(*) FROM chunks c WHERE c.knowledge_id=k.id
          AND (c.tenant_id<>k.tenant_id OR c.knowledge_base_id<>k.knowledge_base_id)) AS misplaced,
       (SELECT COUNT(*) FROM chunk_images i WHERE i.knowledge_id=k.id) AS images_total
FROM knowledges k WHERE k.channel='bank_publication'
ORDER BY k.tenant_id, k.knowledge_base_id, k.id;
```

## 旧表清单

在空间迁移前的副本执行。以下为 SQLite `61`、PostgreSQL `145` 的结构。更早的版本按已存在的表分段核对，`55` 和 `139` 尚无 `source_sha256`。空结果也要记录零值。任何一张发布表单独有行均拦截，不能只看关联成功的版本或当前指针。

```sql
SELECT 'records' AS kind, tenant_id, kb_id, COUNT(*) AS n
  FROM bank_publication_records GROUP BY tenant_id, kb_id
UNION ALL SELECT 'versions', tenant_id, kb_id, COUNT(*)
  FROM bank_publication_versions GROUP BY tenant_id, kb_id
UNION ALL SELECT 'requests', tenant_id, kb_id, COUNT(*)
  FROM bank_publication_requests GROUP BY tenant_id, kb_id
UNION ALL SELECT 'events', tenant_id, kb_id, COUNT(*)
  FROM bank_publication_events GROUP BY tenant_id, kb_id
ORDER BY 2, 3, 1;

SELECT v.tenant_id, v.kb_id, v.record_id, v.number, v.native_id, v.status,
       v.revision, v.effective_at, v.expires_at, v.source_sha256, r.active_version, r.latest_version,
       CASE WHEN r.record_id IS NULL THEN 'missing_record'
            WHEN k.id IS NULL THEN 'no_native'
            WHEN k.tenant_id<>v.tenant_id OR k.knowledge_base_id<>v.kb_id THEN 'wrong_owner'
            WHEN k.channel IS NULL OR k.channel<>'bank_publication' THEN 'wrong_channel'
            ELSE 'matched' END AS binding,
       (SELECT COUNT(*) FROM bank_publication_requests q
         WHERE (q.tenant_id,q.kb_id,q.record_id,q.number)=(v.tenant_id,v.kb_id,v.record_id,v.number)) AS requests,
       (SELECT COUNT(*) FROM bank_publication_events e
         WHERE (e.tenant_id,e.kb_id,e.record_id,e.number)=(v.tenant_id,v.kb_id,v.record_id,v.number)) AS events,
       (SELECT COUNT(*) FROM chunks c WHERE c.knowledge_id=v.native_id) AS chunks_total
FROM bank_publication_versions v
LEFT JOIN bank_publication_records r USING (tenant_id,kb_id,record_id)
LEFT JOIN knowledges k ON k.id=v.native_id
ORDER BY v.tenant_id,v.kb_id,v.record_id,v.number;

SELECT k.tenant_id, k.knowledge_base_id AS kb_id, k.id AS unbound_native_id
FROM knowledges k WHERE k.channel='bank_publication' AND NOT EXISTS (
    SELECT 1 FROM bank_publication_versions v WHERE v.native_id=k.id
      AND v.tenant_id=k.tenant_id AND v.kb_id=k.knowledge_base_id
);

SELECT g.tenant_id, g.kb_id, g.id AS grant_id, g.connection_id, g.revoked_at,
       b.kb_id AS bound_kb, b.user_id AS bound_reader
FROM bank_connector_grants g LEFT JOIN bank_connector_reader_bindings b ON b.grant_id=g.id
WHERE g.scope_kind='published' OR b.grant_id IS NOT NULL
ORDER BY g.tenant_id,g.kb_id,g.id;
```

对账时用版本明细的 `requests`、`events` 合计对照分组总数，按记录核对 `latest_version` 和 `active_version`，逐个解释无原生行的草稿、无版本的记录、渠道不符和无归属的原生行。保留四张发布表全文、`bank_access_*`、`bank_enrolled_readers`、`bank_reader_changes`、`bank_connector_*` 和原生、切片表的受限备份。在隔离副本逐版校验正文摘要与事件顺序，`source_sha256` 只表示原始上传文件的摘要，不能代替正文摘要。

## 逐项核对后切换

1. 用原生清单和旧版本清单的 **并集** 建立隔离台账。每条保存原租户、库、记录、版本、`native_id`、切片 ID、索引位置及数量、审计校验结果、处置决定、核对人和时间。无匹配一侧留空并登记原因。默认整批保留在离线库，禁止把旧库、旧索引、缓存、共享授权或排队任务挂接到新服务。
2. 有旧数据时在独立空库建新环境，用白名单迁入已核对的普通资料，从干净数据重建所有索引。另行批准迁入的版本按新文档流程重新上传、复核、生成新 ID，记录旧键到新租户、新库、新文档 ID 及审批依据的映射。不得沿用旧发布授权。原生行即使曾在生效中也不自动放行。旧 `expires_at` 是排他时刻，新截止日含当天。上海零点、日中到期及有效期不明的情况都需人工确认，不能直接截日期。
3. 将台账里的全部旧 ID 分批替换到下方 `VALUES`，在隔离副本核对数量，在候选环境要求每行三个计数都为零。对源库每个 `native_id` 再导出 `chunks.id`，按 `knowledge_id` **或** `chunk_id` 反查索引，避免漏掉缺父行的切片。对已升级库也要用备份中的 ID 反查，不能只过滤当前渠道。

```sql
WITH legacy(native_id) AS (VALUES ('replace-with-native-id-1'), ('replace-with-native-id-2'))
SELECT l.native_id,
       (SELECT COUNT(*) FROM knowledges k WHERE k.id=l.native_id) AS native_rows,
       (SELECT COUNT(*) FROM chunks c WHERE c.knowledge_id=l.native_id) AS chunk_rows,
       (SELECT COUNT(*) FROM chunk_images i WHERE i.knowledge_id=l.native_id) AS image_rows
FROM legacy l;
```

SQLite 对启用的本地索引查询 `lite_embeddings`，PostgreSQL 本地索引把表名换为 `embeddings`。将示例值替换成同批原生 ID 和切片 ID，候选环境必须返回空集。外部检索引擎单独导出同口径结果，记录未启用的存储及依据。

```sql
SELECT knowledge_base_id, knowledge_id, chunk_id, COUNT(*) AS index_rows
FROM lite_embeddings
WHERE knowledge_id IN ('replace-with-native-id-1','replace-with-native-id-2')
   OR chunk_id IN ('replace-with-chunk-id-1','replace-with-chunk-id-2')
GROUP BY knowledge_base_id, knowledge_id, chunk_id;
```

核对 SQLite 全文和向量索引、图谱、Wiki、原件与图片、历史回答、缓存和连接器的独立存储或重建记录。用普通读者及旧连接器凭据验证已撤回、已替代、已过期、草稿和孤立内容无法通过标题、正文、混合检索、直接 ID 或下载读取。记录普通资料对照样本可用、迁移版本干净、上方清单无遗漏、审批映射一致后再切换。任何差异均维持隔离，禁止将备份直接接回新服务。
