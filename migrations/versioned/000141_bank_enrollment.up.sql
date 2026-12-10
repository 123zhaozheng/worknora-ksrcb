-- One durable installation latch. This migration never changes an existing user's role.
CREATE TABLE bank_installation (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    initialized BOOLEAN NOT NULL
);
INSERT INTO bank_installation (id, initialized) SELECT 1, EXISTS (SELECT 1 FROM users);
CREATE TABLE bank_departments (
    id VARCHAR(36) PRIMARY KEY,
    name VARCHAR(80) NOT NULL UNIQUE CHECK(length(trim(name)) > 0),
    enabled BOOLEAN NOT NULL DEFAULT TRUE
);
-- Pending applications are not user accounts and have no session, membership or grants.
CREATE TABLE bank_enrollments (
    id VARCHAR(36) PRIMARY KEY,
    username VARCHAR(100) NOT NULL,
    email VARCHAR(255) NOT NULL,
    department_id VARCHAR(36) NOT NULL REFERENCES bank_departments(id),
    status VARCHAR(12) NOT NULL CHECK (status IN ('pending','approved','rejected')),
    password_hash VARCHAR(255) NOT NULL,
    user_id VARCHAR(36) UNIQUE REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL,
    decided_at TIMESTAMPTZ,
    decided_by VARCHAR(36),
    CHECK ((status = 'pending' AND user_id IS NULL AND length(password_hash)>0 AND decided_at IS NULL AND decided_by IS NULL)
        OR (status = 'approved' AND user_id IS NOT NULL AND password_hash='' AND decided_at IS NOT NULL AND decided_by IS NOT NULL)
        OR (status = 'rejected' AND user_id IS NULL AND password_hash='' AND decided_at IS NOT NULL AND decided_by IS NOT NULL))
);
CREATE UNIQUE INDEX bank_pending_email ON bank_enrollments(lower(email)) WHERE status='pending';
CREATE UNIQUE INDEX bank_pending_username ON bank_enrollments(lower(username)) WHERE status='pending';
CREATE INDEX bank_enrollments_pending ON bank_enrollments(status,created_at);
