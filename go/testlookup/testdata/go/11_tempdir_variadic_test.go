package archive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func dump(t *testing.T, db interface{ Lines() []string }, filters ...string) string {
	t.Helper()
	var b strings.Builder
	for _, l := range db.Lines() {
		for _, f := range filters {
			if strings.Contains(l, f) {
				b.WriteString(l + "\n")
			}
		}
	}
	return b.String()
}

func box(t *testing.T, batch bool) *Box {
	return Open(filepath.Join(t.TempDir(), "box"), batch)
}

func TestBatchWritesAgreeWithSingleWrites(t *testing.T) {
	a, b := box(t, true), box(t, false)
	a.Put("x", "1")
	b.Put("x", "1")
	if dump(t, a, "x") != dump(t, b, "x") {
		t.Fatal("differ")
	}
}

func TestBatchWritesParseAFixedNumberOfStatements(t *testing.T) {
	a := box(t, true)
	if _, err := os.Stat(a.Path()); err != nil {
		t.Fatal(err)
	}
	if a.Statements() != 2 {
		t.Fatal(a.Statements())
	}
}
