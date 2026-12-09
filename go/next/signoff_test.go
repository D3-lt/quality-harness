package next

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"testing"

	"adrlint/textx"
)

// testdata/cases.json.gz is written by testdata/gen.py from adr-next's own compiled patterns; nothing in it is typed by
// hand. Spans there are code points; an absent entry is no match.
type cases struct {
	Strings  []string
	Patterns map[string]struct {
		Find  map[string][][2]int
		Match map[string][][2]int
		Full  []int
		Sub   map[string]string
		Pos   map[string][][4]int
	}
}

var byName = map[string]*Pattern{
	"Affirmative": Affirmative, "Negative": Negative, "NegatedAffirmative": NegatedAffirmative,
	"NegationLabel": NegationLabel, "QuestionedVerdict": QuestionedVerdict, "TakenBack": TakenBack,
	"Neutralised": Neutralised, "HookNamed": HookNamed, "StopCondition": StopCondition,
	"StopConditionMeasure": StopConditionMeasure, "StopConditionVerdict": StopConditionVerdict,
	"StopConditionDenied": StopConditionDenied, "StopConditionNegated": StopConditionNegated,
	"StopConditionUnmet": StopConditionUnmet, "RedRun": RedRun, "GreenRun": GreenRun, "ClauseBreak": ClauseBreak,
	"AbsentFailure": AbsentFailure, "FailWord": FailWord, "Quoted": Quoted, "ProgramMarker": ProgramMarker,
	"ClosingBreak": ClosingBreak, "ClosingApproval": ClosingApproval, "ClosingTrail": ClosingTrail,
	"VerdictLabel": VerdictLabel, "VlogHuman": VlogHuman, "HumanMutantNote": HumanMutantNote,
}

func space(Match) string { return " " }

// The repl each sub site of adr-next passes.
var repls = map[string]func(Match) string{
	"Neutralised": space, "HookNamed": space, "StopCondition": space, "FailWord": space,
	"AbsentFailure": func(m Match) string { return m.Group(1) + " " },
	"ClosingTrail":  func(Match) string { return "" },
}

func loadCases(t *testing.T) cases {
	f, err := os.Open("testdata/cases.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.NewDecoder(z).Decode(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

func cp(s string, b int) int { return textx.CPOffset(s, b) }
func bo(s string, c int) int { return textx.ByteOffset(s, c) }

func TestSignoffPatternsAgainstPython(t *testing.T) {
	c := loadCases(t)
	if len(c.Patterns) != len(byName) {
		t.Fatalf("cases hold %d patterns, the package %d", len(c.Patterns), len(byName))
	}
	failures, checked := 0, 0
	fail := func(format string, args ...any) {
		failures++
		if failures <= 40 {
			t.Errorf(format, args...)
		}
	}
	for name, want := range c.Patterns {
		p := byName[name]
		if p == nil {
			t.Fatalf("no Go pattern for %s", name)
		}
		emptyOK := p.FullMatch(SearchIn{}).Found
		full := map[int]bool{}
		for _, i := range want.Full {
			full[i] = true
		}
		for i, s := range c.Strings {
			key := strconv.Itoa(i)
			n := textx.Len(s)
			checked++
			if got := p.FullMatch(SearchIn{Text: s}).Found; got != full[i] {
				fail("%s fullmatch %q: go %v python %v", name, s, got, full[i])
			}
			positions := []int{0}
			if name == "NegationLabel" {
				positions = positions[:0]
				for k := 0; k <= n; k++ {
					positions = append(positions, k)
				}
			}
			var at [][2]int
			for _, k := range positions {
				if m := p.MatchAt(SearchIn{Text: s, Pos: bo(s, k)}); m.Found {
					at = append(at, [2]int{k, cp(s, m.End)})
				}
			}
			if !reflect.DeepEqual(at, want.Match[key]) {
				fail("%s match %q: go %v python %v", name, s, at, want.Match[key])
			}
			if emptyOK && n > 12 {
				continue // gen.py keeps an empty-matching pattern's finditer and search for short strings only
			}
			var spans [][2]int
			for _, m := range p.FindAll(SearchIn{Text: s}).Matches {
				spans = append(spans, [2]int{cp(s, m.Start), cp(s, m.End)})
			}
			if !reflect.DeepEqual(spans, want.Find[key]) {
				fail("%s finditer %q: go %v python %v", name, s, spans, want.Find[key])
			}
			if repl := repls[name]; repl != nil {
				exp, ok := want.Sub[key]
				if !ok {
					exp = s
				}
				if got := p.Sub(SubIn{Text: s, Repl: repl}).Text; got != exp {
					fail("%s sub %q: go %q python %q", name, s, got, exp)
				}
			}
			var pos [][4]int
			for _, pe := range [][2]int{{1, n}, {0, n / 2}, {2, n - 2}} {
				if 0 <= pe[0] && pe[0] <= pe[1] && pe[1] <= n {
					m := p.Search(SearchIn{Text: s, Pos: bo(s, pe[0]), End: bo(s, pe[1]), Bounded: true})
					if m.Found {
						pos = append(pos, [4]int{pe[0], pe[1], cp(s, m.Start), cp(s, m.End)})
					}
				}
			}
			if !reflect.DeepEqual(pos, want.Pos[key]) {
				fail("%s search(pos, endpos) %q: go %v python %v", name, s, pos, want.Pos[key])
			}
		}
	}
	if failures > 0 {
		t.Fatalf("%d disagreements over %d pattern×string cases", failures, checked)
	}
	t.Logf("%d patterns, %d strings, %d pattern×string cases agree", len(c.Patterns), len(c.Strings), checked)
}

// The golden table must be able to fail: a pattern changed by one character disagrees with Python.
func TestSignoffGoldenCanFail(t *testing.T) {
	c := loadCases(t)
	mutant := newPattern("AFFIRMATIVE without ok", true, alt{afterNotAZ, `(pass(?:ed|es)?|confirm(?:ed|s)?|observed|verified|signed[- ]off|approved|ship(?:ped)?|done)`, notAZ})
	want := c.Patterns["Affirmative"]
	for i, s := range c.Strings {
		var spans [][2]int
		for _, m := range mutant.FindAll(SearchIn{Text: s}).Matches {
			spans = append(spans, [2]int{cp(s, m.Start), cp(s, m.End)})
		}
		if !reflect.DeepEqual(spans, want.Find[strconv.Itoa(i)]) {
			return
		}
	}
	t.Fatal("a mutant of AFFIRMATIVE agreed with Python on every string: the table cannot tell")
}
