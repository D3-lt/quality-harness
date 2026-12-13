package hooks

import (
	"testing"

	"adrlint/grammar/rows"
)

// A missing status differs from an empty one, even when either is followed by a plausible fallback.
func TestDecisionStatusReadings(t *testing.T) {
	for _, tc := range []struct {
		text, want string
		found      bool
	}{
		{"", "", false},
		{"# Decision\n\n## Context\n- Status: Draft", "", false},
		{"Status:   \nStatus: Draft\n## Status\nActive", "", true},
		{"\ufeff---\r\nstatus: ' *A_ctiv_e* ' # keep me out\r\n...\r\nStatus: Draft", "Active", true},
		{"---\n  status: nested\n---\n**Status**: _Accepted_", "Accepted", true},
		{"---\nStatus: \"A # B\" # note\n---", "A # B", true},
		{"---\nStatus: \"unterminated # note\n---", "\"unterminated", true},
		{"Status: \"quoted\" # not YAML", "\"quoted\" # not YAML", true},
		{"  * **Status:** Draft\rStatus: Rejected", "Rejected", true},
		{"- Status: _Pro_`po`sed\n- Status: Active\n## Status\nDraft", "Proposed", true},
		{"    - Status: x\n## Status\n```\nStatus: Draft\n```\n\tExample\n   Accepted", "Accepted", true},
		{"## Status\nFirst\n## STATUS\u0085\n    Example\n## Last\nignored", "", true},
		{"````\nStatus: hidden\n```\nStatus: still hidden\n````\n## Status\nDraft", "Draft", true},
		{"Status: A\\_B\\*\u3000", "A\\B\\", true},
		{"## Status\n\u00a0\n*Superseded* by `2026_07_15_new`", "Superseded by 20260715new", true},
		{"---\n## Status\n~~~yaml\n---\n## Status\nActive", "Active", true},
	} {
		got, ok := dcRecordStatus(tc.text)
		if got != tc.want || ok != tc.found {
			t.Errorf("hook %q = (%q, %t), want (%q, %t)", tc.text, got, ok, tc.want, tc.found)
		}
		parsed := rows.RecordStatus(rows.StatusIn{Text: tc.text})
		if got != parsed.Value || ok != parsed.Found {
			t.Errorf("different readings for %q: hook (%q, %t), grammar %+v", tc.text, got, ok, parsed)
		}
	}
}

// A heading inside YAML gives the hook a whole-document view of its body.
// The standalone reader scans that section's lines as Markdown instead.
func TestDecisionStatusFrontmatterFences(t *testing.T) {
	const text = "---\n## Status\n~~~yaml\nDraft\n~~~\nActive\n---"
	if value, found := dcRecordStatus(text); !found || value != "~~~yaml" {
		t.Fatalf("whole document = (%q, %t)", value, found)
	}
	parsed := rows.RecordStatus(rows.StatusIn{Text: text})
	if !parsed.Found || parsed.Value != "Active" || parsed.Source != "section" {
		t.Fatalf("section = %+v", parsed)
	}
}

// Supersession references use the selected line before its underscores disappear for classification.
func TestDecisionStatusPreservesNames(t *testing.T) {
	for _, text := range []string{
		"Status: *Superseded* by `2026_07_15_new`",
		"---\nstatus: 'Superseded by 2026_07_15_new' # one\n---\nStatus: Draft",
		"- Status: Superseded by 2026_07_15_new",
		"## Status\n~~~~\nwrong\n~~~~\nSuperseded by 2026_07_15_new",
	} {
		got := dcRecordStanding("ADR-001.md", text, newDcReader(), map[string]*dcCatalog{}, nil, ".")
		if got.status != "Superseded by 20260715new" || got.kind != "graveyard" || !got.hasSupersededBy || got.supersededBy != "2026_07_15_new" {
			t.Errorf("%q: %+v", text, got)
		}
	}
}
