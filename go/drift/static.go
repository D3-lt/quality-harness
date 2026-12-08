package drift

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"adrlint/corpus"
)

// Advice is the tail of every finding line.
const Advice = "in a unit test: wrap it (fake clock / fake service)"

// StaticIn says what to scan. Paths are files or directories (absolute, or relative to Root); empty means Root.
type StaticIn struct {
	Env   corpus.Env
	Root  string
	Paths []string
}

// Finding is one outside call in one test file; File is relative to Root, slash separated.
type Finding struct {
	File string
	Line int
	Call string
}

// String is the finding as printed.
func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s %s", f.File, f.Line, f.Call, Advice)
}

// StaticOut: Findings sorted by file, line, call; Silenced counts the calls an `qh-drift: ok <why>` comment covered;
// Unread names files that could not be parsed (they are skipped, not fatal).
type StaticOut struct {
	Findings []Finding
	Silenced int
	Files    int
	Unread   []string
}

// goCall is one row of the Go table: a package path and a function name (or name prefix).
type goCall struct {
	pkg    string
	name   string
	prefix bool
}

var goCalls = []goCall{
	{"time", "Sleep", false}, {"time", "Now", false}, {"time", "After", false}, {"time", "Tick", false},
	{"time", "NewTimer", false}, {"time", "NewTicker", false},
	{"net", "Listen", false}, {"net", "Dial", true},
	{"net/http", "Get", false}, {"net/http", "Post", false}, {"net/http", "ListenAndServe", false},
	{"net/http/httptest", "NewServer", false},
	{"os", "Getenv", false}, {"os", "Setenv", false}, {"os", "LookupEnv", false},
	{"os/exec", "Command", false},
}

// goCallName is the printed name of a package call, or "" when the call is not on the table.
func goCallName(pkgPath, local, fn string, table []goCall) string {
	for _, c := range table {
		if c.pkg == pkgPath && (c.name == fn || c.prefix && strings.HasPrefix(fn, c.name)) {
			return local + "." + fn
		}
	}
	return ""
}

// The JS table: patterns are compiled once. A pattern runs over code with comments and string text masked.
type jsCall struct {
	name string
	re   *regexp.Regexp
	// clock rows are skipped in a file that fakes timers (node:test mock.timers, sinon/jest fake timers).
	clock bool
}

var (
	jsCalls = []jsCall{
		{"setTimeout", regexp.MustCompile(`(?:^|[^.\w$])setTimeout\s*\(`), true},
		{"setInterval", regexp.MustCompile(`(?:^|[^.\w$])setInterval\s*\(`), true},
		{"Date.now", regexp.MustCompile(`\bDate\.now\s*\(`), true},
		{"new Date()", regexp.MustCompile(`\bnew\s+Date\s*\(\s*\)`), true},
		{"fetch", regexp.MustCompile(`(?:^|[^.\w$])fetch\s*\(`), false},
		{"net.createServer", regexp.MustCompile(`\bnet\.createServer\s*\(`), false},
		{"http.createServer", regexp.MustCompile(`\bhttps?2?\.createServer\s*\(`), false},
		{"child_process", regexp.MustCompile(`(?:^|[^.\w$])(?:spawn|spawnSync|exec|execSync|execFile|execFileSync|fork)\s*\(|\b(?:child_process|childProcess|cp)\.(?:spawn|spawnSync|exec|execSync|execFile|execFileSync|fork)\s*\(`), false},
		{"process.env", regexp.MustCompile(`\bprocess\.env\b`), false},
	}
	jsZeroTimer = regexp.MustCompile(`,\s*0\s*\)`)
	jsFakeClock = regexp.MustCompile(`mock\.timers|useFakeTimers|install\(\s*\{[^}]*now|fakeTimers`)
	escapeRe    = regexp.MustCompile(`qh-drift:\s*ok\s+\S`)
	jsTestRe    = regexp.MustCompile(`\.test\.(?:mjs|js)$`)
)

// testingRecv are the conventional names of a *testing.T/B/F, M or an interface of them.
var testingRecv = map[string]bool{"t": true, "b": true, "tb": true, "f": true, "m": true}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "vendor": true, "testdata": true, ".venv": true}

func isTestFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") || jsTestRe.MatchString(name)
}

// Static scans the test files named by in and returns what it found.
func Static(in StaticIn) (StaticOut, error) {
	root := in.Root
	if root == "" {
		root = "."
	}
	rr, err := in.Env.Resolve(corpus.ResolveIn{Path: root})
	if err != nil {
		return StaticOut{}, err
	}
	root = rr.Path
	paths := in.Paths
	if len(paths) == 0 {
		paths = []string{root}
	}
	seen := map[string]bool{}
	var files []string
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(root, p)
		}
		if err := collect(in.Env, p, seen, &files); err != nil {
			return StaticOut{}, err
		}
	}
	sort.Strings(files)
	var out StaticOut
	for _, f := range files {
		rd, err := in.Env.ReadFile(corpus.ReadFileIn{Path: f})
		if err != nil {
			return StaticOut{}, err
		}
		rel, err := filepath.Rel(root, f)
		if err != nil {
			rel = f
		}
		rel = filepath.ToSlash(rel)
		src := string(rd.Data)
		var hits []Finding
		if strings.HasSuffix(f, ".go") {
			hits, err = goFindings(rel, src)
			if err != nil {
				out.Unread = append(out.Unread, rel+": "+err.Error())
				continue
			}
		} else {
			hits = jsFindings(rel, src)
		}
		out.Files++
		lines := strings.Split(src, "\n")
		for _, h := range hits {
			if silenced(lines, h.Line) {
				out.Silenced++
				continue
			}
			out.Findings = append(out.Findings, h)
		}
	}
	sort.SliceStable(out.Findings, func(i, j int) bool {
		a, b := out.Findings[i], out.Findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Call < b.Call
	})
	return out, nil
}

// silenced: the finding's line, or the line before it, carries `qh-drift: ok <why>`.
func silenced(lines []string, line int) bool {
	for _, n := range []int{line, line - 1} {
		if n >= 1 && n <= len(lines) && escapeRe.MatchString(lines[n-1]) {
			return true
		}
	}
	return false
}

func collect(env corpus.Env, p string, seen map[string]bool, files *[]string) error {
	st, err := env.Stat(corpus.StatIn{Path: p})
	if err != nil {
		return err
	}
	if !st.IsDir {
		if isTestFile(p) && !seen[p] {
			seen[p] = true
			*files = append(*files, p)
		}
		return nil
	}
	ls, err := env.ListDir(corpus.ListDirIn{Path: p})
	if err != nil {
		return err
	}
	for _, e := range ls.Entries {
		if e.IsDir && skipDirs[e.Name] {
			continue
		}
		if !e.IsDir && !isTestFile(e.Name) {
			continue
		}
		if err := collect(env, path.Join(filepath.ToSlash(p), e.Name), seen, files); err != nil {
			return err
		}
	}
	return nil
}

func goFindings(rel, src string) ([]Finding, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return nil, err
	}
	imports := map[string]string{} // local name -> import path
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := path.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		imports[name] = p
	}
	var out []Finding
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		name := ""
		if p, isPkg := imports[x.Name]; isPkg {
			name = goCallName(p, x.Name, sel.Sel.Name, goCalls)
		} else if sel.Sel.Name == "Setenv" && testingRecv[x.Name] { // t.Setenv, b.Setenv
			name = x.Name + ".Setenv"
		}
		if name != "" {
			out = append(out, Finding{File: rel, Line: fset.Position(call.Pos()).Line, Call: name})
		}
		return true
	})
	return out, nil
}

// maskJS blanks comments and the text of string literals (keeping newlines and `${}` code of templates), so a pattern
// never matches inside them. Regex literals are not understood; a quote inside one can shift the mask, which errs to fewer findings.
func maskJS(src string) string {
	b := []byte(src)
	// stack of template/brace contexts: 't' = inside template text, 'b' = inside ${ } code or a plain brace.
	var stack []byte
	blank := func(i int) {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
	for i := 0; i < len(b); i++ {
		inTemplate := len(stack) > 0 && stack[len(stack)-1] == 't'
		c := b[i]
		if inTemplate {
			switch {
			case c == '\\' && i+1 < len(b):
				blank(i)
				i++
				blank(i)
			case c == '`':
				stack = stack[:len(stack)-1]
			case c == '$' && i+1 < len(b) && b[i+1] == '{':
				i++
				stack = append(stack, 'b')
			default:
				blank(i)
			}
			continue
		}
		switch {
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				blank(i)
				i++
			}
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			for i < len(b) && !(b[i] == '*' && i+1 < len(b) && b[i+1] == '/') {
				blank(i)
				i++
			}
			if i < len(b) {
				blank(i)
				i++
				blank(i)
			}
		case c == '\'' || c == '"':
			q := c
			i++
			for i < len(b) && b[i] != q && b[i] != '\n' {
				if b[i] == '\\' && i+1 < len(b) {
					blank(i)
					i++
				}
				blank(i)
				i++
			}
		case c == '`':
			stack = append(stack, 't')
		case c == '{' && len(stack) > 0:
			stack = append(stack, 'b')
		case c == '}' && len(stack) > 0:
			stack = stack[:len(stack)-1]
		}
	}
	return string(b)
}

func jsFindings(rel, src string) []Finding {
	masked := maskJS(src)
	faked := jsFakeClock.MatchString(masked)
	var out []Finding
	for n, line := range strings.Split(masked, "\n") {
		for _, c := range jsCalls {
			if c.clock && faked {
				continue
			}
			if !c.re.MatchString(line) {
				continue
			}
			if c.name == "setTimeout" && jsZeroTimer.MatchString(line) {
				continue
			}
			out = append(out, Finding{File: rel, Line: n + 1, Call: c.name})
		}
	}
	return out
}
