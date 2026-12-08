package report

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"adrlint/corpus"
)

// cases.json is written by testdata/gen.py from the Python Findings, visible, grouped_task_findings,
// advice_identity and record_advice_survival; nothing in it is typed by hand.
type fixture struct {
	Group []struct {
		In  []string
		Out []string
	}
	Visible []struct {
		In, Keep, Out string
	}
	Findings []struct {
		Name      string
		Ops       [][]string
		Demotion  string
		Withdrawn [][]string
		Adr       string
		Tasks     string
		Identity  string
		State     struct{ Blocking, Advice, Unproven []string }
		Lines     []string
		Exit      int
		Status    string
	}
	Identity []struct {
		Key, Message, ID string
	}
	Survival []struct {
		Name      string
		Initial   *string
		WriteFail bool `json:"write_fails"`
		NoPath    bool `json:"no_path"`
		Steps     []struct {
			Key      string
			Messages []string
			Pairs    [][]any
			File     *string
			Lines    []string
		}
	}
}

func load(t *testing.T) fixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestGroupMatchesPython(t *testing.T) {
	for i, c := range load(t).Group {
		if got := Group(GroupIn{Messages: c.In}).Messages; !reflect.DeepEqual(nonNil(got), nonNil(c.Out)) {
			t.Errorf("case %d %q:\n got %q\nwant %q", i, c.In, got, c.Out)
		}
	}
}

func TestVisibleMatchesPython(t *testing.T) {
	for _, c := range load(t).Visible {
		if got := visible(c.In, c.Keep); got != c.Out {
			t.Errorf("visible(%q, keep=%q) = %q, Python gives %q", c.In, c.Keep, got, c.Out)
		}
	}
}

func replay(ops [][]string, demotion string) *Findings {
	f := &Findings{Demotion: demotion}
	for _, op := range ops {
		switch op[0] {
		case "append":
			f.Append(op[1])
		case "evidence":
			f.AppendEvidence(op[1])
		case "advise":
			f.Advise(op[1])
		case "unprove":
			f.Unprove(op[1])
		case "protected_begin":
			f.protected++
		case "protected_end":
			f.protected--
		}
	}
	return f
}

func TestFindingsAndRenderMatchPython(t *testing.T) {
	for _, c := range load(t).Findings {
		f := replay(c.Ops, c.Demotion)
		if !reflect.DeepEqual(nonNil(f.Blocking), nonNil(c.State.Blocking)) ||
			!reflect.DeepEqual(nonNil(f.Advice), nonNil(c.State.Advice)) ||
			!reflect.DeepEqual(nonNil(f.Unproven), nonNil(c.State.Unproven)) {
			t.Errorf("%s: channels\n got %q %q %q\nwant %q %q %q", c.Name, f.Blocking, f.Advice, f.Unproven, c.State.Blocking, c.State.Advice, c.State.Unproven)
			continue
		}
		var withdrawn []Withdrawn
		for _, p := range c.Withdrawn {
			withdrawn = append(withdrawn, Withdrawn{Name: p[0], Status: p[1]})
		}
		out := Render(RenderIn{Findings: f, AdrShown: c.Adr, TasksShown: c.Tasks, Identity: c.Identity, Withdrawn: withdrawn})
		if !reflect.DeepEqual(out.Lines, c.Lines) || out.Exit != c.Exit || out.Status != c.Status {
			t.Errorf("%s:\n got %q exit %d %s\nwant %q exit %d %s", c.Name, out.Lines, out.Exit, out.Status, c.Lines, c.Exit, c.Status)
		}
	}
}

func TestProtectedAndForkMerge(t *testing.T) {
	f := &Findings{Demotion: "old"}
	f.Protected(func() {
		f.Protected(func() {})
		f.Append("inside, after a nested block")
	})
	f.Append("outside")
	if !reflect.DeepEqual(f.Blocking, []string{"inside, after a nested block"}) || !reflect.DeepEqual(f.Advice, []string{"outside [advisory: old]"}) {
		t.Fatalf("Protected must nest and unwind: %+v", f)
	}
	// A worker collects on its own copy and the parent merges in task order.
	parent := &Findings{Demotion: "old"}
	parent.Protected(func() {
		w1, w2 := parent.Fork(), parent.Fork()
		w2.Append("task 2 blocks")
		w1.Append("task 1 blocks")
		w1.Advise("task 1 advice")
		parent.Merge(w1)
		parent.Merge(w2)
	})
	if !reflect.DeepEqual(parent.Blocking, []string{"task 1 blocks", "task 2 blocks"}) || !reflect.DeepEqual(parent.Advice, []string{"task 1 advice"}) {
		t.Fatalf("a fork inside Protected keeps the depth and merges in order: %+v", parent)
	}
	if w := (&Findings{Demotion: "d"}).Fork(); w.Demotion != "d" || len(w.Blocking)+len(w.Advice)+len(w.Unproven) != 0 {
		t.Fatalf("Fork: %+v", w)
	}
}

func TestIdentityMatchesPython(t *testing.T) {
	for _, c := range load(t).Identity {
		if got := AdviceIdentity(IdentityIn{Key: c.Key, Message: c.Message}).ID; got != c.ID {
			t.Errorf("AdviceIdentity(%q, %q) = %s, Python gives %s", c.Key, c.Message, got, c.ID)
		}
	}
}

func TestSurvivalMatchesPython(t *testing.T) {
	const note = "/state/qh-advice-survival.json"
	for _, c := range load(t).Survival {
		f := corpus.NewFake(corpus.NewFakeIn{})
		_ = f.MkdirAll(corpus.MkdirAllIn{Path: "/state"})
		if c.Initial != nil {
			f.SetFile(note, *c.Initial)
		}
		f.FailAtomicWrites(c.WriteFail)
		path := note
		if c.NoPath {
			path = ""
		}
		for i, s := range c.Steps {
			got := RecordSurvival(RecordSurvivalIn{Env: f, Path: path, Key: s.Key, Messages: s.Messages})
			if (s.Pairs == nil) == got.OK {
				t.Errorf("%s step %d: OK=%v but Python's answer was %v", c.Name, i, got.OK, s.Pairs)
				continue
			}
			for j, p := range s.Pairs {
				if got.Pairs[j].Message != p[0].(string) || got.Pairs[j].Runs != int64(p[1].(float64)) {
					t.Errorf("%s step %d pair %d: got %+v, Python %v", c.Name, i, j, got.Pairs[j], p)
				}
			}
			if len(got.Pairs) != len(s.Pairs) {
				t.Errorf("%s step %d: %d pairs, Python %d", c.Name, i, len(got.Pairs), len(s.Pairs))
			}
			text, has := f.File(note)
			if has != (s.File != nil) || (has && text != *s.File) {
				t.Errorf("%s step %d: note bytes\n got %q\nwant %v", c.Name, i, text, s.File)
			}
			noteName := filepath.Base(path)
			if c.NoPath {
				noteName = ""
			}
			lines := SurvivalLines(SurvivalLinesIn{Pairs: got.Pairs, OK: got.OK, NoteSet: !c.NoPath, NoteName: noteName}).Lines
			if !reflect.DeepEqual(lines, s.Lines) {
				t.Errorf("%s step %d: survival lines\n got %q\nwant %q", c.Name, i, lines, s.Lines)
			}
		}
	}
}

func TestSurvivalPathAsksGitAndKeysTheStateDir(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{Env: map[string]string{}})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", "qh-advice-survival.json"}, Out: corpus.GitOut{Stdout: ".git/qh-advice-survival.json\n"}})
	if got := SurvivalPath(SurvivalPathIn{Env: f, Start: "/repo/docs"}); !got.OK || got.Path != "/repo/docs/.git/qh-advice-survival.json" {
		t.Fatalf("own path: %+v", got)
	}
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", "qh-advice-survival.json"}, Out: corpus.GitOut{Stdout: "/abs/git/qh-advice-survival.json\n"}})
	if got := SurvivalPath(SurvivalPathIn{Env: f, Start: "/repo/docs"}); got.Path != "/abs/git/qh-advice-survival.json" {
		t.Fatalf("an absolute answer from git (worktrees) is used as it is: %+v", got)
	}

	keyed := corpus.NewFake(corpus.NewFakeIn{Env: map[string]string{"QUALITY_HARNESS_STATE_DIR": "/scratch/state"}})
	keyed.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", "qh-advice-survival.json"}, Out: corpus.GitOut{Stdout: "/abs/git/qh-advice-survival.json\n"}})
	// Python: sha256 of the resolved parent directory "/abs/git", first 16 hex characters (hashlib, run by hand).
	got := SurvivalPath(SurvivalPathIn{Env: keyed, Start: "/repo"})
	want := "/scratch/state/" + "949f6ce6fdc754d4" + "/qh-advice-survival.json"
	if !got.OK || got.Path != want {
		t.Fatalf("state dir: got %+v want %s", got, want)
	}
	if st, err := keyed.Stat(corpus.StatIn{Path: "/scratch/state/" + "949f6ce6fdc754d4"}); err != nil || !st.IsDir {
		t.Fatalf("the keyed directory must be created: %+v, %v", st, err)
	}

	for name, out := range map[string]corpus.GitOut{"git fails": {Code: 128}, "git says nothing": {Stdout: " \n"}} {
		bad := corpus.NewFake(corpus.NewFakeIn{})
		bad.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--git-path", "qh-advice-survival.json"}, Out: out})
		if got := SurvivalPath(SurvivalPathIn{Env: bad, Start: "/repo"}); got.OK {
			t.Errorf("%s: no path, the caller says UNKNOWN: %+v", name, got)
		}
	}
	if got := SurvivalPath(SurvivalPathIn{Env: corpus.NewFake(corpus.NewFakeIn{}), Start: "/repo"}); got.OK {
		t.Errorf("git that cannot run is no path: %+v", got)
	}
}

func TestPrintWritesEachLineToStdout(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	if err := Print(PrintIn{Env: f, Lines: []string{"[PASS] a", "  advice: b"}}); err != nil {
		t.Fatal(err)
	}
	if f.Stdout() != "[PASS] a\n  advice: b\n" || f.Stderr() != "" {
		t.Fatalf("stdout %q stderr %q", f.Stdout(), f.Stderr())
	}
}

// The wrapper rule: this package never touches the OS; everything outside comes in through corpus.Env.
func TestNoDirectOutsideCalls(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			switch imp.Path.Value {
			case `"os"`, `"os/exec"`, `"io/ioutil"`, `"net"`, `"net/http"`, `"time"`:
				t.Errorf("%s imports %s: outside things go through corpus.Env", name, imp.Path.Value)
			}
		}
	}
}
