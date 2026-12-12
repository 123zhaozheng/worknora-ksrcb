CREATE TABLE bank_answer_audits (
    event_id INTEGER PRIMARY KEY REFERENCES audit_logs(id) ON DELETE CASCADE,
    request_id VARCHAR(36) NOT NULL UNIQUE,
    tenant_id BIGINT NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    payload TEXT NOT NULL,
    feedback VARCHAR(16) NOT NULL DEFAULT ''
);
CREATE INDEX bank_answer_history ON bank_answer_audits(tenant_id, user_id, event_id DESC);
