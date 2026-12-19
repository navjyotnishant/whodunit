// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Summarises a Kiro session's engagement, timing, autonomy and
// credits, never its content.

package kiro

import (
	"path/filepath"
	"time"

	"github.com/navjyotnishant/whodunit/internal/journal"
)

// parseSessionActivity summarises one session (NAV-55, data-model.md §
// Output: journal.Session). Token fields stay nil: Kiro reports credits,
// not tokens, and a zero would read as "free" (NAV-21).
func parseSessionActivity(path string, since time.Time) ([]journal.Session, error) {
	if isV2(path) {
		return v2Activity(path, since)
	}
	recs, meta, err := readSession(path)
	if err != nil || len(recs) == 0 {
		return nil, nil
	}
	s := journal.Session{
		Session:        meta.ID,
		Agent:          AgentName,
		PermissionMode: permissionMode(meta),
	}
	if s.Session == "" {
		s.Session = filepath.Base(filepath.Dir(path))
	}

	var credits float64
	var duration int64
	sawCredits, sawTiming := false, false
	for _, r := range recs {
		if !r.Timestamp.IsZero() {
			if s.FirstSeen.IsZero() || r.Timestamp.Before(s.FirstSeen) {
				s.FirstSeen = r.Timestamp
			}
			if r.Timestamp.After(s.LastSeen) {
				s.LastSeen = r.Timestamp
			}
		}
		switch r.Payload.Type {
		case "user":
			s.UserMessages++
		case "assistant":
			s.AgentMessages++
		case "usage_summary":
			sawTiming = true
			duration += r.Payload.ElapsedTime
			for _, t := range r.Payload.PromptTurnSummaries {
				if t.Unit == "credit" {
					sawCredits = true
					credits += t.Usage
				}
			}
		}
	}
	if s.LastSeen.Before(since) {
		return nil, nil
	}

	calls := withoutResumed(path, callsOf(recs, meta))
	countCalls(&s, calls)
	if sawTiming {
		s.DurationMS = &duration
	}
	if sawCredits {
		s.Credits = &credits
	}
	s.Model = meta.ModelID
	if n := len(calls); n > 0 && calls[n-1].Model != "" {
		s.Model = calls[n-1].Model
	}
	return []journal.Session{s}, nil
}

// v2Activity summarises a Kiro CLI --v2 session. The format records no
// credits and no timing, so both stay nil.
func v2Activity(path string, since time.Time) ([]journal.Session, error) {
	calls, meta, err := readV2(path)
	if err != nil {
		return nil, nil
	}
	s := journal.Session{
		Session:       meta.SessionID,
		Agent:         AgentName,
		FirstSeen:     meta.CreatedAt,
		LastSeen:      meta.UpdatedAt,
		UserMessages:  meta.prompts,
		AgentMessages: meta.replies,
		Model:         meta.SessionState.RTSModelState.ModelInfo.ModelID,
	}
	if s.LastSeen.IsZero() {
		s.LastSeen = s.FirstSeen
	}
	if s.LastSeen.Before(since) {
		return nil, nil
	}
	countCalls(&s, calls)
	return []journal.Session{s}, nil
}

func countCalls(s *journal.Session, calls []kiroCall) {
	tools := map[string]bool{}
	for _, c := range calls {
		s.ToolCalls++
		tools[c.Name] = true
		if c.MCPServer != "" {
			s.MCPCalls++
		}
	}
	s.DistinctTools = len(tools)
}

// permissionMode is how much autonomy the session ran with (research R7):
// headless for the CLI's non-interactive runs, autopilot when writes apply
// without review, supervised when each write is reviewed.
func permissionMode(m sessionMeta) string {
	switch {
	case m.Meta.Kiro.NonInteractive:
		return "headless"
	case m.Autopilot:
		return "autopilot"
	}
	return "supervised"
}
