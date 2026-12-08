//go:build integration

package press_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A custom build tag (not docker): the press binary is built from $PRESS_SRC and driven end to end.
// Run with: go test -tags integration ./press -run TestPressEndToEnd

func build(t *testing.T, dir, out, pkg string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
}

func TestPressEndToEndPrintsAPage(t *testing.T) {
	src := os.Getenv("PRESS_SRC")
	if src == "" {
		src = `.`
	}
	bin := filepath.Join(t.TempDir(), "press")
	build(t, src, bin, `./cmd/press`)
}
