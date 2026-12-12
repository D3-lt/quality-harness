package testlookup

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"adrlint/textx"
)

// Test names, test bodies and body digests of record.py (1620-1890, 3386-3545), over byte offsets.

// ExtractIn selects the language the names are read in; Hasher 0 means 1.
type ExtractIn struct {
	Text                                string
	Python, Go, PHP, Rust, Shell, Swift bool
	Hasher                              int
	TS, JSX                             bool
}

type ExtractOut struct {
	Names []string
	// Handled is false when no language flag this package knows was set (JavaScript-family reading is Handled too).
	Handled bool
}

func (in ExtractIn) hasher() int {
	if in.Hasher == 0 {
		return 1
	}
	return in.Hasher
}

// Locks ask for every test in a file. Parse declarations once per source,
// preserving the precedence of functions, methods, then subtests.
type goDeclaration struct {
	after   int
	subtest bool
}
type goFile struct {
	names  []string
	byName map[string]goDeclaration
}

func (m *Memo) goFile(text string) goFile {
	build := func() goFile {
		in := GoMatchesIn{Text: text}
		f := goFile{names: []string{}, byName: map[string]goDeclaration{}}
		add := func(matches GoMatchesOut, subtest bool) {
			for _, v := range matches.Matches {
				if _, seen := f.byName[v.Name]; !seen {
					f.names = append(f.names, v.Name)
					f.byName[v.Name] = goDeclaration{after: v.AfterByte, subtest: subtest}
				}
			}
		}
		add(GoFuncTests(in), false)
		add(GoMethodTests(in), false)
		add(GoTRuns(in), true)
		return f
	}
	if m == nil {
		return build()
	}
	return m.goFiles.get(text, build)
}

func (m *Memo) pythonFile(text string) PyOut {
	parse := func() PyOut { return PythonFunctions(PyIn{Text: text}) }
	if m == nil {
		return parse()
	}
	return m.pyFiles.get(text, parse)
}

// ExtractTestNames is extract_test_names.
func (m *Memo) ExtractTestNames(in ExtractIn) ExtractOut {
	text := in.Text
	switch {
	case in.Python:
		return ExtractOut{Names: slices.Clone(m.pythonFile(text).Names), Handled: true}
	case in.Go:
		return ExtractOut{Names: slices.Clone(m.goFile(text).names), Handled: true}
	case in.Rust:
		return ExtractOut{Names: afterNames(m.iterRustTests(text)), Handled: true}
	case in.Swift:
		return ExtractOut{Names: afterNames(m.iterSwiftTests(text)), Handled: true}
	case in.Shell:
		return ExtractOut{Names: afterNames(m.iterShTests(text)), Handled: true}
	}
	names, seen := []string{}, map[string]bool{}
	if in.PHP {
		for _, f := range m.iterPHPTests(text) {
			if !seen[f.name] {
				seen[f.name] = true
				names = append(names, f.name)
			}
		}
	}
	var inCode func(int) bool
	if in.hasher() >= 2 && !in.PHP {
		inCode = m.LexJS(text, in.TS, in.JSX).InCode
	}
	for _, name := range iterBddNames(text, in.PHP, inCode) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return ExtractOut{Names: names, Handled: true}
}

func afterNames(l []namedAfter) []string {
	out := []string{}
	for _, f := range l {
		out = append(out, f.name)
	}
	return out
}

// BodyIn is extract_test_body's input.
type BodyIn struct {
	Text, Name                          string
	Python, Go, PHP, Rust, Shell, Swift bool
	BeforeRegexMasking, OptionsAsBody   bool
	Hasher                              int
	TS, JSX                             bool
}

type BodyOut struct {
	Body string
	OK   bool
}

// ExtractTestBody is extract_test_body: best-effort body of Name, OK=false for None.
func (m *Memo) ExtractTestBody(in BodyIn) BodyOut {
	text, name := in.Text, in.Name
	hasher := in.Hasher
	if hasher == 0 {
		hasher = 1
	}
	res := func(s string, ok bool) BodyOut { return BodyOut{s, ok} }
	switch {
	case in.Python:
		py := m.pythonFile(text)
		if sp, ok := py.Bodies[name]; ok {
			return res(textx.Slice(text, sp.Start, sp.End), true)
		}
		return BodyOut{}
	case in.Go:
		decl, ok := m.goFile(text).byName[name]
		if !ok {
			return BodyOut{}
		}
		masked := m.MaskLockNoncode(text, MaskOpts{Go: true})
		if decl.subtest {
			return res(spanFromFirstBrace(text, masked, decl.after))
		}
		return res(spanFromParen(text, masked, decl.after))
	case in.Rust:
		masked := m.MaskLockNoncode(text, MaskOpts{RustRaw: true})
		for _, f := range m.iterRustTests(text) {
			if f.name == name {
				return res(spanFromParen(text, masked, f.after))
			}
		}
		return BodyOut{}
	case in.Swift:
		if swiftAmbiguousSlash(text) {
			return BodyOut{}
		}
		masked := m.MaskLockNoncode(text, MaskOpts{Swift: true})
		var spans []string
		bad := false
		for _, f := range m.iterSwiftTests(text) {
			if f.name == name {
				s, ok := spanFromParen(text, masked, f.after)
				bad = bad || !ok
				spans = append(spans, s)
			}
		}
		re := m.Regexp("func" + sc + "+`?" + regexp.QuoteMeta(name) + "`?" + sc + "*[<(]")
		declared := len(scanAll(re, masked, wordStart(masked)))
		if len(spans) == 0 || len(spans) != declared || bad {
			return BodyOut{}
		}
		return res(strings.Join(spans, "\n"), true)
	case in.Shell:
		masked := m.MaskLockNoncode(text, MaskOpts{HashComments: true, ShellHeredocs: true})
		for _, f := range m.iterShTests(text) {
			if f.name != name {
				continue
			}
			end := matchingJSBrace(masked, f.after)
			if end < 0 {
				return BodyOut{}
			}
			return res(text[f.after:end+1], true)
		}
		return BodyOut{}
	case in.PHP:
		masked := m.MaskLockNoncode(text, MaskOpts{HashComments: true, Heredocs: true})
		for _, f := range m.iterPHPTests(text) {
			if f.name == name {
				return res(spanFromParen(text, masked, f.after))
			}
		}
	}
	if hasher >= 2 && !in.PHP {
		l := m.LexJS(text, in.TS, in.JSX)
		for _, c := range iterBddCalls(text, false, l.InCode) {
			if c.name == name {
				return res(m.bddCallbackBody(BddIn{Text: text, After: c.after, Masked: l.Masked, HasMasked: true, Options: true, JS: true}))
			}
		}
		return BodyOut{}
	}
	for _, c := range iterBddCalls(text, in.PHP, nil) {
		if c.name == name {
			return res(m.bddCallbackBody(BddIn{Text: text, After: c.after, PHP: in.PHP, JS: !in.BeforeRegexMasking, Options: !(in.BeforeRegexMasking || in.OptionsAsBody)}))
		}
	}
	return BodyOut{}
}

// BddIn is bdd_callback_body's input. Masked is the code view (HasMasked), else it is taken from Text.
type BddIn struct {
	Text      string
	After     int
	PHP       bool
	JS        bool
	Options   bool
	Masked    string
	HasMasked bool
}

// BddCallbackBody is bdd_callback_body.
func (m *Memo) BddCallbackBody(in BddIn) BodyOut {
	s, ok := m.bddCallbackBody(in)
	return BodyOut{s, ok}
}

func (m *Memo) bddCallbackBody(in BddIn) (string, bool) {
	text, masked := in.Text, in.Masked
	if !in.HasMasked {
		masked = m.MaskLockNoncode(text, MaskOpts{HashComments: in.PHP, Heredocs: in.PHP, JS: in.JS && !in.PHP})
	}
	n := len(masked)
	depth, i, brace := 0, in.After, -1
	for i < n && brace < 0 {
		c := masked[i]
		switch {
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				return "", false
			}
			depth--
		case depth == 0 && c == '{':
			back := i - 1
			for back >= 0 {
				r, sz := utf8.DecodeLastRuneInString(masked[:back+1])
				if !pyIsSpace(r) {
					break
				}
				back -= sz
			}
			if in.Options && back >= 0 && (masked[back] == ',' || masked[back] == ':') {
				end := matchingJSBrace(masked, i)
				if end < 0 {
					return "", false
				}
				i = end + 1
				continue
			}
			brace = i
		case depth == 0 && strings.HasPrefix(masked[i:], "=>"):
			i += 2
			for i < n && isASCIISpaceNL(masked[i]) {
				i++
			}
			if i < n && masked[i] == '{' {
				brace = i
			} else {
				close := closingParen(masked, i)
				if close < 0 {
					return "", false
				}
				if strings.Contains(masked[i:close], "/") {
					return "", false
				}
				return pyStrip(text[i:close]), true
			}
			continue
		}
		i++
	}
	if brace < 0 {
		return "", false
	}
	end := matchingJSBrace(masked, brace)
	if end < 0 {
		return "", false
	}
	return text[brace : end+1], true
}

// ---- digest ----

func quotedSpanEnd(text string, i int, python, goLang bool) int {
	if i >= len(text) {
		return -1
	}
	quote := text[i]
	if quote != '\'' && quote != '"' && quote != '`' || python && quote == '`' {
		return -1
	}
	j, n := i+1, len(text)
	for j < n {
		if text[j] == '\\' && j+1 < n && !(goLang && quote == '`') {
			j += 2
			continue
		}
		if text[j] == quote {
			return j + 1
		}
		if text[j] == '\n' && quote != '`' {
			return -1
		}
		j++
	}
	return n
}

func (m *Memo) codeNormalize(text string, python, php, shell, rust, goLang bool) string {
	var out []string
	n, start := len(text), 0
	for i := 0; i < n; {
		if rust {
			if hashes, rawEnd, ok := rawStringAt(text, i); ok {
				closer := `"` + hashes
				end := n
				if f := strings.Index(text[rawEnd:], closer); f >= 0 {
					end = rawEnd + f + len(closer)
				}
				out = append(out, collapse(text[start:i]), text[i:end])
				i, start = end, end
				continue
			}
		}
		if headEnd, payload, end, ok := m.heredocSpan(text, i, php, shell); ok {
			out = append(out, collapse(text[start:headEnd]), collapse(text[headEnd:payload]), text[payload:end])
			i, start = end, end
			continue
		}
		if !(python || php || shell || rust || goLang) {
			if e := jsRegexSpanEnd(text, i); e >= 0 {
				out = append(out, collapse(text[start:i]), text[i:e])
				i, start = e, e
				continue
			}
		}
		if end := quotedSpanEnd(text, i, python, goLang); end >= 0 {
			out = append(out, collapse(text[start:i]), text[i:end])
			i, start = end, end
			continue
		}
		i++
	}
	out = append(out, collapse(text[start:]))
	return pyStrip(strings.Join(out, ""))
}

func charIsEscaped(text string, i int) bool {
	slashes := 0
	for j := i - 1; j >= 0 && text[j] == '\\'; j-- {
		slashes++
	}
	return slashes%2 == 1
}

type stripOpts struct{ python, php, shell, rust, swift, goLang bool }

func (m *Memo) stripCommentsKeepStrings(text string, o stripOpts) string {
	var out strings.Builder
	n := len(text)
	var quote byte
	pendStart, pendEnd, pending := 0, 0, false
	for i := 0; i < n; {
		if pending && i >= pendStart {
			out.WriteString(text[pendStart:pendEnd])
			i, pending, quote = pendEnd, false, 0
			continue
		}
		c := text[i]
		if quote != 0 {
			out.WriteByte(c)
			if c == '\\' && i+1 < n && !(o.goLang && quote == '`') {
				out.WriteByte(text[i+1])
				i += 2
				continue
			}
			if c == quote {
				quote = 0
			}
			i++
			continue
		}
		if o.swift {
			if end, ins, ok := swiftLiteralScan(text, i); ok {
				cursor := i
				for _, in := range ins {
					out.WriteString(text[cursor:in.start])
					out.WriteString(m.stripCommentsKeepStrings(text[in.start:in.stop], stripOpts{swift: true}))
					cursor = in.stop
				}
				out.WriteString(text[cursor:end])
				i = end
				continue
			}
			if end, ok := swiftRegexEnd(text, i); ok {
				out.WriteString(text[i:end])
				i = end
				continue
			}
		}
		if o.rust {
			if hashes, rawEnd, ok := rawStringAt(text, i); ok {
				closer := `"` + hashes
				end := n
				if f := strings.Index(text[rawEnd:], closer); f >= 0 {
					end = rawEnd + f + len(closer)
				}
				out.WriteString(text[i:end])
				i = end
				continue
			}
		}
		if headEnd, payload, end, ok := m.heredocSpan(text, i, o.php, o.shell); ok {
			out.WriteString(text[i:headEnd])
			pendStart, pendEnd, pending = payload, end, true
			i = headEnd
			continue
		}
		if !(o.python || o.php || o.shell || o.rust || o.swift || o.goLang) {
			if e := jsRegexSpanEnd(text, i); e >= 0 {
				out.WriteString(text[i:e])
				i = e
				continue
			}
		}
		if (c == '\'' || c == '"' || c == '`') && !(o.python && c == '`') {
			quote = c
			out.WriteByte(c)
			i++
			continue
		}
		if !o.python && !o.shell && c == '/' && i+1 < n {
			switch text[i+1] {
			case '/':
				i += 2
				for i < n && text[i] != '\n' {
					i++
				}
				continue
			case '*':
				if o.rust || o.swift {
					depth, j := 1, i+2
					for j < n && depth > 0 {
						switch {
						case strings.HasPrefix(text[j:], "/*"):
							depth++
							j += 2
							continue
						case strings.HasPrefix(text[j:], "*/"):
							depth--
							j += 2
							continue
						}
						if text[j] == '\n' {
							out.WriteByte('\n')
						}
						j++
					}
					i = j
					continue
				}
				i += 2
				for i+1 < n && !(text[i] == '*' && text[i+1] == '/') {
					if text[i] == '\n' {
						out.WriteByte('\n')
					}
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i++
				}
				continue
			}
		}
		if o.python && c == '#' {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		if o.php && c == '#' && !strings.HasPrefix(text[i:], "#[") {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		if o.shell && c == '#' && (i == 0 || (strings.IndexByte(" \t\n;|&", text[i-1]) >= 0 && !charIsEscaped(text, i-1))) {
			for i < n && text[i] != '\n' {
				i++
			}
			continue
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

var (
	reTripleDQ = regexp.MustCompile(`(?s)""".*?"""`)
	reTripleSQ = regexp.MustCompile(`(?s)'''.*?'''`)
)

// DigestIn is body_digest's input.
type DigestIn struct {
	Body                                string
	Python, PHP, Shell, Rust, Swift, Go bool
	Hasher                              int
	TS, JSX                             bool
}

// BodyDigest is body_digest: the hex SHA-256 of the comment-stripped, whitespace-collapsed body.
func (m *Memo) BodyDigest(in DigestIn) string {
	hasher := in.Hasher
	if hasher == 0 {
		hasher = 1
	}
	text := strings.ReplaceAll(strings.ReplaceAll(in.Body, "\r\n", "\n"), "\r", "\n")
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	if hasher >= 2 && !(in.Python || in.PHP || in.Shell || in.Rust || in.Swift || in.Go) {
		return sum(m.h2DigestText(text, in.TS, in.JSX))
	}
	if in.Python {
		text = reTripleDQ.ReplaceAllString(text, " ")
		text = reTripleSQ.ReplaceAllString(text, " ")
	}
	text = m.stripCommentsKeepStrings(text, stripOpts{python: in.Python, php: in.PHP, shell: in.Shell, rust: in.Rust, swift: in.Swift, goLang: in.Go})
	if in.Swift {
		return sum(swiftNormalize(text))
	}
	return sum(m.codeNormalize(text, in.Python, in.PHP, in.Shell, in.Rust, in.Go))
}
