package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"adrlint/cli/adr"
	"adrlint/cli/drift"
	"adrlint/cli/impact"
	"adrlint/cli/lint"
	"adrlint/corpus"
	"adrlint/next"
	"adrlint/recordfs"
	"github.com/D3-lt/quality-harness/core/hooks"
	"github.com/D3-lt/quality-harness/core/internal/gates"
	"github.com/D3-lt/quality-harness/core/internal/mcp"
	"github.com/D3-lt/quality-harness/core/internal/plugin"
	"github.com/D3-lt/quality-harness/core/internal/propose"
	"github.com/D3-lt/quality-harness/core/internal/standalone"
	"github.com/D3-lt/quality-harness/core/internal/step"
	"github.com/D3-lt/quality-harness/core/internal/syntax"
	"github.com/D3-lt/quality-harness/core/internal/verify"
)

const usage = `usage: qh <command> [arguments]
  ci <gate> [arguments]     use common exit codes (qh ci --help)
  adr | adr-context | adr-debt | adr-judge | adr-lint | adr-next | adr-retire-check | adr-state | adr-verify
  arch-lint | postmortem-verify | spec-verify | qh-check | qh-impact | qh-drift | pre-merge-gate
  step | work-next | worktree | mutate-propose | orientation | host-review | statusline
  qh-doctor | qh-root | sync-standalone | standalone-resolve | install-notices
  corpus-probe | corpus-report | ledger-report | claims-rate | trajectory-metrics
  qh-mcp (tools) | mcp (resources) | --version
  hook <event> | bridge <branch-state|shell-hook> [args] | reviewer-guard
  run-shell-hook | post-edit-check | facts-gate-dispatch | workflow-parse | publish-hook | spec-skip
  branch-state | first-mention <session> <key> | check-command <dir>`

// Keep the installed gates' exit contract in one place. Some gates pass on a
// child status or use the same code for a finding and an invocation error.
const gateExitCodes = `
Exit codes by gate (direct invocation)
  adr-debt           0 report · 1 broken pointer, bad dir or usage · 2 read error
  adr-judge          0 advisory, even with findings · 2 usage or input error
  adr-lint           0 pass · 1 finding, usage or missing input · 2 could not run
                     3 UNPROVEN (incomplete evidence)
  adr-next           0 ready or no tasks dir in text mode · 3 nothing ready
                     1 usage or input error · --batch reports status per line
  adr-retire-check   0 pass · 1 finding, usage or bad path · 2 read error
  adr-verify         0 success · 1 failed · 2 usage or run error · 4 unreadable
                     task, background launch failure or inconclusive evidence
  arch-lint          0 pass · 1 finding, usage or missing file · 2 read error
  postmortem-verify  0 pass · 1 finding or usage · 2 missing or unreadable file
  qh-check           0 success · 1 blocked or interrupted · 2 usage or setup
                     127 could not start · 130/143 interrupted while waiting
  qh-mcp             0 end of input · 1 stream error · 2 usage or registry error
  qh-root            0 found · 1 no install found · 2 usage
  spec-verify        0 pass · 1 invalid structure · 2 missing test or usage
                     3 failing test · 4 could not run

adr-verify and qh-check can also return the child command's status. Check the
output for shared codes. Zero means started for adr-verify --background and
baseline processed for qh-check --baseline.

` + ciHelp

const ciHelp = `usage: qh ci <gate> [arguments]
  0 pass or advice only
  1 finding or a completed check failed
  2 usage error, unsupported mode or unknown gate
  3 unproven evidence or no work
  4 could not run, read an input or finish the check

For a numbered corpus, qh ci adr-next docs/adr --brief returns a summary.
Use qh ci adr-next docs/adr --task ADR-112/T1 to inspect one task.

Use one adr-lint record or one adr-next target. The record gates also accept
adr-debt, adr-judge, adr-retire-check, arch-lint, postmortem-verify and
spec-verify. Use qh-root to check for an installation. For project commands:
  qh ci qh-check [--fast] [--again] [--wait]
  qh ci adr-verify --reproduce TASK    run a reviewed claim in a clean, trusted clone
Batch, informational, commit and server modes are outside this contract.

CI example (sh)
  rc=0
  qh ci spec-verify --implemented spec.md || rc=$?
  case $rc in
    0) echo pass ;; 1) echo finding ;; 2) echo usage ;;
    3) echo unproven ;; 4) echo could-not-run ;; *) echo unexpected-status ;;
  esac
  exit "$rc"`

// Keep the direct command ABI, including raw child statuses, separate from
// the CI contract. Do not infer the result from a human-readable diagnostic.
func runCI(args []string, exe string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(ciHelp)
		return 0
	}
	invalid := func() int {
		fmt.Fprintln(os.Stderr, ciHelp)
		return 2
	}
	if len(args) == 0 {
		return invalid()
	}
	name, args := args[0], args[1:]
	for _, arg := range args {
		switch arg {
		case "--version", "-h", "--help", "--rubric", "--batch":
			return invalid()
		}
	}
	switch name {
	case "adr-lint":
		return lint.CI(args)
	case "adr-next":
		result := next.CI(next.MainIn{Env: corpus.Real{}, Args: args, Stdin: os.Stdin, Exe: exe})
		fmt.Fprint(os.Stdout, result.Stdout)
		fmt.Fprint(os.Stderr, result.Stderr)
		return result.Code
	case "adr-verify":
		if len(args) != 2 || args[0] != "--reproduce" {
			return invalid()
		}
		return verify.Main(args)
	case "qh-check":
		return hooks.RunCheckCI(args)
	case "qh-root":
		code := hooks.RunRootCLI(args)
		if code == 1 {
			return 4
		}
		return code
	case "adr-judge", "adr-debt", "adr-retire-check", "arch-lint", "spec-verify", "postmortem-verify":
		return gates.CI(name, args)
	}
	return invalid()
}

// A gate reports the manifest beside the launcher that invoked it. Its name
// can't be inferred from argv[0] now that the commands share one binary.
func command(name string, args []string) int {
	exe, _ := os.Executable()
	root := os.Getenv("CLAUDE_PLUGIN_ROOT")
	if root == "" {
		root = filepath.Dir(filepath.Dir(exe))
	}
	if slices.Contains(plugin.Gates, name) || name == "mcp-lint" {
		os.Setenv("ADR_LINT_PLUGIN_ROOT", root)
		if len(args) == 1 && args[0] == "--version" {
			fmt.Println(recordfs.GateIdentity(recordfs.GateIdentityIn{Env: corpus.Real{}, Tool: name, Exe: exe}).Text)
			return 0
		}
		// A later --help may belong to another command, e.g. qh-check --commit.
		if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") && name != "mcp-lint" {
			defer fmt.Println(gateExitCodes)
		}
	}
	switch name {
	case "ci":
		os.Setenv("ADR_LINT_PLUGIN_ROOT", root)
		return runCI(args, exe)
	case "adr":
		return adr.Main(args)
	case "adr-verify":
		return verify.Main(args)
	case "adr-state":
		return hooks.RunADRStateCLI(args)
	case "qh-doctor", "standalone-resolve", "sync-standalone", "install-notices":
		return standalone.Main(name, args)
	case "workflow-parse":
		return syntax.RunWorkflowCLI(args)
	case "post-edit-check":
		return hooks.RunPostEditCLI(args)
	case "facts-gate-dispatch":
		os.Setenv("ADR_LINT_PLUGIN_ROOT", root)
		return hooks.RunFactsCLI(args, gates.Check)
	case "corpus-probe":
		return hooks.RunCorpusProbeCLI(args)
	case "step":
		return step.Main(args)
	case "work-next":
		return hooks.RunWorkNextCLI(args)
	case "worktree":
		return verify.WorktreeCLI(args)
	case "mutate-propose":
		return propose.Main(args)
	case "pre-merge-gate":
		return hooks.RunPreMergeCLI(args)
	case "adr-judge", "adr-debt", "adr-retire-check", "arch-lint", "spec-verify", "postmortem-verify":
		return gates.Main(name, args)
	case "qh-check":
		return hooks.RunCheckCLI(args)
	case "host-review":
		return hooks.RunHostReviewCLI(args)
	case "branch-state":
		return hooks.RunBranchState(args, os.Stdin, os.Stdout)
	case "run-shell-hook":
		return hooks.RunBridge("shell-hook", args)
	case "spec-skip":
		return hooks.RunSpecSkipCLI(args)
	case "publish-hook":
		return hooks.RunPublishCLI(args)
	case "statusline":
		return hooks.RunStatuslineCLI(args)
	case "claims-rate":
		return hooks.RunClaimsRateCLI(args)
	case "ledger-report":
		return hooks.RunLedgerReportCLI(args)
	case "trajectory-metrics":
		return hooks.RunTrajectoryMetricsCLI(args)
	case "corpus-report":
		return hooks.RunCorpusReportCLI(args)
	case "adr-lint":
		return lint.Main(args)
	case "mcp-lint":
		return lint.ReadOnly(args)
	case "adr-next":
		result := next.Main(next.MainIn{Env: corpus.Real{}, Args: args, Stdin: os.Stdin, Exe: exe})
		fmt.Fprint(os.Stdout, result.Stdout)
		fmt.Fprint(os.Stderr, result.Stderr)
		return result.Code
	case "qh-impact":
		return impact.Main(args)
	case "qh-drift":
		return drift.Main(args)
	case "qh-root":
		return hooks.RunRootCLI(args)
	case "orientation":
		return hooks.RunOrientationCLI(args)
	case "adr-context":
		return hooks.RunContextCLI(args)
	case "qh-mcp":
		if len(args) > 0 {
			if args[0] == "--help" || args[0] == "-h" {
				fmt.Println("usage: qh-mcp\nServe read-only quality-harness tools over JSON-RPC on stdin and stdout.")
				return 0
			}
			fmt.Fprintf(os.Stderr, "qh-mcp: unknown option: %s\nqh-mcp: this server takes no arguments; it speaks JSON-RPC on stdin.\n", args[0])
			return 2
		}
		v := version
		var manifest struct{ Version string }
		if b, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json")); err == nil && json.Unmarshal(b, &manifest) == nil && manifest.Version != "" {
			v = manifest.Version
		}
		return mcp.Serve(os.Stdin, os.Stdout, v)
	case "--help", "-h", "help":
		fmt.Println(usage)
		fmt.Println(gateExitCodes)
		return 0
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}
