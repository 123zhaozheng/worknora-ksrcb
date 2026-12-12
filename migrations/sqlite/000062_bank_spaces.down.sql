-- Recreates the retired schema empty so earlier down migrations can run.
-- Space grants, groups, requests and settings are discarded.
DROP TABLE IF EXISTS bank_share_requests;
DROP TABLE IF EXISTS bank_kb_grants;
DROP TABLE IF EXISTS bank_user_group_members;
DROP TABLE IF EXISTS bank_user_groups;
DROP TABLE IF EXISTS bank_members;
DROP TABLE IF EXISTS bank_department_admins;
DROP INDEX IF EXISTS bank_departments_tenant;
ALTER TABLE bank_departments DROP COLUMN tenant_id;
ALTER TABLE bank_enrollments DROP COLUMN comment;
DROP TABLE IF EXISTS bank_settings;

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
    occurred_at DATETIME NOT NULL
);
CREATE INDEX idx_bank_access_events_tenant_at ON bank_access_events (tenant_id, occurred_at);

CREATE TABLE bank_publication_records (
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    author_id VARCHAR(36) NOT NULL,
    latest_version BIGINT NOT NULL CHECK (latest_version > 0),
    active_version BIGINT NOT NULL DEFAULT 0,
    CHECK (active_version >= 0 AND active_version <= latest_version),
    PRIMARY KEY (tenant_id, kb_id, record_id)
);

CREATE TABLE bank_publication_versions (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL CHECK (number > 0),
    native_id VARCHAR(36) NOT NULL UNIQUE,
    author_id VARCHAR(36) NOT NULL,
    reviewer_id VARCHAR(36) NOT NULL,
    title VARCHAR(255) NOT NULL,
    content TEXT NOT NULL,
    status VARCHAR(16) NOT NULL CHECK (status IN ('draft','submitted','returned','indexing','published','superseded','withdrawn')),
    reason TEXT NOT NULL DEFAULT '',
    effective_at DATETIME,
    expires_at DATETIME,
    revision BIGINT NOT NULL CHECK (revision > 0),
    CHECK (author_id <> reviewer_id),
    CHECK (expires_at IS NULL OR effective_at IS NULL OR effective_at < expires_at),
    PRIMARY KEY (tenant_id, kb_id, record_id, number),
    FOREIGN KEY (tenant_id, kb_id, record_id) REFERENCES bank_publication_records (tenant_id, kb_id, record_id)
);

CREATE INDEX bank_pub_author_queue ON bank_publication_versions (tenant_id, kb_id, author_id, record_id, number);
CREATE INDEX bank_pub_reviewer_queue ON bank_publication_versions (tenant_id, kb_id, reviewer_id, status, record_id, number);

CREATE TABLE bank_publication_requests (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    author_id VARCHAR(36) NOT NULL,
    request_key VARCHAR(36) NOT NULL,
    fingerprint VARCHAR(64) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, kb_id, author_id, request_key),
    FOREIGN KEY (tenant_id, kb_id, record_id, number) REFERENCES bank_publication_versions (tenant_id, kb_id, record_id, number)
);

CREATE TABLE bank_publication_events (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL,
    revision BIGINT NOT NULL,
    actor_id VARCHAR(36) NOT NULL,
    action VARCHAR(16) NOT NULL,
    occurred_at DATETIME NOT NULL,
    PRIMARY KEY (tenant_id, kb_id, record_id, number, revision),
    FOREIGN KEY (tenant_id, kb_id, record_id, number) REFERENCES bank_publication_versions (tenant_id, kb_id, record_id, number)
);

ALTER TABLE bank_publication_versions ADD COLUMN source_kind VARCHAR(16) NOT NULL DEFAULT 'manual'
    CHECK (source_kind IN ('manual', 'txt', 'markdown'));
ALTER TABLE bank_publication_versions ADD COLUMN source_name VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE bank_publication_versions ADD COLUMN source_sha256 VARCHAR(64) NOT NULL DEFAULT ''
    CHECK (
        (source_kind = 'manual' AND source_name = '' AND source_sha256 = '') OR
        (source_kind IN ('txt', 'markdown') AND length(source_name) > 0
         AND length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*')
    );

-- Positive, derived-only grants for verified people, never native memberships.
CREATE TABLE bank_enrolled_readers (
  kb_id VARCHAR(128) NOT NULL REFERENCES bank_access_libraries(kb_id),
  user_id VARCHAR(36) NOT NULL REFERENCES users(id),
  department_id VARCHAR(128) NOT NULL REFERENCES bank_departments(id),
  PRIMARY KEY(kb_id,user_id)
);
CREATE INDEX idx_bank_enrolled_readers_user ON bank_enrolled_readers(user_id,kb_id);
CREATE TABLE bank_reader_changes (
 id VARCHAR(36) PRIMARY KEY, owner_id BIGINT NOT NULL, kb_id VARCHAR(128) NOT NULL,
 actor_id VARCHAR(36) NOT NULL, user_id VARCHAR(36) NOT NULL, department_id VARCHAR(128) NOT NULL,
 assigned BOOLEAN NOT NULL, policy_revision BIGINT NOT NULL, changed_at TIMESTAMP NOT NULL
);
CREATE TRIGGER kxz_reader_enrollment_change AFTER UPDATE OF department_id,status,user_id ON bank_enrollments WHEN (OLD.status='approved' AND (OLD.department_id IS NOT NEW.department_id OR OLD.status IS NOT NEW.status OR OLD.user_id IS NOT NEW.user_id))
BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id; END;
CREATE TRIGGER kxz_reader_enrollment_delete AFTER DELETE ON bank_enrollments WHEN (OLD.status='approved')
BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id; END;
CREATE TRIGGER kxz_reader_department_disabled AFTER UPDATE OF enabled ON bank_departments WHEN (OLD.enabled AND NOT NEW.enabled)
BEGIN DELETE FROM bank_enrolled_readers WHERE department_id=OLD.id; END;
CREATE TRIGGER kxz_reader_employee_inactive AFTER UPDATE OF is_active,deleted_at,tenant_id ON users WHEN (NOT NEW.is_active OR NEW.deleted_at IS NOT NULL OR OLD.tenant_id IS NOT NEW.tenant_id)
BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.id; END;
CREATE TRIGGER kxz_reader_membership_inactive AFTER UPDATE OF status,deleted_at ON tenant_members WHEN (NEW.status <> 'active' OR NEW.deleted_at IS NOT NULL)
BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id AND EXISTS(SELECT 1 FROM users u WHERE u.id=OLD.user_id AND u.tenant_id=OLD.tenant_id); END;
CREATE TRIGGER kxz_reader_membership_deleted AFTER DELETE ON tenant_members
BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id AND EXISTS(SELECT 1 FROM users u WHERE u.id=OLD.user_id AND u.tenant_id=OLD.tenant_id); END;

CREATE TABLE bank_connector_reader_bindings (
  grant_id VARCHAR(36) PRIMARY KEY REFERENCES bank_connector_grants(id) ON DELETE CASCADE,
  kb_id VARCHAR(128) NOT NULL, user_id VARCHAR(36) NOT NULL,
  FOREIGN KEY(kb_id,user_id) REFERENCES bank_enrolled_readers(kb_id,user_id) ON DELETE CASCADE
);
CREATE INDEX idx_bank_connector_reader_origin ON bank_connector_reader_bindings(kb_id,user_id);
CREATE TRIGGER bank_connector_forget_reader AFTER DELETE ON bank_enrolled_readers
BEGIN DELETE FROM bank_connector_reader_bindings WHERE kb_id=OLD.kb_id AND user_id=OLD.user_id; END;
