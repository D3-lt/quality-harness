package rows

import (
	"regexp"
	"strings"
)

// The field fragments and row grammars of plugin/bin/adr-lint 151-340 and 430, record.py 1321-1342.
// Fragments are Go (RE2) text; named groups keep Python's names. `\d` is Unicode (digitRanges), `$` is `\n?\z`.
var (
	SHAField          = `(?:[0-9a-f]{4,64}\*?|no-git)`
	CoversField       = py(`(?: · covers:(?P<covers>[^·\n]+))?`)
	MSField           = py(`(?: · ms:(?P<ms>{D}+))?`)
	StepsField        = py(`(?: · steps:(?P<steps>S[1-9]{D}*(?:,S[1-9]{D}*)*))?`)
	TestLockField     = py(`(?: · test-lock-sha256:(?P<test_lock>[0-9a-f]{64}))?(?: · test-lock-b64:(?P<test_lock_b64>[A-Za-z0-9_-]+))?(?: · test-lock-file:(?P<test_lock_file>[^{s}·]+))?(?: · test-lock-kind:(?P<test_lock_kind>relock|replace))?`)
	TestLockFieldAnon = py(`(?: · test-lock-sha256:[0-9a-f]{64})?(?: · test-lock-b64:[A-Za-z0-9_-]+)?(?: · test-lock-file:[^{s}·]+)?(?: · test-lock-kind:(?:relock|replace))?`)

	// MlogToolArm is MLOG_TOOL_ARM; MlogHumanArm is MLOG_HUMAN_ARM.
	MlogToolArm  = SHAField + py(` · mutant (?:(?:killed · exit [1-9]{D}*)|(?:survived · exit 0)|(?:inconclusive · exit {D}+)) · `) + "`[^`]+` · .+?"
	MlogHumanArm = py(`human-observed · mutant killed · test exit [1-9]{D}* · `) + "`[^`]+` · " + py(`line [1-9]{D}* · `) +
		"from " + codeSpan("+") + " · to " + codeSpan("*") + " · test `[^`]+` · .+?"
)

// codeSpan is _code_span: a Markdown code span of 1 to 3 backticks. Python forbids the closing run inside the body
// with a lookahead, `(?!`)` and `(?!“)`, which RE2 lacks. A body backtick must not be followed by the run that
// closes, so a body never ends in a backtick: the same language is units that end in a non-backtick (fixture-proved
// over random backtick runs).
func codeSpan(quant string) string {
	const nb = "[^`\\n]"
	return "(?:`" + nb + quant + "`" +
		"|``(?:" + nb + "|`" + nb + ")" + quant + "``" +
		"|```(?:" + nb + "|`" + nb + "|``" + nb + ")" + quant + "```)"
}

var (
	date         = py(`{D}{4}-{D}{2}-{D}{2}`)
	acceptance   = `(?: · acceptance-sha256:[0-9a-f]{64})?`
	coversPlain  = strings.Replace(CoversField, "?P<covers>", "", 1)
	stepsPlain   = strings.Replace(StepsField, "?P<steps>", "", 1)
	mlogHumanRE  = regexp.MustCompile(py(`^- `) + date + ` · ` + MlogHumanArm + acceptance + coversPlain + `\n?\z`)
	mlogRE       = regexp.MustCompile(`^- ` + date + ` · (?:` + MlogToolArm + `|` + MlogHumanArm + `)` + acceptance + coversPlain + `\n?\z`)
	mlogDigestRE = regexp.MustCompile(`^- (?P<date>` + date + `) · ` + SHAField + py(` · mutant (?P<verdict>killed|survived|inconclusive) · exit (?P<exit>{D}+) · `) +
		"`[^`]+` · .+? · acceptance-sha256:(?P<digest>[0-9a-f]{64})" + CoversField + `\n?\z`)
	vlogRE       = regexp.MustCompile(`^- ` + date + ` · (?:` + SHAField + py(` · exit {D}+ · `) + "`[^`]+`|human-observed · .+)" + acceptance + MSField + stepsPlain + TestLockFieldAnon + `\n?\z`)
	vlogDigestRE = regexp.MustCompile(`^- ` + date + ` · ` + SHAField + py(` · exit (?P<exit>{D}+) · `) +
		"`(?P<command>[^`]+)` · acceptance-sha256:(?P<digest>[0-9a-f]{64})" + MSField + StepsField + TestLockField + `\n?\z`)
	vlogTimedRE = regexp.MustCompile(`^- ` + date + ` · ` + SHAField + py(` · exit (?P<exit>{D}+) · `) +
		"`(?P<command>[^`]+)`(?: · acceptance-sha256:(?P<digest>[0-9a-f]{64}))?" + MSField + stepsPlain + TestLockFieldAnon + `\n?\z`)
	vlogLegacyRE = regexp.MustCompile(`^- ` + date + ` · ` + SHAField + py(` · exit (?P<exit>{D}+) · `) + "`(?P<command>[^`]+)`" + `\n?\z`)
)

// RowKind names one grammar of a Verification Log or Mutation Log row.
type RowKind int

const (
	MlogHuman  RowKind = iota + 1 // MLOG_HUMAN_RE
	Mlog                          // MLOG_RE
	MlogDigest                    // MLOG_DIGEST_RE
	Vlog                          // VLOG_RE
	VlogDigest                    // VLOG_DIGEST_RE
	VlogTimed                     // VLOG_TIMED_RE
	VlogLegacy                    // VLOG_LEGACY_RE
)

var rowRegexps = map[RowKind]*regexp.Regexp{
	MlogHuman: mlogHumanRE, Mlog: mlogRE, MlogDigest: mlogDigestRE, Vlog: vlogRE,
	VlogDigest: vlogDigestRE, VlogTimed: vlogTimedRE, VlogLegacy: vlogLegacyRE,
}

type MatchIn struct {
	Kind RowKind
	Line string // as Python is handed it: callers strip first where adr-lint does
}

// MatchOut: Groups holds the named groups that took part (Python's groupdict minus None).
type MatchOut struct {
	Matched bool
	Groups  map[string]string
}

// MatchRow is `<REGEX>.match(line)` for one of the seven row grammars.
func MatchRow(in MatchIn) MatchOut {
	re := rowRegexps[in.Kind]
	if re == nil {
		return MatchOut{}
	}
	m := re.FindStringSubmatchIndex(in.Line)
	if m == nil {
		return MatchOut{}
	}
	out := MatchOut{Matched: true, Groups: map[string]string{}}
	for i, name := range re.SubexpNames() {
		if name != "" && m[2*i] >= 0 {
			out.Groups[name] = in.Line[m[2*i]:m[2*i+1]]
		}
	}
	return out
}
