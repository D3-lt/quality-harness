//go:build unix

package lint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"adrlint/corpus"
)

const fixtureADR = "docs/adr/ADR-001-cart-totals-are-integer-cents.md"

// special lints a copy of the code-done-without-mutant fixture, committed, after `after` has put a FIFO in it.
// A FIFO cannot be carried by git, so it is made here, after the commit.
func special(t *testing.T, after func(dir string)) command {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../../docs/port/golden/negative/code-done-without-mutant")); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	after(dir)
	t.Chdir(dir)
	return newShared(corpus.Real{}).lint(lintIn{Args: []string{fixtureADR}})
}

func mkfifo(t *testing.T, p string) {
	t.Helper()
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skip("no FIFO here: " + err.Error())
	}
}

func wantRefusal(t *testing.T, c command) {
	t.Helper()
	if c.Code != 2 || !strings.Contains(c.Text, "could not run") || !strings.Contains(c.Text, "not a regular file") {
		t.Fatalf("want exit 2 could not run, got exit %d: %s", c.Code, c.Text)
	}
}

// spec_ids: a FIFO named by the Spec: header ends the run with exit 2, as Python's refuse_special does.
func TestSpecFifoIsRefused(t *testing.T) {
	c := special(t, func(dir string) {
		adr := filepath.Join(dir, fixtureADR)
		b, err := os.ReadFile(adr)
		if err != nil {
			t.Fatal(err)
		}
		b = []byte(strings.Replace(string(b), "**Owner:**", "**Spec:** spec.fifo\n**Owner:**", 1))
		if err := os.WriteFile(adr, b, 0o644); err != nil {
			t.Fatal(err)
		}
		mkfifo(t, filepath.Join(dir, "docs/adr/spec.fifo"))
	})
	wantRefusal(t, c)
}

// check_tests_exist: a FIFO named by a Tests row ends the run with exit 2, not an "unproven" finding.
func TestTestsRowFifoIsRefused(t *testing.T) {
	c := special(t, func(dir string) {
		p := filepath.Join(dir, "internal/cart/cart_test.go")
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		mkfifo(t, p)
	})
	wantRefusal(t, c)
}
