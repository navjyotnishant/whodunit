# Quickstart: validate the Kiro adapter

Each scenario replays a recorded Kiro session against a throwaway repository.
The fixtures are scrubbed copies of real sessions from 2026-12-14 to
2026-12-17, kept in `internal/adapter/kiro/testdata/`.

## Prerequisites

- A Go 1.26 toolchain, and `dun` built from this branch with
  `go build ./cmd/dun`.
- No Kiro installation is needed: the `kiro` path override points `dun` at a
  fixture directory. Use the same override mechanism the agy tests use.

## 1. Unit and compatibility suites

```sh
go test ./internal/adapter/kiro/... ./internal/adapter/ ./internal/journal/ ./internal/sidecar/
```

Expect every test to pass, including the compat fixture for `kiro`.

## 2. Kiro-written lines attributed (User Story 1, SC-001)

```sh
# set the kiro path override to internal/adapter/kiro/testdata/survey-1214
# repo fixture: the 12-line commit that was wrongly stamped `unassisted`
dun ingest
git commit …   # the staged fixture change
git log -1 --format=%B | grep AI-Attribution
```

Expect `status=assisted; method=intersected; agent=kiro; ratio=0.50;
model=Claude-Sonnet-4.5`. Kiro wrote 6 of the 12 added lines; the rest are
blank lines, closing braces and a line a shell command appended.

## 3. Undo and human edits (User Stories 2–3, SC-002)

```sh
# set the kiro path override to internal/adapter/kiro/testdata/humanedit-1217
dun ingest && dun journal show
```

Expected:

| File | Outcome | `user_modified` | Line hashes |
|---|---|---|---|
| `humanedit_h2.go` (second write) | accepted | true | yes |
| `greet.go` | accepted | true | yes |
| `humanedit_h5.go`, first write | accepted | — | none (reverted) |
| `humanedit_h5.go`, second write | accepted | — | none (restored) |
| `humanedit_h5.go`, third write | accepted | — | yes |
| the failed `str_replace` | failed | — | none |

## 4. CLI `--v2` and resumed copy (User Story 4, SC-003)

```sh
# set the kiro path override to internal/adapter/kiro/testdata/cli-v2-resume
dun ingest && dun journal show | grep -c '"agent":"kiro"'
```

The count must equal the number of tool calls in the v2 session plus the
calls made only after the resume.

With the recorded fixture the count is 0: every write in it was refused, so
the session names no repository and `dun ingest` reads no file. The dedupe
is covered by `TestCLIResumeFixture` and `TestResumeCopyCountedOnce`.

## 5. Credits reach the lake (User Story 5)

Run `dun sync` against a local test lake, as in the existing sidecar tests,
then query:

```sql
SELECT agent, credits, input_tokens FROM whodunit_sessions WHERE agent='kiro';
```

Expect `credits` to be non-NULL and `input_tokens` to be NULL.

## 6. Robustness (SC-004)

Truncate a fixture `messages.jsonl` mid-line, then run `dun ingest`. Expect
no error, fewer entries, and a commit with no remaining Kiro evidence stamped
`undetermined`, not `unassisted`.

Run the hooks with this branch's `dun` first on `PATH`: the installed hook
calls `dun` from `PATH`, and an older release has no Kiro adapter.
