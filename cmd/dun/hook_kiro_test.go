// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Replays the recorded Kiro survey session through the commit
// hook (WHO-223, SC-001).

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/navjyotnishant/whodunit/internal/spec"
)

// The 2026-12-14 commit whose added lines came from Kiro's fs_write and
// str_replace was stamped `unassisted`, because no adapter read Kiro. With
// the session in place the same staged change must come out assisted,
// intersected, and attributed to kiro.
func TestKiroSurveyCommitIsIntersected(t *testing.T) {
	fixture := filepath.Join("..", "..", "internal", "adapter", "kiro", "testdata", "survey-1214")

	t.Setenv("WHODUNIT_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("WHODUNIT_CODEX_PATH", filepath.Join(t.TempDir(), "none"))
	t.Setenv("WHODUNIT_AGY_PATH", filepath.Join(t.TempDir(), "none"))

	repo := t.TempDir()
	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(fixture, "base"), realRepo)
	git(t, repo, "init", "-q")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "base")
	diff, err := filepath.Abs(filepath.Join(fixture, "staged.diff"))
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "apply", "--index", diff)

	replayKiroStore(t, fixture, realRepo)

	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}

	tr := determineTrailer("")
	if tr.Status != spec.StatusAssisted || tr.Method != spec.MethodIntersected || tr.Agent != "kiro" {
		t.Fatalf("trailer = %s, want status=assisted; method=intersected; agent=kiro", tr.Format())
	}
	// 12 lines added. Kiro wrote the 6 substantive ones; the other 6 are
	// blank lines and closing braces, which no agent is credited with, and
	// `// shell-written`, which a shell command appended and no edit record
	// carries. The ratio's denominator is every changed line.
	if tr.Ratio == nil || *tr.Ratio < 0.49 || *tr.Ratio > 0.51 {
		t.Errorf("ratio = %v, want 0.50 (6 of 12 lines): %s", tr.Ratio, tr.Format())
	}
	// The model in force when the edits were made, from the agent_note,
	// not session.json's modelId, which follows the session's last turn.
	if tr.Model != "Claude Sonnet 4.5" {
		t.Errorf("model = %q, want Claude Sonnet 4.5", tr.Model)
	}
	// The display name has spaces, which a trailer value may not. The
	// commit-msg hook parses what was written and rejected it, so the
	// commit itself failed.
	parsed, err := spec.Parse(strings.TrimPrefix(tr.Format(), spec.TrailerKey+": "))
	if err != nil || parsed.Model != "Claude-Sonnet-4.5" {
		t.Errorf("written trailer does not parse back: %v, model %q", err, parsed.Model)
	}
	t.Logf("trailer: %s", tr.Format())
}

// replayKiroStore installs a fixture's scrubbed Kiro store as the kiro
// root. The sessions record /repo; they are pointed at repo, and moved to
// yesterday so they stay inside the lookback window however old the fixture
// gets.
func replayKiroStore(t *testing.T, fixture, repo string) {
	t.Helper()
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02T")
	store := t.TempDir()
	t.Setenv("WHODUNIT_KIRO_PATH", store)
	copyTree(t, filepath.Join(fixture, "store"), store)
	sessions, _ := filepath.Glob(filepath.Join(store, "*", "*", "messages.jsonl"))
	for _, p := range sessions {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.ReplaceAll(string(b), `"/repo/`, `"`+filepath.ToSlash(repo)+`/`)
		s = recordedDay.ReplaceAllString(s, `"`+yesterday)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

var recordedDay = regexp.MustCompile(`"2026-12-\d\dT`)

// T030: a person changed what Kiro wrote into humanedit_h2.go during review
// (H2a). While any of Kiro's lines survive the commit is intersected and
// says nothing more; once none do it is observed, and changed_by=human
// says why (contracts/trailer-and-journal.md).
func TestKiroHumanEditChangedBy(t *testing.T) {
	fixture := filepath.Join("..", "..", "internal", "adapter", "kiro", "testdata", "humanedit-1217")
	cases := []struct {
		name, content string
		method        spec.Method
		changedBy     spec.ChangedBy
	}{
		{
			"Kiro's lines survive",
			"package main\n\nfunc H2a() string {\n\treturn \"h2a-human\"\n}\n\nfunc H2b() string {\n\treturn \"h2b-agent\"\n}\n",
			spec.MethodIntersected, "",
		},
		{
			"none of Kiro's lines survive",
			"// rewritten by hand\n",
			spec.MethodObserved, spec.ChangedByHuman,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("WHODUNIT_HOME", t.TempDir())
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv("WHODUNIT_CODEX_PATH", filepath.Join(t.TempDir(), "none"))
			t.Setenv("WHODUNIT_AGY_PATH", filepath.Join(t.TempDir(), "none"))

			repo := t.TempDir()
			realRepo, err := filepath.EvalSymlinks(repo)
			if err != nil {
				t.Fatal(err)
			}
			git(t, repo, "init", "-q")
			git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
			if err := os.WriteFile(filepath.Join(realRepo, "humanedit_h2.go"), []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			git(t, repo, "add", "humanedit_h2.go")
			replayKiroStore(t, fixture, realRepo)

			wd, _ := os.Getwd()
			defer os.Chdir(wd)
			if err := os.Chdir(repo); err != nil {
				t.Fatal(err)
			}
			tr := determineTrailer("")
			if tr.Agent != "kiro" || tr.Method != c.method || tr.ChangedBy != c.changedBy {
				t.Errorf("trailer = %s, want method=%s changed_by=%q agent=kiro", tr.Format(), c.method, c.changedBy)
			}
		})
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// T047 (SC-004): a damaged Kiro session never moves a commit from
// undetermined to unassisted. A fully corrupt one names no write, so it
// claims no repository and the hook still says it could not tell; a session
// cut off part-way keeps whatever it recorded before the cut.
func TestKiroDamagedSessionNeverUnassisted(t *testing.T) {
	fixture := filepath.Join("..", "..", "internal", "adapter", "kiro", "testdata", "survey-1214")
	for _, c := range []struct {
		name   string
		damage func(string) string
		want   spec.Status
	}{
		{"corrupt", func(string) string { return "\x00\xff{{{ not json\n" }, spec.StatusUndetermined},
		{"truncated", func(s string) string { return s[:len(s)*2/3] }, spec.StatusAssisted},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("WHODUNIT_HOME", t.TempDir())
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			t.Setenv("WHODUNIT_CODEX_PATH", filepath.Join(t.TempDir(), "none"))
			t.Setenv("WHODUNIT_AGY_PATH", filepath.Join(t.TempDir(), "none"))

			repo := t.TempDir()
			realRepo, err := filepath.EvalSymlinks(repo)
			if err != nil {
				t.Fatal(err)
			}
			copyTree(t, filepath.Join(fixture, "base"), realRepo)
			git(t, repo, "init", "-q")
			git(t, repo, "add", "-A")
			git(t, repo, "commit", "-q", "-m", "base")
			diff, err := filepath.Abs(filepath.Join(fixture, "staged.diff"))
			if err != nil {
				t.Fatal(err)
			}
			git(t, repo, "apply", "--index", diff)

			replayKiroStore(t, fixture, realRepo)
			sessions, _ := filepath.Glob(filepath.Join(os.Getenv("WHODUNIT_KIRO_PATH"), "*", "*", "messages.jsonl"))
			for _, p := range sessions {
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(c.damage(string(b))), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			wd, _ := os.Getwd()
			defer os.Chdir(wd)
			if err := os.Chdir(repo); err != nil {
				t.Fatal(err)
			}
			tr := determineTrailer("")
			if tr.Status != c.want {
				t.Errorf("trailer = %s, want status=%s", tr.Format(), c.want)
			}
		})
	}
}
