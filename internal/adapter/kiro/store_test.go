package kiro

import (
	"path/filepath"
	"testing"
)

// T013: a session opened on checkout A that writes into checkout B belongs
// to B, not A (research R1).
func TestSessionMatchedByWrittenPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WHODUNIT_HOME", t.TempDir())
	t.Setenv("WHODUNIT_KIRO_PATH", root)

	a, b := t.TempDir(), t.TempDir()
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	writeSession(t, root,
		call(t, "w1", "fs_write", map[string]any{"path": filepath.Join(rb, "x.go"), "text": "package x\n"}),
		result(t, "w1", true),
	)
	// workspacePaths names A, which must not matter.
	if got, _ := SessionFiles(ra); len(got) != 0 {
		t.Errorf("checkout A got %v, want none", got)
	}
	if got, _ := SessionFiles(rb); len(got) != 1 {
		t.Errorf("checkout B got %v, want the session", got)
	}
}

// Only successful writes place a session in a repository.
func TestFailedWriteDoesNotClaimRepository(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WHODUNIT_HOME", t.TempDir())
	t.Setenv("WHODUNIT_KIRO_PATH", root)
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	writeSession(t, root,
		call(t, "w1", "fs_write", map[string]any{"path": filepath.Join(repo, "x.go"), "text": "package x\n"}),
		result(t, "w1", false),
	)
	if got, _ := SessionFiles(repo); len(got) != 0 {
		t.Errorf("got %v, want none", got)
	}
}

func TestUnder(t *testing.T) {
	cases := []struct {
		path, dir string
		want      bool
	}{
		{"/repo/a.go", "/repo", true},
		{"/repo/a.go", "/repo/", true},
		{"/repository/a.go", "/repo", false},
		{"d:/repo/a.go", `D:\repo`, true}, // WHO-224
		{`D:\repo\a.go`, "d:/repo", true},
		{"C:/repo/a.go", "D:/repo", false},
		{"/repo/a.go", "C:/repo", true}, // one side has no volume
		{"/elsewhere/a.go", "/repo", false},
	}
	for _, c := range cases {
		if got := under(c.path, c.dir); got != c.want {
			t.Errorf("under(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}
