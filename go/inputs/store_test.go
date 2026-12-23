package inputs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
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

// writeIndex writes an index as Save would leave it, without Save's bound: the state a file reaches before a save.
func writeIndex(t *testing.T, ix *Index) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "adr.index")
	if err := os.WriteFile(path, ix.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runInput(key, val string) Recorded { return Recorded{ID: ID{Kind: "run", Key: key}, Val: val} }

// A reader that asks some keys keeps every entry but only those keys' input sets, and validates them exactly as a
// reader of the whole file does: the other worktrees' sets were most of the file and of a run's memory.
func TestLoadForKeepsOnlyTheAskedSets(t *testing.T) {
	ix := EmptyIndex()
	ix.Groups["g1"] = []Recorded{runInput("exe", "1"), runInput("date", "d")}
	ix.Groups["g2"] = []Recorded{runInput("exe", "2")}
	ix.Groups["g3"] = []Recorded{runInput("exe", "1"), runInput("date", "other day")}
	ix.Entries["k1"] = &Entry{Key: "k1", Group: "g1", Verdict: `{"code":0}`}
	ix.Entries["k2"] = &Entry{Key: "k2", Group: "g2", Verdict: `{"code":1}`}
	ix.Entries["k3"] = &Entry{Key: "k3", Group: "g3", Verdict: `{"code":0}`}
	path := writeIndex(t, ix)
	run := []Recorded{runInput("exe", "1"), runInput("date", "d")}

	whole := Load(path)
	part := LoadFor(path, []string{"k1", "k3", "absent"})
	if len(part.Entries) != 3 || part.Entries["k2"].Verdict != `{"code":1}` {
		t.Fatalf("every entry is read: %v", part.Entries)
	}
	if len(part.Groups) != 2 || part.Groups["g2"] != nil {
		t.Fatalf("only the asked keys' sets are kept: %v", part.Groups)
	}
	for _, g := range []string{"g1", "g3"} {
		if fmt.Sprint(part.Groups[g]) != fmt.Sprint(whole.Groups[g]) {
			t.Fatalf("set %s: %v, the whole file's %v", g, part.Groups[g], whole.Groups[g])
		}
	}
	keys := []string{"k1", "k3", "absent"}
	a, b := whole.Validate(keys, run), part.Validate(keys, run)
	if len(a.Valid) != 1 || a.Valid["k1"] == nil || len(b.Valid) != len(a.Valid) || b.Valid["k1"] == nil {
		t.Fatalf("valid over the whole file %v, over the part %v", a.Valid, b.Valid)
	}
	if none := LoadFor(path, nil); len(none.Groups) != 0 || len(none.Entries) != 3 {
		t.Fatalf("no keys keep no sets: %v", none.Groups)
	}
}

// What the whole reader refuses, the partial one refuses too: every line is still read and checked, so a file that
// is no index never answers for the keys whose lines happen to be sound.
func TestLoadForRefusesWhatDecodeRefuses(t *testing.T) {
	for name, body := range map[string]string{
		"a set holds a node never defined": "<n:0> <qh:kind> \"run\" .\n<n:0> <qh:key> \"exe\" .\n<n:0> <qh:sha> \"1\" .\n" +
			"<g:g1> <qh:reads> <n:0> <g:g1> .\n<g:g2> <qh:reads> <n:9> <g:g2> .\n" +
			"<r:0> <qh:key> \"k1\" <r:0> .\n<r:0> <qh:inputs> <g:g1> <r:0> .\n<r:0> <qh:verdict> \"{}\" <r:0> .\n",
		"an entry names a set the file lacks": "<n:0> <qh:kind> \"run\" .\n<n:0> <qh:key> \"exe\" .\n<n:0> <qh:sha> \"1\" .\n" +
			"<g:g1> <qh:reads> <n:0> <g:g1> .\n" +
			"<r:0> <qh:key> \"k1\" <r:0> .\n<r:0> <qh:inputs> <g:g1> <r:0> .\n<r:0> <qh:verdict> \"{}\" <r:0> .\n" +
			"<r:1> <qh:key> \"k2\" <r:1> .\n<r:1> <qh:inputs> <g:gone> <r:1> .\n<r:1> <qh:verdict> \"{}\" <r:1> .\n",
		"a verdict is not JSON": "<n:0> <qh:kind> \"run\" .\n<n:0> <qh:key> \"exe\" .\n<n:0> <qh:sha> \"1\" .\n" +
			"<g:g1> <qh:reads> <n:0> <g:g1> .\n" +
			"<r:0> <qh:key> \"k1\" <r:0> .\n<r:0> <qh:inputs> <g:g1> <r:0> .\n<r:0> <qh:verdict> \"{\" <r:0> .\n",
	} {
		data := ixfile.Seal(ixfile.FormatLine() + body)
		if _, err := Decode(data); err == nil {
			t.Fatalf("%s: the whole reader took it", name)
		}
		path := filepath.Join(t.TempDir(), "adr.index")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if ix := LoadFor(path, []string{"k1"}); len(ix.Entries) != 0 || len(ix.Groups) != 0 {
			t.Fatalf("%s: the partial reader took it: %v", name, ix.Entries)
		}
	}
}

func TestKeyDir(t *testing.T) {
	abs, err := filepath.Abs("x")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		abs + "\x00docs/adr/ADR-001.md": abs, // adr-lint's run key
		abs + "\x00":                    abs, // no arguments
		"adr-next lock blocks\x00qh\x00" + abs + "\x00t/T1.md":   abs, // adr-next's lock key: the root is third
		"adr-next lock findings\x00qh\x00" + abs + "\x00t/T1.md": abs,
		"relative\x00docs/adr/ADR-001.md":                        "", // not absolute: never judged by its directory
		"adr-next lock blocks\x00qh\x00" + abs:                   "", // too few fields
		"k":                                                      "",
	} {
		got, ok := KeyDir(key)
		if got != want || ok != (want != "") {
			t.Fatalf("KeyDir(%q) = %q, %t; want %q", key, got, ok, want)
		}
	}
}

// A removed worktree's entries go at the next save: nothing will ask their keys again, and before this nothing ever
// dropped them, so the file grew with every worktree a clone had (364 MB on an adopter's clone, 2.5 GB per reader).
func TestSaveDropsTheEntriesOfRemovedWorktrees(t *testing.T) {
	root := t.TempDir()
	kept, removed := filepath.Join(root, "kept"), filepath.Join(root, "removed")
	for _, d := range []string{kept, removed} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "adr.index")
	g := map[string][]Recorded{"g1": {runInput("exe", "1")}}
	entry := func(k string) *Entry { return &Entry{Key: k, Group: "g1", Verdict: `{"code":0}`} }
	first := []*Entry{
		entry(kept + "\x00ADR-001.md"),
		entry(removed + "\x00ADR-001.md"),
		entry("adr-next lock blocks\x00qh\x00" + removed + "\x00T1.md"),
		entry("not a key of either writer"),
	}
	if got, err := Save(path, g, first); !got || err != nil {
		t.Fatalf("first save: %t %v", got, err)
	}
	if n := len(Load(path).Entries); n != 4 {
		t.Fatalf("the first save keeps all four (every directory exists): %d", n)
	}
	if err := os.RemoveAll(removed); err != nil {
		t.Fatal(err)
	}
	if got, err := Save(path, g, []*Entry{entry(kept + "\x00ADR-002.md")}); !got || err != nil {
		t.Fatalf("second save: %t %v", got, err)
	}
	var keys []string
	for k := range Load(path).Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{kept + "\x00ADR-001.md", kept + "\x00ADR-002.md", "not a key of either writer"}
	sort.Strings(want)
	if fmt.Sprint(keys) != fmt.Sprint(want) {
		t.Fatalf("after the worktree went: %q, want %q", keys, want)
	}
}

// bigSet is an input set whose lines come to a little under n bytes in the file (a node and its edge: about 185).
func bigSet(prefix string, n int) []Recorded {
	var out []Recorded
	for i := 0; i*200 < n; i++ {
		out = append(out, Recorded{ID: ID{Kind: "read", Key: fmt.Sprintf("/%s/%060d", prefix, i)}, Val: "b:1"})
	}
	return out
}

// The file stays under its budget (QH_ADR_LINT_INDEX_MAX_MB): over it, a save drops the other directories' entries
// first, then this directory's older ones, and keeps none when its own overflow the budget; adr's structure lines
// are carried through whatever is dropped.
func TestSaveKeepsTheFileUnderItsBudget(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root := t.TempDir()
	here, there := filepath.Join(root, "here"), filepath.Join(root, "there")
	for _, d := range []string{here, there} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	structure := []string{`<w:abc> <qh:top> "/r" <w:abc> .`}
	ix := EmptyIndex()
	ix.Groups["old-here"] = bigSet("old-here", 600<<10)
	ix.Groups["there"] = bigSet("there", 600<<10)
	ix.Entries[here+"\x00ADR-001.md"] = &Entry{Key: here + "\x00ADR-001.md", Group: "old-here", Verdict: `{"code":0}`}
	ix.Entries[there+"\x00ADR-001.md"] = &Entry{Key: there + "\x00ADR-001.md", Group: "there", Verdict: `{"code":0}`}
	ix.Extra = structure
	path := filepath.Join(root, "adr.index")
	if err := os.WriteFile(path, ix.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	size := func() int64 {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	if size() <= 1<<20 {
		t.Fatalf("the starting file must be over the budget: %d", size())
	}

	fresh := &Entry{Key: here + "\x00ADR-002.md", Group: "new", Verdict: `{"code":0}`}
	if got, err := Save(path, map[string][]Recorded{"new": {runInput("exe", "1")}}, []*Entry{fresh}); !got || err != nil {
		t.Fatalf("save: %t %v", got, err)
	}
	after := Load(path)
	if size() > 1<<20 || after.Entries[there+"\x00ADR-001.md"] != nil {
		t.Fatalf("another directory's entry goes first: %d bytes, %d entries", size(), len(after.Entries))
	}
	if after.Entries[here+"\x00ADR-001.md"] == nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("this directory's entries stay while they fit: %v", after.Entries)
	}
	if strings.Join(after.Extra, "\n") != strings.Join(structure, "\n") {
		t.Fatalf("structure lines: %q", after.Extra)
	}

	huge := &Entry{Key: here + "\x00ADR-003.md", Group: "huge", Verdict: `{"code":0}`}
	if got, err := Save(path, map[string][]Recorded{"huge": bigSet("huge", 2<<20)}, []*Entry{huge}); !got || err != nil {
		t.Fatalf("save: %t %v", got, err)
	}
	after = Load(path)
	if size() > 1<<20 || len(after.Entries) != 0 || len(after.Groups) != 0 {
		t.Fatalf("answers that overflow the budget alone are not kept: %d bytes, %d entries", size(), len(after.Entries))
	}
	if strings.Join(after.Extra, "\n") != strings.Join(structure, "\n") {
		t.Fatalf("structure lines: %q", after.Extra)
	}
}

func TestMaxBytes(t *testing.T) {
	for v, want := range map[string]int{"": DefaultMaxMB << 20, "8": 8 << 20, " 8 ": 8 << 20, "0": DefaultMaxMB << 20,
		"-1": DefaultMaxMB << 20, "lots": DefaultMaxMB << 20, "9000000000000": DefaultMaxMB << 20, "1048576": 1 << 40} {
		t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", v)
		if got := maxBytes(); got != want {
			t.Fatalf("QH_ADR_LINT_INDEX_MAX_MB=%q: %d, want %d", v, got, want)
		}
	}
}

// A set holds each node as it stood at the set's line. No writer changes a node after a set took it, but a file
// that does is read as the whole reader reads it, not replayed with the node's last state.
func TestLoadForReadsALateNodeLineAsTheWholeReaderDoes(t *testing.T) {
	body := "<n:0> <qh:kind> \"read\" .\n<n:0> <qh:key> \"/r/a.md\" .\n<n:0> <qh:sha> \"b:1\" .\n" +
		"<g:g1> <qh:reads> <n:0> <g:g1> .\n<n:0> <qh:stat> \"late\" .\n" +
		"<r:0> <qh:key> \"k1\" <r:0> .\n<r:0> <qh:inputs> <g:g1> <r:0> .\n<r:0> <qh:verdict> \"{}\" <r:0> .\n"
	path := filepath.Join(t.TempDir(), "adr.index")
	if err := os.WriteFile(path, ixfile.Seal(ixfile.FormatLine()+body), 0o644); err != nil {
		t.Fatal(err)
	}
	whole, part := Load(path), LoadFor(path, []string{"k1"})
	if len(whole.Groups["g1"]) != 1 || whole.Groups["g1"][0].Sig != "" {
		t.Fatalf("the whole reader: %v", whole.Groups)
	}
	if fmt.Sprint(part.Groups["g1"]) != fmt.Sprint(whole.Groups["g1"]) {
		t.Fatalf("the partial reader %v, the whole %v", part.Groups["g1"], whole.Groups["g1"])
	}
}

// Validate never takes an entry whose input set the index did not read: an index loaded for other keys holds the
// entry but not its set, and an empty set would otherwise prove the entry valid whatever changed since.
func TestValidateRefusesAnEntryWhoseSetWasNotRead(t *testing.T) {
	ix := EmptyIndex()
	ix.Groups["g1"] = []Recorded{runInput("exe", "1")}
	ix.Groups["g2"] = []Recorded{runInput("exe", "old binary")}
	ix.Entries["k1"] = &Entry{Key: "k1", Group: "g1", Verdict: `{}`}
	ix.Entries["k2"] = &Entry{Key: "k2", Group: "g2", Verdict: `{}`}
	path := writeIndex(t, ix)
	run := []Recorded{runInput("exe", "1")}
	if v := Load(path).Validate([]string{"k2"}, run); len(v.Valid) != 0 {
		t.Fatalf("the whole index: k2's binary changed, so it is not valid: %v", v.Valid)
	}
	if v := LoadFor(path, []string{"k1"}).Validate([]string{"k1", "k2"}, run); len(v.Valid) != 1 || v.Valid["k1"] == nil {
		t.Fatalf("an index read for k1 answers only for k1: %v", v.Valid)
	}
}

// Over the budget, a save drops what it must and no more: the heaviest other directory goes first and a lighter
// one stays when that is enough, instead of every other directory at once.
func TestSaveEvictsTheHeaviestOtherDirectoryFirst(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root := t.TempDir()
	dirs := map[string]string{}
	for _, d := range []string{"here", "heavy", "light"} {
		dirs[d] = filepath.Join(root, d)
		if err := os.Mkdir(dirs[d], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ix := EmptyIndex()
	for name, n := range map[string]int{"heavy": 900 << 10, "light": 200 << 10} {
		ix.Groups[name] = bigSet(name, n)
		k := dirs[name] + "\x00ADR-001.md"
		ix.Entries[k] = &Entry{Key: k, Group: name, Verdict: `{"code":0}`}
	}
	path := filepath.Join(root, "adr.index")
	if err := os.WriteFile(path, ix.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := &Entry{Key: dirs["here"] + "\x00ADR-001.md", Group: "here", Verdict: `{"code":0}`}
	if got, err := Save(path, map[string][]Recorded{"here": bigSet("here", 200<<10)}, []*Entry{fresh}); !got || err != nil {
		t.Fatalf("save: %t %v", got, err)
	}
	after := Load(path)
	if after.Entries[dirs["heavy"]+"\x00ADR-001.md"] != nil {
		t.Fatal("the heaviest other directory goes first")
	}
	if after.Entries[dirs["light"]+"\x00ADR-001.md"] == nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("what fits stays: %d entries", len(after.Entries))
	}
}

// adr's structure lines are adr's to bound: they are not counted against the budget, so lines this writer never
// drops cannot make it drop every entry it writes.
func TestSaveDoesNotCountStructureLinesAgainstTheBudget(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root := t.TempDir()
	ix := EmptyIndex()
	for i := 0; i < 12000; i++ {
		ix.Extra = append(ix.Extra, fmt.Sprintf(`<a:ADR-%05d> <qh:path> "docs/adr/ADR-%05d-%060d.md" <w:abc> .`, i, i, i))
	}
	path := filepath.Join(root, "adr.index")
	if err := os.WriteFile(path, ix.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := &Entry{Key: root + "\x00ADR-001.md", Group: "g", Verdict: `{"code":0}`}
	if got, err := Save(path, map[string][]Recorded{"g": {runInput("exe", "1")}}, []*Entry{fresh}); !got || err != nil {
		t.Fatalf("save: %t %v", got, err)
	}
	after := Load(path)
	if after.Entries[fresh.Key] == nil || len(after.Extra) != 12000 {
		t.Fatalf("the entry and every structure line stay: %d entries, %d lines", len(after.Entries), len(after.Extra))
	}
}

// budgetDirs makes the named directories under a temporary root, for keys whose directories exist.
func budgetDirs(t *testing.T, names ...string) (string, map[string]string) {
	t.Helper()
	root := t.TempDir()
	d := map[string]string{}
	for _, n := range names {
		d[n] = filepath.Join(root, n)
		if err := os.Mkdir(d[n], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, d
}

// writeAt writes ix as the file at path and answers its size.
func writeAt(t *testing.T, path string, ix *Index) int {
	t.Helper()
	data := ix.Encode()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return len(data)
}

// saveOne saves one fresh entry whose set is in, and answers the index the file then holds and its size.
func saveOne(t *testing.T, path string, fresh *Entry, in []Recorded) (*Index, int) {
	t.Helper()
	if got, err := Save(path, map[string][]Recorded{fresh.Group: in}, []*Entry{fresh}); !got || err != nil {
		t.Fatalf("save: %t %v", got, err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return Load(path), int(st.Size())
}

// A worktree named through a link (os.Getwd beside git's resolved root) is one directory, not two, so its entries
// are not evicted as another directory's. The older entry under the real name is the heavier: were it another
// directory, it would go first and the lighter other directory would stay.
func TestSaveTreatsALinkedNameAsTheSameDirectory(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root, d := budgetDirs(t, "real", "other")
	link := filepath.Join(root, "link")
	if err := os.Symlink(d["real"], link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	ix := EmptyIndex()
	ix.Groups["older"] = bigSet("older", 520<<10)
	ix.Groups["other"] = bigSet("other", 400<<10)
	older := "adr-next lock blocks\x00qh\x00" + d["real"] + "\x00T1.md"
	ix.Entries[older] = &Entry{Key: older, Group: "older", Verdict: `{}`}
	ix.Entries[d["other"]+"\x00ADR-001.md"] = &Entry{Key: d["other"] + "\x00ADR-001.md", Group: "other", Verdict: `{}`}
	path := filepath.Join(root, "adr.index")
	writeAt(t, path, ix)
	fresh := &Entry{Key: link + "\x00ADR-001.md", Group: "g", Verdict: `{}`}
	after, size := saveOne(t, path, fresh, bigSet("g", 260<<10))
	if after.Entries[older] == nil || after.Entries[d["other"]+"\x00ADR-001.md"] != nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("the linked name is this directory, so the other one goes: %d entries, %d bytes", len(after.Entries), size)
	}
}

// A verdict's bytes count as much as a set's: another directory whose one entry is a large verdict over a one-line
// set is what a save drops, and dropping it is enough, so this save's own answer stays.
func TestSaveCountsAVerdictsBytes(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root, d := budgetDirs(t, "here", "x")
	ix := EmptyIndex()
	ix.Groups["gx"] = []Recorded{runInput("exe", "1")}
	kx := d["x"] + "\x00ADR-001.md"
	ix.Entries[kx] = &Entry{Key: kx, Group: "gx", Verdict: `{"out":"` + strings.Repeat("a", 900<<10) + `"}`}
	ix.Groups["old"] = bigSet("old", 200<<10)
	kold := d["here"] + "\x00ADR-002.md"
	ix.Entries[kold] = &Entry{Key: kold, Group: "old", Verdict: `{}`}
	path := filepath.Join(root, "adr.index")
	if n := writeAt(t, path, ix); n <= 1<<20-(60<<10) {
		t.Fatalf("the starting file must come to the budget with the save: %d", n)
	}
	fresh := &Entry{Key: d["here"] + "\x00ADR-001.md", Group: "g", Verdict: `{}`}
	after, size := saveOne(t, path, fresh, bigSet("g", 60<<10))
	if after.Entries[kx] != nil || after.Entries[kold] == nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("only the other directory goes: %d entries, %d bytes", len(after.Entries), size)
	}
}

// Once every other entry is gone, this save's own stay while they fit the budget, even above the low mark: they are
// the answers just computed, and the next run asks them.
func TestSaveKeepsItsOwnWhileTheyFitTheBudget(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root, d := budgetDirs(t, "here", "x")
	ix := EmptyIndex()
	ix.Groups["gx"] = bigSet("x", 400<<10)
	kx := d["x"] + "\x00ADR-001.md"
	ix.Entries[kx] = &Entry{Key: kx, Group: "gx", Verdict: `{}`}
	path := filepath.Join(root, "adr.index")
	writeAt(t, path, ix)
	fresh := &Entry{Key: d["here"] + "\x00ADR-001.md", Group: "g", Verdict: `{}`}
	after, size := saveOne(t, path, fresh, bigSet("g", 950<<10))
	if size <= (1<<20)/4*3 || size > 1<<20 {
		t.Fatalf("the shape needs this save's own between the low mark and the budget: %d", size)
	}
	if after.Entries[kx] != nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("the other directory goes and this save's own stays: %d entries, %d bytes", len(after.Entries), size)
	}
}

// This directory's older entries go one at a time, the heaviest first: dropping the heavy one is enough, so the
// light one stays.
func TestSaveEvictsTheHeaviestOlderEntryFirst(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	root, d := budgetDirs(t, "here")
	ix := EmptyIndex()
	heavy, light := d["here"]+"\x00ADR-002.md", d["here"]+"\x00ADR-003.md"
	ix.Groups["heavy"] = bigSet("heavy", 600<<10)
	ix.Groups["light"] = bigSet("light", 100<<10)
	ix.Entries[heavy] = &Entry{Key: heavy, Group: "heavy", Verdict: `{}`}
	ix.Entries[light] = &Entry{Key: light, Group: "light", Verdict: `{}`}
	path := filepath.Join(root, "adr.index")
	writeAt(t, path, ix)
	fresh := &Entry{Key: d["here"] + "\x00ADR-001.md", Group: "g", Verdict: `{}`}
	after, size := saveOne(t, path, fresh, bigSet("g", 450<<10))
	if after.Entries[heavy] != nil || after.Entries[light] == nil || after.Entries[fresh.Key] == nil {
		t.Fatalf("the heavy older entry goes, the light one stays: %d entries, %d bytes", len(after.Entries), size)
	}
}

// Eviction goes on to three quarters of the budget, so the next saves do not evict again at once, and no further:
// of seven like directories, two go.
func TestSaveEvictsDownToThreeQuarters(t *testing.T) {
	t.Setenv("QH_ADR_LINT_INDEX_MAX_MB", "1")
	names := []string{"here", "d1", "d2", "d3", "d4", "d5", "d6", "d7"}
	root, d := budgetDirs(t, names...)
	ix := EmptyIndex()
	for _, n := range names[1:] {
		ix.Groups[n] = bigSet(n, 160<<10)
		k := d[n] + "\x00ADR-001.md"
		ix.Entries[k] = &Entry{Key: k, Group: n, Verdict: `{}`}
	}
	path := filepath.Join(root, "adr.index")
	writeAt(t, path, ix)
	fresh := &Entry{Key: d["here"] + "\x00ADR-001.md", Group: "g", Verdict: `{}`}
	after, size := saveOne(t, path, fresh, bigSet("g", 50<<10))
	if size > (1<<20)/4*3 || len(after.Entries) != 6 || after.Entries[fresh.Key] == nil {
		t.Fatalf("down to three quarters, two directories gone: %d bytes, %d entries", size, len(after.Entries))
	}
}

// The reader that keeps only the asked sets refuses exactly the files the whole reader refuses, and gives the asked
// key the same set: each line of a good file is dropped or changed in turn.
func TestLoadForAnswersAsDecodeDoes(t *testing.T) {
	ix := EmptyIndex()
	ix.Groups["g1"] = []Recorded{runInput("exe", "1"), runInput("date", "d")}
	ix.Groups["g2"] = []Recorded{runInput("exe", "2")}
	ix.Entries["k1"] = &Entry{Key: "k1", Group: "g1", Verdict: `{}`}
	ix.Entries["k2"] = &Entry{Key: "k2", Group: "g2", Verdict: `{}`}
	lines := strings.Split(strings.TrimSuffix(string(ix.Encode()), "\n"), "\n")
	body := lines[:len(lines)-1] // the checksum line is the seal's
	changes := []func(string) string{
		func(string) string { return "" },
		func(s string) string { return " " + s },
		func(s string) string { return strings.Replace(s, "<g:g1>", "<g:g2>", 1) },
		func(s string) string { return strings.Replace(s, "<g:g1> .", "<g:g2> .", 1) },
		func(s string) string { return strings.Replace(s, "<n:0>", "<n:9>", 1) },
		func(s string) string { return strings.Replace(s, "<qh:reads>", "<qh:read>", 1) },
	}
	refused := 0
	for i := 1; i < len(body); i++ {
		for _, change := range changes {
			ls := append([]string{}, body...)
			if ls[i] = change(ls[i]); ls[i] == "" {
				ls = append(ls[:i], ls[i+1:]...)
			}
			data := ixfile.Seal(strings.Join(ls, "\n") + "\n")
			whole, werr := Decode(data)
			part, perr := decode(data, []string{"k1"})
			if (werr == nil) != (perr == nil) {
				t.Fatalf("line %d: Decode %v, LoadFor %v", i, werr, perr)
			}
			if werr != nil {
				refused++
				continue
			}
			if e := part.Entries["k1"]; e != nil && fmt.Sprint(whole.Groups[e.Group]) != fmt.Sprint(part.Groups[e.Group]) {
				t.Fatalf("line %d: the set differs: %v, %v", i, whole.Groups[e.Group], part.Groups[e.Group])
			}
		}
	}
	if refused == 0 {
		t.Fatal("no changed file was refused, so the comparison shows nothing")
	}
}
