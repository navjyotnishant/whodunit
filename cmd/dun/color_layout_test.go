package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/navjyotnishant/whodunit/internal/adapter"
	"github.com/navjyotnishant/whodunit/internal/termcolor"
)

// renderBothWays runs f once with color forced and once with it off, and returns
// both outputs with escapes stripped from the colored one.
//
// Color must never change layout. Padding a string after styling it counts
// the invisible escape bytes toward the width, so the column collapses only
// when color is on — which is the one case a test writing to a buffer never
// sees unless it forces color (WHO-264).
func renderBothWays(t *testing.T, f func(w *strings.Builder)) (colored, plain string) {
	t.Helper()
	var c, p strings.Builder

	t.Setenv("NO_COLOR", "")
	t.Setenv("FORCE_COLOR", "1")
	f(&c)
	if !strings.Contains(c.String(), "\x1b[") {
		t.Fatal("FORCE_COLOR set but no color emitted; the test proves nothing")
	}

	t.Setenv("FORCE_COLOR", "")
	t.Setenv("NO_COLOR", "1")
	f(&p)

	return termcolor.Strip(c.String()), p.String()
}

func TestSyncStatusLayoutIsTheSameWithColor(t *testing.T) {
	chdirToTestRepo(t)
	home := t.TempDir()
	t.Setenv("WHODUNIT_HOME", home)
	// Port 1 refuses at once, so the target reads as unreachable without
	// waiting on a timeout.
	cfg := `{"sync":{"dsn":"mysql://u@127.0.0.1:1/lake"}}`
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	colored, plain := renderBothWays(t, func(w *strings.Builder) { printSyncStatus(w, ".") })
	if colored != plain {
		t.Errorf("color changed the layout\n--- colored, stripped ---\n%s--- plain ---\n%s", colored, plain)
	}
}

func TestDetectionLayoutIsTheSameWithColor(t *testing.T) {
	ds := []adapter.Detection{
		{Agent: "claude-code", State: adapter.StateNotInstalled},
		{Agent: "codex", State: adapter.StateFound, Sessions: 25},
	}
	colored, plain := renderBothWays(t, func(w *strings.Builder) { printDetections(w, ds, false) })
	if colored != plain {
		t.Errorf("color changed the layout\n--- colored, stripped ---\n%s--- plain ---\n%s", colored, plain)
	}
}
