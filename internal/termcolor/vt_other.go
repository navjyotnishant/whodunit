//go:build !windows

package termcolor

// enableVT is a no-op off Windows: Unix terminals interpret ANSI escapes
// without being asked.
func enableVT(uintptr) bool { return true }
