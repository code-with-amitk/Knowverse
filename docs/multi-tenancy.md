# Multi-Tenancy and Security

## Isolation Strategy

Isolation is enforced in application and database layers. It is not represented only by a vector
namespace or object prefix.

- Every tenant-owned operation starts with a validated tenant context.
- Every repository receives tenant and workspace scope.
- Composite foreign keys include tenant identifiers on tenant-owned relationships.
- PostgreSQL uses tenant-aware views or row-level security for defense in depth.
- API, job, and event boundaries validate tenant/workspace equality.
- Document-level ACL decisions occur before a document reaches retrieval or generation context.
- Vector and keyword stores receive tenant and ACL filters independent of namespace checks.

## Tenant Context

The context contains tenant ID, workspace ID, authenticated user/principal, role claims, and trace
identity. Missing tenant context is a deny error. Cross-workspace tenant context is rejected.
Administrative operations use a separate explicitly authorized control-plane context.

## Data Isolation

Tenant data must be partitioned or namespaced for database-derived indexes and object storage.
Backups, exports, and support tools must enforce tenant filters and auditing. Query plans and
database policies must not permit service-role code to bypass tenant checks accidentally.

## Authorization

Authorization has this order:

1. Validate tenant and workspace membership.
2. Evaluate RBAC permission.
3. Evaluate document/source ACL.
4. Retrieve only authorized candidates.
5. Recheck authorization immediately before context construction and generation.
6. Audit allow and deny decisions for sensitive operations.

## Credentials and Encryption

- Use an external secret manager or customer-provided secret provider.
- Store credential references, not plaintext secrets.
- Encrypt data in transit and at rest.
- Rotate and revoke connector credentials.
- Configure external model providers explicitly by workspace.
- Never send customer data to an external provider without tenant/workspace authorization.

## Deployment Models

The application must support SaaS shared infrastructure, customer private cloud, and customer
on-premises deployment. Data-plane operation must not require central control-plane connectivity
after configuration and deployment.

## Retention and Deletion

Deletion removes derived indexes, extracted artifacts, original artifacts, query traces where
allowed, and database records according to policy. Legal-hold and backup behavior are tenant-specific
and must be documented. Every deletion operation has a tenant audit record.
