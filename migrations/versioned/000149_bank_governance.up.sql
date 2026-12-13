CREATE TABLE bank_kb_governance (
    kb_id VARCHAR(64) PRIMARY KEY REFERENCES knowledge_bases(id) ON DELETE CASCADE,
    tenant_id BIGINT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    classification BOOLEAN NOT NULL DEFAULT FALSE,
    sensitive BOOLEAN NOT NULL DEFAULT FALSE,
    review BOOLEAN NOT NULL DEFAULT FALSE,
    review_owner VARCHAR(64) NOT NULL DEFAULT '',
    review_days INTEGER NOT NULL DEFAULT 0,
    output BOOLEAN NOT NULL DEFAULT FALSE,
    restrict_download BOOLEAN NOT NULL DEFAULT FALSE,
    restrict_print BOOLEAN NOT NULL DEFAULT FALSE,
    watermark BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE TABLE bank_document_marks (
    kb_id VARCHAR(64) NOT NULL REFERENCES bank_kb_governance(kb_id) ON DELETE CASCADE,
    document_id VARCHAR(64) NOT NULL REFERENCES knowledges(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    classification VARCHAR(16),
    reviewed_on VARCHAR(10) NOT NULL DEFAULT '',
    reviewed_version VARCHAR(40) NOT NULL DEFAULT '',
    PRIMARY KEY (kb_id, document_id)
);
CREATE INDEX bank_document_marks_by_document ON bank_document_marks(document_id);
