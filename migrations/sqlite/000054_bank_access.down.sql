-- Run within the native migration transaction. Failure here stops rollback
-- before any protected scopes or audit records can be discarded.
CREATE TEMP TABLE bank_access_rollback_check (count_rows BIGINT CHECK (count_rows = 0));
INSERT INTO bank_access_rollback_check
SELECT (SELECT COUNT(*) FROM bank_access_libraries) + (SELECT COUNT(*) FROM bank_access_events);
DROP TABLE bank_access_rollback_check;
DROP TABLE bank_access_events;
DROP TABLE bank_access_policies;
DROP TABLE bank_access_libraries;
