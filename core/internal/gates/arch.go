package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/recordfs"
	"adrlint/testlookup"
	"adrlint/textx"
)

var (
	archSections  = []string{"Module Map", "Dependency Contracts", "Concept Ownership (DRY)", "Composition Root", "Test Doubles", "Trust & Data Boundaries", "Superseded"}
	statusLine    = regexp.MustCompile(`(?m)^\*\*Status:\*\*`)
	gateCommand   = regexp.MustCompile(`(?m)^\*\*Gate command:\*\*` + sp + "*(`[^`]+`)")
	noneSection   = regexp.MustCompile("^" + sp + "*`?None( yet)?" + wordEnd)
	placeholder   = regexp.MustCompile(`<[^>]+>`)
	syncProse     = regexp.MustCompile(`(?i)keep.{0,12}sync|manually|by review|remember|be careful|discipline`)
	deferredCheck = regexp.MustCompile(`\(deferred:` + sp + "*[^)" + textx.SpaceClass + `][^)]*\)`)
	codeSpans     = regexp.MustCompile("`([^`]+)`")
)

func archRoots(path string) []string {
	dir := recordfs.PyParent(recordfs.PathIn{Path: path}).Path
	roots := []string{dir, recordfs.PyParent(recordfs.PathIn{Path: dir}).Path}
	if root := gitRoot(dir); root != "" {
		roots = append(roots, root)
	}
	return roots
}

type archReport struct {
	findings
	missingSymbol bool
}

func checkPaths(f *archReport, label, cell string, roots []string) {
	if strings.Contains(cell, `\|`) {
		f.fail(label + ": markdown-escaped \\| inside the command — copied from a table cell, matches nothing in a shell: " + clipped(cell, 60))
	}
	present := func(path string) bool {
		return slices.ContainsFunc(roots, func(root string) bool { return exists(join(root, path)) })
	}
	for _, part := range codeSpans.FindAllStringSubmatch(cell, -1) {
		for _, tok := range strings.FieldsFunc(part[1], textx.IsSpace) {
			tok, _, _ = strings.Cut(strings.Trim(tok, "'\";,"), "::")
			p := slash(tok)
			if strings.HasPrefix(p, "-") || !strings.Contains(p, "/") || strings.Contains(p, "*") || strings.HasPrefix(p, "$") {
				continue
			}
			// In "go test ./pkg/..." the directory, not the ellipsis, must exist.
			if prefix, ok := strings.CutSuffix(p, "..."); ok && present(strings.TrimRight(prefix, "/")) {
				continue
			}
			if !present(p) {
				f.fail(label + ": path '" + tok + "' does not exist in the repo — a gate on a missing path cannot fail ('! grep' turns exit 2 into a permanent pass); tag the row '(deferred: <pointer>)' until the check exists: " + clipped(part[1], 60))
			}
		}
	}
}

func trackedPaths(root string) map[string]bool {
	result, err := corpus.Real{}.Git(corpus.GitIn{Dir: root, Args: []string{"ls-files", "--cached", "-z"}, Timeout: 30 * time.Second})
	if err != nil || result.Code != 0 {
		return nil
	}
	tracked := map[string]bool{}
	for name := range strings.SplitSeq(result.Stdout, "\x00") {
		if name != "" {
			tracked[resolved(join(root, name))] = true
		}
	}
	return tracked
}

var (
	excludedDir  = regexp.MustCompile(`(?:^|/)(?:\.git|node_modules|vendor|dist|target|build|\.claude|__pycache__|\.venv|venv)(?:/|$)`)
	binarySuffix = regexp.MustCompile(`(?i)^\.(?:png|jpe?g|gif|pdf|zip|gz|ico|woff2?|ttf|mp4|bin|so|dylib|exe|wasm)$`)
	proseSuffix  = regexp.MustCompile(`(?i)^\.(?:md|markdown|rst|txt)$`)
)

func repoFiles(roots []string) (files, unlisted []string) {
	widest := roots[len(roots)-1]
	for _, r := range roots {
		if isDir(r) && (exists(join(r, ".git")) || exists(join(r, "go.mod")) || exists(join(r, "package.json"))) {
			widest = r
			break
		}
	}
	if !isDir(widest) {
		return nil, nil
	}
	tracked := trackedPaths(widest)
	unlisted = walk(widest, func(path string) bool {
		if len(files) >= 6000 {
			return false
		}
		if !excludedDir.MatchString(slash(path)) && !binarySuffix.MatchString(filepath.Ext(path)) && isFile(path) && (tracked == nil || tracked[resolved(path)]) {
			files = append(files, path)
		}
		return true
	})
	return files, unlisted
}

var (
	notSymbol    = regexp.MustCompile(`(?i)^(none|n/?a|tbd|todo|yes|no|true|false|all|any|each|every|deferred|permanent|make|go|npm|yarn|cargo|pytest|phpunit|composer|docker|bash|sh|test|tests|lint|build|check|ci|main|master|head)$`)
	identifier   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_:.-]{2,}$`)
	bareFilename = regexp.MustCompile(`\.[a-z]{1,4}$`)
	testName     = regexp.MustCompile(`^(Test|test_|it_|should_|spec_)`)
	failureCall  = regexp.MustCompile(`(?i)` + wordStart + `(?:t\.(?:Error|Errorf|Fatal|Fatalf|FailNow|Fail)` + wordEnd +
		`|(?:assert|require|expect)` + sp + `*[.(]|self\.assert|assert` + sp + `|assertThat` + wordEnd + `|panic!|unreachable!)|\$this->assert`)
	helperCall = regexp.MustCompile(wordStart + `([a-z_]` + wordChar + `{2,})` + sp + `*\(`)
	nextDef    = regexp.MustCompile(`(?m)^([ \t]*)(?:async` + sp + `+def|def|class)` + sp + "+")
)

func archTokens(cell string, roots []string) (symbols, named []string) {
	for _, part := range codeSpans.FindAllStringSubmatch(cell, -1) {
		tok := strip(part[1])
		if identifier.MatchString(tok) && !notSymbol.MatchString(tok) && !bareFilename.MatchString(tok) &&
			!(strings.Contains(tok, ".") && (strings.ContainsAny(tok, "-:") || strings.Trim(tok, "_.") == "")) {
			symbols = append(symbols, tok)
		}
		for _, word := range strings.FieldsFunc(part[1], textx.IsSpace) {
			p := slash(strings.Trim(word, "'\";,"))
			if !strings.Contains(p, "/") || strings.Contains(p, "*") {
				continue
			}
			for _, r := range roots {
				if path := join(r, p); isFile(path) {
					named = append(named, path)
				}
			}
		}
	}
	return symbols, named
}

// The scanner has already blanked strings and comments, so quoted braces
// cannot end a test early or lend it a later function's assertion.
func symbolBody(code, symbol string) string {
	name := regexp.QuoteMeta(symbol)
	brace := regexp.MustCompile(wordStart + name + sp + `*\([^)]*\)[^{;]*?\{`)
	if m := brace.FindStringIndex(code); m != nil {
		start, depth := m[1]-1, 0
		for i := start; i < len(code); i++ {
			switch code[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					return code[start : i+1]
				}
			}
		}
		return code[start:]
	}
	def := regexp.MustCompile(`(?m)^([ \t]*)(?:async` + sp + "+)?def" + sp + "+" + name + `\b[^\n]*:` + sp + "*$")
	m := def.FindStringSubmatchIndex(code)
	if m == nil {
		return ""
	}
	indent := func(s string) int { return len(s) + 3*strings.Count(s, "\t") }
	level := indent(code[m[2]:m[3]])
	rest := code[m[1]:]
	for _, n := range nextDef.FindAllStringSubmatchIndex(rest, -1) {
		if indent(rest[n[2]:n[3]]) <= level {
			return rest[:n[0]]
		}
	}
	return rest
}

func canFail(code, body string) bool {
	if failureCall.MatchString(body) {
		return true
	}
	for _, call := range helperCall.FindAllStringSubmatch(body, -1) {
		if failureCall.MatchString(symbolBody(code, call[1])) {
			return true
		}
	}
	return false
}

func checkSymbols(f *archReport, label, cell string, roots, index []string) (string, error) {
	if strings.Contains(cell, "(deferred:") {
		return "", nil
	}
	symbols, named := archTokens(cell, roots)
	files := index
	if len(named) > 0 {
		files = named
	}
	for _, sym := range symbols {
		def := regexp.MustCompile(`(?m)^` + sp + `*(?:func|def|fn|class|const|var|let|function|public|private|protected|static|it|test|describe)?` +
			sp + `*[\pL\pN_\[\]*()` + textx.SpaceClass + `]{0,60}?\b` + regexp.QuoteMeta(sym) + `\b`)
		found := false
		for _, path := range files {
			if len(named) == 0 && proseSuffix.MatchString(filepath.Ext(path)) {
				continue
			}
			text, err := readText(path)
			if err != nil {
				return path, err
			}
			if !strings.Contains(text, sym) {
				continue
			}
			code := testlookup.ScanCodeOnly(testlookup.ScanIn{Text: text, HashComments: true}).Text
			if !def.MatchString(code) {
				continue
			}
			found = true
			if !testName.MatchString(sym) {
				break
			}
			body := symbolBody(code, sym)
			if body == "" {
				continue
			}
			if !canFail(code, body) {
				f.fail(label + ": names the test `" + sym + "`, but no failure call is reachable in its body or in a same-file helper it calls — a test that cannot go red is evidence of nothing")
			}
			break
		}
		if found {
			continue
		}
		if len(named) > 0 {
			var names []string
			for _, path := range named {
				names = append(names, filepath.Base(path))
			}
			f.fail(label + ": names `" + sym + "` alongside " + strings.Join(names, ", ") + ", but that file does not contain it — the row cites a check that is not in the file it points at")
		} else {
			f.missingSymbol = true
			f.fail(label + ": names `" + sym + "`, which appears nowhere in the repo — the row cites a check that does not exist")
		}
	}
	return "", nil
}

func (g gate) arch(path string) int {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Fprintln(g.out, "file not found:", path)
		return g.exit(1, ciCouldNotRun)
	}
	text, err := readRegular(path)
	if err != nil {
		return g.cannotRun(path, err)
	}
	var f archReport
	if !statusLine.MatchString(text) {
		f.advise("no **Status:** line")
	}
	roots := archRoots(path)
	if m := gateCommand.FindStringSubmatch(text); m != nil {
		checkPaths(&f, "Gate command", m[1], roots)
	} else {
		f.advise("no **Gate command:** line with a backticked command")
	}
	index, unlisted := repoFiles(roots)
	secs := sections(text)
	for _, s := range archSections {
		if _, ok := secs[s]; !ok {
			f.advise("missing section ## " + s)
		}
	}
	if lines, ok := secs["Module Map"]; ok {
		data := rows.GFMDataRows(rows.RowsIn{Lines: lines}).Rows
		if !slices.ContainsFunc(data, func(r rows.GfmRow) bool { return strings.Contains(r.Line, tick) }) {
			f.fail("Module Map has no data rows (a row with a backticked module path)")
		}
	}
	for _, s := range archSections[1 : len(archSections)-1] {
		lines := secs[s]
		if len(lines) == 0 || slices.ContainsFunc(lines, noneSection.MatchString) {
			continue
		}
		data := rows.GFMDataRows(rows.RowsIn{Lines: lines}).Rows
		if len(data) == 0 {
			f.fail(s + ": no data rows and no 'None — <reason>' escape")
			continue
		}
		for _, r := range data {
			check := ""
			if len(r.Cells) > 0 {
				check = r.Cells[len(r.Cells)-1]
			}
			switch {
			case check == "":
				f.fail(s + ": row has empty check cell: " + clipped(strip(r.Line), 70))
			case placeholder.MatchString(check) && !strings.Contains(check, "deferred"):
				f.fail(s + ": check cell is an unfilled template placeholder: " + clipped(check, 60))
			case syncProse.MatchString(check):
				f.fail(s + ": check cell is sync-prose, not an executable check: " + clipped(check, 60))
			case deferredCheck.MatchString(check):
				continue
			case !strings.Contains(check, tick):
				f.fail(s + ": check cell has no backticked command/test path and no '(deferred: <pointer>)': " + clipped(check, 60))
			default:
				checkPaths(&f, s, check, roots)
				if file, err := checkSymbols(&f, s, check, roots, index); err != nil {
					return g.cannotRun(file, err)
				}
			}
		}
	}
	if len(unlisted) > 0 {
		if f.missingSymbol {
			for _, d := range unlisted {
				fmt.Fprintf(g.stderr, "[arch-lint] could not run: %s — this directory could not be listed, so a symbol defined under it would not be found\n", shown(filepath.ToSlash(d)))
			}
			return g.exit(2, ciCouldNotRun)
		}
		for _, d := range unlisted {
			f.advise(filepath.ToSlash(d) + " could not be listed, so a symbol defined under it would not have been found; every symbol a check names was found elsewhere")
		}
	}
	return g.report(shown(path), f.findings)
}
