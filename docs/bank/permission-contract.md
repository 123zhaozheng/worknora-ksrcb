# Controlled permissions (fresh reconstruction)

Native WeKnora remains the outer permission. A new bank library is marked privately at provisioning while new and empty, before any native publication, share, search, or derivative exists. No feature migrates populated libraries or removes protection. The reader verifies the native record, active publication version, folder, and action; it must not construct a grant from request JSON.

The first policy layer validates a per-tenant snapshot. Each member key is the actual native user ID and maps to the trusted employee ID, department, clearance, active state, groups, positions, and optional separate policy-admin flag. The latter neither grants content access nor substitutes for a native workspace role. Scope layers can specify classification and exact allow/deny rules. A library allow for the exact action is required. Matching denies win; folder/document/version, including their explicit allow lists, can only narrow. Cross-department use is explicitly enabled on each applicable allow. Main classes in increasing order: public, internal, sensitive, confidential.

A native in-person Web request gets a request-local admission at the authenticated, exact server-route boundary. Normal native identity alone is not a bank grant. API principals, delegated Agent/automation, requests with stale actor identity, and cloned/detached contexts are unavailable. A regular upstream library is not broadened by any bank decision.

Example controlled rule shape (illustrative, no real identities):
```json
{
  "members": {
    "native-test-user": {
      "active": true,
      "employee_id": "test-only-id",
      "department": "training",
      "clearance": "internal",
      "groups": ["fictional-readers"]
    }
  },
  "libraries": {
    "new-test-library": {
      "classification": "internal",
      "department": "training",
      "rules": [
        {"action": "catalog", "subject": {"kind": "group", "id": "fictional-readers"}, "effect": "allow"},
        {"action": "read_derived", "subject": {"kind": "group", "id": "fictional-readers"}, "effect": "allow"}
      ]
    }
  }
}
```

This initial evaluator test fixture does not prove a live directory integration, an authorized production publication, or browser-based end-to-end acceptance.

## Persistence and authorization checks

PostgreSQL 138 and SQLite 54 create bank_access_libraries, bank_access_policies, and bank_access_events. There is no API to mark or unmark an existing library. A trusted deployment operator, or the department creation operation described below, provisions a new empty library with its marker before exposure. Rollback refuses to remove any populated marker table or retained audit event. Do not use rollback as an unmarking path.

The application checks physical controlled status by authoritative native tenant and KB ID, then the current policy revision and current active native tenant membership. It uses the lesser of authenticated and persisted roles. Database or registry errors cannot open controlled data as ordinary. DecideMany preserves input order and the selected tenant's policy revision across mixed candidates; DecideActions returns separate action capabilities from one policy revision.

DecideForWrite requires a real DB transaction; it protects Author/Review at the write boundary. Publication remains independently responsible for native lifecycle state, whether a different reviewer actually approved, signature/version controls, and audit.

## Scoped policy administration and receipts

Mount Register under native authentication, after BindInteractiveRequest on exact synchronous Web routes. It exposes GET /api/v1/bank/access/whoami, GET /api/v1/bank/access/workspaces, GET and PUT /api/v1/bank/access/policy, and GET /api/v1/bank/access/audit. No API key capability is registered for these operations.

Workspaces returns only controlled scopes where a native active viewer/member satisfies an exact bank Catalog, Author or Review allowance. A bank policy admin additionally needs an active directory flag and live native Owner/Admin role. This permits managing rules but does not imply Catalog or ReadDerived. Policy writes check a current revision, retain the provisioned owning department, and cannot edit directory profiles or mark/unmark an existing library. They record a revision receipt atomically.

ReceiptBatch takes genuine decisions bound to the same native Web request and authoritative resource/version. It verifies the same current policy revision and native active membership transactionally, bounds the batch to 200, and never records the raw query, document text, employee name, secret, or request-supplied reason. A controlled retrieval caller must withhold its response when even one required receipt cannot be recorded. Audit metadata is own-tenant administrative-only, bounded to seven days and at most 200 rows with optional exact KB/action filters. This is not a CSV export, independently authenticated enterprise directory, deployment retention guarantee or full end-to-end acceptance.

## 部门知识库：角色、接口与上线配置

**部门成员、部门管理员、租户策略管理员是不同的身份。** 账号的部门来自可信租户策略目录 `members[原生用户ID].department`；部门显示名来自 `department_labels`。不从用户名、知识库名、原生组织或客户端传入的参数推断。原有部署升级后不会自动产生部门管理员：目录同步/运维人员在现有策略快照为指定成员设置 `"department_admin": true`，像其他目录变更一样递增版本。该成员还必须在当前租户有活跃的 Contributor 或以上原生角色。不要为开通部门页授予全租户 `policy_admin`。快照更新必须保留现有库、规则和 `department_readers`。不提供线上伪造或修改目录身份的接口。

- 普通成员通过 `/bank/access/whoami` 看自己所属部门，通过 `/bank/access/workspaces` 看明确授权的库；在一个部门不等于可读该部门所有库。
- 部门管理员的 `whoami.department_administrator=true`。以下接口相对于 `/api/v1/bank/access/department/libraries`，均要求真实交互式 Web 认证，不能用于 MCP 或 API key。读取的管理目录不代表可以预览文档。
- `GET /`（无末尾斜杠）返回 `department, revision, libraries[{kb_id,name,can_rename}], members[{employee_id,name?}]`。只展示本部门受保护的原生库和本部门有活跃账号/成员关系的可授权人员，不列操作者本人。显示名可缺失。
- `POST /`，JSON `{revision,name}`：创建新的原生文档库，应用原生默认存储等校验，原生库行、永久保护标记、部门归属、策略版本、审计记录同时提交。**默认不赋予任何内容权限**。不接收已有库 ID，不允许把已公开或已填充的库“转为受控”。新库默认 `internal`，撰写和复核权限由既有独立策略管理流程显式配置，不可在本页面自授。当前受控发布流程不是原生任意文件格式的无条件导入许可。
- `PATCH /:id`，JSON `{revision,name}`：改名，库名去首尾空白、1–80 个字符；本部门且具备原生修改权限时才可操作（Contributor 仅其创建的库）。
- `GET /:id/readers` 返回 `{revision,employee_ids}`，只表示本部门**直接配置**的查阅包，不是全部有效读者。`PUT /:id/readers`，JSON `{revision,employee_id,enabled}`：增减指定本部成员的目录、搜索、已发布派生文本、引用授权。不能给自己、离职/停用或其他部门成员开通；不能授予下载原文、分享、打印、撰写或审核；不能覆盖上层范围、显式拒绝、密级或原生访问约束。撤销此包不会删除总部策略原有的独立授权。离开原部门后该包不再生效；可信目录同步应在离职、调动或复用员工号时清理旧分配。
- 写入返回 `{revision,kb_id}`；禁止为 403，旧版本冲突为 409（重新加载再决定），不接受客户端声明操作者/租户/所属部门或用户传入的授权动作列表。租户最多 400 个受控库、策略快照总大小上限 512 KiB，沿用现有约束。
