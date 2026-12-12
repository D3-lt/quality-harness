package gates

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestArchSymbolReachability(t *testing.T) {
	dir := fixture(t)
	check := filepath.Join(dir, "architecture.md")
	source := filepath.Join(dir, "sep_test.go")
	const rule = "## Concept Ownership (DRY)\n\nConcept | Owner | Check\n---|---|---\npaths | `sep.go` | `TestGuard`\n"
	put(t, check, rule)
	out, _ := invoke(t, 1, "arch-lint", check)
	has(t, out, "appears nowhere in the repo")
	put(t, source, `func TestGuard(t *testing.T) {
 if strings.HasPrefix(s, "//"){return}
 t.Errorf("real")
}`)
	invoke(t, 0, "arch-lint", check)
	put(t, source, `func TestGuard(t *testing.T) {
 s := "//"
 // t.Error("not reached")
}
func TestOther(t *testing.T){ t.Fatal("real") }`)
	out, _ = invoke(t, 1, "arch-lint", check)
	has(t, out, "no failure call is reachable")
	put(t, source, `func TestGuard(t *testing.T){ verify(t) }
func verify(t *testing.T) { t.Fatalf("bad") }`)
	invoke(t, 0, "arch-lint", check)
	put(t, check, rule+"unknown | other | `go test ./nowhere/...`\n")
	out, _ = invoke(t, 1, "arch-lint", check)
	has(t, out, "path './nowhere/...' does not exist")
}

func TestArchStaging(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	dir := fixture(t)
	check := filepath.Join(dir, "architecture.md")
	put(t, check, "## Dependency Contracts\n\n| A | Check |\n|---|---|\n| alpha | `TestGuard` |\n")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s (%v)", args, data, err)
		}
	}
	git("init", "-q")
	put(t, filepath.Join(dir, "guard_test.go"), "func TestGuard(t *testing.T){t.Error()}")
	out, _ := invoke(t, 1, "arch-lint", check)
	has(t, out, "appears nowhere in the repo")
	git("add", "guard_test.go")
	invoke(t, 0, "arch-lint", check)
}
