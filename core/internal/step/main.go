// Package step provides an opt-in view over the normal ADR readiness checks.
package step

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"adrlint/checks/io"
	"adrlint/checks/task"
	"adrlint/corpus"
	"adrlint/next"
	"adrlint/recordfs"
	"github.com/D3-lt/quality-harness/core/hooks"
)

const usage = `usage: qh step CORPUS --task ADR-001/T1 [--check S2 | --resume]

Show one action from a Proof map v1 task. Preview runs no tests. Review
the Acceptance and record the failing test with qh adr-verify FILE --steps S1
using the actual first ID. Confirm why it failed before implementing.

In a trusted checkout, --check S2 runs named Go tests through S2.
If you lost your place, --resume runs named Go tests and reads their
results in plan order. A manual proof or a step with only repeated tests
needs review. Both options can execute project code.
Neither runs the Acceptance from Markdown or writes task evidence.
Use adr-verify for full acceptance and adr-next --task for completion.

  0 next action   1 failed test   2 invalid request
  3 blocked, separate review or no work   4 could not check`

type handoff struct {
	Ref        string `json:"ref"`
	Path       string `json:"path,omitempty"`
	Goal       string `json:"goal,omitempty"`
	Invariants string `json:"invariants,omitempty"`
	Stop       string `json:"stop,omitempty"`
	task.StepOut
}

func Main(args []string) int { return run(args, os.Stdout, os.Stderr, hooks.RunBounded) }

func run(args []string, out, errOut io.Writer, execute runner) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, usage)
		return 0
	}
	var through string
	resume := len(args) == 4 && args[3] == "--resume"
	if resume {
		args = args[:3]
	} else if len(args) == 5 && args[3] == "--check" && args[4] != "" && args[4] != "--resume" {
		through = args[4]
		args = args[:3]
	}
	if len(args) != 3 || args[1] != "--task" || args[0] == "" || strings.HasPrefix(args[0], "-") || !next.ValidTaskRef(args[2]) {
		fmt.Fprintln(errOut, usage)
		return 2
	}
	ref := args[2]
	selected := next.InspectTask(next.InspectIn{Dir: args[0], Ref: ref, Env: corpus.Real{}})
	h := handoff{Ref: ref, Path: filepath.ToSlash(selected.Path)}
	switch {
	case selected.Problem != "":
		h.Action, h.Reason = "unrun", selected.Problem
	case selected.State != "ready":
		h.Action, h.Reason = selected.State, selected.Reason
	case selected.Action != "review_command":
		h.Action, h.Reason = selected.Action, selected.Reason
	default:
		plan := task.ReadProofMap(task.ProofMapIn{Name: ref, Text: selected.Text})
		h.Goal, h.Invariants, h.Stop = plan.Goal, plan.Invariants, plan.Stop
		h.StepOut = task.NextStep(task.StepIn{Plan: plan, RedStep: selected.RedStep, Through: through, Resume: resume, Check: func(refs []checksio.TestRef) task.StepResults {
			if !sameCheckout(args[0], selected) {
				return task.StepResults{Problem: "Check the corpus and task paths. Both must belong to a single Git checkout without linked task files or folders."}
			}
			return checkGo(selected.Root, refs, execute)
		}})
	}
	if err := json.NewEncoder(out).Encode(h); err != nil {
		fmt.Fprintln(errOut, err)
		return 4
	}
	switch h.Action {
	case "implement", "verify_acceptance":
		return 0
	case "record_red":
		if !resume && through == "" {
			return 0
		}
	case "repair":
		return 1
	case "invalid":
		return 2
	case "unrun":
		return 4
	}
	return 3
}

func checkout(dir string) string {
	return recordfs.GitRoot(recordfs.GitRootIn{Env: corpus.Real{}, Dir: dir}).Root
}

// Resolve the paths the reader actually opened. Cleaning a link followed by
// ".." first can pick another checkout. Only the relative suffix is lexical.
func sameCheckout(dir string, selected next.InspectOut) bool {
	if selected.Root == "" {
		return false
	}
	base, err := filepath.EvalSymlinks(dir)
	if err != nil || checkout(base) != selected.Root {
		return false
	}
	target, err := filepath.EvalSymlinks(selected.Path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(dir, selected.Path)
	return err == nil && filepath.IsLocal(rel) && target == filepath.Join(base, rel)
}
