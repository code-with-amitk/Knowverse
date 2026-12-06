# Migration 001: Core Domain

## Forward

Apply the migration through the deployment migration runner:

```sql
\i migrations/001_core_domain.up.sql
```

The migration is deterministic and transactional. It creates tenant-owned entities, composite
tenant/workspace foreign keys, soft-delete columns, audit timestamps, and row-level security policies.

## Rollback

The down migration is a destructive test/staging rollback:

```sql
\i migrations/001_core_domain.down.sql
```

Do not use it on data containing recoverable production records. A soft-deleted or retention-hold
record must be exported before hard rollback. No forward migration can safely infer tenant-specific
retention decisions.

## Forward Repair

If a partially deployed version lacks this migration, use the single forward file rather than
re-running or editing a committed migration. Restore missing tenant keys and soft-delete metadata
with an audited data repair migration, then add tenant context and row-level-security settings.
