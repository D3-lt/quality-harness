package task

import (
	"fmt"
	"slices"

	"adrlint/checks/io"
)

// StepResults contains only observed verdicts. A missing test is not a pass.
// Problem invalidates the run as a whole (for example a timeout).
type StepResults struct {
	Observed map[checksio.TestRef]bool
	Problem  string
}

type StepIn struct {
	Plan             ProofMapOut
	RedStep, Through string
	Check            func([]checksio.TestRef) StepResults
}

type StepOut struct {
	Action string     `json:"action"`
	Step   *ProofStep `json:"step,omitempty"`
	Reason string     `json:"reason,omitempty"`
}

// NextStep offers one instruction. Each explicit check revalidates the
// implementation prefix on this tree. Nothing here writes task evidence.
func NextStep(in StepIn) StepOut {
	steps := in.Plan.Steps
	if in.Plan.Problem != "" || len(steps) == 0 {
		return StepOut{Action: "inspect_evidence", Reason: in.Plan.Problem}
	}
	through := 0
	if in.Through != "" {
		through = slices.IndexFunc(steps, func(s ProofStep) bool { return s.ID == in.Through })
		if through <= 0 {
			return StepOut{Action: "invalid", Reason: "--check requires an implementation step ID after the initial red test"}
		}
	}
	if steps[0].Manual {
		return review(&steps[0])
	}
	if in.RedStep != steps[0].ID {
		return StepOut{Action: "record_red", Step: &steps[0], Reason: "Run the reviewed Acceptance with --steps " + steps[0].ID + " and confirm the intended failure before implementing."}
	}
	if through > 0 {
		// A test shared by several steps has one result for the whole prefix.
		var refs []checksio.TestRef
		seen := make(map[checksio.TestRef]bool)
		for i := 1; i <= through; i++ {
			step := &steps[i]
			if step.Manual || len(step.Tests) == 0 {
				// A later manual proof cannot skip earlier checks or permit
				// running tests on the other side of the barrier.
				if i == 1 {
					return review(step)
				}
				through = i - 1
				break
			}
			for _, ref := range step.Tests {
				if !seen[ref] {
					refs = append(refs, ref)
					seen[ref] = true
				}
			}
		}
		run := in.Check(refs)
		if run.Problem != "" {
			return StepOut{Action: "unrun", Reason: run.Problem}
		}
		for i := 1; i <= through; i++ {
			for _, ref := range steps[i].Tests {
				pass, seen := run.Observed[ref]
				if !seen {
					return StepOut{Action: "unrun", Step: &steps[i], Reason: fmt.Sprintf("No complete result for %s in %s", ref.Name, ref.Rel)}
				}
				if !pass {
					return StepOut{Action: "repair", Step: &steps[i], Reason: fmt.Sprintf("%s failed in %s", ref.Name, ref.Rel)}
				}
			}
		}
	}
	if through+1 == len(steps) {
		return StepOut{Action: "verify_acceptance", Reason: "Run the complete reviewed Acceptance with adr-verify. Step checks write no evidence."}
	}
	next := &steps[through+1]
	if next.Manual || len(next.Tests) == 0 {
		return review(next)
	}
	return StepOut{Action: "implement", Step: next}
}

func review(s *ProofStep) StepOut {
	return StepOut{Action: "review_proof", Step: s, Reason: "This step needs a separate proof. Continue with the normal task workflow."}
}
