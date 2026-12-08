package adr

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"adrlint/bundle"
	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/report"
)

// The cases of testdata/fixtures.json.gz are answers of the Python functions (testdata/gen.py) over the frozen
// corpus bundle (../testdata/corpus.tar.gz) and hostile variants; each case's world is rebuilt in a corpus.Fake.

type adrCase struct {
	Label   string            `json:"label"`
	Name    string            `json:"name"`
	Dir     string            `json:"dir"`
	Text    string            `json:"text"`
	Root    bool              `json:"root"`
	Tracked []string          `json:"tracked"`
	Files   map[string]string `json:"files"`
	Out     struct {
		Blocking, Advice, Unproven []string
		Spec                       *string
		Crash                      *string
	} `json:"out"`
}

type fixtures struct {
	ADR   []adrCase `json:"adr"`
	Title []struct {
		Text string `json:"text"`
		Out  struct {
			Line  *string
			Found bool
		} `json:"out"`
	} `json:"title"`
	Numbers []struct {
		Name, Text string
		Out        struct {
			NameN  *int `json:"name_n"`
			TitleN *int `json:"title_n"`
		} `json:"out"`
	} `json:"numbers"`
	Impl []struct {
		Text string   `json:"text"`
		Out  []string `json:"out"`
	} `json:"impl"`
}

func load(t *testing.T) (fixtures, map[string]string) {
	t.Helper()
	f, err := os.Open("testdata/fixtures.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtures
	if err := json.NewDecoder(zr).Decode(&fx); err != nil {
		t.Fatal(err)
	}
	b, err := os.Open("../testdata/corpus.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	files, err := bundle.Read(bundle.ReadIn{R: b})
	if err != nil {
		t.Fatal(err)
	}
	return fx, files.Files
}

func textOf(bundleFiles map[string]string, s string) string {
	if rel, ok := strings.CutPrefix(s, "@file:"); ok {
		return bundleFiles[rel]
	}
	return s
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCheckADRMatchesPython(t *testing.T) {
	fx, bundled := load(t)
	if len(fx.ADR) < 400 {
		t.Fatalf("only %d cases", len(fx.ADR))
	}
	failed := 0
	for _, c := range fx.ADR {
		files := map[string]string{}
		for rel, content := range c.Files {
			files["/w/"+rel] = universal(textOf(bundled, content))
		}
		dir := "/w"
		if c.Dir != "" {
			dir += "/" + c.Dir
		}
		path := dir + "/" + c.Name
		text := universal(textOf(bundled, c.Text))
		files[path] = text
		env := corpus.NewFake(corpus.NewFakeIn{Files: files})
		world := checksio.World{}
		if c.Root {
			list := corpus.GitOut{Code: 128}
			if c.Tracked != nil {
				list = corpus.GitOut{Stdout: strings.Join(c.Tracked, "\x00") + "\x00"}
			}
			env.ScriptGit(corpus.ScriptGitIn{Args: []string{"-c", "core.quotePath=false", "ls-files", "-z"}, Out: list})
			env.ScriptGit(corpus.ScriptGitIn{Args: []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z"}, Out: corpus.GitOut{Code: list.Code}})
			world = checksio.World{Env: env, Corpus: corpus.New(corpus.NewIn{Env: env, Root: "/w"}), Root: "/w"}
		}
		errs := &report.Findings{}
		got := Check(In{Name: c.Name, Path: path, Dir: dir, Text: text, World: world, Env: env, Errors: errs})
		wantSpec := ""
		if c.Out.Spec != nil {
			wantSpec = *c.Out.Spec
			if !strings.HasPrefix(wantSpec, "/") {
				wantSpec = "/w/" + wantSpec
			}
		}
		if !same(errs.Blocking, c.Out.Blocking) || !same(errs.Advice, c.Out.Advice) || !same(errs.Unproven, c.Out.Unproven) ||
			got.Found != (c.Out.Spec != nil) || got.Spec != wantSpec {
			failed++
			if failed <= 5 {
				t.Errorf("%s:\n got  b=%q a=%q u=%q spec=%q/%v\n want b=%q a=%q u=%q spec=%q", c.Label, errs.Blocking, errs.Advice, errs.Unproven, got.Spec, got.Found, c.Out.Blocking, c.Out.Advice, c.Out.Unproven, wantSpec)
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d cases differ from Python", failed, len(fx.ADR))
	}
}

func TestReadersMatchPython(t *testing.T) {
	fx, _ := load(t)
	bad := 0
	report := func(what, text string, got, want any) {
		bad++
		if bad <= 5 {
			t.Errorf("%s %q: got %v want %v", what, text, got, want)
		}
	}
	for _, c := range fx.Title {
		got := TitleLine(TitleLineIn{Text: c.Text})
		if got.Found != c.Out.Found || (c.Out.Line != nil && got.Line != *c.Out.Line) {
			report("title_line", c.Text, got, c.Out)
		}
	}
	for _, c := range fx.Numbers {
		got := Numbers(NumbersIn{Name: c.Name, Text: c.Text})
		if got.HaveName != (c.Out.NameN != nil) || got.HaveTitle != (c.Out.TitleN != nil) ||
			(got.HaveName && got.NameN != *c.Out.NameN) || (got.HaveTitle && got.TitleN != *c.Out.TitleN) {
			report("adr_numbers "+c.Name, c.Text, got, c.Out)
		}
	}
	for _, c := range fx.Impl {
		if got := ImplementationPaths(ImplementationPathsIn{Text: c.Text}).Paths; !same(got, c.Out) {
			report("implementation_paths", c.Text, got, c.Out)
		}
	}
	if len(fx.Title) == 0 || len(fx.Numbers) == 0 || len(fx.Impl) == 0 {
		t.Fatal("no cases")
	}
}
