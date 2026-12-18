// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Finds Kiro's session store and the sessions that wrote into
// a repository.

package kiro

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/navjyotnishant/whodunit/internal/adapter"
	"github.com/navjyotnishant/whodunit/internal/linehash"
)

// SessionsRoot returns the directory Kiro keeps sessions in, honouring the
// per-agent override (WHODUNIT_KIRO_PATH, or agents.kiro.path in config).
// The same location on every OS (research R10).
func SessionsRoot() string {
	path, _ := adapter.ResolveRoot(AgentName, builtinSessionsRoot())
	return path
}

func builtinSessionsRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".kiro", "sessions")
}

// SessionFiles returns every app-store session that wrote a file under cwd.
//
// Kiro files a session under a hash of the window it was opened in, and the
// survey saw sessions opened on one checkout write into another, so neither
// the directory nor workspacePaths says which repository a session belongs
// to. The paths it wrote do (research R1). That means reading each session;
// there are few, and the alternative is an index whodunit would maintain.
//
// Kiro CLI --v2 sessions are <root>/cli/<uuid>.jsonl. Resume copies of
// them (cli_<uuid>_<suffix>) live in the app store; their duplicate calls
// are dropped when parsed, not here.
func SessionFiles(cwd string) ([]string, error) {
	root := SessionsRoot()
	if root == "" {
		return nil, nil
	}
	target, err := filepath.Abs(cwd)
	if err != nil {
		target = cwd
	}
	target = linehash.Canonical(target)

	var files []string
	for _, pattern := range []string{"*/sess_*/messages.jsonl", "*/cli_*/messages.jsonl", "cli/*.jsonl"} {
		m, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		files = append(files, m...)
	}

	var out []string
	for _, f := range files {
		if writesUnder(f, target) {
			out = append(out, f)
		}
	}
	return out, nil
}

// writesUnder reports whether a session made at least one successful write
// to a file under repo. An unreadable session answers false: one bad file
// must not hide the others.
func writesUnder(path, repo string) bool {
	var calls []kiroCall
	if isV2(path) {
		c, _, err := readV2(path)
		if err != nil {
			return false
		}
		calls = c
	} else {
		recs, meta, err := readSession(path)
		if err != nil {
			return false
		}
		calls = callsOf(recs, meta)
	}
	for _, e := range calls {
		if e.isEdit() && e.Success && under(linehash.Canonical(e.File()), repo) {
			return true
		}
	}
	return false
}

// under reports whether path sits inside dir, comparing separators and the
// drive letter's case loosely: Kiro on Windows may record d:/repo while the
// working directory resolves to D:\repo (WHO-224). When only one side
// carries a volume, the volume is ignored, as agy and codex do.
func under(path, dir string) bool {
	p, d := slashes(path), slashes(dir)
	if d == "" {
		return false
	}
	pv, dv := volumeOf(p), volumeOf(d)
	switch {
	case strings.EqualFold(pv, dv):
		p, d = p[len(pv):], d[len(dv):]
	case pv != "" && dv != "":
		return false // C:/repo and D:/repo are different places
	default:
		p, d = strings.TrimPrefix(p, pv), strings.TrimPrefix(d, dv)
	}
	return p == d || strings.HasPrefix(p, d+"/")
}

func slashes(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	for len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// volumeOf returns the "C:" of a path, or "" when it carries no volume.
func volumeOf(p string) string {
	if len(p) >= 2 && p[1] == ':' {
		return p[:2]
	}
	return ""
}
