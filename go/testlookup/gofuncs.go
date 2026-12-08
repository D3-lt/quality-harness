package testlookup

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	wordCls  = `[\p{L}\p{N}_]`
	spaceCls = `[\t-\r\x1c-\x1f\x85\p{Z}]`
)

var (
	reGoFunc   = regexp.MustCompile(`(?m)^[ \t]*func[ \t]+((?:Test|Fuzz)(?:[^a-z]` + wordCls + `*)?)[ \t]*\(`)
	reGoMethod = regexp.MustCompile(`(?m)^[ \t]*func[ \t]+\([^)]+\)[ \t]+(Test(?:[^a-z]` + wordCls + `*)?)[ \t]*\(`)
	// The closing quote must equal the opening one (Python's \1); the name holds no quote, so one branch per quote.
	reGoTRun = regexp.MustCompile("t\\.Run" + spaceCls + "*\\(" + spaceCls + "*(?:'([^'\"`\\n]+)'|\"([^'\"`\\n]+)\"|`([^'\"`\\n]+)`)" + spaceCls + "*,")
)

// GoMatch is one test name found and where the match ended (After in code points, AfterByte in bytes).
type GoMatch struct {
	Name      string
	After     int
	AfterByte int
}

type GoMatchesIn struct{ Text string }
type GoMatchesOut struct{ Matches []GoMatch }

// codePositions marks, per byte, whether the position is code (record.py _js_like_code_positions).
func codePositions(text string) []bool {
	out := make([]bool, len(text))
	const (
		code = iota
		lineComment
		blockComment
		rawString
		quote
	)
	state, quoteCh, escaped := code, byte(0), false
	for i := 0; i < len(text); {
		out[i] = state == code
		c := text[i]
		pair := text[i:min(i+2, len(text))]
		switch state {
		case code:
			if pair == "//" {
				state = lineComment
				i += 2
				continue
			}
			if pair == "/*" {
				state = blockComment
				i += 2
				continue
			}
			if c == '\'' || c == '"' {
				state, quoteCh, escaped = quote, c, false
			} else if c == '`' {
				state = rawString
			}
		case lineComment:
			if c == '\n' {
				state = code
			}
		case blockComment:
			if pair == "*/" {
				state = code
				out[i+1] = true
				i += 2
				continue
			}
		case rawString:
			if c == '`' {
				state = code
			}
		default:
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quoteCh {
				state = code
			}
		}
		i++
	}
	return out
}

// runeCounter turns increasing byte offsets into code point offsets in one pass.
type runeCounter struct {
	text      string
	bytePos   int
	runesSeen int
}

func (c *runeCounter) at(b int) int {
	c.runesSeen += utf8.RuneCountInString(c.text[c.bytePos:b])
	c.bytePos = b
	return c.runesSeen
}

// lineMatches: `func` matchers anchored at line starts, code check on the `func` keyword.
func lineMatches(re *regexp.Regexp, text string) []GoMatch {
	code := codePositions(text)
	counter := runeCounter{text: text}
	seen := map[string]bool{}
	out := []GoMatch{}
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		at := strings.Index(text[m[0]:m[1]], "func")
		if at < 0 || !code[m[0]+at] {
			continue
		}
		name := text[m[2]:m[3]]
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, GoMatch{Name: name, After: counter.at(m[1]), AfterByte: m[1]})
	}
	return out
}

// GoFuncTests is _iter_go_func_tests: package-level `func TestXxx` / `func FuzzXxx` in code.
func GoFuncTests(in GoMatchesIn) GoMatchesOut {
	return GoMatchesOut{Matches: lineMatches(reGoFunc, in.Text)}
}

// GoMethodTests is _iter_go_method_tests: `func (recv) TestXxx` in code.
func GoMethodTests(in GoMatchesIn) GoMatchesOut {
	return GoMatchesOut{Matches: lineMatches(reGoMethod, in.Text)}
}

// GoTRuns is _iter_go_t_runs: quoted names in t.Run("name",; the code check is on the match start.
func GoTRuns(in GoMatchesIn) GoMatchesOut {
	text := in.Text
	code := codePositions(text)
	counter := runeCounter{text: text}
	seen := map[string]bool{}
	out := []GoMatch{}
	for pos := 0; pos <= len(text); {
		loc := reGoTRun.FindStringSubmatchIndex(text[pos:])
		if loc == nil {
			break
		}
		base := pos
		start, end := base+loc[0], base+loc[1]
		if start > 0 {
			// Python's \b before `t`: the previous character must not be a word character.
			if r, _ := utf8.DecodeLastRuneInString(text[:start]); isWordRune(r) {
				pos = start + 1
				continue
			}
		}
		pos = end
		if !code[start] {
			continue
		}
		var name string
		for g := 1; g <= 3; g++ {
			if loc[2*g] >= 0 {
				name = text[base+loc[2*g] : base+loc[2*g+1]]
			}
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, GoMatch{Name: name, After: counter.at(end), AfterByte: end})
	}
	return GoMatchesOut{Matches: out}
}
