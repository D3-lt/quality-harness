package testlookup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// testMemo is the run-scoped Memo the tests share.
var testMemo = NewMemo()

// fixtures.json is written by testdata/gen.py from the Python originals.
type fixtures struct {
	Go map[string]struct {
		Names        []string `json:"names"`
		Func         [][2]any `json:"func"`
		Method       [][2]any `json:"method"`
		TRuns        [][2]any `json:"truns"`
		CodeSha      string   `json:"code_sha"`
		CodeHashSha  string   `json:"code_hash_sha"`
		CodeSwiftSha string   `json:"code_swift_sha"`
	} `json:"go"`
	Py map[string]struct {
		Names   []string         `json:"names"`
		Bodies  map[string][]int `json:"bodies"`
		Extract []string         `json:"extract"`
	} `json:"py"`
	Scan []struct {
		Text  string `json:"text"`
		Hash  bool   `json:"hash"`
		Swift bool   `json:"swift"`
		Want  string `json:"want"`
	} `json:"scan"`
	Accept []struct {
		Acc   string `json:"acc"`
		Fence *struct {
			Scopes   [][3]any `json:"scopes"`
			Required []string `json:"required"`
			Rejects  bool     `json:"rejects"`
		} `json:"fence"`
	} `json:"accept"`
	Selects []struct {
		Scope    [3]any `json:"scope"`
		Path     string `json:"path"`
		Platform string `json:"platform"`
		Want     bool   `json:"want"`
	} `json:"selects"`
	Markers []struct {
		Pattern string  `json:"pattern"`
		Want    *string `json:"want"`
	} `json:"markers"`
	Direct struct {
		Tracked []string            `json:"tracked"`
		Names   []string            `json:"names"`
		Want    map[string][]string `json:"want"`
	} `json:"direct"`
}

func load(t *testing.T) fixtures {
	t.Helper()
	raw, err := os.ReadFile("testdata/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func readText(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func pairs(m [][2]any) []GoMatch {
	var out []GoMatch
	for _, p := range m {
		out = append(out, GoMatch{Name: p[0].(string), After: int(p[1].(float64))})
	}
	return out
}

func stripBytes(ms []GoMatch) []GoMatch {
	out := make([]GoMatch, len(ms))
	for i, m := range ms {
		out[i] = GoMatch{Name: m.Name, After: m.After}
	}
	return out
}

func TestGoFilesMatchPython(t *testing.T) {
	f := load(t)
	if len(f.Go) < 30 {
		t.Fatalf("only %d Go fixtures", len(f.Go))
	}
	for name, want := range f.Go {
		text := readText(t, "go", name)
		if got := testMemo.ExtractTestNames(ExtractIn{Text: text, Go: true}).Names; !reflect.DeepEqual(append([]string{}, got...), append([]string{}, want.Names...)) {
			t.Errorf("%s names\n got %q\nwant %q", name, got, want.Names)
		}
		if got := stripBytes(GoFuncTests(GoMatchesIn{Text: text}).Matches); !reflect.DeepEqual(got, orEmpty(pairs(want.Func))) {
			t.Errorf("%s func matches\n got %v\nwant %v", name, got, pairs(want.Func))
		}
		if got := stripBytes(GoMethodTests(GoMatchesIn{Text: text}).Matches); !reflect.DeepEqual(got, orEmpty(pairs(want.Method))) {
			t.Errorf("%s method matches\n got %v\nwant %v", name, got, pairs(want.Method))
		}
		if got := stripBytes(GoTRuns(GoMatchesIn{Text: text}).Matches); !reflect.DeepEqual(got, orEmpty(pairs(want.TRuns))) {
			t.Errorf("%s t.Run matches\n got %v\nwant %v", name, got, pairs(want.TRuns))
		}
		if got := sum(ScanCodeOnly(ScanIn{Text: text}).Text); got != want.CodeSha {
			t.Errorf("%s scan_code_only differs", name)
		}
		if got := sum(ScanCodeOnly(ScanIn{Text: text, HashComments: true}).Text); got != want.CodeHashSha {
			t.Errorf("%s scan_code_only(hash) differs", name)
		}
		if got := sum(ScanCodeOnly(ScanIn{Text: text, HashComments: true, Swift: true}).Text); got != want.CodeSwiftSha {
			t.Errorf("%s scan_code_only(hash, swift) differs", name)
		}
	}
}

func orEmpty(ms []GoMatch) []GoMatch {
	if ms == nil {
		return []GoMatch{}
	}
	return ms
}

func TestPythonScannerMatchesPythonAst(t *testing.T) {
	f := load(t)
	if len(f.Py) < 20 {
		t.Fatalf("only %d Python fixtures", len(f.Py))
	}
	var bad []string
	for name, want := range f.Py {
		out := PythonFunctions(PyIn{Text: readText(t, "py", name)})
		gotBodies := map[string][]int{}
		for k, v := range out.Bodies {
			gotBodies[k] = []int{v.Start, v.End}
		}
		if !reflect.DeepEqual(append([]string{}, out.Names...), append([]string{}, want.Names...)) || !reflect.DeepEqual(gotBodies, nonNil(want.Bodies)) {
			bad = append(bad, name)
			t.Errorf("%s\n names got %q\n names want %q\n bodies got %v\n bodies want %v", name, out.Names, want.Names, gotBodies, want.Bodies)
		}
		if got := testMemo.ExtractTestNames(ExtractIn{Text: readText(t, "py", name), Python: true}).Names; !reflect.DeepEqual(append([]string{}, got...), append([]string{}, want.Extract...)) {
			t.Errorf("%s extract_test_names(python) differs", name)
		}
	}
	sort.Strings(bad)
}

func nonNil(m map[string][]int) map[string][]int {
	if m == nil {
		return map[string][]int{}
	}
	return m
}

func TestScanCodeOnlyMatchesPython(t *testing.T) {
	for i, c := range load(t).Scan {
		if got := ScanCodeOnly(ScanIn{Text: c.Text, HashComments: c.Hash, Swift: c.Swift}).Text; got != c.Want {
			t.Errorf("case %d %q hash=%v swift=%v\n got %q\nwant %q", i, c.Text, c.Hash, c.Swift, got, c.Want)
		}
	}
}

func scopeOf(a [3]any) Scope {
	var parts []string
	for _, p := range a[1].([]any) {
		parts = append(parts, p.(string))
	}
	return Scope{Display: a[0].(string), Parts: parts, Recursive: a[2].(bool)}
}

func TestParseGoAcceptanceMatchesPython(t *testing.T) {
	f := load(t)
	if len(f.Accept) < 90 {
		t.Fatalf("only %d acceptance cases", len(f.Accept))
	}
	for i, c := range f.Accept {
		out := ParseGoAcceptance(AcceptIn{Acc: c.Acc})
		if c.Fence == nil {
			if out.OK {
				t.Errorf("case %d %q: want refusal, got %+v", i, c.Acc, out.Fence)
			}
			continue
		}
		if !out.OK {
			t.Errorf("case %d %q: want a fence, got refusal", i, c.Acc)
			continue
		}
		var scopes []Scope
		for _, s := range c.Fence.Scopes {
			scopes = append(scopes, scopeOf(s))
		}
		if !reflect.DeepEqual(out.Fence.Scopes, normScopes(scopes)) || !reflect.DeepEqual(out.Fence.Required, c.Fence.Required) || out.Fence.RejectsNoTestFiles != c.Fence.Rejects {
			t.Errorf("case %d %q\n got %+v\nwant %+v", i, c.Acc, out.Fence, c.Fence)
		}
	}
}

func normScopes(s []Scope) []Scope {
	for i := range s {
		if s[i].Parts == nil {
			s[i].Parts = []string{}
		}
	}
	return s
}

func TestGoPackageSelectsMatchesPython(t *testing.T) {
	f := load(t)
	if len(f.Selects) < 500 {
		t.Fatalf("only %d select cases", len(f.Selects))
	}
	for _, c := range f.Selects {
		got := GoPackageSelects(SelectsIn{Scope: scopeOf(c.Scope), TestPath: c.Path, Platform: c.Platform}).Selects
		if got != c.Want {
			t.Errorf("scope %v path %q platform %s: got %v want %v", c.Scope, c.Path, c.Platform, got, c.Want)
		}
	}
}

func TestGoPassMarkerMatchesPython(t *testing.T) {
	for _, c := range load(t).Markers {
		out := GoPassMarker(MarkerIn{Pattern: c.Pattern})
		if c.Want == nil {
			if out.OK {
				t.Errorf("%q: want none, got %q", c.Pattern, out.Marker)
			}
			continue
		}
		if !out.OK || out.Marker != *c.Want {
			t.Errorf("%q: got %q/%v want %q", c.Pattern, out.Marker, out.OK, *c.Want)
		}
	}
}

func TestGoDirectTestDefinitionsMatchesPython(t *testing.T) {
	f := load(t)
	out := testMemo.GoDirectTestDefinitions(DirectIn{FS: OSFS{Root: "testdata/go"}, Tracked: f.Direct.Tracked, Names: f.Direct.Names})
	if !out.OK {
		t.Fatal("unreadable")
	}
	found := 0
	for _, v := range f.Direct.Want {
		found += len(v)
	}
	if found < 30 {
		t.Fatalf("fixture finds only %d definitions", found)
	}
	if !reflect.DeepEqual(out.Found, f.Direct.Want) {
		t.Errorf("got %v\nwant %v", out.Found, f.Direct.Want)
	}
}

func TestGoDirectTestDefinitionsFakeFS(t *testing.T) {
	fs := MapFS{"a/x_test.go": "package a\n// func TestC(t *testing.T) {}\nfunc TestA(t *testing.T) {}\n\tfunc TestB (t *testing.T) {}\nfunc (s *S) TestD(t *testing.T) {}\n"}
	out := testMemo.GoDirectTestDefinitions(DirectIn{FS: fs, Tracked: []string{"a/x_test.go", "gone_test.go"}, Names: []string{"TestA", "TestB", "TestC", "TestD"}})
	want := map[string][]string{"TestA": {"a/x_test.go"}, "TestB": {"a/x_test.go"}, "TestC": {}, "TestD": {}}
	if !out.OK || !reflect.DeepEqual(out.Found, want) {
		t.Errorf("got %+v", out)
	}
	if testMemo.GoDirectTestDefinitions(DirectIn{FS: fs}).OK {
		t.Error("nil tracked must be unreadable (Python None)")
	}
}

func TestExtractTestNamesDispatch(t *testing.T) {
	if !testMemo.ExtractTestNames(ExtractIn{Text: "x"}).Handled {
		t.Error("no language flag reads JavaScript-family BDD calls")
	}
	got := testMemo.ExtractTestNames(ExtractIn{Text: "def test_a(): pass\ndef test_a(): pass\n", Python: true}).Names
	if !reflect.DeepEqual(got, []string{"test_a", "test_a"}) {
		t.Errorf("python keeps duplicates: %q", got)
	}
}
