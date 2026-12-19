# Implementation Plan: Kiro adapter

**Branch**: `spec/WHO-223-kiro-adapter` | **Date**: 2026-12-17 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `specs/001-kiro-adapter/spec.md`

## Summary

Add a read-only adapter package, `internal/adapter/kiro`, that turns Kiro
session files into journal entries. It covers both stores: the app store,
which the CLI's default engine also writes, and the CLI `--v2` store.

- **Attribution.** Each successful `fs_write` / `str_replace` (and the v2
  `write` equivalents) becomes one `tool_use` entry carrying line hashes of
  the text Kiro produced. This gives `intersected` attribution through the
  existing hook, with no change to `internal/attribution`.
- **Undo.** Refused, failed, reverted (`tool_revert`) and restored
  (`checkpoint_revert` tombstone) writes are dropped while the session is
  parsed.
- **Human changes.** Kiro's before/after snapshots set the existing
  `UserModified` flag, so `changed_by=human` works as it does for Claude
  Code.
- **Credits.** Credits get one new nullable measure per session, carried
  from the journal through sync to the lake and onto the cost dashboard.

## Technical Context

**Language/Version**: Go 1.26.6 (`go.mod`)

**Primary Dependencies**: standard library only for parsing (`encoding/json`,
`bufio`, `path/filepath`). Existing: `modernc.org/sqlite` (journal),
`go-sql-driver/mysql` (sidecar sync), `cobra` (CLI). No new modules.

**Storage**:
- Local journal, SQLite (`internal/journal`): one new nullable column,
  `sessions.credits REAL`.
- Lake, MySQL (`internal/sidecar/schema.go`): one new nullable column,
  `whodunit_sessions.credits DOUBLE`.
- Both are added through the existing append-only `ALTER TABLE` migration
  lists.

**Testing**: `go test ./...`, using recorded, scrubbed Kiro sessions as
fixtures in `internal/adapter/kiro/testdata/`. The cross-adapter compatibility
suite is `internal/adapter/compat_test.go` with `internal/adapter/testdata/compat`.

**Target Platform**: macOS (verified store layout); Linux and Windows
(`~/.kiro/sessions`, `%USERPROFILE%\.kiro\sessions`, assumed, verified
before the adapter is called supported there).

**Project Type**: CLI (`dun`) with git hooks, a local journal and an
optional sync to a DevLake MySQL lake.

**Performance Goals**: incremental parse from the last ingest time. For a
500-write session, overhead at most that of the Claude Code adapter on an
equivalent transcript (SC-005). Snapshot files are read only for writes newer
than `since`.

**Constraints**:
- Read-only against `~/.kiro`.
- Never store prompt text or file contents; snapshot bytes are hashed and
  compared in memory, then discarded.
- Absence of evidence is `undetermined`, never `unassisted` (NAV-21).
- Measures Kiro does not report stay NULL, never zero.

**Scale/Scope**: about 16 sessions a day per heavy user in the survey, with
sessions up to a few hundred writes. Two stores, one new package, three
small schema additions.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

`.specify/memory/constitution.md` is still the unfilled template; whodunit
has not ratified one. In its place the gates below are the invariants the
codebase already enforces in comments and tests:

| Invariant (source) | How this plan holds it | Status |
|---|---|---|
| Adapters are read-only and never store prompt text or file contents (`internal/adapter/adapter.go`) | Parser reads `args.text` / `newStr` only to hash lines; snapshots are hashed in memory | Pass |
| Absence is `undetermined`, not "no AI" (NAV-21) | Unknown records skipped; unreadable session yields no entries, not an error | Pass |
| Unreported measures are NULL, not 0 (NAV-88) | No token or cache fields set; `Credits` is a pointer, set only when `usage_summary` exists | Pass |
| `UserModified` nil means "cannot tell" (journal.go) | Set only when both snapshots exist; nil otherwise | Pass |
| Adding an agent touches no file outside its package except registration and schema (`adapter.Register`) | New package plus `init()` registration; schema changes limited to the credits column | Pass, with one justified exception (credits, below) |
| Repo matching tolerates Windows volume and case differences (WHO-224, agy `under`) | Reuse `adapter` path helpers and `linehash.Canonical` | Pass |

Post-design re-check (after Phase 1): unchanged; see the end of this plan.

## Project Structure

### Documentation (this feature)

```text
specs/001-kiro-adapter/
├── plan.md              # This file
├── research.md          # Phase 0: decisions on parsing, dedupe, undo, credits
├── data-model.md        # Phase 1: Kiro records to journal mapping
├── quickstart.md        # Phase 1: replay-based validation guide
├── contracts/
│   ├── trailer-and-journal.md   # agent name, entry fields, outcome values
│   └── lake-schema.md           # credits columns, journal and lake
├── checklists/requirements.md
└── tasks.md             # Phase 2 (/speckit-tasks, not created here)
```

### Source Code (repository root)

```text
internal/adapter/kiro/
├── adapter.go          # Adapter type, Name()="kiro", Root/SessionDir/SessionFiles, init() registration
├── store.go            # locate both stores via adapter.ResolveRoot; list sessions touching a repo
├── app.go              # parse app / CLI-default-engine messages.jsonl
├── v2.go               # parse CLI --v2 <uuid>.jsonl + <uuid>.json
├── undo.go             # drop rejected/failed/tool_revert/checkpoint_revert writes
├── snapshots.go        # read checkpoint snapshots, set UserModified
├── activity.go         # ParseSessionActivity: counts, model, MCP, duration, credits
├── *_test.go
└── testdata/           # scrubbed sessions: 2026-12-14 survey, 2026-12-17 human-edit run, CLI v2 + resumed copy

internal/journal/journal.go         # Session.Credits *float64; sessions.credits migration; upsert
internal/sidecar/schema.go          # whodunit_sessions.credits DOUBLE migration
internal/sidecar/sync.go            # send credits
internal/adapter/testdata/compat/   # kiro compat fixtures
cmd/dun/                            # blank import of the kiro package where adapters are linked
deploy/devlake/dashboards/whodunit-cost*.json   # credits panel
docs/adapters/agent-support.md      # Kiro: "not built" → shipped
```

**Structure Decision**: one adapter package, matching `internal/adapter/agy`
and `internal/adapter/claudecode`. The package registers itself with
`adapter.Register` and `adapter.RegisterKeyed` from `init()`, as all three
existing default-on adapters do.

## Phases

- **Phase 0, research**: [research.md](./research.md). All unknowns resolved.
- **Phase 1, design**: [data-model.md](./data-model.md),
  [contracts/](./contracts/), [quickstart.md](./quickstart.md).
- **Phase 2, tasks**: `/speckit-tasks`.

Suggested delivery order, matching the spec's priorities:

1. **P1:** app-store parse, repo matching by path, line hashes, success-only,
   and undo handling. Release behind nothing; default-on like codex.
2. **P2:** snapshots to `UserModified`; CLI v2 store and dedupe.
3. **P3:** activity, credits column through to the lake, and the dashboard
   panel.

## Complexity Tracking

| Deviation | Why needed | Simpler alternative rejected because |
|---|---|---|
| New `credits` column in two schemas (journal, lake) outside the adapter package | FR-010: credits stored and shown as their own measure | Storing credits in a token column would make the cost panel sum credits as tokens; a JSON blob column would hide it from dashboards |

## Post-design Constitution re-check

The design in `data-model.md` and `contracts/` keeps every invariant above:

- No content leaves the parser.
- All new measures are nullable.
- `UserModified` stays nil without both snapshots.

The only change outside the package is the credits column, justified above.
**Pass.**
