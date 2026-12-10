// Author: Navjyot Nishant
// Created: 2026-12-09
// Last updated: 2026-12-09
// Description: Turns on ANSI escape handling for a Windows console, or
// reports that it cannot be turned on.

//go:build windows

package termcolor

import "golang.org/x/sys/windows"

// enableVT asks the console behind fd to interpret ANSI escape sequences.
//
// Windows Terminal and VS Code have this on already. The classic console
// host that Windows PowerShell 5.1 opens in does not: it prints the escapes
// as text, so every styled word arrives wrapped in ←[38;5;244m (WHO-264).
// Go does not set the mode for us, so it is set here, once per Writer.
//
// False when the mode cannot be read or set — a pre-Windows 10 console, or
// a handle that is not a console at all. Plain text is the honest answer
// there; escapes the console will not render are worse than no color.
func enableVT(fd uintptr) bool {
	h := windows.Handle(fd)
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return true
	}
	return windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
