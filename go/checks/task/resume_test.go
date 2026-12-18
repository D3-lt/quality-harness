package task

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"adrlint/checks/io"
)

func TestResumePrefix(t *testing.T) {
	a := checksio.TestRef{Rel: "a_test.go", Name: "TestA"}
	b := checksio.TestRef{Rel: "a_test.go", Name: "TestB"}
	c := checksio.TestRef{Rel: "a_test.go", Name: "TestC"}
	first := ProofStep{ID: "S8", Tests: []checksio.TestRef{a, b, c}}
	second := ProofStep{ID: "S5", Tests: []checksio.TestRef{a}}
	last := ProofStep{ID: "S1", Tests: []checksio.TestRef{c}}
	for _, tc := range []struct {
		name       string
		middle     ProofStep
		refs       []checksio.TestRef
		results    map[checksio.TestRef]bool
		action, id string
	}{
		{"same proof twice", ProofStep{ID: "S3", Tests: []checksio.TestRef{a}}, []checksio.TestRef{a}, map[checksio.TestRef]bool{a: true}, "review_proof", "S3"},
		{"earlier red before shared proof", ProofStep{ID: "S3", Tests: []checksio.TestRef{a}}, []checksio.TestRef{a}, map[checksio.TestRef]bool{a: false}, "repair", "S5"},
		{"one new test", ProofStep{ID: "S3", Tests: []checksio.TestRef{a, b}}, []checksio.TestRef{a, b, c}, map[checksio.TestRef]bool{a: true, b: false, c: true}, "repair", "S3"},
		{"skipped earlier", ProofStep{ID: "S3", Tests: []checksio.TestRef{b}}, []checksio.TestRef{a, b, c}, map[checksio.TestRef]bool{b: false, c: true}, "unrun", "S5"},
		{"manual stops even with tests", ProofStep{ID: "S3", Manual: true, Tests: []checksio.TestRef{b}}, []checksio.TestRef{a}, map[checksio.TestRef]bool{a: true}, "review_proof", "S3"},
		{"no test", ProofStep{ID: "S3"}, []checksio.TestRef{a}, map[checksio.TestRef]bool{a: true}, "review_proof", "S3"},
		{"last in document order", ProofStep{ID: "S3", Tests: []checksio.TestRef{b}}, []checksio.TestRef{a, b, c}, map[checksio.TestRef]bool{a: true, b: true, c: false}, "repair", "S1"},
		{"full check next", ProofStep{ID: "S3", Tests: []checksio.TestRef{b}}, []checksio.TestRef{a, b, c}, map[checksio.TestRef]bool{a: true, b: true, c: true}, "verify_acceptance", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			plan := ProofMapOut{Steps: []ProofStep{first, second, tc.middle, last}}
			got := NextStep(StepIn{Plan: plan, RedStep: first.ID, Resume: true, Check: func(refs []checksio.TestRef) StepResults {
				calls++
				if !slices.Equal(refs, tc.refs) {
					t.Fatalf("checked %v want %v", refs, tc.refs)
				}
				return StepResults{Observed: tc.results}
			}})
			if calls != 1 || got.Action != tc.action || tc.id == "" && got.Step != nil || tc.id != "" && (got.Step == nil || got.Step.ID != tc.id) {
				t.Fatalf("calls=%d result=%+v", calls, got)
			}
			if tc.name == "same proof twice" && !strings.Contains(got.Reason, "earlier") {
				t.Errorf("reason: %s", got.Reason)
			}
		})
	}
}

func TestResumeRequiresProof(t *testing.T) {
	first := ProofStep{ID: "S9"}
	for _, tc := range []struct {
		plan                 ProofMapOut
		red, through, action string
	}{
		{ProofMapOut{}, "", "", "inspect_evidence"},
		{ProofMapOut{Steps: []ProofStep{first}}, "S9", "", "review_proof"},
		{ProofMapOut{Steps: []ProofStep{first, {ID: "S2"}}}, "S7", "", "record_red"},
		{ProofMapOut{Steps: []ProofStep{first, {ID: "S2"}}}, "S9", "S2", "invalid"},
		{ProofMapOut{Steps: []ProofStep{first, {ID: "S2", Manual: true}}}, "S9", "", "review_proof"},
	} {
		got := NextStep(StepIn{Plan: tc.plan, RedStep: tc.red, Resume: true, Through: tc.through})
		if got.Action != tc.action {
			t.Errorf("%+v => %+v", tc, got)
		}
	}
}

func BenchmarkResumePrefix(b *testing.B) {
	for _, size := range []int{3, 100} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			plan := ProofMapOut{Steps: []ProofStep{{ID: "S1"}}}
			observed := make(map[checksio.TestRef]bool)
			for i := range size {
				ref := checksio.TestRef{Rel: "pkg/p_test.go", Name: fmt.Sprintf("TestRule%d", i)}
				observed[ref] = true
				plan.Steps = append(plan.Steps, ProofStep{ID: fmt.Sprintf("S%d", i+2), Tests: []checksio.TestRef{ref}})
			}
			in := StepIn{Plan: plan, RedStep: "S1", Resume: true, Check: func(refs []checksio.TestRef) StepResults {
				if len(refs) != size {
					b.Fatal(len(refs))
				}
				return StepResults{Observed: observed}
			}}
			b.ReportAllocs()
			for b.Loop() {
				if got := NextStep(in); got.Action != "verify_acceptance" {
					b.Fatal(got)
				}
			}
		})
	}
}
