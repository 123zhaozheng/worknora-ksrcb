-- Existing application grants remain personal-only; nothing is automatically upgraded.
ALTER TABLE bank_connector_grants ADD COLUMN scope_kind VARCHAR(16) NOT NULL DEFAULT 'personal' CHECK (scope_kind IN ('personal','published'));
CREATE TABLE bank_connector_reader_bindings (
  grant_id VARCHAR(36) PRIMARY KEY REFERENCES bank_connector_grants(id) ON DELETE CASCADE,
  kb_id VARCHAR(128) NOT NULL, user_id VARCHAR(36) NOT NULL,
  FOREIGN KEY(kb_id,user_id) REFERENCES bank_enrolled_readers(kb_id,user_id) ON DELETE CASCADE
);
CREATE INDEX idx_bank_connector_reader_origin ON bank_connector_reader_bindings(kb_id,user_id);
ALTER TABLE bank_connector_drafts ADD COLUMN observed_at DATETIME;
-- Never take ownership of drafts altered before this protection was installed.
CREATE TRIGGER bank_connector_forget_reader AFTER DELETE ON bank_enrolled_readers
BEGIN DELETE FROM bank_connector_reader_bindings WHERE kb_id=OLD.kb_id AND user_id=OLD.user_id; END;
