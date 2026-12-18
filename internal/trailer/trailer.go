// Author: Navjyot Nishant
// Created: 2026-11-04
// Last updated: 2026-11-04
// Description: The commit-time attribution step: deciding the AI-Attribution
// trailer and stamping it into the commit message. Moved from cmd/dun/hook.go
// unchanged so the whodunit Pro collector runs the same code (spec 002 T001,
// ADR 0008); dun calls it through cmd/dun with the same behaviour as before.

package trailer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/navjyotnishant/whodunit/internal/adapter"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/agy"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/claudecode"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/claudedesktop"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/codex"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/desktopcommander"
	_ "github.com/navjyotnishant/whodunit/internal/adapter/kiro"
	"github.com/navjyotnishant/whodunit/internal/attribution"
	"github.com/navjyotnishant/whodunit/internal/config"
	"github.com/navjyotnishant/whodunit/internal/declared"
	"github.com/navjyotnishant/whodunit/internal/gitexec"
	"github.com/navjyotnishant/whodunit/internal/hooklog"
	"github.com/navjyotnishant/whodunit/internal/journal"
	"github.com/navjyotnishant/whodunit/internal/replaylog"
	"github.com/navjyotnishant/whodunit/internal/repoid"
	"github.com/navjyotnishant/whodunit/internal/spec"
)

// Env is what the attribution step needs from whoever runs it. Every field
// is optional; nil gives the behaviour dun has always had for that part,
// except Ingest, Log and Record, which do nothing when nil.
type Env struct {
	// Now is the clock. nil means time.Now.
	Now func() time.Time

	// Log receives the step's diagnostics (dun writes them to its hook log).
	Log func(level hooklog.Level, event, detail string)

	// Ingest brings agent transcripts into the journal before the decision,
	// so the journal's line-hash lookup sees them. dun passes its ingest.
	Ingest func(since time.Time) error

	// AgentLineHashes returns this repository's recorded agent line hashes.
	// nil reads them from the journal in config.DataDir.
	AgentLineHashes func(since time.Time) map[uint64]struct{}

	// StagedFiles lists the staged files. nil runs git (StagedFiles).
	StagedFiles func() ([]string, error)

	// RepoID identifies the repository. nil uses repoid.ForCurrentRepo.
	RepoID func() (string, error)

	// Record keeps a failed determination for a later replay (WHO-212).
	Record func(replaylog.Entry)
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) log(level hooklog.Level, event, detail string) {
	if e.Log != nil {
		e.Log(level, event, detail)
	}
}

func (e Env) stagedFiles() ([]string, error) {
	if e.StagedFiles != nil {
		return e.StagedFiles()
	}
	return StagedFiles()
}

func (e Env) repoID() (string, error) {
	if e.RepoID != nil {
		return e.RepoID()
	}
	return repoid.ForCurrentRepo()
}

func (e Env) agentLineHashes(since time.Time) map[uint64]struct{} {
	if e.AgentLineHashes != nil {
		return e.AgentLineHashes(since)
	}
	return defaultAgentLineHashes(since, e.repoID)
}

// gitBin is git resolved to an absolute path once, rather than a bare name
// looked up through PATH on every call (as in internal/repoid).
var gitBin = func() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	return "git"
}()

// lookbackDays is the attribution window in days, for the log message.
var lookbackDays = int(attribution.LookbackWindow / (24 * time.Hour))

// noTranscriptDirWarn is logged when no agent's transcript directory exists,
// so `undetermined` carries a reason someone can act on rather than looking
// like the tool simply had nothing to say (WHO-236). One string, two call
// sites — the wording is what a user reads, so it must not drift.
const noTranscriptDirWarn = "no agent transcript directory exists for this " +
	"repository — cannot tell whether an agent was used; run `dun verify` to " +
	"check where each agent's transcripts are expected"

// PrepareCommitMsg stamps an AI-Attribution trailer into the commit message
// file. Per spec: must never block or fail the commit — on any error, stamp
// undetermined and exit 0.
func PrepareCommitMsg(args []string, env Env) error {
	if len(args) == 0 {
		return nil
	}
	msgFile := args[0]

	// The message is read as well as written: an agent that leaves no
	// local transcript may still have declared itself in a trailer of its
	// own, and that is the only evidence such a commit carries.
	existing, _ := os.ReadFile(msgFile)

	// A message that already carries a trailer is a message git pre-filled
	// from an earlier commit: --amend, -c/-C, a rebase squash. Appending a
	// second one made commit-msg reject the commit, so an amend was
	// impossible on any instrumented repository (WHO-261).
	//
	// Kept rather than recomputed. On an amend the index is compared with
	// the commit being amended, so a recomputation sees only the newly
	// staged change and would replace real evidence with undetermined. The
	// one case that is recomputed is a message reused from a different
	// commit: its trailer describes that commit's change, not this one.
	msg := string(existing)
	if trailers := Lines(msg); len(trailers) > 0 {
		if !reusesOtherCommit(args[1:]) {
			return keepStrongestTrailer(msgFile, msg, trailers)
		}
		msg = stripTrailers(msg)
		if err := os.WriteFile(msgFile, []byte(msg), 0o644); err != nil {
			return nil // never fail the commit over a stamping error
		}
	}

	trailer := Determine(msg, env)

	// Mark commits made under the origin id scheme. Teammates' dun finds the
	// marker in history and switches with them, so a team moves when one
	// person opts in rather than when all of them remember to (WHO-263).
	if r, err := repoid.Resolve(""); err == nil && r.Scheme == repoid.SchemeOrigin {
		if trailer.Extra == nil {
			trailer.Extra = map[string]string{}
		}
		trailer.Extra[repoid.MarkerKey] = repoid.MarkerValue
	}

	f, err := os.OpenFile(msgFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil // never fail the commit over a stamping error
	}
	defer f.Close()
	fmt.Fprintf(f, "\n%s\n", trailer.Format())
	return nil
}

// Lines returns the value of every AI-Attribution line in a commit
// message. The same rule commit-msg counts with, so the two hooks cannot
// disagree about what is a trailer.
func Lines(msg string) []string {
	prefix := spec.TrailerKey + ":"
	var values []string
	for _, line := range strings.Split(msg, "\n") {
		if strings.HasPrefix(line, prefix) {
			values = append(values, strings.TrimSpace(line[len(prefix):]))
		}
	}
	return values
}

// stripTrailers removes every AI-Attribution line from a commit message.
func stripTrailers(msg string) string {
	prefix := spec.TrailerKey + ":"
	var kept []string
	for _, line := range strings.Split(msg, "\n") {
		if !strings.HasPrefix(line, prefix) {
			kept = append(kept, line)
		}
	}
	return strings.TrimRight(strings.Join(kept, "\n"), "\n") + "\n"
}

// reusesOtherCommit reports whether git pre-filled the message from a
// commit other than the one being amended (`git commit -c/-C <other>`).
//
// git passes "commit <name>" for --amend and for -c/-C alike. For --amend
// the name is always the literal string "HEAD"; for -c/-C it is whatever
// the user typed (verified: `-C HEAD~1` arrives as "HEAD~1", `-C <sha>` as
// the sha). So the string alone separates them and nothing needs resolving.
// `-C HEAD` is indistinguishable from an amend and keeps the trailer, the
// outcome that never loses evidence.
func reusesOtherCommit(args []string) bool {
	return len(args) >= 2 && args[0] == "commit" && args[1] != "HEAD"
}

// keepStrongestTrailer leaves a single trailer in the message. One is left
// exactly as written. Several (a rebase squash joins the messages of the
// commits it combines) collapse to the one resting on the strongest
// evidence. If none parses, the message is left alone and commit-msg
// reports it, which is the existing behaviour for a malformed trailer.
func keepStrongestTrailer(msgFile, msg string, values []string) error {
	if len(values) == 1 {
		return nil
	}
	var best spec.Trailer
	found := false
	for _, v := range values {
		t, err := spec.Parse(v)
		if err != nil {
			continue
		}
		if !found {
			best, found = t, true
			continue
		}
		best = attribution.Best(best, t)
	}
	if !found {
		return nil
	}
	out := stripTrailers(msg) + "\n" + best.Format() + "\n"
	_ = os.WriteFile(msgFile, []byte(out), 0o644) // never fail the commit
	return nil
}

// Determine picks the highest-confidence method available by checking
// staged files against the Claude Code session transcript for this repo.
// Any failure along the way (git not available, no transcript found, no
// coverage) degrades to undetermined rather than guessing (NAV-21).
func Determine(message string, env Env) spec.Trailer {
	now := env.now()

	// Read first so it survives every early return below. A repository
	// with no transcript, no staged files or no journal still has whatever
	// the agent wrote into the message, and losing that to an early exit
	// would report undetermined on a commit that plainly said otherwise.
	fromDeclaration := attribution.FromDeclaration(declared.Parse(message))

	staged, err := env.stagedFiles()
	if err != nil {
		env.log(hooklog.LevelWarn, "determine",
			"cannot list staged files: "+err.Error())
		return fromDeclaration
	}
	if len(staged) == 0 {
		env.log(hooklog.LevelInfo, "determine",
			"no staged files")
		return fromDeclaration
	}

	cwd, err := os.Getwd()
	if err != nil {
		env.log(hooklog.LevelWarn, "determine",
			"cannot resolve the working directory: "+err.Error())
		return fromDeclaration
	}
	// Journal entries carry absolute paths; git gives repo-relative ones.
	//
	// Resolved once, not per file: the journal records the directory the
	// agent resolved to, and os.Getwd returns whatever the shell was in.
	// One location can have several names — /tmp against /private/tmp, and
	// on Windows the 8.3 short form C:\Users\RUNNER~1\… against the long
	// one — and these paths are compared as exact strings, so two spellings
	// mean nothing matches and the commit is stamped undetermined.
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = resolved
	}
	for i, f := range staged {
		staged[i] = filepath.Join(cwd, f)
	}
	// The same window attribution.Determine applies, not a second copy of
	// the number. These two have always had to agree and nothing enforced
	// it.
	since := now.Add(-attribution.LookbackWindow)

	// Record what the agents did before deciding what to stamp.
	//
	// Commit time is when the evidence is needed, so it is also when it is
	// written — no background daemon, and no `dun ingest` a user has to
	// remember. Without this the journal stays empty on a normal install,
	// and the line-hash lookup below finds nothing, capping every commit at
	// observed no matter how much the agent actually wrote.
	//
	// Failure here is deliberately ignored: a full journal makes the
	// attribution better, an empty one makes it weaker, and neither is a
	// reason to fail someone's commit.
	// A config that will not parse discards every agent path override and
	// falls back to the built-in defaults. That is the right fallback, but
	// it is invisible: attribution simply stops finding transcripts, every
	// commit is stamped undetermined, and it reads as "no AI was used".
	//
	// Said out loud here because this is the path that never loads the
	// config directly and so never had anywhere to report it.
	if err := adapter.ConfigError(); err != nil {
		env.log(hooklog.LevelWarn, "config",
			"config.json could not be read, so any agent paths it sets are "+
				"being ignored: "+err.Error())
	}

	if env.Ingest != nil {
		if err := env.Ingest(since); err != nil {
			env.log(hooklog.LevelWarn, "ingest", err.Error())
		}
	}

	// Whether at least one agent's transcript location actually EXISTS,
	// which is a different question from whether it held anything
	// (WHO-236).
	//
	// SessionFiles cannot answer it: an absent directory and a
	// present-but-empty one both yield no files and no error. That
	// conflation is what let `unassisted` — a positive claim that no AI was
	// involved — be stamped on a repository the tooling never looked at,
	// because the path it derived did not exist.
	//
	// Note the two shapes of SessionDir, which is why this is not simply
	// "the directory exists". Claude Code encodes the repository path into
	// the directory name, so its absence means THIS repository was never
	// looked at. agy and codex return one global transcript root and filter
	// by cwd inside it, so their root existing means the agent is installed
	// and was searched — for every repository, including this one.
	//
	// Treating a global root as proof we looked at this repository would be
	// wrong in the same direction as the bug: any machine with codex
	// installed would keep claiming `unassisted` while Claude Code's path
	// was broken. So a per-repository directory has to exist, or a global
	// root has to have yielded at least one session file.
	looked := false

	var entries []journal.Entry
	for _, ad := range adapter.All() {
		perRepo := ad.SessionDir(cwd)

		sessionPaths, err := ad.SessionFiles(cwd)
		if err != nil {
			// An agent we cannot look at is not evidence of absence — but
			// it is the difference between "no AI was used" and "we could
			// not tell", which is the whole of NAV-21.
			env.log(hooklog.LevelWarn, "determine",
				"cannot list "+ad.Name()+" sessions: "+err.Error())
			continue
		}
		// Any session file at all means this agent's store was real and
		// searchable. Otherwise fall back to whether a per-repository
		// directory exists — which only Claude Code has, and whose absence
		// is precisely the "we never looked here" case.
		if len(sessionPaths) > 0 {
			looked = true
		} else if perRepo != "" && perRepo != ad.Root() {
			// A SessionDir that differs from the agent's Root is
			// per-repository — the repo path is encoded in it — so its
			// existence is a statement about THIS repository. A SessionDir
			// equal to Root is the global store, and its existence says
			// only that the agent is installed.
			if info, statErr := os.Stat(perRepo); statErr == nil && info.IsDir() {
				looked = true
			}
		}

		for _, p := range sessionPaths {
			parsed, err := ad.ParseSince(p, since)
			if err != nil {
				env.log(hooklog.LevelWarn, "determine",
					"unreadable "+ad.Name()+" transcript "+filepath.Base(p)+": "+err.Error())
				continue // one bad transcript doesn't block the whole determination
			}
			entries = append(entries, parsed...)
		}
	}
	if len(entries) == 0 {
		env.log(hooklog.LevelInfo, "determine",
			fmt.Sprintf("no agent activity found in the last %d days", lookbackDays))
		// No transcript from any agent. Whether that is evidence depends
		// entirely on whether we looked anywhere real (WHO-211, WHO-236).
		//
		// At least one transcript directory existed: the tooling was
		// watching and there was nothing to see, so a human wrote this.
		// The adapters were also readable — the warns above fire when they
		// are not — which is the other half of the claim.
		//
		// No directory existed at all: we did not observe an absence of
		// agent activity, we failed to observe anything. Those are
		// different findings and only the first is evidence (NAV-21).
		// Stamping `unassisted` here asserts no AI was involved on a
		// commit an agent may have written end to end, which is exactly
		// what a wrong path encoding produced.
		//
		// Only when nothing declared itself either. A declaration is
		// evidence an agent was involved, and it outranks this.
		if fromDeclaration.Status == spec.StatusUndetermined {
			if !looked {
				env.log(hooklog.LevelWarn, "determine", noTranscriptDirWarn)
				return spec.WithStatus(spec.StatusUndetermined)
			}
			return spec.WithStatus(spec.StatusUnassisted)
		}
		return fromDeclaration
	}

	// Line hashes come from two places, and both matter.
	//
	// The journal accumulates across sessions and deduplicates, so a line
	// written weeks ago in a transcript since deleted still matches. The
	// entries just parsed carry hashes the journal may not have yet — a
	// session still being written, or a first commit on a machine where
	// the ingest above failed.
	//
	// Reading only the journal was the original bug: the hook held the
	// hashes it needed and queried an empty database instead.
	agentLines := env.agentLineHashes(since)
	if agentLines == nil {
		agentLines = map[uint64]struct{}{}
	}
	for _, e := range entries {
		for _, h := range e.LineHashes {
			agentLines[h] = struct{}{}
		}
	}

	lines, _ := attribution.StagedLines()
	added, removed, _ := attribution.StagedLineCounts()

	determined := attribution.Determine(entries, staged, agentLines,
		attribution.StagedEvidence{
			Lines:  lines,
			Commit: attribution.CommitLines{Added: added, Removed: removed},
		}, now)

	// `unassisted` is a positive claim that no AI was involved, and it is
	// only honest if we looked somewhere real (WHO-236).
	//
	// Determine cannot make this call itself: it is a pure function of the
	// evidence handed to it, and "no journal entry touched a staged file"
	// looks identical whether the transcript directory was empty or absent.
	// The hook is the only place that knows which, so it is the place that
	// downgrades the claim.
	//
	// Downgraded to undetermined, not unmatched: unmatched says an agent
	// was active but not on these files, which is itself a finding we have
	// not earned. undetermined says we could not tell, which is the truth.
	if determined.Status == spec.StatusUnassisted && !looked {
		env.log(hooklog.LevelWarn, "determine", noTranscriptDirWarn)
		determined = spec.WithStatus(spec.StatusUndetermined)
	}

	// Both candidates, resolved by which rests on stronger evidence
	// rather than by which was computed first. Transcript evidence wins
	// because observed and intersected outrank declared on the ladder, not
	// because it is checked first - so a future producer yielding
	// something stronger needs no change here.
	trailer := attribution.Best(determined, fromDeclaration)

	// A determination that failed is worth keeping, so a later run can
	// try again (WHO-212). Only the two failure statuses reach the log;
	// Record drops the rest.
	//
	// No commit SHA here - prepare-commit-msg runs before the commit
	// exists - so the entry carries what a replay actually needs: the
	// staged files to match against, and how many agent lines there were
	// to match with.
	if env.Record != nil {
		repoID, _ := env.repoID()
		env.Record(replaylog.Entry{
			RepoID:      repoID,
			Time:        now,
			Status:      trailer.Status,
			StagedFiles: staged,
			AgentLines:  len(agentLines),
		})
	}

	// The commit carries a derived token, never the agent's own session id.
	//
	// That id is the transcript filename on disk, so stamping it verbatim
	// would record a pointer into a file holding every prompt of the
	// session — permanently, in a message that gets pushed. The token still
	// groups commits from one working period, which is all the trailer
	// needs it for (NAV-7).
	//
	// Done here rather than inside Determine because the repo id lives on
	// this side, and hashing without it would let the same session be
	// correlated across repositories.
	if trailer.Session != "" {
		if repoID, err := env.repoID(); err == nil {
			trailer.Session = spec.SessionToken(repoID, trailer.Session)
		} else {
			// No repo id means no repo-scoped token. Hash anyway rather
			// than fall back to the raw id: an unscoped token is weaker
			// than intended, a leaked filename is worse.
			trailer.Session = spec.SessionToken("", trailer.Session)
		}
	}

	// The outcome, not just the failures. "Did the hook run at all" is one
	// of the questions this log exists to answer, and a log that speaks
	// only when something breaks cannot answer it.
	env.log(hooklog.LevelInfo, "determine",
		fmt.Sprintf("%s via %s, %d staged file(s), %d agent line(s)",
			trailer.Status, trailer.Method, len(staged), len(agentLines)))
	return trailer
}

// defaultAgentLineHashes loads this repository's recorded agent line hashes.
// Returns nil on any failure — the hook must never block a commit, and a
// missing lookup degrades the determination rather than failing it.
func defaultAgentLineHashes(since time.Time, repoID func() (string, error)) map[uint64]struct{} {
	dataDir, err := config.DataDir()
	if err != nil {
		return nil
	}
	id, err := repoID()
	if err != nil {
		return nil
	}
	hashes, err := journal.ReadLineHashes(dataDir, id, since)
	if err != nil {
		return nil
	}
	return hashes
}

// StagedFiles returns repo-relative paths of files staged for this commit.
func StagedFiles() ([]string, error) {
	out, err := gitexec.Output(gitBin, "", "diff", "--cached", "--name-only")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

// CommitMsg validates that the commit message carries exactly one
// well-formed AI-Attribution trailer. Rejects malformed trailers; a missing
// trailer is not this hook's concern (that's what prepare-commit-msg stamps).
func CommitMsg(args []string) error {
	if len(args) == 0 {
		return nil
	}
	msgFile := args[0]

	data, err := os.ReadFile(msgFile)
	if err != nil {
		return nil
	}
	matches := Lines(string(data))

	if len(matches) == 0 {
		return nil // no trailer present: not this hook's problem
	}
	if len(matches) > 1 {
		return fmt.Errorf("commit message has %d %s trailers, exactly one is required", len(matches), spec.TrailerKey)
	}
	if _, err := spec.Parse(matches[0]); err != nil {
		return fmt.Errorf("invalid %s trailer: %w", spec.TrailerKey, err)
	}
	return nil
}
