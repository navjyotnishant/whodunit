---
description: "Task list for the Kiro adapter"
---

# Tasks: Kiro adapter

**Input**: Design documents from `specs/001-kiro-adapter/`

**Prerequisites**: [plan.md](./plan.md), [spec.md](./spec.md), [research.md](./research.md), [data-model.md](./data-model.md), [contracts/](./contracts/), [quickstart.md](./quickstart.md)

**Tests**: Included. The spec's success criteria (SC-001 to SC-004) are
replays of recorded sessions, and every whodunit adapter ships with fixture
tests. The tests in each story are written first and must fail before the
implementation tasks.

**Tracking**: Linear WHO-223 (every commit references it). Jira epic WHO-268; stories WHO-269 (Setup), WHO-270 (Foundation), WHO-271 (US1), WHO-272 (US2), WHO-273 (US3), WHO-274 (US4), WHO-275 (US5), WHO-276 (Polish); each task lists its Jira sub-task. Jira and Linear number `WHO-` keys separately.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: can run in parallel (different files, no dependency on an
  unfinished task).
- **[Story]**: US1–US5, matching the user stories in `spec.md`.

---

## Phase 1: Setup

**Purpose**: package skeleton and scrubbed fixtures.

- [X] T001 Create package `internal/adapter/kiro` with `adapter.go` declaring `AgentName = "kiro"` and an `Adapter` type with stub methods for the `adapter.Adapter` interface in `internal/adapter/adapter.go`. (Jira WHO-277)
- [X] T002 [P] Build a scrub script, `internal/adapter/kiro/testdata/scrub.go` (`//go:build ignore`), that copies a Kiro session directory, rewrites absolute paths to `/repo/...` and home paths to `/home/test`, replaces user and assistant `content` with `"<redacted>"`, and keeps `args`, `_meta` and snapshots. (Jira WHO-278)
- [X] T003 [P] Produce the fixture `internal/adapter/kiro/testdata/survey-1214/` from the 2026-12-14 `whodunit-pro` session behind the 12-line `unassisted` commit, using T002. Include the commit's staged diff as `staged.diff`. (Jira WHO-279)
- [X] T004 [P] Produce the fixture `internal/adapter/kiro/testdata/humanedit-1217/` from session `sess_1993af58-9a28-4212-9217-0cf4be4c9f56`, with snapshots, using T002. (Jira WHO-280)
- [X] T005 [P] Produce the fixture `internal/adapter/kiro/testdata/cli-v2-resume/` with a `cli/<uuid>.jsonl` + `.json` session and its `cli_<uuid>_<suffix>` copy in the app store. Record a fresh one with `kiro-cli chat --v2` then `--v3 --resume` on `qwen3-coder-next` if the 2026-12-16 ones lack a resume pair. (Jira WHO-281)

---

## Phase 2: Foundational

**Purpose**: store discovery and record decoding that every story uses.

**⚠️ No user story work can start until this phase is done.**

- [X] T006 Implement `SessionsRoot()` in `internal/adapter/kiro/store.go` as `adapter.ResolveRoot(AgentName, <home>/.kiro/sessions)`, with `Adapter.Root()` and `Adapter.SessionDir()` returning it (research R10). (Jira WHO-282)
- [X] T007 Implement app-store record decoding in `internal/adapter/kiro/app.go`: stream `messages.jsonl` lines `{id, payload, timestamp}` into typed structs for every `payload.type` listed in data-model.md § Source records. Skip unknown types and malformed lines (FR-011). (Jira WHO-283)
- [X] T008 Implement `session.json` decoding in `internal/adapter/kiro/app.go` for `id`, `modelId`, `autopilot`, `_meta.kiro.nonInteractive` and `workspacePaths` (data-model.md § App store). (Jira WHO-284)
- [X] T009 Implement `Adapter.SessionFiles(cwd)` in `internal/adapter/kiro/store.go`. It lists `*/sess_*/messages.jsonl` and `cli_*` app-store sessions, keeping those with at least one successful write whose `args.path` is under the repository. Compare paths with the agy-style `under` and `linehash.Canonical` so drive-letter case is ignored (research R1, WHO-224). (Jira WHO-285)
- [X] T010 Add a blank import of `internal/adapter/kiro` next to the agy import in `cmd/dun/ingest.go`, `cmd/dun/hook.go`, `internal/trailer/trailer.go`, `internal/daemon/daemon.go` and `pkg/capture/capture.go`. Register with `adapter.Register(Adapter{})` and `adapter.RegisterKeyed(AgentName, parseSince)` in `internal/adapter/kiro/adapter.go`. (Jira WHO-286)
- [X] T011 Update the expected agent order in `pkg/capture/capture_test.go` (`TestAgentsInDunsOrder`) and `internal/adapter/adapter_test.go` to include `kiro`. (Jira WHO-287)

**Checkpoint**: `go build ./...` passes, `dun` lists `kiro` as an agent, and `SessionFiles` finds the fixture sessions.

---

## Phase 3: User Story 1 — Kiro-written lines attributed on commit (P1) 🎯 MVP

**Goal**: commits containing Kiro's text are stamped `assisted`, `method=intersected`, `agent=kiro`.

**Independent Test**: quickstart.md § 2. The `survey-1214` replay stamps the 12-line commit `assisted` with all 12 lines attributed to Kiro (SC-001).

### Tests for User Story 1

- [X] T012 [P] [US1] Test in `internal/adapter/kiro/app_test.go`: `fs_write` → one `Write` entry whose `LineHashes` cover every line of `text`. `str_replace` → one `Edit` entry hashing only the `newStr` lines not in `oldStr`. Covers data-model.md `journal.Entry.Tool` and `journal.Entry.LineHashes`. (Jira WHO-288)
- [X] T013 [P] [US1] Test in `internal/adapter/kiro/store_test.go`: a session whose workspace is checkout A but which writes into checkout B is returned for B and not for A. Include a `d:/` vs `D:\` path case. (Jira WHO-289)
- [X] T014 [P] [US1] Test in `internal/adapter/kiro/app_test.go`: an edit with `success: false` yields `Outcome: failed` and no line hashes (data-model.md `KiroEdit.Success`). (Jira WHO-290)
- [X] T015 [US1] Hook-level test in `cmd/dun/hook_kiro_test.go`, modelled on `cmd/dun/hook_intersected_test.go`. Replay `survey-1214` plus `staged.diff`, and assert the trailer `status=assisted; method=intersected; agent=kiro` with ratio covering 12 lines. (Jira WHO-291)

### Implementation for User Story 1

- [X] T016 [US1] Implement edit extraction in `internal/adapter/kiro/app.go`. Pair `tool_call` with `tool_result` by `toolCallId`, keep `fs_write` / `str_replace`, and build `KiroEdit` (data-model.md `KiroEdit.ToolCallID`, `KiroEdit.MessageID`, `KiroEdit.File`, `KiroEdit.Kind`, `KiroEdit.Produced`, `KiroEdit.Success`). (Jira WHO-292)
- [X] T017 [US1] Implement `parseSince(path, since, keyed)` in `internal/adapter/kiro/app.go`. Emit `journal.Entry` per data-model.md § Output: `journal.Entry`, with `Agent`, `Session`, `Event=tool_use`, `Tool`, `File`, `LinesAdded`, `LinesRemoved`, `LineHashes` via `linehash` (and the `keyed` hasher when given), and `Model` from `session.json` or the latest `agent_note`. Hash the proposal text, not snapshots (research R2). (Jira WHO-293)
- [X] T018 [US1] Emit non-edit tool calls (`execute_bash`, `read_file`, MCP) as `tool_use` entries without lines, with `MCPServer` from `_meta.kiro.serverName` (data-model.md `journal.Entry.MCPServer`), in `internal/adapter/kiro/app.go`. (Jira WHO-294)
- [X] T019 [US1] Implement `Adapter.ParseSince` delegating to `parseSince(path, since, nil)`, and filter entries by `since` on the line `timestamp`, in `internal/adapter/kiro/adapter.go`. (Jira WHO-295)

**Checkpoint**: T012–T015 pass, and quickstart § 2 shows `agent=kiro` `intersected`.

---

## Phase 4: User Story 2 — Undone and refused edits not counted (P1)

**Goal**: rejected, failed, reverted and restored writes contribute no lines, while their outcome is still recorded.

**Independent Test**: quickstart.md § 3, using the outcome and line-hash columns for the h5 writes and the failed `str_replace` (SC-002).

### Tests for User Story 2

- [X] T020 [P] [US2] Test in `internal/adapter/kiro/undo_test.go`: `interaction_resolved` `reject` for a `pending_interaction` whose `_meta.kiro.files[].toolCallId` names the edit gives `Outcome: rejected` and no hashes. (Jira WHO-296)
- [X] T021 [P] [US2] Test in `internal/adapter/kiro/undo_test.go`: a `tool_revert` naming an edit's `toolCallId` gives `Outcome: accepted`, with no hashes. (Jira WHO-297)
- [X] T022 [P] [US2] Test in `internal/adapter/kiro/undo_test.go`: a `checkpoint_revert` tombstone drops hashes for edits at or after `effectiveFromMessageId`, while edits after the tombstone line keep theirs. (Jira WHO-298)
- [X] T023 [P] [US2] Test in `internal/adapter/kiro/undo_test.go`: with `autopilot: true` and no review, a successful write gives `Outcome: unknown` (research R4). (Jira WHO-299)

### Implementation for User Story 2

- [X] T024 [US2] Implement review linking in `internal/adapter/kiro/undo.go`. Map each `pending_interaction`'s `files[].toolCallId` to its `interaction_resolved.selectedOption`, and set `KiroEdit.Review` (data-model.md `KiroEdit.Review`). (Jira WHO-300)
- [X] T025 [US2] Implement revert and restore in `internal/adapter/kiro/undo.go`. Set `KiroEdit.Reverted` from `tool_revert`, and `KiroEdit.Restored` from `checkpoint_revert` by message order (data-model.md `KiroEdit.Reverted`, `KiroEdit.Restored`). (Jira WHO-301)
- [X] T026 [US2] Apply the state transitions in data-model.md § KiroEdit to `Outcome` and `LineHashes` in `internal/adapter/kiro/app.go`, using outcome strings from contracts/trailer-and-journal.md § Outcome values. (Jira WHO-302)

**Checkpoint**: quickstart § 3's outcome and hash columns match.

---

## Phase 5: User Story 3 — Human changes to Kiro output reported (P2)

**Goal**: `UserModified` is set from Kiro snapshots, so trailers show `changed_by=human`.

**Independent Test**: quickstart.md § 3, using the `user_modified` column. `H2a`, `H3` and `Wave` are human-changed; `H2b`, `H3b` and `Bye` are Kiro's (SC-002).

### Tests for User Story 3

- [X] T027 [P] [US3] Test in `internal/adapter/kiro/snapshots_test.go`: a review edit (proposal ≠ `modified` snapshot) gives `UserModified=true`. Equal content gives `false`. A missing snapshot gives nil. (Jira WHO-303)
- [X] T028 [P] [US3] Test in `internal/adapter/kiro/snapshots_test.go`: an edit between writes (write N `modified` ≠ write N+1 `original`) sets `UserModified=true` on write N. (Jira WHO-304)
- [X] T029 [P] [US3] Test in `internal/adapter/kiro/snapshots_test.go`: a `.hash` mismatch treats the snapshot as missing. (Jira WHO-305)
- [X] T030 [US3] Hook-level test in `cmd/dun/hook_kiro_test.go`: committing `humanedit_h2.go` from the `humanedit-1217` replay gives `changed_by=human` only when the method is `observed`, per contracts/trailer-and-journal.md. (Jira WHO-306)

### Implementation for User Story 3

- [X] T031 [US3] Implement snapshot URI parsing and resolution in `internal/adapter/kiro/snapshots.go`: `kiro-snapshot-v2://<sid>:<id>/?originalPath=…` → `sess_<uuid>/snapshots/<id>/<basename>`, verified against `.hash` (SHA-256) (research R5, data-model.md `KiroEdit.SnapOriginal`, `KiroEdit.SnapModified`). (Jira WHO-307)
- [X] T032 [US3] Set `journal.Entry.UserModified` in `internal/adapter/kiro/snapshots.go` per research R5, comparing in memory and storing no content (FR-012). (Jira WHO-308)

**Checkpoint**: quickstart § 3's `user_modified` column matches.

---

## Phase 6: User Story 4 — Kiro CLI sessions read once (P2)

**Goal**: `--v2` sessions are attributed, and resumed copies are not double-counted.

**Independent Test**: quickstart.md § 4. The count equals the v2 calls plus calls made after the resume (SC-003).

### Tests for User Story 4

- [X] T033 [P] [US4] Test in `internal/adapter/kiro/v2_test.go`: `write` `command:create` → `Write`, `command:strReplace` → `Edit`, `shell` → no lines; `status: error` / `denied` → `failed` / `rejected`. (Jira WHO-309)
- [X] T034 [P] [US4] Test in `internal/adapter/kiro/v2_test.go`: the `cli_<uuid>_<suffix>` copy skips tool-call IDs present in `cli/<uuid>.jsonl` and keeps new ones (research R6). (Jira WHO-310)
- [X] T035 [P] [US4] Test in `internal/adapter/kiro/app_test.go`: a headless session (`nonInteractive: true`) honours `reject` like the app. (Jira WHO-311)

### Implementation for User Story 4

- [X] T036 [US4] Implement the v2 parser in `internal/adapter/kiro/v2.go` for `{version, kind, data}` records, `<uuid>.json` (model, `cwd`), and `results.<id>.status` / `tool.kind.Mcp.serverName` (data-model.md § CLI `--v2` store). (Jira WHO-312)
- [X] T037 [US4] Extend `SessionFiles` in `internal/adapter/kiro/store.go` to list `cli/*.jsonl`, and route parsing by store in `internal/adapter/kiro/adapter.go`. (Jira WHO-313)
- [X] T038 [US4] Implement cross-store dedupe in `internal/adapter/kiro/app.go` for `cli_` copies (research R6). (Jira WHO-314)

**Checkpoint**: quickstart § 4 passes.

---

## Phase 7: User Story 5 — Kiro activity in reporting, with credits (P3)

**Goal**: sessions report counts, model, MCP, timing, permission mode and credits; tokens stay NULL.

**Independent Test**: quickstart.md § 5. `credits` is non-NULL and `input_tokens` is NULL for Kiro sessions.

### Tests for User Story 5

- [X] T039 [P] [US5] Test in `internal/adapter/kiro/activity_test.go`: turns with 0.02, 0.04 and 0.05 credits → `Credits` 0.11; token fields nil; `DurationMS` is the Σ of `elapsedTime`; `PermissionMode` is `autopilot` / `supervised` / `headless` (data-model.md `journal.Session.Credits`, `journal.Session.PermissionMode`). (Jira WHO-315)
- [X] T040 [P] [US5] Migration test in `internal/journal/migrations_test.go`: `sessions.credits` exists, is nullable, and survives the COALESCE upsert (contracts/lake-schema.md). (Jira WHO-316)
- [X] T041 [P] [US5] Migration and sync test in `internal/sidecar/migrations_test.go` and `internal/sidecar/session_measurements_test.go`: `whodunit_sessions.credits DOUBLE` is created and synced. NULL for agents without credits. (Jira WHO-317)

### Implementation for User Story 5

- [X] T042 [US5] Add `Credits *float64` to `journal.Session`, the `ALTER TABLE sessions ADD COLUMN credits REAL` migration, and the upsert and select columns in `internal/journal/journal.go` (contracts/lake-schema.md § Local journal). (Jira WHO-318)
- [X] T043 [US5] Add the `credits DOUBLE` column to `CREATE TABLE whodunit_sessions` and to the migration list in `internal/sidecar/schema.go`, and send it in `internal/sidecar/sync.go` (contracts/lake-schema.md § Lake). (Jira WHO-319)
- [X] T044 [US5] Implement `ParseSessionActivity` in `internal/adapter/kiro/activity.go`: message and tool counts, `MCPCalls`, `DurationMS`, `Model`, `PermissionMode`, and `Credits` summed where `unit == "credit"` (nil for v2) (data-model.md § Output: `journal.Session`). (Jira WHO-320)
- [X] T045 [US5] Add a "Kiro credits" panel to `deploy/devlake/dashboards/whodunit-cost.json` and `deploy/devlake/dashboards/whodunit-cost-board.json` (and their `dashboards-import` copies), reading `whodunit_sessions.credits`. Never sum it with tokens. Check the panel against the Grafana traps in the global notes (variable `label : value`, x-column type). (Jira WHO-321)

**Checkpoint**: quickstart § 5 passes against a local test lake.

---

## Phase 8: Polish and cross-cutting

- [ ] T046 [P] Add the Kiro adapter to the compat golden `internal/adapter/testdata/compat/adapter_output.golden` and run the compat suite in `internal/adapter/compat_test.go`. (Jira WHO-322)
- [ ] T047 [P] Robustness test in `internal/adapter/kiro/robust_test.go`: a truncated mid-line `messages.jsonl` and an unknown `payload.type` give no error and fewer entries. A commit without Kiro evidence stays `undetermined` (SC-004). (Jira WHO-323)
- [ ] T048 [P] Benchmark in `internal/adapter/kiro/bench_test.go`: a 500-write session against `internal/adapter/claudecode/bench_test.go`'s equivalent (SC-005). (Jira WHO-324)
- [ ] T049 [P] Update `docs/adapters/agent-support.md`: change Kiro from "not built" to "shipped", and update the matrix row and status. (Jira WHO-325)
- [ ] T050 [P] Add Kiro to `README.md`'s supported agents and to `CHANGELOG.md` `[Unreleased]` (Added: Kiro adapter; credits column). (Jira WHO-326)
- [ ] T051 Update the njlabs capability page in both `whodunit/docs/reference/agent-capabilities.md` and the current versioned copy. Remove "coming soon", and confirm each cell has a backing test (SC-006). (Jira WHO-327)
- [ ] T052 Run quickstart.md §§ 1–6 end to end, and record the results in the WHO-223 tracker. (Jira WHO-328)

---

## Dependencies and execution order

- **Setup (T001–T005)**: T001 first; T002–T005 in parallel after T002.
- **Foundational (T006–T011)**: after Setup; blocks every story.
- **US1 (T012–T019)**: after Foundational. This is the MVP.
- **US2 (T020–T026)**: after US1's T016–T017, because it changes the same emit path.
- **US3 (T027–T032)**: after US1. Independent of US2, except that `app.go` edits must be serialised.
- **US4 (T033–T038)**: after Foundational. Its parser in `v2.go` is independent; T038 touches `app.go` after US1.
- **US5 (T039–T045)**: after Foundational. The schema work (T042–T043) can start any time; T044 needs T007–T008.
- **Polish (T046–T052)**: after the stories it documents.

### Parallel examples

- **US1**: T012, T013 and T014 together, then T016 → T017 → T018 → T019.
- **US2**: T020–T023 together, then T024 → T025 → T026.
- **US5**: T040, T041 and T042/T043 alongside the adapter work in T044.

## Implementation strategy

1. **MVP = Setup + Foundational + US1.** Kiro commits stop being
   `unassisted`. Ship this as a patch release only once US2 is also done:
   without US2, reverted edits would inflate Kiro's share.
2. **Release 1 = MVP + US2.** Correct attribution.
3. **Release 2 = US3 + US4.** Human-edit signal and CLI coverage.
4. **Release 3 = US5.** Credits through to dashboards.

Commit after each task or logical group, with messages referencing WHO-223.
