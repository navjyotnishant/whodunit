package kiro

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/navjyotnishant/whodunit/internal/linehash"
)

// line builds one messages.jsonl record.
func line(t *testing.T, id, ts string, payload map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"id": id, "timestamp": ts, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func call(t *testing.T, id, tool string, args map[string]any) string {
	return line(t, id+"-call", "2026-12-17T10:00:00Z", map[string]any{
		"type": "tool_call", "toolCallId": id, "toolName": tool, "args": args,
	})
}

func result(t *testing.T, id string, ok bool) string {
	return line(t, id+"-result", "2026-12-17T10:00:01Z", map[string]any{
		"type": "tool_result", "toolCallId": id, "success": ok, "content": "x",
	})
}

// writeSession lays out <root>/h/sess_test/{messages.jsonl,session.json}.
func writeSession(t *testing.T, root string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(root, "h", "sess_test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var body string
	for _, l := range lines {
		body += l + "\n"
	}
	p := filepath.Join(dir, "messages.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"id":"sess_test","modelId":"qwen3-coder-next","autopilot":false}`
	if err := os.WriteFile(filepath.Join(dir, "session.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// T012: fs_write hashes every line of text; str_replace only the newStr
// lines not already in oldStr.
func TestEditsHashWhatKiroProduced(t *testing.T) {
	const file = "/repo/a.go"
	text := "package a\n\nfunc One() int {\n\treturn 1\n}\n"
	oldStr := "func One() int {\n\treturn 1\n}"
	newStr := "func One() int {\n\treturn 1\n}\n\nfunc Two() int {\n\treturn 2\n}"

	p := writeSession(t, t.TempDir(),
		call(t, "w1", "fs_write", map[string]any{"path": file, "text": text}),
		result(t, "w1", true),
		call(t, "e1", "str_replace", map[string]any{"path": file, "oldStr": oldStr, "newStr": newStr}),
		result(t, "e1", true),
	)
	entries, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	w, e := entries[0], entries[1]

	f := linehash.Canonical(file)
	if w.Tool != "Write" || w.Agent != "kiro" || w.Session != "sess_test" || w.Model != "qwen3-coder-next" {
		t.Errorf("write entry = %+v", w)
	}
	if want := linehash.OfText(f, text); !reflect.DeepEqual(w.LineHashes, want) {
		t.Errorf("write hashes = %v, want every line of text %v", w.LineHashes, want)
	}

	if e.Tool != "Edit" {
		t.Errorf("str_replace tool = %q, want Edit", e.Tool)
	}
	want := linehash.OfText(f, "\nfunc Two() int {\n\treturn 2")
	if !reflect.DeepEqual(e.LineHashes, want) {
		t.Errorf("edit hashes = %v, want only the new lines %v", e.LineHashes, want)
	}
	if got := linehash.Of(f, "func One() int {"); contains(e.LineHashes, got) {
		t.Error("edit hashed a line that was already in oldStr")
	}
}

// T014: a failed edit never reached the file.
func TestFailedEditHasNoLines(t *testing.T) {
	p := writeSession(t, t.TempDir(),
		call(t, "f1", "str_replace", map[string]any{"path": "/repo/a.go", "oldStr": "x", "newStr": "something new"}),
		result(t, "f1", false),
	)
	entries, _ := parseSince(p, time.Time{}, nil)
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if e := entries[0]; e.Outcome != "failed" || e.LineHashes != nil || e.LinesAdded != 0 {
		t.Errorf("failed edit = %+v, want outcome failed and no lines", e)
	}
}

// T018: non-edit calls are recorded by name, with the MCP server, and no lines.
func TestNonEditCallsHaveNoLines(t *testing.T) {
	p := writeSession(t, t.TempDir(),
		call(t, "b1", "execute_bash", map[string]any{"command": "go build ./..."}),
		result(t, "b1", true),
		call(t, "m1", "list_issues", map[string]any{}),
		line(t, "m1-result", "2026-12-17T10:00:02Z", map[string]any{
			"type": "tool_result", "toolCallId": "m1", "success": true,
			"_meta": map[string]any{"kiro": map[string]any{"serverName": "linear"}},
		}),
	)
	entries, _ := parseSince(p, time.Time{}, nil)
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	for _, e := range entries {
		if e.File != "" || e.LineHashes != nil || e.Event != "tool_use" {
			t.Errorf("non-edit entry = %+v", e)
		}
	}
	if entries[0].Tool != "execute_bash" || entries[1].MCPServer != "linear" {
		t.Errorf("entries = %+v", entries)
	}
}

// T019: since filters on each record's own timestamp, and a malformed line
// is skipped rather than failing the session (FR-011).
func TestSinceAndMalformedLines(t *testing.T) {
	p := writeSession(t, t.TempDir(),
		`{not json`,
		line(t, "x", "2026-12-17T09:00:00Z", map[string]any{"type": "some_future_type"}),
		call(t, "w1", "fs_write", map[string]any{"path": "/repo/a.go", "text": "package a\n"}),
		result(t, "w1", true),
	)
	got, err := parseSince(p, time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC), nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d entries, err %v; want 1", len(got), err)
	}
	got, _ = parseSince(p, time.Date(2026, 12, 17, 11, 0, 0, 0, time.UTC), nil)
	if len(got) != 0 {
		t.Errorf("got %d entries after since, want 0", len(got))
	}
}

// The recorded survey session: the edits behind the 12-line commit.
func TestSurveyFixture(t *testing.T) {
	p, _ := filepath.Glob("testdata/survey-1214/store/h/sess_*/messages.jsonl")
	if len(p) != 1 {
		t.Fatalf("fixture sessions: %v", p)
	}
	entries, err := parseSince(p[0], time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var tools []string
	for _, e := range entries {
		if e.LineHashes != nil {
			tools = append(tools, e.Tool+" "+filepath.Base(e.File))
		}
	}
	want := []string{"Write greet.go", "Edit greet.go", "Edit README.md"}
	if !reflect.DeepEqual(tools, want) {
		t.Errorf("edits with lines = %v, want %v", tools, want)
	}
}

func contains(hs []uint64, h uint64) bool {
	for _, x := range hs {
		if x == h {
			return true
		}
	}
	return false
}
