-- Retaining controlled status and audit history is more important than rollback.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM bank_access_libraries)
        OR EXISTS (SELECT 1 FROM bank_access_events) THEN
        RAISE EXCEPTION 'bank access has provisioned scopes or retained audit history';
    END IF;
END $$;
DROP TABLE bank_access_events;
DROP TABLE bank_access_policies;
DROP TABLE bank_access_libraries;
