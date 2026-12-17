-- A legacy server would turn an active grant back into blanket access.
-- Refuse to lose any version evidence, or to reinterpret a pending request.
CREATE TEMPORARY TABLE plaza_downgrade_guard (
    safe INTEGER CONSTRAINT cannot_restore_blanket_plaza_access CHECK(safe = 1)
);
INSERT INTO plaza_downgrade_guard
SELECT CASE WHEN EXISTS (SELECT 1 FROM bank_kb_grants WHERE subject_type='plaza')
               OR EXISTS (SELECT 1 FROM bank_plaza_batch_items)
               OR EXISTS (SELECT 1 FROM bank_share_requests WHERE kind='plaza_publish' AND status='pending')
            THEN 0 ELSE 1 END;
DROP TABLE plaza_downgrade_guard;
ALTER TABLE bank_share_requests DROP COLUMN plaza_grant_id;
DROP TABLE bank_plaza_batch_items;
