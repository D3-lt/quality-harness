// Package verify runs Acceptance fences and writes the evidence read by adr-lint.
package verify

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"adrlint/grammar"
	"github.com/D3-lt/quality-harness/core/hooks"
)

const usage = `adr-verify — run a task's Acceptance command and append tool-written evidence.

Usage: adr-verify <task.md> [--cwd DIR] [--steps S1,S3]
       adr-verify <task1.md> <task2.md> ... [--cwd DIR] [--steps S1,S3]
       adr-verify <task.md> --human "<who observed what>"
       adr-verify <task.md> --background [--steps S1,S3] [--cwd DIR]
       adr-verify <task.md> --mutant <file> [--also-restore <file> ...]
                  --from <text> --to <text> --why <text> [--covers <mechanism>] [--in-place]
       adr-verify <task.md> --mutant-plan <plan-file> --why <text> [--covers <mechanism>] [--in-place]
       adr-verify <task.md> --human-mutant <file> --from <text> --to <text>
                  --test <name> --test-exit <nonzero exit> --why <text>
       adr-verify <task.md> --inverse <plan-file> [--before <ref>] [--cwd DIR]
       adr-verify <task.md> --break-invariants <plan-file> [--before <ref>] [--cwd DIR]
       adr-verify <task.md> --relock [--replace-hashes] [--cwd DIR]
       adr-verify --restore [--cwd DIR]
       adr-verify --sweep <corpus-dir> [--timeout <seconds>] [--json]
       adr-verify --reproduce <repository-relative-task.md>

Runs the bash, sh or shell fence under ## Acceptance using Bash in --cwd,
the task's git root, or its directory. Appends the exit, command, digest,
elapsed milliseconds and any test lock to ## Verification Log. A zero exit
that scored NO tests is recorded and returned as exit 1. --steps records the
ordered step IDs exercised. --human signs off a human-observed check.
--background returns 0 when a detached run starts. Check its log for the result.
An unproven working tree invalidates a background pass. A background timeout
records 124. A foreground timeout returns 2 without writing evidence.

--mutant checks a passing baseline, applies one literal edit and runs the same
fence again. --mutant-plan applies several edits as one mutant. The verdict
in ## Mutation Log is killed (exit 0), survived (1) or inconclusive (4).
By default mutations run in a disposable git worktree when possible.
--in-place permits editing the source tree. --also-restore names extra files
to put back. --restore recovers an interrupted in-place run from its journal.
--human-mutant records a reported kill without running a command.
--inverse tests the hunks in a plan against --before (default HEAD).
--break-invariants also tries the plan's declared invariant breaks.
--relock snapshots existing tests without rerunning the fence. Changing an
existing test hash requires --replace-hashes.
--sweep replays the corpus's current claims without writing evidence. Exit 1
can mean a failed claim, no checks or incomplete reads. Inspect --json for
the separate counts. For multiple tasks the first nonzero status wins.

--reproduce runs a single committed exit-0 claim from the root of a clean,
disposable Git checkout. Only use trusted code. The Bash fence has your
permissions. The verifier writes one JSON report and leaves logs and receipts
alone. It checks the current commit without authenticating a historical row.
Exit 0 reproduced, 1 failed, 2 usage, 4 unproven.`

type options map[string]string

func (o options) has(key string) bool { _, ok := o[key]; return ok }

func (o options) first(keys ...string) string {
	for _, key := range keys {
		if o.has(key) {
			return key
		}
	}
	return ""
}

type run struct {
	ctx                               context.Context
	out, errOut                       io.Writer
	opts                              options
	tasks, alsoRestore                []string
	plan                              string
	task, name, text, cmd, cwd, today string
	timeout                           time.Duration
}

func (v *run) fail(format string, args ...any) int {
	message := fmt.Sprintf(format, args...)
	if !strings.HasPrefix(message, "[adr-verify]") {
		message = "[adr-verify] " + message
	}
	fmt.Fprintln(v.out, message)
	return 2
}

// Main is the native adr-verify entry point. Mutations restore before this
// returns, including when a fence was interrupted.
func Main(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	v := run{ctx: ctx, out: os.Stdout, errOut: os.Stderr}
	return v.main(args)
}

func (v *run) main(args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Fprintln(v.out, usage)
		return 0
	}
	if len(args) > 0 && args[0] == "--reproduce" {
		if len(args) != 2 || args[1] == "" || strings.HasPrefix(args[1], "-") {
			return v.fail("--reproduce requires exactly one repository-relative task path")
		}
		return v.reproduce(args[1])
	}
	opts := options{}
	v.opts = opts
	for i := 0; i < len(args); i++ {
		key := args[i]
		switch key {
		case "--json", "--in-place", "--background", "--restore", "--relock", "--replace-hashes":
			opts[key] = "true"
		case "--cwd", "--human", "--mutant", "--mutant-plan", "--inverse", "--break-invariants", "--before", "--also-restore", "--human-mutant", "--test", "--test-exit", "--from", "--to", "--why", "--covers", "--steps", "--sweep", "--timeout", "--background-run":
			i++
			if i >= len(args) {
				return v.fail("%s needs a value", key)
			}
			raw := args[i]
			opts[key] = raw
			switch key {
			case "--also-restore":
				v.alsoRestore = append(v.alsoRestore, raw)
			case "--test-exit", "--timeout":
				n, err := strconv.Atoi(strings.TrimSpace(raw))
				if key == "--test-exit" {
					if err != nil {
						return v.fail("--test-exit wants the exit code the test returned, not %q", raw)
					}
					if n <= 0 {
						return v.fail("--test-exit must be non-zero: a test that returned %d PASSED, so nothing was killed. A kill claimed on a passing test is refused on its face.", n)
					}
				} else {
					if err != nil {
						return v.fail("--timeout wants a whole number of seconds, not %q", raw)
					}
					if n <= 0 || !durationFits(n) {
						return v.fail("--timeout must be a positive number of seconds, not %d", n)
					}
				}
				opts[key] = strconv.Itoa(n)
			}
		default:
			if strings.HasPrefix(key, "--") {
				return v.fail("unknown option: %s", key)
			}
			v.tasks = append(v.tasks, filepath.Clean(key))
		}
	}
	if code := v.validate(); code != 0 {
		return code
	}
	if id, ok := opts["--background-run"]; ok && len(v.tasks) == 1 {
		path, _ := backgroundFiles(v.tasks[0])
		if !takeHandoff(path, id) {
			return v.fail("could not accept the background lease for run %s", id)
		}
		defer releaseLease(path, id)
	}

	if len(v.tasks) > 1 {
		return v.several()
	}
	if opts.has("--sweep") {
		return v.sweep()
	}
	v.cwd = filepath.Clean(opts["--cwd"])
	if opts.has("--restore") {
		if opts.has("--steps") {
			return v.fail("--steps cannot be combined with --restore; recovery runs no fence, so there is no run whose steps could be named")
		}
		if opts.has("--also-restore") {
			return v.fail("--also-restore cannot be combined with --restore; recovery reads the durable manifest already on disk")
		}
		return v.recoverMutant(true)
	}
	if opts.has("--timeout") || opts.has("--json") {
		return v.fail("--timeout and --json apply to --sweep only")
	}
	if opts.has("--also-restore") && !opts.has("--mutant") {
		return v.fail("--also-restore is valid only with the tool-run --mutant mode")
	}
	if opts.has("--covers") && !opts.has("--mutant") {
		return v.fail("--covers is valid only with the tool-run --mutant mode; it records which declared mechanism a killed mutant bound, and nothing else writes that row")
	}
	if opts.has("--also-restore") && opts.has("--human") {
		return v.fail("--also-restore cannot be combined with --human; no source mutation runs there")
	}
	if opts.has("--steps") && opts.first("--human", "--human-mutant") != "" {
		return v.fail("--steps records the ordered steps a run exercised, and neither --human nor --human-mutant runs the fence: --human records a run you took, and --human-mutant executes nothing at all. There is no run here to name steps for.")
	}
	if len(v.tasks) == 0 {
		return v.fail("%s", usage)
	}
	v.task = v.tasks[0]
	v.name = filepath.Base(v.task)
	if code := v.readTask(); code != 0 {
		return code
	}
	v.today = time.Now().Format(time.DateOnly)
	switch {
	case opts.first("--inverse", "--break-invariants") != "":
		return v.inverse()
	case opts.has("--human-mutant"):
		return v.humanMutant()
	case opts.has("--human"):
		return v.human()
	}

	lines, ok := section(v.text, "Acceptance")
	if !ok {
		return v.fail("%s: no ## Acceptance section", v.name)
	}
	v.cmd = command(lines)
	if v.cmd == "" {
		return v.fail("%s: no non-empty ```bash fence under ## Acceptance (```sh and ```shell are read too; human-observed task? use --human \"<sign-off>\")", v.name)
	}
	if !opts.has("--cwd") {
		v.cwd = filepath.Dir(v.task)
		if root := gitRoot(v.cwd); root != "" {
			v.cwd = root
		}
	}
	if code := v.recoverMutant(false); code != 0 {
		return code
	}
	if opts.has("--relock") {
		return v.relock()
	}
	if opts.has("--steps") {
		if code := v.checkSteps(); code != 0 {
			return code
		}
	}
	switch {
	case opts.has("--background"):
		return v.startBackground()
	case opts.has("--background-run"):
		return v.runBackground()
	case opts.has("--mutant"):
		return v.mutant()
	default:
		return v.foreground()
	}
}

func (v *run) validate() int {
	o := v.opts
	if o.has("--replace-hashes") && !o.has("--relock") {
		return v.fail("--replace-hashes is valid only with --relock")
	}
	if o.has("--before") && o.first("--inverse", "--break-invariants") == "" {
		return v.fail("--before names the ref --inverse or --break-invariants reads a plan's original lines from; without one of them it means nothing")
	}
	if o.first("--inverse", "--break-invariants") != "" {
		if o.has("--inverse") && o.has("--break-invariants") {
			return v.fail("--inverse and --break-invariants are two runs over a plan; give one")
		}
		if key := o.first("--mutant", "--mutant-plan", "--human", "--human-mutant", "--relock", "--restore", "--sweep", "--in-place", "--covers", "--steps", "--also-restore", "--background", "--background-run"); key != "" {
			return v.fail("%s cannot be combined with --inverse or --break-invariants: each of their mutants is a --mutant-plan run of its own, and %s would not say which", key, key)
		}
		if len(v.tasks) > 1 {
			return v.fail("--inverse and --break-invariants record into one task; name it alone")
		}
	}
	if o.has("--background") && o.has("--background-run") {
		return v.fail("--background starts a run and --background-run is the run it starts; give one")
	}
	if o.first("--background", "--background-run") != "" {
		if key := o.first("--mutant", "--mutant-plan", "--human", "--human-mutant", "--relock", "--restore", "--sweep", "--in-place", "--covers", "--also-restore"); key != "" {
			return v.fail("--background cannot be combined with %s: it runs the Acceptance fence once and writes one Verification Log row, and %s does neither of those.", key, key)
		}
	}
	if path, ok := o["--mutant-plan"]; ok {
		if o.first("--mutant", "--from", "--to") != "" {
			return v.fail("--mutant-plan replaces --mutant, --from and --to; give the plan or the single edit, not both")
		}
		data, err := readFile(path)
		if err != nil {
			return v.fail("--mutant-plan could not read %s: %v", path, err)
		}
		if !utf8.Valid(data) {
			return v.fail("--mutant-plan could not read %s: not UTF-8", path)
		}
		v.plan = normalize(string(data))
		o["--mutant"] = path
	}
	if o.has("--relock") {
		if key := o.first("--mutant", "--human-mutant", "--sweep", "--restore", "--human"); key != "" {
			return v.fail("--relock cannot be combined with %s", key)
		}
	}
	if o.has("--in-place") && !o.has("--mutant") {
		return v.fail("--in-place is valid only with the tool-run --mutant mode; without --mutant adr-verify changes no source, so there is nothing to place")
	}
	if len(v.tasks) > 1 {
		if o.first("--background", "--background-run") != "" {
			return v.fail("several tasks cannot be combined with --background: it starts one run for one task, and the call would not say which. Name the task alone, or drop --background.")
		}
		if key := o.first("--mutant-plan", "--mutant", "--human", "--human-mutant", "--relock", "--restore", "--sweep"); key != "" {
			return v.fail("several tasks cannot be combined with %s: it writes a different log or acts on one task, so the call would not say what it claims. Name the task alone, or drop %s.", key, key)
		}
	}
	return 0
}

func section(text, name string) ([]string, bool) {
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		if s.Heading == name {
			return s.Lines, true
		}
	}
	return nil, false
}

func command(lines []string) string {
	f := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: lines})
	if !f.Found {
		return ""
	}
	return grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: f.Body}).Text
}

// Verify all arguments before the first task can run. Each task still runs
// in its own bounded process so an earlier failure cannot mask later results.
func (v *run) several() int {
	seen := map[string]string{}
	for _, task := range v.tasks {
		if info, err := os.Stat(task); err != nil || !info.Mode().IsRegular() {
			return v.fail("task file not found, or not a file: %s — nothing was run or written", task)
		}
		key := pathKey(task)
		if prior, ok := seen[key]; ok {
			return v.fail("%s is given twice (as %s and %s): a task is recorded once per call — nothing was run or written", task, prior, task)
		}
		seen[key] = task
		data, err := readFile(task)
		if err != nil {
			return v.couldNotRead(task, err)
		}
		if _, ok := section(decode(data), "Acceptance"); !ok {
			return v.fail("%s: no ## Acceptance section, so it is not a task — nothing was run or written", task)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return v.fail("could not run adr-verify: %v", err)
	}
	first := 0
	for _, task := range v.tasks {
		args := []string{"adr-verify", task}
		for _, key := range []string{"--cwd", "--steps"} {
			if value, ok := v.opts[key]; ok {
				args = append(args, key, value)
			}
		}
		// The child owns its fence in a separate process group. Let it stop
		// that group on cancellation before escalating to a hard kill.
		r := hooks.RunBounded(hooks.Process{Context: v.ctx, Name: exe, Args: args, Timeout: v.fenceTimeout() + 5*time.Minute, Grace: 5 * time.Second})
		if r.Err != nil || r.Code < 0 {
			r.Stderr += "[adr-verify] UNRUN: this task's run did not finish; nothing is claimed for it.\n"
			r.Code = 2
		}
		for _, line := range splitlines(r.Stdout) {
			fmt.Fprintf(v.out, "%s: %s\n", filepath.ToSlash(task), line)
		}
		for _, line := range splitlines(r.Stderr) {
			fmt.Fprintf(v.errOut, "%s: %s\n", filepath.ToSlash(task), line)
		}
		if first == 0 && r.Code != 0 {
			first = r.Code
		}
	}
	return first
}
