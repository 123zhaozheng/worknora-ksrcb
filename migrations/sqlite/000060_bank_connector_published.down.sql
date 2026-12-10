-- A protected application grant must never turn into a personal credential on downgrade.
CREATE TEMPORARY TABLE bank_connector_down_guard(n INTEGER CHECK (n=0));
INSERT INTO bank_connector_down_guard SELECT COUNT(*) FROM bank_connector_grants WHERE scope_kind='published';
DROP TABLE bank_connector_down_guard;
DROP TRIGGER bank_connector_forget_reader;
DROP TABLE bank_connector_reader_bindings;
ALTER TABLE bank_connector_grants DROP COLUMN scope_kind;
ALTER TABLE bank_connector_drafts DROP COLUMN observed_at;
