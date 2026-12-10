-- Metadata only. A directory change and its receipt are written atomically.
CREATE TABLE bank_directory_change_targets (
    event_id VARCHAR(36) PRIMARY KEY REFERENCES bank_access_events(id),
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    target_kind VARCHAR(16) NOT NULL CHECK (target_kind IN ('organization','department','employee')),
    target_id VARCHAR(128) NOT NULL,
    change_kind VARCHAR(24) NOT NULL
);
CREATE INDEX idx_bank_directory_target_lookup ON bank_directory_change_targets (tenant_id,target_kind,target_id);
