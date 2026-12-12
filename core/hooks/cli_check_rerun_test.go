package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// A forced run must never silently fall back to the previous pass if the
// interruption or failure cannot be appended to the ledger.
func TestCheckCLIReadOnlyRerun(t *testing.T) {
	for _, tc := range []struct {
		name, ledger string
		args         []string
	}{
		{"again", "checks", []string{"--again"}},
		{"environment", "checks", nil},
		{"fast", "fast-checks", []string{"--fast"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","fastCheck":"test -f marker && printf x >> attempts"}`)
			checkRun(t, 0, tc.args...)
			if tc.name == "environment" {
				t.Setenv("QUALITY_HARNESS_CHECK_AGAIN", "1")
			}
			ledger := filepath.Join(stateDir(root), tc.ledger+".jsonl")
			if err := os.Chmod(ledger, 0400); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(ledger, 0600) })
			if f, err := os.OpenFile(ledger, os.O_WRONLY|os.O_APPEND, 0); err == nil {
				f.Close()
				t.Skip("this account can still write a read-only file")
			}
			checkRun(t, 2, tc.args...)
			if checkGet(t, "attempts") != "x" || len(checkRows(t, root, tc.ledger)) != 1 {
				t.Fatal("started a rerun without first superseding the pass")
			}
		})
	}
}
