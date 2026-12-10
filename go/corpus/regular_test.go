//go:build unix

package corpus

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO with no writer must be refused, never opened: opening it blocks the reader until it is killed.
func TestRealReadFileRefusesFifo(t *testing.T) {
	p := filepath.Join(t.TempDir(), "T1-locked.md")
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skip("no FIFO here: " + err.Error())
	}
	_, err := Real{}.ReadFile(ReadFileIn{Path: p})
	if !errors.Is(err, ErrNotRegular) {
		t.Fatalf("want ErrNotRegular, got %v", err)
	}
}
