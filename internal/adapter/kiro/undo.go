// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Links Kiro's reviews, reverts and checkpoint restores to the
// tool calls they decided or undid.

package kiro

import "strings"

// Outcome values, the journal's vocabulary (NAV-54; the strings in
// internal/adapter/claudecode/outcome.go).
const (
	outcomeAccepted = "accepted"
	outcomeRejected = "rejected"
	outcomeFailed   = "failed"
	outcomeUnknown  = "unknown"
)

// reviewsOf maps a tool call to the option chosen in the review that
// covered it (data-model.md KiroEdit.Review).
//
// A file-write review (Autopilot off) lists its calls in
// _meta.kiro.files[].toolCallId. A shell approval names one call in its own
// id, run_command_<toolCallId>.
func reviewsOf(recs []record) map[string]string {
	covers := map[string][]string{}
	out := map[string]string{}
	for _, r := range recs {
		p := r.Payload
		switch p.Type {
		case "pending_interaction":
			var ids []string
			for _, f := range p.Meta.Kiro.Files {
				ids = append(ids, f.ToolCallID)
			}
			if len(ids) == 0 {
				ids = []string{strings.TrimPrefix(p.ToolCallID, "run_command_")}
			}
			covers[p.ToolCallID] = ids
		case "interaction_resolved":
			for _, id := range covers[p.ToolCallID] {
				out[id] = p.SelectedOption
			}
		}
	}
	return out
}

// undoneOf returns the calls a person undid: by "Revert changes"
// (tool_revert, KiroEdit.Reverted), and by a checkpoint Restore (a
// checkpoint_revert tombstone, KiroEdit.Restored).
//
// A restore rewinds the conversation to effectiveFromMessageId, so every
// call from that message up to the tombstone is undone. Calls after the
// tombstone line happened after the restore and stand. Order is the order
// of lines in messages.jsonl.
func undoneOf(recs []record) (reverted, restored map[string]bool) {
	reverted, restored = map[string]bool{}, map[string]bool{}
	index := map[string]int{}
	for i, r := range recs {
		if _, seen := index[r.ID]; !seen {
			index[r.ID] = i
		}
	}
	for i, r := range recs {
		p := r.Payload
		switch {
		case p.Type == "tool_revert":
			reverted[p.ToolCallID] = true
		case p.Type == "tombstone" && p.Kind == "checkpoint_revert":
			from, ok := index[p.EffectiveFromMessageID]
			if !ok {
				continue
			}
			for _, c := range recs[from:i] {
				if c.Payload.Type == "tool_call" {
					restored[c.Payload.ToolCallID] = true
				}
			}
		}
	}
	return reverted, restored
}

// outcomeOf applies data-model.md § KiroEdit's state transitions. A review
// answered reject wins: the write never happened, whatever result followed.
// A successful call with no recorded review is unknown rather than accepted,
// because no human decision was recorded (FR-006, research R4).
func outcomeOf(c kiroCall) string {
	switch {
	case isReject(c.Review):
		return outcomeRejected
	case c.HasResult && !c.Success:
		return outcomeFailed
	case c.HasResult && isAccept(c.Review):
		return outcomeAccepted
	}
	return outcomeUnknown
}

// counts reports whether a call's lines are Kiro's in the file: it applied,
// and nobody undid it. A reverted or restored write keeps its outcome, since
// the accept did happen, but carries no lines.
func counts(c kiroCall) bool {
	o := outcomeOf(c)
	return (o == outcomeAccepted || o == outcomeUnknown) && !c.Reverted && !c.Restored
}

func isAccept(opt string) bool { return opt == "accept" || opt == "always-accept" }

func isReject(opt string) bool { return strings.HasPrefix(opt, "reject") }
