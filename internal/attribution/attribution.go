// Package attribution determines the highest-confidence AI-Attribution
// trailer for a commit, by looking up staged changes against the local
// journal.
package attribution

import (
	"strings"
	"time"

	"github.com/navjyotnishant/whodunit/internal/declared"
	"github.com/navjyotnishant/whodunit/internal/journal"
	"github.com/navjyotnishant/whodunit/internal/linehash"
	"github.com/navjyotnishant/whodunit/internal/spec"
)

// LookbackWindow bounds how far back a journal entry can be and still count
// as covering the change about to be committed.
//
// Thirty days rather than the seven it started at. Seven covered a working
// week and lost anything that sat over a holiday or a long-running branch,
// which is exactly the work most likely to be agent-heavy. Measured against a
// synthetic year of data the wider window costs about 26ms per commit — 2% of
// the hook's budget — because the query is indexed and scales linearly.
//
// Exported because journal retention is derived from it: pruning line hashes
// the hook would still have matched turns an intersected commit into an
// observed one, silently. Two constants that must stay in a ratio are one
// constant and a multiplier, or they drift the first time someone changes
// one.
const LookbackWindow = 30 * 24 * time.Hour

// Determine picks a trailer for a commit whose staged files are stagedFiles,
// by checking whether any recent journal entry touched one of those files.
// When stagedHunkHashes is non-empty and at least one journal entry's hash
// appears in it, confidence upgrades from observed (same file touched) to
// intersected (the exact text the agent produced is what got staged) —
// NAV-26/NAV-27's highest-confidence method. Pass a nil/empty map to skip
// hunk matching and always get observed at best (e.g. when git diff isn't
// available). Returns method=undetermined if the journal has no relevant
// coverage — per NAV-21, absence must never be silently upgraded.
// CommitLines carries the staged diff's own line counts, the denominator
// for ratio. Zero values mean "unknown", and ratio is then omitted rather
// than guessed.
type CommitLines struct {
	Added   int
	Removed int
}

// StagedEvidence is what the staged diff itself contributes to a
// determination: the lines it adds, hashed per line, plus its total line
// counts.
type StagedEvidence struct {
	// Lines are the hashes of substantive added lines, in diff order.
	Lines []uint64

	// Commit counts every changed line, the ratio's denominator.
	Commit CommitLines
}

// comparablePath spells a path one way so two producers can be compared.
//
// Separators and drive-letter case only, no filesystem access: this runs per staged file on
// the commit path. The larger differences — /tmp against /private/tmp, and
// Windows' 8.3 short names — are resolved by the callers, which know the
// repository root and can do it once.
func comparablePath(p string) string {
	return linehash.UpperDrive(strings.ReplaceAll(p, `\`, "/"))
}

func Determine(entries []journal.Entry, stagedFiles []string, agentLineHashes map[uint64]struct{}, staged StagedEvidence, now time.Time) spec.Trailer {
	// Keyed on a separator-neutral spelling.
	//
	// The two sides are produced by different code: git yields the staged
	// list, an agent's transcript yields e.File. On Windows those disagree
	// on the separator — "C:\repo\main.go" against "C:/repo/main.go" — and
	// an exact string match then finds nothing, so every commit is stamped
	// undetermined. That reads as "no AI was used" rather than "the two
	// halves spelled the path differently" (NAV-21).
	stagedSet := map[string]bool{}
	for _, f := range stagedFiles {
		stagedSet[comparablePath(f)] = true
	}

	since := now.Add(-LookbackWindow)
	var relevant []journal.Entry
	for _, e := range entries {
		if e.Event != "tool_use" || e.Timestamp.Before(since) {
			continue
		}
		if stagedSet[comparablePath(e.File)] {
			relevant = append(relevant, e)
		}
	}

	if len(relevant) == 0 {
		// No journal entry touched a staged file - but WHY decides which
		// status this is, and the two answers demand opposite responses
		// (WHO-211).
		//
		// Agent lines present means an agent was working, just not on
		// these files: a generated file leaves no tool call naming it,
		// and the honest answer is that nothing here is attributable to
		// it. Nothing present means the tooling was watching and there
		// was no agent at all, which is a positive finding - a human
		// wrote this.
		//
		// The claim only holds because we got this far: entries were
		// read, so the journal was readable. A caller that could not
		// read it stamps Degraded instead and never reaches here, which
		// is what keeps `unassisted` from being asserted on the mere
		// absence of evidence (NAV-21).
		if len(agentLineHashes) > 0 {
			return spec.WithStatus(spec.StatusUnmatched)
		}
		return spec.WithStatus(spec.StatusUnassisted)
	}

	agent, version, session := relevant[0].Agent, relevant[0].AgentVersion, relevant[0].Session

	// The model is taken from the LAST relevant entry, not the first
	// (NAV-117).
	//
	// A commit can contain edits from more than one model — a session that
	// escalated part-way, or two sessions touching the same files — and
	// the three obvious answers fail differently. First-seen describes
	// work that may since have been rewritten. Most-frequent is a mode
	// over a handful of events, which flips on one edit. Last-seen matches
	// how journal.Session already resolves it, and the turn that finished
	// the work is the one worth attributing.
	//
	// Entries arrive in timestamp order (the journal query is ORDER BY ts
	// ASC), so the last relevant entry is the most recent.
	//
	// Left empty when no entry recorded one, so the key is omitted
	// entirely rather than emitted as unknown — an absent measurement must
	// not look like a measured one (NAV-21). agy, Codex and Claude Code
	// all report a model, but a commit attributed by declared or inferred
	// has no entries to read one from.
	var model string
	for i := len(relevant) - 1; i >= 0; i-- {
		if relevant[i].Model != "" {
			model = relevant[i].Model
			break
		}
	}

	// Count staged lines that match a line the agent produced. Distinct
	// hashes only: a file that legitimately repeats a line should not let
	// one agent-written line claim several.
	//
	// This is the intersected signal too. Line-level overlap is what the
	// method was always meant to mean — matching whole tool outputs against
	// whole diff hunks only ever fired when a file was created whole and
	// committed untouched (NAV-52).
	agentLines := Intersect(staged.Lines, agentLineHashes)

	method := spec.MethodObserved
	if agentLines > 0 {
		method = spec.MethodIntersected
	}

	// Observed means the agent's text is not what got staged, and the
	// reason is often knowable (WHO-213). A human revising the output is
	// a different fact from the agent rewriting its own work, and the
	// difference matters to anyone reading how much of the agent's
	// contribution actually survived.
	//
	// Only asked on observed. On intersected the text DID survive, so
	// there is nothing to explain, and on the unattributed statuses there
	// is no agent contribution to have changed.
	var changedBy spec.ChangedBy
	if method == spec.MethodObserved {
		changedBy = whatChangedIt(relevant)
	}

	trailer := spec.Trailer{
		SpecVer:   spec.Version,
		Status:    spec.StatusAssisted,
		Method:    method,
		ChangedBy: changedBy,
		Agent:     agent,
		Version:   version,
		Model:     model,
		Session:   session,
		Extra:     map[string]string{},
	}

	if r, ok := computeRatio(agentLines, staged.Commit.Added, staged.Commit.Removed); ok {
		trailer.Ratio = &r
	}

	return trailer
}

// FromDeclaration builds a trailer from an agent's own claim in the commit
// message.
//
// This is the weakest rung the spec defines, and deliberately so: a trailer
// is the author's own assertion, verified by nothing.
//
// WHO-91 specified `inferred` for this and it is reversed here. `inferred`
// is for evidence surrounding a change that the author did not write -
// something deduced from context. A self-applied trailer is not context; it
// is the author's own claim about their own commit, which is precisely what
// `declared` is reserved for ("weakest - the author declared it, nothing
// verified it", spec/trailer.go). Grading a self-assertion as `inferred`
// would rank it above the rung that exists for exactly this case.
//
// The VS Code 1.118 episode is the argument made concrete: the editor added
// a Copilot co-author line by default and reverted it a month later, in
// part because the line appeared on commits made with Copilot disabled. A
// self-applied label is evidence, and it is the least of it. No ratio, no session
// and no model, because a declaration says an agent was involved and
// nothing about which lines it produced — a zero there would assert it
// contributed nothing (NAV-21).
func FromDeclaration(d *declared.Declaration) spec.Trailer {
	if d == nil {
		// WithStatus, not spec.Undetermined: the latter leaves the version
		// unset, so a commit with nothing staged was stamped v=1 while every
		// other commit says v=2 (WHO-262).
		return spec.WithStatus(spec.StatusUndetermined)
	}
	return spec.Trailer{
		SpecVer: spec.Version,
		Status:  spec.StatusAssisted,
		Method:  spec.MethodDeclared,
		Agent:   d.Agent,
		Extra:   map[string]string{},
	}
}

// Best returns whichever determination rests on stronger evidence.
//
// It exists so the precedence rule is one comparison rather than a branch
// at every site that has to choose. Transcript evidence wins over a
// declaration not because it comes first but because `observed` and
// `intersected` outrank `declared` on the ladder — and if a future producer
// yields something stronger, this needs no edit to prefer it.
//
// Ties keep the first argument, so the caller's ordering decides between
// two determinations of equal strength rather than this function guessing.
func Best(a, b spec.Trailer) spec.Trailer {
	if b.Method.StrongerThan(a.Method) {
		return b
	}
	return a
}

// whatChangedIt reads the journal entries for a signal about why the
// agent's text is not what got staged.
//
// Reports human only when an entry says so outright. The alternative -
// inferring it from the mere absence of a line match - is the same
// absence-as-evidence mistake the rest of this package exists to avoid:
// a formatter, a later agent turn and a human edit all leave no match,
// and only one of them is a person.
//
// The last relevant entry wins, for the same reason the model does: a
// commit can hold several edits to the same file, and what happened to
// the text last is what describes the state that got committed.
func whatChangedIt(entries []journal.Entry) spec.ChangedBy {
	for i := len(entries) - 1; i >= 0; i-- {
		if m := entries[i].UserModified; m != nil {
			if *m {
				return spec.ChangedByHuman
			}
			// Explicitly not modified by a human, yet the text still did
			// not survive - so something else replaced it, and within a
			// single agent's entries that is the agent itself.
			return spec.ChangedByAgent
		}
	}
	// No entry carried the signal. Absent rather than guessed: Codex and
	// agy never report it, and on those agents this is permanent.
	return ""
}

// Intersect counts the distinct staged line hashes that an agent produced.
//
// Distinct, because a file that legitimately repeats a line should not let
// one agent-written line claim several. A count above zero is what makes a
// commit's method intersected. The hashes on both sides must come from the
// same scheme (linehash.Of, or OfKeyed with the same key); mixing them
// matches nothing.
func Intersect(staged []uint64, agent map[uint64]struct{}) int {
	counted := make(map[uint64]bool, len(staged))
	n := 0
	for _, h := range staged {
		if counted[h] {
			continue
		}
		if _, ok := agent[h]; ok {
			counted[h] = true
			n++
		}
	}
	return n
}
