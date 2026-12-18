// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Replays the recorded Kiro survey session through the commit
// hook (WHO-223, SC-001).

package main

import (
	"os"
	"path/filepath"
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

	// The scrubbed session records /repo; point it at this checkout, and
	// move it to yesterday so it stays inside the lookback window however
	// old the fixture gets.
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
		s := strings.ReplaceAll(string(b), `"/repo/`, `"`+filepath.ToSlash(realRepo)+`/`)
		s = strings.ReplaceAll(s, `"2026-12-14T`, `"`+yesterday)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}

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
	t.Logf("trailer: %s", tr.Format())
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
