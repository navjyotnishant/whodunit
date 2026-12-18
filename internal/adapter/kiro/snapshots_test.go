package kiro

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// snap writes snapshots/<id>/a.go with a matching .hash and returns its URI.
func snap(t *testing.T, sessDir, id, content string) string {
	t.Helper()
	dir := filepath.Join(sessDir, "snapshots", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	if err := os.WriteFile(filepath.Join(dir, ".hash"), []byte(hex.EncodeToString(sum[:])), 0o600); err != nil {
		t.Fatal(err)
	}
	return "kiro-snapshot-v2://sess_test:" + id + "/?originalPath%3Da.go%26executionId%3Dx"
}

func checkpointed(t *testing.T, id string, original, modified string) string {
	ck := map[string]any{"modified": modified}
	if original != "" {
		ck["original"] = original
	}
	return line(t, id+"-result", "2026-12-17T10:00:01Z", map[string]any{
		"type": "tool_result", "toolCallId": id, "success": true,
		"_meta": map[string]any{"kiro": map[string]any{"checkpoint": ck}},
	})
}

func modifiedFlags(t *testing.T, root string, lines ...string) []*bool {
	t.Helper()
	p := writeSession(t, root, lines...)
	entries, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []*bool
	for _, e := range entries {
		out = append(out, e.UserModified)
	}
	return out
}

func sessDir(root string) string { return filepath.Join(root, "h", "sess_test") }

func flag(b *bool) string {
	if b == nil {
		return "nil"
	}
	if *b {
		return "true"
	}
	return "false"
}

// T027: a review edit is a person's change; an untouched write is not; no
// snapshot means not known.
func TestReviewEdit(t *testing.T) {
	const proposal = "package a\n\nfunc A() string { return \"agent\" }\n"
	cases := []struct {
		name, snapshot, want string
	}{
		{"edited in review", "package a\n\nfunc A() string { return \"human\" }\n", "true"},
		{"accepted as proposed", proposal, "false"},
		{"no snapshot", "", "nil"},
	}
	for _, c := range cases {
		root := t.TempDir()
		uri := "kiro-snapshot-v2://sess_test:missing/?originalPath%3Da.go"
		if c.snapshot != "" {
			uri = snap(t, sessDir(root), "s1", c.snapshot)
		}
		got := modifiedFlags(t, root,
			call(t, "w1", "fs_write", map[string]any{"path": "/repo/a.go", "text": proposal}),
			checkpointed(t, "w1", "", uri),
		)
		if flag(got[0]) != c.want {
			t.Errorf("%s: UserModified = %s, want %s", c.name, flag(got[0]), c.want)
		}
	}
}

// T028: an edit between writes marks the earlier write.
func TestEditBetweenWrites(t *testing.T) {
	root := t.TempDir()
	d := sessDir(root)
	text := "package a\n\nfunc A() {}\n"
	m1 := snap(t, d, "m1", text)
	o2 := snap(t, d, "o2", "package a\n\nfunc A() {} // a person was here\n")
	m2 := snap(t, d, "m2", "package a\n\nfunc A() {} // a person was here\nfunc B() {}\n")
	got := modifiedFlags(t, root,
		call(t, "w1", "fs_write", map[string]any{"path": "/repo/a.go", "text": text}),
		checkpointed(t, "w1", "", m1),
		call(t, "e2", "str_replace", map[string]any{"path": "/repo/a.go", "oldStr": "// a person was here", "newStr": "// a person was here\nfunc B() {}"}),
		checkpointed(t, "e2", o2, m2),
	)
	if flag(got[0]) != "true" || flag(got[1]) != "false" {
		t.Errorf("UserModified = %s, %s; want true, false", flag(got[0]), flag(got[1]))
	}
}

// T029: a snapshot whose .hash does not match is treated as missing.
func TestHashMismatchIsMissing(t *testing.T) {
	root := t.TempDir()
	uri := snap(t, sessDir(root), "s1", "package a\n")
	if err := os.WriteFile(filepath.Join(sessDir(root), "snapshots", "s1", ".hash"), []byte("00"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := modifiedFlags(t, root,
		call(t, "w1", "fs_write", map[string]any{"path": "/repo/a.go", "text": "package b\n"}),
		checkpointed(t, "w1", "", uri),
	)
	if got[0] != nil {
		t.Errorf("UserModified = %s, want nil", flag(got[0]))
	}
}

func TestSnapshotPathStaysInside(t *testing.T) {
	for _, uri := range []string{
		"kiro-snapshot-v2://s:id/?originalPath%3D..%252F..%252Fetc%252Fpasswd",
		"kiro-snapshot-v2://s:../?originalPath%3Da.go",
		"file:///etc/passwd",
	} {
		if _, p := snapshotPath("/sess", uri); p != "" {
			t.Errorf("snapshotPath(%q) = %q, want refused", uri, p)
		}
	}
	if _, p := snapshotPath("/sess", "kiro-snapshot-v2://s:abc/?originalPath%3Dapi%252Fx.go%26executionId%3De"); p != filepath.FromSlash("/sess/snapshots/abc/api/x.go") {
		t.Errorf("nested path resolved to %q", p)
	}
}

// SC-002: quickstart § 3's user_modified column.
func TestHumanEditFixtureUserModified(t *testing.T) {
	p, _ := filepath.Glob("testdata/humanedit-1217/store/h/sess_*/messages.jsonl")
	entries, err := parseSince(p[0], time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		if e.Tool == "Write" || e.Tool == "Edit" {
			got = append(got, filepath.Base(e.File)+" "+flag(e.UserModified))
		}
	}
	want := []string{
		"humanedit_h2.go false", // accepted as proposed
		"humanedit_h2.go true",  // H2a changed in review; H2b kept
		". nil",                 // failed str_replace
		"greet.go true",         // Wave changed in review; Bye kept
		"humanedit_h5.go false",
		"humanedit_h5.go false",
		"humanedit_h5.go false",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("edit %d = %s, want %s", i, got[i], want[i])
		}
	}
}
