package gates

import (
	"path/filepath"
	"testing"
)

func TestDebtResolvesTheTargetItReports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ADR-007-worktree", "adr")
	history := filepath.Join(filepath.Dir(dir), "history")
	put(t, filepath.Join(history, "README.md"), "**Lifecycle:** Frozen historical ADR records\n")
	put(t, filepath.Join(history, "ADR-020-old.md"), "# ADR-020: Old\n")
	put(t, filepath.Join(dir, "ADR-010-other.md"), "# ADR-010: Other\n")
	put(t, filepath.Join(dir, "archive", "next.md"), "Filed for ADR-007\n")
	put(t, filepath.Join(dir, "backlog.md"), "Filed for ADR-0070 only\n")
	put(t, filepath.Join(dir, "fixtures", "broken.md"), "## Out of Scope\n- Spurious (deferred: ADR-900)\n")
	put(t, filepath.Join(dir, "ADR-007-source.md"), "## Out of Scope\n"+
		"- Future work (deferred: see archive\\next.md)\n"+
		"- More work (deferred: backlog.md)\n"+
		"- A (deferred: ADR-01)\n- B (deferred: ADR-02)\n- C (deferred: ADR-10)\n- D (deferred: ADR-20)\n")
	out, stderr := invoke(t, 1, "adr-debt", dir)
	has(t, out, "6 deferred", "2 broken pointers · 1 unreceipted · 2 into an archive", "('ADR-01')", "('ADR-02')", "→ backlog.md:", "→ archive/next.md:", "history (ADR-20):")
	has(t, stderr, "1 path(s) skipped under fixture or generated directories")
}

func TestDebtReceiptAndWaiting(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "ADR-002.md"), "**Blocked-on:** a second team\n**Awaiting-decision:** a choice\n"+
		"## Out of Scope\n- A task (deferred:\n  BACKLOG.md).\n- A boundary (external: upstream: docs/plan.md)\n"+
		"## Follow-ups\n- [ ] None.\n- [ ] Real work\n## Verification Log\n- 2001-01-01 · old\n")
	put(t, filepath.Join(root, "BACKLOG.md"), "Archived: [older](receipt.txt)\n")
	put(t, filepath.Join(root, "receipt.txt"), "Planned by ADR-2\n")
	out, _ := invoke(t, 0, "adr-debt", root)
	has(t, out, "1 deferred · 1 open follow-ups · 1 external · 1 awaiting a decision · 0 broken pointers · 0 unreceipted",
		"external → upstream: docs/plan.md — A boundary", "still waiting", "awaiting a decision → a choice")
	put(t, filepath.Join(root, "receipt.txt"), "Planned by ADR-20\n")
	out, _ = invoke(t, 0, "adr-debt", root)
	has(t, out, "1 unreceipted")
}

func TestDebtMalformedAndBalancedTags(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "note.md"), "## Out of Scope\n- Empty (deferred: )\n- Broken (deferred\n- Wrong (deferred: item) read on\n- Unknown (external: owner)\n")
	put(t, filepath.Join(root, "architecture.md"), "Check | (deferred: improve run(f(x))) |\n")
	out, _ := invoke(t, 1, "adr-debt", root)
	has(t, out, "BROKEN [empty]", "BROKEN [malformed]", "BROKEN [trailing-prose]", "BROKEN [external-no-owner]", "deferred → improve run(f(x)):")
}
