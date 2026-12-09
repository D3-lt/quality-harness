package main

import (
	"fmt"
	"strings"

	"adrlint/adrdoc"
	"adrlint/ixfile"
)

// The skeletons follow plugin/templates/adr-template.md, task-template.md and tasks-readme-template.md: every
// section and header the lint reads, each holding the plainest content that lints, for the author to replace
// through set-section. The template's own guidance prose stays in the templates.

type skeletonIn struct {
	ID    string // ADR-007
	Task  string // T3
	Title string
	Date  string
}

func sec(h string, body ...string) adrdoc.Section { return adrdoc.Section{Heading: h, Body: body} }

func recordSkeleton(in skeletonIn) adrdoc.Doc {
	return adrdoc.Doc{
		Title: in.ID + ": " + in.Title,
		Head: []string{
			"**Status:** Proposed",
			"**Date:** " + in.Date,
			"**Owner:** unassigned",
			"**Spec:** None — no spec stage",
			"**Cross-references:** none",
			"**Governs:** None — declared by its tasks",
			"**Enforced-by:** None — not decided yet",
			"**Invalidates:** none — checked",
			"**Served-path change:** None — not decided yet",
		},
		Sections: []adrdoc.Section{
			sec("Context", "Not written yet."),
			sec("Existing Primitives Audit", "None — not audited yet."),
			sec("Decision", "Not written yet."),
			sec("Alternatives Considered", "- **Do nothing:** not weighed yet."),
			sec("Component / Boundary Impact", "None — not decided yet."),
			sec("Wiring & Contract Changes", "None — implementation-internal only."),
			sec("Inter-task Contracts", "None"),
			sec("Implementation", "No tasks yet."),
			sec("Consequences", "- Not written yet."),
			sec("Out of Scope", "- Nothing named yet (permanent: boundary: the record is a skeleton)"),
			sec("Risks", "| Risk | Likelihood | Impact | Mitigation |", "|------|------------|--------|------------|", "| Not assessed yet | Low | Low | Assess before Accepted |"),
			sec("Rollback", "None — not decided yet."),
			sec("Follow-ups"),
		},
	}
}

func taskSkeleton(in skeletonIn) adrdoc.Doc {
	return adrdoc.Doc{
		Title: fmt.Sprintf("Task %s-%s: %s", in.ID, in.Task, in.Title),
		Head: []string{
			"**Depends-on:** none",
			"**Covers:** none — no spec",
			"**Estimated scope:** S",
			"**Owner:** unassigned",
			"**Produces:** none",
			"**Consumes:** none",
			"**Data dependency:** hermetic",
			"**Proof map:** v1",
		},
		Sections: []adrdoc.Section{
			sec("Goal", "Not written yet."),
			sec("Affected Files", "| File | Change | Why |", "|------|--------|-----|", "| `—` | — | not written yet |"),
			sec("Ordered Steps", "1. [S1] Write the failing test for this task's behavior first (TDD red). [proof: acceptance]"),
			sec("Acceptance", "```bash", "false", "```"),
			sec("Tests", "| Test name | File | Verifies | Covers | Steps |", "|-----------|------|----------|--------|-------|", "| — | — | not written yet | — | — |"),
			sec("Reachability", "| Rung | How this task shows it |", "|------|------------------------|", "| 1 — exists | not written yet |"),
			sec("Mutation Log"),
			sec("Invariants", "- Not written yet."),
			sec("Risks", "- Not written yet."),
			sec("Stop Condition", "Not written yet."),
			sec("Out of Scope", "- Not written yet."),
			sec("Verification Log"),
		},
	}
}

func readmeSkeleton(in skeletonIn) adrdoc.Doc {
	return adrdoc.Doc{
		Title: in.ID + " Tasks",
		Head: []string{
			"Implementation tasks for " + in.ID + ": " + in.Title + ".",
			"",
			"**Source of truth:** task-file Depends-on, Produces, Consumes and Covers headers.",
		},
		Sections: []adrdoc.Section{
			sec("Task Index", "| ID | Title | Status | Covers | Acceptance |", "|----|-------|--------|--------|------------|"),
			sec("Contract Coupling", "None"),
		},
	}
}

func sum(s string) string { return ixfile.Sum256(s) }

func litOf(s string) string { return ixfile.Lit(s) }

// ---- diff ----

type diffIn struct {
	Path, Old, New string
	Exists         bool
}

// diff is a unified diff of two texts by lines (longest common subsequence), three lines of context.
func diff(in diffIn) string {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	}
	a, b := split(in.Old), split(in.New)
	if !in.Exists {
		a = nil
	}
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	type op struct {
		k    byte // ' ', '-', '+'
		text string
		ai   int // line in a (1-based) of a ' ' or '-'
		bi   int
	}
	var ops []op
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == b[j]:
			ops = append(ops, op{' ', a[i], i + 1, j + 1})
			i++
			j++
		case j < m && (i == n || lcs[i][j+1] >= lcs[i+1][j]):
			ops = append(ops, op{'+', b[j], i + 1, j + 1})
			j++
		default:
			ops = append(ops, op{'-', a[i], i + 1, j + 1})
			i++
		}
	}
	var out strings.Builder
	from := "a/" + in.Path
	if !in.Exists {
		from = "/dev/null"
	}
	changed := false
	for k := 0; k < len(ops); {
		if ops[k].k == ' ' {
			k++
			continue
		}
		if !changed {
			fmt.Fprintf(&out, "--- %s\n+++ b/%s\n", from, in.Path)
			changed = true
		}
		start := max(0, k-3)
		end := k
		for end < len(ops) {
			if ops[end].k != ' ' {
				end++
				continue
			}
			run := end
			for run < len(ops) && ops[run].k == ' ' {
				run++
			}
			if run-end > 6 || run == len(ops) {
				end = min(len(ops), end+3)
				break
			}
			end = run
		}
		ac, bc := 0, 0
		for _, o := range ops[start:end] {
			if o.k != '+' {
				ac++
			}
			if o.k != '-' {
				bc++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", ops[start].ai, ac, ops[start].bi, bc)
		for _, o := range ops[start:end] {
			out.WriteString(string(o.k) + o.text + "\n")
		}
		k = end
	}
	if !changed {
		return ""
	}
	return out.String()
}
