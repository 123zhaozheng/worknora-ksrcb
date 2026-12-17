# 广场批次审批：切换预检

**仅在隔离副本演练。** 正式切换须由库负责人核对清单、授权窗口及回退方案，不在自动更新中改动业务库。旧系统未存首次审批时的文件清单，不能从当前内容反推历史审批范围，也不能将全部存量视为已批。

1. 停止写入，确认有同一时点的数据库、文件存储和索引备份，先验证备份可恢复。只读盘点：每条现有广场授权、现有文档数量、待办及最近的审批时间。数量只代表库存，不代表获批数量。

```sql
SELECT g.id AS grant_id, g.kb_id, kb.name, g.level, g.watermark,
       (SELECT count(*) FROM knowledges k WHERE k.knowledge_base_id=g.kb_id
          AND k.tenant_id=g.owner_tenant_id AND k.deleted_at IS NULL) AS inventory,
       (SELECT max(r.decided_at) FROM bank_share_requests r WHERE r.kb_id=g.kb_id
          AND r.kind='plaza_publish' AND r.status='approved') AS last_approval
FROM bank_kb_grants g LEFT JOIN knowledge_bases kb ON kb.id=g.kb_id
WHERE g.subject_type='plaza' ORDER BY kb.name, g.kb_id;

SELECT id, kb_id, created_at FROM bank_share_requests
WHERE kind='plaza_publish' AND status='pending' ORDER BY created_at;
```

2. 将每个库分配给负责人。确认历史广场读者暂时只看见库卡片、清单为 0 篇；独立的用户、用户组、部门授权与管理者权限仍然有效。旧申请无版本清单，不能直接通过，先撤回或驳回。记录维护窗口，禁止与旧服务混跑。
3. SQLite 000071 / PostgreSQL 000155 只加表与列，保留既有文档、授权 ID、历史申请及处理记录；**不补写任何批准批次**。初次切换后核对表 `bank_plaza_batch_items` 行数为 0，原清单行数不变。
4. 库管理者进入「访问与共享 → 知识广场 → 追加发布」，仅勾选已确认的当前版本，系统管理员逐批核对文档名称、修订、更新时间后再批准。追加或改版需要新批次。独立读者核查目录、预览、检索范围；对照新增文件、失效文件和未选文件不出现。
5. 有广场授权、版本证据或待审时，down 主动失败，避免放宽读取范围或删除审批证据。不得绕过保护。必要时停止服务、隔离入口，由业务负责人确认后恢复切换前完整备份并复核旧版整库授权风险。
