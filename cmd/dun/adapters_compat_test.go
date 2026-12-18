package main

import (
	"strings"
	"testing"

	"github.com/navjyotnishant/whodunit/internal/adapter"
)

// The order agents are consulted in decides the order dun reports them and,
// when two agents touched the same lines, which session a trailer names first.
// Pinned before capture moves behind a public package (spec 002, task T001).
//
// Kiro (WHO-223) is on by default. Agents for stores that are not only about
// code are opt-in (adapter.RegisterOptIn): with no config, dun consults
// exactly these four, in this order.
func TestCompatAdapterOrderAsDunSeesIt(t *testing.T) {
	t.Setenv("WHODUNIT_HOME", t.TempDir())
	var names []string
	for _, a := range adapter.All() {
		names = append(names, a.Name())
	}
	if got, want := strings.Join(names, ","), "agy,claude-code,codex,kiro"; got != want {
		t.Fatalf("adapter order = %s, want %s", got, want)
	}
}
