package testlookup

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The maskers, brace matchers and name iterators of record.py (2055-3385), over BYTE offsets.

var (
	reSpaceRun   = regexp.MustCompile(`[ \t]+`)
	reNewlineRun = regexp.MustCompile(` ?\n[ \n]*`)
)

// collapse is the per-chunk whitespace collapse of _code_normalize / _swift_normalize / _h2_js_digest_text.
func collapse(chunk string) string {
	chunk = reSpaceRun.ReplaceAllString(chunk, " ")
	return reNewlineRun.ReplaceAllString(chunk, "\n")
}

func prevWordish(text string, i int) bool { // text[i-1].isalnum() or == "_"
	if i == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return pyIsAlnum(r) || r == '_'
}

func prevIsWord(text string, i int) bool { // Python \b before a word character at i
	if i == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(text[:i])
	return isWordRune(r)
}

func isByteWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// scanAll is finditer over a pattern whose Python form had a leading \b or lookbehind: ok judges the start, and a
// refused start retries one byte later, as the backtracking engine does.
func scanAll(re *regexp.Regexp, text string, ok func(start int) bool) [][]int {
	var out [][]int
	pos := 0
	for pos <= len(text) {
		loc := re.FindStringSubmatchIndex(text[pos:])
		if loc == nil {
			break
		}
		for k := range loc {
			if loc[k] >= 0 {
				loc[k] += pos
			}
		}
		if ok != nil && !ok(loc[0]) {
			pos = loc[0] + 1
			continue
		}
		out = append(out, loc)
		if loc[1] == loc[0] {
			pos = loc[1] + 1
		} else {
			pos = loc[1]
		}
	}
	return out
}

func wordStart(text string) func(int) bool { return func(s int) bool { return !prevIsWord(text, s) } }

var (
	wc = wordCls
	sc = spaceCls

	reHeredocPHP = regexp.MustCompile(`^<<<[ \t]*(?:'([A-Za-z_]` + wc + `*)'|"([A-Za-z_]` + wc + `*)"|([A-Za-z_]` + wc + `*))[^\n]*\n`)
	reHeredocSH  = regexp.MustCompile(`^<<-?[ \t]*(?:'([A-Za-z_]` + wc + `*)'|"([A-Za-z_]` + wc + `*)"|([A-Za-z_]` + wc + `*))[^\n]*\n`)
	reArith      = regexp.MustCompile(`^(?:` + wc + `|` + sc + `|[+\-*/%&|^~!<>=?:,$#])*$`)
	reRustChar   = regexp.MustCompile(`^'(?:[^'\\\n]|\\(?:x[0-9a-fA-F]{2}|u\{(?:[0-9a-fA-F]_*){1,6}\}|[^xu\n]))'`)
	reRustRaw    = regexp.MustCompile(`^(?:b|c)?r(#*)"`)
)

func rawStringAt(text string, i int) (hashes string, rawEnd int, ok bool) {
	if prevWordish(text, i) {
		return "", 0, false
	}
	m := reRustRaw.FindStringSubmatchIndex(text[i:])
	if m == nil {
		return "", 0, false
	}
	return text[i+m[2] : i+m[3]], i + m[1], true
}

// heredocSpan is _heredoc_span: head_end, payload_start, end; ok=false when none opens at i.
func (m *Memo) heredocSpan(text string, i int, php, shell bool) (headEnd, payload, end int, ok bool) {
	var re *regexp.Regexp
	closer := ""
	switch {
	case php && strings.HasPrefix(text[i:], "<<<"):
		re, closer = reHeredocPHP, ";?"
	case shell && strings.HasPrefix(text[i:], "<<") && (i == 0 || text[i-1] != '<') && !inArithmetic(text, i):
		re = reHeredocSH
	default:
		return
	}
	loc := re.FindStringSubmatchIndex(text[i:])
	if loc == nil {
		return
	}
	var name string
	quote := 0
	for g := 1; g <= 3; g++ {
		if loc[2*g] >= 0 {
			name = text[i+loc[2*g] : i+loc[2*g+1]]
			if g < 3 {
				quote = 1
			}
			headEnd = i + loc[2*g+1] + quote
		}
	}
	tail := i + loc[1]
	cre := m.Regexp(`(?m)^[ \t]*` + regexp.QuoteMeta(name) + closer + `[ \t]*(?:\n|$)`)
	end = len(text)
	if c := cre.FindStringIndex(text[tail:]); c != nil {
		end = tail + c[1]
	}
	return headEnd, tail, end, true
}

func inArithmetic(text string, i int) bool {
	lineStart := strings.LastIndex(text[:i], "\n") + 1
	opened := strings.LastIndex(text[lineStart:i], "((")
	if opened < 0 {
		return false
	}
	between := text[lineStart+opened+2 : i]
	if strings.Contains(between, "))") {
		return false
	}
	return reArith.MatchString(between)
}

// ---- Swift ----

var (
	reSwiftLitOpen   = regexp.MustCompile(`^(#*)("""|")`)
	reSwiftRegexOpen = regexp.MustCompile(`^(#+)/`)
	reSwiftAfterTri  = regexp.MustCompile(`^[ \t]*(?:\n|$)`)
)

type interp struct{ start, stop int }

// swiftLiteralScan is _swift_literal_scan: end and the interpolation spans; ok=false when none opens at i.
func swiftLiteralScan(text string, i int) (int, []interp, bool) {
	m := reSwiftLitOpen.FindStringSubmatchIndex(text[i:])
	if m == nil {
		return 0, nil, false
	}
	n := len(text)
	hashes, delim := text[i+m[2]:i+m[3]], text[i+m[4]:i+m[5]]
	j := i + m[1]
	if delim == `"""` {
		w := text[j:min(j+256, n)]
		if !reSwiftAfterTri.MatchString(w) {
			delim, j = `"`, i+len(hashes)+1
		}
	}
	closer, escape := delim+hashes, `\`+hashes
	var ins []interp
	for j < n {
		if strings.HasPrefix(text[j:], escape) {
			k := j + len(escape)
			if k < n && text[k] == '(' {
				start, depth := k+1, 1
				k++
				for k < n && depth > 0 {
					if sk, ok := swiftExpressionSkip(text, k); ok {
						k = sk
						continue
					}
					if text[k] == '(' {
						depth++
					} else if text[k] == ')' {
						depth--
					}
					k++
				}
				stop := k
				if depth == 0 {
					stop = k - 1
				}
				ins = append(ins, interp{start, stop})
				j = k
				continue
			}
			j = k + 1
			continue
		}
		if strings.HasPrefix(text[j:], closer) {
			return j + len(closer), ins, true
		}
		if delim == `"` && text[j] == '\n' {
			return j, ins, true
		}
		j++
	}
	return n, ins, true
}

func swiftExpressionSkip(text string, k int) (int, bool) {
	if end, _, ok := swiftLiteralScan(text, k); ok {
		return end, true
	}
	if strings.HasPrefix(text[k:], "//") {
		e := strings.Index(text[k:], "\n")
		if e < 0 {
			return len(text), true
		}
		return k + e, true
	}
	if strings.HasPrefix(text[k:], "/*") {
		depth, j := 1, k+2
		for j < len(text) && depth > 0 {
			switch {
			case strings.HasPrefix(text[j:], "/*"):
				depth, j = depth+1, j+2
			case strings.HasPrefix(text[j:], "*/"):
				depth, j = depth-1, j+2
			default:
				j++
			}
		}
		return j, true
	}
	return swiftRegexEnd(text, k)
}

func swiftRegexEnd(text string, i int) (int, bool) {
	m := reSwiftRegexOpen.FindStringSubmatchIndex(text[i:])
	if m == nil {
		return 0, false
	}
	n := len(text)
	hashes, j := text[i+m[2]:i+m[3]], i+m[1]
	for j < n {
		if text[j] == '\\' {
			j += 2
			continue
		}
		if strings.HasPrefix(text[j:], "/"+hashes) {
			return j + 1 + len(hashes), true
		}
		j++
	}
	return n, true
}

func swiftCodeView(text string) string {
	out := []byte(text)
	n := len(text)
	blank := func(a, b int) {
		for j := a; j < b && j < n; j++ {
			if out[j] != '\n' {
				out[j] = ' '
			}
		}
	}
	for i := 0; i < n; {
		if end, ins, ok := swiftLiteralScan(text, i); ok {
			cursor := i
			for _, in := range ins {
				blank(cursor, in.start)
				copy(out[in.start:in.stop], swiftCodeView(text[in.start:in.stop]))
				cursor = in.stop
			}
			blank(cursor, end)
			i = end
			continue
		}
		if sk, ok := swiftExpressionSkip(text, i); ok {
			blank(i, sk)
			i = sk
			continue
		}
		i++
	}
	return string(out)
}

func swiftNormalize(text string) string {
	var out []string
	n, start := len(text), 0
	for i := 0; i < n; {
		end, ok := 0, false
		if e, _, lok := swiftLiteralScan(text, i); lok {
			end, ok = e, true
		} else if e, rok := swiftRegexEnd(text, i); rok && e != 0 {
			end, ok = e, true
		} else if e, bok := swiftBareRegexEnd(text, i); bok {
			end, ok = e, true
		}
		if !ok {
			i++
			continue
		}
		out = append(out, collapse(text[start:i]), text[i:end])
		i, start = end, end
	}
	out = append(out, collapse(text[start:]))
	return pyStrip(strings.Join(out, ""))
}

func swiftBareRegexEnd(text string, i int) (int, bool) {
	if i >= len(text) || text[i] != '/' {
		return 0, false
	}
	if i+1 >= len(text) {
		return 0, false
	}
	switch text[i+1] {
	case ' ', '\t', '\n', '/', '*':
		return 0, false
	}
	j, n := i+1, len(text)
	for j < n && text[j] != '\n' {
		if text[j] == '\\' {
			j += 2
			continue
		}
		if strings.HasPrefix(text[j:], "//") || strings.HasPrefix(text[j:], "/*") {
			return 0, false
		}
		if text[j] == '/' {
			return j + 1, true
		}
		j++
	}
	return 0, false
}

func swiftAmbiguousSlash(text string) bool {
	view := swiftCodeView(text)
	for i := 0; i < len(view); i++ {
		if view[i] != '/' {
			continue
		}
		if end, ok := swiftBareRegexEnd(text, i); ok && strings.ContainsAny(text[i+1:end-1], "{}\\\"'`") {
			return true
		}
	}
	return false
}

func swiftBalancedParensEnd(masked string, i int) int {
	depth := 0
	for ; i < len(masked); i++ {
		if masked[i] == '(' {
			depth++
		} else if masked[i] == ')' {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// jsRegexSpanEnd is _js_regex_span_end: -1 for none.
func jsRegexSpanEnd(text string, i int) int {
	end, ok := swiftBareRegexEnd(text, i)
	if !ok || end-i < 3 {
		return -1
	}
	inner := text[i+1 : end-1]
	if !strings.ContainsAny(inner, "\"'`") {
		return end
	}
	switch inner {
	case `"`, `'`, "`", `\"`, `\'`, "\\`":
		return end
	}
	if strings.HasPrefix(inner, "[") && strings.Contains(inner, "]") {
		return end
	}
	return -1
}

// ---- starts_regex ----

var (
	regexMayFollow     = "(,=:[!&|?{};+-*~^%"
	regexMayFollowWord = setOf("return", "typeof", "case", "in", "of", "delete", "void", "instanceof", "do", "else", "yield", "await")
)

func isASCIISpaceNL(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// startsRegex is starts_regex(text, i) over view[:i].
func startsRegex(view []byte, i int) bool {
	j := i - 1
	for j >= 0 && isASCIISpaceNL(view[j]) {
		j--
	}
	if j < 0 {
		return true
	}
	if (view[j] == '+' || view[j] == '-') && j > 0 && view[j-1] == view[j] {
		return false
	}
	if strings.IndexByte(regexMayFollow, view[j]) >= 0 {
		return true
	}
	if view[j] == ')' {
		depth, k := 0, j
		for k >= 0 {
			if view[k] == ')' {
				depth++
			} else if view[k] == '(' {
				depth--
				if depth == 0 {
					break
				}
			}
			k--
		}
		if k < 0 {
			return false
		}
		k--
		for k >= 0 && isASCIISpaceNL(view[k]) {
			k--
		}
		end := k
		for k >= 0 && isByteWord(view[k]) {
			k--
		}
		return controlHdr[string(view[k+1:end+1])]
	}
	k := j
	for k >= 0 && (isByteWord(view[k])) {
		k--
	}
	return regexMayFollowWord[string(view[k+1:j+1])]
}

// ---- masking ----

// MaskOpts selects what _mask_lock_noncode blanks.
type MaskOpts struct {
	HashComments, Heredocs, RustRaw, ShellHeredocs, Swift, Go, JS bool
}

type maskKey struct {
	text string
	o    MaskOpts
}

// MaskLockNoncode is _mask_lock_noncode (memoised).
func (m *Memo) MaskLockNoncode(text string, o MaskOpts) string {
	if m == nil {
		return m.maskLockNoncode(text, o)
	}
	return m.mask.get(maskKey{text, o}, func() string { return m.maskLockNoncode(text, o) })
}

func (m *Memo) maskLockNoncode(text string, o MaskOpts) string {
	out := []byte(text)
	var view []byte
	if o.JS {
		view = []byte(text)
	}
	i, n := 0, len(text)
	blank := func(start, end int, keepQuotes bool) {
		for j := start; j < end && j < n; j++ {
			if out[j] != '\n' && !(keepQuotes && (j == start || j == end-1)) {
				out[j] = ' '
				if view != nil {
					view[j] = ' '
				}
			}
		}
	}
	for i < n {
		if o.Swift {
			end, ok := 0, false
			if e, _, lok := swiftLiteralScan(text, i); lok {
				end, ok = e, true
			} else if e, rok := swiftRegexEnd(text, i); rok {
				end, ok = e, true
			}
			if ok {
				blank(i, end, false)
				i = end
				continue
			}
			if text[i] == '`' {
				if cl := strings.IndexByte(text[i+1:], '`'); cl >= 0 && !strings.Contains(text[i:i+1+cl], "\n") {
					i = i + 1 + cl + 1
					continue
				}
			}
		}
		if o.RustRaw {
			if hashes, rawEnd, ok := rawStringAt(text, i); ok {
				closer := `"` + hashes
				end := n
				if f := strings.Index(text[rawEnd:], closer); f >= 0 {
					end = rawEnd + f + len(closer)
				}
				blank(i, end, false)
				i = end
				continue
			}
		}
		if _, _, hend, ok := m.heredocSpan(text, i, o.Heredocs, o.ShellHeredocs); ok {
			blank(i, hend, false)
			i = hend
			continue
		}
		switch {
		case strings.HasPrefix(text[i:], "//"):
			end := n
			if e := strings.IndexByte(text[i+2:], '\n'); e >= 0 {
				end = i + 2 + e
			}
			blank(i, end, false)
			i = end
		case strings.HasPrefix(text[i:], "/*"):
			if o.RustRaw || o.Swift {
				depth, j := 1, i+2
				for j < n && depth > 0 {
					switch {
					case strings.HasPrefix(text[j:], "/*"):
						depth++
						j += 2
					case strings.HasPrefix(text[j:], "*/"):
						depth--
						j += 2
					default:
						j++
					}
				}
				blank(i, j, false)
				i = j
			} else {
				end := n
				if e := strings.Index(text[i+2:], "*/"); e >= 0 {
					end = i + 2 + e + 2
				}
				blank(i, end, false)
				i = end
			}
		case o.JS && text[i] == '/' && startsRegex(view, i) && jsRegexEnd(text, i) >= 0:
			end := jsRegexEnd(text, i)
			blank(i, end, false)
			view[end-1] = '0'
			i = end
		case o.HashComments && text[i] == '#' && !strings.HasPrefix(text[i:], "#["):
			end := n
			if e := strings.IndexByte(text[i+1:], '\n'); e >= 0 {
				end = i + 1 + e
			}
			blank(i, end, false)
			i = end
		case o.RustRaw && text[i] == '\'' && !reRustChar.MatchString(text[i:]):
			out[i] = ' '
			i++
		case text[i] == '\'' || text[i] == '"' || text[i] == '`':
			quote, end := text[i], i+1
			rawBacktick := o.Go && quote == '`'
			for end < n {
				if !rawBacktick && text[end] == '\\' {
					end += 2
					continue
				}
				if text[end] == quote {
					end++
					break
				}
				end++
			}
			closed := end > i+1 && end <= n && text[end-1] == quote
			blank(i, min(end, n), closed)
			i = max(end, i+1)
		default:
			i++
		}
	}
	return string(out)
}

// ---- brace and paren matching ----

// matchingJSBrace is _matching_js_brace over text[start] == '{': -1 when none.
func matchingJSBrace(text string, start int) int {
	if start >= len(text) || text[start] != '{' {
		return -1
	}
	const (
		code = iota
		lineC
		blockC
		raw
		quote
	)
	state, quoteCh, escaped, depth := code, byte(0), false, 0
	for index := start; index < len(text); {
		c := text[index]
		pair := text[index:min(index+2, len(text))]
		switch state {
		case code:
			if pair == "//" {
				state = lineC
				index += 2
				continue
			}
			if pair == "/*" {
				state = blockC
				index += 2
				continue
			}
			switch c {
			case '"', '\'':
				state, quoteCh, escaped = quote, c, false
			case '`':
				state = raw
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return index
				}
			}
		case lineC:
			if c == '\n' {
				state = code
			}
		case blockC:
			if pair == "*/" {
				state = code
				index += 2
				continue
			}
		case raw:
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
		index++
	}
	return -1
}

func bodyBraceAfter(masked string, after int) int {
	depth := 1
	for i := after; i < len(masked); i++ {
		switch c := masked[i]; {
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0:
			if c == '{' {
				return i
			}
			if c == ';' {
				return -1
			}
		}
	}
	return -1
}

func closingParen(masked string, after int) int {
	depth := 1
	for i := after; i < len(masked); i++ {
		if masked[i] == '(' {
			depth++
		} else if masked[i] == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func spanFromParen(text, masked string, afterParen int) (string, bool) {
	brace := bodyBraceAfter(masked, afterParen)
	if brace < 0 {
		return "", false
	}
	end := matchingJSBrace(masked, brace)
	if end < 0 {
		return "", false
	}
	return text[brace : end+1], true
}

func spanFromFirstBrace(text, masked string, after int) (string, bool) {
	i, n := after, len(masked)
	for i < n && (masked[i] == ' ' || masked[i] == '\t' || masked[i] == '\r' || masked[i] == '\n') {
		i++
	}
	if !strings.HasPrefix(masked[i:], "func") || (i+4 < n && isWordByteRune(masked, i+4)) {
		return "", false
	}
	brace := strings.IndexByte(masked[i+4:], '{')
	if brace < 0 {
		return "", false
	}
	brace += i + 4
	end := matchingJSBrace(masked, brace)
	if end < 0 {
		return "", false
	}
	return text[brace : end+1], true
}

func isWordByteRune(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return pyIsAlnum(r) || r == '_'
}

// ---- BDD names ----

type bddName struct {
	name         string
	end          int
	interpolated bool
}

// parseBddString is _parse_bdd_string.
func parseBddString(text string, start int, php bool) (bddName, bool) {
	n := len(text)
	if start >= n || !strings.ContainsRune("'\"`", rune(text[start])) {
		return bddName{}, false
	}
	quote := text[start]
	i := start + 1
	var out []byte
	interpolated := false
	for i < n {
		c := text[i]
		if c == '\n' {
			return bddName{}, false
		}
		if c == '\\' && i+1 < n {
			nxt := text[i+1]
			switch {
			case php && quote == '\'':
				if nxt == '\\' || nxt == '\'' {
					out = append(out, nxt)
					i += 2
				} else {
					out = append(out, '\\')
					i++
				}
				continue
			case php && quote == '"' && nxt == '$':
				out = append(out, '$')
				i += 2
				continue
			case php && quote == '"':
				m := map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'v': '\v', 'f': '\f', 'e': 0x1b, '\\': '\\', '"': '"'}
				if r, ok := m[nxt]; ok {
					out = append(out, r)
					i += 2
				} else {
					out = append(out, '\\')
					out = append(out, nxt)
					i += 2
					// nxt may start a multi-byte rune: its continuation bytes follow as plain text.
				}
				continue
			case quote == '`' && nxt == '$':
				out = append(out, '$')
				i += 2
				continue
			case nxt == '\n' || nxt == '\r':
				i += 2
				if nxt == '\r' && i < n && text[i] == '\n' {
					i++
				}
				continue
			case nxt == '0' && (i+2 >= n || text[i+2] < '0' || text[i+2] > '9'):
				out = append(out, 0)
				i += 2
				continue
			}
			m := map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'b': '\b', 'f': '\f', 'v': '\v'}
			if r, ok := m[nxt]; ok {
				out = append(out, r)
			} else {
				out = append(out, nxt)
			}
			i += 2
			continue
		}
		if c == quote {
			return bddName{string(out), i + 1, interpolated}, true
		}
		if php && quote == '"' && c == '$' {
			interpolated = true
		}
		if quote == '`' && c == '$' && i+1 < n && text[i+1] == '{' {
			interpolated = true
		}
		out = append(out, c)
		i++
	}
	return bddName{}, false
}

var reBddHead = regexp.MustCompile(`(?:it|test)` + sc + `*\(`)

type bddCall struct {
	name  string
	after int
}

// iterBddCalls is _iter_bdd_calls; inCode nil is hasher 1's reading.
func iterBddCalls(text string, php bool, inCode func(int) bool) []bddCall {
	var out []bddCall
	n := len(text)
	for _, head := range scanAll(reBddHead, text, wordStart(text)) {
		if inCode != nil && !inCode(head[0]) {
			continue
		}
		line := strings.LastIndex(text[:head[0]], "\n") + 1
		if reCommentPrefix.MatchString(text[line:head[0]]) {
			continue
		}
		i := head[1]
		for i < n && isASCIISpaceNL(text[i]) {
			i++
		}
		p, ok := parseBddString(text, i, php)
		if !ok || p.interpolated || strings.ContainsAny(p.name, "\n\t\r") {
			continue
		}
		j := p.end
		for j < n && isASCIISpaceNL(text[j]) {
			j++
		}
		if j >= n || text[j] != ',' {
			continue
		}
		out = append(out, bddCall{p.name, j + 1})
	}
	return out
}

var reCommentPrefix = regexp.MustCompile(`^` + sc + `*(?://|#)`)

func iterBddNames(text string, php bool, inCode func(int) bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range iterBddCalls(text, php, inCode) {
		if !seen[c.name] {
			seen[c.name] = true
			out = append(out, c.name)
		}
	}
	return out
}

// ---- per-language iterators ----

type namedAfter struct {
	name  string
	after int
}

var (
	rePHPFunc    = regexp.MustCompile(`(?i)function` + sc + `+&?` + sc + `*(test` + wc + `*)` + sc + `*\(`)
	rePHPClass   = regexp.MustCompile(`class` + sc + `+` + wc + `+[^;{]*\{`)
	rePHPAttr    = regexp.MustCompile(`#` + sc + `*\[` + sc + `*(?:\\?PHPUnit\\Framework\\Attributes\\)?Test` + sc + `*\][^{;}]{0,300}function` + sc + `+&?` + sc + `*(` + wc + `+)` + sc + `*\(`)
	rePHPDoc     = regexp.MustCompile(`(?is)@test\b.*?\*/` + sc + `*(?:(?:public|protected|private|static|final|abstract)` + sc + `+)*function` + sc + `+&?` + sc + `*(` + wc + `+)` + sc + `*\(`)
	reRustFn     = regexp.MustCompile(`#` + sc + `*\[` + sc + `*(?:` + wc + `+::)*test(?:` + sc + `*\([^\]]*\))?` + sc + `*\](?:` + sc + `*#` + sc + `*\[[^\]]+\])*` + sc + `*(?:pub(?:\([^)]*\))?` + sc + `+)?(?:async` + sc + `+)?fn` + sc + `+(` + wc + `+)` + sc + `*\(`)
	reShTest     = regexp.MustCompile(`(?m)^[ \t]*(?:function[ \t]+(test` + wc + `*)(?:` + sc + `*\(` + sc + `*\))?|(test` + wc + `*)` + sc + `*\(` + sc + `*\))` + sc + `*\{`)
	reSwiftAttr  = regexp.MustCompile("@[ \\t]*(?:`?Testing`?[ \\t\\r\\n]*\\.[ \\t\\r\\n]*)?`?Test`?")
	reSwiftMod   = regexp.MustCompile(`^(?:public|package|internal|private|fileprivate|open|static|class|final|nonisolated|override|mutating|dynamic|required)\b`)
	reSwiftOther = regexp.MustCompile("^@[ \\t]*`?" + wc + "+`?(?:[ \\t\\r\\n]*\\.[ \\t\\r\\n]*`?" + wc + "+`?)*")
	reSwiftFn    = regexp.MustCompile("^func[ \\t\\r\\n]+(?:`(" + wc + "+)`|(" + wc + "+))[ \\t\\r\\n]*(?:<[^>{]*>)?[ \\t\\r\\n]*\\(")
	reSwiftXC    = regexp.MustCompile("(?:(?:@" + wc + `+(?:\([^)\n]*\))?|public|package|internal|private|fileprivate|open|final|nonisolated|override)` + sc + `+)*func` + sc + "+(?:`(test" + wc + "*)`|(test" + wc + "*))" + sc + `*(\()` + sc + `*\)`)
)

func (m *Memo) iterPHPTests(text string) []namedAfter {
	masked := m.MaskLockNoncode(text, MaskOpts{HashComments: true, Heredocs: true})
	seen := map[string]bool{}
	var out []namedAfter
	add := func(name string, after int) {
		if !seen[name] {
			seen[name] = true
			out = append(out, namedAfter{name, after})
		}
	}
	for _, cm := range scanAll(rePHPClass, masked, wordStart(masked)) {
		start := cm[1] - 1
		end := matchingJSBrace(masked, start)
		if end < 0 {
			continue
		}
		body, orig := masked[start:end+1], text[start:end+1]
		for _, fn := range scanAll(rePHPFunc, body, wordStart(body)) {
			add(body[fn[2]:fn[3]], start+fn[1])
		}
		for _, fn := range scanAll(rePHPAttr, body, nil) {
			add(body[fn[2]:fn[3]], start+fn[1])
		}
		for _, fn := range scanAll(rePHPDoc, orig, nil) {
			add(orig[fn[2]:fn[3]], start+fn[1])
		}
	}
	return out
}

func (m *Memo) iterRustTests(text string) []namedAfter {
	masked := m.MaskLockNoncode(text, MaskOpts{RustRaw: true})
	seen := map[string]bool{}
	var out []namedAfter
	for _, m := range reRustFn.FindAllStringSubmatchIndex(masked, -1) {
		name := masked[m[2]:m[3]]
		if !seen[name] {
			seen[name] = true
			out = append(out, namedAfter{name, m[1]})
		}
	}
	return out
}

func (m *Memo) iterShTests(text string) []namedAfter {
	masked := m.MaskLockNoncode(text, MaskOpts{HashComments: true})
	seen := map[string]bool{}
	var out []namedAfter
	for _, m := range reShTest.FindAllStringSubmatchIndex(masked, -1) {
		s, e := m[2], m[3]
		if s < 0 {
			s, e = m[4], m[5]
		}
		name := masked[s:e]
		if !seen[name] {
			seen[name] = true
			out = append(out, namedAfter{name, m[1] - 1})
		}
	}
	return out
}

func (m *Memo) iterSwiftTests(text string) []namedAfter {
	masked := m.MaskLockNoncode(text, MaskOpts{Swift: true})
	type found struct {
		at         int
		name       string
		afterParen int
	}
	var all []found
	for _, attr := range reSwiftAttr.FindAllStringIndex(masked, -1) {
		// (?![\w`]) after the match
		if attr[1] < len(masked) {
			r, _ := utf8.DecodeRuneInString(masked[attr[1]:])
			if isWordRune(r) || r == '`' {
				continue
			}
		}
		i := attr[1]
		bad := false
		for {
			for i < len(masked) && isASCIISpaceNL(masked[i]) {
				i++
			}
			if strings.HasPrefix(masked[i:], "(") {
				e := swiftBalancedParensEnd(masked, i)
				if e < 0 {
					bad = true
					break
				}
				i = e
				continue
			}
			if m := reSwiftOther.FindStringIndex(masked[i:]); m != nil {
				i += m[1]
				continue
			}
			if m := reSwiftMod.FindStringIndex(masked[i:]); m != nil && !(i+m[1] < len(masked) && isWordByteRune(masked, i+m[1])) {
				i += m[1]
				continue
			}
			break
		}
		if bad {
			continue
		}
		if fn := reSwiftFn.FindStringSubmatchIndex(masked[i:]); fn != nil {
			s, e := fn[2], fn[3]
			if s < 0 {
				s, e = fn[4], fn[5]
			}
			all = append(all, found{attr[0], masked[i+s : i+e], i + fn[1]})
		}
	}
	okStart := func(s int) bool {
		if s == 0 {
			return true
		}
		r, _ := utf8.DecodeLastRuneInString(masked[:s])
		return !(isWordRune(r) || r == '`' || r == '.')
	}
	for _, fn := range scanAll(reSwiftXC, masked, okStart) {
		s, e := fn[2], fn[3]
		if s < 0 {
			s, e = fn[4], fn[5]
		}
		all = append(all, found{fn[0], masked[s:e], fn[7]})
	}
	// sorted(found): by (start, name, after_paren)
	for a := 1; a < len(all); a++ {
		for b := a; b > 0; b-- {
			x, y := all[b-1], all[b]
			if x.at > y.at || x.at == y.at && (x.name > y.name || x.name == y.name && x.afterParen > y.afterParen) {
				all[b-1], all[b] = y, x
			} else {
				break
			}
		}
	}
	declared := map[int]bool{}
	var out []namedAfter
	for _, f := range all {
		if declared[f.afterParen] {
			continue
		}
		declared[f.afterParen] = true
		out = append(out, namedAfter{f.name, f.afterParen})
	}
	return out
}
