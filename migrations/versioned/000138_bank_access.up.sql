-- These markers are provisioned only alongside a demonstrably new library.
CREATE TABLE bank_access_libraries (
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    kb_id VARCHAR(128) NOT NULL UNIQUE,
    PRIMARY KEY (tenant_id, kb_id)
);
CREATE TABLE bank_access_policies (
    tenant_id BIGINT PRIMARY KEY CHECK (tenant_id > 0),
    revision BIGINT NOT NULL CHECK (revision > 0),
    policy_json TEXT NOT NULL
);
CREATE TABLE bank_access_events (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    actor_id VARCHAR(128) NOT NULL,
    kb_id VARCHAR(128) NOT NULL,
    doc_id VARCHAR(128) NOT NULL,
    action VARCHAR(32) NOT NULL,
    outcome VARCHAR(16) NOT NULL CHECK (outcome IN ('allowed', 'denied')),
    reason VARCHAR(32) NOT NULL,
    policy_revision BIGINT NOT NULL CHECK (policy_revision >= 0),
    resource_version BIGINT NOT NULL CHECK (resource_version >= 0),
    occurred_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_bank_access_events_tenant_at ON bank_access_events (tenant_id, occurred_at);
