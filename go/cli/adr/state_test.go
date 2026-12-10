package adr

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"adrlint/grammar"
	"adrlint/ixfile"
)

// pluginBin is the repository's plugin/bin, found before any test moves into its scratch repository.
var pluginBin = func() string {
	p, err := filepath.Abs(filepath.Join("..", "..", "..", "plugin", "bin"))
	if err != nil {
		panic(err)
	}
	return p
}()

// adrR is adr with the real adr-next (package next, in process) answering readiness.
func adrR(args ...string) result {
	env := &capEnv{}
	code := run(runIn{Env: env, Args: args, Stdin: func() string { return "" }, Ready: nextReady(env)})
	return result{code, env.out.String(), env.err.String()}
}

// accepted makes ADR-001, Accepted, with n tasks.
func accepted(t *testing.T, n int) {
	t.Helper()
	must(t, adr("", "new", "Work for many agents"), 0, "new")
	for i := 1; i <= n; i++ {
		must(t, adr("", "task", "add", "ADR-1", fmt.Sprintf("Task %d", i)), 0, "task add")
	}
	must(t, adr("", "status", "set", "ADR-1", "accepted"), 0, "accept")
}

// all runs f for each of n callers at once and returns their results.
func all(n int, f func(i int) result) []result {
	out := make([]result, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() { defer wg.Done(); out[i] = f(i) }()
	}
	wg.Wait()
	return out
}

func claimLines(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".git", "quality-harness", "claims.nq"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func TestEightClaimsOfOneTaskHaveOneWinner(t *testing.T) {
	repo(t)
	accepted(t, 1)
	rs := all(8, func(i int) result { return adr("", "state", "claim", "ADR-1/T1", "--agent", fmt.Sprintf("a%d", i)) })
	won := 0
	for _, r := range rs {
		switch {
		case r.code == 0:
			won++
		case r.code != 1 || !strings.Contains(r.err, "is held by a"):
			t.Fatalf("a loser must be refused with the holder: %d %q", r.code, r.err)
		}
	}
	if won != 1 {
		t.Fatalf("%d winners of one task, want 1", won)
	}
}

func TestEightClaimsOfEightTasksLoseNoLine(t *testing.T) {
	dir := repo(t)
	accepted(t, 8)
	rs := all(8, func(i int) result {
		return adr("", "state", "claim", fmt.Sprintf("ADR-1/T%d", i+1), "--agent", fmt.Sprintf("a%d", i))
	})
	for i, r := range rs {
		must(t, r, 0, fmt.Sprintf("claim %d", i))
	}
	if ls := claimLines(t, dir); len(ls) != 24 {
		t.Fatalf("claims.nq holds %d lines, want 24 (8 claims of 3):\n%s", len(ls), strings.Join(ls, "\n"))
	}
}

// Readers take no lock and always see one whole version of the file, while 8 writers add lines.
func TestReadsDuringWritesAlwaysParse(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	stop := make(chan struct{})
	var bad []string
	var mu sync.Mutex
	var rwg sync.WaitGroup
	reads := 0
	for range 2 {
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				r := adr("", "state", "show")
				mu.Lock()
				reads++
				if r.code != 0 {
					bad = append(bad, fmt.Sprintf("exit %d %q", r.code, r.err))
				}
				for _, l := range strings.Split(strings.TrimSuffix(r.out, "\n"), "\n") {
					if _, _, _, _, err := ixfile.ParseQuad(l); l != "" && err != nil {
						bad = append(bad, l)
					}
				}
				mu.Unlock()
			}
		}()
	}
	rs := all(8, func(i int) result {
		for k := range 10 {
			if r := adr("", "know", "add", "ADR-1/T1", fmt.Sprintf("lesson %d.%d", i, k)); r.code != 0 {
				return r
			}
		}
		return result{}
	})
	close(stop)
	rwg.Wait()
	for i, r := range rs {
		must(t, r, 0, fmt.Sprintf("writer %d", i))
	}
	if len(bad) > 0 || reads == 0 {
		t.Fatalf("%d reads; unparsable answers: %v", reads, bad)
	}
	b := readFile(t, filepath.Join(dir, "docs/adr/state.nq"))
	if n := strings.Count(b, "<qh:lesson>"); n != 80 {
		t.Fatalf("state.nq holds %d lessons, want 80", n)
	}
	if !sort.StringsAreSorted(strings.Split(strings.TrimSuffix(b, "\n"), "\n")) {
		t.Fatal("state.nq is not in canonical (sorted) order")
	}
}

var claimedRe = regexp.MustCompile(`(?m)^claimed (ADR-\d+/T\d+) for `)

func TestEightAgentsCallingNextGetDistinctTasks(t *testing.T) {
	repo(t)
	accepted(t, 6)
	rs := all(8, func(i int) result { return adrR("state", "next", "--agent", fmt.Sprintf("a%d", i)) })
	seen := map[string]bool{}
	none := 0
	for i, r := range rs {
		switch r.code {
		case 0:
			m := claimedRe.FindStringSubmatch(r.out)
			if m == nil || seen[m[1]] {
				t.Fatalf("agent %d: %q (seen %v)", i, r.out, seen)
			}
			seen[m[1]] = true
			if !strings.Contains(r.out, "acceptance:\n```bash\nfalse\n```") || !strings.Contains(r.out, "done when: `adr-verify ") {
				t.Fatalf("hand-out lacks the Acceptance or the proof: %q", r.out)
			}
		case 3:
			none++
			if !strings.Contains(r.out, "every ready task is claimed") {
				t.Fatalf("nothing ready must say why: %q", r.out)
			}
		default:
			t.Fatalf("agent %d: exit %d %q %q", i, r.code, r.out, r.err)
		}
	}
	if len(seen) != 6 || none != 2 {
		t.Fatalf("%d tasks handed out and %d nothing-ready, want 6 and 2", len(seen), none)
	}
}

// evidence writes the rows adr-verify writes for the task's current fence, as a run would leave them.
func evidence(t *testing.T, p string) {
	t.Helper()
	text := readFile(t, p)
	f := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Text: strings.SplitN(strings.SplitN(text, "## Acceptance\n", 2)[1], "\n## ", 2)[0]})
	h := grammar.AcceptanceDigest(grammar.AcceptanceDigestIn{Command: grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: f.Body}).Text}).Hex
	text = strings.Replace(text, "## Mutation Log\n", "## Mutation Log\n\n- 2026-12-08 · abcdef1 · mutant killed · exit 1 · `x.go` · the check · acceptance-sha256:"+h+"\n", 1)
	lock := []byte("check@3\tabsent\n")
	red := fmt.Sprintf("- 2026-12-08 · abcdef1 · exit 1 · `false` · acceptance-sha256:%s · test-lock-sha256:%x · test-lock-b64:%s\n", h, sha256.Sum256(lock), base64.RawURLEncoding.EncodeToString(lock))
	text = strings.Replace(text, "## Verification Log\n", "## Verification Log\n\n"+red+"- 2026-12-08 · abcdef1 · exit 0 · `false` · acceptance-sha256:"+h+"\n", 1)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNextDoneHandsOutNothingUntilVerified(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	r := adrR("state", "next", "--agent", "a")
	must(t, r, 0, "first next")
	first := claimedRe.FindStringSubmatch(r.out)[1]
	before := claimLines(t, dir)

	r = adrR("state", "next", "--agent", "a", "--done", first)
	if r.code != 1 || !strings.Contains(r.err, "not done: "+first) || !strings.Contains(r.err, "Verification Log") {
		t.Fatalf("an unverified task handed back: %d %q %q", r.code, r.out, r.err)
	}
	if after := claimLines(t, dir); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("a refused next changed the claims:\n%v\n%v", before, after)
	}

	evidence(t, glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/"+strings.Split(first, "/")[1]+"-*.md")))
	r = adrR("state", "next", "--agent", "a", "--done", first)
	must(t, r, 0, "next --done after the evidence")
	second := claimedRe.FindStringSubmatch(r.out)
	if !strings.Contains(r.out, "done "+first+" by a") || second == nil || second[1] == first {
		t.Fatalf("next --done: %q", r.out)
	}
	st := readFile(t, filepath.Join(dir, "docs/adr/state.nq"))
	if !strings.Contains(st, "<a:"+first+"> <qh:done_by> \"a\" <state> .") {
		t.Fatalf("done_by not recorded:\n%s", st)
	}
	if ls := claimLines(t, dir); len(ls) != 3 || !strings.HasPrefix(ls[0], "<a:"+second[1]+">") {
		t.Fatalf("the done task's claim not released, or the next not claimed: %v", ls)
	}
	r = adrR("state", "next", "--agent", "b")
	if r.code != 3 || !strings.Contains(r.out, "every ready task is claimed: "+second[1]+" by a") {
		t.Fatalf("nothing ready must name the holder: %d %q", r.code, r.out)
	}
}

func TestStealNeedsAReasonAndReleaseItsHolder(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "a"), 0, "claim")
	if r := adr("", "state", "claim", "ADR-1/T1", "--agent", "b"); r.code != 1 || !strings.Contains(r.err, "--steal") {
		t.Fatalf("taken without --steal: %d %q", r.code, r.err)
	}
	must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "b", "--steal", "a stopped answering"), 0, "steal")
	if st := readFile(t, filepath.Join(dir, "docs/adr/state.nq")); !strings.Contains(st, "<qh:stolen> \"b from a at ") || !strings.Contains(st, ": a stopped answering\" <state> .") {
		t.Fatalf("the steal is not recorded:\n%s", st)
	}
	if r := adr("", "state", "release", "ADR-1/T1", "--agent", "a"); r.code != 1 || !strings.Contains(r.err, "held by b") {
		t.Fatalf("a non-holder released: %d %q", r.code, r.err)
	}
	must(t, adr("", "state", "release", "ADR-1/T1", "--agent", "b"), 0, "release")
}

func TestStateRefusesWhatItCannotStand(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"state", "claim", "ADR-1/T9", "--agent", "a"}, "has no task T9"},
		{[]string{"state", "claim", "ADR-1/T1"}, "--agent <name> is required"},
		{[]string{"state", "claim", "ADR-1/T1", "--agent", "../x"}, "--agent <name> is required"},
		{[]string{"state", "set", "agent:a", "colour", "blue"}, "stopped_at and next"},
		{[]string{"know", "add", "ADR-7", "x"}, "no record ADR-7"},
	} {
		if r := adr("", c.args...); r.code != 1 || !strings.Contains(r.err, c.says) {
			t.Errorf("%v: exit %d %q, want 1 saying %q", c.args, r.code, r.err, c.says)
		}
	}
	must(t, adr("", "state", "set", "agent:a", "stopped_at", "ADR-1/T1 step 2"), 0, "set")
	st := filepath.Join(dir, "docs/adr/state.nq")
	good := readFile(t, st)
	// a hand line naming a task the corpus does not have: shown, and flagged
	if err := os.WriteFile(st, []byte(good+line("<a:ADR-009/T4>", "<qh:done_by>", "z", gState)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := adr("", "state", "show"); r.code != 0 || !strings.Contains(r.err, "flagged") || !strings.Contains(r.out, "<a:ADR-009/T4>") {
		t.Fatalf("a line naming a missing task: %d %q %q", r.code, r.out, r.err)
	}
	// a corrupt line: a writer refuses and names it, a reader cannot answer
	if err := os.WriteFile(st, []byte(good+"<<<<<<< HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := adr("", "state", "claim", "ADR-1/T1", "--agent", "a"); r.code != 1 || !strings.Contains(r.err, "line 2") {
		t.Fatalf("a corrupt state.nq: writer %d %q", r.code, r.err)
	}
	if r := adr("", "state", "show"); r.code != 2 {
		t.Fatalf("a corrupt state.nq: reader %d %q", r.code, r.err)
	}
	if readFile(t, st) != good+"<<<<<<< HEAD\n" {
		t.Fatal("a refused write changed state.nq")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// state.nq is tracked: two branches' additions merge as lines; claims are shared by every worktree at once.
func TestStateMergesByLineAndClaimsCrossWorktrees(t *testing.T) {
	dir := repo(t)
	accepted(t, 3)
	for _, n := range []string{"ADR-1/T1", "ADR-1/T2", "ADR-1/T3"} {
		must(t, adr("", "know", "add", n, "base"), 0, "know")
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "branch", "b2")
	must(t, adr("", "know", "add", "ADR-1/T1", "from b1"), 0, "b1")
	git(t, dir, "commit", "-q", "-am", "b1")
	git(t, dir, "checkout", "-q", "b2")
	must(t, adr("", "know", "add", "ADR-1/T3", "from b2"), 0, "b2")
	git(t, dir, "commit", "-q", "-am", "b2")
	git(t, dir, "checkout", "-q", "-")
	git(t, dir, "merge", "-q", "--no-edit", "b2") // apart in sorted order: git merges it with no attribute
	st := readFile(t, filepath.Join(dir, "docs/adr/state.nq"))
	if !strings.Contains(st, "from b1") || !strings.Contains(st, "from b2") {
		t.Fatalf("merge lost a line:\n%s", st)
	}
	// side by side in sorted order, both branches adding to one node: merge=union keeps both
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("docs/adr/state.nq merge=union\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", ".gitattributes")
	git(t, dir, "commit", "-q", "-m", "union")
	git(t, dir, "branch", "b3")
	must(t, adr("", "know", "add", "ADR-1/T2", "x from main"), 0, "main")
	git(t, dir, "commit", "-q", "-am", "main")
	git(t, dir, "checkout", "-q", "b3")
	must(t, adr("", "know", "add", "ADR-1/T2", "y from b3"), 0, "b3")
	git(t, dir, "commit", "-q", "-am", "b3")
	git(t, dir, "checkout", "-q", "-")
	git(t, dir, "merge", "-q", "--no-edit", "b3")
	if r := adr("", "know", "show", "ADR-1/T2"); r.code != 0 || !strings.Contains(r.out, "x from main") || !strings.Contains(r.out, "y from b3") {
		t.Fatalf("union merge: %d %q %q", r.code, r.out, r.err)
	}

	wt := filepath.Join(filepath.Dir(dir), "second worktree")
	git(t, dir, "worktree", "add", "-q", "--detach", wt)
	t.Chdir(wt)
	must(t, adr("", "state", "claim", "ADR-1/T2", "--agent", "w2"), 0, "claim in the second worktree")
	t.Chdir(dir)
	if r := adr("", "state", "claim", "ADR-1/T2", "--agent", "w1"); r.code != 1 || !strings.Contains(r.err, "held by w2") {
		t.Fatalf("a claim from another worktree is not seen: %d %q", r.code, r.err)
	}
}

// adr-lint never reads state.nq: its output is the same bytes with the file present and absent.
func TestLintOutputIgnoresState(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	rec := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*.md"))
	lint := func() string {
		cmd := exec.Command("python3", filepath.Join(pluginBin, "adr-lint"), rec)
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	absent := lint()
	must(t, adr("", "know", "add", "ADR-1/T1", "a lesson"), 0, "know")
	must(t, adr("", "state", "set", "agent:a", "next", "ADR-1/T1"), 0, "set")
	if present := lint(); present != absent || !strings.Contains(absent, "ADR-001") {
		t.Fatalf("adr-lint output differs with state.nq present:\nabsent:\n%s\npresent:\n%s", absent, present)
	}
}

// show adds the node's state lines and writes no index.
func TestShowCarriesStateAndWritesNothing(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adr("", "know", "add", "ADR-1/T1", "watch the lock"), 0, "know")
	idx := filepath.Join(dir, ".git", "quality-harness", "adr.index")
	before := readFile(t, idx)
	r := adr("", "show", "ADR-1/T1")
	must(t, r, 0, "show")
	if !strings.Contains(r.out, "<a:ADR-001/T1> <qh:lesson> \"watch the lock\" <knowledge> .") || !strings.Contains(r.out, "<qh:task_of>") {
		t.Fatalf("show: %q", r.out)
	}
	if readFile(t, idx) != before {
		t.Fatal("show wrote the index")
	}
}

// adrHooked is adrR with the test hooks: f runs between reading readiness and taking the lock, held gets each hold.
func adrHooked(f func(try int), held func(time.Duration), args ...string) result {
	env := &capEnv{}
	code := run(runIn{Env: env, Args: args, Stdin: func() string { return "" }, Ready: nextReady(env), BeforeLock: f, LockHeld: held})
	return result{code, env.out.String(), env.err.String()}
}

// withdraw gives a task file a terminal Status, so adr-next calls it stopped.
func withdraw(t *testing.T, p string) {
	t.Helper()
	text := readFile(t, p)
	stopped := strings.Replace(text, "**Depends-on:** none\n", "**Depends-on:** none\n**Status:** withdrawn\n", 1)
	if stopped == text {
		t.Fatalf("no Depends-on line to put the Status after in %s", p)
	}
	if err := os.WriteFile(p, []byte(stopped), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNextReadsReadinessAgainWhenTheChosenTaskStopsBeforeTheLock(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	tries := 0
	r := adrHooked(func(try int) {
		tries = try
		if try == 1 {
			withdraw(t, glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md")))
		}
	}, nil, "state", "next", "--agent", "a")
	must(t, r, 0, "next")
	if m := claimedRe.FindStringSubmatch(r.out); m == nil || m[1] != "ADR-001/T2" {
		t.Fatalf("a task stopped before the lock was handed out, or nothing was: %q", r.out)
	}
	if tries != 2 {
		t.Fatalf("readiness read %d times, want 2 (the first answer stale, the second holding)", tries)
	}
	if ls := claimLines(t, dir); len(ls) != 3 || !strings.HasPrefix(ls[0], "<a:ADR-001/T2>") {
		t.Fatalf("claims: %v", ls)
	}
}

func TestNextTakesTheNextTaskWhenAnotherAgentClaimsInTheWindow(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	tries := 0
	r := adrHooked(func(try int) {
		tries = try
		if try == 1 {
			must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "other"), 0, "the other agent's claim")
		}
	}, nil, "state", "next", "--agent", "a")
	must(t, r, 0, "next")
	if m := claimedRe.FindStringSubmatch(r.out); m == nil || m[1] != "ADR-001/T2" {
		t.Fatalf("a task claimed in the window was handed out again, or nothing was: %q", r.out)
	}
	if tries != 1 {
		t.Fatalf("readiness read %d times, want 1: a claim is checked under the lock, it does not make readiness stale", tries)
	}
	if ls := claimLines(t, dir); len(ls) != 6 {
		t.Fatalf("want both claims (6 lines): %v", ls)
	}
}

// A task added while readiness was read is handed out once readiness is read again: the records are read again
// with it, so the new task resolves and is not skipped as unknown.
func TestNextHandsOutATaskAddedWhileReadinessWasRead(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	tries := 0
	r := adrHooked(func(try int) {
		tries = try
		if try == 1 {
			must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "other"), 0, "the other agent's claim")
			must(t, adr("", "task", "add", "ADR-1", "Task 2"), 0, "a task added in the window")
		}
	}, nil, "state", "next", "--agent", "a")
	must(t, r, 0, "next")
	if m := claimedRe.FindStringSubmatch(r.out); m == nil || m[1] != "ADR-001/T2" {
		t.Fatalf("the task added in the window was not handed out: %q", r.out)
	}
	if tries != 2 {
		t.Fatalf("readiness read %d times, want 2 (the first answer stale, the second holding)", tries)
	}
	if ls := claimLines(t, dir); len(ls) != 6 {
		t.Fatalf("want both claims (6 lines): %v", ls)
	}
}

// A claim the agent held when next read claims.nq, stolen by another agent before the lock is held, is not handed
// out again: under the lock the claim is read again, the agent is told it lost the task and is given the next one.
func TestNextDoesNotHandOutAHeldTaskStolenInTheWindow(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "a"), 0, "a's claim")
	windows := 0
	r := adrHooked(func(try int) {
		if try == 0 {
			windows++
			must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "b", "--steal", "a stopped answering"), 0, "b steals")
		}
	}, nil, "state", "next", "--agent", "a")
	must(t, r, 0, "next")
	if windows != 1 {
		t.Fatalf("the held-claim window ran %d times, want 1", windows)
	}
	if m := claimedRe.FindStringSubmatch(r.out); m == nil || m[1] != "ADR-001/T2" {
		t.Fatalf("a task stolen in the window was handed out again, or nothing was: %q", r.out)
	}
	if !strings.Contains(r.out, "lost ADR-001/T1: held by b") {
		t.Fatalf("the agent is not told it lost its task: %q", r.out)
	}
	ls := claimLines(t, dir)
	if len(ls) != 6 || !strings.Contains(strings.Join(ls, "\n"), "<a:ADR-001/T1> <qh:claimed_by> \"b\"") {
		t.Fatalf("want b on T1 and a on T2 (6 lines): %v", ls)
	}
}
func TestNextSaysSoWhenReadinessNeverHoldsStill(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	tries := 0
	r := adrHooked(func(try int) {
		tries = try
		p := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md"))
		if err := os.WriteFile(p, []byte(readFile(t, p)+fmt.Sprintf("\n<!-- edit %d -->\n", try)), 0o644); err != nil {
			t.Fatal(err)
		}
	}, nil, "state", "next", "--agent", "a")
	if r.code != 1 || !strings.Contains(r.err, fmt.Sprintf("nothing handed out: what readiness read changed before the lock was held, %d times in a row", nextTries)) {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	if tries != nextTries {
		t.Fatalf("readiness read %d times, want %d", tries, nextTries)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "quality-harness", "claims.nq")); !os.IsNotExist(err) {
		t.Fatalf("a refused next wrote claims (stat: %v)", err)
	}
}

// Eight agents at once take six distinct tasks, and every hold of the state lock is reported to the hook (the
// median and the longest are logged; no bound is asserted, since a hold's length is the machine's load).
func TestEightAgentsAtOnceTakeDistinctTasksAndReportEveryLockHold(t *testing.T) {
	repo(t)
	accepted(t, 6)
	var mu sync.Mutex
	var holds []time.Duration
	held := func(d time.Duration) { mu.Lock(); holds = append(holds, d); mu.Unlock() }
	t0 := time.Now()
	rs := all(8, func(i int) result { return adrHooked(nil, held, "state", "next", "--agent", fmt.Sprintf("a%d", i)) })
	wall := time.Since(t0)
	seen := map[string]bool{}
	for i, r := range rs {
		if r.code == 0 {
			m := claimedRe.FindStringSubmatch(r.out)
			if m == nil || seen[m[1]] {
				t.Fatalf("agent %d: %q (seen %v)", i, r.out, seen)
			}
			seen[m[1]] = true
		} else if r.code != 3 {
			t.Fatalf("agent %d: exit %d %q %q", i, r.code, r.out, r.err)
		}
	}
	if len(seen) != 6 || len(holds) < 8 {
		t.Fatalf("%d tasks handed out over %d holds, want 6 over at least 8", len(seen), len(holds))
	}
	sort.Slice(holds, func(i, j int) bool { return holds[i] < holds[j] })
	t.Logf("8 agents: wall %v; lock holds %d, median %v, max %v", wall, len(holds), holds[len(holds)/2], holds[len(holds)-1])
}

// The lock-hold times go to the file QH_ADR_STATE_TIMES names; one that cannot be written is said, not dropped.
func TestALockTimesFileThatCannotBeWrittenIsSaid(t *testing.T) {
	repo(t)
	accepted(t, 1)
	t.Setenv("QH_ADR_STATE_TIMES", t.TempDir()) // a directory: opening it to append fails
	r := adrR("state", "next", "--agent", "a")
	must(t, r, 0, "next")
	if !strings.Contains(r.err, "QH_ADR_STATE_TIMES") {
		t.Fatalf("a times file that could not be written was dropped in silence: stderr %q", r.err)
	}
}

func TestLastHandbackPersistsAndCannotBeReattributed(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adrR("state", "next", "--agent", "a"), 0, "claim")
	evidence(t, glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md")))
	finish := func(agent string) result { return adrR("state", "next", "--agent", agent, "--done", "ADR-1/T1") }
	must(t, finish("a"), 3, "finish last task")
	state := filepath.Join(dir, "docs/adr/state.nq")
	before := readFile(t, state)
	if !strings.Contains(before, `<qh:done_by> "a"`) || strings.Join(claimLines(t, dir), "") != "" {
		t.Fatal("completion must release the claim and preserve its author")
	}
	must(t, finish("a"), 3, "repeat last handback")
	must(t, finish("b"), 1, "other agent cannot take credit")
	if readFile(t, state) != before {
		t.Fatal("replay changed completion")
	}
}

func TestHandoffSearchesOtherRecordsAndReplayKeepsSuccessor(t *testing.T) {
	dir := repo(t)
	accepted(t, 2)
	must(t, adr("", "new", "Second"), 0, "new")
	for _, title := range []string{"Next", "Another"} {
		must(t, adr("", "task", "add", "ADR-2", title), 0, "task")
	}
	must(t, adr("", "status", "set", "ADR-2", "accepted"), 0, "accept")
	must(t, adrR("state", "next", "--agent", "a"), 0, "claim")
	must(t, adr("", "state", "claim", "ADR-1/T2", "--agent", "b"), 0, "hold sibling")
	evidence(t, glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md")))
	for range 2 {
		res := adrR("state", "next", "--agent", "a", "--done", "ADR-1/T1")
		must(t, res, 0, "cross-record handoff")
		if m := claimedRe.FindStringSubmatch(res.out); m == nil || m[1] != "ADR-002/T1" {
			t.Fatalf("unexpected successor: %s", res.out)
		}
	}
}

func TestHeldTaskInWithdrawnRecordIsNotOffered(t *testing.T) {
	repo(t)
	accepted(t, 1)
	must(t, adrR("state", "next", "--agent", "a"), 0, "claim")
	must(t, adr("", "status", "set", "ADR-1", "withdrawn"), 0, "withdraw")
	if r := adrR("state", "next", "--agent", "a"); r.code == 0 || claimedRe.MatchString(r.out) {
		t.Fatalf("offered withdrawn work: %+v", r)
	}
}

func TestNextSeesTaskAddedBeforeReadinessReturns(t *testing.T) {
	repo(t)
	accepted(t, 1)
	must(t, adr("", "state", "claim", "ADR-1/T1", "--agent", "b"), 0, "claim first")
	env := &capEnv{}
	read := nextReady(env)
	ready := func(in readyIn) (readyOut, error) {
		must(t, adr("", "task", "add", "ADR-1", "Second"), 0, "add during readiness")
		return read(in)
	}
	code := run(runIn{Env: env, Args: []string{"state", "next", "--agent", "a"}, Ready: ready})
	if code != 0 || !strings.Contains(env.out.String(), "claimed ADR-001/T2 for a") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, env.out.String(), env.err.String())
	}
}

func TestNextRecognisesCompletedForeignDependency(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adr("", "new", "Second"), 0, "new")
	must(t, adr("", "status", "set", "ADR-2", "Accepted"), 0, "accept")
	must(t, adr("", "task", "add", "ADR-2", "Consumer"), 0, "add consumer")
	must(t, adr("", "link", "ADR-2/T1", "depends_on", "ADR-1/T1"), 0, "link")
	evidence(t, glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md")))
	r := adrR("state", "next", "--agent", "a")
	must(t, r, 0, "completed dependency")
	if !strings.Contains(r.out, "claimed ADR-002/T1 for a") {
		t.Fatal(r.out)
	}
}

func TestHandbackRefusesAnUnprovenTestLock(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adrR("state", "next", "--agent", "a"), 0, "claim")
	p := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md"))
	evidence(t, p)
	data := strings.Split(readFile(t, p), "\n")
	for i, line := range data {
		if strings.Contains(line, "test-lock-sha256:") {
			data[i] = ""
		}
	}
	if err := os.WriteFile(p, []byte(strings.Join(data, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := adrR("state", "next", "--agent", "a", "--done", "ADR-1/T1")
	must(t, r, 1, "unverified handback")
	if !strings.Contains(r.err, "lock") || len(claimLines(t, dir)) != 3 {
		t.Fatalf("expected a lock finding and the original claim; got %q", r.err)
	}
}

func TestTrackedStateReadsCRLFAndWritesCanonicalLines(t *testing.T) {
	dir := repo(t)
	accepted(t, 1)
	must(t, adr("", "know", "add", "ADR-1/T1", "first"), 0, "write state")
	p := filepath.Join(dir, "docs", "adr", "state.nq")
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(readFile(t, p), "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, adr("", "know", "add", "ADR-1/T1", "second"), 0, "update CRLF state")
	got := readFile(t, p)
	if strings.Contains(got, "\r") || !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Fatalf("canonical state should preserve both lessons: %q", got)
	}
}
