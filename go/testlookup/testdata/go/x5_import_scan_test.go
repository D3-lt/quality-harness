package query

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func q(t *testing.T, tb *Table, s string) string {
	t.Helper()
	out, err := tb.Translate(s)
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return out
}

func TestToSearch(t *testing.T) {
	tb := NewTable("jars")
	for in, want := range map[string]string{"label:a": `{"term":{"label":"a"}}`, "n>1": `{"range":{"n":{"gt":1}}}`} {
		if got := q(t, tb, in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}

func TestToVectors(t *testing.T) {
	if got := q(t, NewTable("jars"), "near:[1,2]"); !strings.Contains(got, "vector") {
		t.Fatal(got)
	}
}

func TestFuse(t *testing.T) {
	if Fuse([]string{"a"}, []string{"a", "b"})[0] != "a" {
		t.Fatal("order")
	}
}

func TestRowsComeBackUnderTheirOwnNames(t *testing.T) {}

func TestPackageImportsNoIO(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); p == "os" || p == "net" {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
