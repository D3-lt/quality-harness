package next

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
	"adrlint/inputs"
)

// indexEnv is the real outside with the index switch unset, whatever the operator's shell sets.
type indexEnv struct{ corpus.Real }

func (indexEnv) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	if strings.HasPrefix(in.Name, "QH_ADR_LINT_INDEX") {
		return corpus.GetenvOut{}
	}
	return corpus.Real{}.Getenv(in)
}

// lockRepo is the go-module fixture corpus in a repository this test made: its T1 carries exit-0 evidence for its
// Acceptance, so a corpus query asks the lock reader about it and keeps the answer. locked puts in its place the T1
// adr-verify wrote over that corpus (testdata/locked-T1.txt: an exit-1 row with a first-red test lock, recorded while
// TestAdd was renamed away so the fence failed, then exit 0; its lock map testdata/locked-T1.lock, under the name
// docs/adr/locks/ gives it), so the lock reader reads internal/cart/cart_test.go, a file nothing else in the query
// reads, and answers that TestAdd could not be hashed (the lock holds no body for it).
func lockRepo(t *testing.T, locked bool) (dir, task string) {
	t.Helper()
	dir = t.TempDir()
	src := filepath.Join("..", "..", "tests", "fixtures", "corpora", "go-module")
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	task = filepath.Join(dir, "docs", "adr", "ADR-001-cart-totals-are-integer-cents", "tasks", "T1-add-items.md")
	if locked {
		for _, f := range [][2]string{
			{"locked-T1.txt", task},
			{"locked-T1.lock", filepath.Join(dir, "docs", "adr", "locks", "d08257861e79bcd03bcd9a64e0638e7be65d5bb35184ad491b8fd311e625b512.lock")},
		} {
			data, err := os.ReadFile(filepath.Join("testdata", f[0]))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(f[1]), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f[1], data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "c"}} {
		if out, err := (corpus.Real{}).Git(corpus.GitIn{Dir: dir, Args: args}); err != nil || out.Code != 0 {
			t.Fatalf("git %v: %v %+v", args, err, out)
		}
	}
	return dir, task
}

func lockQuery(t *testing.T, dir string) MainOut {
	t.Helper()
	got := Main(MainIn{Env: indexEnv{}, Args: []string{filepath.Join(dir, "docs", "adr"), "--json"}})
	if got.Code != 0 && got.Code != 3 {
		t.Fatalf("adr-next: exit %d %s", got.Code, got.Stderr)
	}
	return got
}

// lockEntries are the index's adr-next lock entries.
func lockEntries(t *testing.T, dir string) map[string]*inputs.Entry {
	t.Helper()
	ix := inputs.Load(filepath.Join(dir, ".git", "quality-harness", "adr.index"))
	out := map[string]*inputs.Entry{}
	for k, e := range ix.Entries {
		if strings.HasPrefix(k, "adr-next lock ") {
			out[k] = e
		}
	}
	return out
}

// A task edited N times keeps one answer per kind in the index, not one per text it ever had: the index is bounded by
// the tasks, never by their history.
func TestLockAnswersKeepOneEntryPerTask(t *testing.T) {
	dir, task := lockRepo(t, false)
	lockQuery(t, dir)
	first := len(lockEntries(t, dir))
	if first == 0 {
		t.Fatal("the fixture's done task kept no lock answer, so the count below means nothing")
	}
	for i := range 3 {
		text, err := os.ReadFile(task)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(task, []byte(strings.Replace(string(text), "## Risks\n", "## Risks\n\n- edit "+string(rune('a'+i))+"\n", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		lockQuery(t, dir)
	}
	if got := len(lockEntries(t, dir)); got != first {
		t.Fatalf("%d lock entries after three edits of one task, want %d: the old texts' answers were kept", got, first)
	}
}

// oldVerdict is what an adr-lint that knows no adr-next entries decodes every entry's verdict into; one that does not
// decode makes that reader take the whole file for corrupt, start from nothing and write over the other tool's entries.
type oldVerdict struct {
	Out     string          `json:"out"`
	Err     string          `json:"err"`
	Text    string          `json:"text"`
	Code    int             `json:"code"`
	Survive json.RawMessage `json:"survive,omitempty"`
}

// The old adr-lint reads adr-next's entries as foreign: they decode as its verdict, and the entry it writes back (its own
// struct re-encoded, adr-next's fields gone) is a miss to adr-next, never an answer with no blocks.
func TestLockAnswersReadAsForeignByTheOldLintReader(t *testing.T) {
	dir, _ := lockRepo(t, false)
	want := lockQuery(t, dir)
	es := lockEntries(t, dir)
	if len(es) == 0 {
		t.Fatal("no lock entry kept")
	}
	path := filepath.Join(dir, ".git", "quality-harness", "adr.index")
	ix := inputs.Load(path)
	for k, e := range es {
		var v oldVerdict
		if err := json.Unmarshal([]byte(e.Verdict), &v); err != nil {
			t.Fatalf("%q: the old adr-lint cannot decode %s (%v), so it drops the whole index", k, e.Verdict, err)
		}
		raw, _ := json.Marshal(v) // what the old reader writes back
		ix.Entries[k].Verdict = string(raw)
	}
	if err := os.WriteFile(path, ix.Encode(), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lockQuery(t, dir); got.Stdout != want.Stdout {
		t.Fatalf("an entry the old reader rewrote changed the answer:\n%s\nwant\n%s", got.Stdout, want.Stdout)
	}
	for k, e := range lockEntries(t, dir) {
		var v struct {
			Task string `json:"task"`
		}
		if json.Unmarshal([]byte(e.Verdict), &v) != nil || v.Task == "" {
			t.Fatalf("%q: the rewritten entry was taken as an answer, not recomputed: %s", k, e.Verdict)
		}
	}
}

// wrapped is an Env over a recorder that is not itself the recorder: an adopter found by a type assertion on the Env
// would be missed here, so a kept answer's inputs reach the recorder only when the caller names it.
type wrapped struct{ corpus.Env }

// A kept lock answer's inputs go to the adopter the caller named, whatever Env it passed: `adr state next` asks them
// again under its lock, so an input only the lock reader read is still checked there.
func TestAKeptLockAnswerHandsItsInputsToTheAdopter(t *testing.T) {
	dir, _ := lockRepo(t, true)
	lockQuery(t, dir)
	es := lockEntries(t, dir)
	if len(es) == 0 {
		t.Fatal("no lock entry kept, so nothing can be adopted")
	}
	ix := inputs.Load(filepath.Join(dir, ".git", "quality-harness", "adr.index"))
	rec := inputs.NewRec(indexEnv{})
	got := Main(MainIn{Env: wrapped{rec}, Adopter: rec, Args: []string{filepath.Join(dir, "docs", "adr"), "--json"}})
	if got.Code != 0 && got.Code != 3 {
		t.Fatalf("adr-next: exit %d %s", got.Code, got.Stderr)
	}
	have := map[inputs.ID]bool{}
	for _, in := range rec.Inputs() {
		have[in.ID] = true
	}
	expected, err := os.Stat(filepath.Join(dir, "internal", "cart", "cart_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	read := false
	for k, e := range es {
		for _, in := range ix.Groups[e.Group] {
			if in.ID.Kind == inputs.KindRead {
				info, err := os.Stat(in.ID.Key)
				read = read || (err == nil && os.SameFile(expected, info))
			}
			if in.ID.Kind != "run" && in.ID.Kind != inputs.KindTree && !have[in.ID] {
				t.Fatalf("%q: the kept answer read %s %q and the adopter was not handed it", k, in.ID.Kind, in.ID.Key)
			}
		}
	}
	if !read {
		t.Fatal("no kept answer read the locked test file, so the check above proves nothing about what only the lock reader reads")
	}
}

// G4, from the outside: a kept answer stands only while what it stood on answers the same. The locked test's body
// changes after the answers were kept, and nothing else does: the next query computes them again (each kept entry's
// input set is replaced) and says what a query with no index says.
func TestAKeptLockAnswerGoesStaleWhenTheLockedTestChanges(t *testing.T) {
	dir, _ := lockRepo(t, true)
	lockQuery(t, dir)
	before := lockEntries(t, dir)
	if len(before) == 0 {
		t.Fatal("no lock entry kept")
	}
	p := filepath.Join(dir, "internal", "cart", "cart_test.go")
	src, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(src), "func TestAdd(t *testing.T) {", "func TestAdd(t *testing.T) {\n\tt.Log(\"changed\")", 1)
	if changed == string(src) {
		t.Fatal("TestAdd's head not found in the fixture")
	}
	if err := os.WriteFile(p, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	got := lockQuery(t, dir)
	for k, e := range lockEntries(t, dir) {
		if b := before[k]; b != nil && b.Group == e.Group {
			t.Fatalf("%q: kept over a change to the test it locked (input set %s unchanged)", k, e.Group)
		}
	}
	cold := Main(MainIn{Env: offEnv{}, Args: []string{filepath.Join(dir, "docs", "adr"), "--json"}})
	if got.Stdout != cold.Stdout {
		t.Fatalf("the answer after the change is not what a query with no index says:\n%s\nwant\n%s", got.Stdout, cold.Stdout)
	}
}

// offEnv is the real outside with the index turned off: every lock answer computed.
type offEnv struct{ corpus.Real }

func (offEnv) Getenv(in corpus.GetenvIn) corpus.GetenvOut {
	if in.Name == "QH_ADR_LINT_INDEX" {
		return corpus.GetenvOut{Value: "off", Set: true}
	}
	return corpus.Real{}.Getenv(in)
}

// The key is the task file; the text is not an input any Env call carries. So a new text of the same file must not
// get the old text's answer: here the first-red lock row is cut from T1's Verification Log, which changes what the
// lock reader says, and nothing the kept answer read changes.
func TestAKeptLockAnswerIsNotUsedForAnotherTextOfItsTask(t *testing.T) {
	dir, task := lockRepo(t, true)
	first := lockQuery(t, dir)
	if len(lockEntries(t, dir)) == 0 {
		t.Fatal("no lock entry kept")
	}
	text, err := os.ReadFile(task)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, l := range strings.Split(string(text), "\n") {
		if !strings.Contains(l, "test-lock-sha256:") {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(strings.Split(string(text), "\n")) {
		t.Fatal("no lock row in the fixture's T1")
	}
	if err := os.WriteFile(task, []byte(strings.Join(kept, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	got := lockQuery(t, dir)
	cold := Main(MainIn{Env: offEnv{}, Args: []string{filepath.Join(dir, "docs", "adr"), "--json"}})
	if got.Stdout != cold.Stdout {
		t.Fatalf("the old text's answer was used for the new text:\n%s\nwant (no index)\n%s", got.Stdout, cold.Stdout)
	}
	if got.Stdout == first.Stdout {
		t.Fatal("cutting the lock row changed nothing adr-next says, so this case cannot tell the old answer from a new one")
	}
}
