package hooks

import (
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCheckCLIRunningLease(t *testing.T) {
	checkFixture(t, `{"check":"test -f marker && cat \"$QUALITY_HARNESS_LEASE_DIR\"/*.json > attempts"}`)
	checkRun(t, 0)
	lease, err := checkReadObject("attempts")
	if err != nil {
		t.Fatal(err)
	}
	pid, ok := lease.Get("child").(float64)
	if !ok || pid <= 0 || !strict(lease.Get("state"), "running") || runtime.GOOS != "windows" && !strict(lease.Get("group"), pid) {
		t.Fatal(stringify(lease))
	}
}

func TestCheckCLIRunningCannotCertify(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker && printf 'command still running'","fastCheck":"test -f marker && printf 'command still running'"}`)
	checkRun(t, 0)
	checkRun(t, 0)
	rows := checkRows(t, root, "checks")
	if len(rows) != 2 || !strict(rows[0].Get("verdict"), "running") || checkEventName(rows[0]) != "check.unproven" {
		t.Fatal("a running command was graded as a completed pass or reused")
	}
	legacy := rows[0].Clone()
	legacy.Delete("verdict")
	if checkEventName(legacy) != "check.passed" {
		t.Fatal("a legacy row lost its pass")
	}
	checkRun(t, 1, "--commit", "-qm", "not complete")
	if r := git(5*time.Second, nil, "rev-parse", "--verify", "HEAD"); r.status == 0 {
		t.Fatal("committed on a running command")
	}
}

func TestLandingPinnedAndReused(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","prose":["*.md"]}`)
	checkPut(t, "README.md", "one")
	checkGit(t, "add", "README.md")
	checkGit(t, "commit", "-qm", "initial")
	gate := func(suffix string) {
		t.Helper()
		report, status := runPreMerge([]string{root, "HEAD", "HEAD"}, "", nil)
		if status != 0 || !strings.HasPrefix(report, "GREEN ") || !strings.HasSuffix(report, suffix) {
			t.Fatalf("%s (%d)", report, status)
		}
	}
	gate("check=ok")
	gate("check=ok(reused)")
	checkPut(t, "README.md", "two")
	checkGit(t, "commit", "-qam", "prose")
	gate("check=ok(reused)")
	// The dirty checkout must not be used, even with an existing pass.
	checkPut(t, "marker", "dirty")
	gate("check=ok")
	if checkGet(t, "attempts") != "x" || checkGet(t, "marker") != "dirty" {
		t.Fatal("reran the check in the original checkout")
	}
}

func TestLandingRequiresAStablePass(t *testing.T) {
	for name, cmd := range map[string]string{
		"no tests":      "test -f marker && printf 'no tests ran'",
		"still running": "test -f marker && printf 'command still running'",
		"worktree":      "test -f marker && printf changed > marker",
		"index":         "test -f marker && printf changed > marker && git add marker && printf 'ready\n' > marker",
		"head":          "test -f marker && git commit -q --allow-empty -m moved",
	} {
		t.Run(name, func(t *testing.T) {
			root := checkFixture(t, stringify(O("check", cmd)))
			checkGit(t, "commit", "-qm", "initial")
			report, code := runPreMerge([]string{root, "HEAD", "HEAD"}, "", nil)
			if code != 2 || !strings.HasPrefix(report, "UNRUN ") {
				t.Fatalf("%s (%d)", report, code)
			}
			row := checkRows(t, root, "checks")[0]
			if !strict(row.Get("exit"), float64(0)) {
				t.Fatal(stringify(row))
			}
		})
	}
}

func TestLandingPartialCheckout(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts"}`)
	checkGit(t, "commit", "-qm", "initial")
	hooks := t.TempDir()
	checkGit(t, "config", "core.hooksPath", filepath.ToSlash(hooks))
	original := checkGit(t, "worktree", "list", "--porcelain")
	for _, hook := range []string{"exit 1", "printf changed > marker"} {
		if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\n"+hook+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		report, code := runPreMerge([]string{root, "HEAD", "HEAD"}, "", nil)
		if code != 2 || !strings.HasPrefix(report, "UNRUN ") || exists("attempts") {
			t.Fatalf("%q: %s (%d)", hook, report, code)
		}
		if got := checkGit(t, "worktree", "list", "--porcelain"); got != original {
			t.Fatalf("left a scratch checkout:\n%s", got)
		}
	}
}

func TestLandingInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal trap")
	}
	const child = "QH_TEST_LANDING_INTERRUPT"
	// Isolate signals so the fixture can interrupt only its own gate.
	if os.Getenv(child) == "1" {
		stop := checkSignals()
		defer signal.Stop(stop)
		report, code := runPreMerge([]string{".", "HEAD", "HEAD"}, "", stop)
		if code != 2 || report != "UNRUN interrupted" {
			t.Fatalf("%s (%d)", report, code)
		}
		return
	}
	root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts && test \"$QH_TEST_LANDING_INTERRUPT\" = 1 && kill -TERM \"$PPID\" && sleep 10"}`)
	checkGit(t, "commit", "-qm", "initial")
	original := checkGit(t, "worktree", "list", "--porcelain")
	stop := make(chan os.Signal, 1)
	stop <- os.Interrupt
	runner := checkRunner{root: root, found: gitRepositoryLookup(root), stop: stop}
	if runner.run() == 0 || !runner.interrupted || exists("attempts") {
		t.Fatal("started a project check after interruption")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	result := RunBounded(Process{Name: exe, Args: []string{"-test.run=^TestLandingInterrupted$"}, Dir: root, Env: environ(map[string]string{child: "1"}), Timeout: 20 * time.Second})
	if result.Code != 0 || result.Err != nil || checkGet(t, "attempts") != "x" {
		t.Fatalf("interrupted gate: %+v", result)
	}
	if got := checkGit(t, "worktree", "list", "--porcelain"); got != original {
		t.Fatalf("left a scratch checkout:\n%s", got)
	}
}
