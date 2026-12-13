package hooks

import (
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const checkUsage = "usage: qh-check [--wait] [--again] [--fast] [--commit <git commit arguments>] | qh-check --baseline <tree>"

const checkHelp = `qh-check — run this project's check and record what it observed.

` + checkUsage + `

Run the check declared in .quality-harness.json or inferred from a manifest,
at the repository root. The worktree's checks.jsonl records observations
before and after the command. An unchanged tree can reuse its last pass.
A "prose" declaration lets a pass cover changes to those documents alone.
A tree hash covers no ignored file, environment or service.

  --again             Run even when the ledger already holds a pass.
  --wait              Wait for other heavy runs, up to 1800 seconds by default.
  --fast              Always run fastCheck or an available impact check.
                      Fast runs have a separate fast-checks.jsonl ledger.
  --commit <args>     Require the worktree to match the index. Run fastCheck
                      if declared. Only after a pass, forward args and stdin
                      to git commit, then compare the committed tree.
                      With no fastCheck, commit without running the full suite.
  --baseline <tree>   Keep a separate baseline.jsonl record. Its verdict binds
                      only if both observations match the supplied tree.
  --version           Show the installed version and plugin root.

QUALITY_HARNESS_CHECK_TIMEOUT sets the command timeout in seconds (3600 by
default). QUALITY_HARNESS_WAIT=1 and QUALITY_HARNESS_CHECK_AGAIN=1 enable
--wait and --again. QUALITY_HARNESS_WAIT_MAX_S sets the wait limit.

A normal run returns the check's exit code, 1 for an interruption or a blocked
drift finding, 2 for invalid usage or no runnable check, and 127 if the check
could not start.`

var checkTreeHash = regexp.MustCompile(`^[0-9a-f]{40}(?:[0-9a-f]{24})?$`)

// RunCheckCLI runs qh-check. Only arguments following --commit are handed to git.
func RunCheckCLI(args []string) int {
	exe, _ := os.Executable()
	return runCheckCLI(args, exe)
}

// RunCheckCI classifies a single check and preserves the child status in its
// ledger. A child status alone cannot distinguish setup errors from failures
// or an unfinished check from a successful one.
func RunCheckCI(args []string) int {
	exe, _ := os.Executable()
	c := checkRunner{exe: exe}
	return c.runCI(args)
}

func (c *checkRunner) runCI(args []string) int {
	for _, arg := range args {
		switch arg {
		case "--fast", "--again", "--wait":
		default:
			fmt.Fprintln(os.Stderr, "usage: qh ci qh-check [--fast] [--again] [--wait]")
			return 2
		}
	}
	c.invoke(args)
	switch {
	case c.interrupted:
		return 4
	case c.reused || c.completed == "passed":
		return 0
	case c.completed == "failed":
		return 1
	case c.completed == "no-work":
		return 3
	default:
		return 4
	}
}

type checkRunner struct {
	root, exe           string
	found               lookup
	fast, again, wait   bool
	stop                <-chan os.Signal
	interrupted, reused bool
	landing             *Obj // expected HEAD, index and working tree for a pinned tip
	proven              bool
	completed           string // verdict only when the process tree finished
	runID               string
	baseline            string
	command, origin     string
	prose               []string
}

// Hold one registration across each stage, including the gaps between
// waiting for a lease, checking and starting a commit.
func checkSignals() chan os.Signal {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	return stop
}

func runCheckCLI(args []string, exe string) int {
	c := checkRunner{exe: exe}
	return c.invoke(args)
}

func (c *checkRunner) invoke(args []string) int {
	commitAt := slices.Index(args, "--commit")
	flags := args
	if commitAt >= 0 {
		flags = args[:commitAt]
	}
	if slices.Contains(flags, "--help") || slices.Contains(flags, "-h") {
		fmt.Println(checkHelp)
		return 0
	}
	b := slices.Index(flags, "--baseline")
	for i, arg := range flags {
		if b >= 0 && i == b+1 {
			continue
		}
		switch arg {
		case "--fast":
			c.fast = true
		case "--wait":
			c.wait = true
		case "--again":
			c.again = true
		case "--baseline":
		default:
			fmt.Fprintf(os.Stderr, "qh-check: unknown option: %s\n%s\n", arg, checkUsage)
			return 2
		}
	}
	if b >= 0 {
		if b != 0 || len(flags) != 2 || commitAt >= 0 || !checkTreeHash.MatchString(flags[1]) {
			fmt.Fprintln(os.Stderr, "qh-check: --baseline takes one tree hash and nothing else\n"+checkUsage)
			return 2
		}
		c.baseline = flags[1]
	}
	cwd, err := os.Getwd()
	if err != nil {
		checkNote("the repository root could not be read, so no check is named.")
		return 2
	}
	c.found = gitRepositoryLookup(cwd)
	c.root = c.found.root
	if c.root == "" {
		c.root = canonical(cwd)
	}
	stop := checkSignals()
	defer signal.Stop(stop)
	c.stop = stop
	if commitAt >= 0 {
		return c.commit(args[commitAt+1:], c.runCheckChild)
	}
	code := c.run()
	c.interrupted = c.interrupted || pendingSignal(stop) != nil
	if code == 0 && c.interrupted {
		return 1
	}
	return code
}

func checkNote(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "qh-check: "+format+"\n", args...)
}

func checkSeconds(key string, fallback float64) time.Duration {
	n, err := strconv.ParseFloat(jsTrim(os.Getenv(key)), 64)
	if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		n = fallback
	}
	return time.Duration(max(1, min(math.MaxInt32, n*1000))) * time.Millisecond
}

func checkTimeout() time.Duration { return checkSeconds("QUALITY_HARNESS_CHECK_TIMEOUT", 3600) }

func fastCheckCommand(root string) string {
	cmd := jsTrim(strOr(get(readConfig(root), "fastCheck")))
	if cmd != "" && !constantSuccessCheck(cmd) {
		return cmd
	}
	return ""
}

func (c checkRunner) impactCommand() string {
	if c.exe == "" {
		return ""
	}
	probe := run(30*time.Second, "", nil, "", c.exe, "qh-impact", "--repo", c.root)
	if probe.status != 0 && probe.status != 3 && probe.errorCode() != "ENOENT" {
		first, _, _ := strings.Cut(jsTrim(probe.stderr), "\n")
		if first == "" {
			first = probe.errorCode()
		}
		if first == "" {
			first = "no stderr"
		}
		checkNote("qh-impact probe failed (exit %d: %s); running the full check", probe.status, first)
	}
	if probe.err != nil || probe.status != 0 || jsTrim(probe.stdout) == "" {
		return ""
	}
	return "qh_impact_script=$(" + shellQuote(filepath.ToSlash(c.exe)) + " qh-impact --repo " + shellQuote(c.root) + ") || exit $?; set -e; eval \"$qh_impact_script\""
}

func (c checkRunner) drift() []string {
	if c.exe == "" || c.fast || c.baseline != "" {
		return nil
	}
	probe := run(60*time.Second, "", nil, "", c.exe, "qh-drift", "static", "--repo", c.root)
	if probe.err != nil || probe.status != 1 {
		return nil
	}
	return slices.DeleteFunc(strings.Split(probe.stdout, "\n"), func(s string) bool { return s == "" })
}

func (c *checkRunner) run() int {
	problem := projectConfigProblem(c.root)
	if c.baseline != "" {
		named := checkCommandOrigin(c.root, &c.found)
		if c.found.root == "" || named.command == "" || problem != "" || named.origin == "refused" || named.origin == "unproven" {
			checkNote("no baseline: this repository names no check that can run here.")
			return 2
		}
		c.command, c.origin = named.command, named.origin
		if baselineFor(c.root, c.baseline, c.command) != "" {
			checkNote("a baseline of `%s` on %s is already kept.", c.command, c.baseline[:12])
			return 0
		}
	} else if problem != "" {
		checkNote("UNRUN — %s, so the declared check, fastCheck and prose are UNKNOWN. A replacement would certify something the project did not name; fix the file and run again.", problem)
		return 2
	} else if c.fast {
		c.command, c.origin = fastCheckCommand(c.root), "fast"
		if c.command == "" {
			c.command = c.impactCommand()
		}
		if c.command == "" {
			checkNote("no `fastCheck` that can fail is declared in .quality-harness.json, so `--fast` has nothing to run.")
			return 2
		}
	} else {
		named := checkCommandOrigin(c.root, &c.found)
		switch named.origin {
		case "refused":
			checkNote("the check declared in .quality-harness.json is a constant success and was refused.")
			return 2
		case "unproven":
			checkNote("the repository root could not be read, so no check is named.")
			return 2
		}
		if named.command == "" {
			checkNote("this project has no check to run. Declare one as `check` in .quality-harness.json.")
			return 2
		}
		c.command, c.origin = named.command, named.origin
		if c.found.root != "" {
			c.prose, problem = checkedProseSpecs(c.root)
			if problem != "" {
				checkNote("the `prose` declaration in .quality-harness.json was ignored: %s", problem)
			}
		}
	}
	if pendingSignal(c.stop) != nil {
		c.interrupted = true
		return 1
	}
	reuse := c.baseline == "" && c.found.root != "" && !c.fast && !c.again && os.Getenv("QUALITY_HARNESS_CHECK_AGAIN") != "1"
	if reuse && c.reuse() {
		c.reused = true
		return 0
	}
	wait := c.baseline == "" && (c.wait || os.Getenv("QUALITY_HARNESS_WAIT") == "1")
	turn, code := takeCheckTurn(c.root, c.command, wait, c.stop)
	if code != 0 {
		c.interrupted = true
		return code
	}
	// A predecessor may have certified this tree while we waited (ADR-130).
	if reuse && turn.waited > 0 && c.reuse() {
		c.reused = true
		turn.release()
		return 0
	}
	return c.execute(turn)
}

func (c *checkRunner) execute(turn checkTurn) int {
	baseline := c.baseline != ""
	var beside, besideEnd any
	if !baseline {
		beside = turn.look("")
	}
	started := isoNow()
	cores := runtime.NumCPU()
	load := sampleCheckLoad()
	before := observeWith(c.root, c.prose, false).Set("at", started).Set("load", load)
	if c.landing != nil && !sameObservation(before, c.landing) {
		turn.release()
		checkNote("the working tree, index or HEAD did not match the pinned tip. The check did not run.")
		return 2
	}
	var previous *Obj
	// State resolution also recognizes a physical checkout. A broken
	// GIT_DIR must not turn a rerun in that ledger into a non-Git run.
	gitLedger := c.found.root != "" || findGitDir(c.root) != ""
	if !baseline && gitLedger {
		var err error
		previous, err = c.prepareCheck(before)
		if err != nil {
			turn.release()
			checkNote("%s. The check did not run.", err)
			return 2
		}
	}
	tail := new(checkTail)
	ran := c.runProjectCheck(tail, turn)
	if !baseline && !ran.WaitPending {
		besideEnd = turn.look("at its end, ")
	}
	uncertain := ran.PID > 0 && !ran.Ended
	if ran.WaitPending {
		// A pipe consumer may have stopped reading stderr. Do not send
		// diagnostics to that same stream or touch the copier's tail.
		turn.finishPending(ran)
	} else if uncertain {
		checkNote("process cleanup could not be confirmed. The check or its descendants may still be running.")
		turn.mark("cleanup-unconfirmed", ran.PID)
	} else {
		turn.release()
		if ran.Left {
			checkNote("the check exited leaving subprocesses running. They were stopped, so this run cannot certify a pass.")
		}
	}
	after := observeWith(c.root, c.prose, false).Set("at", isoNow()).Set("load", sampleCheckLoad())
	if ran.Interrupt == nil {
		ran.Interrupt = pendingSignal(c.stop)
	}
	c.interrupted = ran.WaitPending || ran.Interrupt != nil || ran.TimedOut || ran.Signal != ""
	var text string
	if !ran.WaitPending {
		text = tail.verdictText()
	}
	exit, sig, verdict := classifyCheck(ran, text, c.command)
	var drift []string
	incomplete := ran.WaitPending || sig != nil || uncertain || ran.Left
	if !incomplete && (verdict != "unstarted" || ran.Code >= 0) {
		drift = c.drift()
	}
	blocked := len(drift) > 0 && strict(get(readConfig(c.root), "drift"), "block") && strict(exit, float64(0))
	if blocked {
		exit, verdict = float64(1), "failed"
	}
	if !incomplete {
		c.completed = verdict
	}
	var inGit any
	if c.found.ok || gitLedger {
		inGit = gitLedger
	}
	c.runID = randomUUID()
	row := O("id", c.runID, "at", after.Get("at"), "git", inGit, "command", c.command, "origin", c.origin,
		"before", before, "after", after, "exit", exit, "signal", sig, "verdict", verdict, "scoreVersion", checkScoreVersion,
		"cores", cores, "contended", checkContention(load, after.Get("load"), cores),
		"beside", beside, "besideAtEnd", besideEnd, "waitedMs", turn.waited)
	if len(c.prose) > 0 {
		row.Set("prose", c.prose)
	}
	if uncertain {
		row.Set("cleanupConfirmed", false)
	}
	if ran.WaitPending {
		// Invalidate a prior pass without reading or persisting partial output.
		if baseline {
			row.Set("baseline", O("tree", c.baseline, "bound", false))
		}
		_ = appendCommandRow(c.recordPath(), row)
		return 1
	}
	if baseline {
		bound := isTrue(before.Get("ok")) && isTrue(after.Get("ok")) && strict(before.Get("tree"), c.baseline) && strict(after.Get("tree"), c.baseline)
		row.Set("baseline", O("tree", c.baseline, "bound", bound))
		c.recordBaseline(row, bound)
		return 0
	}
	c.recordRun(row, tail)
	if checkEventName(row) == "check.passed" {
		if c.landing != nil {
			c.proven = sameObservation(after, c.landing)
		}
		c.checkHints(row, tail, previous)
	}
	if len(drift) > 0 {
		checkNote("drift: %d call(s) in unit tests reach outside; wrap each (fake clock / fake service) or say `qh-drift: ok <why>`:", len(drift))
		for _, line := range drift[:min(20, len(drift))] {
			checkNote("  %s", line)
		}
		if len(drift) > 20 {
			checkNote("  +%d more", len(drift)-20)
		}
	}
	checkNote("%s", checkLoadLine(load, after.Get("load"), cores))
	if slow := slowRunLineAfter(c.root, row); slow != "" {
		checkNote("%s", slow)
	}
	if verdict == "unstarted" && ran.Err != nil {
		checkNote("the check could not start (%s).", errCode(ran.Err, ran.Err.Error()))
		return 127
	}
	if blocked {
		checkNote("drift is \"block\" in .quality-harness.json, so the check fails.")
		return 1
	}
	// An interrupted or unfinished run cannot grant success to the caller,
	// even if the command trapped the signal and exited zero.
	if n, ok := exit.(float64); ok && !(incomplete && n == 0) {
		return int(n)
	}
	return 1
}
