package verify

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/checks/task"
	"adrlint/grammar/rows"
	"github.com/D3-lt/quality-harness/core/hooks"
)

func (v *run) checkCovers(covers string) int {
	state, names := task.RestsOn(v.text)
	quoted := checksio.PyRepr(covers)
	switch state {
	case task.RestsAbsent:
		return v.fail("--covers %s but %s has no **Rests-on:** header — there is nothing for the name to be checked against. Declare the mechanisms the Acceptance fence's claim rests on first.", quoted, v.name)
	case task.RestsUnreadable:
		return v.fail("--covers %s but %s's **Rests-on:** could not be read as a declaration of mechanisms; adr-lint says what it expected.", quoted, v.name)
	}
	if !slices.Contains(names, strings.TrimSpace(covers)) {
		listed := "nothing"
		if len(names) > 0 {
			listed = "`" + strings.Join(names, "`, `") + "`"
		}
		return v.fail("--covers %s names no mechanism %s declared. **Rests-on:** declares %s. A mutant may only bind a mechanism the task already admits its fence rests on.", quoted, v.name, listed)
	}
	return 0
}

func (v *run) mutant() int {
	o := v.opts
	if !o.has("--mutant-plan") && (!o.has("--from") || !o.has("--to")) {
		return v.fail("--mutant needs --from <text> and --to <text> (use --to '' to delete). --why <text> is required too.")
	}
	why := strings.TrimSpace(o["--why"])
	if why == "" {
		return v.fail("--mutant needs --why '<what this mutant kills>' — a recorded mutant with no stated target is a row, not evidence.")
	}
	if covers, ok := o["--covers"]; ok {
		if code := v.checkCovers(covers); code != 0 {
			return code
		}
	}
	for _, name := range []string{mutationLog, verificationLog} {
		if _, ok := section(v.text, name); !ok {
			return v.fail("%s: no ## %s section — add one (see the bundled task-template.md) before recording mutants.", v.name, name)
		}
	}

	v.cwd = resolved(v.cwd)
	sha := gitSHA(v.cwd)
	var edits []edit
	var verdicts []string
	if o.has("--mutant-plan") {
		var err error
		edits, verdicts, err = planEdits(v.cwd, v.plan)
		if err != nil {
			return v.fail("%v", err)
		}
	} else {
		e, err := singleEdit(v.cwd, o["--mutant"], o["--from"], o["--to"])
		if err != nil {
			return v.fail("%v", err)
		}
		edits = []edit{e}
	}

	p, swept := v.place(edits)
	defer p.dispose(v.errOut)
	for _, line := range verdicts {
		fmt.Fprintln(v.out, line)
	}
	for _, line := range swept {
		fmt.Fprintln(v.out, "[adr-verify] "+line)
	}
	if err := v.ctx.Err(); err != nil {
		return v.unrun(err)
	}

	tx := &transaction{Version: journalVersion, Owner: owner{PID: os.Getpid()}, Phase: "baseline", Dir: p.dir, From: o["--from"], To: o["--to"], Plan: v.plan, Why: why, Cmd: v.cmd}
	if p.id == "" {
		tx.journal = journalPath(v.cwd)
	}
	var targets []string
	for i, e := range edits {
		tx.Members = append(tx.Members, member{Role: "target", Path: p.targets[i], Existed: boolPtr(true), Original: e.original, Mutated: e.mutated})
		targets = append(targets, e.rel)
	}
	for _, raw := range v.alsoRestore {
		if err := tx.secondary(raw); err != nil {
			return v.fail("%v", err)
		}
	}
	rel := strings.Join(targets, ", ")
	outcome, code := v.measure(tx, p, rel)
	if code != 0 {
		return code
	}
	if err := v.ctx.Err(); err != nil {
		return v.unrun(err)
	}
	// Do not publish a verdict until every transaction member is restored.
	if outcome.verdict != "" {
		mutationSHA := sha
		if p.id == "" {
			mutationSHA = gitSHA(v.cwd)
		}
		if code := v.recordMutation(rel, why, mutationSHA, outcome); code != 0 {
			return code
		}
	}
	before := v.text
	recorded := v.recordRun(outcome.clean, outcome.elapsed, sha)
	if v.text == before {
		return recorded
	}
	if outcome.verdict == "" {
		if p.id != "" && strings.Contains(ansi.ReplaceAllString(outcome.clean.Stdout+outcome.clean.Stderr, ""), "Cannot find module") {
			fmt.Fprintln(v.out, "[adr-verify] COULD NOT RUN: the output names a module that is not there. That is the worktree, not a verdict about the code.")
			return 4
		}
		return 1
	}
	return verdictExit[outcome.verdict]
}

type measurement struct {
	clean           hooks.ProcessResult
	elapsed         int64
	verdict, detail string
	code            int
}

func (v *run) measure(tx *transaction, p *placement, rel string) (out measurement, status int) {
	if err := tx.arm(); err != nil {
		return out, v.fail("could not arm the mutant journal (%v); refusing before the clean fence. No mutation was applied and no evidence was written.", err)
	}
	var failures []string
	defer func() {
		if len(failures) == 0 {
			failures = tx.restore()
		}
		if len(failures) > 0 {
			status = v.unresolved(tx.journal, "live cleanup", failures)
		} else if tx.journal != "" {
			if err := os.Remove(tx.journal); err != nil && !os.IsNotExist(err) {
				status = v.fail("restored every transaction member but could not remove the journal (%v); no Mutation Log row was written and %s remains.", err, tx.journal)
			}
		}
	}()
	var onStart func(int) error
	var outside []string
	if p.id != "" {
		onStart = p.own
		outside = outsideDirs(v.cmd)
	}
	env := append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	run := func() hooks.ProcessResult {
		r := v.runFence(tx.Dir, v.cmd, v.fenceTimeout(), env, onStart)
		p.ended = p.ended && r.Ended
		return r
	}
	start := time.Now()
	if err := tx.dropBytecode(); err != nil {
		return out, v.fail("UNPROVEN: %v. Nothing was mutated and no row was written.", err)
	}
	clean := run()
	out.elapsed = time.Since(start).Round(time.Millisecond).Milliseconds()
	if clean.TimedOut {
		fmt.Fprintf(v.out, "[adr-verify] UNPROVEN: the clean acceptance fence did not finish within %ds. No mutant was applied and no Mutation Log row was written.\n", int64(v.timeout/time.Second))
		if !clean.Ended {
			fmt.Fprintln(v.out, "[adr-verify] its process tree was NOT confirmed killed — descendants may still be running, and this gate did not see them stop.")
		}
		lines := splitlines(strings.TrimSpace(clean.Stdout + clean.Stderr))
		if len(lines) > 0 {
			fmt.Fprintln(v.out, "[adr-verify] what the clean fence had produced before adr-verify stopped waiting:")
			for _, line := range lines[max(0, len(lines)-10):] {
				fmt.Fprintln(v.out, "  "+line)
			}
		}
		return out, 1
	}
	if clean.Err != nil {
		return out, v.unrun(clean.Err)
	}
	if clean.Code == 0 && (clean.Left || !clean.Ended) {
		clean.Code = 1
		clean.Stderr += "\n" + leftRunning
	}
	out.clean = clean
	output := clean.Stdout + clean.Stderr
	if clean.Code != 0 || scoredNothing(output) {
		observed := "the clean fence exited 0 but reported that no tests ran"
		if reason := environmentFailure(output, v.cmd); reason != "" {
			observed = "the clean fence failed for a machine reason: " + reason
		} else if clean.Code != 0 {
			observed = fmt.Sprintf("the clean fence exited %d before any mutant ran", clean.Code)
		}
		fmt.Fprintf(v.out, "[adr-verify] UNPROVEN: %s. No mutant was applied and no Mutation Log row was written.\n", observed)
		if p.id != "" {
			fmt.Fprintln(v.out, "[adr-verify] it ran in a worktree, which holds no ignored file (a dependency directory, a build output): if the fence needs one, have it make it, or run with --in-place.")
		}
		for _, line := range failureTail(clean.Stdout, clean.Stderr) {
			fmt.Fprintln(v.out, "  "+line)
		}
		return out, 0
	}
	// Baseline-generated outputs are not valid input to the second fence.
	failures = tx.restore()
	if len(failures) > 0 {
		return out, 2
	}
	if err := v.ctx.Err(); err != nil {
		return out, v.unrun(err)
	}
	if err := tx.advance(); err != nil {
		return out, v.fail("could not advance the mutant journal (%v); refusing before mutation. The clean fence ran, but no evidence was written.", err)
	}
	for _, m := range tx.Members {
		if m.Role == "target" {
			if err := putMember(tx.Dir, m.Path, m.Mutated, false); err != nil {
				return out, v.fail("could not apply mutant to %s: %v", m.Path, err)
			}
		}
	}
	if p.id != "" {
		fmt.Fprintf(v.out, "[adr-verify] MUTANT APPLIED to %s in the worktree; this checkout's copy is untouched.\n", rel)
	} else {
		fmt.Fprintf(v.out, "[adr-verify] MUTANT APPLIED to %s: this file is deliberately broken until the fence finishes.\n", rel)
		fmt.Fprintf(v.out, "[adr-verify] if this run is killed, restore it with `adr-verify --restore --cwd %s`.\n", v.cwd)
	}
	for _, path := range p.targets {
		if err := v.syntaxCheck(path); err != nil {
			fmt.Fprintf(v.out, "[adr-verify] the mutant does not parse: %v\n", err)
			fmt.Fprintln(v.out, "[adr-verify] a mutant that does not build has NOT been tested — it has been skipped. Rewrite it so it still parses.")
			return out, 2
		}
	}
	mutated := run()
	if mutated.TimedOut {
		return out, v.fail("UNRUN: the fence did not finish within %ds with the mutant applied, so nothing was learned about whether the tests notice it.", int64(v.timeout/time.Second))
	}
	if mutated.Err != nil {
		return out, v.unrun(mutated.Err)
	}
	out.code = mutated.Code
	out.verdict, out.detail = grade(mutated, v.cmd, outside)
	return out, 0
}

func grade(p hooks.ProcessResult, cmd string, outside []string) (string, string) {
	output := p.Stdout + p.Stderr
	switch {
	case p.Left || !p.Ended:
		return "inconclusive", leftRunning
	case p.Code == 0 && len(outside) > 0:
		return "inconclusive", fmt.Sprintf("this fence never sees the mutated copy: it names %s, an existing directory outside the worktree it ran in, so its pass says nothing about the mutant. Run it with --in-place if it must work there", strings.Join(outside, ", "))
	case p.Code == 0:
		return "survived", "the fence passed with the mechanism broken; it may not materialize, compile, load, or assert on the changed path"
	case abnormal(p.Code, output):
		return "inconclusive", "the fence terminated abnormally, not on an assertion"
	case scoredNothing(output):
		return "killed", "the mutant fence failed scoring no tests, while the clean fence passed scoring tests — so the mutant is what removed them"
	case buildFailed.MatchString(ansi.ReplaceAllString(output, "")):
		return "inconclusive", "the fence failed on a build/parse error, not an assertion"
	case environmentFailure(output, cmd) != "":
		return "inconclusive", "the fence failed for a machine reason"
	default:
		return "killed", "a test went red"
	}
}

func (v *run) recordMutation(rel, why, sha string, out measurement) int {
	entry := fmt.Sprintf("- %s · %s · mutant %s · exit %d · `%s` · %s · acceptance-sha256:%s", v.today, sha, out.verdict, out.code, rel, why, hash(v.cmd))
	if covers, ok := v.opts["--covers"]; ok {
		entry += " · covers:" + strings.TrimSpace(covers)
	}
	if code := v.checkEntry(entry, sha, rows.Mlog); code != 0 {
		return code
	}
	if out.verdict != "killed" {
		entry += "\n" + excerpt(splitlines(out.detail))
	}
	if code := v.appendEntry(mutationLog, entry, nil); code != 0 {
		return code
	}
	fmt.Fprintln(v.out, entry)
	if out.verdict != "killed" {
		fmt.Fprintf(v.out, "[adr-verify] NOT evidence: %s. Only `killed` counts (adr-verify exits %d; the `exit %d` in the row above is the FENCE's code).\n", out.detail, verdictExit[out.verdict], out.code)
	}
	return 0
}
