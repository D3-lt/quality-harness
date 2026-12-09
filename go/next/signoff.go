package next

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"adrlint/textx"
)

// The sign-off reader's patterns: plugin/bin/adr-next 117-122 (VLOG_HUMAN_RE, HUMAN_MUTANT_NOTE), 146-323 (AFFIRMATIVE
// through FAIL_WORD), 367-373 (QUOTED, PROGRAM_MARKER), 426-430 (CLOSING_BREAK, CLOSING_APPROVAL) and the two inline
// patterns of closes_with_approval (437, 448).
//
// RE2 has no lookaround. Every lookaround in these patterns tests ONE character beside the match, and sits at the
// start or the end of a top-level alternative (an alternation in a group with a common tail is distributed into
// top-level alternatives first; leftmost-first order is unchanged by that). So each alternative is:
//   - lb: the lookbehind, a Go check of the rune before the start;
//   - core: the RE2 text of what the match covers;
//   - tail: the lookahead, written as a CONSUMING RE2 suffix after an empty group that marks the match's end.
//
// An alternative is tried anchored at each start in order, alternatives in Python's order, so the match chosen is the
// one Python's backtracking chooses: RE2's leftmost-first is backtracking's preference, and a lookahead that ends an
// alternative accepts exactly the paths its consuming form accepts. A lookahead in the middle of an alternative is
// dropped where what follows already implies it: AFFIRMATIVE's (?![a-z]) before `\s*[,;.—–]` (TAKEN_BACK) and
// `\s*\?` (QUESTIONED_VERDICT), PROGRAM_MARKER's trailing \b before `\W*$`, NEUTRALISED's (?![\w-]) before
// (?=\s+[a-z]).
//
// Python's classes are not RE2's: `\s`, `\d`, `\w` are Unicode (textx tables), `$` without re.M is "end, or before a
// final newline" (`\n?\z`), and re.I folds [a-z] and the letters i, k, s onto İ ı K ſ as well, which RE2's (?i)
// does not; fold writes every letter of an re.I pattern as an explicit class instead. testdata/gen.py runs the
// Python patterns themselves and the test holds every answer.

const (
	azExtra = `\x{130}\x{131}\x{17f}\x{212a}` // İ ı ſ K: what Python's re.I adds to [a-z]
	azBody  = `a-zA-Z` + azExtra
)

var foldExtra = map[byte]string{'i': `\x{130}\x{131}`, 'k': `\x{212a}`, 's': `\x{17f}`}

// fold rewrites the ASCII letters of a pattern as Python's re.I matches them: `x` outside a class becomes `[xX…]`,
// inside a class `xX…`, and a lowercase range `a-z` inside a class gains its uppercase range and the extras in it.
// Escapes and `{…}` (quantifiers and expand's tokens) are copied as they are.
func fold(p string) string {
	var b strings.Builder
	inClass := false
	letters := func(c byte) string {
		lo := c | 0x20
		return string(lo) + string(lo-0x20) + foldExtra[lo]
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '\\':
			b.WriteByte(c)
			if i+1 < len(p) {
				i++
				b.WriteByte(p[i])
			}
		case c == '{':
			j := strings.IndexByte(p[i:], '}')
			b.WriteString(p[i : i+j+1])
			i += j
		case c == '[' && !inClass:
			inClass = true
			b.WriteByte(c)
			if i+1 < len(p) && p[i+1] == '^' {
				i++
				b.WriteByte('^')
			}
		case c == ']' && inClass:
			inClass = false
			b.WriteByte(c)
		case isASCIILetter(c) && inClass && i+2 < len(p) && p[i+1] == '-' && isASCIILetter(p[i+2]):
			lo, hi := c|0x20, p[i+2]|0x20
			b.WriteString(string(lo) + "-" + string(hi) + string(lo-0x20) + "-" + string(hi-0x20))
			for l := lo; l <= hi; l++ {
				b.WriteString(foldExtra[l])
			}
			i += 2
		case isASCIILetter(c) && inClass:
			b.WriteString(letters(c))
		case isASCIILetter(c):
			b.WriteString("[" + letters(c) + "]")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isASCIILetter(c byte) bool { return (c|0x20) >= 'a' && (c|0x20) <= 'z' }

// expand turns the class tokens into RE2: {S} is `\s` and {s} its class body, {D}/{d} `\d`, {W}/{w} `\w`, {az} is
// re.I's [a-z] and {naz} its negation.
var expand = strings.NewReplacer(
	"{S}", "["+textx.SpaceClass+"]", "{s}", textx.SpaceClass,
	"{D}", "["+textx.DigitClass+"]", "{d}", textx.DigitClass,
	"{W}", "["+textx.WordClass+"]", "{w}", textx.WordClass,
	"{az}", "["+azBody+"]", "{naz}", "[^"+azBody+"]",
).Replace

// tail is a lookahead in consuming form; endOK says whether it holds at the end of the text (for fullmatch).
type tail struct {
	re    string
	endOK bool
}

var (
	noTail = tail{"", true}
	notAZ  = notIn(azBody)
	dollar = tail{`\n?\z`, true} // `$` without re.M
)

// notIn is (?![body]).
func notIn(body string) tail { return tail{`(?:[^` + body + `]|\z)`, true} }

// A lookbehind: whether the rune before s allows a match to start at s.
type behind func(text string, s int) bool

func prev(text string, s int) (rune, bool) {
	if s == 0 {
		return 0, false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:s])
	return r, true
}

func isAZ(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == 0x130 || r == 0x131 || r == 0x17f || r == 0x212a
}

var (
	afterNotAZ       behind = func(t string, s int) bool { r, ok := prev(t, s); return !ok || !isAZ(r) }
	afterNotWord     behind = func(t string, s int) bool { r, ok := prev(t, s); return !ok || !textx.IsWord(r) }
	afterNotWordDash behind = func(t string, s int) bool { r, ok := prev(t, s); return !ok || !(textx.IsWord(r) || r == '-') }
	afterNotDigit    behind = func(t string, s int) bool { r, ok := prev(t, s); return !ok || !textx.IsDigit(r) }
	atLineStart      behind = func(t string, s int) bool { return s == 0 || t[s-1] == '\n' } // `^` with re.M
	atTextStart      behind = func(t string, s int) bool { return s == 0 }                   // `^` without re.M
)

type alt struct {
	lb   behind
	core string
	tail tail
}

type compiled struct {
	lb     behind
	re     *regexp.Regexp // \A(?:core)(?P<qhend>)tail
	full   *regexp.Regexp // \A(?:core)\z, nil when the tail cannot hold at the end
	endIdx int
}

// Pattern is one Python pattern as its ordered top-level alternatives.
type Pattern struct {
	Name string
	alts []compiled
}

func newPattern(name string, ignoreCase bool, alts ...alt) *Pattern {
	p := &Pattern{Name: name}
	for _, a := range alts {
		core := a.core
		if ignoreCase {
			core = fold(core)
		}
		core = expand(core)
		re := regexp.MustCompile(`\A(?:` + core + `)(?P<qhend>)` + expand(a.tail.re))
		c := compiled{lb: a.lb, re: re, endIdx: re.SubexpIndex("qhend")}
		if a.tail.endOK {
			c.full = regexp.MustCompile(`\A(?:` + core + `)\z`)
		}
		p.alts = append(p.alts, c)
	}
	return p
}

// Match is one match: Found false is no match. Offsets are bytes of Text.
type Match struct {
	Found      bool
	Text       string
	Start, End int
	groups     []int // the core's groups, absolute; -1 where a group took no part
}

// Group is m.group(i): the whole match for 0, "" for a group that took no part.
func (m Match) Group(i int) string {
	if i == 0 {
		return m.Text[m.Start:m.End]
	}
	if 2*i > len(m.groups) || m.groups[2*i-2] < 0 {
		return ""
	}
	return m.Text[m.groups[2*i-2]:m.groups[2*i-1]]
}

// SearchIn is the text and Python's pos and endpos: Pos and End are byte offsets, End counts only when Bounded
// (endpos truncates the text: nothing after it is seen, by a lookahead either). A lookbehind sees before Pos.
type SearchIn struct {
	Text    string
	Pos     int
	End     int
	Bounded bool
}

func (in SearchIn) end() int {
	if in.Bounded {
		return in.End
	}
	return len(in.Text)
}

// at tries every alternative anchored at s; refuseEmpty is sre's must_advance: no empty match at s. (Only
// VerdictLabel can match empty, and where its first choice at s is empty no non-empty match exists at s, so
// skipping the empty one is the backtracking answer.)
func (p *Pattern) at(text string, s, end int, refuseEmpty bool) Match {
	for _, a := range p.alts {
		if a.lb != nil && !a.lb(text, s) {
			continue
		}
		loc := a.re.FindStringSubmatchIndex(text[s:end])
		if loc == nil {
			continue
		}
		e := s + loc[2*a.endIdx]
		if refuseEmpty && e == s {
			continue
		}
		groups := make([]int, 0, 2*(a.endIdx-1))
		for _, g := range loc[2 : 2*a.endIdx] {
			if g >= 0 {
				g += s
			}
			groups = append(groups, g)
		}
		return Match{Found: true, Text: text, Start: s, End: e, groups: groups}
	}
	return Match{}
}

func (p *Pattern) search(text string, pos, end int, refuseEmptyAt int) Match {
	for s := pos; s <= end; {
		if m := p.at(text, s, end, s == refuseEmptyAt); m.Found {
			return m
		}
		if s == end {
			break
		}
		_, size := utf8.DecodeRuneInString(text[s:end])
		s += size
	}
	return Match{}
}

// Search is pattern.search(text, pos, endpos).
func (p *Pattern) Search(in SearchIn) Match { return p.search(in.Text, in.Pos, in.end(), -1) }

// MatchAt is pattern.match(text, pos, endpos): anchored at Pos.
func (p *Pattern) MatchAt(in SearchIn) Match { return p.at(in.Text, in.Pos, in.end(), false) }

// FullMatch is pattern.fullmatch(text).
func (p *Pattern) FullMatch(in SearchIn) Match {
	end := in.end()
	for _, a := range p.alts {
		if a.full == nil || (a.lb != nil && !a.lb(in.Text, in.Pos)) {
			continue
		}
		if loc := a.full.FindStringSubmatchIndex(in.Text[in.Pos:end]); loc != nil {
			groups := make([]int, 0, len(loc)-2)
			for _, g := range loc[2:] {
				if g >= 0 {
					g += in.Pos
				}
				groups = append(groups, g)
			}
			return Match{Found: true, Text: in.Text, Start: in.Pos, End: end, groups: groups}
		}
	}
	return Match{}
}

type FindAllOut struct{ Matches []Match }

// FindAll is pattern.finditer(text, pos, endpos): the next search starts where a match ended, and after an empty
// match no empty match is taken at the same place again.
func (p *Pattern) FindAll(in SearchIn) FindAllOut {
	var out FindAllOut
	end, pos, refuse := in.end(), in.Pos, -1
	for pos <= end {
		m := p.search(in.Text, pos, end, refuse)
		if !m.Found {
			break
		}
		out.Matches = append(out.Matches, m)
		pos, refuse = m.End, -1
		if m.End == m.Start {
			refuse = m.End
		}
	}
	return out
}

// SubIn is pattern.sub(repl, text): Repl gives each match's replacement.
type SubIn struct {
	Text string
	Repl func(Match) string
}

type SubOut struct{ Text string }

// Sub is pattern.sub.
func (p *Pattern) Sub(in SubIn) SubOut {
	var b strings.Builder
	last := 0
	for _, m := range p.FindAll(SearchIn{Text: in.Text}).Matches {
		b.WriteString(in.Text[last:m.Start])
		b.WriteString(in.Repl(m))
		last = m.End
	}
	b.WriteString(in.Text[last:])
	return SubOut{Text: b.String()}
}

// The word lists adr-next builds its patterns from (lines 146-147, 161-164, 177, 254).
const (
	affirmativeWords = `pass(?:ed|es)?|confirm(?:ed|s)?|observed|verified|signed[- ]off|approved|ship(?:ped)?|done|ok`
	negativeWord     = `block(?:ed|s|ing)|stop(?:ped|s|ping)?|fail(?:ed|s|ing|ures?)?|refus(?:e|ed|es|ing)?|` +
		`withdraw(?:n|s|ing)?|reject(?:ed|s|ing)?|cannot|abort(?:ed|s|ing)?`
	negator  = `(?:not|never|no{S}+longer|[a-z]+n['’]t){S}+(?:(?:yet|been|be|being|ever){S}+){0,2}`
	hookName = `(?:SessionStart|Stop|PreToolUse|PostToolUse|UserPromptSubmit|SubagentStart)`
	date     = `(?:{D}{4}-{D}{1,2}-{D}{1,2}|{D}{1,2}[./-]{D}{1,2}[./-]{D}{2,4}|` +
		`{D}{1,2}(?:st|nd|rd|th)?{S}+(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*(?:{S}+{D}{4})?)`
	absentFailure = `{S}*no{S}+(?:(?:tests?|checks?|jobs?|cases?){S}+failed|failed{S}+(?:tests?|checks?|jobs?|cases?)|failures?){S}*`
	revoked       = `(?:revoked|reverted|rolled{S}+back)`
	programTail   = `[^{w}]*` // PROGRAM_MARKER's `\W*`, before its `$`
)

var (
	VlogHuman       = newPattern("VLOG_HUMAN_RE", false, alt{atTextStart, `- {D}{4}-{D}{2}-{D}{2} · human-observed · (?P<note>.+)`, dollar})
	HumanMutantNote = newPattern("HUMAN_MUTANT_NOTE", false, alt{atTextStart, `mutant {W}+ · test exit {D}+ · `, noTail})

	Affirmative        = newPattern("AFFIRMATIVE", true, alt{afterNotAZ, `(` + affirmativeWords + `)`, notAZ})
	Negative           = newPattern("NEGATIVE", true, alt{afterNotAZ, `(` + negativeWord + `)`, notAZ})
	NegatedAffirmative = newPattern("NEGATED_AFFIRMATIVE", true, alt{afterNotAZ, negator + `(` + affirmativeWords + `)`, notAZ})
	NegationLabel      = newPattern("NEGATION_LABEL", false, alt{nil, `{S}*:`, noTail})
	QuestionedVerdict  = newPattern("QUESTIONED_VERDICT", true, alt{afterNotAZ, `(` + affirmativeWords + `){S}*\?{S}*(?:no|not)`, notAZ})
	TakenBack          = newPattern("TAKEN_BACK", true,
		alt{afterNotAZ, `(` + affirmativeWords + `){S}*[,;.—–]{S}*(?:(?:then|later|since|subsequently|now|but){S}+)?` + revoked, notAZ},
		alt{afterNotAZ, `(?:approval|sign[- ]?off|verdict){S}+(?:(?:was|is|has|been|now){S}+){0,2}` + revoked, notAZ})
	Neutralised = newPattern("NEUTRALISED", true,
		alt{afterNotAZ, negator + `(?:` + negativeWord + `)`, notAZ},
		alt{afterNotAZ, `no{S}+(?:[a-z-]+{S}+)?(?:block|fail|stopp|refus|reject|abort)ing`, notAZ},
		alt{afterNotWordDash, `fail[-_]to[-_]pass`, notIn(`{w}-`)},
		alt{afterNotWordDash, `{W}+(?:-{W}+)+(?:{S}*[=:]{S}*|{S}+){D}+`, notIn(`{w}-`)},
		alt{afterNotAZ, `no{S}+(?:{W}+-)+(?:` + negativeWord + `)`, tail{`{S}+{az}`, false}},
		alt{afterNotAZ, `stop[- ]?words?`, notAZ},
		alt{afterNotAZ, `(?:drop(?:s|ped|ping)?|remov(?:e|es|ed|ing)|strip(?:s|ped|ping)?|omit(?:s|ted|ting)?|without)` +
			"{S}+(?:the{S}+)?words?{S}+['\"`‘“«](?:" + negativeWord + ")['\"`’”»]", notIn(`{w}'’`)})
	HookNamed = newPattern("HOOK_NAMED", false,
		alt{afterNotWordDash, hookName + `(?:(?:{S}*[,/]{S}*(?:(?:and|or){S}+)?|{S}+(?:and|or){S}+)` + hookName + `)+`, notIn(`{w}-`)},
		alt{afterNotWordDash, `Stop{S}+(?:hooks?|events?)`, notIn(`{w}-`)})

	StopCondition        = newPattern("STOP_CONDITION", true, alt{afterNotAZ, `stop{S}+conditions?(?:['’]s)?`, notIn(azBody + `'’`)})
	StopConditionMeasure = newPattern("STOP_CONDITION_MEASURE", true,
		alt{afterNotAZ, `(?:under|within|inside|below|beneath|per|see){S}+(?:the{S}+)?(?:task['’]s{S}+)?`, dollar})
	StopConditionVerdict = newPattern("STOP_CONDITION_VERDICT", true,
		alt{afterNotAZ, `(?:met|reached|hit|triggered|tripped|fired|applie[sd]|holds|held|satisfied|exceeded|breached|` +
			`crossed|fulfilled|surpassed|matched|invoked|activated|attained|achieved|violated)`, notAZ})
	StopConditionDenied = newPattern("STOP_CONDITION_DENIED", true,
		alt{afterNotAZ, `(?:not|never|no(?:{S}+longer)?|[a-z]+n['’]t){S}+(?:(?:yet|ever|been|be|being|was|were|is|are|has|have|had){S}+){0,2}`, dollar})
	StopConditionNegated = newPattern("STOP_CONDITION_NEGATED", true, alt{afterNotAZ, `(?:not|never|no|[a-z]+n['’]t){S}+`, dollar})
	StopConditionUnmet   = newPattern("STOP_CONDITION_UNMET", true,
		alt{afterNotAZ, `un(?:met|reached|triggered|tripped|fired|hit|satisfied|fulfilled|attained|achieved)`, notAZ})

	RedRun      = newPattern("RED_RUN", true, alt{afterNotAZ, `red{S}+run`, notAZ})
	GreenRun    = newPattern("GREEN_RUN", true, alt{afterNotAZ, `green{S}+run`, notAZ})
	ClauseBreak = newPattern("CLAUSE_BREAK", true,
		alt{nil, `[;—–]`, noTail},
		alt{nil, `\.`, tail{`(?:{S}|\n?\z)`, true}},
		alt{afterNotAZ, `(?:but|then|however)`, notAZ})
	AbsentFailure = newPattern("ABSENT_FAILURE", true,
		alt{atLineStart, `()` + absentFailure, tail{`(?:\n|\z|[;,.)—–])`, true}},
		alt{nil, `([;,:.—–(])` + absentFailure, tail{`(?:\n|\z|[;,.)—–])`, true}})
	FailWord = newPattern("FAIL_WORD", true, alt{afterNotAZ, `fail(?:s|ed|ing|ures?)?`, notAZ})

	Quoted = newPattern("QUOTED", false,
		alt{afterNotWord, `'[^'\n]*'`, notIn(`{w}`)},
		alt{nil, `"[^"\n]*"`, noTail},
		alt{nil, "`[^`\\n]*`", noTail})
	ProgramMarker = newPattern("PROGRAM_MARKER", true,
		alt{nil, `->` + programTail, dollar},
		alt{nil, `→` + programTail, dollar},
		alt{afterNotWord, `exit(?:ed)?(?:{S}+(?:code|status))?{S}+-?{D}+` + programTail, dollar},
		alt{afterNotWord, `print(?:s|ed)` + programTail, dollar},
		alt{afterNotWord, `outputs?` + programTail, dollar},
		alt{afterNotWord, `stdout` + programTail, dollar},
		alt{afterNotWord, `stderr` + programTail, dollar},
		alt{afterNotWord, `echoe?s?d?` + programTail, dollar})

	ClosingBreak = newPattern("CLOSING_BREAK", false,
		alt{nil, `[;:—–]`, noTail},
		alt{afterNotDigit, `[.,]`, noTail},
		alt{nil, `[.,]`, notIn(`{d}`)},
		alt{nil, `{S}-{S}`, noTail})
	ClosingApproval = newPattern("CLOSING_APPROVAL", true,
		alt{nil, `(?:(?:and|then|so){S}+)?(?:verdict{S}+)?(?:approved|signed[- ]off|verified|observed|confirmed)` +
			`(?:{S}+by{S}+(?:the{S}+)?[{w}.@'-]+)?(?:{S}+(?:on{S}+)?` + date + `)?`, noTail})
	// ClosingTrail is closes_with_approval's re.sub(r"[;,.:—–\s]+$", "", text); VerdictLabel its
	// re.fullmatch(r"\s*(?:verdict)?\s*", before, re.I).
	ClosingTrail = newPattern("closes_with_approval trail", false, alt{nil, `[;,.:—–{s}]+`, dollar})
	VerdictLabel = newPattern("closes_with_approval label", true, alt{nil, `{S}*(?:verdict)?{S}*`, noTail})
)
