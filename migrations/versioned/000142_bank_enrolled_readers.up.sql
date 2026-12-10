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
CREATE FUNCTION kxz_reader_enrollment_change_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id; RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_enrollment_change AFTER UPDATE OF department_id,status,user_id ON bank_enrollments FOR EACH ROW WHEN (OLD.status='approved' AND (OLD.department_id IS DISTINCT FROM NEW.department_id OR OLD.status IS DISTINCT FROM NEW.status OR OLD.user_id IS DISTINCT FROM NEW.user_id)) EXECUTE FUNCTION kxz_reader_enrollment_change_fn();
CREATE FUNCTION kxz_reader_enrollment_delete_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id; RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_enrollment_delete AFTER DELETE ON bank_enrollments FOR EACH ROW WHEN (OLD.status='approved') EXECUTE FUNCTION kxz_reader_enrollment_delete_fn();
CREATE FUNCTION kxz_reader_department_disabled_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE department_id=OLD.id; RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_department_disabled AFTER UPDATE OF enabled ON bank_departments FOR EACH ROW WHEN (OLD.enabled AND NOT NEW.enabled) EXECUTE FUNCTION kxz_reader_department_disabled_fn();
CREATE FUNCTION kxz_reader_employee_inactive_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.id; RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_employee_inactive AFTER UPDATE OF is_active,deleted_at,tenant_id ON users FOR EACH ROW WHEN (NOT NEW.is_active OR NEW.deleted_at IS NOT NULL OR OLD.tenant_id IS DISTINCT FROM NEW.tenant_id) EXECUTE FUNCTION kxz_reader_employee_inactive_fn();
CREATE FUNCTION kxz_reader_membership_inactive_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id AND EXISTS(SELECT 1 FROM users u WHERE u.id=OLD.user_id AND u.tenant_id=OLD.tenant_id); RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_membership_inactive AFTER UPDATE OF status,deleted_at ON tenant_members FOR EACH ROW WHEN (NEW.status <> 'active' OR NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION kxz_reader_membership_inactive_fn();
CREATE FUNCTION kxz_reader_membership_deleted_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN DELETE FROM bank_enrolled_readers WHERE user_id=OLD.user_id AND EXISTS(SELECT 1 FROM users u WHERE u.id=OLD.user_id AND u.tenant_id=OLD.tenant_id); RETURN NULL; END $$;
CREATE TRIGGER kxz_reader_membership_deleted AFTER DELETE ON tenant_members FOR EACH ROW EXECUTE FUNCTION kxz_reader_membership_deleted_fn();
