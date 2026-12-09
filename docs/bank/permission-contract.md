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
