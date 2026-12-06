# Core Domain Model

## Tenant and Identity

- **Tenant:** An organization boundary and top-level customer identity.
- **Workspace:** A tenant-scoped knowledge boundary, model policy, and configuration scope.
- **User:** An authenticated principal with membership in one or more workspaces.
- **Role:** A named permission set.
- **Membership:** The relationship between a user and workspace.
- **Grant:** An explicit role or permission assigned to a principal or group.
- **CredentialReference:** An external secret identifier with provider and rotation metadata.

## Sources and Documents

- **Source:** A tenant-owned upload, connector, repository, database, or API registration.
- **SourceVersion/Cursor:** Connector synchronization state and incremental-change checkpoint.
- **Document:** A logical tenant-owned item with a stable identity and current version.
- **DocumentVersion:** An immutable snapshot of content metadata and source state.
- **OriginalArtifact:** The immutable stored original file or object.
- **ExtractedArtifact:** Canonical document representation, OCR, transcription, vision, or media output.
- **Chunk:** An authorized, retrievable unit with parent-child lineage and source offsets.
- **DocumentACL:** Principal or role access rules for a document or source.

## Processing and Retrieval

- **ProcessingJob:** Idempotent document-version processing request and status.
- **IndexRecord:** Derived vector or keyword index state for a chunk.
- **QuerySession:** User query, route, model configuration, answer, citations, and trace data.
- **Citation:** Stable reference to a document, version, section/page/time range, and excerpt.
- **EvaluationRun:** Retrieval/answer quality dataset, metrics, model, configuration, and results.

## Schema Rules

- Tenant-owned tables use a non-null `tenant_id` foreign key.
- Workspace-owned records use both `tenant_id` and `workspace_id` and validate workspace ownership.
- Document-derived records use tenant-aware document foreign keys.
- Every table has `created_at`, `updated_at`, and an application-specific deletion policy.
- Soft-deleted records are excluded by repository queries and hard-deleted according to retention policy.
- Audit rows record actor, tenant, action, target, outcome, reason, and trace identity.
- Original artifacts and extracted artifacts are in object storage; PostgreSQL stores references and hashes.

## PostgreSQL Design

The initial migration should include tables along these lines:

```sql
tenant(id uuid primary key, status text not null, name text not null,
       created_at timestamptz not null, updated_at timestamptz not null)
workspace(id uuid, tenant_id uuid, name text, status text, config jsonb,
          primary key(id), unique(tenant_id, id), foreign key(tenant_id) references tenant(id))
user(id uuid, external_subject text unique, display_name text, created_at timestamptz)
workspace_membership(tenant_id uuid, workspace_id uuid, user_id uuid, created_at timestamptz,
                     primary key(tenant_id, workspace_id, user_id))
role(id uuid, tenant_id uuid, name text, permissions jsonb,
     primary key(id), foreign key(tenant_id) references tenant(id))
source(id uuid, tenant_id uuid, workspace_id uuid, connector_type text, config jsonb,
       credential_ref text, cursor jsonb, status text, primary key(id),
       foreign key(tenant_id, workspace_id) references workspace(tenant_id, id))
document(id uuid, tenant_id uuid, workspace_id uuid, source_id uuid, logical_uri text,
         status text, primary key(id),
         foreign key(tenant_id, workspace_id) references workspace(tenant_id, id))
document_version(id uuid, tenant_id uuid, document_id uuid, version integer, source_hash text,
                 state text, primary key(id), unique(tenant_id, document_id, version),
                 foreign key(tenant_id, document_id) references document(tenant_id, id))
artifact(id uuid, tenant_id uuid, document_version_id uuid, kind text, object_key text,
         mime_type text, sha256 text, metadata jsonb, primary key(id))
chunk(id uuid, tenant_id uuid, document_version_id uuid, parent_chunk_id uuid,
      ordinal integer, canonical_text text, metadata jsonb, source_spans jsonb, primary key(id))
processing_job(id uuid, tenant_id uuid, document_version_id uuid, processor text,
               state text, attempt integer, next_run_at timestamptz, error text, primary key(id))
document_acl(id uuid, tenant_id uuid, workspace_id uuid, document_id uuid,
             principal_type text, principal_id uuid, permission text, primary key(id))
query_session(id uuid, tenant_id uuid, workspace_id uuid, user_id uuid, query text,
              route text, answer text, citations jsonb, trace_id text, created_at timestamptz,
              primary key(id))
audit_event(id uuid, tenant_id uuid, workspace_id uuid, actor_id uuid, action text,
            target_type text, target_id uuid, outcome text, reason text, trace_id text,
            created_at timestamptz, primary key(id))
```

The SQL above is a design shape. Foreign-key composites must be finalized with migration-level
tests and an explicit tenant policy. UUID primary keys prevent predictable cross-tenant identifiers,
but authorization may never depend on identifier unpredictability.
