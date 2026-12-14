package codex

import (
	"strings"
	"testing"
	"time"
)

// Codex 0.176 ("code mode") wraps every tool call in one JavaScript `exec`
// call, so an apply_patch arrives as tools.apply_patch("…") inside it.
// Before WHO-222 those edits produced no line hashes at all.
const codeModeFixture = "testdata/rollout-codemode.jsonl"

func TestCodeModeApplyPatchIsRead(t *testing.T) {
	all, err := ParseSince(codeModeFixture, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	got := edits(all)
	if len(got) != 3 {
		t.Fatalf("got %d edit entries, want 3 (two applied, one failed)", len(got))
	}

	a := got[0]
	if a.File != "/repo/calc.py" || a.LinesAdded != 2 || len(a.LineHashes) == 0 {
		t.Errorf("quoted-string patch: file=%q added=%d hashes=%d", a.File, a.LinesAdded, len(a.LineHashes))
	}
	if a.Outcome != string(OutcomeAccepted) || a.Model != "gpt-6-luna" {
		t.Errorf("quoted-string patch: outcome=%q model=%q", a.Outcome, a.Model)
	}

	b := got[1]
	if b.File != "/abs/new.py" || b.LinesAdded != 1 || len(b.LineHashes) == 0 {
		t.Errorf("template-literal patch: file=%q added=%d hashes=%d", b.File, b.LinesAdded, len(b.LineHashes))
	}

	// A nested patch that failed never reached the file.
	d := got[2]
	if d.Outcome != string(OutcomeFailed) || len(d.LineHashes) != 0 || d.LinesAdded != 0 {
		t.Errorf("failed patch: outcome=%q added=%d hashes=%d", d.Outcome, d.LinesAdded, len(d.LineHashes))
	}
}

// An exec that only runs a shell command stays a name-only tool_call, and
// nothing from its input reaches an entry.
func TestCodeModeShellExecStaysNameOnly(t *testing.T) {
	all, err := ParseSince(codeModeFixture, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, e := range all {
		if e.Event == "tool_call" && e.Tool == "exec" {
			calls++
		}
		for _, s := range []string{e.File, e.Tool, e.HunkHash} {
			if strings.Contains(s, "TOPSECRET") || strings.Contains(s, "x.cs") {
				t.Fatalf("exec input leaked into an entry: %+v", e)
			}
		}
	}
	if calls != 4 {
		t.Fatalf("got %d exec tool_call entries, want 4 (one per exec)", calls)
	}
}

func TestNestedApplyPatches(t *testing.T) {
	cases := []struct {
		name, js string
		want     []string
	}{
		{"double quotes", `await tools.apply_patch("a\nb \"q\" \u0041\x42")`, []string{"a\nb \"q\" AB"}},
		{"single quotes", `tools.apply_patch( 'it\'s' )`, []string{"it's"}},
		{"template", "tools.apply_patch(`x\ny`)", []string{"x\ny"}},
		{"two calls", `tools.apply_patch("one"); tools.apply_patch("two")`, []string{"one", "two"}},
		{"interpolated template skipped", "tools.apply_patch(`a ${b}`)", nil},
		{"undeclared variable skipped", `tools.apply_patch(p)`, nil},
		// The shape Codex 0.175 on macOS writes (WHO-222).
		{"const variable", "const patch = \"x\\ny\";\ntext(await tools.apply_patch(patch));", []string{"x\ny"}},
		{"longer name not confused", `let patch2 = "no"; let patch = "yes"; tools.apply_patch(patch)`, []string{"yes"}},
		{"computed variable skipped", `const patch = a + "b"; tools.apply_patch(patch)`, nil},
		{"expression argument skipped", `tools.apply_patch(patch + x)`, nil},
		{"code point past max dropped", `tools.apply_patch("a\u{FFFFFFFF}b")`, []string{"ab"}},
		{"unterminated skipped", `tools.apply_patch("abc`, nil},
		{"shell only", `tools.exec_command({cmd:"echo hi"})`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := nestedApplyPatches(c.js)
			if strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
