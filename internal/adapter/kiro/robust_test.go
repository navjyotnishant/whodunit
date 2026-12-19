package kiro

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// T047 (SC-004): a damaged session file is read as far as it goes. It never
// makes parsing fail, so ingest and the commit hook carry on.
func TestDamagedAppSession(t *testing.T) {
	whole := []string{
		call(t, "w1", "fs_write", map[string]any{"path": "/repo/a.go", "text": "package a\n"}),
		result(t, "w1", true),
		line(t, "x", "2026-12-17T10:00:02Z", map[string]any{"type": "some_future_type", "toolCallId": "w2"}),
		call(t, "w2", "fs_write", map[string]any{"path": "/repo/b.go", "text": "package b\n"}),
	}
	last := whole[len(whole)-1]
	cut := append(append([]string{}, whole[:len(whole)-1]...), last[:len(last)/2])

	p := writeSession(t, t.TempDir(), cut...)
	got, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatalf("truncated session: %v", err)
	}
	if len(got) != 1 || got[0].File != "/repo/a.go" {
		t.Fatalf("got %+v, want only the a.go write", got)
	}
	if _, err := parseSessionActivity(p, time.Time{}); err != nil {
		t.Errorf("activity of truncated session: %v", err)
	}
}

func TestGarbageAndEmptyFiles(t *testing.T) {
	for name, body := range map[string]string{
		"empty":   "",
		"garbage": "\x00\xff\xfe not json at all\n{{{{\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("WHODUNIT_HOME", t.TempDir())
			t.Setenv("WHODUNIT_KIRO_PATH", root)
			app := writeSession(t, root)
			if err := os.WriteFile(app, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			v2 := writeV2(t, root, "u1")
			if err := os.WriteFile(v2, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{app, v2} {
				got, err := parseSince(p, time.Time{}, nil)
				if err != nil || len(got) != 0 {
					t.Errorf("%s: %d entries, err %v; want none and no error", filepath.Base(p), len(got), err)
				}
				if _, err := parseSessionActivity(p, time.Time{}); err != nil {
					t.Errorf("%s activity: %v", filepath.Base(p), err)
				}
			}
			// A session that names no readable write claims no repository.
			if files, err := SessionFiles("/repo"); err != nil || len(files) != 0 {
				t.Errorf("SessionFiles = %v, %v; want none", files, err)
			}
		})
	}
}

func TestTruncatedV2Session(t *testing.T) {
	use := v2Use(t, "t2", "write", map[string]any{"command": "create", "path": "/repo/b.go", "content": "package b\n"})
	p := writeV2(t, t.TempDir(), "u1",
		v2Use(t, "t1", "write", map[string]any{"command": "create", "path": "/repo/a.go", "content": "package a\n"}),
		v2Result(t, "t1", "success", ""),
		use[:len(use)/2],
	)
	got, err := parseSince(p, time.Time{}, nil)
	if err != nil {
		t.Fatalf("truncated v2: %v", err)
	}
	if len(got) != 1 || got[0].File != "/repo/a.go" {
		t.Fatalf("got %+v, want only the a.go write", got)
	}
}
