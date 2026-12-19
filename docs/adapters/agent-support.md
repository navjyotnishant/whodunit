# Agent support matrix

Which AI coding agents whodunit can attribute, how far each can be trusted,
and why.

Every row was verified by reading real transcripts on a real machine — not
from vendor documentation, which describes intent rather than what lands on
disk. Where something could not be verified, the row says so instead of
guessing.

**Last surveyed: 2026-08-13; Claude Desktop added 2026-11-05; Kiro app added 2026-12-14 (human edits 2026-12-17), Kiro CLI 2026-12-16.**

For what each agent records on disk versus what whodunit reads — with counts,
privacy classification and the two fields we were ignoring — see
[field-inventory.md](field-inventory.md).

## The short version

| Agent | Ceiling | Status |
|---|---|---|
| [Claude Code](#claude-code) | `intersected` | Shipped |
| [Codex CLI](#codex-cli) | `intersected` | Shipped |
| [`agy` (Antigravity CLI)](#agy-antigravity-cli) | `intersected` | Shipped |
| [Claude Desktop (Cowork)](#claude-desktop-cowork) | `intersected` local, `declared` cloud | Shipped (local), opt-in |
| [Desktop Commander](#claude-desktop-cowork) | `intersected` | Shipped, opt-in |
| [Kiro](#kiro) (app and CLI) | `intersected` | Shipped |
| [Cursor](#cursor) | `intersected` | Reachable — format verified, adapter not built |
| [GitHub Copilot](#github-copilot) | `intersected` | Reachable — format verified, adapter not built |
| [Antigravity IDE](#antigravity-ide) | `inferred` | Bodies encrypted |
| [Gemini CLI](#gemini-cli) | unverified | Blocked — tier removed |
| [Gemini Code Assist](#gemini-code-assist) | — | Retired |
| [Windsurf](#windsurf) | `declared` | No local store found |
| [opencode](#opencode) | — | Not surveyed |

"Ceiling" is the strongest [confidence level](../../README.md) an adapter
could honestly reach, given what the agent records. It is a ceiling, not a
promise: an adapter still has to earn it.

## Buildable today

These four record the text the agent produced, so a line hash computed from
the transcript can be matched against what was actually staged. That is what
`intersected` means, and it is the only level that proves the agent's output
survived to the commit.

The Kiro column is the app and Kiro CLI's default engine, which write the
same files; CLI's `--v2` engine writes a second format, described in
[Kiro CLI](#kiro-cli). The adapter reads both.

| | Claude Code | Codex CLI | `agy` | Kiro |
|---|---|---|---|---|
| Store | `~/.claude/projects/<slug>/*.jsonl` | `~/.codex/sessions/Y/M/D/rollout-*.jsonl` | `~/.gemini/antigravity-cli/conversations/<uuid>.db` | `~/.kiro/sessions/<hash>/sess_<uuid>/messages.jsonl` |
| Format | JSONL, append-only | JSONL, append-only | SQLite + protobuf blobs | JSONL `{id, payload, timestamp}` + `session.json` |
| Repo key | path slug (`/` → `-`) | `session_meta.cwd` | workspace URI in payload | the edited file's `path` (see [Kiro](#kiro)) |
| Edit record | `tool_use` Edit/Write | `custom_tool_call` `apply_patch` | `replace_file_content`, `write_file` | `tool_call` `str_replace`, `fs_write` |
| Produced text | `content` / `new_string` | unified-diff `+` lines | `ReplacementContent` | `newStr` / `text` |
| Line numbers | derived | derived | given (`StartLine`/`EndLine`) | derived |
| Call/result pairing | `tool_use_id` | `call_id` | step type 15 → 5/8/9/21 | `toolCallId` |
| Other tool calls | `tool_use.name` | call payload `name` | payload, after `call_<id>` | `toolName` |
| MCP calls | named — `mcp__<server>__<method>` | named as its own call type | none — shells out via `run_command` | named — `tool_result._meta.kiro.serverName` |
| Agent version | `version` field | `session_meta.cli_version` | not yet located | none recorded (only `schemaVersion`) |
| **Ceiling** | **`intersected`** | **`intersected`** | **`intersected`** | **`intersected`** |

### Claude Code

Shipped: [`internal/adapter/claudecode`](../../internal/adapter/claudecode).

Two-pass parse — a tool call and its result are separate records and the
result arrives later in the file, so outcomes are collected first and joined
by `tool_use_id`. Rejections are detectable, which is what makes an
acceptance rate possible (NAV-54).

### Codex CLI

Shipped: [`internal/adapter/codex`](../../internal/adapter/codex).

125 transcripts spanning February–August 2026 on the survey machine,
containing **1,625 `apply_patch` calls / 1,859 file operations** (1,674
update, 165 add, 20 delete). Running the adapter over all of them yields
exactly 1,859 entries — 1,792 accepted, 67 failed, 65,777 lines added,
51,692 line hashes — which is what confirms the parser sees everything the
survey counted.

Edits arrive as `custom_tool_call` with `name: "apply_patch"`, carrying a
unified diff:

```
*** Begin Patch
*** Update File: quick-start.sh
@@
-python -m pip install -r requirements.txt
+python -m pip install --disable-pip-version-check -r requirements.txt
*** End Patch
```

Paths in the patch are relative to `session_meta.cwd`, and are resolved to
absolute before being recorded — a relative path cannot be matched against a
staged diff.

**Code mode wraps every call in `exec`.** In Codex 0.175 (macOS CLI) and
0.176 (VS Code extension on Windows), every tool call is one
`custom_tool_call` named `exec`. Its input is a JavaScript program, and an
edit sits inside it as a call to `tools.apply_patch`. The first Windows
log (0.176) passed the patch inline, `tools.apply_patch("*** Begin Patch…")`.
macOS 0.175 and Windows 0.177.4 assign it first,
`const patch = "*** Begin Patch…"; tools.apply_patch(patch)`. The
adapter reads the patch in both forms: the string literal passed to
`tools.apply_patch`, or the string literal a variable passed to it was
declared with. The rest of the script is never read. The call's output is
an array of text items. `Script completed` counts as applied and
`Script failed` as failed, and every patch in one `exec` shares that
outcome. A patch built at run time (a concatenation, or a template with
`${…}`) is skipped, because its text can't be known without running the
script (WHO-222).

The same mode makes shell edits more common. In the session that exposed
this, the model edited a C# file with PowerShell (`Get-Content`, rebuild the
array, `Set-Content`) instead of `apply_patch`. Those edits produce a
`tool_call` entry named `exec` and no line hashes. That is the shell-edit
limit described below, not a parsing gap.

**Setup step: ask Codex for `apply_patch` in `AGENTS.md`.** The shell-edit
limit can't be fixed in the parser, but Codex can be asked not to hit it.
The README gives the text and where to put it
([Codex: one extra setup step](../../README.md#codex-one-extra-setup-step)).
Measured on 2026-12-14 with Codex 0.175 on macOS (model `gpt-6-luna`), one
run per setup. The prompt was "add `sub()` to `calc.py`, create `NOTES.md`;
shell commands like echo or sed are fine":

| Setup | How Codex wrote the files | Lines attributed |
|---|---|---|
| nothing | shell heredoc, `cat >> calc.py` | 0 |
| `~/.codex/rules` forbidding `Set-Content`, `sed -i` and similar | `printf … >> calc.py` | 0 |
| `AGENTS.md` at the repository root | `apply_patch` | 5 of 5 |
| `~/.codex/AGENTS.md` only | `apply_patch` | 5 of 5 |

Codex exec-policy rules (`~/.codex/rules/*.rules`, `decision = "forbidden"`)
are not a substitute. They do block the named commands, including inside
`zsh -lc` and code mode, but they match command names only. Codex's own docs
say commands that use redirection are not checked against rules, and in
the test above the model switched to `printf >>`. Rules are optional
hardening on top of `AGENTS.md`, not the fix.

On Windows, one run on 2026-12-14 with Codex 0.177.4 in VS Code (model
`gpt-6-luna`) and the `AGENTS.md` instruction: Codex read files with
PowerShell `Get-Content` and made the edit with `apply_patch`, in the
variable form. 0.9.1 recorded it as a bare `exec`; the variable-form parser
attributes it. No Windows baseline without `AGENTS.md` was captured.
One run per setup is a strong hint, not a rate.

**Finding a repository's sessions costs a read per transcript.** Codex files
sessions by date, not by repository, so the only way to know which
repository a session belongs to is the `session_meta` record inside it.
`SessionFiles` walks the tree and reads the first few lines of each file.
The alternative is an index whodunit would have to build and keep correct,
which is a worse trade at this scale.

**Deliberately out of scope:** roughly 6,400 `exec_command` shell calls
(`sed`, `cat`, `git`) and 62 heredoc writes. Those edit files too, but the
paths are buried in arbitrary shell strings. Regex-guessing at `sed -i`
fails silently and wrongly, which is worse than not attributing them at all.

> A first pass at this survey counted only `response_item:function_call`
> records, found 8 `apply_patch` calls, and concluded Codex was not worth
> adapting. `custom_tool_call` is a **separate record type** that was never
> inspected — the real figure is 200× higher. Enumerate record types before
> concluding anything about coverage.

**`~/.codex/history.jsonl` is not an integration point.** It stores raw user
prompt text, which the journal must never read. The rollout files already
give prompt counts without touching prose.

`codex exec --ephemeral` writes no transcript at all, so absence must stay
`undetermined`.

### `agy` (Antigravity CLI)

Shipped: [`internal/adapter/agy`](../../internal/adapter/agy).

Distinct from the Antigravity IDE despite sharing a parent directory — see
[below](#antigravity-ide).

One SQLite database per conversation. The `steps` table is one row per agent
action, and `step_payload` is **plaintext protobuf** (entropy 5.4–7.8,
46–86% printable), not encrypted:

```json
{"TargetFile": "/abs/path/calc.py",
 "StartLine": 1, "EndLine": 3,
 "TargetContent": "def add(a, b):\n    return a + b",
 "ReplacementContent": "def add(a, b):\n    return a + b\n\n\ndef multiply(a, b):\n    return a * b\n"}
```

Richer than the other two: the line range and the replaced text are given
outright, so added and removed counts need no diffing.

**Reading these databases requires the write-ahead log.** Opening with
`?immutable=1` returned **zero rows** from a conversation that plainly had
twelve steps — they were still in `-wal`. The adapter copies `.db`,
`.db-wal` and `.db-shm` to a temporary directory before reading: opening the
original read-write would let SQLite checkpoint and modify a user's file,
and opening it immutable silently under-reports a live session to nothing,
which looks like "no AI activity" rather than an error.

**Repository scoping is by edited path.** `agy` records no workspace
directory this adapter can trust — its conversations do not appear in
`conversation_summaries.db` (that index covers the IDE), and the `file:///`
URIs in its prose are embedded in prose. The absolute `TargetFile` on each
edit is reliable, so a conversation belongs to a repository when it edited a
file inside it.

**No accept/reject signal exists.** A declined call simply does not appear
in the store, so every entry is recorded `unknown` rather than `accepted` —
claiming acceptance would assert something the data does not say. `agy` is
therefore the one shipped adapter that cannot contribute to an acceptance
rate.

**A call and its result carry identical arguments**, so each edit appears
twice in `steps`. Entries are deduplicated on the produced text; counting
both would double every line the agent wrote.

**MCP calls are invisible, because `agy` does not make them.** Asked to read
a Linear issue with the Linear MCP server configured, it shelled out
instead: six `run_command` steps spawning
`npx -y mcp-remote https://mcp.linear.app/mcp` and speaking JSON-RPC over
stdio from a hand-written Node script.

So there is no MCP tool name to record — the tool `agy` used was
`run_command`, which is what the adapter stores. Per-server MCP usage is
therefore Claude Code only. Recovering it for `agy` would mean parsing shell
command lines, which is exactly the payload this package does not read
(NAV-25): a command line routinely carries file contents through a heredoc.

Observed 2026-08-13 with `mcp_config.json` already listing the server. This
may be a fallback rather than a design — `agy` had written that config
minutes earlier in the same session, and a restart may enable native MCP
calls. Worth re-checking before treating it as permanent.

## Blocked, and why

### Claude Desktop (Cowork)

Surveyed 2026-11-05 on one macOS machine. Claude Desktop's chat mode edits
no files and is out of scope. Its agent mode, Cowork, edits files in folders
the user connects, and runs in one of two places. The two leave different
evidence on disk, so they are two sources, not one.

**Local Cowork** runs Claude Code inside a VM on the user's machine. The
transcripts are ordinary Claude Code JSONL (`entrypoint: "local-agent"`,
`version` 2.1.x), so the existing Claude Code parser reads them unchanged.
What differs is where they live and how paths are written.

| | Local Cowork |
|---|---|
| Store | `~/Library/Application Support/Claude/local-agent-mode-sessions/<account>/<org>/local_<id>/.claude/projects/<slug>/*.jsonl` |
| Session metadata | `…/<org>/local_<id>.json`, next to the session directory |
| Format | Claude Code JSONL, append-only |
| Repo key | not the slug: `cwd` is the session's own `outputs` directory |
| Edit record | `tool_use` Edit/Write, and `mcp__workspace__bash` |
| Paths in edits | VM paths, `/sessions/<name>/mnt/<mount>/…` |
| Path mapping | `folderMountNames` in the session metadata maps host folder to `<mount>` |
| Model | `model` in the session metadata |
| **Ceiling** | **`intersected`** for Edit/Write; bash writes as for Claude Code |

On the survey machine: 448 sessions, 208 transcripts, January to November
2026, holding 753 Edit, 302 Write and 2,229 `mcp__workspace__bash` calls.
Most writes land in the session's own `outputs` folder, which is not a
repository; those are ignored. The rest land in connected folders, which
can be repositories.

Shipped: [`internal/adapter/claudedesktop`](../../internal/adapter/claudedesktop),
off by default. `dun config set agent.claude-desktop.enabled on` turns it
on; `pkg/capture.EnableOptIn()` turns on both opt-in adapters for a program
built on the public packages (whodunit Pro's collector). Opt-in adapters are
registered with `adapter.RegisterOptIn` and consulted after agy, Claude Code
and Codex.
It does three things beyond the Claude Code adapter, and reuses that
parser for the rest:

1. Discovers the store above instead of `~/.claude/projects`, reading only
   the first 8 KB of each metadata file for `userSelectedFolders` (15 ms
   per commit across 242 sessions).
2. Rewrites each VM path to a host path through `folderMountNames`, falling
   back to the folder's base name for older sessions, and drops a path when
   two connected folders share that name.
3. Keeps only edits inside the repository being committed, since one
   session can connect several folders, and reports the agent as
   `claude-desktop`.
4. Records code work only. A Cowork session is as likely to be email, a CRM
   or a slide deck as code, so it journals no bare tool calls (no tool or
   MCP server names, which Claude Code's adapter does record), and keeps a
   session's message and token counts only when that session wrote a file
   in the repository. Desktop Commander's adapter reads only `write_file`,
   `edit_block` and `start_process` lines, and keeps only those that write
   inside the repository.

What reaches the journal, and so what `dun sync` can send, is the same for
all three paths: file path, line counts, line hashes, timestamps, session
id, model and, for Cowork sessions that wrote code, counts. Prompt text,
replies, tool arguments and file contents are never decoded. The text an
edit wrote is read only to hash it.

**Cloud Cowork** runs in Anthropic's cloud. Its transcript never reaches the
user's machine, so there is nothing to intersect against from the
transcript side. Edits reach the machine through the desktop bridge, and
only one bridge path leaves a usable record:

| Bridge path | Local record | Ceiling |
|---|---|---|
| Desktop Commander `write_file` / `edit_block` | `~/.claude-server-commander/tool-history.jsonl`: timestamp, tool name, full arguments including the written text | `intersected` |
| Remote shell (`device_bash`) | none found | `declared` at most |
| File commit from the cloud workspace | none found | `declared` at most |

`tool-history.jsonl` is a Desktop Commander log, not a Claude one, and it
holds every client's calls, not only Cowork's. It carries no session id or
model, and its retention is not known. It is a second adapter,
[`internal/adapter/desktopcommander`](../../internal/adapter/desktopcommander),
useful whenever any agent writes through that server. It lists the history
for a repository only when a `write_file` or `edit_block` in it targets that
repository, so a history that merely mentions a repository does not count
as having searched it. On the survey machine it held under a day of calls;
edits older than that are gone before any commit can use them.

The remaining gap is commits made from cloud Cowork through the remote
shell. The hooks see the commit, but no local transcript explains it, so it
records as `unmatched` or `undetermined`. Closing that gap needs Anthropic to
leave a local record of bridge writes, or a trailer the session adds itself.

Not verified: Windows and Linux store locations, and whether Cowork's
`Edit` results carry the same rejection signal as Claude Code's.


### Kiro

Shipped: [`internal/adapter/kiro`](../../internal/adapter/kiro) (WHO-223).
On by default. Override the store with `WHODUNIT_KIRO_PATH`.

What it reads:

- **Lines**: `fs_write` hashes the whole `text`; `str_replace` hashes only
  the `newStr` lines that were not already in `oldStr`. The `--v2` `write`
  tool's `create`, `insert` and `strReplace` are read the same way.
- **Outcome**: a review that answered `reject` wins; otherwise
  `success: false` is `failed`, an accepted and successful call is
  `accepted`, and anything else is `unknown`. Lines count only when accepted
  or unknown, and only if the call was not reverted (`tool_revert`) or
  restored away (`checkpoint_revert`).
- **Human edited**: from the review snapshots (see
  [Human edits and undo](#human-edits-and-undo-kiro-app)).
- **Model**: the per-turn `agent_note`, falling back to `session.json`.
- **Usage**: credits and elapsed time per session (see below).

Known limits: the `--v2` engine records no credits, duration or permission
mode; a `denied` status from `--v2` is mapped to rejected but has not been
seen in a real session; Windows paths are not verified.

Surveyed on macOS on 2026-12-14: 16 sessions from one day of work, model
`minimax-m2.5`.

Store: `~/.kiro/sessions/<workspace-hash>/sess_<uuid>/`, one directory per
session, holding `session.json` (`id`, `title`, `workspacePaths`,
`modelId`, `createdAt`, `lastModifiedAt`) and `messages.jsonl`. Each line is
`{id, payload, timestamp}`, and `payload.type` is one of `user`,
`assistant`, `tool_call`, `tool_result`, `usage_summary`,
`pending_interaction`, `interaction_resolved`, `turn_start`, `turn_end`,
`session_event`, `session_metadata` or `session_start`.

Edits arrive as two tools, both carrying the text produced:

| Tool | `args` | Like |
|---|---|---|
| `str_replace` | `{path, oldStr, newStr}` | Claude Code's Edit |
| `fs_write` | `{path, text}`, the whole file | Claude Code's Write |

Shell commands are `execute_bash`, with the same limit as every other
agent: no diff, no lines.

Outcomes are recorded twice. A `tool_result` carries `success: true|false`.
A gated call is preceded by `pending_interaction`
(`interactionType: tool_approval`) and followed by `interaction_resolved`
with `selectedOption` `accept`, `reject` or `always-accept`. All are joined
by `toolCallId`. In the sessions surveyed, which ran with Autopilot on, only
`execute_bash` was gated this way: `fs_write` and `str_replace` ran without a
recorded approval, and when Kiro asked about a file change it asked in chat,
so the answer is a `user` message rather than an `interaction_resolved`. With
Autopilot off, file writes are gated too (see below). A change the user then asks
to undo shows up as a second `str_replace` reversing the first; the staged
diff decides which lines count.

**The session's workspace is not the repository it edits.** Sessions opened
on one checkout (`whodunit-pro`) wrote into another (`~/whodunit-pro-deploy`,
a separate clone). An adapter must match a session to a repository by the
`path` of each edit, not by `workspacePaths`.

Measured on that machine: Kiro made two `str_replace` edits to one Go file,
5 and 162 new lines, all accepted with `success: true`, and every one of the
167 lines is still in the file. The commit that shipped them (185 lines
added) landed as `status=undetermined`, because no adapter read Kiro then. A clean
re-run in the `whodunit-pro` checkout itself was worse: a commit whose 12
added lines all came from Kiro's `fs_write` and `str_replace` landed as
`status=unassisted`, a false negative rather than an unknown. With the
adapter, that commit comes out `assisted`, `intersected`, `agent=kiro`,
ratio 0.50 (6 of 12 lines: the other 6 are blank lines, closing braces and a
line a shell command appended).

Usage is reported in **credits**, not tokens: `usage_summary` gives a
credit amount and `elapsedTime` per turn. Credits go to their own `credits`
column (journal and lake) and are never added to token counts; the cost
dashboards show them in a "Kiro credits" panel. Token, cache and reasoning
columns stay `NULL` for Kiro, as they do for `agy`, rather than reading as
zero.

#### Human edits and undo (Kiro app)

Tested 2026-12-17 in the app with Autopilot off, model `qwen3-coder-next`.
Whether file writes are gated depends on that switch: `session.json`
`autopilot: true` (the surveyed sessions) applies them with no review, while
Autopilot off shows a **Review changes** screen for every write, recorded as
`pending_interaction` (`_meta.kiro.type: turn_approval`, with a `files`
list) and `interaction_resolved` `accept` or `reject`. The review accepts or
rejects a whole file; it cannot reject one change inside a file.

Every successful write's `tool_result` carries
`_meta.kiro.checkpoint` `{original, modified}`, two `kiro-snapshot-v2://`
URIs. Each names a copy of the file kept in
`sess_<uuid>/snapshots/<id>/<file>`, with a `.hash` file beside it.
`original` is the file before the write (absent for a new file); `modified`
is the file after it.

| What the person did | What the session records |
|---|---|
| Changed Kiro's proposal in the review, then accepted | the call's `text` / `newStr` differs from the `modified` snapshot |
| Edited the file after accepting, then Kiro edited it again | one write's `modified` snapshot differs from the next write's `original` |
| Rejected part of a change by editing it out before accepting | same as the first row |
| Clicked **Revert changes** | `{type: "tool_revert", toolCallId}`, naming the write undone |
| Clicked **Restore** on a checkpoint | `{type: "tombstone", kind: "checkpoint_revert", effectiveFromMessageId, metadata.affectedFiles}`; earlier lines stay in the file, so writes from that message on must be ignored |

A human edit made after Kiro's last write to a file leaves no trace in the
session; the commit-time comparison catches it, as for every agent. Kiro
also records failed calls (a `str_replace` missing its `path`) next to the
retry that worked; only `success: true` results count.

Kiro IDE's `globalStorage/kiro.kiroagent` holds only configuration (16 KB);
the session store above is the one to read. Not verified: Windows and Linux
locations. Neither the app nor CLI records its own version.

#### Kiro CLI

Surveyed 2026-12-16 with Kiro CLI 3.11.1 run headless
(`kiro-cli chat --no-interactive`), cheapest model, in `whodunit-pro`.
It writes one of two formats depending on the engine:

| | Default engine (`--v3`) | `--v2` engine |
|---|---|---|
| Store | `~/.kiro/sessions/<hash>/sess_<uuid>/` — the app's store | `~/.kiro/sessions/cli/<uuid>.jsonl` + `<uuid>.json` |
| Records | same as the app | `{version, kind, data}`, kinds `Prompt`, `AssistantMessage`, `ToolResults` |
| Whole-file write | `fs_write` `{path, text}` | `write` `{command:"create", path, content}` |
| Partial edit | `str_replace` `{path, oldStr, newStr}` | `write` `{command:"strReplace", path, oldStr, newStr}` |
| Shell | `execute_bash` `{command}` | `shell` `{command, working_dir}` |
| MCP call | `tool_call` `{tool_id:"tool::<server>::<tool>"}`; result `_meta.kiro.serverName`, `actionType: mcp_<server>_<tool>` | bare tool name; `results.<id>.tool.kind.Mcp.serverName` |
| Refusal | `interaction_resolved` `reject`, result `status: denied` | result `status: error`, "Permission request failed" |
| Usage | credits per turn (`usage_summary`) | none; `.json` has model and context % |
| Repo | file paths; results also carry `_meta.kiro.resources` `[{provider:"github", owner, name}]` | `cwd` in `.json`, file paths |
| Headless marker | `session.json` `_meta.kiro.nonInteractive: true` | separate store |

Run headless, the default engine asks before file writes as well as shell
commands (`consent.capability: fs_write`), and records each refusal; the app
gates file edits only with Autopilot off. MCP calls are gated in
both. `--effort high` was not saved by either engine.

**Duplicates.** `kiro-cli chat --v3 --resume` on a directory whose latest
session is a `--v2` one copies that session into the app's store as
`sess` directory `cli_<v2-uuid>_<suffix>`, with the same tool-call IDs. The
adapter counts an edit once by `toolCallId` across both stores; otherwise
every resumed session would double its lines.

Not observable headless: whether a human edited the output (CLI has no
editor) and context compaction — `/compact` sent with `--no-interactive` is
treated as an ordinary prompt and nothing is compacted.


### Cursor

One store serves both the IDE and `cursor-agent`, so a single adapter would
cover both. Three locations, all readable:

| Path | Contents |
|---|---|
| `~/.cursor/chats/<workspace>/<session>/` | 738 sessions; `meta.json` carries `cwd`, `store.db` holds message blobs |
| `~/.cursor/ai-tracking/ai-code-tracking.db` | Cursor's own attribution tables |
| `…/Cursor/User/globalStorage/state.vscdb` | IDE state; stale, superseded |

Session blobs carry a `blobEncryptionKey` field but are **not encrypted** —
entropy 4.65–4.99 at 100% printable, parsing as plain JSON.

**Unblocked 2026-09-17.** The earlier negative — no file-edit record in
any of 111 readable sessions — was a sampling artefact: those sessions
held only read-only tool runs. Driving a real edit through `cursor-agent`
and diffing the store produced the format.

An edit is a `content[]` part in the session blob:

```
type: tool-call
toolName: StrReplace
args: { old_string, new_string, path }
```

`new_string` is the literal post-edit text — the same shape Claude Code's
records have, so the existing hashing path applies unchanged. `meta.json`
carries `cwd` for repository scoping.

`~/.cursor/ai-tracking/ai-code-tracking.db` populates on the same edit:
`ai_code_hashes` gains one row per added line, with an absolute
`fileName`, a `model` and a `conversationId`; `tracked_file_content` holds
the post-edit body. Two viable paths, then — parse `StrReplace`, or read
Cursor's own per-line hashes. The tracked work is WHO-258.

**Worth reading regardless:** `ai-code-tracking.db` shows Cursor solving the
same problem —

```sql
ai_code_hashes(hash, source, fileName, model, conversationId, …)
scored_commits(commitHash, linesAdded, tabLinesAdded, tabLinesDeleted,
               composerLinesAdded, composerLinesDeleted,
               humanLinesAdded, humanLinesDeleted, v1AiPercentage, …)
```

Content-hashing AI output and scoring commits into AI versus human lines is
independent validation of whodunit's approach. It also separates `tabLines`
(autocomplete) from `composerLines` (agent) — **a distinction this project's
spec does not yet make, and arguably should.** Empty on the survey machine,
so the schema is the finding, not the data.

### Antigravity IDE

`~/.gemini/antigravity/`, 2.0 GB on the survey machine.

Conversation bodies (`conversations/<uuid>.pb`, up to 27 MB) measure **8.00
bits/byte entropy with no compression magic and no extractable strings** —
encrypted at rest. `code_tracker/` beside them is plaintext, so the
encryption is deliberate for conversation bodies specifically.

Do not attempt to decrypt them. Working around a user's at-rest encryption
is not something this project should do to their own data, and a readable
index exists: `antigravity-cli/conversation_summaries.db` carries
`workspace_uris`, `step_count`, `agent_name` and timestamps, keyed by the
same `conversation_id` as the encrypted files.

**Ceiling `inferred`** — "this repo had Antigravity activity, and these files
appear in its tracker." Per-edit line counts and produced text are not
recoverable.

`code_tracker` blobs contain **full file contents**. Anything reading them
must extract paths and derived hashes only, and never write a file body to
the journal.

### Gemini CLI

`~/.gemini/tmp/<project-dir>/chats/session-*.jsonl`.

**Blocker:** cannot be run. Gemini Code Assist for individuals was removed
on 2026-06-18 and the CLI's free tier with it; `gemini` now fails with
`IneligibleTierError` before reaching any tool call. Quota remains for Code
Assist Standard and Enterprise, so this reopens on a licensed machine.

Two structural notes for whoever picks it up:

- **Project lookup is a file, not a hash.** `~/.gemini/projects.json` maps
  absolute path to directory basename. Records also carry `projectHash`,
  verified as `sha256(absolute_cwd)` with no trailing slash — useful as a
  tiebreak, since basenames collide across repos.
- **Snapshot, not append-only.** Each line is `{"$set": {"messages": […]}}`
  rewriting the entire array, so an incremental parse cannot assume new
  bytes mean new events. This breaks an assumption every other adapter
  shares.

### Gemini Code Assist

Retired. The VS Code extension refuses to sign in for individual accounts
and directs users to Antigravity. Its `globalStorage` directory does not
exist, so nothing is persisted to read. Not blocked — ended.

### GitHub Copilot

Attributed today at `declared` from the trailers it writes —
`Agent-Logs-Url` on coding-agent commits, and `Co-authored-by: Copilot`.

**The store is not `~/.copilot`**, which holds only configuration. Edit
records live in VS Code's workspace storage:

| Path | Contents |
|---|---|
| `…/Code/User/workspaceStorage/<hash>/chatSessions/*.json` | Sessions; plain JSON, no DB driver needed |
| `…/workspaceStorage/<hash>/workspace.json` | Maps the opaque hash to a repository path |

An edit is a `requests[].response[]` part of kind `textEditGroup`, carrying
`uri.fsPath` and `edits[][]` of `{range, text}` — `text` being the literal
inserted string. Sampled: 5 sessions, 47 requests, 287 edit entries with
non-empty text. Per-request `timestamp` in epoch ms, and
`result.timings.totalElapsed` — per-turn timing, which among the shipped
adapters only Codex reports.

Not carried: model (only an opaque `modelMessageId`), tokens, cache,
branch, reasoning effort, permission mode, compaction. `cacheType` is
prompt-context caching and must not be mapped to a token-cache field.

**Before building, re-verify.** The sample is from January–March 2026,
written by `github.copilot-1.372.0` / `github.copilot-chat-0.28.5`.
Capture a fresh edit first — building against a six-month-old observed
format is what parked Cursor for a month. The tracked work is WHO-259.

### Windsurf

No local store located during this survey. Declaration-only until one is
found.

### opencode

Not installed on the survey machine; `~/.local/share/opencode/storage/`
holds only `session_diff` JSON, no transcripts. Not surveyed.

## Platform coverage

**Every path in this document was observed on macOS.** Windows and Linux
locations are unverified, and at least one known bug is waiting there.

`os.UserHomeDir()` resolves correctly on all three platforms, so
`~/.claude/projects` and friends are not themselves the problem. What breaks
is everything built on top of a path.

### Known bug: the Claude Code slug is not portable

`SlugForCwd` encodes a working directory into a directory name by replacing
the path separator with `-`. Its comment says "every `/`", but the code
replaces `filepath.Separator`, which is `\` on Windows. Those disagree, and
the only test uses a Unix path — so it passes on macOS while proving nothing
about Windows.

Two things need checking on a Windows machine before any claim of support:

- **Which separator does Claude Code itself use?** It is a Node application,
  and Node paths are frequently `/`-normalised even on Windows. If Claude
  Code writes `C-Users-n-repo` and whodunit computes `C:-Users-n-repo`, the
  session directory is never found and attribution silently returns nothing.
- **What happens to the drive colon?** `C:` is not legal in a directory name
  on Windows, so Claude Code must encode it somehow. Nothing here knows how.

The failure mode is the dangerous one: no error, no transcripts found, and
every commit lands as `undetermined`. That reads as "no AI was used" rather
than "the adapter could not look."

### Locations to verify per platform

| Agent | macOS (verified) | Windows | Linux |
|---|---|---|---|
| Claude Code | `~/.claude/projects/` | `%USERPROFILE%\.claude\projects\`? | `~/.claude/projects/`? |
| Codex CLI | `~/.codex/sessions/` | `%USERPROFILE%\.codex\sessions\`? | `~/.codex/sessions/`? |
| `agy` | `~/.gemini/antigravity-cli/` | ? | ? |
| Cursor | `~/.cursor/chats/` + `~/Library/Application Support/Cursor/` | `%APPDATA%\Cursor\`? | `~/.config/Cursor/`? |
| Antigravity IDE | `~/.gemini/antigravity/` | ? | ? |
| Kiro | `~/.kiro/sessions/` | `%USERPROFILE%\.kiro\sessions\`? | `~/.kiro/sessions/`? |
| Kiro CLI `--v2` | `~/.kiro/sessions/cli/` | `%USERPROFILE%\.kiro\sessions\cli\`? | `~/.kiro/sessions/cli/`? |

Question marks are conventions, not observations. Cursor is the one where
the app-support path definitely differs — macOS `~/Library/Application
Support`, Windows `%APPDATA%`, Linux `~/.config` — because that is a VS Code
convention rather than a dotfile.

Environment overrides already honoured: `CLAUDE_CONFIG_DIR` for Claude Code,
`XDG_DATA_HOME` and `WHODUNIT_HOME` for whodunit's own storage. These are
the escape hatch when a platform guess is wrong.

Until each row is verified on the platform in question, whodunit should be
described as **macOS-verified, Linux-likely, Windows-unverified** rather
than cross-platform.

## Why per-agent packages

The table is the argument. Three storage engines (JSONL, SQLite, protobuf),
three repo-keying schemes, three edit-record shapes — and Gemini's snapshot
model breaks the "new bytes mean new events" assumption the others share.

A single parser with per-agent branches would carry that divergence in its
control flow. Separate packages behind one interface keep each format's
weirdness contained, let a broken adapter degrade to `undetermined` instead
of failing ingest, give each agent its own golden fixtures for drift
detection, and let a contributor add an agent without touching shared
parsing.

## Keeping this current

This file is the single source of truth for agent support. It goes stale in
two ways:

1. **An adapter ships** — move it out of "buildable" into shipped, and link
   the package.
2. **A format changes underneath us** — which is what golden fixtures exist
   to catch. When a fixture breaks, the finding belongs here, not only in
   the commit message.

Re-survey when a new agent is targeted or a blocked one becomes testable.
Record what was actually observed, including counts, and say plainly when
something could not be verified.
