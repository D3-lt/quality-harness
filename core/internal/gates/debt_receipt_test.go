package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Compare the index with the matcher used for an individual ADR. Separators
// belong to both neighbours, and decimal digits are never converted to ints.
func TestDebtReceiptIndexMatchesNumberPattern(t *testing.T) {
	bodies := []string{
		"ADR-0070", "éADR-007", "ADR-007Ⅷ", "٢ADR-7", "ADR7٢", "ADR-007\u0345", "\u0345ADR-7",
		"ADR7_ADR-8/ADR 009", "badADR7_ADR8", "aDr_0007-slug", "ADR--7", "ADR-007ADR-008",
		"ADR0 ADR_0000", "ADR-00٠٧", "ADR8\nADR-7", "ADR-7.1", "ADR_7𐀀",
		"ADR-123456789012345678901234567890", "Archived: [ADR-7](archive.md)",
	}
	for _, id := range []string{"ADR-000", "ADR-7", "ADR-0070", "ADR-008", "ADR-9", "ADR-7٢", "ADR-٠٧", "ADR-123456789012345678901234567890"} {
		pattern := numberPattern(id)
		for _, body := range bodies {
			got := indexDebtReceipt(body).numbers[debtNumber(id)]
			if want := pattern.MatchString(body); got != want {
				t.Errorf("receipt %q for %s = %t, want %t", body, id, got, want)
			}
		}
	}
}

func TestDebtReceiptIndexScopeAndContainment(t *testing.T) {
	root := t.TempDir()
	backlog := filepath.Join(root, "nested", "plan.txt")
	history := filepath.Join(root, "history.txt")
	put(t, backlog, "Filed ADR_01.\n"+strings.Repeat("Archived: [old](../history.txt)\n", 50)+"Archived: [missing](missing.txt)\n")
	put(t, history, "ADR-2\nArchived: [older](other.txt)\n")
	put(t, filepath.Join(root, "other.txt"), "ADR-3\n")
	tree := debtTree{dir: root, receipts: map[string]debtReceipt{}}
	check := func(dest destination, id string, want bool) {
		t.Helper()
		ok, err := tree.receipted(dest, filepath.Join(root, id+".md"))
		if err != nil || ok != want {
			t.Fatalf("%s via %+v = %t, %v; want %t", id, dest, ok, err, want)
		}
	}
	dest := destination{path: backlog, root: root}
	check(dest, "ADR-001", true)
	if len(tree.receipts) != 1 {
		t.Fatal("a direct receipt should not open any archives")
	}
	check(dest, "ADR-002", true)
	check(dest, "ADR-003", false)                       // A link in the archive is not a link in the backlog.
	check(destination{path: backlog}, "ADR-002", false) // Without Git only the backlog directory is in scope.
	if len(tree.receipts) != 2 || len(tree.receipts[backlog].links) != 2 {
		t.Fatal("expected one index per readable file and one entry per distinct archive link")
	}
	check(destination{path: history, root: root}, "ADR-003", true)
	// An ignored archive read error must not turn a failed primary read into a receipt.
	if _, err := tree.receipt(filepath.Join(root, "nested", "missing.txt")); !os.IsNotExist(err) {
		t.Fatalf("missing receipt: %v", err)
	}
}

func TestDebtArchiveLinkAliases(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	outside := filepath.Join(root, "outside")
	put(t, filepath.Join(outside, "sub", "direct.txt"), "ADR-1")
	put(t, filepath.Join(outside, "indirect.txt"), "ADR-2")
	put(t, filepath.Join(dir, "indirect.txt"), "ADR-3")
	backlog := filepath.Join(dir, "BACKLOG.md")
	check := func(t *testing.T, links string) {
		t.Helper()
		put(t, backlog, links)
		tree := debtTree{dir: dir, receipts: map[string]debtReceipt{}}
		for _, id := range []string{"ADR-1", "ADR-2"} {
			got, err := tree.receipted(destination{path: backlog, root: dir}, filepath.Join(dir, id+".md"))
			if got || err != nil {
				t.Fatalf("archive link escaped its root for %s: %t, %v", id, got, err)
			}
		}
	}
	check(t, "Archived: [outside](../outside/sub/direct.txt)\nArchived: [via parent](../outside/indirect.txt)\n")
	t.Run("symlink", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(dir, "alias")); err != nil {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		check(t, "Archived: [outside](alias/direct.txt)\nArchived: [via parent](alias/../indirect.txt)\n")
	})
}

func BenchmarkDebtBacklogReceipts(b *testing.B) {
	dir := b.TempDir()
	backlog := filepath.Join(dir, "BACKLOG.md")
	body := strings.Repeat("Archived: [older](history.txt)\n", 100)
	var history strings.Builder
	history.WriteString(strings.Repeat("closed work and related details\n", 4096))
	var sources []string
	for i := 1; i <= 128; i++ {
		sources = append(sources, filepath.Join(dir, fmt.Sprintf("ADR-%03d.md", i)))
		fmt.Fprintf(&history, "ADR-%d\n", i)
	}
	for file, text := range map[string]string{backlog: body, filepath.Join(dir, "history.txt"): history.String()} {
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		tree := debtTree{dir: dir, receipts: map[string]debtReceipt{}}
		for _, source := range sources {
			got, err := tree.receipted(destination{path: backlog, root: dir}, source)
			if !got || err != nil {
				b.Fatalf("receipt for %s = %t, %v", source, got, err)
			}
		}
	}
}
