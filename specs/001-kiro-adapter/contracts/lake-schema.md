# Contract: credits column

Kiro reports usage in credits per turn. They are stored as their own
measure, never as tokens (FR-010).

## Local journal (SQLite, `internal/journal/journal.go`)

Appended to the session migrations list:

```sql
ALTER TABLE sessions ADD COLUMN credits REAL
```

The upsert uses `credits = COALESCE(excluded.credits, sessions.credits)`,
which is the same pattern as the token columns.

## Lake (MySQL, `internal/sidecar/schema.go`)

Appended to the `whodunit_sessions` migrations and the `CREATE TABLE`:

```sql
ALTER TABLE whodunit_sessions ADD COLUMN credits DOUBLE
```

## Semantics

- NULL means the agent does not report credits. This is permanent for
  Claude Code, Codex, agy and Kiro CLI `--v2`.
- The value is the session total: the sum of `usage_summary` usages whose
  `unit` is `credit`.
- Credits are never converted to or summed with any `*_tokens` column.
  Dashboards show credits in their own panel, labelled "Kiro credits".

## Compatibility

- Both migrations are additive and nullable. An older `dun` syncing to a
  newer lake leaves `credits` NULL.
- A newer `dun` syncing to an older lake runs the `ALTER` first, as for every
  previous column.
