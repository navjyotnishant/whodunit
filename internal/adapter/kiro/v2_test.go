package kiro

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/navjyotnishant/whodunit/internal/linehash"
)

func v2Use(t *testing.T, id, name string, input map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"version": "v1", "kind": "AssistantMessage", "data": map[string]any{
		"content": []any{map[string]any{"kind": "toolUse", "data": map[string]any{"toolUseId": id, "name": name, "input": input}}},
	}})
	return string(b)
}

func v2Result(t *testing.T, id, status, mcp string) string {
	t.Helper()
	res := map[string]any{"tool": map[string]any{"kind": map[string]any{"BuiltIn": map[string]any{}}}}
	if mcp != "" {
		res = map[string]any{"tool": map[string]any{"kind": map[string]any{"Mcp": map[string]any{"serverName": mcp}}}}
	}
	b, _ := json.Marshal(map[string]any{"version": "v1", "kind": "ToolResults", "data": map[string]any{
		"content": []any{map[string]any{"kind": "toolResult", "data": map[string]any{"toolUseId": id, "status": status}}},
		"results": map[string]any{id: res},
	}})
	return string(b)
}

// writeV2 lays out <root>/cli/<uuid>.jsonl and .json.
func writeV2(t *testing.T, root, uuid string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(root, "cli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prompt := `{"version":"v1","kind":"Prompt","data":{"meta":{"timestamp":1797466213}}}`
	body := prompt + "\n"
	for _, l := range lines {
		body += l + "\n"
	}
	p := filepath.Join(dir, uuid+".jsonl")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"session_id":"` + uuid + `","cwd":"/repo","session_state":{"rts_model_state":{"model_info":{"model_id":"qwen3-coder-next"}}}}`
	if err := os.WriteFile(filepath.Join(dir, uuid+".json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// T033: v2 write create/strReplace map to Write/Edit, shell has no lines,
// error/denied map to failed/rejected, MCP calls carry their server.
func TestV2Calls(t *testing.T) {
	p := writeV2(t, t.TempDir(), "u1",
		v2Use(t, "c1", "write", map[string]any{"command": "create", "path": "/repo/a.go", "content": "package a\n\nfunc A() {}\n"}),
		v2Result(t, "c1", "success", ""),
		v2Use(t, "c2", "write", map[string]any{"command": "strReplace", "path": "/repo/a.go", "oldStr": "func A() {}", "newStr": "func A() {}\nfunc B() {}"}),
		v2Result(t, "c2", "success", ""),
		v2Use(t, "c3", "shell", map[string]any{"command": "go build ./..."}),
		v2Result(t, "c3", "success", ""),
		v2Use(t, "c4", "write", map[string]any{"command": "create", "path": "/repo/b.go", "content": "package b\n"}),
		v2Result(t, "c4", "error", ""),
		v2Use(t, "c5", "write", map[string]any{"command": "create", "path": "/repo/c.go", "content": "package c\n"}),
		v2Result(t, "c5", "denied", ""),
		v2Use(t, "c6", "echo", map[string]any{"message": "hi"}),
		v2Result(t, "c6", "success", "everything"),
	)
	entries, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 6 {
		t.Fatalf("got %d entries, want 6", len(entries))
	}
	f := linehash.Canonical("/repo/a.go")
	want := []struct {
		tool, outcome string
		hashes        []uint64
	}{
		{"Write", outcomeUnknown, linehash.OfText(f, "package a\n\nfunc A() {}\n")},
		{"Edit", outcomeUnknown, linehash.OfText(f, "func B() {}")},
		{"shell", outcomeUnknown, nil},
		{"Write", outcomeFailed, nil},
		{"Write", outcomeRejected, nil},
		{"echo", outcomeUnknown, nil},
	}
	for i, w := range want {
		e := entries[i]
		if e.Tool != w.tool || e.Outcome != w.outcome || len(e.LineHashes) != len(w.hashes) {
			t.Errorf("entry %d = %s/%s/%d hashes, want %s/%s/%d", i, e.Tool, e.Outcome, len(e.LineHashes), w.tool, w.outcome, len(w.hashes))
			continue
		}
		for j := range w.hashes {
			if e.LineHashes[j] != w.hashes[j] {
				t.Errorf("entry %d hash %d differs", i, j)
			}
		}
	}
	if e := entries[0]; e.Session != "u1" || e.Model != "qwen3-coder-next" || e.Timestamp.Unix() != 1797466213 {
		t.Errorf("session/model/time = %s/%s/%v", e.Session, e.Model, e.Timestamp)
	}
	if entries[5].MCPServer != "everything" {
		t.Errorf("MCP server = %q", entries[5].MCPServer)
	}
}

// T034: a resume copy in the app store skips the calls the CLI session
// already holds, and keeps the ones made after the resume.
func TestResumeCopyCountedOnce(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WHODUNIT_HOME", t.TempDir())
	t.Setenv("WHODUNIT_KIRO_PATH", root)
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	file := filepath.Join(repo, "a.go")

	writeV2(t, root, "u1",
		v2Use(t, "old", "write", map[string]any{"command": "create", "path": file, "content": "package a\n"}),
		v2Result(t, "old", "success", ""),
	)
	copyDir := filepath.Join(root, "h", "cli_u1_XesScfdh")
	if err := os.MkdirAll(copyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyLines := call(t, "old", "write", map[string]any{"command": "create", "path": file, "content": "package a\n"}) + "\n" +
		result(t, "old", true) + "\n" +
		call(t, "new", "write", map[string]any{"command": "strReplace", "path": file, "oldStr": "package a", "newStr": "package a\n\nfunc New() {}"}) + "\n" +
		result(t, "new", true) + "\n"
	if err := os.WriteFile(filepath.Join(copyDir, "messages.jsonl"), []byte(copyLines), 0o600); err != nil {
		t.Fatal(err)
	}

	files, err := SessionFiles(repo)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for _, f := range files {
		entries, _ := parseSince(f, time.Time{}, nil)
		for _, e := range entries {
			ids[e.Tool]++
		}
	}
	if len(files) != 2 || ids["Write"] != 1 || ids["Edit"] != 1 {
		t.Errorf("files %v, entries by tool %v; want both stores, one Write and one Edit", files, ids)
	}
}

// T035: a headless app-store session honours a reject like an interactive one.
func TestHeadlessReject(t *testing.T) {
	root := t.TempDir()
	p := writeSession(t, root, concat(
		write(t, "w1", "package headless\n"),
		review(t, "r1", "reject", "w1"),
		result(t, "w1", false),
	)...)
	meta := `{"id":"sess_test","modelId":"qwen3-coder-next","_meta":{"kiro":{"nonInteractive":true}}}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "session.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, _ := parseSince(p, time.Time{}, nil)
	if len(entries) != 1 || entries[0].Outcome != outcomeRejected || entries[0].LineHashes != nil {
		t.Errorf("headless rejected write = %+v", entries)
	}
}

// SC-003: the recorded CLI session and its resume copy (quickstart § 4).
func TestCLIResumeFixture(t *testing.T) {
	root := "testdata/cli-v2-resume/store"
	v2 := filepath.Join(root, "cli", "1d4fd981-f400-4e4d-bdc4-bb52b876ad41.jsonl")
	copies, _ := filepath.Glob(filepath.Join(root, "h", "cli_*", "messages.jsonl"))
	if len(copies) != 1 {
		t.Fatalf("copies: %v", copies)
	}
	a, _ := parseSince(v2, time.Time{}, nil)
	b, _ := parseSince(copies[0], time.Time{}, nil)
	if len(a) != 4 {
		t.Errorf("v2 session: %d entries, want 4 (read, two refused writes, shell)", len(a))
	}
	if len(b) != 0 {
		t.Errorf("resume copy: %d entries, want 0 (every call is the v2 session's)", len(b))
	}
	for _, e := range a {
		if e.LineHashes != nil {
			t.Errorf("%s carries lines; every write in this session was refused", e.Tool)
		}
	}
}
