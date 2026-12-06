BEGIN;

CREATE TABLE ingestion_jobs (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    principal_id uuid,
    trace_id text,
    idempotency_key text NOT NULL,
    source_id uuid NOT NULL,
    change_type text NOT NULL CHECK (change_type IN ('upsert', 'delete')),
    external_id text,
    logical_uri text,
    sha256 text,
    state text NOT NULL CHECK (state IN ('queued', 'running', 'retry', 'succeeded', 'dead_letter')),
    attempts integer NOT NULL DEFAULT 0,
    next_run_at timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    PRIMARY KEY (tenant_id, workspace_id, id),
    UNIQUE (tenant_id, workspace_id, idempotency_key),
    FOREIGN KEY (tenant_id, workspace_id) REFERENCES workspaces(tenant_id, id),
    FOREIGN KEY (tenant_id, workspace_id, source_id) REFERENCES sources(tenant_id, workspace_id, id)
);

CREATE TABLE source_cursors (
    tenant_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    source_id uuid NOT NULL,
    cursor_value text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, workspace_id, source_id),
    FOREIGN KEY (tenant_id, workspace_id, source_id) REFERENCES sources(tenant_id, workspace_id, id)
);

CREATE TABLE upload_sessions (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    source_id uuid,
    filename text NOT NULL,
    mime_type text,
    object_key text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'completed', 'expired')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    PRIMARY KEY (tenant_id, workspace_id, id),
    FOREIGN KEY (tenant_id, workspace_id) REFERENCES workspaces(tenant_id, id),
    FOREIGN KEY (tenant_id, workspace_id, source_id) REFERENCES sources(tenant_id, workspace_id, id)
);

CREATE TABLE ingestion_lineage (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    job_id uuid NOT NULL,
    source_id uuid,
    document_id uuid,
    document_version_id uuid,
    artifact_id uuid,
    chunk_id uuid,
    index_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, workspace_id, id),
    FOREIGN KEY (tenant_id, workspace_id) REFERENCES workspaces(tenant_id, id),
    FOREIGN KEY (tenant_id, workspace_id, job_id) REFERENCES ingestion_jobs(tenant_id, workspace_id, id)
);

ALTER TABLE ingestion_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE source_cursors ENABLE ROW LEVEL SECURITY;
ALTER TABLE upload_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE ingestion_lineage ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_ingestion_jobs ON ingestion_jobs
    USING (tenant_id::text = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_source_cursors ON source_cursors
    USING (tenant_id::text = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_upload_sessions ON upload_sessions
    USING (tenant_id::text = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id::text = current_setting('app.tenant_id', true));
CREATE POLICY tenant_ingestion_lineage ON ingestion_lineage
    USING (tenant_id::text = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id::text = current_setting('app.tenant_id', true));

COMMIT;
