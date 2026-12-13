package hooks

import (
	"path/filepath"
	"testing"
)

func TestCheckCI(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","fastCheck":"printf f >> attempts; exit 2"}`)
	check := func(want int, args ...string) {
		t.Helper()
		// No self-reentry for drift or impact probes in a Go test binary.
		var c checkRunner
		if got := c.runCI(args); got != want {
			t.Fatalf("ci qh-check %v exited %d, want %d", args, got, want)
		}
	}
	check(0)
	check(0)
	check(0, "--again")
	if got := RunCheckCI([]string{"--fast", "--wait", "--again"}); got != 1 {
		t.Fatalf("fast check exited %d, want 1", got)
	}
	if got := checkGet(t, "attempts"); got != "xxf" {
		t.Fatalf("expected a reuse and one forced run, got %q", got)
	}
	fast := checkRows(t, root, "fast-checks")
	if len(fast) != 1 || !strict(fast[0].Get("exit"), float64(2)) {
		t.Fatal("CI changed the recorded child status")
	}

	for _, tc := range []struct {
		command string
		want    int
	}{
		{"exit 2", 1}, {"exit 3", 1}, {"exit 4", 1},
		{"test -f marker && printf 'no tests ran'", 3},
		{"test -f marker && printf 'command still running'", 4},
		{"./missing-command", 4}, {"exit 124", 4},
	} {
		checkPut(t, ".quality-harness.json", `{"check":"`+tc.command+`"}`)
		check(tc.want)
	}
	checkPut(t, ".quality-harness.json", `{"check":"exit 4"}`)
	checkRun(t, 4)
	checkPut(t, ".quality-harness.json", `{}`)
	check(4)
	check(4, "--fast")
	checkPut(t, ".quality-harness.json", "{")
	check(4)
	checkPut(t, ".quality-harness.json", `{"check":"sleep 60"}`)
	t.Setenv("QUALITY_HARNESS_CHECK_TIMEOUT", "0.1")
	check(4)
}

func TestCheckCIUsage(t *testing.T) {
	root := checkFixture(t, `{"check":"printf x >> attempts","fastCheck":"printf f >> attempts"}`)
	for _, args := range [][]string{
		{"--again", "--unknown"}, {"--fast", "extra"}, {"--fast", "--commit", "-m", "unexpected"},
		{"--baseline", checkGit(t, "write-tree")},
	} {
		if got := RunCheckCI(args); got != 2 {
			t.Fatalf("ci qh-check %v exited %d, want usage", args, got)
		}
	}
	if exists("attempts") || exists(filepath.Join(stateDir(root), "baseline.jsonl")) {
		t.Fatal("invalid CI arguments ran a command")
	}
}
