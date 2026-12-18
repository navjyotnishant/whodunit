package kiro

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// T048 (SC-005): parsing runs on the commit path, so a 500-write session must
// cost about what an equivalent Claude Code transcript does. Compare with
//
//	go test -bench . -benchmem ./internal/adapter/kiro ./internal/adapter/claudecode
//
// Scaled like claudecode's benchmarks: growth, not a wall-clock budget.
func BenchmarkParseSince(b *testing.B) {
	for _, writes := range []int{50, 500, 5000} {
		p := writeBenchSession(b, writes)
		b.Run(fmt.Sprintf("writes=%d", writes), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				entries, err := parseSince(p, time.Time{}, nil)
				if err != nil {
					b.Fatal(err)
				}
				if len(entries) != writes {
					b.Fatalf("parsed %d entries, want %d", len(entries), writes)
				}
			}
		})
	}
}

func BenchmarkParseSessionActivity(b *testing.B) {
	p := writeBenchSession(b, 500)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := parseSessionActivity(p, time.Time{}); err != nil {
			b.Fatal(err)
		}
	}
}

// writeBenchSession writes an app-store session of n accepted fs_write and
// str_replace calls, alternating, each with its result.
func writeBenchSession(b *testing.B, n int) string {
	b.Helper()
	dir := filepath.Join(b.TempDir(), "h", "sess_bench")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	var sb strings.Builder
	for i := 0; i < n; i++ {
		ts := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		path := fmt.Sprintf("/repo/pkg/f%d.go", i%40)
		args := fmt.Sprintf(`{"path":%q,"text":"package pkg\n\nfunc F%d() int {\n\treturn %d\n}\n"}`, path, i, i)
		tool := "fs_write"
		if i%2 == 1 {
			tool = "str_replace"
			args = fmt.Sprintf(`{"path":%q,"oldStr":"return %d","newStr":"return %d\n\t// edited %d"}`, path, i-1, i, i)
		}
		fmt.Fprintf(&sb, `{"id":"c%d","timestamp":%q,"payload":{"type":"tool_call","toolCallId":"t%d","toolName":%q,"args":%s}}`+"\n", i, ts, i, tool, args)
		fmt.Fprintf(&sb, `{"id":"r%d","timestamp":%q,"payload":{"type":"tool_result","toolCallId":"t%d","success":true,"content":"ok"}}`+"\n", i, ts, i)
	}
	p := filepath.Join(dir, "messages.jsonl")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.json"), []byte(`{"id":"sess_bench","modelId":"m"}`), 0o600); err != nil {
		b.Fatal(err)
	}
	return p
}
