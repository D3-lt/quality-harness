package impact

import (
	"reflect"
	"testing"
)

func jsRun(t *testing.T, files ...string) Out {
	t.Helper()
	out, err := Run(In{Repo: "testdata/jsrepo", Files: files, Outside: Fake{}, FS: nil})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func nodeNames(o Out) []string {
	var s []string
	for _, x := range o.Node {
		s = append(s, x.Pkg+"/"+x.Name)
	}
	return s
}

func TestJSTransitiveImportReached(t *testing.T) {
	out := jsRun(t, "lib/deep.mjs")
	if got, want := nodeNames(out), []string{"tests/a.test.mjs"}; !reflect.DeepEqual(got, want) || out.Unreached != nil {
		t.Fatalf("got %v unreached %v", got, out.Unreached)
	}
}

func TestJSNotReachedStaysOut(t *testing.T) {
	out := jsRun(t, "lib/b.mjs")
	if got, want := nodeNames(out), []string{"tests/b.test.mjs"}; !reflect.DeepEqual(got, want) || out.Unreached != nil {
		t.Fatalf("got %v unreached %v", got, out.Unreached)
	}
}

func TestJSChangedTestPicksItself(t *testing.T) {
	out := jsRun(t, "tests/d.test.mjs")
	if got, want := nodeNames(out), []string{"tests/d.test.mjs"}; !reflect.DeepEqual(got, want) || out.Unreached != nil || out.Node[0].Why != "test changed" {
		t.Fatalf("got %v %+v", got, out.Node)
	}
}

func TestJSHiddenPathEdges(t *testing.T) {
	// literal plugin/bin/tool, its own import, a literal 'plugin','scripts','parts.mjs', a helper import
	cases := map[string]string{
		"plugin/scripts/helper.mjs":      "tests/c.test.mjs",
		"plugin/bin/tool":                "tests/c.test.mjs",
		"plugin/scripts/dyn-literal.mjs": "tests/c.test.mjs",
		"plugin/scripts/parts.mjs":       "tests/d.test.mjs",
		"tests/helpers/h.mjs":            "tests/d.test.mjs",
	}
	for file, want := range cases {
		out := jsRun(t, file)
		if got := nodeNames(out); !reflect.DeepEqual(got, []string{want}) || out.Unreached != nil {
			t.Errorf("%s: got %v unreached %v, want %s", file, got, out.Unreached, want)
		}
	}
}

// A changed file in scope that no test reaches statically is named as unreached, never answered with a guessed suite.
func TestJSUnreachedFileIsNamed(t *testing.T) {
	for _, f := range []string{"lib/dyn.mjs", "lib/orphan.mjs"} {
		if out := jsRun(t, f); !reflect.DeepEqual(out.Unreached, []string{f}) || len(out.Node) != 0 {
			t.Errorf("%s: unreached %v node %v", f, out.Unreached, nodeNames(out))
		}
	}
}

func TestJSOtherFilesDoNotTrigger(t *testing.T) {
	if out := jsRun(t, "docs/readme.md"); out.Unreached != nil || len(out.Node) != 0 {
		t.Fatalf("unreached %v node %v", out.Unreached, nodeNames(out))
	}
}
