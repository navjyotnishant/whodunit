# Data model: Kiro adapter

## Source records

### App store, and CLI default engine

Each session lives in `~/.kiro/sessions/<hash>/sess_<uuid>/`:

- `session.json`: `id`, `workspacePaths`, `modelId`, `createdAt`,
  `lastModifiedAt`, `autopilot`, `_meta.kiro.nonInteractive`.
- `messages.jsonl`: one `{id, payload, timestamp}` per line.
- `snapshots/<id>/<basename>` plus `snapshots/<id>/.hash`.

| `payload.type` | Fields used | Becomes |
|---|---|---|
| `tool_call` (`fs_write`, `str_replace`) | `toolCallId`, `toolName`, `args.path`, `args.text` / `args.oldStr` / `args.newStr` | candidate edit |
| `tool_call` (other) | `toolCallId`, `toolName`, `args.tool_id` (MCP) | tool-use entry with no lines |
| `tool_result` | `toolCallId`, `success`, `_meta.kiro.checkpoint.{original,modified}`, `_meta.kiro.serverName` | outcome, snapshots, MCP server |
| `pending_interaction` | `toolCallId`, `_meta.kiro.files[].toolCallId` | links a review to its edits |
| `interaction_resolved` | `toolCallId`, `selectedOption` | `accepted` / `rejected` |
| `tool_revert` | `toolCallId` | drops that edit's lines |
| `tombstone` with `kind: checkpoint_revert` | `effectiveFromMessageId` | drops lines of edits from that message on |
| `usage_summary` | `promptTurnSummaries[].usage`, `unit`, `elapsedTime` | credits, duration |
| `agent_note` | "The current model is X" | model per turn |
| `user`, `assistant` | (counts only) | message counts |

### CLI `--v2` store

Each session is `~/.kiro/sessions/cli/<uuid>.jsonl` plus `<uuid>.json`:

- Lines are `{version, kind, data}`, with `kind` one of `Prompt`,
  `AssistantMessage` or `ToolResults`.
- `write` uses `command` `create` (with `content`) or `strReplace` (with
  `oldStr` / `newStr`).
- `shell` has no lines.
- Results are `results.<id>.status`, with MCP calls under
  `results.<id>.tool.kind.Mcp.serverName`.
- `.json` carries the model and `cwd`.

## Internal entities

### KiroEdit

This is parser state and is not persisted.

| Field | Source | Notes |
|---|---|---|
| ToolCallID | `toolCallId` | dedupe key across stores |
| MessageID | line `id` | ordering, and the tombstone cut-off |
| File | `args.path` | absolute; canonicalised |
| Kind | `Write` / `Edit` | |
| Produced | `text` / `newStr` / `content` | hashed, then dropped |
| Success | `tool_result.success` / v2 status | |
| Review | `accept` / `reject` / none | |
| Reverted | `tool_revert` seen | |
| Restored | after a `checkpoint_revert` cut-off | |
| SnapOriginal, SnapModified | checkpoint URIs | resolved to files |

**State transitions**

```text
proposed → (review: rejected) → rejected       [entry, no lines]
proposed → (result: failed)   → failed         [entry, no lines]
proposed → applied → (tool_revert | checkpoint_revert) → undone  [entry, outcome kept, no lines]
proposed → applied            → counted        [entry, lines]
```

## Output: `journal.Entry`, one per tool call

| Field | Value |
|---|---|
| Agent | `kiro` |
| AgentVersion | empty, because Kiro records none |
| Session | `session.json` `id` or v2 uuid |
| Event | `tool_use` |
| Tool | `Write` / `Edit` for edits; the Kiro tool name otherwise |
| File | the canonical path |
| LinesAdded / LinesRemoved | from the hashed lines, and `oldStr` for Edit |
| LineHashes | counted edits only |
| Outcome | `accepted`, `rejected`, `failed` or `unknown` (when there was no review) |
| Model | the turn's model |
| Branch | empty, because Kiro records none |
| MCPServer | `serverName` |
| UserModified | true/false from snapshots (research R5), else nil |

## Output: `journal.Session`, one per session

| Field | Value |
|---|---|
| UserMessages / AgentMessages / ToolCalls / DistinctTools / MCPCalls | counted |
| DurationMS | Σ `elapsedTime` |
| Model | `modelId` |
| PermissionMode | `autopilot` / `supervised` / `headless` |
| **Credits** (new, `*float64`) | Σ credit usage. nil for v2 sessions, which report none |
| InputTokens … ReasoningTokens | nil |
| Effort, Compactions | nil |

## Validation rules

- Skip an edit whose `path` is outside every repository root. It produces no
  entry for that repository.
- An unparseable line is skipped, and the rest of the file is still read.
- An unreadable session yields no entries and no error (agy's precedent).
- When a snapshot `.hash` does not match its content, treat the snapshot as
  missing, which leaves `UserModified` nil.
