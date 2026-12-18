# Feature Specification: Kiro adapter

**Feature Branch**: `spec/WHO-223-kiro-adapter`

**Created**: 2026-12-17

**Status**: Draft

**Input**: User description: "Add a Kiro adapter to whodunit so edits made by the Kiro app and Kiro CLI are attributed to commits, using the session-format findings recorded in WHO-223 and docs/adapters/agent-support.md."

**Tracking**: WHO-223. Evidence: [`docs/adapters/agent-support.md` § Kiro](../../docs/adapters/agent-support.md#kiro).

## Background

Today a commit whose lines Kiro wrote is stamped `undetermined` (no adapter
reads Kiro) or, worse, `unassisted` — a false negative. In a measured run, a
commit whose 12 added lines all came from Kiro landed as `unassisted`.

Kiro writes its sessions in two places:

- **Kiro app, and Kiro CLI's default engine:**
  `~/.kiro/sessions/<hash>/sess_<uuid>/` with `session.json`,
  `messages.jsonl` and `snapshots/`.
- **Kiro CLI `--v2` engine:** `~/.kiro/sessions/cli/<uuid>.jsonl` and
  `<uuid>.json`.

Both record the text each edit produced. That is enough to reach the
`intersected` ceiling, the same level as Claude Code and Codex.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Kiro-written lines are attributed on commit (Priority: P1)

A developer uses the Kiro app to write or change code in a repository that
has `dun` hooks installed, accepts the changes, and commits. The commit's
`AI-Attribution` trailer reports the commit as assisted by Kiro, with the
share of added lines that Kiro wrote.

**Why this priority**: This is the whole point of the adapter. Without it every
Kiro commit is misreported, and the false `unassisted` result corrupts every
adoption figure downstream.

**Independent Test**: In a test repository, run a recorded Kiro app session
that writes one new file and edits another, stage both, and commit. The
trailer must say `status=assisted` with `agent=kiro` and an `intersected`
ratio that matches the hand-counted lines.

**Acceptance Scenarios**:

1. **Given** a Kiro session that wrote a whole file (`fs_write`) and the user
   committed it unchanged, **When** the commit hook runs, **Then** every
   added line is attributed to Kiro and the method is `intersected`.
2. **Given** a Kiro session that made a partial edit (`str_replace`),
   **When** the user commits, **Then** only the lines in that edit's new text
   are attributed to Kiro, and the file's other lines are not.
3. **Given** a Kiro session opened on one checkout that edited files in
   another checkout, **When** the user commits in the second checkout,
   **Then** the edits are matched to the repository by the edited file's
   path, not by the session's workspace.
4. **Given** a commit with no Kiro activity on its staged files, **When** the
   hook runs, **Then** Kiro adds nothing to it.

---

### User Story 2 - Undone and refused edits are not counted (Priority: P1)

A developer rejects a Kiro proposal, clicks **Revert changes**, or restores
an earlier checkpoint. Those edits must not count as Kiro's lines, even
though they remain in the session file.

**Why this priority**: Counting edits that never reached the file overstates
Kiro's share. That overstatement is the confident wrong answer the project
rules forbid. These events are cheap to read and were confirmed in testing.

**Independent Test**: Replay the recorded test session from 2026-12-17. It
contains one accept, one reject, one **Revert changes** and one checkpoint
**Restore**. Only the accepted, un-reverted writes produce journal entries.

**Acceptance Scenarios**:

1. **Given** a write whose review was answered `reject`, or whose result has
   `success: false`, **When** the session is read, **Then** that write
   produces no attributed lines.
2. **Given** a write followed by a `tool_revert` naming its `toolCallId`,
   **When** the session is read, **Then** that write produces no attributed
   lines.
3. **Given** a `tombstone` of kind `checkpoint_revert`, **When** the session
   is read, **Then** every write from `effectiveFromMessageId` onwards is
   ignored, and writes made after the restore count normally.

---

### User Story 3 - Human changes to Kiro's output are reported (Priority: P2)

A developer edits Kiro's proposed change in the review screen before
accepting it, or edits a file Kiro wrote before Kiro edits it again. Lines the
person changed are reported as changed by a human, not as Kiro's.

**Why this priority**: Claude Code is currently the only agent that reports
this. Kiro's before/after snapshots make it possible for a second agent.
It refines attribution but is not needed for it.

**Independent Test**: Replay the 2026-12-17 session. In `humanedit_h2.go`,
`H2a` must be reported as human-changed and `H2b` as Kiro's. In `greet.go`,
the `Wave` line must be human-changed and `Bye` Kiro's.

**Acceptance Scenarios**:

1. **Given** a write whose proposed text differs from its saved
   after-snapshot, **When** the session is read, **Then** the differing lines
   are marked as changed by a human.
2. **Given** two Kiro writes to the same file where the first write's
   after-snapshot differs from the second write's before-snapshot, **When**
   the session is read, **Then** the lines that differ are marked as changed
   by a human between the writes.
3. **Given** a session whose snapshot files are missing, **When** the session
   is read, **Then** attribution still works from the edit text alone. The
   human-change signal is omitted, not reported as "no human change".

---

### User Story 4 - Kiro CLI sessions are read, and counted once (Priority: P2)

A developer uses Kiro CLI with either engine, or resumes a `--v2` session
with the default engine. Their edits are attributed exactly once.

**Why this priority**: Kiro CLI is the same product and its users expect the
same result. The duplicate case doubles line counts silently if it is
missed.

**Independent Test**: Read a `--v2` session, plus its copy in the app store
made by `kiro-cli chat --v3 --resume`. Each edit appears once in the journal.

**Acceptance Scenarios**:

1. **Given** a `--v2` session that used `write` with `command: create` or
   `command: strReplace`, **When** it is read, **Then** those edits are
   attributed like their default-engine equivalents.
2. **Given** a `--v2` session and its copy under
   `sess` directory `cli_<v2-uuid>_<suffix>` with the same tool-call IDs,
   **When** both are read, **Then** each edit is counted once.
3. **Given** a headless default-engine session (`nonInteractive: true`),
   **When** it is read, **Then** refusals (`interaction_resolved` `reject`)
   are honoured as in User Story 2.

---

### User Story 5 - Kiro activity appears in reporting (Priority: P3)

A team lead viewing dashboards sees Kiro alongside the other agents: its
sessions, tool calls, MCP servers used, accept and reject outcomes, and
time per turn, and credits used. Token and cache figures are shown as unavailable, not zero.

**Why this priority**: The data is in the session, but reporting is useful
only after attribution works.

**Independent Test**: Ingest a Kiro session that called an MCP tool and had
one rejected write. The session summary shows the MCP server name, one
reject, and per-turn timing. Token columns are empty, not zero.

**Acceptance Scenarios**:

1. **Given** a Kiro MCP call, **When** ingested, **Then** the MCP server is
   recorded by name.
2. **Given** a Kiro session, **When** ingested, **Then** token, cache-read,
   cache-write and reasoning-token values are absent rather than zero.
3. **Given** a Kiro session whose turns used 0.02, 0.04 and 0.05 credits,
   **When** reporting is viewed, **Then** the session shows 0.11 credits,
   labelled as credits, and no token cost is derived from it.

---

### Edge Cases

- **An edit made after Kiro's last write to a file.** It leaves no trace in
  the session. The commit-time comparison of staged lines against Kiro's
  text decides attribution, as for every other agent.
- **Kiro edits a file outside any repository**, or in a repository without
  hooks. It is ignored for commits in other repositories.
- **Paths differ only in drive-letter case or separators on Windows** (the
  WHO-224 class of bug). They must still match.
- **Unknown record types or a format change.** Unknown records are skipped.
  A changed format yields fewer entries, never a failed ingest or a wrong
  `unassisted`.
- **Shell commands (`execute_bash`, `shell`) that write files.** They carry no
  diff, so they are not attributed. This is the same limit as every agent.
- **Failed call followed by a successful retry.** Only the successful one
  counts.
- **Very large sessions** (hundreds of writes, `fs_write` of large files).
  Incremental reading from the last ingest time must not re-read the whole
  file each commit.
- **Context compaction.** Not yet observed. If compaction rewrites or
  truncates earlier records, edits already ingested must not be lost or
  double-counted.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The system MUST discover Kiro sessions in the app store, which
  the CLI default engine also writes, and in the CLI `--v2` store, under the
  user's Kiro home. The location MUST be overridable like other agents'.
- **FR-002**: The system MUST read whole-file writes and partial edits from
  both formats and record the text each produced, so lines can be matched to
  staged lines at the `intersected` level.
- **FR-003**: The system MUST match a Kiro edit to a repository by the edited
  file's path, not by the session's workspace.
- **FR-004**: The system MUST count only edits whose result succeeded. It
  MUST exclude edits that were refused, named by a `tool_revert`, or at or
  after a `checkpoint_revert` tombstone's starting message.
- **FR-005**: The system MUST count an edit once when the same tool-call ID
  appears in both stores.
- **FR-006**: The system MUST record, per edit, the accept or reject outcome
  when the session holds one. When it holds none (Autopilot on, or an
  ungated edit), the outcome MUST be recorded as unknown, not as accepted.
- **FR-007**: Where Kiro's before/after snapshots exist, the system MUST mark
  lines a person changed in a Kiro proposal or between two Kiro writes. Where
  snapshots are absent, the system MUST omit this signal rather than report
  "no human change".
- **FR-008**: The system MUST record the model per session, MCP calls by
  server name, and per-turn elapsed time.
- **FR-009**: The system MUST leave token, cache and reasoning-token values
  absent for Kiro, never zero.
- **FR-010**: The system MUST store Kiro's per-turn credit figure as its own
  usage measure, labelled as credits, and MUST show it in reporting next to
  the other agents' usage. Credits MUST NOT be converted to tokens or summed
  with token counts. Agents that report no credits show the measure as
  absent, not zero.
- **FR-011**: The system MUST skip unknown record types and malformed lines
  without failing ingest. Absence of Kiro evidence MUST yield `undetermined`,
  never `unassisted`.
- **FR-012**: The system MUST read only what attribution and the recorded
  metadata need. Prompt text and file contents MUST NOT be stored, consistent
  with every existing adapter. Snapshot contents are compared and then
  discarded.
- **FR-013**: The system MUST identify the agent as `kiro` in trailers, the
  journal and configuration. It MUST distinguish the app from the CLI where
  the session says which, using the headless marker or the store.

### Key Entities

- **Kiro session**: a session in either store. Attributes: ID, store (app or
  CLI `--v2`), model, credits used per turn, created and modified times, headless flag, workspace
  paths. Workspace paths are informational and not used for repository
  matching.
- **Kiro edit**: one file-writing tool call. Attributes: tool-call ID, file
  path, produced text, kind (whole file or partial), result
  (success/failure), review outcome (accept, reject or unknown), before and
  after snapshot references.
- **Undo event**: a `tool_revert` naming one edit, or a `checkpoint_revert`
  tombstone naming the first message from which edits no longer count.
- **Human change**: a set of lines in a file where Kiro's text and the
  file's saved state differ. It is tied to the edit it modified.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Replaying the 2026-12-14 sessions, the commit that shipped 12
  Kiro-written lines is stamped `assisted` with all 12 lines attributed to
  Kiro, not `unassisted`.
- **SC-002**: Replaying the 2026-12-17 test session yields exactly the
  expected lines:
  - `H2b`, `H3b` and `Bye` are attributed to Kiro.
  - The return lines of `H2a` and `H3`, and of `Wave`, are marked
    human-changed.
  - The reverted and restored `humanedit_h5.go` writes contribute zero lines.
- **SC-003**: A CLI `--v2` session and its resumed copy together produce the
  same line count as the `--v2` session alone.
- **SC-004**: Corrupting or truncating a Kiro session file never causes ingest
  to fail and never changes a commit from `undetermined` to `unassisted`.
- **SC-005**: Ingesting a session with 500 writes adds no more than the same
  per-session overhead as the existing Claude Code adapter on an equivalent
  transcript.
- **SC-006**: Kiro's public capability page cells (Files, Lines, Model, MCP,
  Accept/reject, Human edited, Timing) move from "coming soon" to supported,
  each backed by a test.

## Clarifications

### Session 2026-12-17

- Q: How should Kiro's credit figure be handled? → A: Store it as its own usage measure and show it in reporting (FR-010).

## Assumptions

- Kiro app 1.7 and Kiro CLI 3.11 formats, surveyed 2026-12-14 to 2026-12-17
  on macOS, are the baseline. Later versions may add record types. Unknown
  ones are skipped (FR-011).
- The Windows location is `%USERPROFILE%\.kiro\sessions\`, and the Linux
  location is `~/.kiro/sessions/`, by analogy with macOS. Both are
  unverified. They MUST be verified on a real machine before the adapter is
  called supported on those platforms.
- Kiro records no branch and no agent version. Those fields stay empty for
  Kiro.
- The effort setting is not reliably saved (CLI never; app in some
  sessions). Effort is out of scope for v1.
- Context compaction has not been observed. v1 assumes records are
  append-only. A compaction test is a follow-up before general release.
- The adapter is read-only and never writes to Kiro's files, like every
  existing adapter.
