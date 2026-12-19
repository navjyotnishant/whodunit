// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Reads Kiro CLI --v2 sessions (~/.kiro/sessions/cli/<uuid>.jsonl)
// into tool calls.

package kiro

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// v2Meta is the parts of <uuid>.json the adapter uses (data-model.md § CLI
// --v2 store).
type v2Meta struct {
	SessionID    string    `json:"session_id"`
	Cwd          string    `json:"cwd"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	SessionState struct {
		RTSModelState struct {
			ModelInfo struct {
				ModelID string `json:"model_id"`
			} `json:"model_info"`
		} `json:"rts_model_state"`
	} `json:"session_state"`

	// Counted while reading; message text is never kept.
	prompts, replies int
}

// v2Line is one {version, kind, data} record.
type v2Line struct {
	Kind string `json:"kind"`
	Data struct {
		Content []struct {
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		} `json:"content"`
		Results map[string]struct {
			Tool struct {
				Kind struct {
					Mcp *struct {
						ServerName string `json:"serverName"`
					} `json:"Mcp"`
				} `json:"kind"`
			} `json:"tool"`
		} `json:"results"`
		Meta struct {
			Timestamp int64 `json:"timestamp"`
		} `json:"meta"`
	} `json:"data"`
}

type v2ToolUse struct {
	ToolUseID string   `json:"toolUseId"`
	Name      string   `json:"name"`
	Input     toolArgs `json:"input"`
}

type v2ToolResult struct {
	ToolUseID string `json:"toolUseId"`
	Status    string `json:"status"`
}

// isV2 reports whether path is a CLI --v2 session: <root>/cli/<uuid>.jsonl.
func isV2(path string) bool {
	return filepath.Base(filepath.Dir(path)) == "cli" && strings.HasSuffix(path, ".jsonl")
}

// readV2 decodes a --v2 session into tool calls, in order. A call takes the
// time of the prompt it answered, the only clock the format records; before
// any prompt, the session's creation time. A malformed line is skipped.
func readV2(path string) ([]kiroCall, v2Meta, error) {
	var meta v2Meta
	if b, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".json"); err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	if meta.SessionID == "" {
		meta.SessionID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	model := meta.SessionState.RTSModelState.ModelInfo.ModelID

	f, err := os.Open(path)
	if err != nil {
		return nil, meta, err
	}
	defer f.Close()

	var calls []kiroCall
	index := map[string]int{}
	ts := meta.CreatedAt
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var l v2Line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch l.Kind {
		case "Prompt":
			meta.prompts++
			if l.Data.Meta.Timestamp > 0 {
				ts = time.Unix(l.Data.Meta.Timestamp, 0).UTC()
			}
		case "AssistantMessage":
			meta.replies++
			for _, c := range l.Data.Content {
				var u v2ToolUse
				if c.Kind != "toolUse" || json.Unmarshal(c.Data, &u) != nil {
					continue
				}
				index[u.ToolUseID] = len(calls)
				calls = append(calls, kiroCall{
					ToolCallID: u.ToolUseID,
					Timestamp:  ts,
					Name:       u.Name,
					Args:       u.Input,
					Model:      model,
				})
			}
		case "ToolResults":
			for _, c := range l.Data.Content {
				var r v2ToolResult
				if c.Kind != "toolResult" || json.Unmarshal(c.Data, &r) != nil {
					continue
				}
				i, ok := index[r.ToolUseID]
				if !ok {
					continue
				}
				calls[i].HasResult = true
				calls[i].Success = r.Status == "success"
				if r.Status == "denied" {
					calls[i].Review = "reject"
				}
				if res, ok := l.Data.Results[r.ToolUseID]; ok && res.Tool.Kind.Mcp != nil {
					calls[i].MCPServer = res.Tool.Kind.Mcp.ServerName
				}
			}
		}
	}
	return calls, meta, sc.Err()
}
