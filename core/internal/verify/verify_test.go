package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar/rows"
	"github.com/D3-lt/quality-harness/core/hooks"
)

// Exercise the real child process boundaries of background, inverse and
// multi-task runs, without requiring a second build of the qh dispatcher.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "adr-verify" {
		os.Exit(Main(os.Args[2:]))
	}
	os.Exit(m.Run())
}

func fixture(t *testing.T, cmd string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CLAUDE_PLUGIN_DATA", t.TempDir())
	t.Setenv("QUALITY_HARNESS_STATE_DIR", t.TempDir())
	t.Setenv("QUALITY_HARNESS_FENCE_TIMEOUT", "15")
	t.Setenv("QUALITY_HARNESS_SWEEPING", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if hooks.BashExecutable() == "" {
		t.Fatal("Bash is required by these Acceptance fixtures")
	}
	path := filepath.Join("adr", "ADR-003-test", "tasks", "T1-check.md")
	put(t, path, taskText(cmd))
	return path
}
func taskText(cmd string) string {
	return "# Task ą🗂\n\n**Rests-on:** `target`, `flag`\n\n## Ordered Steps\n- [S1] first\n- [S2] second\n\n## Acceptance\n\n```bash\n" + cmd + "\n```\n\n## Verification Log\n<Filled during execution: sample>\n\n## Mutation Log\n<Tool-written by adr-verify>\n\n## Last\nunchanged\n"
}
func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
func repo(t *testing.T) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q", "."}, {"add", "."}, {"commit", "-qm", "fixture"}} {
		if _, err := treeGit(".", args...); err != nil {
			t.Fatal(err)
		}
	}
}
func invoke(t *testing.T, want int, args ...string) string {
	t.Helper()
	var output bytes.Buffer
	r := run{ctx: t.Context(), out: &output, errOut: &output}
	if got := r.main(args); got != want {
		t.Fatalf("adr-verify %q = %d, want %d\n%s", args, got, want, output.String())
	}
	return output.String()
}
func require(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Fatalf("missing %q in\n%s", part, text)
		}
	}
}

func TestExcerptKeepsTabLayoutAndEscapesControls(t *testing.T) {
	got := excerpt([]string{"nul\x00\x1b[31m\u202e\tx\t "})
	want := "  ```\n  nul\\u{0}\\u{1b}[31m\\u{202e}\tx\n  ```"
	if got != want {
		t.Fatalf("excerpt = %q, want %q", got, want)
	}
}

func TestForegroundReceipts(t *testing.T) {
	cmd := "printf 'ok\\n'\ntrue"
	path := fixture(t, cmd)
	put(t, path, strings.ReplaceAll(read(t, path), "\n", "\r\n"))
	repo(t)
	out := invoke(t, 0, path, "--steps", "S1,S2")
	require(t, out, "WROTE this entry", " · exit 0 · ", " …`", " · steps:S1,S2")
	text := read(t, path)
	require(t, text, "# Task ą🗂", fmt.Sprintf("acceptance-sha256:%x", sha256.Sum256([]byte(cmd))), "\r\n\r\n## Last\r\nunchanged\r\n")
	if strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n") || strings.Contains(text, "<Filled during") {
		t.Fatal(text)
	}
	lines, _ := section(text, verificationLog)
	entry := lines[0]
	if !rows.MatchRow(rows.MatchIn{Kind: rows.VlogDigest, Line: entry}).Matched {
		t.Fatal(entry)
	}
	stateDir := os.Getenv("QUALITY_HARNESS_STATE_DIR")
	files, err := filepath.Glob(filepath.Join(stateDir, "*", "receipts.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("receipts=%q err=%v", files, err)
	}
	var receipt struct {
		Task, Sha256 string
		Timing       map[string]int64
	}
	if err := json.Unmarshal([]byte(read(t, files[0])), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Task != filepath.ToSlash(path) || receipt.Sha256 != fmt.Sprintf("%x", sha256.Sum256([]byte(entry))) || len(receipt.Timing) != 2 {
		t.Fatalf("%+v", receipt)
	}
	require(t, invoke(t, 0, path), "already carries 1 exit-0 entry")
}
func TestFailureAndLock(t *testing.T) {
	path := fixture(t, "echo 'collected 0 items'\nprintf '```\\n```\\n' >&2")
	put(t, path, read(t, path)+"\n## Tests\n\n| Test name | File |\n|---|---|\n| `TestOne` | `one_test.go` |\n")
	put(t, "one_test.go", "package example\nimport \"testing\"\nfunc TestOne(t *testing.T) { t.Fatal(1) }\n")
	repo(t)
	require(t, invoke(t, 1, path), "scored NO tests", "test-lock-sha256:", "test-lock-file:adr/locks/", "(x2)")
	text := read(t, path)
	require(t, text, "--- last 1 line(s) of stdout", "## Last\nunchanged")
	locks, err := filepath.Glob(filepath.Join("adr", "locks", "*.lock"))
	if err != nil || len(locks) != 1 {
		t.Fatalf("locks=%q err=%v", locks, err)
	}
	body := read(t, locks[0])
	require(t, body, "body\tone_test.go\tTestOne\t")
	if filepath.Base(locks[0]) != hash(body)+".lock" || read(t, filepath.Join("adr", "locks", ".gitattributes")) != "* text eol=lf\n" {
		t.Fatal(body)
	}
	require(t, invoke(t, 0, path, "--relock"), "test-lock-kind:relock")
	put(t, "one_test.go", strings.Replace(read(t, "one_test.go"), "Fatal(1)", "Fatal(2)", 1))
	before := read(t, path)
	require(t, invoke(t, 2, path, "--relock"), "hashed body moved", "TestOne")
	if read(t, path) != before {
		t.Fatal("refusal wrote evidence")
	}
	require(t, invoke(t, 0, path, "--relock", "--replace-hashes"), "test-lock-kind:replace")
	logs, _ := section(read(t, path), verificationLog)
	w := checksio.World{Env: corpus.Real{}, Root: filepath.ToSlash(resolved("."))}
	if hist := w.LockHistory(checksio.LockHistoryIn{VLog: logs}); !hist.HasRed || !hist.HasLock {
		t.Fatalf("%+v", hist)
	}
}

func TestHumanAndValidation(t *testing.T) {
	path := fixture(t, "echo ran > ran")
	put(t, "file.txt", "one\nold`value\n")
	for _, args := range [][]string{{"--steps", "S3"}, {"--steps", "X"}, {"--bogus"}, {"--timeout", "1"}, {"--json"}, {"--relock"}, {"--before", "HEAD"}, {"--human-mutant", "file.txt", "--test-exit", "0"}, {"--background", "--human", "test"}, {"--mutant", "file.txt", "--from", "one", "--to", "other", "--why", "test", "--covers", "missing"}} {
		before := read(t, path)
		invoke(t, 2, append([]string{path}, args...)...)
		if read(t, path) != before {
			t.Fatalf("%s changed task", args)
		}
	}
	require(t, invoke(t, 0, path, "--human", "observed behavior"), "human-observed · observed behavior", "acceptance-sha256:")
	require(t, invoke(t, 0, path, "--human-mutant", "file.txt", "--from", "old`value", "--to", "", "--test", "manual", "--test-exit", "8", "--why", "manual only"), "NOTHING WAS RUN", "line 2", "from ``old`value`` · to ``")
	if _, err := os.Stat("ran"); !os.IsNotExist(err) {
		t.Fatal("unexpected execution")
	}
	for _, bad := range []string{"## Acceptance\n", "```\n", "<<<<<<< ours\n=======\n>>>>>>> theirs\n"} {
		put(t, path, taskText("echo ran > ran")+bad)
		invoke(t, 2, path)
		if _, err := os.Stat("ran"); !os.IsNotExist(err) {
			t.Fatal("invalid task executed")
		}
	}
}

func TestSeveralAndSweep(t *testing.T) {
	path := fixture(t, "exit 7")
	second := "T2.md"
	put(t, second, taskText("true"))
	repo(t)
	original := read(t, path)
	invoke(t, 2, path, second, "missing.md")
	invoke(t, 2, path, second, path)
	if read(t, path) != original {
		t.Fatal("preflight ran some tasks")
	}
	require(t, invoke(t, 7, path, second), filepath.ToSlash(path)+": [adr-verify]", second+": [adr-verify]")
	put(t, path, taskText("[ ! -e stale ]"))
	invoke(t, 0, path)
	put(t, "stale", "x")
	original = read(t, path)
	require(t, invoke(t, 1, "--sweep", "."), "1/2 recorded claims no longer hold", "FALSE")
	require(t, invoke(t, 1, "--sweep", ".", "--json"), `"claims": 2`, `"held": 1`, `"false": 1`, `"unrunnable": 0`)
	if read(t, path) != original {
		t.Fatal("sweep wrote a task")
	}
	put(t, configName, `{"strictFrom":"ADR-004"}`)
	require(t, invoke(t, 0, "--sweep", "."), "[strictFrom]", "ADR-004")
	t.Setenv(sweepEnv, resolved("."))
	require(t, invoke(t, 2, "--sweep", "adr"), reentry)
}

func TestForegroundUnfinished(t *testing.T) {
	path := fixture(t, "echo partial; sleep 20")
	t.Setenv("QUALITY_HARNESS_FENCE_TIMEOUT", "1")
	original := read(t, path)
	require(t, invoke(t, 2, path), "UNRUN", "partial", "NOTHING has been written")
	if read(t, path) != original {
		t.Fatal("timeout wrote evidence")
	}
	if runtime.GOOS != "windows" {
		put(t, path, taskText("sleep 20 >/dev/null 2>&1 & echo done"))
		require(t, invoke(t, 1, path), "UNPROVEN", "test-lock-b64:")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var b bytes.Buffer
	r := run{ctx: ctx, out: &b, errOut: &b}
	if code := r.main([]string{path}); code == 0 {
		t.Fatal("cancellation became success")
	}
}

func TestBackgroundHandoff(t *testing.T) {
	// Hold the fence until the second invocation has seen the live lease.
	path := fixture(t, "until test -f .git/continue; do sleep 0.02; done; echo changed >> tracked")
	put(t, "tracked", "ok\n")
	repo(t)
	out := invoke(t, 0, path, "--background")
	require(t, out, "BACKGROUND run", "started (pid")
	leasePath, log := backgroundFiles(path)
	held := readLease(leasePath)
	if held.ID == "" || held.PID == os.Getpid() {
		t.Fatalf("%s\n%+v", out, held)
	}
	require(t, invoke(t, 2, path, "--background"), held.ID, "already running")
	put(t, filepath.Join(".git", "continue"), "go\n")
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(leasePath); os.IsNotExist(err) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(leasePath); !os.IsNotExist(err) {
		t.Fatalf("lease remains, log: %s", read(t, log))
	}
	require(t, read(t, path), "UNPROVEN", " · exit 1 · ")
	require(t, read(t, log), "BACKGROUND run "+held.ID+" ended: exit 1")
}

func TestSeveralCancellationDrainsNestedFence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell PID; Windows owns the complete job")
	}
	task := fixture(t, "echo $$ > child.pid; exec sleep 15")
	put(t, "second.md", taskText("echo ran > second.ran"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var output bytes.Buffer
	r := run{ctx: ctx, out: &output, errOut: &output}
	done := make(chan int, 1)
	go func() { done <- r.main([]string{task, "second.md", "--cwd", "."}) }()
	var child int
	deadline := time.Now().Add(10 * time.Second)
	for child == 0 && time.Now().Before(deadline) {
		if data, err := os.ReadFile("child.pid"); err == nil {
			fmt.Sscan(string(data), &child)
		}
		if child == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	cancel()
	code := <-done
	if child == 0 || code == 0 {
		t.Fatalf("pid %d code %d: %s", child, code, output.String())
	}
	if pidState(child) != dead {
		if proc, err := os.FindProcess(child); err == nil {
			_ = proc.Kill()
		}
		t.Fatalf("cancelled wrapper orphaned its acceptance command: %s", output.String())
	}
	if _, err := os.Stat("second.ran"); !os.IsNotExist(err) {
		t.Fatal("ran another task after cancellation")
	}
}
