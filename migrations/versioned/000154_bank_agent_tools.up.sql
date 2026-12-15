-- Short-lived handles for B02. The bank space service owns writes and cleanup.
CREATE TABLE bank_tool_handles (
    digest VARCHAR(64) PRIMARY KEY,
    binding VARCHAR(64) NOT NULL,
    payload TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_bank_tool_handles_expires ON bank_tool_handles(expires_at);

-- V2 intent is kept in dedicated tables. Legacy tools columns receive an
-- unrecognized marker so older binaries fail closed.
CREATE TABLE bank_connector_connection_v2 (
    connection_id VARCHAR(36) PRIMARY KEY REFERENCES bank_connector_connections(id) ON DELETE CASCADE,
    schema_version INTEGER NOT NULL DEFAULT 2 CHECK (schema_version = 2)
);

CREATE TABLE bank_connector_grant_policies (
    grant_id VARCHAR(36) PRIMARY KEY REFERENCES bank_connector_grants(id) ON DELETE CASCADE,
    schema_version INTEGER NOT NULL DEFAULT 2 CHECK (schema_version = 2),
    policy TEXT NOT NULL CHECK (length(policy) > 0)
);

-- Homepage agent idempotency, ordered attempts and ordered delivery audits.
CREATE TABLE bank_agent_requests (
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(64) NOT NULL,
    state VARCHAR(16) NOT NULL CHECK (state IN ('running','completed','failed','canceled')),
    result TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id, request_id)
);

CREATE TABLE bank_agent_tool_attempts (
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(64) NOT NULL,
    seq INTEGER NOT NULL CHECK (seq > 0),
    tool VARCHAR(48) NOT NULL,
    kb_id VARCHAR(128) NOT NULL DEFAULT '',
    document_id VARCHAR(128) NOT NULL DEFAULT '',
    mode VARCHAR(16) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id, request_id, seq),
    FOREIGN KEY (tenant_id, user_id, request_id)
        REFERENCES bank_agent_requests(tenant_id, user_id, request_id) ON DELETE CASCADE
);

CREATE TABLE bank_agent_deliveries (
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    request_id VARCHAR(64) NOT NULL,
    seq INTEGER NOT NULL CHECK (seq > 0),
    kind VARCHAR(24) NOT NULL CHECK (kind IN ('progress','governance','segment','final','interrupted','error')),
    content TEXT NOT NULL DEFAULT '',
    payload TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, user_id, request_id, seq),
    FOREIGN KEY (tenant_id, user_id, request_id)
        REFERENCES bank_agent_requests(tenant_id, user_id, request_id) ON DELETE CASCADE
);

-- One fixed original-text window per employee, document and revision for
-- search-only cross-turn excerpt limits.
CREATE TABLE bank_search_excerpt_windows (
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    kb_id VARCHAR(128) NOT NULL,
    document_id VARCHAR(128) NOT NULL,
    chunk_id VARCHAR(128) NOT NULL,
    document_revision BIGINT NOT NULL CHECK (document_revision >= 0),
    start_offset INTEGER NOT NULL CHECK (start_offset >= 0),
    end_offset INTEGER NOT NULL CHECK (end_offset > start_offset AND end_offset - start_offset <= 200),
    sha256 VARCHAR(64) NOT NULL,
    PRIMARY KEY (tenant_id, user_id, kb_id, document_id, document_revision)
);

-- Detailed v2 connector attempts. bank_connector_events remains the shared
-- issuance, revocation, discovery and failure audit table.
CREATE TABLE bank_connector_tool_events (
    id VARCHAR(64) PRIMARY KEY,
    request_id VARCHAR(64) NOT NULL,
    connection_id VARCHAR(36) NOT NULL,
    grant_id VARCHAR(36) NOT NULL DEFAULT '',
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(64) NOT NULL,
    kb_id VARCHAR(128) NOT NULL DEFAULT '',
    action VARCHAR(48) NOT NULL,
    mode VARCHAR(16) NOT NULL DEFAULT '' CHECK (mode IN ('','hybrid','semantic','keyword','literal')),
    outcome VARCHAR(32) NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    occurred_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_bank_connector_tool_events_request ON bank_connector_tool_events(request_id, id);
CREATE INDEX idx_bank_connector_tool_events_connection ON bank_connector_tool_events(connection_id, occurred_at);
