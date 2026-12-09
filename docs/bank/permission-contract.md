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

PostgreSQL 138 and SQLite 54 create bank_access_libraries, bank_access_policies, and bank_access_events. There is intentionally no public marking API or live retrofit workflow. Deployment operators create the marker for a newly provisioned KB only before exposure, in the controlled provisioning process. Rollback refuses to remove any populated marker table or retained audit event. Do not use rollback as an unmarking path.

The application checks physical controlled status by authoritative native tenant and KB ID, then the current policy revision and current active native tenant membership. It uses the lesser of authenticated and persisted roles. Database or registry errors cannot open controlled data as ordinary. DecideMany preserves input order and the selected tenant's policy revision across mixed candidates; DecideActions returns separate action capabilities from one policy revision.

DecideForWrite requires a real DB transaction; it protects Author/Review at the write boundary. Publication remains independently responsible for native lifecycle state, whether a different reviewer actually approved, signature/version controls, and audit.

## Scoped policy administration and receipts

Mount Register under native authentication, after BindInteractiveRequest on exact synchronous Web routes. It exposes GET /api/v1/bank/access/whoami, GET /api/v1/bank/access/workspaces, GET and PUT /api/v1/bank/access/policy, and GET /api/v1/bank/access/audit. No API key capability is registered for these operations.

Workspaces returns only controlled scopes where a native active viewer/member satisfies an exact bank Catalog, Author or Review allowance. A bank policy admin additionally needs an active directory flag and live native Owner/Admin role. This permits managing rules but does not imply Catalog or ReadDerived. Policy writes check a current revision, retain the provisioned owning department, and cannot edit directory profiles or mark/unmark an existing library. They record a revision receipt atomically.

ReceiptBatch takes genuine decisions bound to the same native Web request and authoritative resource/version. It verifies the same current policy revision and native active membership transactionally, bounds the batch to 200, and never records the raw query, document text, employee name, secret, or request-supplied reason. A controlled retrieval caller must withhold its response when even one required receipt cannot be recorded. Audit metadata is own-tenant administrative-only, bounded to seven days and at most 200 rows with optional exact KB/action filters. This is not a CSV export, independently authenticated enterprise directory, deployment retention guarantee or full end-to-end acceptance.
