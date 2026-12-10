package main

import (
	"strings"
	"testing"

	"github.com/navjyotnishant/whodunit/internal/sidecar"
)

// Agent events with no line hashes read as whodunit having missed the
// agent's work; the sync summary says why instead (WHO-222).
func TestZeroLinesNote(t *testing.T) {
	shell := []sidecar.EventRow{{Tool: "exec"}, {Tool: "exec"}}
	edited := []sidecar.EventRow{{Tool: "apply_patch", LinesAdded: 3}}

	if got := strings.Join(zeroLinesNote(shell, 0), " "); !strings.Contains(got, "shell command") {
		t.Errorf("no edits: got %q, want the shell-command explanation", got)
	}
	if got := strings.Join(zeroLinesNote(edited, 0), " "); !strings.Contains(got, "earlier sync") {
		t.Errorf("edits already sent: got %q", got)
	}
	if got := zeroLinesNote(shell, 5); got != nil {
		t.Errorf("hashes present: got %q, want no note", got)
	}
	if got := zeroLinesNote(nil, 0); got != nil {
		t.Errorf("no events: got %q, want no note", got)
	}
}
