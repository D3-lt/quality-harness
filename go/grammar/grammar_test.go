package grammar

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"adrlint/bundle"
)

// The expected answers come from testdata/gen.py, which runs the Python record grammar.

type fixCase struct {
	Path string          `json:"path"`
	Name string          `json:"name"`
	Text string          `json:"text"`
	Want json.RawMessage `json:"want"`
}

type fixture struct {
	Real   int       `json:"real"`
	Cases  []fixCase `json:"cases"`
	Probes []struct {
		Line       string          `json:"line"`
		Opened     []any           `json:"opened"`
		Safe       string          `json:"safe"`
		FirstFence *string         `json:"first_fence"`
		Closes     map[string]bool `json:"closes"`
	} `json:"probes"`
	Normalize []struct {
		Raw    string `json:"raw"`
		Want   string `json:"want"`
		Digest string `json:"digest"`
	} `json:"normalize"`
	SectionTexts []struct {
		Text  string  `json:"text"`
		Lines *string `json:"lines"`
	} `json:"section_texts"`
	FMValues []struct {
		Value string `json:"value"`
		Want  string `json:"want"`
	} `json:"fm_values"`
}

func load(t *testing.T) fixture {
	b, err := os.ReadFile("testdata/core.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func sha(lines []string) string {
	h := sha256.Sum256([]byte(strings.Join(lines, "\x00")))
	return hex.EncodeToString(h[:])
}

func canon(t *testing.T, v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(back)
	return string(b)
}

func ptr(f bool, s string) any {
	if !f {
		return nil
	}
	return s
}

var headerNames = regexp.MustCompile(`(?m)^\*\*([^*:\n]{1,30}):\*\*`)

func suite(text string, full bool) map[string]any {
	out := map[string]any{}
	scan := Scan(ScanIn{text}).Sections
	secs := [][]any{}
	lines2 := [][]string{}
	headings := map[string]bool{"nope": true}
	for _, s := range scan {
		secs = append(secs, []any{s.Heading, len(s.Lines), sha(s.Lines), s.Start, s.BodyStart, s.End})
		lines2 = append(lines2, s.Lines)
		headings[s.Heading] = true
	}
	out["sections"] = secs
	if full {
		out["section_lines"] = lines2
	}
	so := [][]any{}
	for _, s := range SectionsOf(SectionsOfIn{text}).Sections {
		so = append(so, []any{s.Heading, len(s.Lines), sha(s.Lines)})
	}
	out["sections_of"] = so
	hl := HeaderLines(HeaderLinesIn{text}).Lines
	out["header_lines"] = []any{len(hl), sha(hl)}
	out["repeated"] = RepeatedHeadings(RepeatedHeadingsIn{text}).Headings
	if u := UnterminatedFence(UnterminatedFenceIn{text}); u.Open {
		out["unterminated"] = []any{u.Line, u.Opener}
	} else {
		out["unterminated"] = nil
	}
	spans := map[string]any{}
	for h := range headings {
		if s := SectionSpan(SectionSpanIn{text, h}); s.Found {
			spans[h] = []any{s.Start, s.BodyStart, s.End}
		} else {
			spans[h] = nil
		}
	}
	out["spans"] = spans
	if fb := FrontmatterBlock(FrontmatterBlockIn{text}); fb.Found {
		out["frontmatter"] = []any{fb.First, fb.Last}
	} else {
		out["frontmatter"] = nil
	}
	lines := lineTexts(splitLines(text))
	uf := UnfencedLines(UnfencedIn{Lines: lines}).Lines
	out["unfenced"] = []any{len(uf), sha(uf)}
	var num []string
	for _, n := range UnfencedNumbered(UnfencedIn{Lines: lines, Document: true}).Lines {
		num = append(num, fmt.Sprintf("%d:%s", n.Index, n.Line))
	}
	out["unfenced_doc"] = []any{len(num), sha(num)}
	names := map[string]bool{"Status": true, "Depends-on": true, "Covers": true, "Date": true, "Nope": true}
	for _, m := range headerNames.FindAllStringSubmatch(text, -1) {
		names[m[1]] = true
	}
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	hv := map[string]any{}
	for _, n := range sorted {
		r := HeaderVal(HeaderValIn{text, n})
		hv[n] = ptr(r.Found, r.Value)
	}
	out["header_val"] = hv
	acc := map[string]any{}
	for _, s := range scan {
		if !strings.Contains(s.Heading, "cceptance") {
			continue
		}
		f := AcceptanceFence(AcceptanceFenceIn{Lines: s.Lines})
		f2 := AcceptanceFence(AcceptanceFenceIn{Text: strings.Join(s.Lines, "\n")})
		ff := FirstFenceLine(FirstFenceLineIn{Lines: s.Lines})
		var n, d any
		if f.Found {
			nn := NormalizeAcceptance(NormalizeAcceptanceIn{f.Body}).Text
			n, d = nn, AcceptanceDigest(AcceptanceDigestIn{nn}).Hex
		}
		acc[s.Heading] = []any{ptr(f.Found, f.Body), ptr(f2.Found, f2.Body), ptr(ff.Found, ff.Line), n, d}
	}
	out["acceptance"] = acc
	var flat []string
	seen := map[string]bool{}
	for i, ln := range lines {
		if i >= 200 || !(strings.Contains(ln, "`") || strings.Contains(ln, "~")) || seen[ln] {
			continue
		}
		seen[ln] = true
		op := "-"
		if o := FenceOpened(FenceOpenedIn{ln}); o.Opened {
			op = fmt.Sprintf("%c%d", o.Marker, o.Length)
		}
		flat = append(flat, ln+"\x01"+FenceSafe(FenceSafeIn{ln}).Line+"\x01"+op)
	}
	out["fence_lines"] = []any{len(flat), sha(flat)}
	return out
}

var (
	frozenOnce  sync.Once
	frozenFiles map[string]string
)

// frozen is the corpus gen.py copied into testdata/corpus.tar.gz: the real ADR files the cases name by path,
// byte for byte as they were when the answers were made. The live docs/adr is never read.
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

func TestCases(t *testing.T) {
	f := load(t)
	if f.Real < 600 {
		t.Fatalf("fixture has %d real files", f.Real)
	}
	for _, c := range f.Cases {
		text, name, full := c.Text, c.Name, true
		if c.Path != "" {
			b, ok := frozen(t)[c.Path]
			if !ok {
				t.Fatalf("%s is not in testdata/corpus.tar.gz", c.Path)
			}
			text, name, full = b, c.Path, false
		}
		var want any
		if err := json.Unmarshal(c.Want, &want); err != nil {
			t.Fatal(err)
		}
		got, wantS := canon(t, suite(text, full)), canon(t, want)
		if got != wantS {
			t.Errorf("%s:\n got %.600s\nwant %.600s", name, got, wantS)
		}
	}
	t.Logf("%d cases (%d real files)", len(f.Cases), f.Real)
}

func TestProbes(t *testing.T) {
	f := load(t)
	for _, p := range f.Probes {
		o := FenceOpened(FenceOpenedIn{p.Line})
		if o.Opened != (p.Opened != nil) || (o.Opened && (string(o.Marker) != p.Opened[0].(string) || float64(o.Length) != p.Opened[1].(float64))) {
			t.Errorf("opened %q: got %+v want %v", p.Line, o, p.Opened)
		}
		if s := FenceSafe(FenceSafeIn{p.Line}).Line; s != p.Safe {
			t.Errorf("safe %q: got %q want %q", p.Line, s, p.Safe)
		}
		ff := FirstFenceLine(FirstFenceLineIn{Lines: []string{p.Line}})
		if ff.Found != (p.FirstFence != nil) || (ff.Found && ff.Line != *p.FirstFence) {
			t.Errorf("first fence %q: got %+v want %v", p.Line, ff, p.FirstFence)
		}
		for k, want := range p.Closes {
			if got := FenceCloses(FenceClosesIn{p.Line, k[0], int(k[1] - '0')}).Closes; got != want {
				t.Errorf("closes %q %s: got %v want %v", p.Line, k, got, want)
			}
		}
	}
	for _, n := range f.Normalize {
		got := NormalizeAcceptance(NormalizeAcceptanceIn{n.Raw}).Text
		if got != n.Want || AcceptanceDigest(AcceptanceDigestIn{got}).Hex != n.Digest {
			t.Errorf("normalize %q: got %q want %q", n.Raw, got, n.Want)
		}
	}
	for _, s := range f.SectionTexts {
		got := AcceptanceFence(AcceptanceFenceIn{Text: s.Text})
		if got.Found != (s.Lines != nil) || (got.Found && got.Body != *s.Lines) {
			t.Errorf("acceptance_fence %q: got %+v want %v", s.Text, got, s.Lines)
		}
	}
	for _, v := range f.FMValues {
		if got := FrontmatterValue(FrontmatterValueIn{v.Value}).Value; got != v.Want {
			t.Errorf("frontmatter value %q: got %q want %q", v.Value, got, v.Want)
		}
	}
	t.Logf("%d probes, %d normalize, %d section texts, %d fm values", len(f.Probes), len(f.Normalize), len(f.SectionTexts), len(f.FMValues))
}

func TestWithoutMarkdownComments(t *testing.T) {
	const literal = "The output starts with `<!--`."
	if got := WithoutHTMLComments(HTMLCommentIn{Line: literal}); got != (HTMLCommentOut{"The output starts with `", true}) {
		t.Fatalf("plain HTML parser changed: %+v", got)
	}
	for _, tc := range []struct {
		in   HTMLCommentIn
		want HTMLCommentOut
	}{
		{HTMLCommentIn{literal, false}, HTMLCommentOut{literal, false}},
		{HTMLCommentIn{"`left` <!--hide--> ``right``", false}, HTMLCommentOut{"`left`  ``right``", false}},
		{HTMLCommentIn{"a ````b `<!--` ``c````<!--x-->d", false}, HTMLCommentOut{"a ````b `<!--` ``c````d", false}},
		{HTMLCommentIn{"a `<!--`` b", false}, HTMLCommentOut{"a `", true}},
		{HTMLCommentIn{"a `b ``<!--``", false}, HTMLCommentOut{"a `b ``<!--``", false}},
		{HTMLCommentIn{"a \\`<!--` b", false}, HTMLCommentOut{"a \\`", true}},
		{HTMLCommentIn{"a \\\\`<!--` b", false}, HTMLCommentOut{"a \\\\`<!--` b", false}},
		{HTMLCommentIn{"a `<!--\\` b<!--gone-->", false}, HTMLCommentOut{"a `<!--\\` b", false}},
		{HTMLCommentIn{"` -->a `<!--` b<!--hide-->c", true}, HTMLCommentOut{"a `<!--` bc", false}},
		{HTMLCommentIn{"a<!-- ` -->b `<!--` c<!--", false}, HTMLCommentOut{"ab `<!--` c", true}},
		{HTMLCommentIn{"¶ `<!--` <!-- one --> α <!-- two -->", false}, HTMLCommentOut{"¶ `<!--`  α ", false}},
	} {
		if got := WithoutMarkdownComments(tc.in); got != tc.want {
			t.Errorf("%+v => %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestIndentedCode(t *testing.T) {
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"   <!--", false}, {"    <!--", true}, {"\t```", true},
		{"  \t~~~", true}, {"text\t<!--", false},
	} {
		if got := IndentedCode(IndentedCodeIn{Line: tc.line}).Indented; got != tc.want {
			t.Errorf("indentation of %q: got %t, want %t", tc.line, got, tc.want)
		}
	}
}
