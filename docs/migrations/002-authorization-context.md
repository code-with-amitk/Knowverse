# Migration 002: Authorization Context

## Forward

Apply after migration 001:

```sql
\i migrations/002_authorization_context.up.sql
```

The migration adds external credential references, explicit document ACL allow/deny effects,
and row-level security for credential references. It does not store plaintext credentials.

## Rollback

The down migration removes credential references and the ACL effect column:

```sql
\i migrations/002_authorization_context.down.sql
```

Run it only in test or staging. Back up credential identifiers and ACL decisions before
rollback, and rotate credentials rather than restoring plaintext values.
