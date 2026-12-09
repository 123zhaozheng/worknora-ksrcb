ALTER TABLE bank_publication_versions ADD COLUMN source_kind VARCHAR(16) NOT NULL DEFAULT 'manual'
    CHECK (source_kind IN ('manual', 'txt', 'markdown'));
ALTER TABLE bank_publication_versions ADD COLUMN source_name VARCHAR(255) NOT NULL DEFAULT '';
ALTER TABLE bank_publication_versions ADD COLUMN source_sha256 VARCHAR(64) NOT NULL DEFAULT ''
    CHECK (
        (source_kind = 'manual' AND source_name = '' AND source_sha256 = '') OR
        (source_kind IN ('txt', 'markdown') AND length(source_name) > 0
         AND length(source_sha256) = 64 AND source_sha256 NOT GLOB '*[^0-9a-f]*')
    );
