-- One application connection covers several libraries with a single address and token.
-- Each library keeps its own child grant (bank_connector_grants.connection_id), so the
-- existing per-library checks still decide every call. Older single-library grants keep
-- connection_id NULL and work unchanged.
CREATE TABLE bank_connector_connections (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    app_name VARCHAR(160) NOT NULL,
    tools TEXT NOT NULL,
    token_hash VARCHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ
);
CREATE INDEX idx_bank_connector_connections_owner ON bank_connector_connections(tenant_id,user_id);
ALTER TABLE bank_connector_grants ADD COLUMN connection_id VARCHAR(36);
CREATE INDEX idx_bank_connector_grants_connection ON bank_connector_grants(connection_id);
