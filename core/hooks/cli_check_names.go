package hooks

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	checkTestPath = regexp.MustCompile(`\.(?:test|spec)\.[cm]?[jt]sx?$|(?:^|/)test_[^/]*\.py$|_test\.py$|[^/]Test\.php$|_spec\.rb$`)
	checkJSFile   = regexp.MustCompile(`\.[cm]?[jt]sx?$`)
)

func isCheckTestFile(name string) bool {
	name = strings.ReplaceAll(name, `\`, "/")
	if !strings.HasSuffix(name, "_test.go") {
		return checkTestPath.MatchString(name)
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "testdata" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return false
		}
	}
	return true
}

type checkTests struct{ run, skip []string }

func (t *checkTests) add(name string, skip bool) {
	if skip {
		t.skip = append(t.skip, name)
	} else {
		t.run = append(t.run, name)
	}
}

// Do not infer removals from a partial inventory. Files with dynamic test
// names or ambiguous collection still take part in the file hash comparison.
func checkTestNames(file, text string) *checkTests {
	switch {
	case checkJSFile.MatchString(file):
		return jsCheckNames(text)
	case strings.HasSuffix(file, ".py"):
		return pyCheckNames(text)
	case strings.HasSuffix(file, ".go"):
		return goCheckNames(text)
	}
	return nil
}

func checkCommentOpen(line string) int {
	var quote byte
	for i := 0; i+1 < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '/':
			if line[i+1] == '/' {
				return -1
			}
			if line[i+1] == '*' {
				return i
			}
		}
	}
	return -1
}

func checkCodeLines(text string, js bool) (string, bool) {
	var lines []string
	block := false
	for line := range strings.SplitSeq(text, "\n") {
		if block {
			if _, suffix, ok := strings.Cut(line, "*/"); ok {
				if jsTrim(suffix) != "" {
					return "", false
				}
				block = false
			}
			continue
		}
		s := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(s, "//") || js && strings.HasPrefix(s, "*") {
			continue
		}
		if i := checkCommentOpen(line); i >= 0 && !strings.Contains(line[i+2:], "*/") {
			if jsTrim(line[:i]) != "" {
				return "", false
			}
			block = true
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), !block
}

var (
	jsCheckDefinition = regexp.MustCompile(`(?m)^[ \t]*(?:await[ \t]+)?(test|it)(\.skip|\.todo|\.only)?[ \t]*\([ \t\r\n]*(?:'((?:\\.|[^'\\\r\n])*)'|"((?:\\.|[^"\\\r\n])*)"|\x60((?:\\.|[^\x60\\$])*)\x60)[ \t\r\n]*(,[ \t\r\n]*\{[^{}]*\})?`)
	jsCheckCall       = regexp.MustCompile(`(?:test|it)(?:[ \t]*\.[ \t]*\w+)*(?:[ \t]*\r?\n[ \t\r\n]*)?\(`)
	jsCheckPrefix     = regexp.MustCompile(`[\w$.'"\x60]$`)
	jsCheckHook       = regexp.MustCompile(`^(?:test|it)[ \t]*\.[ \t]*(?:after|afterEach|before|beforeEach|mock)\b`)
	jsCheckSkip       = regexp.MustCompile(`[{,][ \t\r\n]*skip[ \t]*:[ \t]*(?:true|'[^'\r\n]+'|"[^"\r\n]+")[ \t\r\n]*[,}]`)
	jsCheckSkipKey    = regexp.MustCompile(`[{,][ \t\r\n]*skip[ \t]*:`)
	jsCheckEscape     = regexp.MustCompile(`(?s)\\(?:u\{([0-9a-fA-F]+)\}|u([0-9a-fA-F]{4})|x([0-9a-fA-F]{2})|\r\n|.)`)
)

func jsCheckName(name string) string {
	return jsCheckEscape.ReplaceAllStringFunc(name, func(escape string) string {
		s := escape[1:]
		switch s {
		case "\n", "\r\n":
			return ""
		case "n":
			return "\n"
		case "t":
			return "\t"
		case "r":
			return "\r"
		case "b":
			return "\b"
		case "f":
			return "\f"
		case "v":
			return "\v"
		case "0":
			return "\x00"
		}
		if len(s) > 1 && (s[0] == 'u' || s[0] == 'x') {
			n, err := strconv.ParseUint(strings.Trim(s[1:], "{}"), 16, 32)
			if err == nil && n <= utf8.MaxRune {
				return string(rune(n))
			}
		}
		return s
	})
}

func jsCheckNames(text string) *checkTests {
	code, ok := checkCodeLines(text, true)
	if !ok {
		return nil
	}
	calls := make(map[int]bool)
	for _, m := range jsCheckCall.FindAllStringIndex(code, -1) {
		if m[0] > 0 && jsCheckPrefix.MatchString(code[m[0]-1:m[0]]) || jsCheckHook.MatchString(code[m[0]:m[1]]) {
			continue
		}
		calls[m[0]] = true
	}
	definitions := jsCheckDefinition.FindAllStringSubmatchIndex(code, -1)
	if len(definitions) != len(calls) {
		return nil
	}
	names := new(checkTests)
	for _, m := range definitions {
		if !calls[m[2]] {
			return nil
		}
		group := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return code[m[2*i]:m[2*i+1]]
		}
		options := group(6)
		if strings.Contains(options, "...") || len(jsCheckSkipKey.FindAllStringIndex(options, 2)) > 1 {
			return nil
		}
		name := jsCheckName(group(3) + group(4) + group(5))
		names.add(name, group(2) == ".skip" || jsCheckSkip.MatchString(options))
	}
	return names
}

var (
	pyCheckQuote      = regexp.MustCompile(`"""|'''`)
	pyCheckDefinition = regexp.MustCompile(`^[ \t]*(?:async[ \t]+)?def[ \t]+(test\w*)[ \t]*\(`)
	pyCheckSkip       = regexp.MustCompile(`^[ \t]*@pytest\.mark\.skip\b`)
	pyCheckScope      = regexp.MustCompile(`^[ \t]*(?:async[ \t]+)?(def|class)[ \t]+(\w+)`)
)

func pyCheckNames(text string) *checkTests {
	type scope struct {
		indent    int
		testClass bool
	}
	var scopes []scope
	names := new(checkTests)
	skipped := false
	quoted := ""
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if quoted == "" && (trimmed == "" || strings.HasPrefix(trimmed, "#")) {
			continue
		}
		quotedBefore := quoted != ""
		marks := pyCheckQuote.FindAllString(line, -1)
		for _, mark := range marks {
			if quoted == "" {
				quoted = mark
			} else if mark == quoted {
				quoted = ""
			}
		}
		if quotedBefore {
			continue
		}
		if len(marks)%2 != 0 && strings.Contains(line, "#") {
			return nil
		}
		indent := len(line) - len(trimmed)
		for len(scopes) > 0 && scopes[len(scopes)-1].indent >= indent {
			scopes = scopes[:len(scopes)-1]
		}
		if pyCheckSkip.MatchString(line) {
			skipped = true
		}
		if def := pyCheckDefinition.FindStringSubmatch(line); def != nil {
			for _, parent := range scopes {
				if !parent.testClass {
					return nil
				}
			}
			names.add(def[1], skipped)
			skipped = false
		}
		if found := pyCheckScope.FindStringSubmatch(line); found != nil {
			scopes = append(scopes, scope{indent, found[1] == "class" && strings.HasPrefix(found[2], "Test")})
			skipped = false
		}
	}
	return names
}

var (
	goCheckCandidate  = regexp.MustCompile(`(?m)^func[ \t]+(Test(?:[^a-z\s(]\w*)?)[ \t]*\(`)
	goCheckDefinition = regexp.MustCompile(`(?m)^func[ \t]+(Test(?:[^a-z\s(]\w*)?)[ \t]*\([ \t\r\n]*\w+[ \t]+\*testing\.T[ \t\r\n]*,?[ \t\r\n]*\)`)
)

func goCheckNames(text string) *checkTests {
	code, ok := checkCodeLines(text, false)
	if !ok {
		return nil
	}
	count := 0
	for _, m := range goCheckCandidate.FindAllStringSubmatch(code, -1) {
		if m[1] != "TestMain" {
			count++
		}
	}
	tests := goCheckDefinition.FindAllStringSubmatch(code, -1)
	if len(tests) != count {
		return nil
	}
	names := new(checkTests)
	for _, m := range tests {
		names.add(m[1], false)
	}
	return names
}
