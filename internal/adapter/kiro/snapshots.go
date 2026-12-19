// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Reads Kiro's checkpoint snapshots to tell whether a person
// changed what Kiro wrote.

package kiro

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// snapshotPath resolves a checkpoint URI to the file Kiro keeps for it:
//
//	kiro-snapshot-v2://<sessionId>:<id>/?originalPath%3D<path>%26executionId%3D…
//
// maps to <session dir>/snapshots/<id>/<path>, returned with its <id>
// directory. The query is URL-encoded as a whole and originalPath again
// inside it. "" when the URI is not a snapshot or names a path outside the
// snapshot directory.
func snapshotPath(sessionDir, uri string) (dir, file string) {
	rest, ok := strings.CutPrefix(uri, "kiro-snapshot-v2://")
	if !ok {
		return "", ""
	}
	host, query, ok := strings.Cut(rest, "/?")
	if !ok {
		return "", ""
	}
	i := strings.LastIndexByte(host, ':')
	if i < 0 {
		return "", ""
	}
	id := host[i+1:]
	q, err := url.QueryUnescape(query)
	if err != nil {
		return "", ""
	}
	vals, err := url.ParseQuery(q)
	if err != nil {
		return "", ""
	}
	rel := filepath.FromSlash(vals.Get("originalPath"))
	// The session file is local, but its contents decide which file is
	// read: refuse anything that would leave the snapshot directory.
	if id == "" || rel == "" || !filepath.IsLocal(id) || !filepath.IsLocal(rel) {
		return "", ""
	}
	dir = filepath.Join(sessionDir, "snapshots", id)
	return dir, filepath.Join(dir, rel)
}

// readSnapshot returns a snapshot's content, or ok=false when it is missing
// or its .hash (SHA-256 of the content) does not match: a snapshot that
// cannot be trusted is treated as absent, which leaves UserModified nil.
func readSnapshot(sessionDir, uri string) (string, bool) {
	dir, p := snapshotPath(sessionDir, uri)
	if p == "" {
		return "", false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false
	}
	want, err := os.ReadFile(filepath.Join(dir, ".hash"))
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.TrimSpace(string(want)) {
		return "", false
	}
	return string(data), true
}

// userModified decides, per applied edit, whether a person changed Kiro's
// output (research R5). Content is compared in memory and never kept
// (FR-012). Returns tool call id → true/false; an edit with no usable
// snapshot is absent, so its UserModified stays nil.
//
// Two cases:
//   - Review edit: the text a person accepted differs from what Kiro
//     proposed. The write's modified snapshot no longer holds the proposal.
//   - Edit between writes: the file changed between one Kiro write and the
//     next to the same file. Write N's modified snapshot differs from write
//     N+1's original, and write N is marked. Only str_replace records an
//     original, so a following fs_write cannot show this.
//
// ponytail: Kiro reuses one snapshot id per file in some sessions, so a
// later write can overwrite an earlier write's snapshot. The sessions
// surveyed show that only when the writes were identical; a real case would
// need the per-write snapshot history Kiro does not keep.
func userModified(sessionDir string, calls []kiroCall) map[string]bool {
	out := map[string]bool{}
	var applied []kiroCall
	for _, c := range calls {
		if c.isEdit() && c.File() != "" && c.HasResult && c.Success {
			applied = append(applied, c)
		}
	}
	for i, c := range applied {
		mod, ok := readSnapshot(sessionDir, c.Checkpoint.Modified)
		if !ok {
			continue
		}
		changed := false
		if c.Kind() == "Write" {
			changed = mod != c.Produced()
		} else {
			inserted := c.Args.NewStr
			if !c.replaced() {
				inserted = c.Args.Content
			}
			changed = !strings.Contains(mod, inserted)
		}
		for _, next := range applied[i+1:] {
			if next.File() != c.File() {
				continue
			}
			if orig, ok := readSnapshot(sessionDir, next.Checkpoint.Original); ok && orig != mod {
				changed = true
			}
			break
		}
		out[c.ToolCallID] = changed
	}
	return out
}
