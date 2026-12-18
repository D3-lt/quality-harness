package task

import (
	"slices"
	"testing"

	"adrlint/checks/io"
)

func TestOrderedChecks(t *testing.T) {
	a := checksio.TestRef{Name: "TestA", Rel: "a_test.go"}
	b := checksio.TestRef{Name: "TestB", Rel: "b_test.go"}
	steps := []ProofStep{
		{ID: "S7", Text: "Confirm failing tests", Tests: []checksio.TestRef{a, b}},
		{ID: "S2", Text: "Preserve order", Tests: []checksio.TestRef{a}},
		{ID: "S1", Text: "Filter", Tests: []checksio.TestRef{a, b}},
	}
	for _, tc := range []struct {
		name, red, through, action, step string
		manual                           bool
		want                             []checksio.TestRef
		results                          StepResults
	}{
		{name: "initial", action: "record_red", step: "S7"},
		{name: "wrong red id", red: "S1", through: "S2", action: "record_red", step: "S7"},
		{name: "one prompt", red: "S7", action: "implement", step: "S2"},
		{name: "unknown", red: "S7", through: "S9", action: "invalid"},
		{name: "red is separate", red: "S7", through: "S7", action: "invalid"},
		{name: "advance", red: "S7", through: "S2", want: []checksio.TestRef{a}, results: StepResults{Observed: map[checksio.TestRef]bool{a: true}}, action: "implement", step: "S1"},
		{name: "regression", red: "S7", through: "S1", want: []checksio.TestRef{a, b}, results: StepResults{Observed: map[checksio.TestRef]bool{a: false, b: true}}, action: "repair", step: "S2"},
		{name: "failure", red: "S7", through: "S1", want: []checksio.TestRef{a, b}, results: StepResults{Observed: map[checksio.TestRef]bool{a: true, b: false}}, action: "repair", step: "S1"},
		{name: "unobserved", red: "S7", through: "S1", want: []checksio.TestRef{a, b}, results: StepResults{Observed: map[checksio.TestRef]bool{b: true}}, action: "unrun", step: "S2"},
		{name: "incomplete run", red: "S7", through: "S1", want: []checksio.TestRef{a, b}, results: StepResults{Observed: map[checksio.TestRef]bool{a: true, b: true}, Problem: "timeout"}, action: "unrun"},
		{name: "manual barrier", red: "S7", through: "S1", manual: true, action: "review_proof", step: "S2"},
		{name: "full acceptance still needed", red: "S7", through: "S1", want: []checksio.TestRef{a, b}, results: StepResults{Observed: map[checksio.TestRef]bool{a: true, b: true}}, action: "verify_acceptance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps[1].Manual = tc.manual
			called := 0
			got := NextStep(StepIn{Plan: ProofMapOut{Steps: steps}, RedStep: tc.red, Through: tc.through, Check: func(refs []checksio.TestRef) StepResults {
				called++
				if !slices.Equal(refs, tc.want) {
					t.Fatalf("checked %v want %v", refs, tc.want)
				}
				return tc.results
			}})
			id := ""
			if got.Step != nil {
				id = got.Step.ID
			}
			if got.Action != tc.action || id != tc.step || called > 1 || (called > 0) != (tc.want != nil) {
				t.Fatalf("got %+v (%q), checked %d", got, id, called)
			}
		})
	}
}

func TestOrderedChecksStopAtFirstOutstandingStep(t *testing.T) {
	ref := checksio.TestRef{Name: "TestA", Rel: "x_test.go"}
	plan := ProofMapOut{Steps: []ProofStep{{ID: "S1"}, {ID: "S2", Tests: []checksio.TestRef{ref}}, {ID: "S3", Manual: true}, {ID: "S4", Tests: []checksio.TestRef{{Name: "TestB", Rel: "y_test.go"}}}}}
	for _, tc := range []struct {
		pass       bool
		action, id string
	}{{false, "repair", "S2"}, {true, "review_proof", "S3"}} {
		checked := false
		out := NextStep(StepIn{Plan: plan, RedStep: "S1", Through: "S4", Check: func(refs []checksio.TestRef) StepResults {
			checked = true
			if !slices.Equal(refs, []checksio.TestRef{ref}) {
				t.Fatalf("crossed manual step: %+v", refs)
			}
			return StepResults{Observed: map[checksio.TestRef]bool{ref: tc.pass}}
		}})
		if !checked || out.Action != tc.action || out.Step == nil || out.Step.ID != tc.id {
			t.Errorf("checked=%v, got %+v, want %+v", checked, out, tc)
		}
	}
}

func BenchmarkNextStep(b *testing.B) {
	a := checksio.TestRef{Name: "TestA", Rel: "a_test.go"}
	c := checksio.TestRef{Name: "TestB", Rel: "b_test.go"}
	plan := ProofMapOut{Steps: []ProofStep{{ID: "S1"}, {ID: "S2", Tests: []checksio.TestRef{a}}, {ID: "S3", Tests: []checksio.TestRef{a, c}}}}
	results := StepResults{Observed: map[checksio.TestRef]bool{a: true, c: true}}
	in := StepIn{Plan: plan, RedStep: "S1", Through: "S3", Check: func([]checksio.TestRef) StepResults { return results }}
	b.ReportAllocs()
	for b.Loop() {
		if got := NextStep(in); got.Action != "verify_acceptance" {
			b.Fatal(got)
		}
	}
}
