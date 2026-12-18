//go:build ignore

// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Copies a Kiro session into testdata with paths rewritten and
// prompt, reply and tool-output text redacted.
//
// Usage:
//
//	go run scrub.go -src ~/.kiro/sessions/<hash>/sess_<uuid> -dst survey-1214/store/h/sess_<uuid> \
//	    -repo ~/src/whodunit-pro [-until 2026-12-14T23:41:00Z]
//	go run scrub.go -src ~/.kiro/sessions/cli/<uuid> -dst cli-v2-resume/store/cli/<uuid> -repo …
//
// An app-store session is a directory (messages.jsonl, session.json,
// snapshots/). A CLI --v2 session is <uuid>.jsonl plus <uuid>.json; pass the
// path without the extension.
//
// Kept: args, _meta and snapshots, which the adapter reads. Rewritten: the
// repository path becomes /repo and the home directory /home/test. Redacted:
// user, assistant, session_start and tool_result content, session titles,
// and v2 text blocks.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const redacted = "<redacted>"

var (
	src   = flag.String("src", "", "session directory, or v2 session path without extension")
	dst   = flag.String("dst", "", "destination, same shape as src")
	repo  = flag.String("repo", "", "repository path to rewrite to /repo")
	until = flag.String("until", "", "drop app-store lines after this RFC 3339 time")
	snaps = flag.Bool("snapshots", true, "copy snapshots/ (off when they hold files that must not be published)")
)

func main() {
	flag.Parse()
	if *src == "" || *dst == "" || *repo == "" {
		flag.Usage()
		os.Exit(2)
	}
	var cut time.Time
	if *until != "" {
		var err error
		if cut, err = time.Parse(time.RFC3339, *until); err != nil {
			fail(err)
		}
	}
	home, _ := os.UserHomeDir()
	rw := strings.NewReplacer(strings.TrimSuffix(*repo, "/"), "/repo", home, "/home/test")

	if info, err := os.Stat(*src); err == nil && info.IsDir() {
		must(os.MkdirAll(*dst, 0o755))
		scrubLines(filepath.Join(*src, "messages.jsonl"), filepath.Join(*dst, "messages.jsonl"), rw, cut, redactApp)
		scrubFile(filepath.Join(*src, "session.json"), filepath.Join(*dst, "session.json"), rw, redactTitle)
		if *snaps {
			copySnapshots(filepath.Join(*src, "snapshots"), filepath.Join(*dst, "snapshots"))
		}
		return
	}
	must(os.MkdirAll(filepath.Dir(*dst), 0o755))
	scrubLines(*src+".jsonl", *dst+".jsonl", rw, time.Time{}, redactText)
	scrubFile(*src+".json", *dst+".json", rw, func(v any) { redactTitle(v); redactText(v) })
}

func scrubLines(in, out string, rw *strings.Replacer, cut time.Time, redact func(any)) {
	f, err := os.Open(in)
	must(err)
	defer f.Close()
	var b bytes.Buffer
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var v any
		if json.Unmarshal(sc.Bytes(), &v) != nil {
			continue
		}
		if !cut.IsZero() {
			if m, ok := v.(map[string]any); ok {
				if ts, _ := m["timestamp"].(string); ts != "" {
					if t, err := time.Parse(time.RFC3339, ts); err == nil && t.After(cut) {
						continue
					}
				}
			}
		}
		redact(v)
		b.WriteString(rw.Replace(encode(v)))
		b.WriteByte('\n')
	}
	must(sc.Err())
	must(os.WriteFile(out, b.Bytes(), 0o644))
}

func scrubFile(in, out string, rw *strings.Replacer, redact func(any)) {
	data, err := os.ReadFile(in)
	must(err)
	var v any
	must(json.Unmarshal(data, &v))
	redact(v)
	must(os.WriteFile(out, []byte(rw.Replace(encode(v))+"\n"), 0o644))
}

// redactApp blanks the content of payloads that carry prose or tool output.
func redactApp(v any) {
	m, _ := v.(map[string]any)
	p, _ := m["payload"].(map[string]any)
	switch p["type"] {
	case "user", "assistant", "session_start", "tool_result":
		if _, ok := p["content"]; ok {
			p["content"] = redacted
		}
	}
}

func redactTitle(v any) {
	if m, ok := v.(map[string]any); ok {
		if _, ok := m["title"]; ok {
			m["title"] = redacted
		}
	}
}

// redactText blanks every v2 {kind: "text", data: …} block, wherever it is.
func redactText(v any) {
	switch t := v.(type) {
	case map[string]any:
		if t["kind"] == "text" {
			if _, ok := t["data"].(string); ok {
				t["data"] = redacted
			}
		}
		for _, x := range t {
			redactText(x)
		}
	case []any:
		for _, x := range t {
			redactText(x)
		}
	}
}

// copySnapshots copies snapshot files byte for byte so each .hash still
// matches its content.
func copySnapshots(from, to string) {
	if _, err := os.Stat(from); err != nil {
		return
	}
	must(filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	}))
}

func encode(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	must(enc.Encode(v))
	return strings.TrimSuffix(b.String(), "\n")
}

func must(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "scrub:", err)
	os.Exit(1)
}
