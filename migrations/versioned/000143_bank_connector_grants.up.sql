-- New credentials only. Existing endpoint credentials acquire no bank grants.
CREATE TABLE bank_connector_grants (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    app_name VARCHAR(160) NOT NULL,
    tools TEXT NOT NULL,
    token_hash VARCHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);
CREATE INDEX idx_bank_connector_owner ON bank_connector_grants(tenant_id,user_id);
CREATE TABLE bank_connector_events (
    id VARCHAR(36) PRIMARY KEY, grant_id VARCHAR(36) NOT NULL,
    action VARCHAR(32) NOT NULL, occurred_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_bank_connector_events ON bank_connector_events(grant_id,occurred_at);
-- Proof of origin is separate from caller-controlled native document metadata.
CREATE TABLE bank_connector_drafts (
    document_id VARCHAR(36) PRIMARY KEY,
    grant_id VARCHAR(36) NOT NULL,
    revision BIGINT NOT NULL CHECK (revision>0)
);
