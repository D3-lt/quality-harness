package inputs

import (
	"strings"
	"testing"

	"adrlint/ixfile"
)

// adr's structure lines (<a:>, <w:>) live in the same file: a writer reads past them and writes them back as they
// were, so its own save never drops the corpus structure.
func TestIndexKeepsStructureLines(t *testing.T) {
	ix := EmptyIndex()
	in := Recorded{ID: ID{Kind: "read", Key: "/r/docs/adr/ADR-001.md"}, Val: "b:1"}
	ix.Groups["g1"] = []Recorded{in}
	ix.Entries["k"] = &Entry{Key: "k", Group: "g1", Verdict: `{"out":"ok\n","err":"","text":"","code":0}`}
	ix.Extra = []string{
		`<a:ADR-1> <qh:path> "docs/adr/ADR-1-x.md" <w:abc> .`,
		`<w:abc> <qh:top> "/r" <w:abc> .`,
	}
	data := ix.Encode()
	got, err := Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if strings.Join(got.Extra, "\n") != strings.Join(ix.Extra, "\n") {
		t.Fatalf("structure lines: got %q want %q", got.Extra, ix.Extra)
	}
	if string(got.Encode()) != string(data) {
		t.Fatal("encode(decode(x)) != x")
	}
	// the dirty side: a structure line edited in place breaks the checksum, so the file is no index
	bad := strings.Replace(string(data), "ADR-1-x.md", "ADR-1-y.md", 1)
	if _, err := Decode([]byte(bad)); err == nil {
		t.Fatal("an index edited in place was read")
	}
	// and an index with no structure lines encodes exactly as before them: format line, nodes, groups, entries, sum
	ix.Extra = nil
	if body, err := ixfile.Open(ix.Encode()); err != nil || strings.Contains(body, "<a:") {
		t.Fatalf("plain index: %v", err)
	}
}
