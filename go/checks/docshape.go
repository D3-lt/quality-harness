package checks

import (
	"fmt"
	"strconv"
	"strings"

	"adrlint/grammar"
)

// RepeatedHeadingsIn is check_repeated_headings' input. Blocking names the headings
// whose repeat blocks (a task passes "Acceptance"; an ADR passes none).
type RepeatedHeadingsIn struct {
	Name     string   `json:"name"`
	Text     string   `json:"text"`
	Blocking []string `json:"blocking"`
}

// CheckRepeatedHeadings is check_repeated_headings (adr-lint 1629).
func CheckRepeatedHeadings(in RepeatedHeadingsIn) Findings {
	var out Findings
	for _, h := range grammar.RepeatedHeadings(grammar.RepeatedHeadingsIn{Text: in.Text}).Headings {
		blocks := false
		for _, b := range in.Blocking {
			blocks = blocks || b == h
		}
		msg := fmt.Sprintf("%s: ## %s appears more than once. Every gate reads the LAST one and ignores the rest — ", in.Name, h)
		if blocks {
			msg += "so the fence that was digested, run and recorded is whichever came last, and a reader cannot tell which. "
		}
		msg += "A record has one of each section; merge them."
		if blocks {
			out.Blocking = append(out.Blocking, msg)
		} else {
			out.Advice = append(out.Advice, msg)
		}
	}
	return out
}

// FenceIn is the input of check_unterminated_fence and check_conflict_markers.
// Blocking is true for a task, false for an ADR.
type FenceIn struct {
	Name     string `json:"name"`
	Text     string `json:"text"`
	Blocking bool   `json:"blocking"`
}

func (in FenceIn) put(out *Findings, msg string) {
	if in.Blocking {
		out.Blocking = append(out.Blocking, msg)
	} else {
		out.Advice = append(out.Advice, msg)
	}
}

// CheckUnterminatedFence is check_unterminated_fence (adr-lint 1649).
func CheckUnterminatedFence(in FenceIn) Findings {
	var out Findings
	if f := grammar.UnterminatedFence(grammar.UnterminatedFenceIn{Text: in.Text}); f.Open {
		in.put(&out, fmt.Sprintf("%s: the code fence opened at line %d (%s) is never closed, so every heading after it reads as text to every gate. Close it with a matching fence line.", in.Name, f.Line, pyStrip(f.Opener)))
	}
	return out
}

// CheckConflictMarkers is check_conflict_markers (adr-lint 1667).
func CheckConflictMarkers(in FenceIn) Findings {
	var out Findings
	if lines := grammar.ConflictMarkers(grammar.ConflictMarkersIn{Text: in.Text}).Lines; len(lines) > 0 {
		var s []string
		for _, n := range lines {
			s = append(s, strconv.Itoa(n))
		}
		in.put(&out, fmt.Sprintf("%s: unresolved merge-conflict markers at lines %s, so the file is both sides of a merge at once and no gate can read either as the record. Resolve the merge.", in.Name, strings.Join(s, ", ")))
	}
	return out
}
