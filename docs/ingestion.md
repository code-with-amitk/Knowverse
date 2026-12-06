# Ingestion Architecture

## Goals

Ingestion must be asynchronous, incremental, authorized, idempotent, observable, and reversible.
Original files remain separate from extracted canonical content and derived indexes.

## Sources

Initial source types are direct upload, Google Drive, Gmail, Slack, Confluence, GitHub,
PostgreSQL, MySQL, and REST APIs. Each connector declares source configuration, credential
requirements, cursor format, change types, and supported file formats.

## Processing Pipeline

1. A tenant-scoped API or scheduler creates an ingestion request.
2. The orchestrator resolves connector configuration and credential reference.
3. A source change produces a document-version and original artifact reference.
4. Duplicate detection compares tenant, source identity, content hash, and logical URI.
5. Document processing creates canonical representation and typed extracted artifacts.
6. Chunking creates parent-child chunks with source spans.
7. Embedding and keyword indexing become derived index jobs.
8. Source, document, artifact, chunk, and index lineage remains queryable.

## Reliability

- Every ingestion job has an idempotency key.
- Cursors update only after a change is durably processed or recorded for retry.
- Retries use exponential backoff and a bounded maximum.
- Terminal failures enter a dead-letter state with safe diagnostics.
- Document deletion removes derived indexes and artifacts according to retention policy.
- Connector credentials and customer payloads are redacted from operational events.

## Formats and Processing

PDF, DOCX, XLSX, CSV, TXT, images, audio, and video use format-specific processors. The canonical
representation and chunk contracts remain universal. Processor selection is configurable by source,
document type, MIME type, workspace, and domain pack.

The Python package provides a canonical JSON CLI used by the local console. PDF extraction has an
optional `pypdf` dependency; OCR, image understanding, audio transcription, and video keyframe
extraction return explicit adapter-required failures until an adapter is configured.
