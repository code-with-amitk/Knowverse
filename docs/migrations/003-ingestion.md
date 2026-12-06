# Migration 003: Ingestion

## Forward

Apply after migrations 001 and 002:

```sql
\i migrations/003_ingestion.up.sql
```

The migration adds tenant-scoped ingestion jobs, source cursors, short-lived upload sessions,
and source-to-document-artifact lineage. Composite foreign keys and row-level-security policies
prevent cross-workspace ingestion data.

## Rollback

The down migration is a destructive rollback:

```sql
\i migrations/003_ingestion.down.sql
```

Export reviewable dead-letter jobs and lineage before rollback. Active upload sessions and
pending ingestion jobs must be drained or explicitly cancelled. Cursor state can be rebuilt
by resynchronization, but unprocessed source changes may require replay.
