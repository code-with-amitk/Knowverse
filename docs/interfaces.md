# Standard Interfaces

Interfaces below are conceptual contracts for implementation. Provider-specific types must not leak
into universal domain code.

## Connector

```text
Connector
- ListSources(context, workspace, credentials) -> SourceDescriptor[]
- Sync(context, source, cursor) -> SyncResult
- Fetch(context, sourceChange) -> original descriptor
- Delete(context, sourceChange) -> acknowledgement
- ValidateCredentials(context, credentials) -> validation result
- GetCursor/schema() -> typed configuration
```

Implementations: direct upload, Google Drive, Gmail, Slack, Confluence, GitHub, PostgreSQL, MySQL,
and REST API.

## DocumentProcessor

```text
DocumentProcessor
- Supports(documentType, mimeType, configuration) -> bool
- Process(context, documentVersion, originalReference) -> CanonicalDocument
- Extract(context, documentVersion, originalReference) -> ExtractedArtifacts
- Validate(canonicalDocument) -> validation result
```

Processing strategies vary for invoices, meeting minutes, academic reports, technical documents,
images, and video.

## CanonicalDocument

The canonical representation includes document identity/version, source metadata, sections,
headings, tables, figures, media segments, source spans, and typed fields. It is independent of
the original file format.

## EmbeddingProvider

```text
EmbeddingProvider
- EmbedText(context, modelConfiguration, text[] ) -> vectors[]
- EmbedQuery(context, modelConfiguration, query) -> vector
- Dimensions(modelConfiguration) -> integer
- Identity(modelConfiguration) -> provider/model/revision
```

## LLMProvider

```text
LLMProvider
- Generate(context, modelConfiguration, prompt, constraints) -> structured response
- Stream(context, modelConfiguration, prompt, constraints) -> response stream
- SupportedCapabilities(modelConfiguration) -> capability set
```

Generation, vision, extraction, and reranking are separate capabilities even if one provider
implements several of them.

## Reranker

```text
Reranker
- Rerank(context, modelConfiguration, query, candidates) -> ranked candidates
```

## RetrievalStrategy

```text
RetrievalStrategy
- Retrieve(context, authorizedScope, queryPlan) -> candidates
- Explain(candidate) -> retrieval provenance
```

The retrieval orchestrator combines vector, keyword, structured, and metadata strategies. It must
not allow a strategy to omit tenant or authorization scope.

## VectorStore and KeywordStore

```text
VectorStore
- Upsert(context, tenantScope, chunks[]) -> index status
- Delete(context, tenantScope, chunkIDs[]) -> index status
- Search(context, tenantScope, aclScope, vector, filters, limit) -> candidates

KeywordStore
- Index(context, tenantScope, chunks[]) -> index status
- Delete(context, tenantScope, chunkIDs[]) -> index status
- Search(context, tenantScope, aclScope, query, filters, limit) -> candidates
```
