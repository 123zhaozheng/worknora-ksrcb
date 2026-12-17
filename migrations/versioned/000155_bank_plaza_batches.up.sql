-- Do not infer earlier approvals from current contents. Retain grant and
-- request history unchanged, but no file becomes readable via a legacy
-- plaza grant until an explicit version batch is approved.
ALTER TABLE bank_share_requests ADD COLUMN plaza_grant_id VARCHAR(36);
CREATE TABLE bank_plaza_batch_items (
    request_id TEXT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    knowledge_id VARCHAR(36) NOT NULL,
    document_revision INTEGER NOT NULL,
    source_updated_at TIMESTAMPTZ,
    file_hash TEXT NOT NULL,
    title TEXT NOT NULL,
    grant_id VARCHAR(36),
    PRIMARY KEY (request_id, knowledge_id)
);
CREATE INDEX bank_plaza_visible ON bank_plaza_batch_items(grant_id, knowledge_id, document_revision);
