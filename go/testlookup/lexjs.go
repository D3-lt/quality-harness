package testlookup

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The JavaScript lexer of hasher 2 and 3 (record.py _js_lex and its _h2_ helpers, ADR-078, ADR-083).
// Every offset here is a BYTE offset into the text; every view of the text (masked) keeps the text's byte length,
// a masked multi-byte character becoming one blank per byte.

var (
	h2JumpWords  = map[string]bool{"break": true, "continue": true}
	h2Reserved   = setOf("break", "case", "catch", "class", "const", "continue", "debugger", "default", "delete", "do", "else", "enum", "export", "extends", "finally", "for", "function", "if", "import", "in", "instanceof", "new", "return", "switch", "throw", "try", "typeof", "var", "void", "while", "with")
	h2ValueWords = setOf("this", "super", "null", "true", "false")
	h2Contextual = setOf("of", "yield", "await")
	controlHdr   = setOf("if", "while", "for", "with")
)

func setOf(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// isH2Space is _h2_space for the character at the start of s.
func isH2Space(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f', 0xa0, 0xfeff, 0x2028, 0x2029:
		return true
	}
	return r > 127 && unicode.Is(unicode.Zs, r)
}

func h2LineEnd(text string, i int) int {
	best := len(text)
	for _, c := range []string{"\n", "\r", " ", " "} {
		if k := strings.Index(text[i:], c); k >= 0 && i+k < best {
			best = i + k
		}
	}
	return best
}

func isLineTerm(text string, j int) bool {
	return text[j] == '\n' || text[j] == '\r' || strings.HasPrefix(text[j:], " ") || strings.HasPrefix(text[j:], " ")
}

// h2RegexEnd is _h2_regex_end: -1 when the literal never closes.
func h2RegexEnd(text string, i int) int {
	end, inClass, n := i+1, false, len(text)
	for end < n && !isLineTerm(text, end) {
		switch text[end] {
		case '\\':
			end += 2
			continue
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return end + 1
			}
		}
		end++
	}
	return -1
}

// jsRegexEnd is js_regex_end: -1 when it was a division.
func jsRegexEnd(text string, i int) int {
	end, inClass, n := i+1, false, len(text)
	for end < n && text[end] != '\n' {
		switch text[end] {
		case '\\':
			end += 2
			continue
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return end + 1
			}
		}
		end++
	}
	return -1
}

type tok struct {
	kind   string // start value word op close_paren close_brace
	word   string
	dot    bool
	label  bool
	before string // the word before, "" for none
	hasBef bool
	op     string
	hdr    string // close_paren: the word before its (
	hasHdr bool
}

func (t tok) isOp(s string) bool { return t.kind == "op" && t.op == s }

func h2IsValue(p tok) bool {
	switch p.kind {
	case "value":
		return true
	case "word":
		return p.dot || h2ValueWords[p.word] || !(h2Reserved[p.word] || h2Contextual[p.word])
	case "close_paren":
		return !(p.hasHdr && controlHdr[p.hdr])
	}
	return false
}

// h2SlashOpensRegex: 1 regex, 0 division, -1 cannot say.
func h2SlashOpensRegex(p tok, ts bool) int {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	switch p.kind {
	case "start":
		return 1
	case "value":
		return 0
	case "word":
		if p.dot {
			return 0
		}
		if p.label {
			return 1
		}
		if h2Contextual[p.word] {
			return -1
		}
		return b(h2Reserved[p.word] && !h2ValueWords[p.word])
	case "close_paren":
		return b(p.hasHdr && controlHdr[p.hdr])
	case "close_brace":
		return -1
	}
	if p.op == ">" && ts {
		return -1
	}
	return 1
}

// JSLex is _js_lex's answer. Kinds marks each byte code (0), literal (1), comment (2) or unknown (3); Stop is -1 when
// the whole text was read; Templates are the spans of the outermost templates.
type JSLex struct {
	Masked    string
	Kinds     []byte
	Stop      int
	Templates [][2]int
}

type lexKey struct {
	text    string
	ts, jsx bool
}

// LexJS is _js_lex (memoised like its lru_cache).
func (m *Memo) LexJS(text string, ts, jsx bool) *JSLex {
	if m == nil {
		return lexJS(text, ts, jsx)
	}
	return m.lex.get(lexKey{text, ts, jsx}, func() *JSLex { return lexJS(text, ts, jsx) })
}

type lexFrame struct {
	kind  string // tpl, jsx
	depth int
	mode  string
	back  string
	name  string
}

func pyIsAlnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func lexJS(text string, ts, jsx bool) *JSLex {
	n := len(text)
	kinds := make([]byte, n)
	stop := -1
	var ctx []*lexFrame
	var parens []tok // only hdr/hasHdr used
	var templates [][2]int
	var regexes []int
	outer := -1
	outerJSX := -1
	prev := tok{kind: "start"}
	i := 0

	mark := func(start, end int, kind byte) {
		if end > n {
			end = n
		}
		for j := start; j < end; j++ {
			kinds[j] = kind
		}
	}
	anyFrame := func(kind string) bool {
		for _, f := range ctx {
			if f.kind == kind {
				return true
			}
		}
		return false
	}
	runeAt := func(j int) rune {
		r, _ := utf8.DecodeRuneInString(text[j:])
		return r
	}
	templateText := func(j int) (int, bool, bool) { // end, opened, ok
		for j < n {
			c := text[j]
			if c == '\\' {
				j += 2
				continue
			}
			if c == '`' {
				return j + 1, false, true
			}
			if c == '$' && j+1 < n && text[j+1] == '{' {
				return j + 2, true, true
			}
			j++
		}
		return 0, false, false
	}
	jsxName := func(j int) int {
		if j < n {
			if r := runeAt(j); unicode.IsLetter(r) || r == '_' || r == '$' {
				j += utf8.RuneLen(r)
				for j < n {
					r := runeAt(j)
					if !(pyIsAlnum(r) || strings.ContainsRune("_$.:-", r)) {
						break
					}
					j += utf8.RuneLen(r)
				}
			}
		}
		return j
	}
	skipSpace := func(k int) int {
		for k < n && isH2Space(text[k:]) {
			_, sz := utf8.DecodeRuneInString(text[k:])
			k += sz
		}
		return k
	}
	opensElement := func(j int) int { // -1 none
		if j+1 < n && text[j+1] == '>' {
			return j + 1
		}
		end := jsxName(j + 1)
		if end == j+1 {
			return -1
		}
		if ts {
			k := end
			if text[j+1:end] == "const" {
				k = skipSpace(k)
				if jsxName(k) > k {
					return -1
				}
			}
			k = skipSpace(k)
			wordAfter := false
			if k+7 < n {
				r := runeAt(k + 7)
				wordAfter = pyIsAlnum(r) || r == '_' || r == '$'
			}
			if strings.HasPrefix(text[k:], ",") || strings.HasPrefix(text[k:], "=") || (strings.HasPrefix(text[k:], "extends") && !wordAfter) {
				return -1
			}
		}
		return end
	}
	pushElement := func(j, end int) int {
		if !anyFrame("jsx") {
			outerJSX = j
		}
		if end == j+1 {
			mark(j, j+2, 1)
			ctx = append(ctx, &lexFrame{kind: "jsx", mode: "children", back: "children"})
			return j + 2
		}
		mark(j, end, 1)
		ctx = append(ctx, &lexFrame{kind: "jsx", mode: "tag", back: "tag", name: text[j+1 : end]})
		if ts && end < n && text[end] == '<' {
			depth, k := 0, end
			for k < n {
				if strings.HasPrefix(text[k:], "=>") {
					k += 2
					continue
				}
				switch text[k] {
				case '<':
					depth++
				case '>':
					depth--
				}
				if depth == 0 {
					mark(end, k+1, 1)
					return k + 1
				}
				k++
			}
		}
		return end
	}
	elementClosed := func() {
		if !anyFrame("jsx") {
			outerJSX = -1
		}
		if !(len(ctx) > 0 && ctx[len(ctx)-1].kind == "jsx" && ctx[len(ctx)-1].mode != "expr") {
			prev = tok{kind: "value"}
		}
	}
	jsxStep := func(j int) int { // -1 stop
		frame := ctx[len(ctx)-1]
		c := text[j]
		if c == '{' {
			mark(j, j+1, 1)
			frame.depth, frame.back, frame.mode = 0, frame.mode, "expr"
			prev = tok{kind: "start"}
			return j + 1
		}
		if frame.mode == "tag" {
			if isH2Space(text[j:]) || c == '=' {
				_, sz := utf8.DecodeRuneInString(text[j:])
				mark(j, j+sz, 1)
				return j + sz
			}
			if strings.HasPrefix(text[j:], "/>") || c == '>' {
				end := j + 1
				if c == '/' {
					end = j + 2
				}
				mark(j, end, 1)
				if c == '/' {
					ctx = ctx[:len(ctx)-1]
					elementClosed()
				} else {
					frame.mode = "children"
				}
				return end
			}
			if strings.HasPrefix(text[j:], "//") {
				end := h2LineEnd(text, j)
				mark(j, end, 2)
				return end
			}
			if strings.HasPrefix(text[j:], "/*") {
				k := strings.Index(text[j+2:], "*/")
				if k < 0 {
					return -1
				}
				end := j + 2 + k
				mark(j, end+2, 2)
				return end + 2
			}
			if c == '\'' || c == '"' {
				k := strings.IndexByte(text[j+1:], c)
				if k < 0 {
					return -1
				}
				end := j + 1 + k
				mark(j, end+1, 1)
				return end + 1
			}
			end := jsxName(j)
			if end == j {
				return -1
			}
			mark(j, end, 1)
			return end
		}
		if strings.HasPrefix(text[j:], "</") {
			k := skipSpace(j + 2)
			end := jsxName(k)
			name := text[k:end]
			end = skipSpace(end)
			if end >= n || text[end] != '>' || name != frame.name {
				return -1
			}
			mark(j, end+1, 1)
			ctx = ctx[:len(ctx)-1]
			elementClosed()
			return end + 1
		}
		if c == '<' {
			end := opensElement(j)
			if end < 0 {
				return -1
			}
			return pushElement(j, end)
		}
		end := j
		for end < n && text[end] != '{' && text[end] != '<' {
			end++
		}
		mark(j, end, 1)
		return end
	}

	if strings.HasPrefix(text, "#!") {
		end := h2LineEnd(text, 0)
		mark(0, end, 2)
		i = end
	}
	for i < n {
		if len(ctx) > 0 && ctx[len(ctx)-1].kind == "jsx" && ctx[len(ctx)-1].mode != "expr" {
			after := jsxStep(i)
			if after < 0 {
				stop = i
				break
			}
			i = after
			continue
		}
		c := text[i]
		if isH2Space(text[i:]) {
			_, sz := utf8.DecodeRuneInString(text[i:])
			i += sz
			continue
		}
		if strings.HasPrefix(text[i:], "//") {
			end := h2LineEnd(text, i)
			mark(i, end, 2)
			i = end
			continue
		}
		if strings.HasPrefix(text[i:], "/*") {
			k := strings.Index(text[i+2:], "*/")
			if k < 0 {
				stop = i
				break
			}
			end := i + 2 + k
			mark(i, end+2, 2)
			i = end + 2
			continue
		}
		if c == '\'' || c == '"' {
			j := i + 1
			for j < n && text[j] != c && text[j] != '\n' && text[j] != '\r' {
				if text[j] == '\\' {
					j += 2
				} else {
					j++
				}
			}
			if j >= n || text[j] != c {
				stop = i
				break
			}
			mark(i, j+1, 1)
			prev = tok{kind: "value"}
			i = j + 1
			continue
		}
		if c == '}' && len(ctx) > 0 && ctx[len(ctx)-1].kind == "jsx" && ctx[len(ctx)-1].depth == 0 {
			mark(i, i+1, 1)
			ctx[len(ctx)-1].mode = ctx[len(ctx)-1].back
			i++
			continue
		}
		if c == '`' || (c == '}' && len(ctx) > 0 && ctx[len(ctx)-1].kind == "tpl" && ctx[len(ctx)-1].depth == 0) {
			if c == '`' && !anyFrame("tpl") {
				outer = i
			}
			if c == '}' {
				ctx = ctx[:len(ctx)-1]
			}
			end, opened, ok := templateText(i + 1)
			if !ok {
				if outer >= 0 {
					stop = outer
				} else {
					stop = i
				}
				break
			}
			mark(i, end, 1)
			if opened {
				ctx = append(ctx, &lexFrame{kind: "tpl"})
				prev = tok{kind: "start"}
			} else {
				prev = tok{kind: "value"}
				if !anyFrame("tpl") {
					templates = append(templates, [2]int{outer, end})
					outer = -1
				}
			}
			i = end
			continue
		}
		if c == '/' {
			regex := h2SlashOpensRegex(prev, ts)
			if regex < 0 {
				stop = i
				break
			}
			if regex == 1 {
				end := h2RegexEnd(text, i)
				if end < 0 {
					stop = i
					break
				}
				for end < n {
					r := runeAt(end)
					if !(pyIsAlnum(r) || r == '_' || r == '$') {
						break
					}
					end += utf8.RuneLen(r)
				}
				mark(i, end, 1)
				if prev.isOp("=>") {
					regexes = append(regexes, i)
				}
				prev = tok{kind: "value"}
				i = end
				continue
			}
			prev = tok{kind: "op", op: "/"}
			i++
			continue
		}
		if jsx && c == '<' && !prev.isOp("<") && h2SlashOpensRegex(prev, ts) == 1 {
			if end := opensElement(i); end >= 0 {
				i = pushElement(i, end)
				continue
			}
		}
		r := runeAt(i)
		if pyIsAlnum(r) || strings.ContainsRune("_$#\\", r) || r > 127 {
			j := i
			for j < n {
				r := runeAt(j)
				if pyIsAlnum(r) || strings.ContainsRune("_$#\\", r) || (r > 127 && !isH2Space(text[j:])) {
					j += utf8.RuneLen(r)
					continue
				}
				break
			}
			if unicode.IsDigit(r) {
				prev = tok{kind: "value"}
			} else {
				dot := prev.isOp(".")
				label := prev.kind == "word" && !prev.dot && h2JumpWords[prev.word]
				t := tok{kind: "word", word: text[i:j], dot: dot, label: label}
				if prev.kind == "word" && !prev.dot {
					t.before, t.hasBef = prev.word, true
				}
				prev = t
			}
			i = j
			continue
		}
		switch {
		case c == '(':
			var h tok
			if prev.kind == "word" && !prev.dot {
				h.hdr, h.hasHdr = prev.word, true
			}
			if h.hasHdr && h.hdr == "await" && prev.hasBef && prev.before == "for" {
				h.hdr = "for"
			}
			parens = append(parens, h)
			prev = tok{kind: "op", op: "("}
		case c == ')':
			t := tok{kind: "close_paren"}
			if len(parens) > 0 {
				h := parens[len(parens)-1]
				parens = parens[:len(parens)-1]
				t.hdr, t.hasHdr = h.hdr, h.hasHdr
			}
			prev = t
		case c == ']':
			prev = tok{kind: "value"}
		case c == '{':
			if len(ctx) > 0 {
				ctx[len(ctx)-1].depth++
			}
			prev = tok{kind: "op", op: "{"}
		case c == '}':
			if len(ctx) > 0 {
				ctx[len(ctx)-1].depth--
			}
			prev = tok{kind: "close_brace"}
		case strings.HasPrefix(text[i:], "=>"):
			prev = tok{kind: "op", op: "=>"}
			i += 2
			continue
		case strings.HasPrefix(text[i:], "++") || strings.HasPrefix(text[i:], "--"):
			if h2IsValue(prev) {
				prev = tok{kind: "value"}
			} else {
				prev = tok{kind: "op", op: string(c)}
			}
			i += 2
			continue
		case c == '!' && ts && h2IsValue(prev) && !strings.HasPrefix(text[i:], "!="):
			prev = tok{kind: "value"}
		default:
			prev = tok{kind: "op", op: string(c)}
		}
		i++
	}
	if stop < 0 && len(ctx) > 0 {
		for _, s := range []int{outer, outerJSX} {
			if s >= 0 && (stop < 0 || s < stop) {
				stop = s
			}
		}
	}
	if stop >= 0 {
		mark(stop, n, 3)
	}
	masked := make([]byte, n)
	for j := 0; j < n; j++ {
		switch {
		case kinds[j] == 0 || text[j] == '\n':
			masked[j] = text[j]
		case kinds[j] == 1:
			masked[j] = 0
		default:
			masked[j] = ' '
		}
	}
	for _, j := range regexes {
		masked[j] = '/'
	}
	return &JSLex{Masked: string(masked), Kinds: kinds, Stop: stop, Templates: templates}
}

// InCode is _h2_in_code's predicate over byte offsets.
func (l *JSLex) InCode(p int) bool { return p >= 0 && p < len(l.Kinds) && l.Kinds[p] == 0 }

// JS suffixes (ADR-079, ADR-083).
var (
	jsFamily = setOf(".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts")
	jsTSSuf  = setOf(".ts", ".tsx", ".mts", ".cts")
	jsxSuf   = setOf(".js", ".mjs", ".cjs", ".jsx", ".tsx")
)

// IsJSFamily says whether a suffix is read by the JavaScript lexer.
func IsJSFamily(suffix string) bool { return jsFamily[strings.ToLower(suffix)] }

// JSReadingOut is js_reading: the code view, the kinds and whether the lexer read to the end.
type JSReadingOut struct {
	Masked   string
	Kinds    []byte
	Complete bool
}

// JSReading is js_reading(text, suffix).
func (m *Memo) JSReading(text, suffix string) JSReadingOut {
	s := strings.ToLower(suffix)
	l := m.LexJS(text, jsTSSuf[s], jsxSuf[s])
	return JSReadingOut{Masked: l.Masked, Kinds: l.Kinds, Complete: l.Stop < 0}
}

// h2DigestText is _h2_js_digest_text.
func (m *Memo) h2DigestText(text string, ts, jsx bool) string {
	l := m.LexJS(text, ts, jsx)
	n := len(text)
	verbatim := make([]bool, n)
	for _, t := range l.Templates {
		for j := t[0]; j < t[1] && j < n; j++ {
			verbatim[j] = true
		}
	}
	var out []string
	var buf strings.Builder
	flush := func() {
		out = append(out, collapse(buf.String()))
		buf.Reset()
	}
	for i := 0; i < n; {
		keep := verbatim[i] || l.Kinds[i] == 1 || l.Kinds[i] == 3
		j := i
		for j < n && (verbatim[j] || l.Kinds[j] == 1 || l.Kinds[j] == 3) == keep && (keep || l.Kinds[j] == l.Kinds[i]) {
			j++
		}
		chunk := text[i:j]
		switch {
		case keep:
			flush()
			out = append(out, chunk)
		case l.Kinds[i] == 2:
			buf.WriteString(strings.Repeat("\n", strings.Count(chunk, "\n")))
		default:
			buf.WriteString(chunk)
		}
		i = j
	}
	flush()
	return pyStrip(strings.Join(out, ""))
}
