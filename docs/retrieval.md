# Retrieval and Query Processing

## Query Routes

The query router chooses one or a combination of:

1. Semantic document retrieval.
2. Exact keyword or identifier retrieval.
3. Structured SQL/database retrieval.
4. Combined structured and unstructured retrieval.

Example routing: expenditure totals use structured aggregation; invoice number lookup uses exact
keyword or identifier search; policy interpretation uses semantic retrieval.

## Retrieval Pipeline

1. Validate tenant, workspace, principal, and document scope.
2. Classify and decompose the query.
3. Rewrite for the selected route.
4. Retrieve authorized semantic, keyword, and structured candidates.
5. Apply metadata and document ACL filters.
6. Fuse and rerank candidates.
7. Expand parent-child context without crossing authorization boundaries.
8. Construct a bounded context with citations.
9. Generate an answer or explicit no-answer response.

The local MVP uses an in-memory tenant/workspace-scoped index, cosine similarity, BM25 lexical
ranking, exact/semantic/hybrid query planning, metadata filters, citation offsets, and document
authorization before generation. The app returns no-answer when evidence scores below its threshold
or no authorized candidates remain.

Persistent pgvector/OpenSearch adapters, production reranking, parent-context expansion, and
execution of structured database queries are not included in the local console. Structured query
plans currently validate tenant, table, column, aggregation, and row-limit allowlists only; no
request-generated SQL is executed.

## Structured Retrieval

LLM-generated SQL is never directly executed against application tables. It must pass an allowlist,
schema restrictions, tenant view restrictions, parameterization, limits, and read-only execution
policy. Unsupported queries fail closed and fall back to a safe retrieval path or no-answer.

## Citations

Each citation identifies document and version, source page/section/time range when available,
excerpt, and stable retrieval provenance.
