package impact

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func fixtureIn(t *testing.T, files []string, hunks map[string][]Span) In {
	t.Helper()
	repo, err := filepath.Abs("testdata/repo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatal(err)
	}
	return In{Repo: repo, Files: files, Outside: WithHunks{Outside: Real{}, H: hunks}}
}

func names(o Out) []string {
	var s []string
	for _, x := range o.Tests {
		s = append(s, x.Pkg+":"+x.Name)
	}
	return s
}

func TestFixtureChangedFuncAndWebFile(t *testing.T) {
	in := fixtureIn(t, []string{"a/a.go", "web/app.js"}, map[string][]Span{"a/a.go": {{3, 3}}})
	out, err := Run(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a:TestAdd", "a:TestTotal", "b:TestDirect", "b:TestUseAdd", "web:app.test.js"}
	if got := names(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("tests\n got %v\nwant %v", got, want)
	}
	if !reflect.DeepEqual(out.Packages, []string{"a", "b"}) || !out.Fallback {
		t.Fatalf("packages %v fallback %v", out.Packages, out.Fallback)
	}
	why := map[string]string{}
	for _, x := range out.Tests {
		why[x.Name] = x.Why
	}
	if why["TestTotal"] != "calls Total -> Add" || why["TestUseAdd"] != "calls UseAdd -> a.Add" {
		t.Fatalf("why %v", why)
	}
}

func TestFixtureOutsideFuncPicksWholePackage(t *testing.T) {
	// a hunk at line 1 (package clause) is outside every func: every test of c
	out, err := Run(fixtureIn(t, []string{"c/c.go"}, map[string][]Span{"c/c.go": {{1, 1}}}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(out), []string{"c:TestC"}; !reflect.DeepEqual(got, want) || out.Fallback {
		t.Fatalf("got %v fallback %v", got, out.Fallback)
	}
}

func TestFakeGoListSameAnswer(t *testing.T) {
	in := fixtureIn(t, []string{"a/a.go"}, nil)
	fake := Fake{Pkgs: map[string][]Pkg{in.Repo: {
		{Path: "fixture/a", Rel: "a"},
		{Path: "fixture/b", Rel: "b", Deps: []string{"fixture/a"}},
		{Path: "fixture/c", Rel: "c"},
	}}}
	in.Outside = WithHunks{Outside: fake, H: map[string][]Span{"a/a.go": {{3, 3}}}}
	out, err := Run(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a:TestAdd", "a:TestTotal", "b:TestDirect", "b:TestUseAdd"}
	if got := names(out); !reflect.DeepEqual(got, want) || out.Fallback {
		t.Fatalf("got %v fallback %v", got, out.Fallback)
	}
}
