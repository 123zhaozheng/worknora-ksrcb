ALTER TABLE bank_publication_versions DROP CONSTRAINT IF EXISTS bank_pub_source_consistent;
ALTER TABLE bank_publication_versions DROP COLUMN IF EXISTS source_sha256;
ALTER TABLE bank_publication_versions DROP COLUMN IF EXISTS source_name;
ALTER TABLE bank_publication_versions DROP COLUMN IF EXISTS source_kind;
