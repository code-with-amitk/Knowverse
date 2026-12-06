# Identity and Tenant Isolation

Authentication providers map validated identity claims to an internal authorization context.
The context requires tenant, workspace, principal, external subject, and trace identity. Missing
context is denied before repository or retrieval operations.

## Authorization order

1. Validate the tenant, workspace, principal, and trace context.
2. Validate the principal's workspace membership.
3. Evaluate RBAC membership roles and explicit role grants.
4. Evaluate document ACL rules; deny rules take precedence over allow rules.
5. Audit the allow or deny decision and then return content to the retrieval pipeline.

No authorization check may be bypassed by an identifier, cache entry, vector namespace, or
background event. Jobs and events carry the same authorization context and validate it before use.

## Authentication integration

`HeaderClaimsMapper` and `RequireAuthorization` are integration boundaries intended for a trusted
authentication gateway. The gateway must validate upstream tokens and remove or overwrite
`X-Knowverse-*` identity headers. Direct clients must not be allowed to set them.

For worker and event boundaries, use `EventEnvelope.Validate` and propagate the authorization
context through the job. Repositories derive tenant scope from that context and reject cross-tenant
relationships.

## Credential references

Connectors store only provider, external secret identifier, and optional revision. Inline secrets
and password assignments are rejected. Actual credentials are resolved at use time from the
configured secret provider.
