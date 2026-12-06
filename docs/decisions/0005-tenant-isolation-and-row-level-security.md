# ADR 0005: Tenant Isolation Strategy

- **Status:** Proposed
- **Context:** Tenant isolation is a core security property across APIs, jobs, searches, stores,
  caches, and object storage.
- **Decision:** Require explicit tenant/workspace context in every operation. Add tenant keys and
  composite foreign keys to tenant-owned records. Use PostgreSQL row-level security or equivalent
  tenant-aware views for defense in depth. Apply tenant and authorization filters in vector,
  keyword, object, cache, and retrieval operations. Recheck document ACL before generation.
- **Consequences:** Authorization is enforced redundantly and repository misuse is less likely to
  leak data. Queries and migrations are more explicit and require tenant policy tests.
- **Alternatives:** Vector namespaces alone or application-only filtering are rejected because they
  do not protect all stores or all execution paths.
- **Verification:** Cross-tenant API/repository/job/cache/index tests must fail closed; database
  policies are tested with unprivileged and migration/service identities.
