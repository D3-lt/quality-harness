package gates

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"adrlint/textx"
)

// RE2's \b treats non-ASCII letters as punctuation. A word in a record may
// contain Unicode letters and numbers on either side of an English phrase.
const (
	wordStart = `(?:^|[^\pL\pN_])`
	wordEnd   = `(?:$|[^\pL\pN_])`
	wordChar  = `[\pL\pN_]`
)

func phrase(pattern string) *regexp.Regexp {
	return regexp.MustCompile("(?i)" + wordStart + "(" + pattern + ")" + wordEnd)
}

var (
	observable = regexp.MustCompile("(?i)" +
		wordStart + `\p{Nd}+(?:[.,]\p{Nd}+)?` + sp + `*(?:%|ms|[shx]` + wordEnd + `|sec|min|hours?|days?|weeks?|months?|[kmg]i?b|req|rps|qps|times)|` +
		wordStart + `(?:\p{Nd}{4}-\p{Nd}{2}-\p{Nd}{2}|v?\p{Nd}+\.\p{Nd}+(?:\.\p{Nd}+)?|[A-Z][A-Z0-9]+-\p{Nd}+|` +
		`(?:RFC|CVE|ISO|IETF)[- ]?\p{Nd}+|[0-9a-f]{7,40}|` +
		`(?:measured|observed|reproduced|benchmark|profil|incident|postmortem|logged|traced|reported)` + wordChar + `*|` +
		`logs?|stack|traceback|output|metrics?|dashboard|ticket|issue)` + wordEnd + `|(?:^|` + sp + `)#\p{Nd}+` + wordEnd +
		"|`[^`]*[-./_ ][^`]*`|https?://")
	rejection = phrase(`because|since|rejected|discarded|ruled out|dismissed|cannot|can't|does not|doesn't|` +
		`would (?:require|mean|break|cost)|trade-?off|drawback|downside|not chosen|no longer`)
	too         = regexp.MustCompile("(?i)" + wordStart + "too " + wordChar)
	clause      = regexp.MustCompile("[—–:;]|(?:^|" + sp + ")-" + sp + "|," + sp)
	comparative = phrase("faster|slower|cheaper|costlier|safer|simpler|better|worse|more reliable|less reliable|more efficient|higher throughput|lower latency")
	hedge       = phrase("might|maybe|perhaps|possibly|probably|we could|could potentially|may want to|should probably")
	commitment  = phrase("we will|we are|will use|will adopt|will replace|adopt|migrate|standardi[sz]e|adopts|chooses")
	imperative  = regexp.MustCompile("(?i)" + wordStart + "(?:use|replace) " + wordChar)
	// ADR-XXX is a placeholder for a number, not an authoring marker.
	unresolved = regexp.MustCompile(`(?:^|[^-\pL\pN_])(TODO|TBD|FIXME|XXX|\?\?\?)(?:$|[^-\pL\pN_])`)
	cost       = phrase("costs?|price|slower|risks?|loses?|loss|drawback|downsides?|regress" + wordChar +
		"*|fails?|failing|failure|breaks?|degrade" + wordChar + "*|harder|complex|complexity|burden|maintenance|extra|additional|requires?|" +
		"coupling|lock-?in|trade-?off|no longer|gives? up|one more|another" + sp + "+" + wordChar + "+ to (?:run|operate)|" +
		"negative|bad, because|cons|must be|more (?:work|complex|expensive)|increase[sd]? (?:the )?(?:complexity|latency|cost)")
	nextHeading  = regexp.MustCompile("(?m)^#{1,6}" + sp + "+" + nonSpace)
	fencedCode   = regexp.MustCompile("(?s)" + fence + ".*?" + fence)
	bullet       = regexp.MustCompile(`^` + sp + `*(?:[-*]|` + digit + `+\.)` + sp + "+" + nonSpace)
	continuation = regexp.MustCompile("^" + sp + "+" + nonSpace)
)

func prose(body string) string { return fencedCode.ReplaceAllString(body, " ") }

// The advisory rubric accepts headings at any level, unlike the ADR schema.
func judgeSection(text, heading string) string {
	h := regexp.MustCompile("(?mi)^#{1,6}" + sp + "+" + regexp.QuoteMeta(heading) + sp + "*$")
	index := h.FindStringIndex(text)
	if index == nil {
		return ""
	}
	rest := text[index[1]:]
	if end := nextHeading.FindStringIndex(rest); end != nil {
		rest = rest[:end[0]]
	}
	return prose(rest)
}

func alternatives(body string) []string {
	var entries []string
	active := false
	for _, line := range strings.Split(body, "\n") {
		switch {
		case bullet.MatchString(line):
			entries = append(entries, strings.Trim(line, " -*\t"))
			active = true
		case active && continuation.MatchString(line):
			entries[len(entries)-1] += " " + strip(line)
		default:
			active = false
		}
	}
	if len(entries) == 0 && strip(body) != "" {
		return []string{strip(body)}
	}
	return entries
}

func judgeProse(text string) (issues, unjudged []string) {
	section := func(rule, heading, purpose string) string {
		body := judgeSection(text, heading)
		if strip(body) == "" {
			unjudged = append(unjudged, fmt.Sprintf("UNJUDGED %s: no %s section to check for %s", rule, heading, purpose))
		}
		return body
	}
	context := section("E1", "Context", "observable evidence")
	options := section("E2", "Alternatives Considered", "rejections")
	decision := section("C1", "Decision", "a commitment")
	consequences := section("C3", "Consequences", "a stated cost")

	if strip(context) != "" && !observable.MatchString(context) {
		issues = append(issues, "evidence E1: Context cites nothing a reader could check — no measurement, date, path, command, or source. Name what was observed, not what is believed.")
	}
	for _, entry := range alternatives(options) {
		if rejection.MatchString(entry) || too.MatchString(entry) {
			continue
		}
		parts := clause.Split(entry, 2)
		if len(parts) == 2 && len(strings.FieldsFunc(parts[1], textx.IsSpace)) >= 3 {
			continue
		}
		head := entry
		if i := strings.IndexAny(entry, "—–:;.,"); i >= 0 {
			head = entry[:i]
		}
		head = strip(head)
		if textx.Len(head) > 60 {
			head = textx.Slice(head, 0, 60) + "…"
		}
		issues = append(issues, "evidence E2: Alternative '"+head+"' gives no reason it was not chosen; an alternative without a rejection is a list item, not a choice.")
	}
	for _, body := range []string{decision, context} {
		if claim := comparative.FindStringSubmatch(body); claim != nil && !observable.MatchString(body) {
			issues = append(issues, "evidence E3: '"+claim[1]+"' is claimed with no measurement or named source in the same section. A date elsewhere in the record is not evidence that one option beats another.")
			break
		}
	}
	if hedge.MatchString(decision) && !(commitment.MatchString(decision) || imperative.MatchString(decision)) {
		issues = append(issues, "clarity C1: The Decision hedges without committing — a reader cannot tell what will actually be done.")
	}
	if marker := unresolved.FindStringSubmatch(prose(text)); marker != nil {
		issues = append(issues, "clarity C2: '"+marker[1]+"' is still in the record; it is not finished.")
	}
	if strip(consequences) != "" && !cost.MatchString(consequences) {
		issues = append(issues, "clarity C3: Consequences state no cost. A decision with only upside had no trade-off, which means the alternatives were not real.")
	}
	return issues, unjudged
}

func (g gate) judge(path string) int {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Fprintln(g.stderr, "record not found:", path)
		return g.exit(2, ciCouldNotRun)
	}
	text, err := readText(path)
	if err != nil {
		return g.cannotRun(path, err)
	}
	issues, unjudged := judgeProse(text)
	headline := ""
	if len(issues) == 0 {
		headline = " — evidence and clarity rules all pass"
		if len(unjudged) > 0 {
			headline = fmt.Sprintf(" — evidence and clarity rules pass; %d rule(s) had nothing to judge", len(unjudged))
		}
	}
	fmt.Fprintf(g.out, "[JUDGE] %s%s · %s\n", shown(path), headline, g.identity())
	for _, note := range append(issues, unjudged...) {
		fmt.Fprintln(g.out, "  "+note)
	}
	if len(issues) > 0 {
		fmt.Fprintln(g.out, "  Nothing is blocked — these are the two axes a schema cannot check. Fix what is real, or say in the record why it stands. `adr-judge --rubric` prints the questions for a closer read.")
	}
	return 0
}
