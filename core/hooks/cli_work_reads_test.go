package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkNextSingleReadPerObservation(t *testing.T) {
	const task = "docs/adr/tasks/T1.md"
	root, listing := workFixture(t, map[string]string{
		"docs/adr/ADR-001-record.md": workRecord("ADR-001: sample", "Accepted") + "\n**Spec:** ../specs/one.md\n",
		task:                         "# Task ADR-001-T1: sample\n\n**Status:** done\n**Covers:** F-1\n",
		"docs/specs/one.md":          "**Status:** Ready-for-ADR\n\nID | Text | Tag\n---|---|---\nF-1 | one | @spec\n",
	})
	// Readiness runs after discovery and before the claim and coverage checks.
	// A second open of any of the three inputs now fails.
	run := func(string, []string, []byte, time.Duration, int) (int, string, string) {
		for _, rel := range listing {
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
		}
		return 0, `{"ready":[{"path":"docs/adr/tasks/T1.md"}]}`, ""
	}
	got := workObserve(root, listing, run)
	if got.Look != "ok" || got.Accepted != 1 || got.Specs != 1 || !slices.Equal(got.Unbacked, []string{task}) || len(got.ReadinessUnproven) != 0 || len(got.Uncovered) != 0 || len(got.UnprovenSpecs) != 0 {
		t.Fatalf("discovery inputs were lost: %+v", got)
	}
	again := workObserve(root, listing, nil)
	if again.Look != "PARTIAL" || again.Accepted != 0 || again.Missing != 1 {
		t.Fatalf("another observation reused the previous inputs: %+v", again)
	}
}

func TestWorkNextReadLimitAndRetry(t *testing.T) {
	file := filepath.Join(t.TempDir(), "T1.md")
	raw := &dcRawTexts{}
	if _, err := raw.read(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("x", dcRecordLimit+1)), 0644); err != nil {
		t.Fatal(err)
	}

	// The task-table reader may read the entire task, but work-next must
	// still refuse it past the byte limit.
	reader := newDcReader()
	reader.raw = raw
	if _, err := reader.text(file); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.read(file); !errors.Is(err, errDcTooBig) {
		t.Fatalf("oversized task: %v", err)
	}

	// Count bytes before replacement decoding. The normalized and raw views
	// still disagree on lone CR, even when both share one successful read.
	if err := os.WriteFile(file, []byte(strings.Repeat("\xff", dcRecordLimit/2)+"\r"), 0644); err != nil {
		t.Fatal(err)
	}
	reader = newDcReader()
	reader.raw = raw
	normalized, err := reader.text(file)
	if err != nil || !strings.HasSuffix(normalized, "\n") {
		t.Fatalf("normalization failed: %v", err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if got, err := raw.read(file); err != nil || len(got) <= dcRecordLimit || !strings.HasSuffix(got, "\r") {
		t.Fatalf("raw read returned %d bytes: %v", len(got), err)
	}
}

func TestWorkNextScreenRespectsBudgets(t *testing.T) {
	const heading = "**Status:** Accepted\n\n## Context\n\n"
	root, _ := workFixture(t, map[string]string{"small.md": heading, "large.md": heading + strings.Repeat("x", 64<<10)})
	small, large := filepath.Join(root, "small.md"), filepath.Join(root, "large.md")
	raw := &dcRawTexts{}
	budget := len(heading) - 1
	if _, answered, err := dcScreenAdmits(small, &budget, raw); err != nil || answered || len(raw.files) != 0 {
		t.Fatalf("refused screen was reused: %v, %v", answered, err)
	}
	budget = dcScreenBudget
	if admitted, answered, err := dcScreenAdmits(large, &budget, raw); err != nil || !answered || !admitted || len(raw.files) != 0 {
		t.Fatalf("screen prefix was reused: %v, %v, %v", admitted, answered, err)
	}
	if _, answered, err := dcScreenAdmits(small, &budget, raw); err != nil || !answered || raw.files[small] != heading {
		t.Fatalf("complete screen was lost: %v, %v", answered, err)
	}
	full := &dcRawTexts{used: dcScreenBudget}
	if got, err := full.read(small); err != nil || got != heading || len(full.files) != 0 {
		t.Fatalf("a full cache changed the read: %q, %v", got, err)
	}
}
