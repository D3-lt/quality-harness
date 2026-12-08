package testlookup

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"adrlint/textx"
)

// The test readers of plugin/bin/adr-lint (5066-5610): test_body, code_only, the JavaScript title/body/can-fail
// readers and FAIL_CALLS. Offsets are byte offsets.

var failCalls = regexp.MustCompile(`(?i)\bt\.(?:Error|Errorf|Fatal|Fatalf|FailNow|Fail)\b|\b(?:assert|require|expect)\b|\bself\.assert|\bassert` + sc + `|\$this->assert|\bassertThat\b|->assert` + wc + `*` + sc + `*\(|\bassert` + wc + `*` + sc + `*\(|\b(?:` + wc + `+_)?assert` + wc + `*!` + sc + `*[(\[{]|\b(?:pytest|pytest_asyncio)\.(?:raises|warns|deprecated_call)\b|\bassertRaises` + wc + `*\b|\bassertWarns` + wc + `*\b|\braises` + sc + `*\(` + sc + `*[A-Z]`)

// HasFailCall is FAIL_CALLS.search(text) is not None.
func HasFailCall(text string) bool { return failCalls.MatchString(text) }

var reCommentedOut = regexp.MustCompile(`^` + sc + `*(?://|#|\*|--)`)
var reRubyEnd = regexp.MustCompile(`(?m)^` + sc + `*end` + sc + `*$`)

// commentedOut is commented_out(text, index).
func commentedOut(text string, index int) bool {
	start := strings.LastIndex(text[:index], "\n") + 1
	return reCommentedOut.MatchString(text[start:index])
}

var (
	reCOTriDQ = regexp.MustCompile(`(?s)""".*?"""`)
	reCOTriSQ = regexp.MustCompile(`(?s)'''.*?'''`)
	reCOHash  = regexp.MustCompile(`(?m)#.*$`)
	reCODQ    = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`)
	reCOSQ    = regexp.MustCompile(`'(?:[^'\\\n]|\\.)*'`)
	reRustLt  = regexp.MustCompile(`'((?:r#)?[A-Za-z_]` + wc + `*)`)
)

// CodeOnly is code_only(text, python, swift, rust): comments and string literals dropped.
func (m *Memo) CodeOnly(text string, python, swift, rust bool) string {
	if rust {
		masked := []byte(m.MaskLockNoncode(text, MaskOpts{RustRaw: true}))
		for _, m := range reRustLt.FindAllStringSubmatchIndex(text, -1) {
			if masked[m[0]] == ' ' {
				for k := m[2]; k < m[3]; k++ {
					masked[k] = ' '
				}
			}
		}
		return string(masked)
	}
	if python {
		text = reCOTriDQ.ReplaceAllString(text, `""`)
		text = reCOTriSQ.ReplaceAllString(text, `''`)
		text = reCOHash.ReplaceAllString(text, " ")
		text = reCODQ.ReplaceAllString(text, `""`)
		text = reCOSQ.ReplaceAllString(text, `''`)
		return text
	}
	return ScanCodeOnly(ScanIn{Text: text, HashComments: true, Swift: swift}).Text
}

func isBoundary(s string, i int) bool { // \b at byte i
	before, after := false, false
	if i > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:i])
		before = isWordRune(r)
	}
	if i < len(s) {
		r, _ := utf8.DecodeRuneInString(s[i:])
		after = isWordRune(r)
	}
	return before != after
}

// TestBodyIn selects the language test_body reads.
type TestBodyIn struct {
	Text, Name               string
	Python, PHP, Swift, Rust bool
}

// TestBody is test_body: the source of the named test function, best-effort; OK false for None.
func (m *Memo) TestBody(in TestBodyIn) BodyOut {
	text, name := in.Text, in.Name
	if in.Python {
		py := PythonFunctions(PyIn{Text: text})
		if py.Parsed {
			if sp, ok := py.Bodies[name]; ok {
				return BodyOut{textx.Slice(text, sp.Start, sp.End), true}
			}
			return BodyOut{}
		}
		lines := pySplitLines(text, true)
		pat := m.Regexp(`^(` + sc + `*)(?:async` + sc + `+)?def` + sc + `+` + regexp.QuoteMeta(name) + sc + `*\(`)
		for i, line := range lines {
			m := pat.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			indent := utf8.RuneCountInString(m[1])
			out := []string{line}
			depth := strings.Count(line, "(") - strings.Count(line, ")")
			j := i + 1
			for depth > 0 && j < len(lines) {
				out = append(out, lines[j])
				depth += strings.Count(lines[j], "(") - strings.Count(lines[j], ")")
				j++
			}
			for _, nxt := range lines[j:] {
				if pyStrip(nxt) != "" && utf8.RuneCountInString(nxt)-utf8.RuneCountInString(strings.TrimLeftFunc(nxt, pyIsSpace)) <= indent {
					break
				}
				out = append(out, nxt)
			}
			return BodyOut{strings.Join(out, ""), true}
		}
		return BodyOut{}
	}
	stripped := m.CodeOnly(text, false, in.Swift, in.Rust)
	if last, _ := utf8.DecodeLastRuneInString(name); isWordRune(last) {
		re := m.Regexp(`(?s)` + regexp.QuoteMeta(name) + sc + `*\([^)]*\)[^{;]*?\{`)
		if ms := scanAll(re, stripped, func(s int) bool { return isBoundary(stripped, s) }); len(ms) > 0 {
			m := ms[0]
			i := m[1] - 1
			depth := 0
			for j := i; j < len(stripped); j++ {
				if stripped[j] == '{' {
					depth++
				} else if stripped[j] == '}' {
					depth--
					if depth == 0 {
						return BodyOut{stripped[i : j+1], true}
					}
				}
			}
			return BodyOut{stripped[i:], true}
		}
	}
	// A BDD test is named by a string.
	var best []int
	for _, q := range []string{`'`, `"`, "`"} {
		re := m.Regexp(`(?:(?:it|test|describe|context|specify|scenario)` + sc + `*\(|t\.Run` + sc + `*\()` + sc + `*` + regexp.QuoteMeta(q+name+q) + sc + `*,`)
		if ms := scanAll(re, text, wordStart(text)); len(ms) > 0 && (best == nil || ms[0][0] < best[0]) {
			best = ms[0]
		}
	}
	if best != nil && !commentedOut(text, best[0]) {
		if b := m.BddCallbackBody(BddIn{Text: text, After: best[1], PHP: in.PHP, JS: true, Options: true}); b.OK {
			return b
		}
	}
	for _, q := range []string{`'`, `"`} {
		re := m.Regexp(`(?:it|specify|scenario|context|describe)` + sc + `+` + regexp.QuoteMeta(q+name+q) + sc + `+do`)
		for _, m := range scanAll(re, text, wordStart(text)) {
			if end := m[1]; end < len(text) {
				if r, _ := utf8.DecodeRuneInString(text[end:]); isWordRune(r) {
					continue
				}
			}
			if commentedOut(text, m[0]) {
				break
			}
			tail := text[m[1]:]
			stop := reRubyEnd.FindStringIndex(tail)
			if stop != nil {
				return BodyOut{tail[:stop[1]], true}
			}
			return BodyOut{tail, true}
		}
	}
	// last resort: a definition line holding the name after a definition keyword
	pos := 0
	for _, line := range strings.SplitAfter(stripped, "\n") {
		body := strings.TrimSuffix(line, "\n")
		if end := lastResortEnd(body, name); end >= 0 {
			start := pos + end
			rest := stripped[start:]
			if nx := reLastNext.FindStringIndex(rest); nx != nil {
				return BodyOut{rest[:nx[0]], true}
			}
			return BodyOut{rest, true}
		}
		pos += len(line)
	}
	return BodyOut{}
}

var reLastNext = regexp.MustCompile(`(?m)^(?:def |func |fn |class |    def )`)

var lastKeywords = setOf("def", "func", "fn", "class", "sub", "method", "proc")

// lastResortEnd: end offset of `[^\n]*\b(def|func|…)\b[^\n]*\bNAME\b` in one line, or -1.
func lastResortEnd(line, name string) int {
	kwEnd := -1
	for i := 0; i < len(line); {
		r, sz := utf8.DecodeRuneInString(line[i:])
		if !isWordRune(r) {
			i += sz
			continue
		}
		j := i
		for j < len(line) {
			r, sz := utf8.DecodeRuneInString(line[j:])
			if !isWordRune(r) {
				break
			}
			j += sz
		}
		if lastKeywords[line[i:j]] {
			kwEnd = j
			break
		}
		i = j
	}
	if kwEnd < 0 {
		return -1
	}
	best := -1
	for from := kwEnd; from <= len(line); {
		k := strings.Index(line[from:], name)
		if k < 0 {
			break
		}
		s := from + k
		if isBoundary(line, s) && isBoundary(line, s+len(name)) {
			best = s + len(name)
		}
		from = s + 1
	}
	return best
}

// ---- JavaScript family ----

var reJSLookupHead = regexp.MustCompile(`(?:(?:it|test|describe|context|specify|scenario)(?:\.` + wc + `+)*|t\.Run)` + sc + `*\(`)

// JSLookupOut is js_test_lookup's answer.
type JSLookupOut struct {
	Status string // found, missing, unproven
	After  int
	Masked string
}

// jsLookupHeads memoises the heads of a text: they depend on the text only, and a record asks the same file once
// per test name (perf.md change 1). The cached slices are never written.
func (m *Memo) jsLookupHeads(text string) [][]int {
	build := func() [][]int { return scanAll(reJSLookupHead, text, wordStart(text)) }
	if m == nil {
		return build()
	}
	return m.heads.get(text, build)
}

// JSTestLookup is js_test_lookup(text, name, suffix).
func (m *Memo) JSTestLookup(text, name, suffix string) JSLookupOut {
	rd := m.JSReading(text, suffix)
	n := len(text)
	skip := func(i int) int {
		for i < n && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '\r' || rd.Kinds[i] == 2) {
			i++
		}
		return i
	}
	for _, head := range m.jsLookupHeads(text) {
		if rd.Kinds[head[0]] != 0 {
			continue
		}
		i := skip(head[1])
		p, ok := parseBddString(text, i, false)
		if !ok || p.interpolated || p.name != name {
			continue
		}
		j := skip(p.end)
		if j < n && text[j] == ',' {
			return JSLookupOut{"found", j + 1, rd.Masked}
		}
	}
	if rd.Complete {
		return JSLookupOut{"missing", 0, rd.Masked}
	}
	return JSLookupOut{"unproven", 0, rd.Masked}
}

var reJSTitleHead = regexp.MustCompile(`(?:it|test|describe|context|specify|scenario)(?:\.` + wc + `+)*` + sc + `*\(` + sc + `*`)

// JSTitleExists is js_title_exists(source, name, suffix): found, missing or unproven.
func (m *Memo) JSTitleExists(source, name, suffix string) string {
	if IsJSFamily(suffix) {
		return m.JSTestLookup(source, name, suffix).Status
	}
	for _, m := range scanAll(reJSTitleHead, source, wordStart(source)) {
		i := m[1]
		if i >= len(source) || (source[i] != '\'' && source[i] != '"' && source[i] != '`') {
			continue
		}
		q := source[i]
		j := i + 1
		closed := false
		for j < len(source) {
			if source[j] == '\\' {
				if j+1 >= len(source) {
					break
				}
				_, sz := utf8.DecodeRuneInString(source[j+1:])
				j += 1 + sz
				continue
			}
			if source[j] == q {
				closed = true
				break
			}
			j++
		}
		if !closed {
			continue
		}
		if unescapeTitle(source[i+1:j]) == name {
			return "found"
		}
	}
	return "missing"
}

// unescapeTitle is re.sub(r"\\(.)", r"\1", s): a backslash and the next character (not a newline) become the character.
func unescapeTitle(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] != '\n' {
			_, sz := utf8.DecodeRuneInString(s[i+1:])
			b.WriteString(s[i+1 : i+1+sz])
			i += 1 + sz
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// JSTestBody is js_test_body: status and the body bounded on the raw text.
func (m *Memo) JSTestBody(text, name, suffix string) (string, string) {
	l := m.JSTestLookup(text, name, suffix)
	if l.Status != "found" {
		return l.Status, ""
	}
	b := m.BddCallbackBody(BddIn{Text: text, After: l.After, Masked: l.Masked, HasMasked: true, Options: true, JS: true})
	if b.OK {
		return "found", b.Body
	}
	return "unproven", ""
}

// JSCodeBody is js_code_body: the body taken from the whole file's code view.
func (m *Memo) JSCodeBody(text, name, suffix string) (status, body, masked string) {
	l := m.JSTestLookup(text, name, suffix)
	if l.Status != "found" {
		return l.Status, "", l.Masked
	}
	b := m.BddCallbackBody(BddIn{Text: l.Masked, After: l.After, Masked: l.Masked, HasMasked: true, Options: true, JS: true})
	if b.OK {
		return "found", b.Body, l.Masked
	}
	return "unproven", "", l.Masked
}

var reCallee = regexp.MustCompile(`\b([a-z_]` + wc + `{2,})` + sc + `*\(`)

// CalleeNames is sorted(set(re.findall(r"\b([a-z_]\w{2,})\s*\(", body))) when sorted, else first-seen unique order.
func CalleeNames(body string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range scanAll(reCallee, body, wordStart(body)) {
		name := body[m[2]:m[3]]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// JSHelperHeads is js_helper_heads: start offsets of the same-file definitions of name in the code view.
func (m *Memo) JSHelperHeads(masked, name string) []int {
	q := regexp.QuoteMeta(name)
	re := m.Regexp(`function` + sc + `*\*?` + sc + `*` + q + sc + `*\(|(?:const|let|var)` + sc + `+` + q + sc + `*=` + sc + `*(?:async` + sc + `+)?(?:function\b|\([^()]*\)` + sc + `*=>|[A-Za-z_$][\w$]*` + sc + `*=>)`)
	var out []int
	for _, m := range scanAll(re, masked, wordStart(masked)) {
		out = append(out, m[0])
	}
	return out
}

// JSBodyCanFail is js_body_can_fail: status and whether a failure call is reachable.
func (m *Memo) JSBodyCanFail(text, name, suffix string) (string, bool) {
	status, body, masked := m.JSCodeBody(text, name, suffix)
	if status != "found" {
		return status, false
	}
	if HasFailCall(body) {
		return "found", true
	}
	callees := CalleeNames(body)
	sort.Strings(callees)
	for _, callee := range callees {
		for _, head := range m.JSHelperHeads(masked, callee) {
			h := m.BddCallbackBody(BddIn{Text: masked, After: head, Masked: masked, HasMasked: true, Options: true, JS: true})
			if h.OK && h.Body != "" && HasFailCall(h.Body) {
				return "found", true
			}
		}
	}
	return "found", false
}

var reCalled = regexp.MustCompile(`([A-Za-z_]` + wc + `*)` + sc + `*\(`)

// CalledNames is re.findall(r"\b([A-Za-z_]\w*)\s*\(", body).
func CalledNames(body string) []string {
	var out []string
	for _, m := range scanAll(reCalled, body, wordStart(body)) {
		out = append(out, body[m[2]:m[3]])
	}
	return out
}
