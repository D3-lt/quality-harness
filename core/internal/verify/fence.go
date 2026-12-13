package verify

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/textx"
	"github.com/D3-lt/quality-harness/core/hooks"
)

const (
	leftRunning = "[adr-verify] UNPROVEN: the fence returned with work it started still running, or its process group was not seen to end, so it did not finish what it began. Recorded as a failure, never as passed; background nothing from a fence."
	noBash      = "[adr-verify] Git Bash was not found. Set CLAUDE_CODE_GIT_BASH_PATH to Git for Windows bin/bash.exe."
)

// Match observed runner summaries. A suite may include both an empty package
// and real assertions, so negative signatures only count without a score.
var (
	ansi        = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	noTests     = regexp.MustCompile(`(?m)^(?:#|ℹ) tests 0\r?$|\[no tests to run\]|\[no test files\]|^no tests ran|collected 0 items|No tests executed!|^No tests found|No test files found|^0 examples|^Ran 0 tests|^NO TESTS RAN|^running 0 tests|test result: \w+\. 0 passed|Total:\s*0\b|Tests run: 0|No tests were found`)
	someTests   = regexp.MustCompile(`(?m)^--- (PASS|FAIL)|^ok\s+\S+\s+[\d.]+s\s*$|^(PASS|FAIL)\s+\S+\s+[\d.]+s\s*$|\b[1-9]\d* (passed|passing|failed|failing)\b|test result: (ok|FAILED)\. [1-9]|OK \([1-9]|Tests: [1-9]|^[1-9]\d* (examples?|tests?),|^not ok [0-9]+`)
	buildFailed = regexp.MustCompile(`(?m)^(?:\S.*\s)?FAIL\s+\S+ \[(?:build|setup) failed\]|^PHP Parse error|^Parse error: syntax error|^(?:# )?SyntaxError:|^IndentationError:|error: could not compile|^error\[E\d+\]|Cannot find module|^\s*Fatal error: Uncaught Error`)
	crash       = regexp.MustCompile(`(?im)^(?:[^:\n]+:\s*)?(?:line \d+:\s*)?(?:\d+\s+)?(?:segmentation fault|bus error|illegal instruction|floating point exception|abort trap(?:: \d+)?|stack overflow|fatal python error:|unhandled exception(?:[.:]|$))`)
	wsl         = regexp.MustCompile(`(?i)could not be found in this WSL 2 distro|WSL integration`)
	docker      = regexp.MustCompile(`(?i)Cannot connect to the Docker daemon|Is the docker daemon running|error during connect`)
	priorExit   = regexp.MustCompile(`^- \d{4}-\d{2}-\d{2} · ` + rows.SHAField + ` · exit 0 · `)
)

func scoredNothing(output string) bool {
	output = ansi.ReplaceAllString(output, "")
	empty, scored := hooks.NodeTestScores(output)
	if empty || scored {
		return !scored
	}
	return noTests.MatchString(output) && !someTests.MatchString(output)
}
func abnormal(code int, output string) bool {
	return code < 0 || code >= 129 && code <= 192 || int64(code) >= 0xc0000000 || crash.MatchString(ansi.ReplaceAllString(output, ""))
}
func environmentFailure(output, cmd string) string {
	output = ansi.ReplaceAllString(output, "")
	switch {
	case wsl.MatchString(output):
		return "the acceptance command ran inside a WSL distro that cannot see the tool. Docker Desktop's WSL integration is likely off for that distro (Settings -> Resources -> WSL Integration)."
	case docker.MatchString(output):
		return "the Docker daemon was unreachable. Start Docker Desktop, or the engine, and re-run."
	}
	if fields := strings.Fields(cmd); len(fields) > 0 {
		head := regexp.QuoteMeta(fields[0])
		if regexp.MustCompile(`(?i)(?:^|[:\s])` + head + `: (?:command not found|not found)|'` + head + `' is not recognized`).MatchString(output) {
			return fmt.Sprintf("`%s` was not found on PATH for the shell that ran the fence. It may exist in an interactive shell and not in this one.", fields[0])
		}
	}
	return ""
}
func failureTail(stdout, stderr string) []string {
	var result []string
	for _, part := range []struct{ name, raw string }{{"stdout", stdout}, {"stderr", stderr}} {
		lines := splitlines(strings.TrimSpace(part.raw))
		if len(lines) == 0 {
			continue
		}
		var folded []string
		for i := 0; i < len(lines); {
			j := i + 1
			for j < len(lines) && lines[j] == lines[i] {
				j++
			}
			line := lines[i]
			if j > i+1 {
				line += fmt.Sprintf("  (x%d)", j-i)
			}
			folded = append(folded, line)
			i = j
		}
		shown := folded[max(0, len(folded)-10):]
		head := fmt.Sprintf("--- last %d line(s) of %s", len(shown), part.name)
		if len(folded) > len(shown) {
			head += fmt.Sprintf(" (of %d after folding %d raw)", len(folded), len(lines))
		} else if len(folded) < len(lines) {
			head += fmt.Sprintf(" (%d raw, folded)", len(lines))
		}
		result = append(result, head)
		result = append(result, shown...)
	}
	return result
}
func excerpt(lines []string) string {
	shown := []string{"  ```"}
	for _, line := range lines {
		visible := textx.Visible(textx.VisibleIn{Text: line, Keep: "\t"}).Text
		safe := grammar.FenceSafe(grammar.FenceSafeIn{Line: visible}).Line
		shown = append(shown, strings.TrimRightFunc("  "+safe, textx.IsSpace))
	}
	return strings.Join(append(shown, "  ```"), "\n")
}

func (v *run) runFence(dir, cmd string, timeout time.Duration, env []string, onStart func(int) error) hooks.ProcessResult {
	bash := hooks.BashExecutable()
	if bash == "" {
		return hooks.ProcessResult{Code: -1, Ended: true, Err: fmt.Errorf("%s", noBash)}
	}
	p := hooks.RunBounded(hooks.Process{Context: v.ctx, Name: bash, Args: []string{"-c", cmd}, Dir: dir, Env: env, Timeout: timeout, OnStart: onStart})
	p.Stdout, p.Stderr = decode([]byte(p.Stdout)), decode([]byte(p.Stderr))
	return p
}

func (v *run) foreground() int {
	format := objectFormat(gitRoot(filepath.Dir(v.task)))
	prior := 0
	for _, line := range splitlines(v.text) {
		if priorExit.MatchString(strings.TrimSpace(line)) && shaFits(line, format) && !checksio.RowIsLockSnapshot(line) {
			prior++
		}
	}
	if prior > 0 {
		noun := "entries"
		if prior == 1 {
			noun = "entry"
		}
		fmt.Fprintf(v.out, "[adr-verify] %s already carries %d exit-0 %s. This run is appended whatever it exits: a failure here reads as the task regressing, not as a migration that did not take. If the fence needs an environment it does not set up for itself (a URL, a path, a service), fix the fence FIRST — that changes the digest once, and the next run records against the fence as it will stand.\n", v.name, prior, noun)
	}
	started := time.Now()
	p := v.runFence(v.cwd, v.cmd, v.fenceTimeout(), nil, nil)
	elapsed := time.Since(started).Round(time.Millisecond).Milliseconds()
	if p.TimedOut {
		fmt.Fprintf(v.out, "[adr-verify] UNRUN: the acceptance fence did not finish within %ds. NOTHING has been written to %s — a run that did not finish is not evidence either way. Fix the hang, or run the fence yourself and use --human if it is genuinely a human-observed check.\n", int64(v.timeout/time.Second), v.name)
		if p.Ended {
			fmt.Fprintln(v.out, "[adr-verify] its process tree was killed.")
		} else {
			fmt.Fprintln(v.out, "[adr-verify] its process tree was NOT confirmed killed — descendants may still be running, and this gate did not see them stop.")
		}
		lines := splitlines(strings.TrimSpace(p.Stdout + p.Stderr))
		if len(lines) > 0 {
			fmt.Fprintln(v.out, "[adr-verify] what it had produced before adr-verify stopped waiting:")
			for _, line := range lines[max(0, len(lines)-10):] {
				fmt.Fprintln(v.out, "  "+line)
			}
		}
		return 2
	}
	if p.Err != nil {
		return v.unrun(p.Err)
	}
	if p.Code == 0 && (p.Left || !p.Ended) {
		p.Code = 1
		p.Stderr += "\n" + leftRunning
	}
	return v.recordRun(p, elapsed, gitSHA(v.cwd))
}

func (v *run) unrun(err error) int {
	if err.Error() == noBash {
		fmt.Fprintln(v.errOut, noBash)
	} else {
		fmt.Fprintf(v.errOut, "[adr-verify] UNRUN: could not run the acceptance fence: %v. Nothing was recorded.\n", err)
	}
	return 2
}

func (v *run) recordRun(p hooks.ProcessResult, elapsed int64, sha string) int {
	output := p.Stdout + p.Stderr
	if p.Code == 0 && scoredNothing(output) {
		p.Code = 1
		p.Stderr += "\n[adr-verify] the acceptance command exited 0 but scored NO tests. A filter that matches nothing is not a passing gate — write the tests the Tests table names, or fix the filter so it selects them."
	}
	if p.Code != 0 {
		if diagnosis := environmentFailure(output, v.cmd); diagnosis != "" {
			p.Stderr += "\n[adr-verify] ENVIRONMENT: " + diagnosis + "\n             This is a machine problem, not a verdict about the code. The run still counts as failed."
		}
	}
	lines := splitlines(v.cmd)
	first := strings.ReplaceAll(strings.TrimSpace(lines[0]), "`", "'")
	if len(lines) > 1 {
		first += " …"
	}
	entry := fmt.Sprintf("- %s · %s · exit %d · `%s` · acceptance-sha256:%s · ms:%d", v.today, sha, p.Code, first, hash(v.cmd), elapsed)
	if steps := v.opts["--steps"]; steps != "" {
		entry += " · steps:" + steps
	}
	if code := v.checkEntry(entry, sha, rows.Vlog); code != 0 {
		return code
	}
	started := time.Now()
	suffix, err := v.lockForRun(p.Code)
	if err != nil {
		return v.fail("the lock for %s could not be written (%s); no row was recorded", v.name, osReason(err))
	}
	lockMS := time.Since(started).Round(time.Millisecond).Milliseconds()
	entry += suffix
	if code := v.checkEntry(entry, sha, rows.Vlog); code != 0 {
		return code
	}
	if p.Code != 0 {
		entry += "\n" + excerpt(failureTail(p.Stdout, p.Stderr))
	}
	if code := v.writeRun(entry, map[string]int64{"fenceMs": elapsed, "lockMs": lockMS}); code != 0 {
		return code
	}
	return p.Code
}
func (v *run) writeRun(block string, timing map[string]int64) int {
	if code := v.appendEntry(verificationLog, block, timing); code != 0 {
		return code
	}
	fmt.Fprintf(v.out, "[adr-verify] WROTE this entry into %s's ## Verification Log — recording the run IS this tool's job, so the file is now modified; commit it with the work it evidences.\n", v.task)
	fmt.Fprintln(v.out, block)
	return 0
}
