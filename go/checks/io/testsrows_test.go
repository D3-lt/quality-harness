package checksio

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"adrlint/corpus"
)

// testdata/rows/cases.json.gz is record.py's tests_table_rows and lock_blocks_done over every tracked task file of this
// repository and hostile texts (testdata/rows/gen.py). The lock cases read git and lock files: they run over
// testdata/rows/world.json.gz, a recording of what corpus.Env answered for them, made after gen.py by
//
//	ADRLINT_FREEZE_ROWS=testdata/rows/world.json.gz go test ./checks/io -run TestFreezeRowsWorld
//
// which writes nothing unless every lock case agrees with Python over the live tree. The checkout's path is written
// there as frozenRowsRoot, so the recording names no machine.

const frozenRowsRoot = "/frozen/repo"

type rowsCase struct {
	Kind    string      `json:"kind"`
	Src     string      `json:"src"`
	TextRef string      `json:"text_ref"`
	Rows    [][2]string `json:"rows"`
	Blocks  bool        `json:"blocks"`
	lookups
}

type rowsFile struct {
	Blobs    map[string]string `json:"blobs"`
	Cases    []rowsCase        `json:"cases"`
	Excluded []string          `json:"excluded"`
}

func loadRowsCases(t *testing.T) rowsFile {
	t.Helper()
	f, err := os.Open("testdata/rows/cases.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var rf rowsFile
	if err := json.NewDecoder(zr).Decode(&rf); err != nil {
		t.Fatal(err)
	}
	if len(rf.Excluded) > 0 {
		t.Errorf("Python raised on %d lock cases, which Go cannot be compared on: %q", len(rf.Excluded), rf.Excluded)
	}
	return rf
}

func TestTestsTableRowsPython(t *testing.T) {
	rf := loadRowsCases(t)
	n := 0
	for _, c := range rf.Cases {
		if c.Kind != "rows" {
			continue
		}
		n++
		text, ok := rf.Blobs[c.TextRef]
		if !ok {
			t.Fatalf("%s: no blob %s", c.Src, c.TextRef)
		}
		got := TestsTableRows(TestsTableRowsIn{Text: text}).Rows
		want := make([]TestRef, len(c.Rows))
		for i, r := range c.Rows {
			want[i] = TestRef{Name: r[0], Rel: r[1]}
		}
		if len(got) != len(want) {
			t.Errorf("%s: got %q want %q", c.Src, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: row %d got %q want %q", c.Src, i, got[i], want[i])
			}
		}
	}
	if n == 0 {
		t.Fatal("no rows cases")
	}
	t.Logf("%d rows cases", n)
}

// replayLockCases runs every lock case over w; it returns how many it ran.
func replayLockCases(t *testing.T, w World, rf rowsFile) int {
	n, bad := 0, 0
	for _, c := range rf.Cases {
		if c.Kind != "lock" {
			continue
		}
		n++
		var miss []string
		got := LockBlocksDone(LockBlocksDoneIn{World: w, Lookup: replay{l: c.lookups, miss: &miss}, Text: rf.Blobs[c.TextRef]}).Blocks
		if got != c.Blocks || len(miss) > 0 {
			bad++
			if bad <= 12 {
				t.Errorf("%s: got %v want %v, unreplayed port calls %q", c.Src, got, c.Blocks, miss)
			}
		}
	}
	if n == 0 {
		t.Fatal("no lock cases")
	}
	return n
}

func TestLockBlocksDonePython(t *testing.T) {
	rf := loadRowsCases(t)
	f, err := os.Open("testdata/rows/world.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	fw := newFrozenEnv("")
	if err := json.NewDecoder(zr).Decode(fw); err != nil {
		t.Fatal(err)
	}
	if fw.Root != frozenRowsRoot {
		t.Fatalf("recorded root %q, want %q", fw.Root, frozenRowsRoot)
	}
	n := replayLockCases(t, worldOf(replayEnv{w: fw}, fw.Root), rf)
	t.Logf("%d lock cases", n)
}

// The lock cases hold both answers, so a LockBlocksDone stuck at one value fails TestLockBlocksDonePython.
func TestLockCasesCoverBothAnswers(t *testing.T) {
	rf := loadRowsCases(t)
	blocked, clear := 0, 0
	for _, c := range rf.Cases {
		if c.Kind == "lock" && c.Blocks {
			blocked++
		} else if c.Kind == "lock" {
			clear++
		}
	}
	if blocked == 0 || clear == 0 {
		t.Fatalf("lock cases hold %d blocked and %d clear: both answers must be covered", blocked, clear)
	}
}

// TestFreezeRowsWorld makes testdata/rows/world.json.gz (see the top of this file); it does nothing unless
// ADRLINT_FREEZE_ROWS names the file to write.
func TestFreezeRowsWorld(t *testing.T) {
	dst := os.Getenv("ADRLINT_FREEZE_ROWS")
	if dst == "" {
		t.Skip("set ADRLINT_FREEZE_ROWS=<file> to record the world of the lock cases")
	}
	abs, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatal(err)
	}
	fw := newFrozenEnv(root)
	replayLockCases(t, worldOf(&recorder{Env: corpus.Real{}, w: fw}, root), loadRowsCases(t))
	if t.Failed() {
		return
	}
	data, err := json.Marshal(fw)
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(root)
	data = bytes.ReplaceAll(data, quoted[1:len(quoted)-1], []byte(frozenRowsRoot))
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
