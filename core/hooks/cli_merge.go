package hooks

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// --no-renames is essential. An archived record renamed out of its archive
// must be checked under its old name as well as under the new one.
func landingPaths(tree, raw string) (paths, syntax []string, ok bool) {
	for raw != "" {
		header, rest, found := strings.Cut(raw, "\x00")
		fields := strings.Fields(header)
		if !found || len(fields) != 5 || !strings.HasPrefix(header, ":") {
			return nil, nil, false
		}
		rel, tail, found := strings.Cut(rest, "\x00")
		if !found || !utf8.ValidString(rel) || !filepath.IsLocal(rel) {
			return nil, nil, false
		}
		raw = tail
		file := filepath.Join(tree, filepath.FromSlash(rel))
		paths = append(paths, file)
		if fields[1] == "100644" || fields[1] == "100755" {
			switch filepath.Ext(file) {
			case ".mjs", ".cjs", ".sh", ".bash", ".json", ".jsonc", ".py", ".php":
				syntax = append(syntax, file)
			}
		}
	}
	return paths, syntax, true
}

func landingBatch(exe, scratch, tree, tip, base string, paths, syntax []string, stop <-chan os.Signal) string {
	if len(paths) == 0 {
		return "ok"
	}
	const window = 300000
	data, err := json.Marshal(map[string]any{"paths": paths, "syntaxPaths": syntax, "deadline": nowMs() + window, "timeoutMs": 30000, "windowMs": window, "cwd": tree})
	if err != nil {
		return "FAIL(incomplete)"
	}
	// The inner hook owns separate process groups. Let it cancel and reap
	// them before escalating to a kill of the wrapper.
	result := RunBounded(Process{Name: exe, Args: []string{"bridge", "shell-hook", shkFactsGate, "--batch", "--landing"}, Dir: tree,
		Env:   environ(map[string]string{"QH_ADR_LINT_DEFER": "0", "QH_LOCK_DRIFT_PASS": "", "QUALITY_HARNESS_ADR_LEDGER": filepath.Join(scratch, "adr-ledger"), "QUALITY_HARNESS_HISTORY_BASES": tip + " " + base}),
		Stdin: strings.NewReader(string(data)), Stdout: io.Discard, Stderr: os.Stderr, Interrupt: stop, Grace: 5 * time.Second, Timeout: window*time.Millisecond + 15*time.Second})
	if result.Interrupt != nil {
		return "interrupted"
	}
	if result.Err != nil || !result.Ended || result.Left {
		fmt.Fprintln(os.Stderr, "pre-merge-gate: could not complete the artifact pass", result.Err)
		return "FAIL(incomplete)"
	}
	switch result.Code {
	case 0:
		return "ok"
	case 1:
		return "FAIL(findings)"
	case 3:
		return "FAIL(incomplete)"
	}
	return fmt.Sprintf("FAIL(exit %d)", result.Code)
}

// RunPreMergeCLI checks one pinned tip. Only a clean checkout of that exact
// commit may reuse its ledger. Reuse is reported from the checker itself:
// a project's stdout cannot forge a reuse decision.
func RunPreMergeCLI(args []string) int {
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: pre-merge-gate.sh <repo> <tip-ref> [<base-ref>]")
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		fmt.Println("pre-merge-gate: UNRUN", err)
		return 2
	}
	stop := checkSignals()
	defer signal.Stop(stop)
	report, code := runPreMerge(args, exe, stop)
	if pendingSignal(stop) != nil {
		report, code = "UNRUN interrupted", 2
	}
	fmt.Println("pre-merge-gate:", report)
	return code
}

func runPreMerge(args []string, exe string, stop <-chan os.Signal) (report string, status int) {
	interrupted := false
	unrun := func(reason string) (string, int) {
		if interrupted {
			reason = "interrupted"
		}
		return "UNRUN " + reason, 2
	}
	repo, err := filepath.Abs(args[0])
	if err != nil {
		return unrun("could not resolve " + args[0])
	}
	at := func(dir string, args ...string) (string, bool) {
		if interrupted {
			return "", false
		}
		v := RunBounded(Process{Name: "git", Args: append([]string{"-C", dir}, args...), Env: environ(gitEnv(nil)), Timeout: 2 * time.Minute, Grace: time.Second, Interrupt: stop})
		interrupted = v.Interrupt != nil
		return v.Stdout, v.Err == nil && v.Code == 0 && v.Ended && !v.Left
	}
	ref := func(name string) string {
		sha, ok := at(repo, "rev-parse", "--verify", "--quiet", "--end-of-options", name+"^{commit}")
		if sha = strings.TrimSpace(sha); !ok || !bsFullSha.MatchString(sha) {
			return ""
		}
		return sha
	}
	if _, ok := at(repo, "rev-parse", "--git-dir"); !ok {
		return unrun(args[0] + " is not a git repository")
	}
	tip := ref(args[1])
	if tip == "" {
		return unrun("unknown tip " + args[1])
	}
	base := ""
	if len(args) == 3 {
		base = args[2]
	}
	if base == "" {
		common, ok := at(repo, "merge-base", tip, "main")
		if !ok {
			return unrun("no base given and no merge base with main")
		}
		base = strings.TrimSpace(common)
	}
	baseSHA := ref(base)
	if baseSHA == "" {
		return unrun("unknown base " + base)
	}
	pinned, ok := at(repo, "rev-parse", "--verify", tip+"^{tree}")
	if pinned = strings.TrimSpace(pinned); !ok || !checkTreeHash.MatchString(pinned) {
		return unrun("could not read the pinned tree")
	}
	expected := O("ok", true, "head", tip, "tree", pinned, "index", pinned)
	scratch, err := os.MkdirTemp("", "qh-gate-")
	if err != nil {
		return unrun(err.Error())
	}
	tree := filepath.Join(scratch, "tree")
	added := false
	// A checkout hook can fail after Git registers the worktree. Attempt
	// removal on every path, and keep the signal handler until cleanup ends.
	defer func() {
		removed := git(2*time.Minute, nil, "-C", repo, "worktree", "remove", "--force", tree)
		if added && (removed.err != nil || removed.status != 0) {
			report, status = unrun("could not remove the scratch worktree registration for " + tree)
		}
		if err := os.RemoveAll(scratch); err != nil {
			report, status = unrun(err.Error())
		}
	}()
	if _, added = at(repo, "worktree", "add", "--detach", tree, tip); !added {
		return unrun("could not check out " + tip)
	}
	if !sameObservation(observe(tree), expected) {
		return unrun("the scratch checkout does not match the pinned tip")
	}
	raw, ok := at(tree, "diff", "--raw", "-z", "--no-renames", "--no-ext-diff", baseSHA, tip, "--")
	if !ok {
		return unrun("could not list the changed paths")
	}
	paths, syntax, ok := landingPaths(tree, raw)
	if !ok {
		return unrun("could not decode the changed paths")
	}
	artifact := landingBatch(exe, scratch, tree, tip, baseSHA, paths, syntax, stop)
	if artifact == "interrupted" || pendingSignal(stop) != nil {
		return unrun("interrupted")
	}
	if len(paths) > 0 && !sameObservation(observe(tree), expected) {
		return unrun("the artifact pass did not leave the pinned tree intact")
	}
	checkRoot := tree
	if dirty, ok := at(repo, "status", "--porcelain", "--untracked-files=normal"); ok && dirty == "" && ref("HEAD") == tip {
		checkRoot = repo
	}
	if interrupted || pendingSignal(stop) != nil {
		return unrun("interrupted")
	}
	found := gitRepositoryLookup(checkRoot)
	if found.root == "" {
		return unrun("could not read the project checkout")
	}
	runner := checkRunner{exe: exe, root: found.root, found: found, again: checkRoot == tree, landing: expected, stop: stop}
	code := runner.run()
	if runner.interrupted || pendingSignal(stop) != nil {
		return unrun("interrupted")
	}
	if code == 0 && !runner.reused && !runner.proven {
		return unrun("the check exited zero without proving a pass on the pinned tree")
	}
	check := "ok"
	if code != 0 {
		check = fmt.Sprintf("FAIL(exit %d)", code)
	} else if runner.reused {
		check = "ok(reused)"
	}
	verdict, exit := "GREEN", 0
	if artifact != "ok" || code != 0 {
		verdict, exit = "RED", 1
	}
	return fmt.Sprintf("%s tip=%.12s files=%d artifact+lock-drift=%s check=%s", verdict, tip, len(paths), artifact, check), exit
}
