BEGIN;

DROP TABLE IF EXISTS credential_references;
ALTER TABLE document_acls DROP CONSTRAINT IF EXISTS document_acls_effect_check;
ALTER TABLE document_acls DROP COLUMN IF EXISTS effect;

COMMIT;
