CREATE TABLE bank_retrieval (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    revision INTEGER NOT NULL DEFAULT 0,
    mode VARCHAR(16) NOT NULL DEFAULT 'hybrid' CHECK (mode IN ('hybrid','keyword','vector')),
    recall INTEGER NOT NULL DEFAULT 10 CHECK (recall BETWEEN 10 AND 100),
    rerank BOOLEAN NOT NULL DEFAULT TRUE,
    top_k INTEGER NOT NULL DEFAULT 10 CHECK (top_k BETWEEN 1 AND 10),
    threshold DOUBLE PRECISION NOT NULL DEFAULT 0.2 CHECK (threshold BETWEEN 0 AND 1)
);
INSERT INTO bank_retrieval (id) VALUES (1);
