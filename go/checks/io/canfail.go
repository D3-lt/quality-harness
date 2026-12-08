package checksio

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"adrlint/report"
	"adrlint/testlookup"
)

// check_tests_can_fail and check_named_tests_are_run (adr-lint 5991 and 6284).

// TestsCanFailIn is check_tests_can_fail's input. Record is the repository-relative record path ("" for none).
type TestsCanFailIn struct {
	World  World
	Tasks  []Task
	Readme string
	Record string
	Errors *report.Findings
}

// TestsCanFailOut returns the collector.
type TestsCanFailOut struct{ Findings *report.Findings }

var plainCalls = map[string]bool{"if": true, "while": true, "for": true, "return": true, "print": true, "len": true, "range": true, "str": true, "int": true}

// CheckTestsCanFail is check_tests_can_fail: a test named by a done task must contain a failure path.
func CheckTestsCanFail(in TestsCanFailIn) TestsCanFailOut {
	errs := collector(in.Errors)
	w := in.World
	if in.Readme == "" || w.Root == "" {
		return TestsCanFailOut{Findings: errs}
	}
	tasks := newTaskSet(in.Tasks)
	frozen := in.Record != "" && w.recordIsFrozen(in.Record)
	done := map[string]bool{}
	for _, t := range claimedDoneIDs(in.Readme, tasks) {
		done[t] = true
	}
	lookup := GoTestLookup{World: w}
	for _, tid := range evidencedTaskIDs(tasks, in.Readme) {
		inf, ok := tasks.get(tid)
		if !ok || inf.Human {
			continue
		}
		for _, ref := range inf.Tests {
			name, rel := ref.Name, ref.Rel
			spaced := !identifierTestName(name) && jsTestFileRe.MatchString(rel)
			if !spaced && !identifierTestName(name) {
				continue
			}
			f, found := w.resolveTestFile(rel)
			if !found || f.IsDir {
				continue
			}
			raw, readable := w.readTestSource(f)
			if !readable {
				continue
			}
			suffix := pySuffix(pathName(f.Abs))
			py, php, swift, rust := suffix == ".py", suffix == ".php", suffix == ".swift", suffix == ".rs"
			text := raw
			if py {
				text = w.Lookup().CodeOnly(raw, true, false, false)
			}
			var body string
			if testlookup.IsJSFamily(suffix) {
				status, can := w.Lookup().JSBodyCanFail(raw, name, suffix)
				if status == "unproven" {
					base := pathName(f.Abs)
					own := (name == pyStem(base) || name == base) && w.namesItsOwnFile(lookup, f, raw)
					if (spaced || own) && w.Lookup().JSTitleExists(raw, name, suffix) == "found" {
						unprovenTest(errs, inf, tid, name, rel, done[tid], frozen, false)
					}
				}
				if status != "found" || can {
					continue
				}
				_, body, _ = w.Lookup().JSCodeBody(raw, name, suffix)
			} else {
				b := w.Lookup().TestBody(testlookup.TestBodyIn{Text: text, Name: name, Python: py, PHP: php, Swift: swift, Rust: rust})
				if !b.OK {
					continue
				}
				body = w.Lookup().CodeOnly(b.Body, py, swift, rust)
				if !testlookup.HasFailCall(body) {
					for _, callee := range testlookup.CalleeNames(body) {
						h := w.Lookup().TestBody(testlookup.TestBodyIn{Text: text, Name: callee, Python: py, PHP: php, Swift: swift, Rust: rust})
						if h.OK && h.Body != "" && testlookup.HasFailCall(h.Body) {
							body += h.Body
							break
						}
					}
				}
			}
			if testlookup.HasFailCall(body) {
				continue
			}
			var calls []string
			for _, c := range testlookup.CalledNames(body) {
				if !plainCalls[c] {
					calls = append(calls, c)
				}
			}
			file := inf.fileName()
			if len(calls) > 0 {
				errs.Advise(fmt.Sprintf("%s: %s names `%s`, and no failure call was recognised in its body or in a same-file helper it hands the test handle to. It calls `%s`, and a call that raises fails a test just as an assertion does — so whether this test can go red is UNPROVEN here, not disproven. If it genuinely asserts nothing, give it one", file, tid, name, calls[0]))
				continue
			}
			msg := fmt.Sprintf("%s: %s is marked done and names `%s`, and its body calls nothing and asserts nothing — there is no path by which it can go red, so a green run of it proves nothing", file, tid, name)
			if spaced {
				errs.Advise(msg)
			} else {
				errs.Append(msg)
			}
		}
	}
	return TestsCanFailOut{Findings: errs}
}

// ---- check_named_tests_are_run ----

// NamedTestsRunIn is check_named_tests_are_run's input.
type NamedTestsRunIn struct {
	Tasks  []Task
	Readme string
	Errors *report.Findings
}

// NamedTestsRunOut returns the collector.
type NamedTestsRunOut struct{ Findings *report.Findings }

var narrowingFlags = []string{"--run", "-run", "--filter", "-k", "--name"}

func isWordish(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// inFlagBefore is [\w./-] for the character before a flag.
func inFlagBefore(r rune) bool { return isWordish(r) || r == '.' || r == '/' || r == '-' }

var reDollarVarEnd = regexp.MustCompile(`\$(?:\{[\p{L}\p{N}_]+\}|[\p{L}\p{N}_]+)$`)

// flagStart is FLAG_START at p: the previous character is not [\w./-], or a $NAME / ${NAME} ends right there.
func flagStart(s string, p int) bool {
	if p == 0 {
		return true
	}
	if r, _ := utf8.DecodeLastRuneInString(s[:p]); !inFlagBefore(r) {
		return true
	}
	return reDollarVarEnd.MatchString(s[:p])
}

// narrowingAt is FLAG_START(--run|-run|--filter|-k|--name)(?!\w) at p: the flag matched, "" for none.
func narrowingAt(s string, p int) string {
	if s[p] != '-' || !flagStart(s, p) {
		return ""
	}
	for _, f := range narrowingFlags {
		if strings.HasPrefix(s[p:], f) {
			if end := p + len(f); end < len(s) {
				if r, _ := utf8.DecodeRuneInString(s[end:]); isWordish(r) {
					continue
				}
			}
			return f
		}
	}
	return ""
}

func narrows(s string) bool {
	for p := 0; p < len(s); p++ {
		if narrowingAt(s, p) != "" {
			return true
		}
	}
	return false
}

var reCargoWord = regexp.MustCompile(`cargo`)

// cargoTestFlagAt is FLAG_START--test[= ] at p.
func cargoTestFlagAt(s string, p int) bool {
	return strings.HasPrefix(s[p:], "--test") && p+6 < len(s) && (s[p+6] == '=' || s[p+6] == ' ') && flagStart(s, p)
}

// cargoNarrows is re.search(r"\bcargo\b.*" + FLAG_START + r"--test[= ]", acc).
func cargoNarrows(acc string) bool {
	for _, line := range strings.Split(acc, "\n") {
		for _, m := range reCargoWord.FindAllStringIndex(line, -1) {
			if !isBoundaryAt(line, m[0]) || !isBoundaryAt(line, m[1]) {
				continue
			}
			// FLAG_START looks behind into the whole text, so test against acc offsets of this line
			for p := m[1]; p < len(line); p++ {
				if cargoTestFlagAt(line, p) {
					return true
				}
			}
		}
	}
	return false
}

func isBoundaryAt(s string, i int) bool {
	before, after := false, false
	if i > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:i])
		before = isWordish(r)
	}
	if i < len(s) {
		r, _ := utf8.DecodeRuneInString(s[i:])
		after = isWordish(r)
	}
	return before != after
}

var rePnpmFilter = regexp.MustCompile(`(\bpnpm\b(?:[^\S\n]+(?:-C|--dir)(?:=\S+|[^\S\n]+\S+)|[^\S\n]+-{1,2}[\w-]+(?:=\S+)?)*?)[^\S\n]+(?:--filter|-F)(?:=\S+|[^\S\n]+\S+)`)

func withoutWorkspaceFilters(acc string) string {
	for {
		next := rePnpmFilter.ReplaceAllString(acc, "${1}")
		if next == acc {
			return acc
		}
		acc = next
	}
}

var reQE = regexp.MustCompile(`\\Q(.*?)\\E`)

// pyEscape is re.escape (Python 3.7+): the characters special in a pattern, space and `#&~-` included.
func pyEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("()[]{}?*+-|^$\\.&~# \t\n\r\v\f", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var reDelimited = regexp.MustCompile(`(?s)^([/#~%])(.*)([/#~%])([imsxuUAD]*)$`)

// unwrapPattern strips a matched delimiter pair plus trailing flags.
func unwrapPattern(pat string) string {
	if m := reDelimited.FindStringSubmatch(pat); m != nil && m[1] == m[3] {
		return m[2]
	}
	return pat
}

var reStemExt = regexp.MustCompile(`\.[A-Za-z0-9]+$`)
var rePytestK = regexp.MustCompile(`\s+(?:and|or|not)\s+|[()]`)

// pyFlagMatch is one `(--run|-run|--filter|-k|--name)[= ]+VALUE` hit.
type flagValue struct {
	flag, value string
	end         int
}

func isFlagValueStart(s string, p int) bool {
	if s[p] != '-' {
		return false
	}
	if p > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:p]); inFlagBefore(r) {
			return false
		}
	}
	return true
}

// flagValues is finditer over `(?<![\w./-])(FLAG)[= ]+(QUOTED|UNQUOTED)`: quoted when quoted is true, else bare values.
func flagValues(acc string, quoted bool) []flagValue {
	var out []flagValue
	for p := 0; p < len(acc); {
		if !isFlagValueStart(acc, p) {
			p++
			continue
		}
		matched := false
		for _, f := range narrowingFlags {
			if !strings.HasPrefix(acc[p:], f) {
				continue
			}
			i := p + len(f)
			j := i
			for j < len(acc) && (acc[j] == '=' || acc[j] == ' ') {
				j++
			}
			if j == i {
				continue
			}
			if quoted {
				if j >= len(acc) || (acc[j] != '"' && acc[j] != '\'') {
					continue
				}
				q := acc[j]
				if j+1 >= len(acc) || acc[j+1] == '\n' {
					continue
				}
				end := -1
				for k := j + 2; k < len(acc) && acc[k] != '\n'; k++ {
					if acc[k] == q {
						end = k
						break
					}
				}
				if end < 0 {
					continue
				}
				out = append(out, flagValue{f, acc[j+1 : end], end + 1})
				p = end + 1
				matched = true
			} else {
				k := j
				for k < len(acc) {
					r, sz := utf8.DecodeRuneInString(acc[k:])
					if r == '\'' || r == '"' || strings.ContainsRune(" \t\n\r\v\f\x1c\x1d\x1e\x1f\u0085   ", r) {
						break
					}
					k += sz
				}
				if k == j {
					continue
				}
				out = append(out, flagValue{f, acc[j:k], k})
				p = k
				matched = true
			}
			break
		}
		if !matched {
			p++
		}
	}
	return out
}

// filterRes keeps the -run/-k patterns of one check compiled: the same pattern is asked once per cited test.
type filterRes map[string]struct {
	re  *regexp.Regexp
	err error
}

func (r filterRes) compile(pat string) (*regexp.Regexp, error) {
	if c, ok := r[pat]; ok {
		return c.re, c.err
	}
	re, err := regexp.Compile(pat)
	r[pat] = struct {
		re  *regexp.Regexp
		err error
	}{re, err}
	return re, err
}

// selectedByFilter is selected_by_filter: would the Acceptance command's filter run this test?
func selectedByFilter(res filterRes, acc, name, rel string) bool {
	candidates := []string{name}
	if rel != "" {
		base := strings.ReplaceAll(rel, "\\", "/")
		base = base[strings.LastIndex(base, "/")+1:]
		if stem := reStemExt.ReplaceAllString(base, ""); stem != "" && stem != name {
			candidates = append(candidates, stem+"::"+name)
		}
	}
	acc = reQE.ReplaceAllStringFunc(acc, func(m string) string {
		return pyEscape(reQE.FindStringSubmatch(m)[1])
	})
	search := func(pat string) (hit, bad bool) {
		re, err := res.compile(pat)
		if err != nil {
			return false, true
		}
		for _, c := range candidates {
			if re.MatchString(c) {
				return true, false
			}
		}
		return false, false
	}
	for _, m := range flagValues(acc, true) {
		pat := unwrapPattern(m.value)
		if hit, bad := search(pat); hit || bad {
			return true
		}
		if m.flag == "-k" {
			for _, tok := range rePytestK.Split(pat, -1) {
				if tok == "" {
					continue
				}
				for _, c := range candidates {
					if strings.Contains(c, tok) {
						return true
					}
				}
			}
		}
	}
	for _, m := range flagValues(acc, false) {
		if hit, bad := search(unwrapPattern(m.value)); hit || bad {
			return true
		}
	}
	return false
}

var (
	reSegments = regexp.MustCompile(`&&|\|\||;|\||\n`)
	reCd       = regexp.MustCompile(`(?:^|&&|\|\||;|\n)\s*cd\s`)
	runners    = []struct {
		re       *regexp.Regexp
		suffixes []string
	}{
		{regexp.MustCompile(`^\s*(?:\w+=\S*\s+)*go\s+test\b`), []string{".go"}},
		{regexp.MustCompile(`^\s*(?:\w+=\S*\s+)*(?:pytest|py\.test|python3?\s+-m\s+(?:pytest|unittest))\b`), []string{".py"}},
		{regexp.MustCompile(`^\s*(?:\w+=\S*\s+)*(?:(?:vendor/bin/)?phpunit|php\s+artisan\s+test)\b`), []string{".php"}},
	}
	reCargo = regexp.MustCompile(`^\s*(?:\w+=\S*\s+)*cargo\s+(?:test|nextest\s+run)\b`)
)

func normTarget(t string) string { return strings.TrimPrefix(t, "./") }

func posixParent(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "."
	}
	if i == 0 {
		return "/"
	}
	return path[:i]
}

func selectorRuns(parts []string, name string) bool {
	last := strings.SplitN(parts[len(parts)-1], "[", 2)[0]
	nm := strings.Split(strings.ReplaceAll(name, "::", "."), ".")
	return last == nm[len(nm)-1] || !strings.HasPrefix(last, "test")
}

// unfilteredRunnerRuns is unfiltered_runner_runs.
func unfilteredRunnerRuns(acc, rel string, name string, hasName bool) bool {
	path := strings.ReplaceAll(rel, "\\", "/")
	path = strings.TrimPrefix(path, "./")
	suffix := strings.ToLower(pySuffix(path[strings.LastIndex(path, "/")+1:]))
	if suffix == "" {
		return false
	}
	for _, segment := range reSegments.Split(acc, -1) {
		if narrows(segment) {
			continue
		}
		var end = -1
		for _, r := range runners {
			for _, s := range r.suffixes {
				if s == suffix {
					if m := r.re.FindStringIndex(segment); m != nil {
						end = m[1]
					}
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			continue
		}
		var args []string
		for _, a := range strings.Fields(segment[end:]) {
			if !strings.HasPrefix(a, "-") {
				args = append(args, strings.Trim(a, `'"`))
			}
		}
		if suffix == ".go" {
			if len(args) == 0 {
				if !strings.Contains(path, "/") || reCd.MatchString(acc) {
					return true
				}
				continue
			}
			for _, arg := range args {
				target := strings.TrimRight(arg, "/")
				if target == "..." || target == "./..." {
					return true
				}
				if strings.HasSuffix(target, "/...") {
					if strings.HasPrefix(path, normTarget(target[:len(target)-4])+"/") {
						return true
					}
				} else if path == normTarget(target) || posixParent(path) == func() string {
					if n := normTarget(target); n != "" {
						return n
					}
					return "."
				}() {
					return true
				}
			}
			continue
		}
		if len(args) == 0 {
			return true
		}
		for _, arg := range args {
			target, selector, hasSel := strings.Cut(arg, "::")
			base := normTarget(strings.TrimRight(target, "/"))
			if hasSel {
				if path == base && hasName && selectorRuns(strings.Split(selector, "::"), name) {
					return true
				}
				continue
			}
			if path == base || strings.HasPrefix(path, base+"/") {
				return true
			}
			if suffix == ".py" && !strings.Contains(base, "/") {
				stem := strings.ReplaceAll(path[:len(path)-3], "/", ".")
				if base == stem || (strings.HasPrefix(base, stem+".") && hasName && selectorRuns(strings.Split(base[len(stem)+1:], "."), name)) {
					return true
				}
			}
		}
	}
	return false
}

var reCargoBinary = regexp.MustCompile(`^--test[= ]+['"]?([^\s'"]+)`)

// cargoRuns is cargo_runs.
func cargoRuns(acc, rel string) bool {
	path := strings.ReplaceAll(rel, "\\", "/")
	if !strings.HasSuffix(path, ".rs") {
		return false
	}
	for _, segment := range reSegments.Split(acc, -1) {
		if !reCargo.MatchString(segment) {
			continue
		}
		var binaries []string
		for p := 0; p < len(segment); p++ {
			if cargoTestFlagAt(segment, p) {
				if m := reCargoBinary.FindStringSubmatch(segment[p:]); m != nil {
					binaries = append(binaries, m[1])
				}
			}
		}
		if len(binaries) == 0 {
			return true
		}
		for _, b := range binaries {
			if strings.HasSuffix(path, "tests/"+b+".rs") || strings.Contains(path, "tests/"+b+"/") {
				return true
			}
		}
	}
	return false
}

// CheckNamedTestsAreRun is check_named_tests_are_run: a test the Tests table names must be selected by the Acceptance command.
func CheckNamedTestsAreRun(in NamedTestsRunIn) NamedTestsRunOut {
	errs := collector(in.Errors)
	tasks := newTaskSet(in.Tasks)
	res := filterRes{}
	done := claimedDoneIDs(in.Readme, tasks)
	for _, tid := range done {
		inf, ok := tasks.get(tid)
		if !ok || inf.Human {
			continue
		}
		acc := inf.AccAll
		if acc == "" {
			acc = inf.AccFirst
		}
		acc = withoutWorkspaceFilters(acc)
		if acc == "" || !(narrows(acc) || cargoNarrows(acc)) {
			continue
		}
		for _, ref := range inf.Tests {
			if !identifierTestName(ref.Name) {
				continue
			}
			if !selectedByFilter(res, acc, ref.Name, ref.Rel) && !unfilteredRunnerRuns(acc, ref.Rel, ref.Name, true) && !cargoRuns(acc, ref.Rel) {
				errs.Append(fmt.Sprintf("%s: %s names `%s` in its Tests table, but the Acceptance command's filter does not select it — the row promises a test the gate never runs", testsRowRef(inf, ref.Name, ref.Rel), tid, ref.Name))
			}
		}
	}
	return NamedTestsRunOut{Findings: errs}
}
