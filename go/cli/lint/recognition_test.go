package lint

import (
	"adrlint/corpus"
	"slices"
	"testing"
)

func TestNoStatusStillChecksForHeadings(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"# Notes\n\n## Context\n- Status: accepted\n\n## Decision\nKeep this.\n", []string{"no Status line"}},
		{"# Notes\n\n~~~\n## Context\n~~~\n", []string{"no Status line", "no `## Context` or `## Decision` heading"}},
	} {
		r := recognisedAsRecord(corpus.Real{}, "docs/decisions/013-bullet-in-body.md", tc.text, "")
		if got := notRecognisedBecause(r); r.OK || !slices.Equal(got, tc.want) {
			t.Fatalf("recognised=%v, lacks %q, want %q", r.OK, got, tc.want)
		}
	}
}
