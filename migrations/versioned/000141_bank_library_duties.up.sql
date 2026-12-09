-- Receipts for department-managers' explicit library-duty changes. Identifiers
-- and business roles only; never retain names or document bodies here.
CREATE TABLE IF NOT EXISTS bank_library_duty_changes (
 tenant_id BIGINT NOT NULL, revision BIGINT NOT NULL, kb_id VARCHAR(128) NOT NULL,
 actor_id VARCHAR(128) NOT NULL, target_user_id VARCHAR(128) NOT NULL,
 previous_roles VARCHAR(32) NOT NULL, assigned_roles VARCHAR(32) NOT NULL,
 occurred_at TIMESTAMP NOT NULL, PRIMARY KEY (tenant_id, revision)
);
