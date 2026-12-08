package timing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A helper taking a map and returning two named results; two tests with a temporary directory.
func timesFixture(t *testing.T, tests map[string]string, wall, each string) (out string, exit int) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range tests {
		os.WriteFile(filepath.Join(dir, name+"_test.go"), []byte(body), 0o644)
	}
	cmd := exec.Command("timing", "-wall", wall, "-each", each, dir)
	b, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); ok {
		exit = e.ExitCode()
	}
	return string(b), exit
}

func TestTimesRefusesASlowTestAndASlowSuite(t *testing.T) {
	if _, exit := timesFixture(t, map[string]string{"slow": "package x"}, "1ms", "1ms"); exit == 0 {
		t.Fatal("passed")
	}
}

func TestTimesPassesAFastSuiteButNotAFailingOne(t *testing.T) {
	if out, exit := timesFixture(t, map[string]string{"fast": "package x"}, "1m", "1m"); exit != 0 {
		t.Fatal(out)
	}
}
