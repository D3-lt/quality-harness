package testlookup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// body_fixtures.json is written by testdata/gen_body.py from plugin/lib/record.py and plugin/bin/adr-lint.
type bodyRow struct {
	Name    string          `json:"name"`
	Title   string          `json:"title"`
	CanFail []any           `json:"can_fail"`
	Body    json.RawMessage `json:"body"`
	CodeSha string          `json:"code_sha"`
}

type bodyCase struct {
	Digests map[string][][2]*string `json:"digests"`
	Names   []string                `json:"names"`
	Rows    []bodyRow               `json:"rows"`
	Reading []any                   `json:"reading"`
}

func shaOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// perRune keeps one masked byte per source character, as Python's per-character view has.
func perRune(source, masked string) string {
	var b strings.Builder
	for i := range source {
		b.WriteByte(masked[i])
	}
	return b.String()
}

func loadBodyCases(t *testing.T) map[string]bodyCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/body_fixtures.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string]bodyCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func bodySource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "body", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n")
}

// TestLockDigestsAgainstPython: every name a file declares and the digest of its body, under each hasher.
func TestLockDigestsAgainstPython(t *testing.T) {
	for file, c := range loadBodyCases(t) {
		source := bodySource(t, file)
		suffix := suffixOf(file)
		for h, want := range c.Digests {
			hasher, _ := strconv.Atoi(h)
			var got [][2]*string
			for _, e := range testMemo.fileLockDigests(source, suffix, hasher) {
				name, dig := e.name, e.digest
				pair := [2]*string{&name, nil}
				if e.ok {
					pair[1] = &dig
				}
				got = append(got, pair)
			}
			if len(got) != len(want) {
				t.Errorf("%s hasher %s: %d names, want %d", file, h, len(got), len(want))
				continue
			}
			for i := range want {
				if *got[i][0] != *want[i][0] || (got[i][1] == nil) != (want[i][1] == nil) || got[i][1] != nil && *got[i][1] != *want[i][1] {
					t.Errorf("%s hasher %s: name %d: got %v %v, want %v %v", file, h, i, *got[i][0], deref(got[i][1]), *want[i][0], deref(want[i][1]))
				}
			}
		}
	}
}

func deref(p *string) string {
	if p == nil {
		return "<none>"
	}
	return *p
}

// TestNamesAndAdrLintReadersAgainstPython: extract_test_names of the non-JS files, and adr-lint's title, can-fail and
// test_body answers for every name.
func TestNamesAndAdrLintReadersAgainstPython(t *testing.T) {
	for file, c := range loadBodyCases(t) {
		source := bodySource(t, file)
		suffix := suffixOf(file)
		js := IsJSFamily(suffix)
		if !js {
			got := testMemo.ExtractTestNames(ExtractIn{Text: source, Python: suffix == ".py", Go: suffix == ".go", PHP: suffix == ".php", Rust: suffix == ".rs", Shell: suffix == ".sh" || suffix == ".bash", Swift: suffix == ".swift"}).Names
			if len(got) != len(c.Names) || len(got) > 0 && !reflect.DeepEqual(got, c.Names) {
				t.Errorf("%s: names %q, want %q", file, got, c.Names)
			}
		}
		if len(c.Reading) == 2 {
			r := testMemo.JSReading(source, suffix)
			if shaOf(perRune(source, r.Masked)) != c.Reading[0] || r.Complete != c.Reading[1] {
				t.Errorf("%s: js_reading differs", file)
			}
		}
		for _, row := range c.Rows {
			if js {
				if got := testMemo.JSTitleExists(source, row.Name, suffix); got != row.Title {
					t.Errorf("%s %q: title %s, want %s", file, row.Name, got, row.Title)
				}
				status, can := testMemo.JSBodyCanFail(source, row.Name, suffix)
				if status != row.CanFail[0] || can != row.CanFail[1] {
					t.Errorf("%s %q: can_fail %s %v, want %v", file, row.Name, status, can, row.CanFail)
				}
				var want []*string
				_ = json.Unmarshal(row.Body, &want)
				st, body := testMemo.JSTestBody(source, row.Name, suffix)
				if st != *want[0] || (want[1] != nil && shaOf(body) != *want[1]) || (want[1] == nil && body != "") {
					t.Errorf("%s %q: js_test_body %s differs", file, row.Name, st)
				}
				continue
			}
			py := suffix == ".py"
			code := testMemo.CodeOnly(source, py, suffix == ".swift", suffix == ".rs")
			if shaOf(code) != row.CodeSha {
				t.Errorf("%s: code_only differs", file)
			}
			b := testMemo.TestBody(TestBodyIn{Text: source, Name: row.Name, Python: py, PHP: suffix == ".php", Swift: suffix == ".swift", Rust: suffix == ".rs"})
			var want *string
			_ = json.Unmarshal(row.Body, &want)
			if b.OK != (want != nil) || b.OK && shaOf(b.Body) != *want {
				t.Errorf("%s %q: test_body ok=%v differs from %v", file, row.Name, b.OK, want != nil)
			}
		}
	}
}

// TestDigestCanFail: a changed assertion moves the digest (the comparison is not vacuous).
func TestDigestCanFail(t *testing.T) {
	a := testMemo.fileLockDigests("test('x', () => { assert.equal(1, 1); });\n", ".mjs", 2)
	b := testMemo.fileLockDigests("test('x', () => { assert.equal(1, 2); });\n", ".mjs", 2)
	if len(a) != 1 || len(b) != 1 || a[0].digest == b[0].digest {
		t.Errorf("digests %v %v must differ", a, b)
	}
}
