CREATE TABLE bank_model_policy (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    revision INTEGER NOT NULL DEFAULT 0,
    text_id VARCHAR(64) NOT NULL DEFAULT '',
    embedding_id VARCHAR(64) NOT NULL DEFAULT '',
    rerank_id VARCHAR(64) NOT NULL DEFAULT ''
);
INSERT INTO bank_model_policy (id) VALUES (1);

CREATE TABLE bank_model_checks (
    model_id VARCHAR(64) PRIMARY KEY,
    model_version BIGINT NOT NULL,
    ok BOOLEAN NOT NULL,
    at TIMESTAMPTZ NOT NULL,
    latency_ms BIGINT NOT NULL
);
