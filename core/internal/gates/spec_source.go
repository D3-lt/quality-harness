package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"adrlint/testlookup"
)

type testVerdict uint8

const (
	unknown testVerdict = iota // source could not be inspected
	absent
	observed
	unrun // collector or runner could not establish a result
	failed
)

func splitBinding(test string) (path, name string) {
	path, name, ok := strings.Cut(test, "::")
	if !ok {
		return "", strip(test)
	}
	return strip(path), strip(name)
}

func testExists(test, root, stack string, collect bool) (testVerdict, string) {
	if collect && stack != "" {
		return collectTest(test, root, stack)
	}
	path, name := splitBinding(test)
	switch {
	case path != "":
		file := join(root, slash(path))
		if _, err := os.Stat(file); os.IsNotExist(err) {
			return absent, "file not found: " + path
		}
		result, why := definition(file, name)
		if result != observed {
			why += " in " + path
		}
		return result, why
	case stack == "cargo":
		return rustDefinition(root, name)
	case stack == "molecule":
		dir := join(join(root, "molecule"), name)
		if isDir(dir) && (isFile(join(dir, "molecule.yml")) || isFile(join(dir, "molecule.yaml"))) {
			return observed, ""
		}
		return absent, "no Molecule scenario definition for '" + name + "'"
	default:
		return absent, "malformed binding (expected path::name for this stack): '" + test + "'"
	}
}

var cargoExcluded = regexp.MustCompile(`(?:^|/)(?:\.git|target|vendor|node_modules)(?:/|$)`)

func rustDefinition(root, name string) (testVerdict, string) {
	found := false
	unchecked := ""
	unlisted := walk(root, func(path string) bool {
		ext := filepath.Ext(path)
		if runtime.GOOS == "windows" {
			ext = strings.ToLower(ext)
		}
		if ext != ".rs" || cargoExcluded.MatchString(slash(path)) {
			return true
		}
		verdict, why := definition(path, name)
		if verdict == observed {
			found = true
			return false
		}
		if verdict == unknown {
			unchecked = why
		}
		return true
	})
	if found {
		return observed, ""
	}
	if len(unlisted) > 0 {
		return unknown, filepath.ToSlash(unlisted[0]) + " could not be listed, so a #[test] under it was not looked for"
	}
	if unchecked != "" {
		return unknown, unchecked
	}
	return absent, "no #[test] Rust function found for '" + name + "'"
}

var (
	registration     = regexp.MustCompile(`(?:^|[^\pL\pN_$.:>])(?:test|it)(?:\.` + wordChar + "+)*" + sp + `*\(` + sp + "*")
	rubyRegistration = regexp.MustCompile(`(?:^|[^\pL\pN_.:])(?:it|specify)` + sp + "+")
	rubyComment      = regexp.MustCompile(`(?ms)^=begin\b.*?(?:^=end\b[^\n]*(?:\n|$)|\z)`)
	phpClass         = regexp.MustCompile(wordStart + "class" + sp + "+" + wordChar + `+[^;{]*\{`)
)

func registered(text, masked, name, leaf string, pattern *regexp.Regexp) bool {
	// The mask has the same byte offsets as text. Decode the quoted name
	// only after locating a real call in code, not in a comment or literal.
	for _, m := range pattern.FindAllStringIndex(masked, -1) {
		i := m[1]
		if i >= len(text) || !strings.ContainsRune("'\"`", rune(text[i])) {
			continue
		}
		quote := text[i]
		var value strings.Builder
		for i++; i < len(text); i++ {
			if text[i] == quote {
				if value.String() == name || value.String() == leaf {
					return true
				}
				break
			}
			if text[i] == '\\' && i+1 < len(text) {
				i++
			}
			value.WriteByte(text[i])
		}
	}
	return false
}

func phpMethod(masked, leaf string) bool {
	method := `\bfunction` + sp + `+&?` + sp + "*" + regexp.QuoteMeta(leaf) + sp + `*\(`
	if !strings.HasPrefix(strings.ToLower(leaf), "test") {
		method = "#" + sp + `*\[` + sp + `*(?:\\?PHPUnit\\Framework\\Attributes\\)?Test` + sp + `*\][^{};]{0,300}` + method
	}
	test := regexp.MustCompile(method)
	for _, m := range phpClass.FindAllStringIndex(masked, -1) {
		open := m[1] - 1
		end := testlookup.MatchingBrace(masked, open) + 1
		if end == 0 {
			end = len(masked)
		}
		if test.MatchString(masked[open:end]) {
			return true
		}
	}
	return false
}

func definition(path, name string) (testVerdict, string) {
	problem := func(why string) (testVerdict, string) {
		return unknown, "could not check '" + name + "': " + why + ", so a test there is UNPROVEN, not missing"
	}
	info, err := os.Stat(path)
	if err != nil {
		return problem(filepath.Base(path) + " — " + reason(err))
	}
	if !info.Mode().IsRegular() {
		return problem(filepath.Base(path) + " is not a regular file")
	}
	raw, err := readBytes(path)
	if err != nil {
		return problem(filepath.Base(path) + " — " + reason(err))
	}
	if !utf8.Valid(raw) {
		return problem("the file is not UTF-8 text")
	}
	text := universalLines(string(raw))
	suffix := strings.ToLower(filepath.Ext(path))
	parts := strings.Split(name, "::")
	for i, p := range parts {
		parts[i], _, _ = strings.Cut(p, "[")
	}
	leaf := parts[len(parts)-1]
	found := func(ok bool, description string) (testVerdict, string) {
		if ok {
			return observed, ""
		}
		return absent, "no " + description + " for '" + name + "'"
	}
	memo := testlookup.NewMemo()
	switch {
	case suffix == ".py":
		return pythonDefinition(filepath.Base(path), []byte(text), name)
	case suffix == ".swift":
		names := memo.ExtractTestNames(testlookup.ExtractIn{Text: text, Swift: true}).Names
		return found(slices.Contains(names, leaf), "Swift test (XCTest test method or @Test function)")
	case testlookup.IsJSFamily(suffix):
		js := memo.JSReading(text, suffix)
		if registered(text, js.Masked, name, leaf, registration) {
			return observed, ""
		}
		if !js.Complete {
			return problem("the file could not be read past a `/` or literal the lexer cannot place")
		}
		return found(false, "JavaScript test()/it() definition")
	}

	opts := testlookup.MaskOpts{HashComments: suffix == ".php" || suffix == ".rb" || suffix == ".sh" || suffix == ".bash", Heredocs: suffix == ".php"}
	if suffix == ".rb" {
		text = rubyComment.ReplaceAllStringFunc(text, func(block string) string {
			data := []byte(block)
			for i, c := range data {
				if c != '\n' {
					data[i] = ' '
				}
			}
			return string(data)
		})
	}
	masked := memo.MaskLockNoncode(text, opts)
	q := regexp.QuoteMeta(leaf)
	matches := func(pattern string) bool { return regexp.MustCompile(pattern).MatchString(masked) }
	switch suffix {
	case ".php":
		return found(phpMethod(masked, leaf) || registered(text, masked, name, leaf, registration), "PHPUnit method or Pest test()/it() definition")
	case ".rs":
		rust := "#" + sp + `*\[` + sp + "*(?:" + wordChar + "+::)*test(?:" + sp + `*\([^]]*\))?` + sp + `*\]` +
			"(?:" + sp + "*#" + sp + `*\[[^]]+\])*` + sp + `*(?:pub(?:\([^)]*\))?` + sp + "+)?(?:async" + sp + "+)?fn" + sp + "+" + q + sp + `*\(`
		return found(matches(rust), "#[test] Rust function")
	case ".go":
		goTest := wordStart + "func" + sp + "+" + q + sp + `*\(` + sp + "*" + wordChar + "+" + sp + `+\*testing\.(?:T|B|F)` + sp + `*\)`
		return found(matches(goTest), "Go testing function")
	case ".rb":
		method := strings.HasPrefix(leaf, "test") && matches("(?m)^"+sp+"*def"+sp+"+"+q+`\b`)
		return found(method || registered(text, masked, name, leaf, rubyRegistration), "Ruby test definition")
	case ".java", ".kt", ".kts", ".cs":
		annotated := "@" + sp + `*(?:[\pL\pN_.]+\.)?(?:Test|ParameterizedTest|TestCase)\b[^{};]{0,600}\b` + q + sp + `*\(`
		return found(matches(annotated), "annotated test method")
	case ".sh", ".bash":
		args := sp + `*\(` + sp + `*\)`
		shell := "(?m)^" + sp + "*(?:function" + sp + "+" + q + "(?:" + args + ")?|" + q + args + ")" + sp + `*\{`
		return found(strings.HasPrefix(leaf, "test") && matches(shell), "shell test function")
	default:
		if suffix == "" {
			suffix = "no suffix"
		}
		return absent, fmt.Sprintf("cannot prove a test definition in %s (%s); use --collect with a detected stack", filepath.Base(path), suffix)
	}
}
