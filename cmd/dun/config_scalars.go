// Author: Navjyot Nishant
// Created: 2026-08-13
// Last updated: 2026-08-13
// Description: The settings `dun config set` understands beyond agent paths.

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/navjyotnishant/whodunit/internal/config"
	"github.com/navjyotnishant/whodunit/internal/termcolor"
)

// scalarSetting is one configurable value that is not an agent path.
//
// A table rather than a switch, so `set`, `get` and the "unknown setting"
// message all read the same list. They drifted before: the report told people
// to run `dun config set monthly_spend`, which the command rejected, because
// the advice and the accepted keys were written in different places.
type scalarSetting struct {
	Key  string
	Help string

	// Get renders the current value, and Set parses and applies one.
	// Returning an error from Set rather than validating elsewhere keeps
	// the message next to the parsing that produced it.
	Get func(config.Config) string
	Set func(*config.Config, string) error
}

func scalarSettings() []scalarSetting {
	return []scalarSetting{
		{
			Key:  "backup_days",
			Help: "how many daily copies of the journal to keep (0 disables)",
			Get:  func(c config.Config) string { return strconv.Itoa(c.BackupDays) },
			Set: func(c *config.Config, v string) error {
				n, err := strconv.Atoi(v)
				if err != nil {
					return fmt.Errorf("backup_days must be a whole number, got %q", v)
				}
				if n < 0 {
					return fmt.Errorf("backup_days cannot be negative")
				}
				c.BackupDays = n
				return nil
			},
		},
		{
			Key: "retention_days",
			Help: "how long agent line hashes are kept locally after publishing " +
				"(minimum 30, the hook's lookback)",
			Get: func(c config.Config) string { return strconv.Itoa(c.RetentionDays) },
			Set: func(c *config.Config, v string) error {
				n, err := strconv.Atoi(v)
				if err != nil {
					return fmt.Errorf("retention_days must be a whole number of days, got %q", v)
				}
				// Below the hook's own lookback, pruning would delete
				// hashes a commit was about to match — silently turning an
				// intersected commit into an observed one. Refusing beats
				// accepting a value that quietly degrades attribution.
				if n < config.MinRetentionDays {
					return fmt.Errorf("retention_days must be at least %d: the commit hook "+
						"looks back %d days, and pruning inside that window would "+
						"downgrade attribution it was about to record",
						config.MinRetentionDays, config.MinRetentionDays)
				}
				c.RetentionDays = n
				return nil
			},
		},
		{
			Key: "sync.commit_lines",
			Help: "publish each commit's line hashes and file paths on sync, " +
				"so dashboards can show which committed lines an agent wrote (on/off)",
			Get: func(c config.Config) string {
				if c.Sync.CommitLinesEnabled() {
					return "on"
				}
				return "off"
			},
			Set: func(c *config.Config, v string) error {
				on, err := parseOnOff("sync.commit_lines", v)
				if err != nil {
					return err
				}
				if c.Sync == nil {
					if !on {
						return nil // off is the default; nothing to record
					}
					c.Sync = &config.SyncConfig{}
				}
				c.Sync.CommitLines = on
				return nil
			},
		},
		{
			Key: "version_check",
			Help: "whether dun may ask GitHub once a day if a newer release " +
				"exists (on/off)",
			Get: func(c config.Config) string {
				if c.VersionCheckEnabled() {
					return "on"
				}
				return "off"
			},
			Set: func(c *config.Config, v string) error {
				var on bool
				switch strings.ToLower(v) {
				case "on", "true", "yes", "1":
					on = true
				case "off", "false", "no", "0":
					on = false
				default:
					return fmt.Errorf("version_check must be on or off, got %q", v)
				}
				// Written even when it matches the default, so an explicit
				// choice survives in the file rather than reading back as
				// "never configured" — which is the difference between
				// someone deciding and someone not having looked.
				c.VersionCheck = &on
				return nil
			},
		},
	}
}

func scalarByKey(key string) (scalarSetting, bool) {
	for _, s := range scalarSettings() {
		if s.Key == key {
			return s, true
		}
	}
	return scalarSetting{}, false
}

// settingKeys lists everything `dun config set` accepts, for the error
// message someone sees after guessing wrong.
func settingKeys() string {
	keys := []string{"agent.<name>.path", "agent.<name>.enabled"}
	for _, s := range scalarSettings() {
		keys = append(keys, s.Key)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

// runConfigList prints every setting and where its value came from.
//
// The source matters as much as the value. A default and a deliberate choice
// read identically in a list of numbers, and someone checking why retention
// behaves unexpectedly needs to know whether they set it or inherited it.
func runConfigList(w io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	home, _ := config.Dir()
	c := termcolor.New(w)

	fmt.Fprintf(w, "%s\n\n", c.S(termcolor.Muted, filepath.Join(home, "config.json")))

	// Read the file itself to tell a set value from a defaulted one:
	// config.Load fills the zero values in, so the loaded struct cannot
	// answer the question on its own.
	explicit := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join(home, "config.json")); err == nil {
		var raw map[string]json.RawMessage
		if json.Unmarshal(b, &raw) == nil {
			for k := range raw {
				explicit[k] = true
			}
		}
	}

	for _, s := range scalarSettings() {
		origin := c.S(termcolor.Muted, "(default)")
		if explicit[s.Key] {
			origin = ""
		}
		fmt.Fprintf(w, "  %s %-12s %s\n",
			c.S(termcolor.Bold, fmt.Sprintf("%-16s", s.Key)), s.Get(cfg), origin)
		fmt.Fprintf(w, "  %-16s %s\n", "", c.S(termcolor.Muted, s.Help))
	}

	fmt.Fprintln(w)
	if cfg.Sync.Configured() {
		fmt.Fprintf(w, "  %s %s\n", c.S(termcolor.Bold, fmt.Sprintf("%-16s", "sync")), cfg.Sync.Redacted())
	} else {
		fmt.Fprintf(w, "  %s %s\n", c.S(termcolor.Bold, fmt.Sprintf("%-16s", "sync")),
			c.S(termcolor.Muted, "not configured — dun config datalake"))
	}

	if len(cfg.Agents) > 0 {
		fmt.Fprintln(w)
		for name, a := range cfg.Agents {
			if a.Path != "" {
				fmt.Fprintf(w, "  %s %s\n",
					c.S(termcolor.Bold, fmt.Sprintf("%-16s", "agent."+name+".path")), a.Path)
			}
			if a.Enabled != nil {
				fmt.Fprintf(w, "  %s %s\n",
					c.S(termcolor.Bold, fmt.Sprintf("%-16s", "agent."+name+".enabled")), onOff(*a.Enabled))
			}
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s\n", c.S(termcolor.Muted, "  dun config set <setting> <value>"))
	return nil
}

// settingKeysList renders the settings one per line with their help, for
// `dun config set --help`.
func settingKeysList() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%-20s %s", "agent.<name>.path",
		"where that agent keeps its transcripts"))
	fmt.Fprintf(&b, "\n  %-20s %s", "agent.<name>.enabled",
		"turn on an opt-in agent: claude-desktop, desktop-commander (on/off)")
	for _, s := range scalarSettings() {
		fmt.Fprintf(&b, "\n  %-20s %s", s.Key, s.Help)
	}
	return b.String()
}

// parseOnOff reads the spellings of a boolean setting that people type.
func parseOnOff(key, v string) (bool, error) {
	switch strings.ToLower(v) {
	case "on", "true", "yes", "1":
		return true, nil
	case "off", "false", "no", "0":
		return false, nil
	}
	return false, fmt.Errorf("%s must be on or off, got %q", key, v)
}
