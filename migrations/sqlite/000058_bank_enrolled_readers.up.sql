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
