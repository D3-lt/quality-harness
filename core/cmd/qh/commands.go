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
	"github.com/D3-lt/quality-harness/core/internal/syntax"
	"github.com/D3-lt/quality-harness/core/internal/verify"
)

const usage = `usage: qh <command> [arguments]
  adr | adr-context | adr-debt | adr-judge | adr-lint | adr-next | adr-retire-check | adr-state | adr-verify
  arch-lint | postmortem-verify | spec-verify | qh-check | qh-impact | qh-drift | pre-merge-gate
  work-next | worktree | mutate-propose | orientation | host-review | statusline
  qh-doctor | qh-root | sync-standalone | standalone-resolve | install-notices
  corpus-probe | corpus-report | ledger-report | claims-rate | trajectory-metrics
  qh-mcp (tools) | mcp (resources) | --version
  hook <event> | bridge <branch-state|shell-hook> [args] | reviewer-guard
  run-shell-hook | post-edit-check | facts-gate-dispatch | workflow-parse | publish-hook | spec-skip
  branch-state | first-mention <session> <key> | check-command <dir>`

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
	}
	switch name {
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
		return 0
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}
