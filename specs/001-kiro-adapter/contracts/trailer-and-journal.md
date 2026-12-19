# Contract: trailer and journal output for Kiro

The adapter adds no new trailer fields and no new journal entry fields; it
fills the existing ones as follows. Consumers include the commit hook,
`dun journal show`, `dun sync` and the lake dashboards.

## Commit trailer (`AI-Attribution`)

| Field | Kiro value |
|---|---|
| `agent` | `kiro` |
| `agent_version` | omitted, because Kiro records none |
| `model` | the model of the matching edit's turn, e.g. `qwen3-coder-next` |
| `session` | the Kiro session ID, shortened like other agents |
| `method` | `intersected` when staged lines match Kiro's hashed text; `observed` when only the file matches |
| `changed_by` | `human` when the matching entry has `UserModified=true` and the method is `observed` |

Examples:

```text
AI-Attribution: v=2; status=assisted; method=intersected; agent=kiro; model=qwen3-coder-next; session=1993af58…; ratio=…; idv=2
AI-Attribution: v=2; status=assisted; method=observed; changed_by=human; agent=kiro; …
```

## `dun journal show` entry

```json
{"ts":"…","agent":"kiro","session":"sess_1993af58-…","event":"tool_use",
 "tool":"Write","file":"/abs/repo/humanedit_h2.go","lines_added":7,
 "outcome":"accepted","model":"qwen3-coder-next","user_modified":true,
 "spec_version":"0.2"}
```

## Outcome values

These use the existing vocabulary in `internal/adapter/claudecode/outcome.go`.
The Kiro adapter declares its own constants with the same strings.

| Value | When |
|---|---|
| `accepted` | review answered `accept`, and the result succeeded |
| `rejected` | review answered `reject` |
| `failed` | `success: false`, or v2 `status: error` |
| `unknown` | succeeded with no recorded review (Autopilot on, or ungated) |

A reverted or restored write keeps its outcome but carries no line hashes.

## Adapter registration

- `Name()` returns `"kiro"`. The adapter is default-on via
  `adapter.Register`, with `adapter.RegisterKeyed("kiro", parseSince)`.
- `Root()` returns `adapter.ResolveRoot("kiro", <home>/.kiro/sessions)`,
  so the existing per-agent path override applies, exactly as for agy.
