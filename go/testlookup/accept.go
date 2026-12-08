package testlookup

import (
	"regexp"
	"sort"
	"strings"
)

var (
	selectionFlags = map[string]bool{"-bench": true, "-fuzz": true, "-json": true, "-list": true, "-run": true, "-skip": true}
	booleanFlags   = map[string]bool{"-failfast": true, "-race": true, "-short": true}

	reGoTestHead = regexp.MustCompile(`\Ago` + spaceCls + `+test`)
	reGoPipeline = regexp.MustCompile(`\Ago` + spaceCls + `+test(.*?)` + spaceCls + `+2>&1` + spaceCls + `*\|` + spaceCls + `*tee` + spaceCls + `+(.+)\z`)
	rePartChars  = regexp.MustCompile(`\A[A-Za-z0-9_.-]+\z`)
	reDevice     = regexp.MustCompile(`\A(?:aux|con|nul|prn|com[1-9]|lpt[1-9])\z`)
	rePassMarker = regexp.MustCompile(`\APASS: (Test[A-Za-z_][A-Za-z0-9_]*)\z`)
)

// matchGoTest is re.match(r"^go\s+test\b", s).
func matchGoTest(s string) bool {
	loc := reGoTestHead.FindStringIndex(s)
	if loc == nil {
		return false
	}
	rest := []rune(s[loc[1]:])
	return len(rest) == 0 || !isWordRune(rest[0])
}

// literalShellChain is _literal_shell_chain: top-level commands joined only by `&&`, or ok=false.
func literalShellChain(acc string) ([]string, bool) {
	var lines []string
	for _, line := range pySplitLines(acc, false) {
		if pyStrip(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 0 && pyStrip(lines[0]) == "set -o pipefail" {
		lines = lines[1:]
	}
	text := []rune(strings.Join(lines, "\n"))
	if len(text) == 0 {
		return nil, false
	}
	var commands []string
	var current []rune
	var quote rune
	escaped := false
	startsWith := func(i int, s string) bool { return hasRunePrefix(text[i:], s) }
	for i := 0; i < len(text); {
		c := text[i]
		if quote == '\'' {
			current = append(current, c)
			if c == '\'' {
				quote = 0
			}
			i++
			continue
		}
		if quote == '"' {
			switch {
			case escaped:
				current = append(current, c)
				escaped = false
			case c == '\\':
				current = append(current, c)
				escaped = true
			case c == '"':
				current = append(current, c)
				quote = 0
			case c == '$' || c == '`':
				return nil, false
			default:
				current = append(current, c)
			}
			i++
			continue
		}
		switch {
		case c == '\'' || c == '"':
			quote = c
			current = append(current, c)
		case startsWith(i, "2>&1"):
			current = append(current, []rune("2>&1")...)
			i += 3
		case strings.ContainsRune("$`;(){}#*?", c):
			return nil, false
		case c == '\\':
			return nil, false
		case c == '|':
			if startsWith(i, "||") {
				return nil, false
			}
			current = append(current, c)
		case c == '&':
			if !startsWith(i, "&&") {
				return nil, false
			}
			command := pyStrip(string(current))
			if command == "" || strings.Contains(command, "\n") {
				return nil, false
			}
			commands = append(commands, command)
			current = nil
			i++
		default:
			current = append(current, c)
		}
		i++
	}
	command := pyStrip(string(current))
	if quote != 0 || escaped || command == "" || strings.Contains(command, "\n") {
		return nil, false
	}
	commands = append(commands, command)
	if commands[0] == "set -o pipefail" {
		commands = commands[1:]
	}
	return commands, len(commands) > 0
}

// Scope is one literal package pattern: its text, its directory parts and whether it ends in `...`.
type Scope struct {
	Display   string
	Parts     []string
	Recursive bool
}

// goPackageScope is _go_package_scope.
func goPackageScope(token string) (Scope, bool) {
	if token == "." {
		return Scope{Display: token, Parts: []string{}}, true
	}
	if !strings.HasPrefix(token, "./") || token == "./" {
		return Scope{}, false
	}
	parts := posixParts(token[2:])
	if len(parts) == 0 {
		return Scope{}, false
	}
	for _, p := range parts {
		if p == ".." {
			return Scope{}, false
		}
	}
	recursive := parts[len(parts)-1] == "..."
	for _, p := range parts[:len(parts)-1] {
		if p == "..." {
			return Scope{}, false
		}
	}
	base := parts
	if recursive {
		base = parts[:len(parts)-1]
	}
	for _, p := range base {
		if !rePartChars.MatchString(p) {
			return Scope{}, false
		}
	}
	return Scope{Display: token, Parts: append([]string{}, base...), Recursive: recursive}, true
}

// ordinaryOutputSink is _ordinary_output_sink.
func ordinaryOutputSink(sink string) bool {
	normal := strings.ReplaceAll(sink, "\\", "/")
	if normal == "" {
		return false
	}
	for _, p := range []string{"-", "~", "/dev/", "/proc/self/fd/"} {
		if strings.HasPrefix(normal, p) {
			return false
		}
	}
	if strings.ContainsAny(normal, "|><") {
		return false
	}
	leaf := normal[strings.LastIndex(normal, "/")+1:]
	if leaf == "" || leaf == "." || leaf == ".." {
		return false
	}
	if i := strings.Index(leaf, "."); i >= 0 {
		leaf = leaf[:i]
	}
	return !reDevice.MatchString(casefold(strings.TrimRight(leaf, ":")))
}

type MarkerIn struct{ Pattern string }
type MarkerOut struct {
	Marker string
	OK     bool
}

// GoPassMarker is _go_pass_marker: `PASS: TestName` exactly, or not ok.
func GoPassMarker(in MarkerIn) MarkerOut {
	m := rePassMarker.FindStringSubmatch(in.Pattern)
	if m == nil {
		return MarkerOut{}
	}
	return MarkerOut{Marker: m[1], OK: true}
}

// grepRejectsNoTestFiles is _grep_rejects_no_test_files.
func grepRejectsNoTestFiles(option, pattern string) bool {
	if option == "-qF" {
		return pattern == "no test files" || pattern == "[no test files]"
	}
	return pattern == "no test files" || pattern == `\[no test files\]`
}

// shlexSplit is shlex.split(s, posix=True); ok=false is Python's ValueError.
func shlexSplit(s string) ([]string, bool) {
	const (
		between = iota
		word
		single
		double
		esc
	)
	var tokens []string
	var cur []rune
	state, escFrom := between, word
	for _, c := range s {
		switch state {
		case between:
			switch {
			case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			case c == '\\':
				escFrom, state = word, esc
			case c == '\'':
				state = single
			case c == '"':
				state = double
			default:
				cur = append(cur[:0], c)
				state = word
			}
		case word:
			switch {
			case c == ' ' || c == '\t' || c == '\r' || c == '\n':
				tokens = append(tokens, string(cur))
				cur, state = cur[:0], between
			case c == '\'':
				state = single
			case c == '"':
				state = double
			case c == '\\':
				escFrom, state = word, esc
			default:
				cur = append(cur, c)
			}
		case single:
			if c == '\'' {
				state = word
			} else {
				cur = append(cur, c)
			}
		case double:
			switch c {
			case '"':
				state = word
			case '\\':
				escFrom, state = double, esc
			default:
				cur = append(cur, c)
			}
		case esc:
			if escFrom == double && c != '\\' && c != '"' {
				cur = append(cur, '\\')
			}
			cur = append(cur, c)
			state = word
			if escFrom == double {
				state = double
			}
		}
	}
	switch state {
	case single, double, esc:
		return nil, false
	case word:
		tokens = append(tokens, string(cur))
	}
	return tokens, true
}

// GoFence is the one acceptance shape the lint understands.
type GoFence struct {
	Scopes             []Scope
	Required           []string
	RejectsNoTestFiles bool
}

type AcceptIn struct{ Acc string }
type AcceptOut struct {
	Fence GoFence
	// OK is false when the command is not the accepted shape (Python's None).
	OK bool
}

// ParseGoAcceptance is _parse_go_acceptance.
func ParseGoAcceptance(in AcceptIn) AcceptOut {
	chain, ok := literalShellChain(in.Acc)
	if !ok || len(chain) < 2 {
		return AcceptOut{}
	}
	heads := 0
	for _, part := range chain {
		if matchGoTest(part) {
			heads++
		}
	}
	if heads != 1 || !matchGoTest(chain[0]) {
		return AcceptOut{}
	}
	pipe := reGoPipeline.FindStringSubmatch(chain[0])
	if pipe == nil || strings.ContainsAny(pipe[1], "|><") {
		return AcceptOut{}
	}
	argv, ok1 := shlexSplit("go test" + pipe[1])
	sinks, ok2 := shlexSplit(pipe[2])
	if !ok1 || !ok2 || len(argv) < 2 || argv[0] != "go" || argv[1] != "test" || len(sinks) != 1 {
		return AcceptOut{}
	}
	sink := sinks[0]
	if !ordinaryOutputSink(sink) {
		return AcceptOut{}
	}
	var scopes []Scope
	verbose := false
	for _, token := range argv[2:] {
		if scope, ok := goPackageScope(token); ok {
			dup := false
			for _, s := range scopes {
				if s.Display == scope.Display && s.Recursive == scope.Recursive && strings.Join(s.Parts, "/") == strings.Join(scope.Parts, "/") {
					dup = true
				}
			}
			if !dup {
				scopes = append(scopes, scope)
			}
			continue
		}
		if token == "-args" || token == "-exec" || strings.HasPrefix(token, "-args=") || strings.HasPrefix(token, "-exec=") {
			return AcceptOut{}
		}
		if token == "-v" {
			verbose = true
			continue
		}
		flag, _, _ := strings.Cut(token, "=")
		if selectionFlags[flag] {
			return AcceptOut{}
		}
		if booleanFlags[token] {
			continue
		}
		return AcceptOut{}
	}
	if len(scopes) == 0 || !verbose {
		return AcceptOut{}
	}
	required := map[string]bool{}
	rejects := false
	for _, command := range chain[1:] {
		words, ok := shlexSplit(command)
		if !ok {
			return AcceptOut{}
		}
		negated := len(words) > 0 && words[0] == "!"
		if negated {
			words = words[1:]
		}
		if len(words) != 4 || words[0] != "grep" || (words[1] != "-q" && words[1] != "-qF" && words[1] != "-qE") {
			return AcceptOut{}
		}
		option, pattern, source := words[1], words[2], words[3]
		if source != sink {
			return AcceptOut{}
		}
		if negated {
			rejects = rejects || grepRejectsNoTestFiles(option, pattern)
			continue
		}
		if m := GoPassMarker(MarkerIn{Pattern: pattern}); m.OK {
			required[m.Marker] = true
		}
	}
	if len(required) == 0 {
		return AcceptOut{}
	}
	names := make([]string, 0, len(required))
	for n := range required {
		names = append(names, n)
	}
	sort.Strings(names)
	return AcceptOut{OK: true, Fence: GoFence{Scopes: scopes, Required: names, RejectsNoTestFiles: rejects}}
}

type SelectsIn struct {
	Scope    Scope
	TestPath string
	// Platform is sys.platform; empty means linux. darwin and win* compare case-insensitively.
	Platform string
}
type SelectsOut struct{ Selects bool }

// GoPackageSelects is _go_package_selects: does the scope contain this test file path.
func GoPackageSelects(in SelectsIn) SelectsOut {
	normal := strings.ReplaceAll(in.TestPath, "\\", "/")
	if strings.HasPrefix(normal, "/") {
		return SelectsOut{}
	}
	parts := posixParts(normal)
	for _, p := range parts {
		if p == ".." {
			return SelectsOut{}
		}
	}
	var dir []string
	if len(parts) > 0 {
		dir = parts[:len(parts)-1]
	}
	pkg := in.Scope.Parts
	if in.Platform == "darwin" || strings.HasPrefix(in.Platform, "win") {
		fold := func(xs []string) []string {
			out := make([]string, len(xs))
			for i, x := range xs {
				out[i] = casefold(x)
			}
			return out
		}
		pkg, dir = fold(pkg), fold(dir)
	}
	if in.Scope.Recursive {
		return SelectsOut{Selects: len(dir) >= len(pkg) && strings.Join(dir[:len(pkg)], "\x00") == strings.Join(pkg, "\x00")}
	}
	return SelectsOut{Selects: len(dir) == len(pkg) && strings.Join(dir, "\x00") == strings.Join(pkg, "\x00")}
}
