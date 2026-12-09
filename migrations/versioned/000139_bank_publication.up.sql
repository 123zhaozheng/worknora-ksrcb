CREATE TABLE bank_publication_records (
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    author_id VARCHAR(36) NOT NULL,
    latest_version BIGINT NOT NULL CHECK (latest_version > 0),
    active_version BIGINT NOT NULL DEFAULT 0,
    CHECK (active_version >= 0 AND active_version <= latest_version),
    PRIMARY KEY (tenant_id, kb_id, record_id)
);

CREATE TABLE bank_publication_versions (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL CHECK (number > 0),
    native_id VARCHAR(36) NOT NULL UNIQUE,
    author_id VARCHAR(36) NOT NULL,
    reviewer_id VARCHAR(36) NOT NULL,
    title VARCHAR(255) NOT NULL,
    content TEXT NOT NULL,
    status VARCHAR(16) NOT NULL CHECK (status IN ('draft','submitted','returned','indexing','published','superseded','withdrawn')),
    reason TEXT NOT NULL DEFAULT '',
    effective_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    revision BIGINT NOT NULL CHECK (revision > 0),
    CHECK (author_id <> reviewer_id),
    CHECK (expires_at IS NULL OR effective_at IS NULL OR effective_at < expires_at),
    PRIMARY KEY (tenant_id, kb_id, record_id, number),
    FOREIGN KEY (tenant_id, kb_id, record_id) REFERENCES bank_publication_records (tenant_id, kb_id, record_id)
);

CREATE INDEX bank_pub_author_queue ON bank_publication_versions (tenant_id, kb_id, author_id, record_id, number);
CREATE INDEX bank_pub_reviewer_queue ON bank_publication_versions (tenant_id, kb_id, reviewer_id, status, record_id, number);

CREATE TABLE bank_publication_requests (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    author_id VARCHAR(36) NOT NULL,
    request_key VARCHAR(36) NOT NULL,
    fingerprint VARCHAR(64) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL,
    PRIMARY KEY (tenant_id, kb_id, author_id, request_key),
    FOREIGN KEY (tenant_id, kb_id, record_id, number) REFERENCES bank_publication_versions (tenant_id, kb_id, record_id, number)
);

CREATE TABLE bank_publication_events (
    tenant_id BIGINT NOT NULL,
    kb_id VARCHAR(36) NOT NULL,
    record_id VARCHAR(36) NOT NULL,
    number BIGINT NOT NULL,
    revision BIGINT NOT NULL,
    actor_id VARCHAR(36) NOT NULL,
    action VARCHAR(16) NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, kb_id, record_id, number, revision),
    FOREIGN KEY (tenant_id, kb_id, record_id, number) REFERENCES bank_publication_versions (tenant_id, kb_id, record_id, number)
);
