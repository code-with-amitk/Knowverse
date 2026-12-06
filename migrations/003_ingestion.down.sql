BEGIN;

DROP TABLE IF EXISTS ingestion_lineage;
DROP TABLE IF EXISTS upload_sessions;
DROP TABLE IF EXISTS source_cursors;
DROP TABLE IF EXISTS ingestion_jobs;

COMMIT;
