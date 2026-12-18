// Author: Navjyot Nishant
// Created: 2026-12-18
// Last updated: 2026-12-18
// Description: Registers Kiro (the Kiro app and Kiro CLI) with the adapter
// registry.

// Package kiro adapts Kiro's local session stores into journal entries.
//
// The Kiro app and Kiro CLI's default engine share one store,
// ~/.kiro/sessions/<hash>/sess_<uuid>/messages.jsonl: one
// {id, payload, timestamp} record per line. Edits are fs_write (whole-file
// text) and str_replace (oldStr/newStr) tool calls, each answered by a
// tool_result carrying success.
//
// A session's workspace is not the repository it edits (sessions opened on
// one checkout wrote into another), so a session is matched to a repository
// by the paths it wrote, as agy does. See docs/adapters/agent-support.md
// § Kiro and specs/001-kiro-adapter.
package kiro

import (
	"time"

	"github.com/navjyotnishant/whodunit/internal/adapter"
	"github.com/navjyotnishant/whodunit/internal/journal"
)

// AgentName is the agent identifier in trailers, the journal and config.
const AgentName = "kiro"

// Adapter exposes this package through the adapter.Adapter contract.
type Adapter struct{}

func (Adapter) Name() string { return AgentName }

func (Adapter) Root() string { return SessionsRoot() }

// SessionDir is the sessions root, not a per-repository directory: Kiro
// files sessions by a hash of the window, which says nothing about the
// repository a session wrote into.
func (Adapter) SessionDir(string) string { return SessionsRoot() }

func (Adapter) SessionFiles(cwd string) ([]string, error) { return SessionFiles(cwd) }

func (Adapter) ParseSince(path string, since time.Time) ([]journal.Entry, error) {
	return parseSince(path, since, nil)
}

// ParseSessionActivity is not implemented yet (User Story 5). Returning
// nothing rather than zeros keeps a missing measurement from reading as a
// real zero (NAV-21).
func (Adapter) ParseSessionActivity(string, time.Time) ([]journal.Session, error) {
	return nil, nil
}

func init() {
	adapter.Register(Adapter{})
	adapter.RegisterKeyed(AgentName, parseSince)
}
