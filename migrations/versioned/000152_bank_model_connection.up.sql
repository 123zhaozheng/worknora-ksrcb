CREATE TABLE bank_model_connection (
    id VARCHAR(36) PRIMARY KEY,
    scope VARCHAR(16) NOT NULL CHECK (scope IN ('bank', 'workspace')),
    tenant_id BIGINT,
    provider VARCHAR(64) NOT NULL,
    display_name VARCHAR(100) NOT NULL,
    base_url VARCHAR(2048) NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    key_set_at TIMESTAMPTZ,
    last_fetch_at TIMESTAMPTZ,
    created_by VARCHAR(64) NOT NULL DEFAULT '',
    updated_by VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX idx_bank_model_connection_scope ON bank_model_connection(scope, tenant_id);
CREATE INDEX idx_bank_model_connection_deleted_at ON bank_model_connection(deleted_at);

CREATE TABLE bank_model_connection_member (
    model_id VARCHAR(64) PRIMARY KEY,
    connection_id VARCHAR(36) NOT NULL REFERENCES bank_model_connection(id) ON DELETE CASCADE
);

CREATE INDEX idx_bank_model_connection_member_connection ON bank_model_connection_member(connection_id);

CREATE TABLE bank_model_profile (
    model_id VARCHAR(64) PRIMARY KEY,
    temperature REAL,
    top_p REAL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
