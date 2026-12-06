BEGIN;

CREATE TABLE credential_references (
    id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    provider text NOT NULL,
    secret_id text NOT NULL,
    revision text,
    status text NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'suspended', 'revoked')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    PRIMARY KEY (tenant_id, workspace_id, id),
    FOREIGN KEY (tenant_id, workspace_id)
        REFERENCES workspaces(tenant_id, id),
    CONSTRAINT credential_reference_secret_is_not_inline_secret
        CHECK (position('password:' in lower(secret_id)) = 0
            AND position('secret:' in lower(secret_id)) = 0)
);

ALTER TABLE document_acls ADD COLUMN IF NOT EXISTS effect text;
UPDATE document_acls SET effect = 'allow' WHERE effect IS NULL;
ALTER TABLE document_acls ALTER COLUMN effect SET DEFAULT 'allow';
ALTER TABLE document_acls ALTER COLUMN effect SET NOT NULL;
ALTER TABLE document_acls DROP CONSTRAINT IF EXISTS document_acls_effect_check;
ALTER TABLE document_acls ADD CONSTRAINT document_acls_effect_check
    CHECK (effect IN ('allow', 'deny'));

ALTER TABLE credential_references ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_credential_references ON credential_references
    USING (tenant_id::text = current_setting('app.tenant_id', true))
    WITH CHECK (tenant_id::text = current_setting('app.tenant_id', true));

COMMIT;
