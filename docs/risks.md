# Architectural Risks

## High Priority

1. **Cross-tenant data leakage**
   - Risk: Context, caches, jobs, events, or derived indexes omit tenant scope.
   - Mitigation: fail-closed tenant context, repository/worker contracts, composite keys, row-level
     security, authorization rechecks, and negative cross-tenant tests.

2. **Unreliable document extraction**
   - Risk: Tables, scanned PDFs, images, and video lose structure or source lineage.
   - Mitigation: format-specific processors, canonical source spans, extraction confidence,
     explicit failure artifacts, and evaluation fixtures.

3. **Unsafe structured query generation**
   - Risk: Generated SQL exceeds authorization or scope, or targets unintended schemas.
   - Mitigation: allowlisted read-only tenant views, parameter binding, limits, no DDL/DML,
     schema checks, and execution audit.

4. **Provider data exposure**
   - Risk: Customer content reaches an unapproved external model provider.
   - Mitigation: workspace provider policy, local-only modes, explicit opt-in, provider allowlists,
     redaction rules, and audit logging.

5. **Premature distributed complexity**
   - Risk: Kafka, Kubernetes, OpenSearch, and microservices slow MVP delivery without proven need.
   - Mitigation: modular deployables, PostgreSQL/pgvector first, Kafka/OpenSearch behind interfaces,
     measurable scaling gates, and operational tests.

## Medium Priority

- Duplicate or stale documents after connector synchronization.
- Chunk boundaries losing document, table, or hierarchy context.
- Citation references that do not resolve to a stable document version or source offset.
- Model/version drift producing answers that cannot be reproduced.
- Incomplete deletion or retention behavior across object storage and derived indexes.
- Cache keys leaking tenant or document authorization state.
- Long-running media processing blocking ordinary ingestion.
- Connector credential rotation and secret manager portability.

## Decision Gates

Before production:

- demonstrate cross-tenant and document-ACL negative tests;
- demonstrate that structured aggregation bypasses approximate retrieval correctly;
- run retrieval and answer quality baselines;
- show independent private/on-premises operation;
- complete signed update and rollback tests;
- demonstrate deletion, retention, backup, and restore behavior.
