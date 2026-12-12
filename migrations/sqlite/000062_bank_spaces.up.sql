-- Knowledge spaces, sharing and approvals (docs/bank/space-sharing-contract.md §2).
-- Replaces the controlled-library / policy / enrolled-reader / publication model.
CREATE TEMP TABLE legacy_publication_guard (legacy_publication_blocked INTEGER NOT NULL);
INSERT INTO legacy_publication_guard
SELECT NULL WHERE EXISTS (SELECT 1 FROM bank_publication_records)
    OR EXISTS (SELECT 1 FROM bank_publication_versions)
    OR EXISTS (SELECT 1 FROM bank_publication_requests)
    OR EXISTS (SELECT 1 FROM bank_publication_events)
    OR EXISTS (SELECT 1 FROM knowledges WHERE channel = 'bank_publication');
DROP TABLE temp.legacy_publication_guard;

CREATE TABLE bank_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    registration_requires_approval BOOLEAN NOT NULL DEFAULT TRUE,
    approver_rule VARCHAR(32) NOT NULL DEFAULT 'department_first' CHECK (approver_rule IN ('department_first','system_admin_only')),
    escalate_after_days INTEGER NOT NULL DEFAULT 3 CHECK (escalate_after_days IN (0,1,2,3,5,7)),
    plaza_max_level VARCHAR(16) NOT NULL DEFAULT 'read' CHECK (plaza_max_level IN ('search_only','read','download')),
    plaza_watermark BOOLEAN NOT NULL DEFAULT TRUE,
    department_default_level VARCHAR(16) NOT NULL DEFAULT 'read' CHECK (department_default_level IN ('search_only','read','download')),
    updated_at DATETIME,
    updated_by VARCHAR(36)
);
INSERT INTO bank_settings (id) VALUES (1);

ALTER TABLE bank_departments ADD COLUMN tenant_id BIGINT NULL;
CREATE UNIQUE INDEX bank_departments_tenant ON bank_departments(tenant_id) WHERE tenant_id IS NOT NULL;

CREATE TABLE bank_department_admins (
    department_id VARCHAR(36) NOT NULL REFERENCES bank_departments(id) ON DELETE CASCADE,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (department_id, user_id)
);
CREATE INDEX bank_department_admins_user ON bank_department_admins(user_id);

CREATE TABLE bank_members (
    user_id VARCHAR(36) PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    department_id VARCHAR(36) NOT NULL REFERENCES bank_departments(id),
    joined_at DATETIME NOT NULL
);
CREATE INDEX bank_members_department ON bank_members(department_id);
INSERT INTO bank_members (user_id, department_id, joined_at)
SELECT e.user_id, e.department_id, COALESCE(e.decided_at, e.created_at)
FROM bank_enrollments e JOIN users u ON u.id = e.user_id
WHERE e.status = 'approved' AND e.user_id IS NOT NULL;

CREATE TABLE bank_user_groups (
    id VARCHAR(36) PRIMARY KEY,
    owner_user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name VARCHAR(80) NOT NULL CHECK (length(trim(name)) > 0),
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL,
    UNIQUE (owner_user_id, name)
);
CREATE TABLE bank_user_group_members (
    group_id VARCHAR(36) NOT NULL REFERENCES bank_user_groups(id) ON DELETE CASCADE,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role VARCHAR(16) NOT NULL CHECK (role IN ('maintainer','member')),
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX bank_user_group_members_user ON bank_user_group_members(user_id);

CREATE TABLE bank_kb_grants (
    id VARCHAR(36) PRIMARY KEY,
    kb_id VARCHAR(36) NOT NULL,
    owner_tenant_id BIGINT NOT NULL,
    subject_type VARCHAR(16) NOT NULL CHECK (subject_type IN ('user','group','department','plaza')),
    subject_id VARCHAR(36) NOT NULL,
    level VARCHAR(16) NOT NULL CHECK (level IN ('search_only','read','download','edit')),
    watermark BOOLEAN NOT NULL DEFAULT FALSE,
    reshare BOOLEAN NOT NULL DEFAULT FALSE,
    category VARCHAR(40),
    created_by VARCHAR(36) NOT NULL,
    created_at DATETIME NOT NULL,
    UNIQUE (kb_id, subject_type, subject_id)
);
CREATE INDEX bank_kb_grants_subject ON bank_kb_grants(subject_type, subject_id);

CREATE TABLE bank_share_requests (
    id VARCHAR(36) PRIMARY KEY,
    kind VARCHAR(20) NOT NULL CHECK (kind IN ('department_share','plaza_publish')),
    status VARCHAR(12) NOT NULL CHECK (status IN ('pending','approved','rejected','withdrawn')),
    kb_id VARCHAR(36) NOT NULL,
    applicant_user_id VARCHAR(36) NOT NULL,
    department_id VARCHAR(36) REFERENCES bank_departments(id),
    level VARCHAR(16) NOT NULL CHECK (level IN ('search_only','read','download','edit')),
    watermark BOOLEAN NOT NULL DEFAULT FALSE,
    reshare BOOLEAN NOT NULL DEFAULT FALSE,
    category VARCHAR(40),
    note TEXT,
    decided_level VARCHAR(16) CHECK (decided_level IS NULL OR decided_level IN ('search_only','read','download','edit')),
    comment TEXT,
    created_at DATETIME NOT NULL,
    decided_at DATETIME,
    decided_by VARCHAR(36)
);
CREATE INDEX bank_share_requests_kb ON bank_share_requests(kb_id, kind, created_at);
CREATE INDEX bank_share_requests_status ON bank_share_requests(status, kind, created_at);
CREATE UNIQUE INDEX bank_share_requests_one_pending ON bank_share_requests(kb_id, kind) WHERE status = 'pending';

ALTER TABLE bank_enrollments ADD COLUMN comment TEXT;

-- Retire the old model. Native KB rows of former controlled libraries stay as
-- ordinary libraries of their tenant. Former published connector grants were
-- bound to enrolled readers and are revoked rather than reinterpreted.
UPDATE bank_connector_grants SET revoked_at = CURRENT_TIMESTAMP WHERE scope_kind = 'published' AND revoked_at IS NULL;
DROP TRIGGER IF EXISTS bank_connector_forget_reader;
DROP TABLE IF EXISTS bank_connector_reader_bindings;
DROP TRIGGER IF EXISTS kxz_reader_enrollment_change;
DROP TRIGGER IF EXISTS kxz_reader_enrollment_delete;
DROP TRIGGER IF EXISTS kxz_reader_department_disabled;
DROP TRIGGER IF EXISTS kxz_reader_employee_inactive;
DROP TRIGGER IF EXISTS kxz_reader_membership_inactive;
DROP TRIGGER IF EXISTS kxz_reader_membership_deleted;
DROP TABLE IF EXISTS bank_reader_changes;
DROP TABLE IF EXISTS bank_enrolled_readers;
DROP TABLE IF EXISTS bank_publication_events;
DROP TABLE IF EXISTS bank_publication_requests;
DROP TABLE IF EXISTS bank_publication_versions;
DROP TABLE IF EXISTS bank_publication_records;
DROP TABLE IF EXISTS bank_access_events;
DROP TABLE IF EXISTS bank_access_policies;
DROP TABLE IF EXISTS bank_access_libraries;
