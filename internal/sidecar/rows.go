package sidecar

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"time"

	"github.com/navjyotnishant/whodunit/internal/baseline"
	"github.com/navjyotnishant/whodunit/internal/journal"
	"github.com/navjyotnishant/whodunit/internal/report"
	"github.com/navjyotnishant/whodunit/internal/spec"
)

// RepoRow is one row of whodunit_repos.
type RepoRow struct {
	RepoID      string
	Contributor string
	SpecVersion string
	SyncedAt    time.Time
}

// TeamRow is one row of whodunit_teams: a person and the team the config
// puts them in. Canonical address, never an alias.
type TeamRow struct {
	Contributor string
	Team        string
	SyncedAt    time.Time
}

// IdentityRow is one row of whodunit_identities: an alias and the address
// it resolves to.
type IdentityRow struct {
	Alias     string
	Canonical string
	SyncedAt  time.Time
}

// CommitRow is one row of whodunit_commits — the dashboard grain.
type CommitRow struct {
	CommitSHA     string
	RepoID        string
	Contributor   string
	CommittedAt   time.Time
	Status        string
	ChangedBy     string
	Method        string
	Agent         string
	AgentVersion  string
	Purpose       string
	Ratio         *float64 // nil when no line-level evidence existed
	LinesAdded    int
	LinesRemoved  int
	FilesChanged  int
	SpecVersion   string
	SchemaVersion int
	SyncedAt      time.Time
}

// EventRow is one row of whodunit_events — the journal grain.
type EventRow struct {
	// EventID identifies the observation, derived from the fields that
	// make it unique rather than assigned. Re-syncing the same event
	// therefore collides on the primary key instead of duplicating, which
	// is what lets a sync be re-run safely.
	EventID string

	RepoID       string
	Contributor  string
	ObservedAt   time.Time
	Agent        string
	AgentVersion string
	Session      string
	Event        string
	Tool         string
	File         string
	LinesAdded   int
	LinesRemoved int
	HunkHash     string
	SpecVersion  string
	Outcome      string
	SyncedAt     time.Time

	// Observations about the edit rather than part of its identity — they
	// are outside EventID's derivation for the same reason they are
	// outside the journal's UNIQUE constraint, so re-syncing an event
	// after a branch rename updates the row rather than adding a second.
	//
	// All NULLable: agy records no branch at all, and only Claude Code
	// reports whether a human edited the output (NAV-21).
	Model        string
	Branch       string
	MCPServer    string
	UserModified *bool
}

// SessionRow is one row of whodunit_sessions (NAV-55).
type SessionRow struct {
	RepoID        string
	Contributor   string
	Session       string
	Agent         string
	AgentVersion  string
	FirstSeen     time.Time
	LastSeen      time.Time
	UserMessages  int
	AgentMessages int
	ToolCalls     int
	DistinctTools int
	MCPCalls      int
	SyncedAt      time.Time

	// Measured cost, timing and autonomy. Pointers so a nil survives all
	// the way to the database as NULL — an agent that does not report a
	// figure must not be recorded as having measured zero (NAV-21).
	InputTokens        *int64
	OutputTokens       *int64
	CacheReadTokens    *int64
	CacheWriteTokens   *int64
	ReasoningTokens    *int64
	DurationMS         *int64
	TimeToFirstTokenMS *int64

	// Empty means not reported. Converted to NULL at the bind, so an
	// empty string never lands in the column — COALESCE would then treat
	// it as a real value and refuse to let a later sync fill it in.
	Effort         string
	PermissionMode string
	Model          string

	// How many times the session's context was compacted (NAV-106). nil
	// for agy, which does not report it.
	Compactions *int64

	// Kiro credits for the session (WHO-223). nil for every other agent.
	Credits *float64
}

// BaselineRow is one row of whodunit_baselines (NAV-107).
//
// The measured fields are pointers because a snapshot can legitimately
// omit them — a window with no commits has no median diff size and no
// cadence, and a zero would assert those were measured.
type BaselineRow struct {
	RepoID        string
	CapturedAt    time.Time
	WindowDays    int
	HeadSHA       string
	SchemaVersion string

	// NULL on snapshots captured before --since/--until existed.
	WindowSince *time.Time
	WindowUntil *time.Time

	Commits          int
	CommitsPerWeek   *float64
	MedianDiffLines  *int64
	MeanHoursBetween *float64
	Reverts          *int64
	RevertRate       *float64

	SyncedAt time.Time
}

// BaselineRowFrom maps a captured snapshot onto its row.
//
// Returns false when there is no snapshot, so a repository that never
// captured one contributes nothing rather than a row of zeroes — the
// difference between "no baseline" and "a baseline showing no activity".
func BaselineRowFrom(snap *baseline.Snapshot, repoID string, syncedAt time.Time) (BaselineRow, bool) {
	if snap == nil {
		return BaselineRow{}, false
	}
	g := snap.Git
	return BaselineRow{
		RepoID:        repoID,
		CapturedAt:    snap.CapturedAt,
		WindowDays:    snap.WindowDays,
		HeadSHA:       snap.HeadSHA,
		SchemaVersion: snap.SchemaVersion,
		WindowSince:   timep(snap.WindowSince),
		WindowUntil:   timep(snap.WindowUntil),

		Commits:          g.Commits,
		CommitsPerWeek:   f64p(g.CommitsPerWeek),
		MedianDiffLines:  i64p(int64(g.MedianDiffLines)),
		MeanHoursBetween: f64p(g.MeanHoursBetween),
		Reverts:          i64p(int64(g.Reverts)),
		RevertRate:       f64p(g.RevertRate),

		SyncedAt: syncedAt,
	}, true
}

func f64p(v float64) *float64 { return &v }
func i64p(v int64) *int64     { return &v }

// LineRow is one row of whodunit_event_lines.
type LineRow struct {
	RepoID   string
	Hash     uint64
	FirstAt  time.Time
	SyncedAt time.Time
}

// Payload is everything one repository contributes to a sync.
type Payload struct {
	Repo     RepoRow
	Commits  []CommitRow
	Events   []EventRow
	Lines    []LineRow
	Sessions []SessionRow

	// Identities maps every alias onto the person who owns it, so a
	// dashboard filtered to one person includes every address they commit
	// from. Empty when nobody has configured any, which is the common
	// case — and the feature is inert until then.
	Identities []IdentityRow

	// Teams is the config teams map, inverted to one row per person. A
	// non-empty slice replaces the table on publish: config is the source
	// of truth for org metadata, so someone removed from the map is
	// removed from the table rather than lingering under a stale team.
	// Empty means this machine has no map and the table is left alone.
	Teams []TeamRow

	// Baseline is the repository's pre-adoption snapshot, when one was
	// captured. Absent for a repository instrumented without one.
	Baseline *BaselineRow

	// CommitLines are the line hashes each commit added, with file paths.
	// Empty unless sync.commit_lines is on, and an empty slice writes
	// nothing and creates no table (ADR 0008 in whodunit-pro).
	CommitLines []CommitLineRow
}

// CommitRowsFrom maps analysed commits onto the dashboard grain.
//
// A commit with no valid trailer still produces a row, carrying
// status=undetermined. Dropping it would make coverage uncomputable —
// the denominator is every commit, not every commit we happened to
// understand (NAV-21).
func CommitRowsFrom(commits []report.Commit, repoID, contributor string, syncedAt time.Time) []CommitRow {
	rows := make([]CommitRow, 0, len(commits))
	for _, c := range commits {
		row := CommitRow{
			CommitSHA:   c.SHA,
			RepoID:      repoID,
			Contributor: contributor,
			CommittedAt: c.Timestamp,
			// No trailer at all, which means the hooks were not
			// running when this was committed - the commit predates
			// instrumentation, or was made somewhere without it
			// (WHO-211). That is uninstrumented, not undetermined:
			// undetermined would claim we looked and found nothing,
			// when in fact nothing looked.
			//
			// Overwritten below whenever a trailer exists, so this
			// default only ever describes commits that carry none.
			Status:        string(spec.StatusUninstrumented),
			Method:        string(spec.MethodUndetermined),
			Purpose:       string(c.Purpose),
			LinesAdded:    c.LinesAdded,
			LinesRemoved:  c.LinesRemoved,
			FilesChanged:  len(c.Files),
			SchemaVersion: SchemaVersion,
			SyncedAt:      syncedAt,
		}
		if t := c.Trailer; t != nil {
			row.Status = string(t.Status)
			row.Method = string(t.Method)
			row.ChangedBy = string(t.ChangedBy)
			row.Agent = t.Agent
			row.AgentVersion = t.Version
			row.Ratio = t.Ratio
		}
		rows = append(rows, row)
	}
	return rows
}

// EventRowsFrom maps journal entries onto the event grain.
func EventRowsFrom(entries []journal.Entry, repoID, contributor string, syncedAt time.Time) []EventRow {
	rows := make([]EventRow, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, EventRow{
			EventID:      eventID(repoID, e),
			RepoID:       repoID,
			Contributor:  contributor,
			ObservedAt:   e.Timestamp,
			Agent:        e.Agent,
			AgentVersion: e.AgentVersion,
			Session:      e.Session,
			Event:        e.Event,
			Tool:         e.Tool,
			File:         e.File,
			LinesAdded:   e.LinesAdded,
			LinesRemoved: e.LinesRemoved,
			HunkHash:     e.HunkHash,
			SpecVersion:  e.SpecVersion,
			Outcome:      e.Outcome,
			Model:        e.Model,
			Branch:       e.Branch,
			MCPServer:    e.MCPServer,
			UserModified: e.UserModified,
			SyncedAt:     syncedAt,
		})
	}
	return rows
}

// eventID derives an observation's identity from the fields that make it
// unique: the same tuple the table would otherwise have used as a
// composite primary key, hashed so it fits within MySQL's key length limit
// and does not put a file path in an index.
//
// Deriving rather than assigning is what makes sync idempotent — the same
// observation always produces the same id, so re-syncing collides instead
// of duplicating.
func eventID(repoID string, e journal.Entry) string {
	h := sha256.New()
	for _, part := range []string{
		repoID,
		e.Session,
		strconv.FormatInt(e.Timestamp.UnixNano(), 10),
		e.Tool,
		e.File,
		e.HunkHash,
	} {
		h.Write([]byte(part))
		// A separator, so ("ab", "c") and ("a", "bc") cannot collide.
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// SessionRowsFrom maps session activity onto its row type.
func SessionRowsFrom(sessions []journal.Session, repoID, contributor string, syncedAt time.Time) []SessionRow {
	rows := make([]SessionRow, 0, len(sessions))
	for _, s := range sessions {
		rows = append(rows, SessionRow{
			RepoID: repoID, Contributor: contributor,
			Session: s.Session, Agent: s.Agent,
			AgentVersion: s.AgentVersion, FirstSeen: s.FirstSeen, LastSeen: s.LastSeen,
			UserMessages: s.UserMessages, AgentMessages: s.AgentMessages,
			ToolCalls: s.ToolCalls, DistinctTools: s.DistinctTools,
			MCPCalls: s.MCPCalls, SyncedAt: syncedAt,

			InputTokens: s.InputTokens, OutputTokens: s.OutputTokens,
			CacheReadTokens: s.CacheReadTokens, CacheWriteTokens: s.CacheWriteTokens,
			ReasoningTokens: s.ReasoningTokens, DurationMS: s.DurationMS,
			TimeToFirstTokenMS: s.TimeToFirstTokenMS,
			Effort:             s.Effort, PermissionMode: s.PermissionMode, Model: s.Model,
			Compactions: s.Compactions, Credits: s.Credits,
		})
	}
	return rows
}

// LineRowsFrom maps line hashes onto their row type.
//
// firstAt is the sync time rather than the original observation: the local
// agent_lines table keeps a first-seen timestamp, but a set read back for
// sync has lost which hash arrived when. Approximating it would invent
// precision, so the honest value is when it was synced.
func LineRowsFrom(hashes map[uint64]struct{}, repoID string, syncedAt time.Time) []LineRow {
	rows := make([]LineRow, 0, len(hashes))
	for h := range hashes {
		rows = append(rows, LineRow{
			RepoID:   repoID,
			Hash:     h,
			FirstAt:  syncedAt,
			SyncedAt: syncedAt,
		})
	}
	return rows
}

// timep drops a zero time to NULL. A snapshot captured before the window
// bounds existed has no start or end to report, and a zero timestamp would
// render as 1970 on a panel that names the window it compared (NAV-21).
func timep(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// IdentityRowsFrom flattens an alias map onto rows.
//
// resolve is config.ResolveIdentity, passed in rather than reimplemented:
// it already handles chains and cycles, and a second implementation here
// would be a second answer to "who is this" that could drift from the one
// `dun identities` prints.
//
// Chains are flattened at this point on purpose. Writing a -> b and b -> c
// verbatim would make SQL responsible for following the chain, which MySQL
// and SQLite express differently and neither expresses simply. Resolving
// first means every row's canonical is the final answer, and a dashboard
// joins once.
//
// An address that resolves to itself is skipped. It carries no
// information, and the join treats a missing row as "its own identity"
// anyway — writing it would only make the table larger and the absence
// harder to read (NAV-21).
// TeamRowsFrom inverts the config teams map into one row per person.
//
// Members are canonicalised through the identity map so a person's
// second address lands in the same team as their first. A person listed
// under two teams takes the alphabetically first, and the same one on
// every run — a map iteration order must not decide which team someone
// is on. Empty addresses are skipped rather than written as a member with
// no name.
func TeamRowsFrom(teams map[string][]string, resolve func(string) string, syncedAt time.Time) []TeamRow {
	if len(teams) == 0 {
		return nil
	}
	names := make([]string, 0, len(teams))
	for t := range teams {
		names = append(names, t)
	}
	sort.Strings(names)
	byPerson := map[string]string{}
	for _, t := range names {
		if t == "" {
			continue
		}
		for _, m := range teams[t] {
			c := resolve(m)
			if c == "" {
				c = m
			}
			if c == "" {
				continue
			}
			if _, taken := byPerson[c]; !taken {
				byPerson[c] = t
			}
		}
	}
	rows := make([]TeamRow, 0, len(byPerson))
	for c, t := range byPerson {
		rows = append(rows, TeamRow{Contributor: c, Team: t, SyncedAt: syncedAt})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Contributor < rows[j].Contributor })
	return rows
}

func IdentityRowsFrom(aliases map[string]string, resolve func(string) string, syncedAt time.Time) []IdentityRow {
	if len(aliases) == 0 {
		return nil
	}
	rows := make([]IdentityRow, 0, len(aliases))
	for alias := range aliases {
		canonical := resolve(alias)
		if canonical == "" || canonical == alias {
			continue
		}
		rows = append(rows, IdentityRow{Alias: alias, Canonical: canonical, SyncedAt: syncedAt})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Alias < rows[j].Alias })
	return rows
}
