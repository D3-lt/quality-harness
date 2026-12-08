package textx

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func load(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// expand turns inclusive [lo,hi] ranges into one bool per code point 0..0x10FFFF.
func expand(r [][2]int) []bool {
	out := make([]bool, 0x110000)
	for _, p := range r {
		for c := p[0]; c <= p[1]; c++ {
			out[c] = true
		}
	}
	return out
}

func TestClassesAgainstPython(t *testing.T) {
	var m map[string]json.RawMessage
	load(t, "classes.json", &m)
	ranges := func(k string) []bool {
		var r [][2]int
		if err := json.Unmarshal(m[k], &r); err != nil {
			t.Fatal(k, err)
		}
		return expand(r)
	}
	space, digit, word := ranges("space"), ranges("digit"), ranges("word")
	isspace, stripDef := ranges("isspace"), ranges("strip_default")
	edge, punct, inv := ranges("edge_space"), ranges("strip_punct"), ranges("invisible")
	for c := 0; c < 0x110000; c++ {
		r := rune(c)
		if IsSpace(r) != space[c] || space[c] != isspace[c] || space[c] != stripDef[c] {
			t.Fatalf("space U+%04X go=%v py=%v", c, IsSpace(r), space[c])
		}
		if IsDigit(r) != digit[c] {
			t.Fatalf("digit U+%04X go=%v py=%v", c, IsDigit(r), digit[c])
		}
		if IsWord(r) != word[c] {
			t.Fatalf("word U+%04X go=%v py=%v", c, IsWord(r), word[c])
		}
		if c < 0xD800 || c > 0xDFFF {
			s := string(r)
			if got := Strip(StripIn{Text: s, Cutset: EdgeSpace, Explicit: true}).Text == ""; got != edge[c] {
				t.Fatalf("edge U+%04X go=%v py=%v", c, got, edge[c])
			}
			if got := Strip(StripIn{Text: s, Cutset: " \t.,;:", Explicit: true}).Text == ""; got != punct[c] {
				t.Fatalf("punct U+%04X go=%v py=%v", c, got, punct[c])
			}
			if got := Visible(VisibleIn{Text: s}).Text != s; got != inv[c] {
				t.Fatalf("invisible U+%04X go=%v py=%v", c, got, inv[c])
			}
		}
	}
}

func TestLinesAgainstPython(t *testing.T) {
	var cases []struct {
		S          string
		Splitlines []string
		SplitLines [][3]any `json:"split_lines"`
	}
	load(t, "lines.json", &cases)
	for _, c := range cases {
		if got := Splitlines(SplitlinesIn{Text: c.S}).Lines; !sameStrings(got, c.Splitlines) {
			t.Fatalf("splitlines %q: go %q py %q", c.S, got, c.Splitlines)
		}
		var got [][3]any
		for _, l := range SplitLines(SplitLinesIn{Text: c.S}).Lines {
			got = append(got, [3]any{l.Text, float64(l.Start), float64(l.End)})
		}
		if len(got) != len(c.SplitLines) || (len(got) > 0 && !reflect.DeepEqual(got, c.SplitLines)) {
			t.Fatalf("split_lines %q: go %v py %v", c.S, got, c.SplitLines)
		}
	}
}

func sameStrings(a, b []string) bool {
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

func TestStripAgainstPython(t *testing.T) {
	var cases []struct {
		S      string
		Cutset *string
		Side   string
		Out    string
	}
	load(t, "strip.json", &cases)
	side := map[string]Side{"both": Both, "left": Left, "right": Right}
	for _, c := range cases {
		in := StripIn{Text: c.S, Side: side[c.Side]}
		if c.Cutset != nil {
			in.Cutset, in.Explicit = *c.Cutset, true
		}
		if got := Strip(in).Text; got != c.Out {
			t.Fatalf("strip %q cutset=%v side=%s: go %q py %q", c.S, c.Cutset, c.Side, got, c.Out)
		}
	}
}

func TestVisibleAgainstPython(t *testing.T) {
	var cases []struct{ S, Keep, Out string }
	load(t, "visible.json", &cases)
	for _, c := range cases {
		if got := Visible(VisibleIn{Text: c.S, Keep: c.Keep}).Text; got != c.Out {
			t.Fatalf("visible %q keep %q: go %q py %q", c.S, c.Keep, got, c.Out)
		}
	}
}

func TestClippedAgainstPython(t *testing.T) {
	var cases []struct {
		S   string
		W   int
		Out string
	}
	load(t, "clipped.json", &cases)
	for _, c := range cases {
		if got := Clipped(ClippedIn{Text: c.S, Width: c.W}).Text; got != c.Out {
			t.Fatalf("clipped %q %d: go %q py %q", c.S, c.W, got, c.Out)
		}
	}
}

func TestCodePointsAgainstPython(t *testing.T) {
	var cases []struct {
		S     string
		Len   int
		A, B  int
		Slice string
	}
	load(t, "codepoints.json", &cases)
	for _, c := range cases {
		if Len(c.S) != c.Len {
			t.Fatalf("len %q", c.S)
		}
		if got := Slice(c.S, c.A, c.B); got != c.Slice {
			t.Fatalf("slice %q[%d:%d]: go %q py %q", c.S, c.A, c.B, got, c.Slice)
		}
		for cp := 0; cp <= c.Len; cp++ {
			if CPOffset(c.S, ByteOffset(c.S, cp)) != cp {
				t.Fatalf("offset round trip %q at %d", c.S, cp)
			}
		}
	}
}
