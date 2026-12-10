//go:build windows

package termcolor

import (
	"os"
	"testing"
)

// A handle that is not a console has no mode to set. enableVT must say
// so rather than claim success, or color would be emitted to something that
// prints the escapes as text (WHO-264).
func TestEnableVTRefusesANonConsoleHandle(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	if enableVT(w.Fd()) {
		t.Error("enableVT reported success on a pipe")
	}
}
