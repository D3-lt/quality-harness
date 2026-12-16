package inputs

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"adrlint/corpus"
)

// An answer kept in the index stood on inputs another recorder asked; a recorder that adopts them asks them again
// in Changed, so a change to one of them is seen, and an unchanged set stands. The run's own inputs are not Env
// questions: adopted, they would always read as changed, so they are left out.
func TestAdoptedInputsAreAskedAgain(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.test.mjs")
	if err := os.WriteFile(p, []byte("test('a', () => {});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := NewRec(corpus.Real{})
	if _, err := first.ReadFile(corpus.ReadFileIn{Path: p}); err != nil {
		t.Fatal(err)
	}
	kept := append(first.Inputs(), Recorded{ID: ID{Kind: "run", Key: "exe"}, Val: "x"}, Recorded{ID: ID{Kind: KindTree, Key: dir}, Val: "t"})

	rec := NewRec(corpus.Real{})
	rec.Adopt(kept)
	if got := rec.Inputs(); len(got) != 1 || got[0].ID != (ID{Kind: KindRead, Key: p}) {
		t.Fatalf("adopted %v, want the one read", got)
	}
	if ch := Changed(ChangedIn{Env: corpus.Real{}, Inputs: rec.Inputs()}); ch.Changed {
		t.Fatalf("an unchanged file reads as changed: %v", ch.ID)
	}
	if err := os.WriteFile(p, []byte("test('a', () => { throw 1; });\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ch := Changed(ChangedIn{Env: corpus.Real{}, Inputs: rec.Inputs()}); !ch.Changed || ch.ID.Key != p {
		t.Fatalf("a changed file the kept answer read is not seen: %+v", ch)
	}
}

func TestSum256MatchesRawBytes(t *testing.T) {
	for _, size := range []int{0, 1, 32, 33, 4095, 4096, 4097, 8192, 16391} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i * 19)
		}
		want := sha256.Sum256(data)
		if got := Sum256(string(data)); got != hex.EncodeToString(want[:]) {
			t.Fatalf("digest of %d bytes: got %s, want %x", size, got, want)
		}
	}
}
