package impact

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// moduleRoot is the nearest directory above file (repo-relative, "." for the root) that holds a go.mod.
func moduleRoot(fsys fs.FS, file string) (string, bool) {
	for d := path.Dir(file); ; d = path.Dir(d) {
		if _, err := fs.Stat(fsys, path.Join(d, "go.mod")); err == nil {
			return d, true
		}
		if d == "." || d == "/" {
			return "", false
		}
	}
}

// pkgState is what the adapter knows of one package of a module.
type pkgState struct {
	Pkg
	repoDir string // directory relative to the repo root
	whole   bool   // changed outside any func, or its changed code cannot be read: every test reaches it
	changed map[string]bool
	direct  []Test // tests that were changed themselves
	tainted map[string]string
	methods map[string]bool
	tests   []Test
}

type fileInfo struct {
	f           *ast.File
	ext         bool // package xxx_test
	imp         map[string]string
	constrained bool // the default go test may leave this file out
}

// constrained says the default `go test` may leave the file out, so a test in it cannot be run by name: any build
// constraint line above the package clause (whatever it says), or a name this platform does not build (a GOOS or
// GOARCH suffix, a leading _ or .).
func constrained(name string, src []byte) bool {
	for _, line := range strings.Split(string(src), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//go:build") || strings.HasPrefix(line, "// +build") {
			return true
		}
		if strings.HasPrefix(line, "package ") {
			break
		}
	}
	ctx := build.Default
	ctx.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("package p\n")), nil }
	ok, err := ctx.MatchFile(".", name)
	return err != nil || !ok
}

func goAdapter(in In, hunks map[string][]Span) (Out, []string, error) {
	var out Out
	var rest []string
	byMod := map[string][]string{}
	for _, f := range in.Files {
		if m, ok := moduleRoot(in.FS, f); ok {
			byMod[m] = append(byMod[m], f)
		} else {
			rest = append(rest, f)
		}
	}
	mods := make([]string, 0, len(byMod))
	for m := range byMod {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		o, left, err := goModule(in, m, byMod[m], hunks)
		if err != nil {
			return Out{}, nil, err
		}
		out.Tests = append(out.Tests, o.Tests...)
		out.Packages = append(out.Packages, o.Packages...)
		out.Unreached = append(out.Unreached, o.Unreached...)
		rest = append(rest, left...)
	}
	sort.Strings(out.Packages)
	return out, rest, nil
}

func goModule(in In, mod string, files []string, hunks map[string][]Span) (Out, []string, error) {
	pkgs, err := in.Outside.GoList(path.Join(in.Repo, mod))
	if err != nil {
		return Out{}, nil, err
	}
	states := map[string]*pkgState{}
	var order []*pkgState
	for _, p := range pkgs {
		s := &pkgState{Pkg: p, repoDir: path.Join(mod, p.Rel), changed: map[string]bool{}, tainted: map[string]string{}, methods: map[string]bool{}}
		states[p.Rel] = s
		order = append(order, s)
	}
	var out Out
	var rest, modFiles []string
	touched := map[*pkgState]bool{}
	code := map[*pkgState][]string{} // changed files of each package other than its _test.go files
	for _, f := range files {
		rel := strings.TrimPrefix(strings.TrimPrefix(f, mod), "/")
		if rel == "go.mod" || rel == "go.sum" {
			for _, s := range order {
				s.whole, touched[s] = true, true
			}
			modFiles = append(modFiles, f)
			continue
		}
		// A surviving test in this or another package cannot stand in for a removed test.
		if strings.HasSuffix(f, "_test.go") {
			info, err := fs.Stat(in.FS, f)
			if err != nil || !info.Mode().IsRegular() {
				out.Unreached = append(out.Unreached, f)
				continue
			}
		}
		s := nearestPkg(states, path.Dir(rel))
		if s == nil {
			rest = append(rest, f)
			continue
		}
		touched[s] = true
		if !strings.HasSuffix(f, "_test.go") {
			code[s] = append(code[s], f)
		}
		if path.Ext(f) != ".go" || path.Dir(rel) != s.Rel {
			s.whole = true // testdata, embedded files: what reads them is unknown
			if path.Dir(rel) == s.Rel {
				// a non-Go file beside the package (a Python module): the non-Go tests beside it are reached too
				beside, _ := fallbackAdapter(in.FS, []string{f})
				for _, t := range beside {
					if path.Ext(t.Name) != ".go" {
						s.direct = append(s.direct, t)
					}
				}
			}
			continue
		}
		markChanged(in, s, f, hunks)
	}
	// reverse dependencies: a package that depends on a touched one is reached
	impacted := map[*pkgState]bool{}
	for s := range touched {
		impacted[s] = true
	}
	for _, r := range order {
		for _, d := range r.Deps {
			if c := byPath(order, d); c != nil && touched[c] {
				impacted[r] = true
			}
		}
	}
	// parse every impacted package once
	parsed := map[*pkgState][]fileInfo{}
	for s := range impacted {
		parsed[s] = parsePkg(in.FS, s.repoDir)
	}
	// whole spreads to every dependent
	for _, r := range order {
		for _, d := range r.Deps {
			if c := byPath(order, d); c != nil && c.whole && impacted[r] && !r.whole {
				r.tests = append(r.tests, allTests(r, parsed[r], "imports "+c.repoDir+", changed outside any func")...)
				r.whole = true
			}
		}
	}
	// names tainted in one package seed the next: repeat until nothing new (the graph is small)
	for round := 0; round <= len(order); round++ {
		grown := false
		for _, r := range order {
			if !impacted[r] || r.whole {
				continue
			}
			if reach(r, parsed[r], order) {
				grown = true
			}
		}
		if !grown {
			break
		}
	}
	for _, s := range order {
		if !impacted[s] {
			continue
		}
		out.Packages = append(out.Packages, s.repoDir)
		if s.whole && len(s.tests) == 0 {
			s.tests = allTests(s, parsed[s], "package changed outside any func")
		}
		out.Tests = append(out.Tests, s.direct...)
		out.Tests = append(out.Tests, s.tests...)
	}
	// coverage is judged per package: a changed file is reached when its package, or a reached package that imports
	// it, has a selected test; otherwise it is named, so the caller knows the fast check says nothing about it
	selected := func(s *pkgState) bool { return len(s.direct)+len(s.tests) > 0 }
	for s, files := range code {
		hit := selected(s)
		for _, r := range order {
			if hit {
				break
			}
			if impacted[r] && selected(r) {
				for _, d := range r.Deps {
					if d == s.Path {
						hit = true
					}
				}
			}
		}
		if !hit {
			out.Unreached = append(out.Unreached, files...)
		}
	}
	if len(out.Tests) == 0 {
		out.Unreached = append(out.Unreached, modFiles...)
	}
	return out, rest, nil
}

func byPath(order []*pkgState, p string) *pkgState {
	for _, s := range order {
		if s.Path == p {
			return s
		}
	}
	return nil
}

func nearestPkg(states map[string]*pkgState, dir string) *pkgState {
	for d := dir; ; d = path.Dir(d) {
		if s := states[d]; s != nil {
			return s
		}
		if d == "." || d == "/" {
			return nil
		}
	}
}

func parsePkg(fsys fs.FS, dir string) []fileInfo {
	ents, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil
	}
	var infos []fileInfo
	for _, e := range ents {
		if e.IsDir() || path.Ext(e.Name()) != ".go" {
			continue
		}
		src, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), src, parser.SkipObjectResolution)
		if err != nil || f == nil {
			continue
		}
		fi := fileInfo{f: f, ext: strings.HasSuffix(f.Name.Name, "_test"), imp: map[string]string{}, constrained: constrained(e.Name(), src)}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			name := path.Base(p)
			if im.Name != nil {
				name = im.Name.Name
			}
			fi.imp[name] = p
		}
		infos = append(infos, fi)
	}
	return infos
}

// markChanged reads the changed Go file and records which funcs its hunks meet.
func markChanged(in In, s *pkgState, file string, hunks map[string][]Span) {
	src, err := fs.ReadFile(in.FS, file)
	fset := token.NewFileSet()
	var f *ast.File
	if err == nil {
		f, err = parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	}
	if err != nil || f == nil {
		s.whole = true // deleted or unreadable
		return
	}
	spans, known := hunks[file]
	if hunks != nil && !known {
		return // the diff does not list it: nothing changed in it
	}
	covered := func(l int) (*ast.FuncDecl, bool) {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fset.Position(fd.Pos()).Line <= l && l <= fset.Position(fd.End()).Line {
				return fd, true
			}
		}
		return nil, false
	}
	isTestFile := strings.HasSuffix(file, "_test.go")
	tagged := constrained(path.Base(file), src)
	take := func(fd *ast.FuncDecl) {
		switch {
		case isTestFile && isTestFunc(fd):
			s.direct = append(s.direct, Test{Pkg: s.repoDir, Name: fd.Name.Name, Why: "test changed", Constrained: tagged})
		default:
			s.changed[fd.Name.Name] = true
			if fd.Recv != nil {
				s.methods[fd.Name.Name] = true
			}
		}
	}
	if hunks == nil { // unknown diff: every func counts
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok {
				take(fd)
			}
		}
		return
	}
	for _, sp := range spans {
		for l := sp.From; l <= sp.To; l++ {
			if fd, ok := covered(l); ok {
				take(fd)
			} else {
				s.whole = true
			}
		}
	}
}

func isTestFunc(fd *ast.FuncDecl) bool {
	if fd.Recv != nil || !strings.HasPrefix(fd.Name.Name, "Test") || fd.Type.Params == nil || len(fd.Type.Params.List) != 1 {
		return false
	}
	st, ok := fd.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := st.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "T"
}

func allTests(s *pkgState, files []fileInfo, why string) []Test {
	var ts []Test
	for _, fi := range files {
		for _, d := range fi.f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && isTestFunc(fd) {
				ts = append(ts, Test{Pkg: s.repoDir, Name: fd.Name.Name, Why: why, Constrained: fi.constrained})
			}
		}
	}
	return ts
}

type fn struct {
	decl *ast.FuncDecl
	file fileInfo
}

// reach finds the funcs of one package that call a seed (a changed func of this package, or an exported tainted
// func of a package it imports), then the funcs that call those, and picks the test funcs among them. It reports
// whether the package's tainted set or tests grew.
func reach(s *pkgState, files []fileInfo, order []*pkgState) bool {
	var funcs []fn
	for _, fi := range files {
		for _, d := range fi.f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				funcs = append(funcs, fn{fd, fi})
			}
		}
	}
	sort.SliceStable(funcs, func(i, j int) bool { return funcs[i].decl.Name.Name < funcs[j].decl.Name.Name })
	grown := false
	taint := func(name, chain string, method bool) {
		if _, ok := s.tainted[name]; !ok {
			s.tainted[name] = chain
			grown = true
			if method {
				s.methods[name] = true
			}
		}
	}
	for n := range s.changed {
		if _, ok := s.tainted[n]; !ok {
			s.tainted[n] = ""
			grown = true
		}
	}
	for again := true; again; {
		again = false
		for _, f := range funcs {
			name := f.decl.Name.Name
			if _, done := s.tainted[name]; done {
				continue
			}
			if chain, ok := reason(s, f, order); ok {
				taint(name, chain, f.decl.Recv != nil)
				again = true
			}
		}
	}
	have := map[string]bool{}
	for _, t := range s.tests {
		have[t.Name] = true
	}
	for _, f := range funcs {
		name := f.decl.Name.Name
		if chain, ok := s.tainted[name]; ok && chain != "" && isTestFunc(f.decl) && !have[name] {
			s.tests = append(s.tests, Test{Pkg: s.repoDir, Name: name, Why: "calls " + chain, Constrained: f.file.constrained})
			grown = true
		}
	}
	return grown
}

// reason says why f reaches a seed: the first matching reference in source order of the sorted names. chain is
// the path to the seed, "Total -> Add" or "a.Add".
func reason(s *pkgState, f fn, order []*pkgState) (string, bool) {
	chain, found := "", false
	ast.Inspect(f.decl.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if p, isImp := f.file.imp[id.Name]; isImp {
					// an external test package (package foo_test) importing foo reaches foo's tainted funcs too
					if c := byPath(order, p); c != nil && (c != s || f.file.ext) {
						if _, t := c.tainted[x.Sel.Name]; t && ast.IsExported(x.Sel.Name) {
							chain, found = id.Name+"."+x.Sel.Name, true
						}
					}
					return false
				}
			}
			if s.changedMethod(x.Sel.Name) { // an external test reaches a changed method through a value of the type too
				chain, found = joinChain(x.Sel.Name, s.tainted[x.Sel.Name]), true
				return false
			}
			if m := importedMethod(s, order, x.Sel.Name); m != "" {
				chain, found = m, true
				return false
			}
		case *ast.Ident:
			if c, ok := s.tainted[x.Name]; ok && !f.file.ext && x.Name != f.decl.Name.Name {
				chain, found = joinChain(x.Name, c), true
			}
		}
		return !found
	})
	return chain, found
}

func (s *pkgState) changedMethod(name string) bool {
	_, ok := s.tainted[name]
	return ok && s.methods[name]
}

// importedMethod matches a selector by name against the tainted methods of packages this one depends on.
func importedMethod(s *pkgState, order []*pkgState, name string) string {
	deps := map[string]bool{}
	for _, d := range s.Deps {
		deps[d] = true
	}
	for _, c := range order {
		if c != s && deps[c.Path] && c.methods[name] && ast.IsExported(name) {
			if _, t := c.tainted[name]; t {
				return "." + name
			}
		}
	}
	return ""
}

func joinChain(name, rest string) string {
	if rest == "" {
		return name
	}
	return name + " -> " + rest
}
