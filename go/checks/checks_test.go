package checks

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"adrlint/bundle"
)

type fixtureFile struct {
	Cases []struct {
		Check string          `json:"check"`
		In    json.RawMessage `json:"in"`
		Out   json.RawMessage `json:"out"`
	} `json:"cases"`
}

var (
	frozenOnce  sync.Once
	frozenFiles map[string]string
)

// frozen is the corpus gen.py copied into testdata/corpus.tar.gz: every file a case names as "@file:<repo path>",
// byte for byte as it was when the Python answers were made. The live docs/adr is never read.
func frozen(t *testing.T) map[string]string {
	frozenOnce.Do(func() {
		f, err := os.Open("testdata/corpus.tar.gz")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		out, err := bundle.Read(bundle.ReadIn{R: f})
		if err != nil {
			t.Fatal(err)
		}
		frozenFiles = out.Files
	})
	return frozenFiles
}

// inline replaces every "@file:<repo path>" string with that file's text.
func inline(t *testing.T, v any) any {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "@file:") {
			b, ok := frozen(t)[x[len("@file:"):]]
			if !ok {
				t.Fatalf("%s is not in testdata/corpus.tar.gz", x)
			}
			return b
		}
	case []any:
		for i := range x {
			x[i] = inline(t, x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = inline(t, x[k])
		}
	}
	return v
}

func decode(t *testing.T, raw json.RawMessage, into any) {
	var g any
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(inline(t, g))
	if err := json.Unmarshal(b, into); err != nil {
		t.Fatal(err)
	}
}

func norm(f Findings) Findings {
	if f.Blocking == nil {
		f.Blocking = []string{}
	}
	if f.Advice == nil {
		f.Advice = []string{}
	}
	return f
}

// TestPythonFixtures: every case in testdata/fixtures.json (made by gen.py from the Python
// checks over docs/adr and hostile variants) must give the same findings.
func TestPythonFixtures(t *testing.T) {
	b, err := os.ReadFile("testdata/fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	bad := 0
	for i, c := range fx.Cases {
		counts[c.Check]++
		var got, want any
		switch c.Check {
		case "readme":
			var in ReadmeIn
			decode(t, c.In, &in)
			got = norm(CheckReadme(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "vocab":
			var in StatusVocabIn
			decode(t, c.In, &in)
			got = norm(CheckTaskStatusVocabulary(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "dag":
			var in DagIn
			decode(t, c.In, &in)
			got = norm(CheckDag(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "dag_edges":
			var in DagEdgesIn
			decode(t, c.In, &in)
			o := DagEdges(in)
			if o.Edges == nil {
				o.Edges = []Edge{}
			}
			got = o
			var w DagEdgesOut
			decode(t, c.Out, &w)
			if w.Edges == nil {
				w.Edges = []Edge{}
			}
			want = w
		case "find_cycle":
			var in FindCycleIn
			decode(t, c.In, &in)
			got = FindCycle(in)
			var w FindCycleOut
			decode(t, c.Out, &w)
			want = w
		case "collisions":
			var in FileCollisionsIn
			decode(t, c.In, &in)
			got = norm(CheckFileCollisions(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "contract":
			var in ContractIn
			decode(t, c.In, &in)
			got = norm(CheckContractTable(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "headings":
			var in RepeatedHeadingsIn
			decode(t, c.In, &in)
			got = norm(CheckRepeatedHeadings(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "fence", "conflicts":
			var in FenceIn
			decode(t, c.In, &in)
			if c.Check == "fence" {
				got = norm(CheckUnterminatedFence(in))
			} else {
				got = norm(CheckConflictMarkers(in))
			}
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "lookalike":
			var in LookalikeIn
			decode(t, c.In, &in)
			got = norm(CheckLookalikeNames(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "dup":
			var in DuplicateNumberIn
			decode(t, c.In, &in)
			got = norm(CheckDuplicateNumber(in))
			var w Findings
			decode(t, c.Out, &w)
			want = norm(w)
		case "permanent":
			var in PermanentIn
			decode(t, c.In, &in)
			o := CheckPermanentDisposition(in)
			o.Findings = norm(o.Findings)
			if o.FileCitations == nil {
				o.FileCitations = []FileCitation{}
			}
			got = o
			var w PermanentOut
			decode(t, c.Out, &w)
			w.Findings = norm(w.Findings)
			if w.FileCitations == nil {
				w.FileCitations = []FileCitation{}
			}
			want = w
		default:
			t.Fatalf("case %d: unknown check %q", i, c.Check)
		}
		if !reflect.DeepEqual(got, want) {
			bad++
			if bad <= 12 {
				gj, _ := json.Marshal(got)
				wj, _ := json.Marshal(want)
				in := string(c.In)
				if len(in) > 300 {
					in = in[:300]
				}
				t.Errorf("case %d (%s)\n in:   %s\n got:  %s\n want: %s", i, c.Check, in, gj, wj)
			}
		}
	}
	t.Logf("%d cases, %d differ, by check: %v", len(fx.Cases), bad, counts)
}
