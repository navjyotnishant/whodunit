# whodunit

A git trailer standard for AI-attribution provenance, with an optional local
collector that fills it in automatically.

**[Documentation](https://navjyotnishant.github.io/whodunit/)** · Built by
**Navjyot's Lab**

Yes, the name invites the surveillance joke. The suspect is the commit, not
the developer — `whodunit` answers "which agent touched this code," not
"who wrote this line." Nothing here reads prompts, keystrokes, or file
contents. Collection is entirely local; data leaves your machine only if you
configure `dun sync` and run it yourself (see [Privacy](#privacy)).

## The trailer

Every commit gets a plain git trailer:

```
AI-Attribution: v=2; status=assisted; method=intersected; agent=claude-code; agent_version=2.1.228; ratio=0.62; model=claude-opus-5; session=a3f9e21c
```

- **v** — the trailer format version, first so it is read before the
  values it qualifies. It exists because `ratio=0.62` is well-formed under
  any definition of ratio: change the rule and every trailer already
  written silently means something else, with no error to notice. Trailers
  live in commit messages, so that ambiguity would be permanent — a
  migration can rewrite a column, nothing can rewrite pushed history. A
  trailer with no `v` is version 1, permanently, since that is every
  trailer written before the key existed.
- **status** — `assisted` or `undetermined`. Absence of AI involvement is
  never asserted as fact; a commit with no evidence either way is
  `undetermined`, never silently treated as "no AI."
- **method** — how confident the attribution is, lowest to highest:
  `undetermined` → `declared` → `inferred` → `observed` → `intersected`.
  `intersected` means the exact text an agent produced is what ended up
  staged — the strongest evidence available.
- **agent / agent_version** — which tool, which version.
- **ratio** — fraction of the change attributable to the agent.
- **model** — which model produced the work, where the agent reports it.
  Omitted rather than guessed when it does not: a commit attributed by
  `declared` or `inferred` has no session to read one from.
- **session** — an opaque token, not an identity.

The version is bumped only when the *meaning* of a value changes, not when
a key is added. A parser that does not recognise a new key keeps it and
re-emits it unchanged, so additions are backward compatible on their own —
and bumping for them would make the version uninformative about the thing
it exists to signal.

Unknown keys are preserved, not dropped — the grammar is meant to outlive
any one implementation of it.

## Install

macOS and Linux:

```sh
brew tap navjyotnishant/tap
brew install navjyotnishant/tap/dun
```

Windows:

```powershell
scoop bucket add navjyotnishant https://github.com/navjyotnishant/scoop-bucket
scoop install dun
```

Or build from source:

```sh
go install github.com/navjyotnishant/whodunit/cmd/dun@latest
```

Or grab a binary from the [releases page](https://github.com/navjyotnishant/whodunit/releases) —
built with [`scripts/release.sh`](scripts/release.sh), not a third-party
release tool. Verify it against the published `checksums.txt`, then put it
somewhere on your `PATH` **under the name `dun`** (`dun.exe` on Windows).

That last part matters more than it looks. The git hook resolves the binary
by name at commit time:

```sh
DUN="$(command -v dun || echo "<the binary that ran init>")"
```

so a binary that is not on `PATH` as `dun` falls back to wherever it lived
when you ran `dun init` — and once that file moves, every commit is stamped
`undetermined`, silently. Downstream that reads as "no AI was used" rather
than "the tool went missing". `dun init` warns when it detects this, and the
package managers above avoid it entirely.

### Upgrading

```sh
brew update && brew upgrade dun     # macOS, Linux
scoop update dun                    # Windows
```

Only the binary needs upgrading. Hooks resolve `dun` from `PATH` at run
time, so they pick up the new binary for free — and where a hook's own
shape changed, it is repaired on the next `dun` command in that repository.
`dun repos update` does every repository at once if you would rather not
wait. Dashboards are a separate re-import.

`dun` tells you once a day when a newer release exists, on a bare `dun`
only — never from a git hook, because a version check that can hang a
commit is worse than an out-of-date binary.

If `brew upgrade` reports a version you already have while the releases page
shows a newer one, Homebrew has no newer version *in its tap* — run
`brew update` first. Full path, including the dashboards:
[Upgrading](https://navjyotnishant.github.io/whodunit/getting-started/upgrading).

## Use

```sh
cd your-repo
dun init          # installs prepare-commit-msg, commit-msg, pre-push hooks
git commit ...     # trailer gets stamped automatically
dun status         # coverage + method mix for recent commits
dun report         # self-contained HTML report, opens in any browser
```

`dun init` chains to any hook you already have installed — it never
clobbers existing `prepare-commit-msg`, `commit-msg` or `pre-push`
scripts. The `pre-push` hook is what publishes to a configured sync
target; without a target it does nothing.

### Commands

| Command | What it does |
|---|---|
| `dun baseline capture` | Snapshot delivery metrics over a named pre-adoption window — see below |
| `dun init [--repo <path>]` | Install the git hooks into a repository |
| `dun repos list` / `candidates` / `remove` | See what's instrumented, and what isn't |
| `dun status` | Trailer coverage and method mix for recent commits |
| `dun report` | Self-contained local HTML report — coverage, penetration, method mix, purpose distribution, per-commit detail |
| `dun delta` | Velocity and revert-rate comparison, before/after adoption — see below |
| `dun check --base <ref>` | Fail if any commit since `--base` lacks a valid trailer — the CI gate |
| `dun ingest [--since <time>]` | Read local agent session transcripts into the journal |
| `dun daemon run` | Foreground watcher: re-ingests continuously as sessions change |
| `dun journal show` / `dun journal purge` | Inspect or wipe the local journal |
| `dun sync [--dry-run]` | Publish to the configured database — `--dry-run` prints the exact payload first |
| `dun config` / `config set` / `config datalake` | Show or change settings; configure the sync target |
| `dun verify` | Check the install end to end and name what to fix |
| `dun log` | What the hooks did, and every error they swallowed |
| `dun update` | Upgrade through Homebrew, then refresh every repository's hooks |

### Which repositories are instrumented

Instrumentation is per repository and always explicit. `dun init` installs
hooks into one repo and records it; there is no flag to enrol every
repository you have ever used an agent in.

That is deliberate. The set of repos with agent transcripts includes client
work, throwaway experiments, and clones of other people's projects.
Instrumenting a repo means its commits start carrying an AI-attribution
trailer, which is a disclosure decision — it belongs to you, one repo at a
time.

```sh
dun init                      # instrument the current repository
dun init --repo ~/code/other  # instrument another one without cd'ing
dun repos list                # what is instrumented
dun repos candidates          # repos with agent activity and no hooks
dun repos remove              # stop tracking this repo for cross-repo tooling
```

`dun repos candidates` only reports. Nothing enrols a repository except
you running `dun init` in it — which also makes the registry a usable
opt-in list for anything that later works across repositories.

### Capture a baseline first

If you ever want to answer "did this change how we ship?", capture the
period you were working without an agent:

```sh
dun baseline capture --since 2026-01-01 --until 2026-06-30
```

It records commit volume, median diff size, revert rate, commit cadence,
and purpose distribution over that window, as a dated immutable snapshot.

**Name the window explicitly.** A bare `dun baseline capture` prints help
rather than capturing, because the useful default does not exist: a window
ending today stops being pre-adoption the moment hooks are installed, so it
would measure AI-assisted work and record it as the *before*. `--days 90`
still does exactly that, and is correct only before `dun init`.

Because the window is yours to name, **a baseline can be captured after
hooks are already installed** — you are reading history git already has, not
observing the present. What closes permanently is the *chance to pick a
window that has not been touched by an agent*, not the capture itself. Pick
a range that ended before your first assisted commit and the snapshot is as
good as one taken that day.

A snapshot is immutable, so recapturing over the wrong window needs
`--force`, which prints the capture date, window, and commit count of the
one it is about to destroy. The forced capture is stored as a new baseline
rather than replacing the old row, so what was actually compared stays on
record.

PR throughput, cycle time, and change-failure rate can't be read from git,
so they're optional flags you supply from GitHub Insights or your CI
dashboard (`--prs-merged`, `--median-cycle-hours`, `--change-failure-rate`).
Anything you don't pass is omitted from the snapshot rather than recorded
as zero.

### Did it change how we ship?

```sh
dun delta
```

Reports two independent cuts, because either alone misleads:

- **Within-period** — assisted commits vs undetermined commits in the same
  window. Controls for calendar effects, but the two groups are
  self-selected: people reach for an agent on some kinds of work more than
  others.
- **Cross-period** — the baseline window vs a recent one. Shows change over
  time, but attributes *every* difference to adoption. It's a correlation,
  never a cause, and the output says so and lists what else moves the same
  numbers.

Revert rate is always printed next to throughput. A velocity gain that
arrives with more reverts is deferred rework, not speed, and the two
numbers only mean something together.

Thin data is flagged rather than quietly reported: under 20 commits in
either group, a rate moves several points on one or two commits.

### CI

```yaml
- run: dun check --base "origin/${{ github.base_ref }}"
```

Local hooks are advisory — `--no-verify` bypasses them. The CI check is
what makes coverage real; see [`.github/workflows/trailer-check.yml`](.github/workflows/trailer-check.yml)
for the full example.

## How attribution is determined

Eight agents are attributed today. Six have a transcript adapter, each
reading records the agent already writes for its own purposes — whodunit
only reads them. Two of those, Claude Desktop and Desktop Commander, are
off until you opt in. Two more are read from the trailer they write into the
commit themselves, which is the weakest rung the spec has:

| Agent | Source | Reaches |
|---|---|---|
| **Claude Code** | `~/.claude/projects/**/*.jsonl` | `intersected` |
| **Codex** | `~/.codex/sessions/**/*.jsonl` | `intersected` |
| **Antigravity** (`agy`) | its local SQLite store | `intersected` |
| **Kiro** (app and CLI) | `~/.kiro/sessions/` | `intersected` |
| **Claude Desktop** (Cowork, local; opt-in) | `local-agent-mode-sessions/**/*.jsonl` | `intersected` |
| **Desktop Commander** (opt-in) | `~/.claude-server-commander/tool-history.jsonl` | `intersected` |
| **GitHub Copilot** | `Agent-Logs-Url`, `Co-authored-by: Copilot` | `declared` |
| **Cursor** | `Made-with: Cursor` | `declared` |

At commit time, `dun` checks which staged files were touched by a recent
session and, if the exact text matches, upgrades confidence to
`intersected`.

### Codex: one extra setup step

whodunit can attribute a Codex edit only when Codex makes it with its
`apply_patch` tool. Recent Codex versions often write files with shell
commands instead (`cat >> file`, `printf > file`, PowerShell `Set-Content`),
and those edits leave no line-level record. They show up in `dun sync` as
agent events with `line hashes 0`.

Tell Codex to use `apply_patch` by adding this to an `AGENTS.md`:

```md
# Editing files

Always create and edit files with the apply_patch tool. Never write
files through shell commands: no Set-Content, Add-Content, Out-File,
New-Item, `>` or `>>` redirection, sed -i or perl -i.
```

Put it in one of two places:

| Where | Covers |
|---|---|
| `AGENTS.md` at the repository root, committed | everyone who runs Codex in that repository |
| `~/.codex/AGENTS.md` (Windows: `%USERPROFILE%\.codex\AGENTS.md`) | you, in every repository |

If `AGENTS.md` already exists, add the section to it. Codex reads both files
and combines them. If you set `CODEX_HOME`, the personal file is
`$CODEX_HOME/AGENTS.md`. Details and test results are in
[docs/adapters/agent-support.md](docs/adapters/agent-support.md#codex-cli).

### Claude Desktop (Cowork)

Claude Desktop's agent mode, Cowork, runs in one of two places, and
whodunit reaches each differently. Both adapters are **off by default**,
because these stores also hold work that is not code. Turn them on with:

```sh
dun config set agent.claude-desktop.enabled on
dun config set agent.desktop-commander.enabled on
```

`dun config agents` shows each as `off` until then. whodunit Pro turns both
on for enrolled machines.

- **Local Cowork** runs Claude Code in a VM on your machine. Its
  transcripts sit under Claude Desktop's data directory
  (`~/Library/Application Support/Claude/local-agent-mode-sessions` on
  macOS) with paths written as the VM sees them. The `claude-desktop`
  adapter reads the sessions that had this repository connected as a
  folder, maps each path back to your machine, and keeps only edits inside
  this repository. Write and Edit reach `intersected`.
- **Cloud Cowork** runs in Anthropic's cloud and leaves no transcript
  here. When it edits your files through the Desktop Commander MCP server,
  that server's history (`~/.claude-server-commander/tool-history.jsonl`)
  records the text written, and the `desktop-commander` adapter reads it.
  Edits made through Cowork's own remote shell leave no local record and
  cannot be attributed. Desktop Commander keeps under a day of history, so
  run `dun daemon` (or commit soon after) for these edits to be caught.

Cowork is used for much more than code. Only code work is recorded: file
writes inside this repository. No other tool calls are journaled, not even
by name, and a session's message and token counts are kept only if it
wrote a file here. Plain Claude Desktop chat writes no transcript and is
never read.

Either location can be overridden with `WHODUNIT_CLAUDE_DESKTOP_PATH` and
`WHODUNIT_DESKTOP_COMMANDER_PATH`, or with `dun config`, like every other
agent. Windows locations are not yet verified.

What each agent records differs, and whodunit does not paper over it. Only
Codex reports per-turn timing; Claude Code and Kiro report whether a human
edited the agent's output; Antigravity reports no token usage at all, and
Kiro reports credits instead of tokens, kept in their own column. A
field an agent does not report is stored as absent rather than zero,
because a zero on a cost panel reads as "this agent is free."

Attribution is matched by content hash, never by commit sha — a commit
doesn't exist yet when the observation is recorded, and may later be
amended, rebased, or squashed. Hashing what changed, not where it landed,
keeps attribution correct across all three.

A declaration is graded lowest because nothing verified it — VS Code
shipped `Co-authored-by: Copilot` as a default in 2026 and reverted it
after the line appeared on commits made with Copilot switched off. Where
an agent both declares itself and writes a transcript, the transcript's
finding wins.

**Cursor and Copilot can both reach `intersected`.** Each records the
lines it wrote to a local store whodunit can read; the adapters are not
written yet. Windsurf stays declaration-only — no local store has been
located for it. The adapter interface is open for a community
contribution.

## Compared with vendor usage APIs

If you have an enterprise plan, Anthropic, GitHub, and AWS all expose usage
APIs, and Apache DevLake has plugins for them. They answer a different
question from this tool, and the difference is worth understanding before
choosing either — see [docs/comparison.md](docs/comparison.md).

In short: a vendor API sees **everyone with a seat**, without anyone
installing anything — that coverage is the real difference. whodunit
tells you **which code came from an agent** — attribution attached to specific
commits and lines, work that never shipped, purpose classification, and
before-and-after delivery comparison.

whodunit also needs no enterprise plan, no organization, and no admin token.
It reads local files and git.

## Privacy

- **Collection makes no network calls.** The hooks, the daemon, and
  `dun ingest` read git and local transcripts and write a local SQLite
  journal. Nothing contacts the network.
- **One command sends data, and only when you configure it.** `dun sync`
  pushes to a database you configure with `dun config datalake`, or pass
  with `--to`. It is never run for you and does nothing until a target
  is set. `dun sync
  --dry-run` prints exactly what would be sent, and every run prints a
  summary before sending. See [What `dun sync` sends](#what-dun-sync-sends).
- No prompt text, file *contents*, hostnames, or remote URLs are ever
  recorded — the journal schema has no field that could hold them.
- **Only code work is read from general-purpose agents, and only if you
  opt in.** Claude Desktop (Cowork) and Desktop Commander are also used for
  email, documents and other tools. They are off by default; once turned
  on, only file writes inside the repository are recorded. See [Claude Desktop (Cowork)](#claude-desktop-cowork).
- **File paths and a contributor identity are recorded.** The journal
  stores which files an agent edited, and `repo_metadata` stores the git
  committer email for the repository. Both stay local until you sync.
- Everything is stored outside your repositories, under `~/.whodunit`:
  the journal (`journal.db`), baseline snapshots (`baselines/`), and
  config. Nothing is ever committed or pushed to git.
- `dun journal show` prints exactly what's been recorded, in full.
  `dun journal purge` deletes it — only for the current repository, even
  though the store is shared.

### What `dun sync` sends

Collection is local. `dun sync --to <database-url>` is the one command that
transmits anything, and it sends only what is listed here — six tables,
enumerated in full so there is no need to take this on trust:

| Table | Contents |
|---|---|
| `whodunit_repos` | Repository id, **contributor email**, spec version |
| `whodunit_commits` | Commit SHA, timestamp, status, method, agent, version, purpose, ratio, line and file counts |
| `whodunit_events` | Per-edit: timestamp, agent, session, tool, **file path**, lines added/removed, hunk hash, outcome, model, branch, MCP server, whether a human edited the output |
| `whodunit_sessions` | Per-session counts: messages, tool calls, distinct tools, MCP calls, start and end — plus token use, model, reasoning effort, permission mode and compactions where the agent reports them |
| `whodunit_event_lines` | Line hashes and first-seen timestamps |
| `whodunit_baselines` | The pre-adoption snapshot: commit counts, median diff size, revert rate, cadence |

One more table is sent only if you turn it on with
`dun config set sync.commit_lines on`. It is never created otherwise:

| Table | Contents |
|---|---|
| `whodunit_commit_lines` | Per commit: the hash of each line it added and that line's **file path** |

Joined with `whodunit_event_lines`, it shows which committed lines, in which
files, an agent wrote, rather than only the commit's ratio. The cost is a
file path for every committed line, so it stays off unless you choose it.

The repository id is the root commit SHA — stable across clones, and it
identifies the repository without revealing its name or remote. A
repository instrumented from 0.6.2 on, or switched with
`dun init --distinct`, uses a hash of the root commit and its normalised
`origin` URL instead, so projects created from a template that copies its
history (GitLab's "Create from template") stay apart. Only the hash is sent,
never the URL.

**The two identifying fields are the contributor email and the file paths.**
An email is required for a shared database to attribute anything to anyone,
and it is the same address already in every commit you author. File paths
reveal what someone worked on, not merely how much. Neither leaves your
machine until you run `dun sync` against a target you chose.

What is *not* sent: prompt text, message content, file contents, and the
lines themselves. Line hashes are one-way — they confirm a line an agent
produced is the line that shipped, and cannot reconstruct it.

Run `dun sync --dry-run` to print the exact payload before any target is
contacted.

### Where data lives

| Path | What |
|---|---|
| `~/.whodunit/config.json` | Global settings (retention, backups, sync target, version check) |
| `~/.whodunit/repos.json` | Which repositories you instrumented with `dun init` |
| `~/.whodunit/data/journal.db` | Observations, one row per agent edit, scoped by repository |
| `~/.whodunit/baselines/<repo>.json` | Pre-adoption snapshots (`dun baseline capture`) |

Everything is owner-only (`0700` directories, `0600` files) and repaired on
open if it was ever created more permissively — the journal records which
files you edited and when, which is nobody else's business on a shared
machine.

Baselines sit apart from `data/` because they are the one thing here that
is *not* regenerable: `dun ingest` can rebuild the journal at any time, but
a pre-adoption window closes permanently.

The journal is one shared database rather than a file per repository, and
rows carry a `repo_id` column. That identifier is the repository's **root
commit SHA** — stable across clones, machines, and directory moves, and
revealing nothing on its own. A filesystem path would break as soon as the
repo moved; a remote URL would record the org and repo name, which this
tool never stores.

Scoping by column rather than by file also means the eventual move to a
shared Postgres or Mongo backend is a driver change, not a redesign: a
server has one table for everything either way.

## Dashboards

`dun sync` publishes into [Apache DevLake](https://devlake.apache.org)'s
database as six `whodunit_`-prefixed tables — never into DevLake's own
domain tables — and seven Grafana dashboards read them: adoption, cost and
efficiency, the productivity funnel, delivery impact, and an executive
summary.

```sh
deploy/devlake/setup-datalake.sh    # DevLake + Grafana, via docker compose
deploy/devlake/import-dashboards.sh # the dashboards
dun config datalake                 # point dun at it
dun sync                            # publish
```

Every panel carries a description saying what it measures and how to read
it, and a panel an agent cannot fill says so rather than rendering zero.
See [`deploy/devlake/README.md`](deploy/devlake/README.md).

## Status

Early, and honest about which parts are load-bearing. The trailer spec and
the local loop — hooks, journal, CI check, report — work end to end and are
dogfooded on this repository's own history, which is where most of the bugs
in it were found.

Not built yet: an OS-level background service (today's `dun daemon run` is
foreground-only), adapters beyond the six above, and any hosted or
aggregated reporting.

**What this tool does not claim.** It measures cost and attribution, not
productivity. Assisted and unassisted commits are self-selected — people
reach for an agent on some kinds of work and not others — so a throughput
difference between them may be measuring which work was chosen. `dun delta`
reports both cuts and names that limit rather than resolving it into a
percentage.

## Licence

[Apache-2.0](LICENSE).

The trailer grammar is covered by the same licence, which is deliberate: a
format described as a standard has to be one anybody can implement,
including in a tool that has nothing to do with this one.
