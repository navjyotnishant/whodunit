package kiro

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func review(t *testing.T, n string, opt string, calls ...string) []string {
	files := []map[string]any{}
	for _, c := range calls {
		files = append(files, map[string]any{"path": "/repo/a.go", "toolCallId": c})
	}
	return []string{
		line(t, n+"-pending", "2026-12-17T10:00:00Z", map[string]any{
			"type": "pending_interaction", "toolCallId": n,
			"_meta": map[string]any{"kiro": map[string]any{"type": "turn_approval", "files": files}},
		}),
		line(t, n+"-resolved", "2026-12-17T10:00:00Z", map[string]any{
			"type": "interaction_resolved", "toolCallId": n, "selectedOption": opt,
		}),
	}
}

func write(t *testing.T, id, text string) string {
	return call(t, id, "fs_write", map[string]any{"path": "/repo/a.go", "text": text})
}

func parse(t *testing.T, lines ...string) map[string]struct {
	outcome string
	lines   bool
} {
	t.Helper()
	p := writeSession(t, t.TempDir(), lines...)
	entries, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]struct {
		outcome string
		lines   bool
	}{}
	for i, e := range entries {
		out[string(rune('a'+i))] = struct {
			outcome string
			lines   bool
		}{e.Outcome, e.LineHashes != nil}
	}
	return out
}

func concat(parts ...any) []string {
	var out []string
	for _, p := range parts {
		switch v := p.(type) {
		case string:
			out = append(out, v)
		case []string:
			out = append(out, v...)
		}
	}
	return out
}

// T020: a write the review rejected is recorded as rejected, with no lines.
func TestRejectedReview(t *testing.T) {
	got := parse(t, concat(
		write(t, "w1", "package rejected\n"),
		review(t, "r1", "reject", "w1"),
		result(t, "w1", false),
	)...)
	if g := got["a"]; g.outcome != outcomeRejected || g.lines {
		t.Errorf("rejected write = %+v, want rejected with no lines", g)
	}
}

// An accepted review makes the outcome accepted, with lines.
func TestAcceptedReview(t *testing.T) {
	got := parse(t, concat(
		write(t, "w1", "package accepted\n"),
		review(t, "r1", "accept", "w1"),
		result(t, "w1", true),
	)...)
	if g := got["a"]; g.outcome != outcomeAccepted || !g.lines {
		t.Errorf("accepted write = %+v, want accepted with lines", g)
	}
}

// T021: "Revert changes" keeps the accept but drops the lines.
func TestRevertedWrite(t *testing.T) {
	got := parse(t, concat(
		write(t, "w1", "package reverted\n"),
		review(t, "r1", "accept", "w1"),
		result(t, "w1", true),
		line(t, "rv", "2026-12-17T10:00:02Z", map[string]any{"type": "tool_revert", "toolCallId": "w1"}),
	)...)
	if g := got["a"]; g.outcome != outcomeAccepted || g.lines {
		t.Errorf("reverted write = %+v, want accepted with no lines", g)
	}
}

// T022: a checkpoint Restore undoes calls from effectiveFromMessageId up to
// the tombstone; calls after the tombstone stand.
func TestCheckpointRestore(t *testing.T) {
	got := parse(t, concat(
		write(t, "before", "package before\n"), result(t, "before", true),
		line(t, "u2", "2026-12-17T10:00:00Z", map[string]any{"type": "user"}),
		write(t, "undone", "package undone\n"), result(t, "undone", true),
		line(t, "tomb", "2026-12-17T10:00:03Z", map[string]any{
			"type": "tombstone", "kind": "checkpoint_revert", "effectiveFromMessageId": "u2",
		}),
		write(t, "after", "package after\n"), result(t, "after", true),
	)...)
	if !got["a"].lines {
		t.Error("write before the restore point lost its lines")
	}
	if got["b"].lines {
		t.Error("restored write kept its lines")
	}
	if !got["c"].lines {
		t.Error("write after the restore lost its lines")
	}
}

// T023: Autopilot on, no review: unknown, and the lines count.
func TestNoReviewIsUnknown(t *testing.T) {
	got := parse(t, write(t, "w1", "package auto\n"), result(t, "w1", true))
	if g := got["a"]; g.outcome != outcomeUnknown || !g.lines {
		t.Errorf("unreviewed write = %+v, want unknown with lines", g)
	}
}

// Shell approvals are named run_command_<toolCallId>.
func TestShellApprovalLinks(t *testing.T) {
	got := parse(t,
		call(t, "b1", "execute_bash", map[string]any{"command": "ls"}),
		line(t, "p", "2026-12-17T10:00:00Z", map[string]any{"type": "pending_interaction", "toolCallId": "run_command_b1"}),
		line(t, "q", "2026-12-17T10:00:00Z", map[string]any{"type": "interaction_resolved", "toolCallId": "run_command_b1", "selectedOption": "accept"}),
		result(t, "b1", true),
	)
	if got["a"].outcome != outcomeAccepted {
		t.Errorf("approved shell call = %+v, want accepted", got["a"])
	}
}

// SC-002: the recorded human-edit session (quickstart § 3).
func TestHumanEditFixtureOutcomes(t *testing.T) {
	p, _ := filepath.Glob("testdata/humanedit-1217/store/h/sess_*/messages.jsonl")
	if len(p) != 1 {
		t.Fatalf("fixture: %v", p)
	}
	if _, err := os.Stat(p[0]); err != nil {
		t.Fatal(err)
	}
	entries, err := parseSince(p[0], time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		file, outcome string
		lines         bool
	}
	var got []row
	for _, e := range entries {
		if e.Tool == "Write" || e.Tool == "Edit" {
			got = append(got, row{filepath.Base(e.File), e.Outcome, e.LineHashes != nil})
		}
	}
	want := []row{
		{"humanedit_h2.go", outcomeAccepted, true},
		{"humanedit_h2.go", outcomeAccepted, true},
		{".", outcomeFailed, false}, // str_replace with no path
		{"greet.go", outcomeAccepted, true},
		{"humanedit_h5.go", outcomeAccepted, false}, // reverted
		{"humanedit_h5.go", outcomeAccepted, false}, // restored
		{"humanedit_h5.go", outcomeAccepted, true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d edits %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("edit %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
