# Knowverse Architecture

## Architectural Layers

Knowverse has three independent layers:

1. **Universal RAG Engine:** Shared APIs, ingestion, processing, indexing, retrieval, generation,
   security, evaluation, and observability.
2. **Domain Intelligence Packs:** Reusable configuration and typed workflows for housing,
   education, agriculture, enterprise knowledge, and later verticals.
3. **Customer Configuration:** Tenant, source, schema, role, model, prompt, retention, and
   business-rule settings.

Domain packs extend the universal engine. They must not fork retrieval or generation pipelines.

## Proposed Repository Layout

- `cmd/` - Go executable entry points.
- `internal/` - Go application packages with enforced service boundaries.
- `pkg/contracts/` - Shared API and interface contracts.
- `migrations/` - PostgreSQL database migrations.
- `configs/` - Environment-independent configuration schemas and examples.
- `services/document-processing/` - Python document, OCR, vision, and media workers.
- `deployments/docker/` - Container definitions.
- `deployments/helm/` - Kubernetes deployment templates.
- `tests/unit/`, `tests/integration/`, `tests/e2e/` - Test suites.
- `docs/` - Architecture and operating documentation.

## Runtime Services

The MVP should keep service boundaries without premature deployment fragmentation:

- API service: authentication, tenant configuration, uploads, query, and administration.
- Orchestrator/worker: ingestion jobs, processing dispatch, indexing, and retries.
- Document-processing worker: format extraction, OCR, vision, media, and canonical chunk production.
- Retrieval service: query routing, hybrid retrieval, reranking, context assembly, and citations.
- Model gateway: provider abstraction and external/local model calls.

These components may initially run as one deployable binary with separate job queues, but interfaces
must remain independent enough to split later.

## Data Stores

- PostgreSQL: tenant metadata, users, access control, documents, source references, jobs, configuration,
  and audit records.
- pgvector: initial vector index.
- OpenSearch: BM25 and structured keyword search when enabled.
- S3-compatible storage: originals and extracted artifacts.
- Redis: optional cache and rate-limiting data.
- Kafka: ingestion and processing events, with a retry/dead-letter convention.

Avoid introducing Kafka or OpenSearch for a component that can pass tests and operate reliably with
PostgreSQL initially. Add distributed infrastructure only when measured requirements justify it.

## Processing Flow

1. Upload or connector change enters a tenant-scoped source record.
2. Ingestion creates or updates a document and version.
3. The original is immutable in object storage and extracted artifacts receive separate identities.
4. A processor creates canonical sections/tables/figures and typed chunk records.
5. Embedding and keyword indexes are written transactionally with their own retry status.
6. Retrieval resolves authorization, executes the query route, reranks, and constructs a bounded context.
7. Generation returns a cited answer or an explicit no-answer response.
8. Every stage writes trace, latency, cost, audit, and failure telemetry.

## Key Decisions

- `Go` owns platform orchestration and APIs; `Python` owns document/AI-heavy processing.
- PostgreSQL is the system of record. Vector and search stores are derived indexes.
- Tenant context is explicit in application calls and immutable event envelopes.
- All provider calls are behind interfaces; no provider SDK type enters core domain logic.
- SQL, index content, and prompts are derived tenant-scoped artifacts, never alternate systems of record.

