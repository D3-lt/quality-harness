package adrdoc

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The corpus this repository holds: every record, task file and tasks README.
func corpusFiles(t *testing.T) (records, tasks, readmes []string) {
	t.Helper()
	root := filepath.Join("..", "..", "docs", "adr")
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(p, ".md") || strings.Contains(p, string(filepath.Separator)+"locks"+string(filepath.Separator)) {
			return nil
		}
		dir, base := filepath.Base(filepath.Dir(p)), filepath.Base(p)
		switch {
		case dir == "tasks" && base == "README.md":
			readmes = append(readmes, p)
		case dir == "tasks":
			tasks = append(tasks, p)
		case strings.HasPrefix(base, "ADR-") && filepath.Dir(p) == root:
			records = append(records, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return
}

// why names the first layout difference between a file and its canonical form.
func why(orig, canon string) string {
	a, b := strings.Split(orig, "\n"), strings.Split(canon, "\n")
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			prev := ""
			if i > 0 {
				prev = a[i-1]
			}
			switch {
			case a[i] == "" && b[i] != "":
				return "an extra blank line after: " + clip(prev)
			case a[i] != "" && b[i] == "":
				return "no blank line before: " + clip(a[i])
			default:
				return "line differs: " + clip(a[i])
			}
		}
	}
	if !strings.HasSuffix(orig, "\n") {
		return "no final newline"
	}
	return "trailing blank lines at the end"
}

func clip(s string) string {
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

// nonBlank is every line with text, in order: what Emit must carry over unchanged.
func nonBlank(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// TestCorpusRoundTrip: normalize is a no-op on every canonical file, and on every other file it changes only
// blank lines (every line with text survives, in order). It logs how many files of each kind are canonical and
// why the others are not.
func TestCorpusRoundTrip(t *testing.T) {
	records, tasks, readmes := corpusFiles(t)
	if len(records) == 0 || len(tasks) == 0 {
		t.Fatalf("no corpus found (records %d, tasks %d)", len(records), len(tasks))
	}
	reasons := map[string][]string{}
	for _, group := range []struct {
		kind  string
		files []string
	}{{"record", records}, {"task", tasks}, {"tasks README", readmes}} {
		ok := 0
		for _, p := range group.files {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			c := Canonical(CanonicalIn{Text: string(b)})
			if c.Err != nil {
				reasons[group.kind] = append(reasons[group.kind], p+": "+c.Err.Error())
				continue
			}
			if c.Canonical {
				ok++
				// canonical => normalize again is byte-identical
				if again := Canonical(CanonicalIn{Text: c.Text}); !again.Canonical {
					t.Errorf("%s: canonical text is not a fixed point", p)
				}
				continue
			}
			if got, want := nonBlank(c.Text), nonBlank(string(b)); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("%s: normalize changed a line with text", p)
			}
			if again := Canonical(CanonicalIn{Text: c.Text}); !again.Canonical {
				t.Errorf("%s: normalized text is not a fixed point", p)
			}
			reasons[group.kind] = append(reasons[group.kind], p+": "+why(string(b), c.Text))
		}
		t.Logf("%s: %d of %d canonical", group.kind, ok, len(group.files))
	}
	kinds := make([]string, 0, len(reasons))
	for k := range reasons {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		for _, r := range reasons[k] {
			t.Logf("not canonical (%s): %s", k, r)
		}
	}
}
