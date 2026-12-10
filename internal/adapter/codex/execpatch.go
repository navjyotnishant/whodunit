// Author: Navjyot Nishant
// Created: 2026-12-10
// Last updated: 2026-12-10
// Description: Finds apply_patch calls inside Codex code-mode `exec` scripts (WHO-222).

package codex

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Codex 0.176 ("code mode") records every tool call as one custom_tool_call
// named "exec" whose input is a JavaScript program. An edit arrives as
// tools.apply_patch("*** Begin Patch…") somewhere inside it, so matching on
// the call's name alone saw no edits at all.
//
// Only the string literal passed straight to tools.apply_patch is read. The
// rest of the script — shell command lines included — is never looked at,
// for the same reason the plain exec_command input is not (NAV-25).
const applyPatchCall = "tools.apply_patch("

// nestedApplyPatches returns the patch text of every tools.apply_patch call
// in js whose argument is a string literal.
//
// An argument that is not a literal — a variable, a concatenation, a
// template with ${…} — is skipped rather than guessed at: its text cannot
// be known without running the script.
func nestedApplyPatches(js string) []string {
	var out []string
	for {
		i := strings.Index(js, applyPatchCall)
		if i < 0 {
			return out
		}
		js = strings.TrimLeft(js[i+len(applyPatchCall):], " \t\r\n")
		if s, rest, ok := jsStringLiteral(js); ok {
			out = append(out, s)
			js = rest
		}
	}
}

// parsePatches parses several apply_patch envelopes as one list of files.
func parsePatches(patches []string) []FilePatch {
	var out []FilePatch
	for _, p := range patches {
		out = append(out, parsePatch(p)...)
	}
	return out
}

// jsStringLiteral decodes the JavaScript string literal at the start of s and
// returns it with the remainder of s.
func jsStringLiteral(s string) (string, string, bool) {
	if s == "" {
		return "", s, false
	}
	quote := s[0]
	if quote != '"' && quote != '\'' && quote != '`' {
		return "", s, false
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == quote:
			return b.String(), s[i+1:], true
		case quote == '`' && c == '$' && i+1 < len(s) && s[i+1] == '{':
			return "", s, false // interpolated: text unknowable
		case c != '\\':
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch e := s[i]; e {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case '0':
			b.WriteByte(0)
		case '\n':
			// line continuation: contributes nothing
		case 'x':
			if r, ok := hexRune(s, i+1, 2); ok {
				b.WriteRune(r)
				i += 2
			}
		case 'u':
			if i+1 < len(s) && s[i+1] == '{' {
				if end := strings.IndexByte(s[i:], '}'); end > 0 {
					// An out-of-range code point is dropped whole,
					// braces included, rather than left half-decoded.
					if r, ok := hexRune(s, i+2, end-2); ok {
						b.WriteRune(r)
					}
					i += end
				}
			} else if r, ok := hexRune(s, i+1, 4); ok {
				b.WriteRune(r)
				i += 4
			}
		default:
			b.WriteByte(e) // \" \' \` \\ and any other escaped character
		}
	}
	return "", s, false // unterminated
}

func hexRune(s string, at, n int) (rune, bool) {
	if n <= 0 || at+n > len(s) {
		return 0, false
	}
	// Bounded before the conversion: a \u{…} escape can name a value past
	// the largest code point, which rune() would wrap rather than reject.
	v, err := strconv.ParseUint(s[at:at+n], 16, 32)
	if err != nil || v > utf8.MaxRune || !utf8.ValidRune(rune(v)) {
		return 0, false
	}
	return rune(v), true
}

// execOutcome classifies an exec script's output for the patches inside it.
//
// The script reports "Script completed" when it ran to the end and "Script
// failed" when something inside it threw — which is what a nested
// apply_patch does when it cannot apply. A completed script therefore means
// its awaited patches landed, whether or not it printed apply_patch's own
// success text.
//
// ponytail: one outcome per exec, shared by every patch in it. A script
// that catches a failed patch's error and carries on would mark that patch
// accepted; split per call if Codex starts logging nested results.
func execOutcome(output string) Outcome {
	if output == "" {
		return OutcomeUnknown
	}
	if o := classify(output); o != OutcomeFailed {
		return o
	}
	if strings.Contains(output, "Script completed") {
		return OutcomeAccepted
	}
	return OutcomeFailed
}
