CREATE TEMP TABLE legacy_publication_guard (legacy_publication_blocked INTEGER NOT NULL);
INSERT INTO legacy_publication_guard
SELECT NULL WHERE EXISTS (SELECT 1 FROM knowledges WHERE channel = 'bank_publication');
DROP TABLE temp.legacy_publication_guard;

ALTER TABLE knowledge_bases ADD COLUMN document_policy INTEGER NOT NULL DEFAULT 0;
ALTER TABLE knowledges ADD COLUMN document_features INTEGER NOT NULL DEFAULT 0;
ALTER TABLE knowledges ADD COLUMN document_state VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE knowledges ADD COLUMN effective_from VARCHAR(10) NOT NULL DEFAULT '';
ALTER TABLE knowledges ADD COLUMN valid_through VARCHAR(10) NOT NULL DEFAULT '';
ALTER TABLE knowledges ADD COLUMN replaced_on VARCHAR(10) NOT NULL DEFAULT '';
ALTER TABLE knowledges ADD COLUMN document_revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE knowledges ADD COLUMN document_details TEXT;
ALTER TABLE knowledges ADD COLUMN document_suggestion TEXT;
ALTER TABLE knowledges ADD COLUMN withdrawn_on VARCHAR(10) NOT NULL DEFAULT '';
CREATE INDEX idx_knowledge_control ON knowledges(knowledge_base_id, document_state, valid_through) WHERE document_state <> '';
CREATE TABLE document_control_events (
 id VARCHAR(36) PRIMARY KEY, kb_id VARCHAR(64) NOT NULL, document_id VARCHAR(64) NOT NULL,
 actor_id VARCHAR(64) NOT NULL, action VARCHAR(32) NOT NULL, snapshot TEXT NOT NULL, created_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_document_events ON document_control_events(kb_id, document_id, created_at);
