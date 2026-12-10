DO $$ BEGIN IF EXISTS (SELECT 1 FROM bank_enrolled_readers) OR EXISTS (SELECT 1 FROM bank_reader_changes) THEN
 RAISE EXCEPTION 'bank enrolled-reader grants exist'; END IF; END $$;
DROP TRIGGER kxz_reader_enrollment_change ON bank_enrollments;
DROP FUNCTION kxz_reader_enrollment_change_fn();
DROP TRIGGER kxz_reader_enrollment_delete ON bank_enrollments;
DROP FUNCTION kxz_reader_enrollment_delete_fn();
DROP TRIGGER kxz_reader_department_disabled ON bank_departments;
DROP FUNCTION kxz_reader_department_disabled_fn();
DROP TRIGGER kxz_reader_employee_inactive ON users;
DROP FUNCTION kxz_reader_employee_inactive_fn();
DROP TRIGGER kxz_reader_membership_inactive ON tenant_members;
DROP FUNCTION kxz_reader_membership_inactive_fn();
DROP TRIGGER kxz_reader_membership_deleted ON tenant_members;
DROP FUNCTION kxz_reader_membership_deleted_fn();
DROP TABLE bank_reader_changes;
DROP TABLE bank_enrolled_readers;
