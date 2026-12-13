package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// All writes made by git or by a project's check belong to this temporary
// checkout. In particular a parent running as a git hook can export an index.
func checkFixture(t *testing.T, config string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	root = canonical(root)
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	t.Setenv("QUALITY_HARNESS_STATE_DIR", t.TempDir())
	t.Setenv("QUALITY_HARNESS_LEASE_DIR", t.TempDir())
	t.Setenv("QUALITY_HARNESS_WAIT", "0")
	t.Setenv("QUALITY_HARNESS_CHECK_AGAIN", "0")
	t.Setenv("QUALITY_HARNESS_PROSE_HINT_MS", "600000")
	t.Setenv("QUALITY_HARNESS_CHECK_TIMEOUT", "10")
	t.Setenv("QUALITY_HARNESS_OBSERVE_BUDGET_MS", "10000")
	checkGit(t, "init", "-q")
	checkPut(t, ".quality-harness.json", config)
	checkPut(t, "marker", "ready\n")
	checkPut(t, ".gitignore", "attempts\n")
	checkGit(t, "add", "--", ".")
	return root
}

func checkGit(t *testing.T, args ...string) string {
	t.Helper()
	r := git(10*time.Second, nil, args...)
	if r.status != 0 || r.err != nil {
		t.Fatalf("git %v: %v %s", args, r.err, r.stderr)
	}
	return strings.TrimSpace(r.stdout)
}

func checkPut(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func checkGet(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func checkRows(t *testing.T, root, file string) []*Obj {
	t.Helper()
	s := checkGet(t, filepath.Join(stateDir(root), file+".jsonl"))
	if !strings.HasSuffix(s, "\n") {
		t.Fatalf("unterminated %s row", file)
	}
	var rows []*Obj
	for line := range strings.SplitSeq(strings.TrimSuffix(s, "\n"), "\n") {
		r, err := parseJSON(line)
		if err != nil {
			t.Fatalf("bad record in %s: %v", file, err)
		}
		rows = append(rows, r.(*Obj))
	}
	return rows
}

func checkRun(t *testing.T, want int, args ...string) {
	t.Helper()
	if got := runCheckCLI(args, ""); got != want {
		t.Fatalf("qh-check %v exited %d, want %d", args, got, want)
	}
}

func TestCheckCLIReusesOnlyWholeEvidence(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","fastCheck":"test -f marker","prose":["*.md"]}`)
	checkPut(t, "README.md", "one")
	checkGit(t, "add", "README.md")
	checkRun(t, 0)
	full := checkRows(t, root, "checks")[0]
	if checkEventName(full) != "check.passed" || !strict(full.Get("origin"), "declared") {
		t.Fatal(stringify(full))
	}
	checkRun(t, 0)
	skip := checkRows(t, root, "skips")[0]
	if !strict(skip.Get("passId"), full.Get("id")) || checkGet(t, "attempts") != "x" {
		t.Fatal(stringify(skip))
	}
	checkPut(t, "README.md", "two")
	checkRun(t, 0)
	rows := checkRows(t, root, "checks")
	if len(rows) != 2 || !strict(rows[1].Get("reusedFrom"), full.Get("id")) || checkGet(t, "attempts") != "x" {
		t.Fatalf("prose reuse lost, %d runs", len(rows))
	}
	checkRun(t, 0, "--again")
	checkRun(t, 0, "--fast")
	checkRun(t, 0, "--fast")
	fast := checkRows(t, root, "fast-checks")
	if checkGet(t, "attempts") != "xx" || len(fast) != 3 || !strict(fast[1].Get("retracts"), fast[0].Get("id")) || checkEventName(fast[2]) != "check.passed" {
		t.Fatal("fast or forced check missing")
	}
	rows = checkRows(t, root, "checks")
	if len(rows) != 4 || !strict(rows[2].Get("retracts"), rows[1].Get("id")) || checkEventName(rows[2]) != "check.unproven" || checkEventName(rows[3]) != "check.passed" {
		t.Fatal("the forced run did not supersede the prose reuse")
	}
	write := O("event", "file.written", "observable", false, "checksSeen", len(rows), "at", "2000-01-01T00:00:00.000Z")
	if err := appendCommandRow(filepath.Join(stateDir(root), "sessions", "test.jsonl"), write); err != nil {
		t.Fatal(err)
	}
	checkRun(t, 0)
	if checkGet(t, "attempts") != "xxx" {
		t.Fatal("unobserved write did not veto pass")
	}
	ledger := filepath.Join(stateDir(root), "checks.jsonl")
	checkPut(t, ledger, checkGet(t, ledger)+`{"id":"partial"`)
	checkRun(t, 0)
	if checkGet(t, "attempts") != "xxxx" {
		t.Fatal("torn record did not veto pass")
	}
}

func TestCheckCLIRechecksOlderScores(t *testing.T) {
	for _, name := range []string{"same tree", "prose"} {
		t.Run(name, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","prose":["*.md"]}`)
			checkPut(t, "README.md", "first")
			checkGit(t, "add", "README.md")
			checkRun(t, 0)
			if name == "prose" {
				checkPut(t, "README.md", "notes")
				checkGit(t, "add", "README.md")
				checkRun(t, 0)
			}
			if got := checkGet(t, "attempts"); got != "x" {
				t.Fatalf("the current pass was not reused: %q", got)
			}
			// Model an upgrade in this temporary checkout. Keep the tree,
			// command and any prose carry intact, changing only the original.
			path := filepath.Join(stateDir(root), "checks.jsonl")
			rows := checkRows(t, root, "checks")
			rows[0].Delete("scoreVersion")
			var old strings.Builder
			for _, row := range rows {
				old.WriteString(stringify(row) + "\n")
			}
			checkPut(t, path, old.String())
			if passedAlready(root, rows[0].Get("command").(string), []string{"*.md"}) == nil {
				t.Fatal("the previous session lost its recorded pass after the upgrade")
			}
			var runner checkRunner
			if code := runner.runCI(nil); code != 0 {
				t.Fatalf("upgrade check exited %d", code)
			}
			checkRun(t, 0)
			if got := checkGet(t, "attempts"); got != "xx" {
				t.Fatalf("the old pass must be refreshed exactly once: %q", got)
			}
			if !strings.HasPrefix(checkGet(t, path), old.String()) {
				t.Fatal("the historical rows were rewritten")
			}
		})
	}
}

func TestCheckCLIBaselineFailureAndSeparateOutput(t *testing.T) {
	root := checkFixture(t, `{"check":"printf 'failed\\n'; exit 7"}`)
	tree := checkGit(t, "write-tree")
	checkRun(t, 0, "--baseline", tree)
	checkRun(t, 0, "--baseline", tree)
	records := checkRows(t, root, "baseline")
	if len(records) != 1 || !isTrue(dig(records[0], "baseline", "bound")) || !strict(records[0].Get("exit"), float64(7)) {
		t.Fatal("baseline was not bound once")
	}
	if exists(filepath.Join(stateDir(root), "checks.jsonl")) {
		t.Fatal("baseline leaked into checks")
	}
	checkRun(t, 7)
	row := checkRows(t, root, "checks")[0]
	if !strict(row.Get("verdict"), "failed") || checkGet(t, filepath.Join(stateDir(root), strOr(row.Get("output")))) != "failed\n" {
		t.Fatal(stringify(row))
	}
	checkPut(t, ".quality-harness.json", "{")
	checkRun(t, 2)
	checkRun(t, 2, "--fast")
	checkPut(t, ".quality-harness.json", `{"check":"true"}`)
	checkRun(t, 2)
	checkRun(t, 2, "--baseline", "abc")
	checkRun(t, 2, "--junk")
	if len(checkRows(t, root, "checks")) != 1 {
		t.Fatal("an unrun check was recorded")
	}
}

// Model a suspended Git command with the kernel seam. Only Resume may
// run Git. An error after that point can leave an actual commit behind.
func TestCheckCLICommitJobOwnership(t *testing.T) {
	root := checkFixture(t, `{}`)
	checkGit(t, "commit", "-qm", "base")
	c := checkRunner{root: root, found: gitRepositoryLookup(root)}
	for _, tc := range []struct {
		name string
		fake winFake
		want int
	}{
		{"job creation refused", winFake{refuseJob: true}, 1},
		{"assignment refused", winFake{refuseAssign: true}, 1},
		{"job held", winFake{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := checkGit(t, "rev-parse", "HEAD")
			resumed := false
			run := func(p Process) ProcessResult {
				result := ProcessResult{Code: -1}
				ops := tc.fake.ops()
				ops.resume = func(int) error {
					resumed = true
					result = c.runCheckChild(p)
					return nil
				}
				tree, err := winAdoptMode(ops, 42, true)
				if err != nil {
					result.Err = err
				} else if !tree.held {
					result.settle(t.Context().Err, func() (bool, bool) { return false, false })
				}
				return result
			}
			code := c.commit([]string{"-q", "--allow-empty", "-m", "checkpoint"}, run)
			after := checkGit(t, "rev-parse", "HEAD")
			wantCommit := tc.want == 0
			if code != tc.want || resumed != wantCommit || (before != after) != wantCommit {
				t.Fatalf("exit %d, resumed=%v HEAD %s -> %s, kernel calls %v", code, resumed, before, after, tc.fake.calls)
			}
		})
	}
}

func TestCheckCLICommitGuards(t *testing.T) {
	root := checkFixture(t, `{"check":"exit 13","fastCheck":"exit 7"}`)
	for _, args := range [][]string{{"--only"}, {"--on"}, {"--pa"}, {"-qp"}, {"-m", "x", "path"}, {"-S", "path"}, {"--", "path"}, {"--bogus"}} {
		if commitArgsProblem(args) == "" {
			t.Fatalf("accepted unsafe commit %v", args)
		}
	}
	if problem := commitArgsProblem([]string{"-qm", "-i", "--author=someone", "--no-verify", "-Skey", "-uall", "-F", "-"}); problem != "" {
		t.Fatal(problem)
	}
	checkRun(t, 2, "--commit", "--only", "marker")
	checkPut(t, "marker", "unstaged")
	checkRun(t, 2, "--commit", "-qm", "unstaged")
	if exists(filepath.Join(stateDir(root), "fast-checks.jsonl")) {
		t.Fatal("ran before refusing")
	}
	checkGit(t, "add", "marker")
	checkRun(t, 7, "--commit", "-qm", "red")
	checkRun(t, 7, "--commit", "-qm", "--help")
	checkRun(t, 7, "--commit", "-qm", "-h")
	if r := git(5*time.Second, nil, "rev-parse", "--verify", "HEAD"); r.status == 0 {
		t.Fatal("committed on red")
	}
	checkPut(t, ".quality-harness.json", `{"check":"exit 13","fastCheck":"test -f marker"}`)
	checkGit(t, "add", ".")
	tree := checkGit(t, "write-tree")
	checkRun(t, 0, "--commit", "-qm", "green")
	if checkGit(t, "rev-parse", "HEAD^{tree}") != tree {
		t.Fatal("committed the wrong tree")
	}
	checkPut(t, ".quality-harness.json", `{"check":"exit 13"}`)
	checkGit(t, "add", ".")
	message := filepath.Join(t.TempDir(), "message")
	checkPut(t, message, "from stdin\n")
	f, err := os.Open(message)
	if err != nil {
		t.Fatal(err)
	}
	prior := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = prior; _ = f.Close() }()
	checkRun(t, 0, "--commit", "-q", "-F", "-")
	if got := checkGit(t, "log", "-1", "--format=%s"); got != "from stdin" {
		t.Fatalf("commit message %q", got)
	}
	if exists(filepath.Join(stateDir(root), "checks.jsonl")) {
		t.Fatal("--commit ran a full check")
	}
}

func TestCheckCLIRejectsUncertifiedIndex(t *testing.T) {
	checkFixture(t, `{"fastCheck":"printf staged > marker && git add marker && printf 'ready\\n' > marker"}`)
	checkRun(t, 1, "--commit", "-qm", "wrong tree")
	if checkGit(t, "show", ":marker") != "staged" || checkGet(t, "marker") != "ready\n" {
		t.Fatal("fixture did not leave a staged-only change")
	}
	checkPut(t, ".quality-harness.json", "{")
	checkGit(t, "add", ".")
	checkRun(t, 2, "--commit", "-qm", "invalid configuration")
	if r := git(5*time.Second, nil, "rev-parse", "--verify", "HEAD"); r.status == 0 {
		t.Fatal("committed an unverified index")
	}
}

func TestCheckCLIInterruptedZero(t *testing.T) {
	for _, result := range []ProcessResult{
		{PID: 1, Code: 0, Left: true, Ended: true},
		{PID: 1, Code: 0, Ended: false},
	} {
		_, _, verdict := classifyCheck(result, "", "")
		if verdict != "unproven" {
			t.Fatalf("leftover work graded %s", verdict)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	root := checkFixture(t, `{"check":"trap 'exit 0' TERM; while :; do sleep 1; done"}`)
	t.Setenv("QUALITY_HARNESS_CHECK_TIMEOUT", "0.3")
	checkRun(t, 1)
	row := checkRows(t, root, "checks")[0]
	if !strict(row.Get("verdict"), "interrupted") || checkEventName(row) == "check.passed" {
		t.Fatal(stringify(row))
	}
}

func TestCheckCLITimeoutAndLeases(t *testing.T) {
	root := checkFixture(t, `{"check":"sleep 60"}`)
	t.Setenv("QUALITY_HARNESS_CHECK_TIMEOUT", "0.1")
	t.Setenv("QUALITY_HARNESS_WAIT_MAX_S", "0.05")
	held, problem := takeLease(leaseDir(), "other", root, "running")
	if problem != "" {
		t.Fatal(problem)
	}
	defer releaseLease(held)
	if got := runCheckCLI([]string{"--wait"}, ""); got == 0 {
		t.Fatal("timed out run succeeded")
	}
	row := checkRows(t, root, "checks")[0]
	if !strict(row.Get("verdict"), "interrupted") || !strict(row.Get("signal"), "SIGTERM") || row.Get("waitedMs").(float64) < 40 {
		t.Fatal(stringify(row))
	}
	if len(row.Get("beside").([]any)) != 1 {
		t.Fatal("missing neighbor")
	}
	if runtime.GOOS != "windows" && leasePID(float64(os.Getpid()), false) != "alive" {
		t.Fatal("own process reported absent")
	}
}

func TestCheckCLINodeScore(t *testing.T) {
	for _, prefix := range []string{"# ", "ℹ "} {
		skipped := prefix + strings.Join([]string{"tests 1", "suites 0", "pass 0", "fail 0", "cancelled 0", "skipped 1", "todo 0"}, "\r\n"+prefix)
		scored := strings.Replace(strings.Replace(skipped, "skipped 1", "skipped 0", 1), "pass 0", "pass 1", 1)
		vitest := " Test Files  1 passed (1)\n      Tests  1 passed (1)\n"
		for _, report := range []string{
			skipped,
			strings.ReplaceAll(skipped, prefix, "\x1b[34m"+prefix+"\x1b[0m"),
			prefix + "pass 1\n" + skipped,
			skipped + "\n" + prefix + "fail 1",
			"﹣ case\n1 passed\ncontinued (0.25ms) # SKIP\n" + skipped,
			"Tests:       1 skipped, 1 todo, 2 total\n" + skipped,
			" Test Files  1 skipped (1)\n      Tests  1 skipped (1)\n" + skipped,
			"      Tests  1 passed (1)\n" + skipped,
		} {
			if got := checkVerdict(0, report, "node --test"); got != "no-work" {
				t.Errorf("skipped report returned %s: %q", got, report)
			}
		}
		for _, report := range []string{
			skipped + "\n" + scored, scored + "\n" + skipped,
			"ok pkg 0.21s\n" + skipped, "1 passed in 0.00s\n" + skipped,
			"Tests:       1 skipped, 1 passed, 2 total\n" + skipped,
			"Tests:       1 skipped, 1 todo, 1 passed, 3 total\n" + skipped,
			vitest + skipped, skipped + "\n" + vitest,
			" Test Files  1 passed (1)\n      Tests  1 passed | 1 skipped (2)\n" + skipped,
			prefix + "skipped 1",
		} {
			if got := checkVerdict(0, report, "node --test"); got != "passed" {
				t.Errorf("misclassified a mixed or incomplete summary: %s: %q", got, report)
			}
		}
	}
}

func TestCheckCLINodeAllSkipped(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node is needed for this runner fixture")
	}
	root := checkFixture(t, `{"check":"node --test --test-reporter=tap skip.test.mjs"}`)
	checkPut(t, "skip.test.mjs", `import test from 'node:test'
console.log('pass 1')
test.skip('not scored', () => {})
`)
	checkGit(t, "add", "skip.test.mjs")
	checkRun(t, 0)         // The direct command returns the child's status.
	var runner checkRunner // A test binary cannot dispatch its own qh-drift subcommand.
	if got := runner.runCI(nil); got != 3 {
		t.Fatalf("CI returned %d for an all-skipped suite, want 3", got)
	}
	rows := checkRows(t, root, "checks")
	if len(rows) != 2 || checkEventName(rows[0]) != "check.no-work" || checkEventName(rows[1]) != "check.no-work" {
		t.Fatalf("the skipped suite must run twice without certifying a pass: %s", checkGet(t, filepath.Join(stateDir(root), "checks.jsonl")))
	}
}

func TestCheckCLIVerdicts(t *testing.T) {
	cases := []struct {
		code                int
		command, text, want string
	}{
		{0, "other", "no tests ran", "no-work"},
		{0, "go test ./...", "? lib [no test files]\nok pkg 0.21s", "passed"},
		{0, "cargo test", "running 10 tests\nrunning 0 tests", "passed"},
		{0, "cargo test", "running 0 tests", "no-work"},
		{0, "go test -json", `no tests ran
{"Action":"pass","Test":"TestA"}`, "passed"},
		{127, "", "missing", "unstarted"}, {124, "", "late", "timeout"}, {1, "", "permission denied", "unproven"}, {1, "", "assertion", "failed"},
	}
	for _, tc := range cases {
		if got := checkVerdict(tc.code, tc.text, tc.command); got != tc.want {
			t.Errorf("%q => %s, want %s", tc.text, got, tc.want)
		}
	}
	if checkContention(nil, 1.0, 2) != nil || shownLoad(2.001, 2) != "2.001" {
		t.Fatal("load was understated")
	}
	tail := new(checkTail)
	_, _ = tail.Write([]byte(strings.Repeat("x", 300<<10) + "\n" + strings.Repeat("line\n", 430)))
	if len(tail.verdictText()) != 64<<10 || tail.output() != strings.Repeat("line\n", 400) {
		t.Fatal("tail not bounded")
	}
}

func TestCheckCLICountsAndRemovals(t *testing.T) {
	for s, want := range map[string]string{
		"\x1b[34mℹ pass 5\x1b[39m\r\nℹ skipped 1":                        `{"passed":5,"skipped":1}`,
		"2 passed, 3 skipped, 1 xfailed in 0.01s":                        `{"passed":2,"skipped":3}`,
		"Ran 2 tests in 0.01s\n\nOK (skipped=1)":                         `{"passed":1,"skipped":1}`,
		"--- PASS: TestA (1s)\n--- SKIP: TestB\n    --- PASS: TestB/sub": `{"passed":1,"skipped":1}`,
		"# pass 2\n# fail 1":                                             "", `{"Action":"pass","Test":"TestA"}`: `{"passed":1,"skipped":0}`,
	} {
		var counter checkCounter
		for i := 0; i < len(s); i++ {
			counter.feed(s[i : i+1])
		}
		result := counter.result()
		if result == nil && want != "" || result != nil && stringify(result) != want {
			t.Fatalf("bad count for %q", s)
		}
	}
	if !isCheckTestFile(`dir\thing_test.go`) || isCheckTestFile(`dir\testdata\thing_test.go`) {
		t.Fatal("test path separators")
	}
	for file, text := range map[string]string{"a.test.mjs": "test.each([1])('case',f)", "b.test.js": "test('a',f)\nfor (let x of y) test(x,f)", "test_a.py": "def test_x():\n  def test_nested(): pass", "a_test.go": "func TestA(x int) {}"} {
		if checkTestNames(file, text) != nil {
			t.Errorf("accepted partial %s", file)
		}
	}
	root := checkFixture(t, `{}`)
	c := checkRunner{root: root, command: "run"}
	row := O("id", "id", "after", O("at", isoNow(), "head", nil))
	checkPut(t, "a.test.mjs", "test('a',f)\ntest('b',f)\n")
	checkPut(t, "test_x.py", "class TestX:\n    def test_x(self): pass\n")
	checkPut(t, "x_test.go", "func TestA(t *testing.T) {}\n")
	if s := c.removedTestsLine(row, nil); s != "" {
		t.Fatal(s)
	}
	checkPut(t, "a.test.mjs", "test.skip('a',f)\n")
	if err := os.Remove("test_x.py"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename("x_test.go", "moved_test.go"); err != nil {
		t.Fatal(err)
	}
	s := c.removedTestsLine(row, nil)
	if !strings.Contains(s, "test_x.py") || !strings.Contains(s, "`b`") || !strings.Contains(s, "skipped in place") || !strings.Contains(s, "1 test file(s)") {
		t.Fatal(s)
	}
	if s := c.removedTestsLine(row, nil); s != "" {
		t.Fatal(s)
	}
}

// Keep the pipe unread until the CLI exits. A timeout diagnostic sent back
// to the same stderr as the stalled copier would block the CLI a second time.
func TestCheckCLIStalledStderr(t *testing.T) {
	const config = `{"check":"test -f marker && if test -f attempts; then printf '%4194304s' x >&2; fi"}`
	const helper = "QH_TEST_STALLED_CHECK"
	if os.Getenv(helper) == "1" {
		if checkGet(t, ".quality-harness.json") != config {
			t.Fatal("wrong checkout")
		}
		checkRun(t, 1, "--again")
		return
	}

	root := checkFixture(t, config)
	checkRun(t, 0)
	checkPut(t, "attempts", "ignored")
	first := checkRows(t, root, "checks")[0]
	command := strOr(first.Get("command"))
	if passedAlready(root, command, nil) == nil {
		t.Fatal("control pass was not reusable")
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer read.Close()
	defer write.Close()
	result := RunBounded(Process{
		Name: executable, Args: []string{"-test.run=^TestCheckCLIStalledStderr$"}, Dir: root,
		Env:    environ(map[string]string{helper: "1", "QUALITY_HARNESS_CHECK_TIMEOUT": "1.5"}),
		Stderr: write, Timeout: 15 * time.Second,
	})
	if result.Err != nil || result.Code != 0 {
		t.Fatalf("stalled CLI: %+v", result)
	}
	rows := checkRows(t, root, "checks")
	if len(rows) != 3 || !strict(rows[1].Get("retracts"), first.Get("id")) || checkEventName(rows[1]) != "check.unproven" {
		t.Fatalf("want two runs and a prior retraction, saw %d rows", len(rows))
	}
	row := rows[2]
	if !strict(row.Get("verdict"), "interrupted") || !isUndefined(row.Get("output")) || passedAlready(root, command, nil) != nil {
		t.Fatal(stringify(row))
	}
	// Losing the last append must still leave the first pass superseded.
	ledger := filepath.Join(stateDir(root), "checks.jsonl")
	prefix := strings.TrimSuffix(checkGet(t, ledger), "\n")
	checkPut(t, ledger, prefix[:strings.LastIndexByte(prefix, '\n')+1])
	if passedAlready(root, command, nil) != nil {
		t.Fatal("losing the final interrupted row resurrected the previous pass")
	}
	leases, err := os.ReadDir(leaseDir())
	if runtime.GOOS == "windows" {
		if err != nil || len(leases) != 0 || isFalse(row.Get("cleanupConfirmed")) {
			t.Fatalf("an empty Windows job kept its lease: %v, %v, %s", leases, err, stringify(row))
		}
		return
	}
	if err != nil || len(leases) != 1 || !isFalse(row.Get("cleanupConfirmed")) {
		t.Fatalf("want one retained lease: %v, %v, %s", leases, err, stringify(row))
	}
	lease, err := checkReadObject(filepath.Join(leaseDir(), leases[0].Name()))
	if err != nil || !strict(lease.Get("state"), "cleanup-unconfirmed") || !truthy(lease.Get("child")) {
		t.Fatalf("missing cleanup evidence: %v, %v", lease, err)
	}
}

func TestCheckCLIWaitPendingLease(t *testing.T) {
	held, problem := takeLease(t.TempDir(), "check", t.TempDir(), "running")
	if problem != "" {
		t.Fatal(problem)
	}
	turn := checkTurn{held: held}
	result := ProcessResult{PID: 123, Code: -1, WaitPending: true, TimedOut: true}
	turn.finishPending(result)
	lease, err := checkReadObject(held.file)
	if err != nil || !strict(lease.Get("state"), "cleanup-unconfirmed") || !strict(lease.Get("child"), float64(result.PID)) {
		t.Fatalf("unconfirmed cleanup discarded the child lease: %v, %v", lease, err)
	}
	result.Ended = true
	turn.finishPending(result)
	if _, err := os.Stat(held.file); !os.IsNotExist(err) {
		t.Fatalf("drained job still holds a lease, stat error %v", err)
	}
	// A check may have started without a lease.
	checkTurn{}.finishPending(result)
}
