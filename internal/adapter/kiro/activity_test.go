package kiro

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func usage(t *testing.T, id string, elapsed int64, credits ...float64) string {
	turns := []map[string]any{}
	for _, c := range credits {
		turns = append(turns, map[string]any{"unit": "credit", "unitPlural": "credits", "usage": c})
	}
	return line(t, id, "2026-12-17T10:00:05Z", map[string]any{
		"type": "usage_summary", "promptTurnSummaries": turns, "elapsedTime": elapsed,
	})
}

// T039: credits and duration are summed over turns, tokens stay nil, and
// the permission mode follows the session's settings.
func TestSessionActivity(t *testing.T) {
	root := t.TempDir()
	p := writeSession(t, root,
		line(t, "u1", "2026-12-17T10:00:00Z", map[string]any{"type": "user", "content": "x"}),
		write(t, "w1", "package a\n"), result(t, "w1", true),
		call(t, "m1", "list_issues", map[string]any{}),
		line(t, "m1-result", "2026-12-17T10:00:02Z", map[string]any{
			"type": "tool_result", "toolCallId": "m1", "success": true,
			"_meta": map[string]any{"kiro": map[string]any{"serverName": "linear"}},
		}),
		line(t, "a1", "2026-12-17T10:00:03Z", map[string]any{"type": "assistant", "content": "y"}),
		usage(t, "s1", 1000, 0.02, 0.04),
		usage(t, "s2", 500, 0.05),
	)
	got, err := parseSessionActivity(p, time.Time{})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	s := got[0]
	if s.Credits == nil || *s.Credits < 0.1099 || *s.Credits > 0.1101 {
		t.Errorf("credits = %v, want 0.11", s.Credits)
	}
	if s.DurationMS == nil || *s.DurationMS != 1500 {
		t.Errorf("duration = %v, want 1500", s.DurationMS)
	}
	if s.InputTokens != nil || s.OutputTokens != nil || s.CacheReadTokens != nil ||
		s.CacheWriteTokens != nil || s.ReasoningTokens != nil {
		t.Error("token fields set; Kiro reports credits, not tokens")
	}
	if s.UserMessages != 1 || s.AgentMessages != 1 || s.ToolCalls != 2 || s.DistinctTools != 2 || s.MCPCalls != 1 {
		t.Errorf("counts = %+v", s)
	}
	if s.Model != "qwen3-coder-next" || s.PermissionMode != "supervised" || s.Agent != "kiro" {
		t.Errorf("model/mode/agent = %q/%q/%q", s.Model, s.PermissionMode, s.Agent)
	}

	for meta, want := range map[string]string{
		`{"id":"sess_test","autopilot":true}`:                                          "autopilot",
		`{"id":"sess_test","_meta":{"kiro":{"nonInteractive":true}}}`:                  "headless",
		`{"id":"sess_test","autopilot":true,"_meta":{"kiro":{"nonInteractive":true}}}`: "headless",
	} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(p), "session.json"), []byte(meta), 0o600); err != nil {
			t.Fatal(err)
		}
		got, _ := parseSessionActivity(p, time.Time{})
		if got[0].PermissionMode != want {
			t.Errorf("%s: mode = %q, want %q", meta, got[0].PermissionMode, want)
		}
	}
}

// No usage_summary: credits and duration are not measured, so nil.
func TestNoUsageIsNil(t *testing.T) {
	p := writeSession(t, t.TempDir(), write(t, "w1", "package a\n"), result(t, "w1", true))
	got, _ := parseSessionActivity(p, time.Time{})
	if got[0].Credits != nil || got[0].DurationMS != nil {
		t.Errorf("credits %v duration %v, want nil", got[0].Credits, got[0].DurationMS)
	}
}

// v2 sessions report neither credits nor timing.
func TestV2ActivityHasNoCredits(t *testing.T) {
	p := writeV2(t, t.TempDir(), "u1",
		v2Use(t, "c1", "shell", map[string]any{"command": "ls"}),
		v2Result(t, "c1", "success", ""),
	)
	got, _ := parseSessionActivity(p, time.Time{})
	if len(got) != 1 || got[0].Credits != nil || got[0].DurationMS != nil || got[0].ToolCalls != 1 || got[0].UserMessages != 1 {
		t.Errorf("v2 activity = %+v", got)
	}
}
