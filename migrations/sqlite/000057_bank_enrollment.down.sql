-- Refuse a destructive rollback once bank identity has been initialized or used.
-- Restore a verified pre-upgrade backup instead of erasing identity or reopening setup.
CREATE TEMP TABLE bank_rollback_only_on_pristine_install (pristine INTEGER CHECK(pristine=1));
INSERT INTO bank_rollback_only_on_pristine_install SELECT CASE WHEN
    EXISTS(SELECT 1 FROM bank_installation WHERE initialized=TRUE)
    OR EXISTS(SELECT 1 FROM bank_departments) OR EXISTS(SELECT 1 FROM bank_enrollments)
    THEN 0 ELSE 1 END;
DROP TABLE bank_rollback_only_on_pristine_install;
DROP TABLE bank_enrollments;
DROP TABLE bank_departments;
DROP TABLE bank_installation;
