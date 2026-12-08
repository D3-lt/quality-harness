package testlookup

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Span is a half-open range of code point offsets.
type Span struct{ Start, End int }

type PyIn struct{ Text string }

type PyOut struct {
	// Names are the functions whose name starts with "test", in ast.walk order, duplicates kept.
	Names []string
	// Bodies maps a function name to the span of its first body: from the start of the first
	// body statement's line to the start of the line after the last body statement.
	Bodies map[string]Span
	// Parsed is true when the text read as Python (a text that did not has empty Names and Bodies).
	Parsed bool
}

// logicalLine is one Python statement line: physical lines joined by brackets, backslashes and
// multi-line strings. Blank lines and comment-only lines are not logical lines.
type logicalLine struct {
	startLn, endLn int // 0-based physical lines
	indent         int
	startIdx       int // rune index of the first character after the indent
	word           string
	kind           string // def class if elif else for while with try except finally match case, or ""
	colon          bool   // a colon at bracket depth 0
	inline         bool   // code follows that colon on the logical line
	inlineLn       int
	defName        string
	decorator      bool
}

var pyHeaders = map[string]bool{"def": true, "class": true, "if": true, "elif": true, "else": true, "for": true,
	"while": true, "with": true, "try": true, "except": true, "finally": true, "match": true, "case": true}

// lexPython cuts the text into logical lines; ok=false when Python would refuse the file for
// a reason visible here (unterminated string, unbalanced bracket).
func lexPython(r []rune) ([]logicalLine, bool) {
	n := len(r)
	isNL := func(c rune) bool { return c == '\n' || c == '\r' }
	eol := func(i int) int {
		if r[i] == '\r' && i+1 < n && r[i+1] == '\n' {
			return i + 2
		}
		return i + 1
	}
	var out []logicalLine
	ln, i := 0, 0
	for i < n {
		col, j := 0, i
		for j < n {
			c := r[j]
			if c == ' ' {
				col++
			} else if c == '\t' {
				col = (col/8 + 1) * 8
			} else if c == '\f' {
				col = 0
			} else {
				break
			}
			j++
		}
		if j >= n {
			break
		}
		if isNL(r[j]) {
			i = eol(j)
			ln++
			continue
		}
		if r[j] == '#' {
			for j < n && !isNL(r[j]) {
				j++
			}
			if j < n {
				j = eol(j)
				ln++
			}
			i = j
			continue
		}
		l := logicalLine{startLn: ln, indent: col, startIdx: j, decorator: r[j] == '@'}
		k := j
		for k < n && isWordRune(r[k]) {
			k++
		}
		l.word = string(r[j:k])
		mark := func() {
			if l.colon && !l.inline {
				l.inline, l.inlineLn = true, ln
			}
		}
		depth, ended := 0, false
		i = j
		for i < n && !ended {
			c := r[i]
			switch {
			case c == '#':
				for i < n && !isNL(r[i]) {
					i++
				}
			case c == '\'' || c == '"':
				mark()
				if i+2 < n && r[i+1] == c && r[i+2] == c {
					i += 3
					closed := false
					for i < n {
						if r[i] == '\\' {
							i++
							if i < n {
								if isNL(r[i]) {
									ln++
									i = eol(i)
								} else {
									i++
								}
							}
							continue
						}
						if isNL(r[i]) {
							ln++
							i = eol(i)
							continue
						}
						if r[i] == c && i+2 < n && r[i+1] == c && r[i+2] == c {
							i += 3
							closed = true
							break
						}
						i++
					}
					if !closed {
						return nil, false
					}
				} else {
					i++
					closed := false
					for i < n {
						ch := r[i]
						if ch == '\\' {
							i++
							if i < n {
								if isNL(r[i]) {
									ln++
									i = eol(i)
								} else {
									i++
								}
							}
							continue
						}
						if isNL(ch) {
							break
						}
						i++
						if ch == c {
							closed = true
							break
						}
					}
					if !closed {
						return nil, false
					}
				}
			case c == '\\' && i+1 < n && isNL(r[i+1]):
				i++
				ln++
				i = eol(i)
			case c == '(' || c == '[' || c == '{':
				mark()
				depth++
				i++
			case c == ')' || c == ']' || c == '}':
				mark()
				depth--
				if depth < 0 {
					return nil, false
				}
				i++
			case isNL(c):
				if depth == 0 {
					l.endLn = ln
					i = eol(i)
					ln++
					ended = true
				} else {
					ln++
					i = eol(i)
				}
			case c == ':' && depth == 0 && !l.colon && !(i+1 < n && r[i+1] == '='):
				l.colon = true
				i++
			default:
				if !pyIsSpace(c) {
					mark()
				}
				i++
			}
		}
		if !ended {
			if depth != 0 {
				return nil, false
			}
			l.endLn = ln
		}
		classify(r, &l)
		out = append(out, l)
	}
	return out, true
}

func readWord(r []rune, p int) (string, int) {
	q := p
	for q < len(r) && isWordRune(r[q]) {
		q++
	}
	return string(r[p:q]), q
}

func skipSpaces(r []rune, p int) int {
	for p < len(r) && (r[p] == ' ' || r[p] == '\t' || r[p] == '\f') {
		p++
	}
	return p
}

// classify sets kind and defName from the first words of the line.
func classify(r []rune, l *logicalLine) {
	kw := l.word
	p := l.startIdx + utf8.RuneCountInString(kw)
	if kw == "async" {
		q := skipSpaces(r, p)
		w, end := readWord(r, q)
		if q > p && (w == "def" || w == "for" || w == "with") {
			kw, p = w, end
		}
	}
	if !pyHeaders[kw] || !l.colon {
		return
	}
	if kw == "def" {
		q := skipSpaces(r, p)
		name, end := readWord(r, q)
		if q == p || name == "" || (name[0] >= '0' && name[0] <= '9') {
			return
		}
		if e := skipSpaces(r, end); e < len(r) && (r[e] == '(' || r[e] == '[') {
			l.kind, l.defName = "def", name
		}
		return
	}
	l.kind = kw
}

type pyDef struct {
	name           string
	level          int
	startLn, endLn int
}

type pyParser struct {
	ls   []logicalLine
	pos  int
	defs []pyDef
	bad  bool
}

// block parses the statements at one indent. level is the ast depth of those statements.
func (p *pyParser) block(indent, level int, parent string) {
	chain, fam := 0, ""
	for p.pos < len(p.ls) && !p.bad {
		l := p.ls[p.pos]
		if l.indent < indent {
			return
		}
		if l.indent > indent {
			p.bad = true
			return
		}
		p.pos++
		kind := l.kind
		hasBlock := kind != "" && !l.inline
		if kind == "case" && parent != "match" {
			kind = ""
		}
		if kind == "match" && !(hasBlock && p.pos < len(p.ls) && p.ls[p.pos].indent > l.indent && p.ls[p.pos].word == "case") {
			kind = ""
		}
		childLevel := level + 1
		switch kind {
		case "if":
			chain, fam = 0, "if"
		case "elif":
			chain++
			childLevel = level + 1 + chain
		case "else":
			if fam == "if" {
				childLevel = level + 1 + chain
			}
			fam = ""
		case "for", "while":
			fam = "loop"
		case "try":
			fam = "try"
		case "except":
			childLevel = level + 2
		case "finally":
		default:
			chain, fam = 0, ""
		}
		idx := -1
		if kind == "def" {
			idx = len(p.defs)
			p.defs = append(p.defs, pyDef{name: l.defName, level: level})
		}
		startLn, endLn := l.inlineLn, l.endLn
		if kind != "" && !l.inline {
			if p.pos >= len(p.ls) || p.ls[p.pos].indent <= l.indent {
				p.bad = true
				return
			}
			first := p.pos
			p.block(p.ls[first].indent, childLevel, kind)
			if p.bad {
				return
			}
			// ast gives a decorated def the line of `def`, not of its first decorator.
			for first+1 < p.pos && p.ls[first].decorator {
				first++
			}
			startLn, endLn = p.ls[first].startLn, p.ls[p.pos-1].endLn
		}
		if idx >= 0 {
			p.defs[idx].startLn, p.defs[idx].endLn = startLn, endLn
		}
	}
}

// PythonFunctions is _python_functions without ast: see the package comment for what it keeps.
func PythonFunctions(in PyIn) PyOut {
	empty := PyOut{Names: []string{}, Bodies: map[string]Span{}}
	lines, ok := lexPython([]rune(in.Text))
	if !ok {
		return empty
	}
	if len(lines) == 0 {
		return empty
	}
	p := &pyParser{ls: lines}
	if lines[0].indent != 0 {
		return empty
	}
	p.block(0, 1, "")
	if p.bad || p.pos < len(lines) {
		return empty
	}
	offsets := []int{0}
	for _, line := range pySplitLines(in.Text, true) {
		offsets = append(offsets, offsets[len(offsets)-1]+utf8.RuneCountInString(line))
	}
	at := func(k int) int { return offsets[min(k, len(offsets)-1)] }
	sort.SliceStable(p.defs, func(a, b int) bool { return p.defs[a].level < p.defs[b].level })
	out := empty
	out.Parsed = true
	for _, d := range p.defs {
		if strings.HasPrefix(d.name, "test") {
			out.Names = append(out.Names, d.name)
		}
		if _, seen := out.Bodies[d.name]; !seen {
			out.Bodies[d.name] = Span{Start: at(d.startLn), End: at(d.endLn + 1)}
		}
	}
	return out
}
