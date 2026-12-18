// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Reads Kiro app-store sessions (messages.jsonl and
// session.json) into journal entries.

package kiro

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/navjyotnishant/whodunit/internal/adapter"
	"github.com/navjyotnishant/whodunit/internal/journal"
	"github.com/navjyotnishant/whodunit/internal/linehash"
)

// record is one line of messages.jsonl. Only the fields attribution needs
// are named; prompt and reply text are never interpreted.
type record struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Payload   payload   `json:"payload"`
}

type payload struct {
	Type       string   `json:"type"`
	ToolCallID string   `json:"toolCallId"`
	ToolName   string   `json:"toolName"`
	Args       toolArgs `json:"args"`
	Success    *bool    `json:"success"`
	Meta       struct {
		Kiro kiroMeta `json:"kiro"`
	} `json:"_meta"`

	// pending_interaction / interaction_resolved
	SelectedOption string `json:"selectedOption"`

	// tombstone
	Kind                   string `json:"kind"`
	EffectiveFromMessageID string `json:"effectiveFromMessageId"`

	// usage_summary, one per turn
	PromptTurnSummaries []struct {
		Unit  string  `json:"unit"`
		Usage float64 `json:"usage"`
	} `json:"promptTurnSummaries"`
	ElapsedTime int64 `json:"elapsedTime"`

	// agent_note carries "The current model is X."; other types' content
	// is prompt or reply text and is left as raw bytes, never read.
	Content json.RawMessage `json:"content"`
}

type toolArgs struct {
	Path   string `json:"path"`
	Text   string `json:"text"`   // fs_write
	OldStr string `json:"oldStr"` // str_replace, v2 write strReplace
	NewStr string `json:"newStr"` // str_replace, v2 write strReplace

	// Kiro CLI --v2 `write`, also seen in the app store's resume copies.
	Command string `json:"command"` // create | strReplace | insert
	Content string `json:"content"` // create, insert
}

type kiroMeta struct {
	ServerName string `json:"serverName"`
	Checkpoint struct {
		Original string `json:"original"`
		Modified string `json:"modified"`
	} `json:"checkpoint"`
	Files []struct {
		Path       string `json:"path"`
		ToolCallID string `json:"toolCallId"`
	} `json:"files"`
}

// sessionMeta is session.json, data-model.md § App store.
type sessionMeta struct {
	ID             string   `json:"id"`
	ModelID        string   `json:"modelId"`
	Autopilot      bool     `json:"autopilot"`
	WorkspacePaths []string `json:"workspacePaths"`
	ModelDisplay   struct {
		Display string `json:"display"`
	} `json:"contextSnapshotModelDisplay"`
	Meta struct {
		Kiro struct {
			NonInteractive bool `json:"nonInteractive"`
		} `json:"kiro"`
	} `json:"_meta"`
}

// readSession decodes messages.jsonl and the session.json beside it.
//
// Unknown payload types decode into an empty shape and are ignored by the
// callers; a malformed line is skipped and the rest of the file still read
// (FR-011). A missing or broken session.json leaves the metadata zero.
func readSession(path string) ([]record, sessionMeta, error) {
	var meta sessionMeta
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "session.json")); err == nil {
		_ = json.Unmarshal(b, &meta)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, meta, err
	}
	defer f.Close()

	var recs []record
	sc := bufio.NewScanner(f)
	// fs_write carries a whole file and session_start a whole system prompt.
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r record
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		recs = append(recs, r)
	}
	return recs, meta, sc.Err()
}

// kiroCall is one tool call joined to its result: KiroEdit in
// data-model.md, plus the non-edit calls. Parser state, never persisted.
type kiroCall struct {
	ToolCallID string
	MessageID  string
	Timestamp  time.Time
	Name       string
	Args       toolArgs
	Model      string

	HasResult  bool
	Success    bool
	Review     string // selectedOption of the review that covered it
	Reverted   bool   // "Revert changes"
	Restored   bool   // undone by a checkpoint Restore
	MCPServer  string
	Checkpoint struct{ Original, Modified string }
}

// File, Kind and Produced of an edit (data-model.md KiroEdit).
func (c kiroCall) File() string { return c.Args.Path }

// isEdit covers the app's fs_write and str_replace, and the CLI --v2
// `write` (create, strReplace, insert).
func (c kiroCall) isEdit() bool {
	return c.Name == "fs_write" || c.Name == "str_replace" || c.Name == "write"
}

// Kind maps a Kiro edit tool onto the journal's tool vocabulary (research R2).
func (c kiroCall) Kind() string {
	if c.Name == "fs_write" || (c.Name == "write" && c.Args.Command == "create") {
		return "Write"
	}
	return "Edit"
}

// Produced is the text an edit put in the file: all of a whole-file write,
// an insert's content, and the lines of a replacement's newStr that were not
// already in oldStr. Hashing the proposal rather than the snapshot keeps
// lines a person typed during review from counting as Kiro's (research R2).
func (c kiroCall) Produced() string {
	switch {
	case c.Name == "fs_write":
		return c.Args.Text
	case c.Name == "write" && c.Args.Command != "strReplace":
		return c.Args.Content
	}
	return newLines(c.Args.OldStr, c.Args.NewStr)
}

// replaced reports whether the edit swapped oldStr for newStr.
func (c kiroCall) replaced() bool {
	return c.Name == "str_replace" || (c.Name == "write" && c.Args.Command == "strReplace")
}

// newLines returns the lines of b not present in a, in order.
func newLines(a, b string) string {
	old := map[string]bool{}
	for _, l := range strings.Split(a, "\n") {
		old[l] = true
	}
	var out []string
	for _, l := range strings.Split(b, "\n") {
		if !old[l] {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// callsOf joins every tool_call to its tool_result by toolCallId, in call
// order, and notes the model in force at each call.
func callsOf(recs []record, meta sessionMeta) []kiroCall {
	results := map[string]payload{}
	for _, r := range recs {
		if r.Payload.Type == "tool_result" {
			results[r.Payload.ToolCallID] = r.Payload
		}
	}

	reviews := reviewsOf(recs)
	reverted, restored := undoneOf(recs)
	model := meta.ModelID
	var out []kiroCall
	for _, r := range recs {
		p := r.Payload
		switch p.Type {
		case "agent_note":
			if m := noteModel(p.Content, meta); m != "" {
				model = m
			}
		case "tool_call":
			c := kiroCall{
				ToolCallID: p.ToolCallID,
				MessageID:  r.ID,
				Timestamp:  r.Timestamp,
				Name:       p.ToolName,
				Args:       p.Args,
				Model:      model,
				Review:     reviews[p.ToolCallID],
				Reverted:   reverted[p.ToolCallID],
				Restored:   restored[p.ToolCallID],
			}
			if res, ok := results[p.ToolCallID]; ok {
				c.HasResult = true
				c.Success = res.Success != nil && *res.Success
				c.MCPServer = res.Meta.Kiro.ServerName
				c.Checkpoint.Original = res.Meta.Kiro.Checkpoint.Original
				c.Checkpoint.Modified = res.Meta.Kiro.Checkpoint.Modified
			}
			out = append(out, c)
		}
	}
	return out
}

// noteModel reads "The current model is X." from an agent_note. Kiro names
// the model by display name there; when it is the session's own model the
// modelId is returned instead, so one model is not counted under two names.
func noteModel(raw json.RawMessage, meta sessionMeta) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	const marker = "The current model is "
	i := strings.LastIndex(s, marker)
	if i < 0 {
		return ""
	}
	name := s[i+len(marker):]
	if j := strings.IndexByte(name, '\n'); j >= 0 {
		name = name[:j]
	}
	// "Claude Sonnet 4.5." — the sentence's full stop, not the version's.
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name != "" && name == meta.ModelDisplay.Display && meta.ModelID != "" {
		return meta.ModelID
	}
	return name
}

// parseSince turns one app-store session into journal entries at or after
// since: one per tool call (data-model.md § Output).
//
// keyed is the optional hasher pkg/capture passes; dun passes nil.
func parseSince(path string, since time.Time, keyed adapter.LineHasher) ([]journal.Entry, error) {
	if isV2(path) {
		calls, meta, err := readV2(path)
		if err != nil {
			return nil, nil
		}
		return entriesOf(calls, meta.SessionID, since, keyed, nil), nil
	}

	recs, meta, err := readSession(path)
	if err != nil {
		// An unreadable session yields nothing rather than failing the
		// ingest (agy's precedent).
		return nil, nil
	}
	session := meta.ID
	if session == "" {
		session = filepath.Base(filepath.Dir(path))
	}
	calls := withoutResumed(path, callsOf(recs, meta))
	return entriesOf(calls, session, since, keyed, userModified(filepath.Dir(path), calls)), nil
}

// entriesOf builds one journal entry per tool call (data-model.md § Output).
func entriesOf(calls []kiroCall, session string, since time.Time, keyed adapter.LineHasher, modified map[string]bool) []journal.Entry {
	var entries []journal.Entry
	for _, c := range calls {
		if c.Timestamp.Before(since) {
			continue
		}
		e := journal.Entry{
			Timestamp: c.Timestamp,
			Agent:     AgentName,
			Session:   session,
			Event:     "tool_use",
			Tool:      c.Name,
			Outcome:   outcomeOf(c),
			Model:     c.Model,
			MCPServer: c.MCPServer,
		}
		if c.isEdit() {
			e.Tool = c.Kind()
			if c.File() != "" {
				e.File = linehash.Canonical(c.File())
			}
			if m, ok := modified[c.ToolCallID]; ok {
				e.UserModified = &m
			}
			// Lines only for a write that applied and was not undone: a
			// rejected or failed one never reached the file, and a reverted
			// or restored one left it.
			if e.File != "" && counts(c) {
				produced := c.Produced()
				e.LinesAdded = countLines(produced)
				if c.replaced() {
					e.LinesRemoved = countLines(newLines(c.Args.NewStr, c.Args.OldStr))
				}
				e.HunkHash = hunkHash(e.File, produced)
				e.LineHashes = linehash.OfText(e.File, produced)
				e.KeyedLineHashes = adapter.HashKeyed(keyed, e.File, produced)
			}
		}
		entries = append(entries, e)
	}
	return entries
}

// withoutResumed drops, from an app-store resume copy
// (<root>/<hash>/cli_<uuid>_<suffix>/messages.jsonl), the calls already in
// the CLI session it resumed (<root>/cli/<uuid>.jsonl), so they are not
// counted twice. Calls made after the resume are new and stay (research R6).
func withoutResumed(path string, calls []kiroCall) []kiroCall {
	dir := filepath.Base(filepath.Dir(path))
	rest, ok := strings.CutPrefix(dir, "cli_")
	if !ok {
		return calls
	}
	uuid, _, _ := strings.Cut(rest, "_")
	root := filepath.Dir(filepath.Dir(filepath.Dir(path)))
	orig, _, err := readV2(filepath.Join(root, "cli", uuid+".jsonl"))
	if err != nil {
		return calls // the original is gone: the copy is the only record
	}
	seen := map[string]bool{}
	for _, c := range orig {
		seen[c.ToolCallID] = true
	}
	var out []kiroCall
	for _, c := range calls {
		if !seen[c.ToolCallID] {
			out = append(out, c)
		}
	}
	return out
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return len(strings.Split(strings.TrimSuffix(s, "\n"), "\n"))
}

func hunkHash(file, produced string) string {
	sum := sha256.Sum256([]byte(file + "\x00" + produced))
	return "sha256:" + hex.EncodeToString(sum[:])
}
