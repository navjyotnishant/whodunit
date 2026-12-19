# Research: Kiro adapter

All findings come from Kiro's own files on macOS: Kiro app 1.7 (surveyed
2026-12-14, human-edit test 2026-12-17) and Kiro CLI 3.11.1 (2026-12-16).
Full evidence is in `docs/adapters/agent-support.md` § Kiro and the WHO-223
comments.

## R1. Which sessions belong to a repository

- **Decision**: List every session in both stores, and keep a session when
  any successful write's `path` lies under the repository root. This is the
  same approach as agy's `touchesRepo` / `under`.
- **Rationale**: sessions opened on one checkout wrote into another (survey,
  2026-12-14). `workspacePaths` and the `<hash>` directory name follow the
  window, not the repository.
- **Alternatives considered**:
  - Match on `workspacePaths`. Rejected: this misattributes in the observed
    two-clone case.
  - Hash the cwd the way Kiro does to find `<hash>`. Rejected: the hash
    function is undocumented, and it still keys on the window.

## R2. Edit records and line hashes

- **Decision**: Map the edit records to `Tool` values as follows:

  | Kiro record | `Tool` | Lines hashed |
  |---|---|---|
  | `fs_write` | `Write` | every line of `text` |
  | `str_replace` | `Edit` | lines of `newStr` not in `oldStr` |
  | v2 `write` with `command: create` | `Write` | every line of `content` |
  | v2 `write` with `command: strReplace` | `Edit` | lines of `newStr` not in `oldStr` |

  Hash with `linehash` over the repo-relative path, the same helper
  Claude Code's Write and Edit use.
- **Rationale**: these match Claude Code's semantics exactly, so
  `intersected` and `ratio` need no change in `internal/attribution`.
- **Alternatives considered**: hashing the `modified` snapshot instead of
  the proposal. Rejected: lines a human typed during review would then count
  as Kiro's.

## R3. Which writes count

- **Decision**: emit an entry only when all four of these hold:
  1. The `tool_result` for its `toolCallId` has `success: true`, or v2
     `status` is not `error` / `denied`.
  2. It is not answered `reject` by an `interaction_resolved` whose
     `pending_interaction` lists it in `_meta.kiro.files[].toolCallId`.
  3. No later `tool_revert` names it.
  4. It is not at or after the `effectiveFromMessageId` of a later
     `checkpoint_revert` tombstone.

  Rejected calls are still emitted, with `Outcome: rejected` and no line
  hashes, so acceptance rates keep their denominator. Reverted and restored
  writes keep their outcome but lose their line hashes.
- **Rationale**: matches the 2026-12-17 replay (SC-002) and keeps the
  NAV-54 outcome semantics.
- **Alternatives considered**: deleting reverted entries entirely. Rejected:
  this loses the accept event, which did happen.

## R4. Outcome when there is no review

- **Decision**: with Autopilot on (`session.json` `autopilot: true`) or for
  an ungated write, `Outcome` is `unknown`, not `accepted`.
- **Rationale**: FR-006. No human decision was recorded.

## R5. Human changes (`UserModified`)

- **Decision**:
  - Set `UserModified = true` on a write when its `checkpoint.modified`
    snapshot's text differs from the text Kiro proposed (the review edit
    case).
  - Also set `UserModified = true` on the earlier of two consecutive writes
    to the same file when the earlier write's `modified` snapshot differs
    from the later write's `original` snapshot (the edit-between-writes
    case).
  - Set `UserModified = false` when the relevant snapshots exist and match.
  - Leave it nil when either snapshot is missing.
- **Rationale**: this reuses the existing three-state field and
  `whatChangedIt`, so `changed_by=human` appears in trailers with no
  attribution change. Line-level marking falls out of R2: lines a person
  changed do not intersect.
- **How snapshots are found**: a snapshot URI looks like
  `kiro-snapshot-v2://<sessionId>:<id>/?originalPath=<urlencoded relpath>[&executionId=…]`
  and maps to `sess_<uuid>/snapshots/<id>/<basename>`. The `.hash` file is
  SHA-256 of the content and can be compared before reading bytes.

## R6. Duplicates across stores

- **Decision**: an app-store session directory named `cli_<v2uuid>_<suffix>`
  is a resume copy. While parsing it, skip any `toolCallId` that also
  appears in `~/.kiro/sessions/cli/<v2uuid>.jsonl`. New calls made after the
  resume still count.
- **Rationale**: SC-003. Skipping the whole copy would lose work done after
  the resume.

## R7. Session identity and agent name

- **Decision**:
  - `Agent = "kiro"` for both stores.
  - `Session` is the `session.json` `id` for the app store, or the v2 uuid.
  - The CLI is distinguished by `_meta.kiro.nonInteractive: true` or by the
    v2 store, through `PermissionMode`: `autopilot`, `supervised`, or
    `headless`.
  - `AgentVersion` is empty, because Kiro records none.
- **Rationale**: FR-013 with no new column. `PermissionMode` already
  carries "how much autonomy" for other agents.

## R8. Credits

- **Decision**: add `Session.Credits *float64`, the sum of
  `usage_summary.promptTurnSummaries[].usage` where `unit == "credit"`.
  Store it in a new nullable `credits` column in the journal (`REAL`) and
  the lake (`DOUBLE`), and add a credits panel to the cost dashboard.
- **Rationale**: FR-010 (option A, decided 2026-12-17). A separate column
  means it cannot be summed with tokens.
- **Alternatives considered**: putting credits in `input_tokens`. Rejected:
  this is a unit error on every cost panel.

## R9. Timing and model

- **Decision**:
  - `DurationMS` is the sum of `usage_summary.elapsedTime` per session.
  - `Model` is `session.json` `modelId`, overridden per turn by the
    `agent_note` "The current model is …" when present.
  - `MCPServer` comes from `tool_result._meta.kiro.serverName`, or from v2
    `results.<id>.tool.kind.Mcp.serverName`.

## R10. Windows and Linux paths

- **Decision**: the root is `adapter.ResolveRoot("kiro", <home>/.kiro/sessions)`
  on every OS, so the existing per-agent override applies. Compare paths through the
  shared canonicaliser (`linehash.Canonical`, which folds the drive letter
  since WHO-224).
- **Open, not blocking**: confirm the Windows location on a real machine
  before the docs say "supported on Windows".

## R11. Compaction

- **Decision**: v1 assumes `messages.jsonl` is append-only. No compaction was
  observed.
- **Guard**: an ingest-time check. If a session file is shorter than its last
  ingested offset, log it and re-read from the start, deduping on
  `toolCallId`.
