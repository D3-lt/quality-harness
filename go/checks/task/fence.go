package task

import (
	"regexp"
	"strings"

	"adrlint/textx"
)

// Shell is `bash -n` over a fence: "ok", "error" (with the first line bash said, prefix cut) or "unrun".
type Shell interface {
	Syntax(in SyntaxIn) SyntaxOut
}

type SyntaxIn struct{ Fence string }
type SyntaxOut struct{ Status, Detail string }

var (
	setupCatRe     = reMust(`^cat[`, sp, `]*>`)
	setupVarRe     = regexp.MustCompile(`^[A-Z_]+=`)
	errexitRe      = reMust(`(?m)^[`, sp, `]*set[`, sp, `]+(?:-[a-zA-Z]*e[a-zA-Z]*|-o[`, sp, `]+errexit)`)
	pipefailRe     = reMust(`(?m)^[`, sp, `]*set[`, sp, `]+(?:-[a-zA-Z]*o[`, sp, `]+pipefail|-o[`, sp, `]+pipefail)`)
	negatedGrepRe  = reMust(`^[`, sp, `]*![`, sp, `]*grep`)
	jqCheckRe      = reMust(`^jq[`, sp, `]+-e`)
	runPrefix      = reMust(`^[`, sp, `]*(?:[A-Z_][A-Za-z0-9_]*=[^`, sp, `]*[`, sp, `]+)*(?:[^`, sp, `]*/)?`)
	emptyFailsRe   = reMust(runPrefix.String(), `(?:pytest|bun[`, sp, `]+test)`)
	emptyPassesRe  = reMust(runPrefix.String(), `(?:go[`, sp, `]+test|node[`, sp, `]+--test|cargo[`, sp, `]+test)`)
	assertsNothing = reMust(runPrefix.String(), `(?:tee|cat|echo|printf|true|false|exit|sleep|touch|cp|mv|ln|mkdir|rmdir|rm|sort|uniq|head|tail|wc|tr|cut|ls|pwd|date|env|which|umask|shift|read)`)
	optOutRe       = regexp.MustCompile(`(?i)--pass-?with-?no-?tests|--allow-?empty`)
	functionDefRe  = reMust(`^[`, sp, `]*(?:function[`, sp, `]+)?[A-Za-z_][\p{L}\p{Nd}_]*[`, sp, `]*\([`, sp, `]*\)`)
	alwaysFailsRe  = reMust(`^[`, sp, `]*(?:exit[`, sp, `]+[1-9]\p{Nd}*|false)[`, sp, `]*$`)
	alwaysSucceeds = reMust(`^[`, sp, `]*(?:true|:)[`, sp, `]*$`)
	splitAssertRe  = regexp.MustCompile(`&&|\|\||\n`)
	splitInertRe   = regexp.MustCompile(`&&|\|\||;|\n`)
	splitSegRe     = regexp.MustCompile(`&&|;|\n`)
	shWrapperRe    = reMust(`(?:sh|bash)[`, sp, `]+-c[`, sp, `]+'`)
	leadingSpaceRe = reMust(`^[`, sp, `]*`)
)

func startsWord(s, w string) bool { return strings.HasPrefix(s, w) && !wordAt(s, len(w)) }

// fenceSetup is FENCE_SETUP_RE.match(s).
func fenceSetup(s string) bool {
	for _, w := range []string{"set", "cd", "export", "mkdir", "rm", "trap", "tee", "fi", "done"} {
		if startsWord(s, w) {
			return true
		}
	}
	for _, p := range []string{"PATH=", "#", ")", "}"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return setupCatRe.MatchString(s) || setupVarRe.MatchString(s)
}

// notFollowed is re.match(re + `(?![-\w])`, s): the match, then neither a hyphen nor a word character.
func notFollowed(re *regexp.Regexp, s string) bool {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return false
	}
	if loc[1] < len(s) {
		for _, r := range s[loc[1]:] {
			if r == '-' || textx.IsWord(r) {
				return false
			}
			break
		}
	}
	return true
}

// boundedMatch is re.search(re + `\b`) for a regexp that ends in a word character.
func boundedMatch(re *regexp.Regexp, s string) bool {
	for _, loc := range re.FindAllStringIndex(s, -1) {
		if !wordAt(s, loc[1]) {
			return true
		}
	}
	return false
}

func negatedGrep(s string) bool {
	loc := negatedGrepRe.FindStringIndex(s)
	return loc != nil && !wordAt(s, loc[1])
}

// positiveCheck is POSITIVE_CHECK_RE.match(s).
func positiveCheck(s string) bool {
	rest := strings.TrimLeftFunc(s, textx.IsSpace)
	cands := []string{rest}
	for _, kw := range []string{"if", "while", "until"} {
		if strings.HasPrefix(rest, kw) && len(rest) > len(kw) {
			for _, r := range rest[len(kw):] {
				if textx.IsSpace(r) {
					cands = append([]string{strings.TrimLeftFunc(rest[len(kw):], textx.IsSpace)}, cands...)
				}
				break
			}
		}
	}
	for _, c := range cands {
		for _, w := range []string{"grep", "test", "cmp", "diff"} {
			if startsWord(c, w) {
				return true
			}
		}
		// `\[\[?` then \b: the bracket is no word character, so a word character must follow it.
		if strings.HasPrefix(c, "[[") && wordAt(c, 2) || strings.HasPrefix(c, "[") && wordAt(c, 1) {
			return true
		}
		if loc := jqCheckRe.FindStringIndex(c); loc != nil && !wordAt(c, loc[1]) {
			return true
		}
	}
	return false
}

func optedOut(s string) bool {
	for _, loc := range optOutRe.FindAllStringIndex(s, -1) {
		if !wordAt(s, loc[1]) {
			return true
		}
	}
	return false
}

func nonEmpty(parts []string) []string {
	var out []string
	for _, p := range parts {
		if p = pyStrip(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// assertionSegments is assertion_segments(fence): the segments that are not obviously setup.
func assertionSegments(fence string) []string {
	var out []string
	for _, s := range nonEmpty(splitAssertRe.Split(fence, -1)) {
		if !fenceSetup(s) {
			out = append(out, s)
		}
	}
	return out
}

func errexit(fence string) bool {
	for _, loc := range errexitRe.FindAllStringIndex(fence, -1) {
		if !wordAt(fence, loc[1]) {
			return true
		}
	}
	return false
}

// inertNegatedGuards is inert_negated_guards(fence): negated-grep guards that cannot fail their fence.
func inertNegatedGuards(fence string) []string {
	if !errexit(fence) {
		return nil
	}
	segs := nonEmpty(splitInertRe.Split(fence, -1))
	if len(segs) == 0 {
		return nil
	}
	var out []string
	for _, s := range segs[:len(segs)-1] {
		if negatedGrep(s) {
			out = append(out, s)
		}
	}
	return out
}

// splitShell is _split_shell: split on the separator at shell top level.
func splitShell(segment, sep string) []string {
	var parts []string
	var cur strings.Builder
	var quote byte
	depth := 0
	for i := 0; i < len(segment); {
		c := segment[i]
		if quote != 0 {
			cur.WriteByte(c)
			if c == '\\' && quote == '"' && i+1 < len(segment) {
				cur.WriteByte(segment[i+1])
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if c == '\\' && i+1 < len(segment) {
			cur.WriteByte(c)
			cur.WriteByte(segment[i+1])
			i += 2
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			i++
			continue
		}
		if c == '`' {
			if depth != 0 {
				depth = 0
			} else {
				depth = 1
			}
			cur.WriteByte(c)
			i++
			continue
		}
		if strings.HasPrefix(segment[i:], "$(") {
			depth++
			cur.WriteString("$(")
			i += 2
			continue
		}
		if c == ')' && depth != 0 {
			depth--
			cur.WriteByte(c)
			i++
			continue
		}
		if depth == 0 && strings.HasPrefix(segment[i:], sep) {
			if sep == "|" && strings.HasPrefix(segment[i:], "||") {
				cur.WriteString("||")
				i += 2
				continue
			}
			parts = append(parts, cur.String())
			cur.Reset()
			i += len(sep)
			continue
		}
		cur.WriteByte(c)
		i++
	}
	parts = append(parts, cur.String())
	return nonEmpty(parts)
}

func pipelineStages(segment string) []string { return splitShell(segment, "|") }
func orAlternatives(segment string) []string { return splitShell(segment, "||") }

// statusCarriers is status_carriers(segment, pipefail): the parts of one command whose failure can fail the fence.
func statusCarriers(segment string, pipefail bool) []string {
	alts := orAlternatives(segment)
	carriersOf := func(alt string) []string {
		stages := pipelineStages(alt)
		if pipefail || len(stages) == 0 {
			return stages
		}
		return stages[len(stages)-1:]
	}
	if len(alts) == 0 {
		return nil
	}
	for _, a := range alts[:len(alts)-1] {
		if alwaysSucceeds.MatchString(a) {
			return nil
		}
	}
	if len(alts) > 1 && alwaysFailsRe.MatchString(alts[len(alts)-1]) {
		var out []string
		for _, a := range alts[:len(alts)-1] {
			out = append(out, carriersOf(a)...)
		}
		return out
	}
	return carriersOf(alts[len(alts)-1])
}

// unaccountedSegments is unaccounted_segments(fence): segments whose command this gate cannot classify.
func unaccountedSegments(fence string) []string {
	var out []string
segments:
	for _, seg := range nonEmpty(splitSegRe.Split(fence, -1)) {
		accounted := true
		for _, alt := range orAlternatives(seg) {
			for _, stage := range pipelineStages(alt) {
				ok := fenceSetup(stage) || notFollowed(assertsNothing, stage) ||
					(!optedOut(stage) && (notFollowed(emptyFailsRe, stage) || notFollowed(emptyPassesRe, stage))) ||
					((positiveCheck(stage) || negatedGrep(stage)) && !functionDefRe.MatchString(stage))
				accounted = accounted && ok
			}
		}
		if accounted {
			continue segments
		}
		out = append(out, seg)
	}
	return out
}

// vacuityChecks is vacuity_checks(fence): segments that can fail the fence when the run scored nothing.
func vacuityChecks(fence string) []string {
	segs := nonEmpty(splitSegRe.Split(fence, -1))
	pipefail := false
	for _, loc := range pipefailRe.FindAllStringIndex(fence, -1) {
		pipefail = pipefail || !wordAt(fence, loc[1])
	}
	isCheck := func(seg string) bool {
		for _, stage := range statusCarriers(seg, pipefail) {
			if positiveCheck(stage) && !negatedGrep(stage) && !functionDefRe.MatchString(stage) {
				return true
			}
			if notFollowed(emptyFailsRe, stage) && !optedOut(stage) {
				return true
			}
		}
		return false
	}
	var checks []string
	for _, s := range segs {
		if isCheck(s) {
			checks = append(checks, s)
		}
	}
	if len(segs) > 0 && negatedGrep(segs[len(segs)-1]) {
		checks = append(checks, segs[len(segs)-1])
	}
	return checks
}

// uncollectedBackgroundJobs is uncollected_background_jobs(fence): the bare `wait` spelling, or "".
func uncollectedBackgroundJobs(fence string) string {
	background := false
	for i := 0; i < len(fence); i++ {
		if fence[i] != '&' || i > 0 && (fence[i-1] == '&' || fence[i-1] == '>') {
			continue
		}
		if i+1 < len(fence) && (fence[i+1] == '&' || fence[i+1] == '>') {
			continue
		}
		if i+1 == len(fence) || fence[i+1] == ';' {
			background = true
			break
		}
		for _, r := range fence[i+1:] {
			background = textx.IsSpace(r)
			break
		}
		if background {
			break
		}
	}
	if !background {
		return ""
	}
	collected, bare := false, false
	for i := 0; i+4 <= len(fence); i++ {
		if fence[i:i+4] != "wait" || wordBefore(fence, i) {
			continue
		}
		rest := fence[i+4:]
		j := 0
		for j < len(rest) {
			r, n := firstRune(rest[j:])
			if !textx.IsSpace(r) {
				break
			}
			j += n
		}
		k := j
		if k < len(rest) && (rest[k] == '"' || rest[k] == '\'') {
			k++
		}
		dollar := k < len(rest) && rest[k] == '$'
		if j > 0 && dollar {
			collected = true
		}
		if !wordAt(fence, i+4) && !dollar {
			bare = true
		}
	}
	if collected || !bare {
		return ""
	}
	return "wait"
}

func firstRune(s string) (rune, int) {
	for i, r := range s {
		_ = i
		return r, len(string(r))
	}
	return 0, 0
}
