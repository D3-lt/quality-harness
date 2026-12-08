package impact

import (
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// The JS adapter: a static import graph of ES modules. A test file (tests/**/*.test.mjs|js) is picked when it
// reaches a changed file through relative imports, through a path literal naming a file (plugin/bin/X,
// plugin/scripts/X, new URL('./x.mjs', import.meta.url)), or when it is itself changed. Words: docs/port/impact.md.
var (
	reFrom    = regexp.MustCompile(`\b(?:import|export)\s[^'"]*?\bfrom\s*['"]([^'"]+)['"]`)
	reBare    = regexp.MustCompile(`\bimport\s*['"]([^'"]+)['"]`)
	reDynamic = regexp.MustCompile(`\bimport\(\s*['"]([^'"]+)['"]\s*\)`)
	reURL     = regexp.MustCompile(`new URL\(\s*['"](\.{1,2}/[^'"]+)['"]\s*,\s*import\.meta\.url`)
	reSlash   = regexp.MustCompile(`plugin/(?:bin|scripts)/[A-Za-z0-9_.-]+`)
	reParts   = regexp.MustCompile(`['"]plugin['"]\s*,\s*['"](bin|scripts)['"]\s*,\s*['"]([A-Za-z0-9_.-]+)['"]`)
	jsExts    = []string{"", ".mjs", ".js", ".cjs", "/index.js", "/index.mjs"}
)

func isJSFile(name string) bool {
	switch path.Ext(name) {
	case ".mjs", ".js", ".cjs":
		return true
	}
	return false
}

func isJSTest(p string) bool {
	b := path.Base(p)
	if !strings.HasSuffix(b, ".test.mjs") && !strings.HasSuffix(b, ".test.js") {
		return false
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "tests" {
			return true
		}
	}
	return false
}

// jsScope: a changed file the adapter answers for, so that no test reaching it means "unknown", not "safe".
func jsScope(p string) bool {
	if isJSFile(p) || strings.HasPrefix(p, "plugin/bin/") || strings.HasPrefix(p, "plugin/scripts/") {
		return true
	}
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "tests" {
			return true
		}
	}
	return false
}

type jsGraph struct {
	fsys    fs.FS
	changed map[string]bool
	edges   map[string][]string
}

func (g *jsGraph) exists(p string) bool {
	if g.changed[p] {
		return true
	}
	st, err := fs.Stat(g.fsys, p)
	return err == nil && !st.IsDir()
}

// resolve a relative specifier from the directory dir; "" when nothing matches.
func (g *jsGraph) resolve(dir, spec string) string {
	base := path.Join(dir, spec)
	for _, e := range jsExts {
		if g.exists(base + e) {
			return base + e
		}
	}
	return ""
}

// out lists the files that f points to, parsed once.
func (g *jsGraph) out(f string) []string {
	if e, ok := g.edges[f]; ok {
		return e
	}
	g.edges[f] = nil
	b, err := fs.ReadFile(g.fsys, f)
	if err != nil || len(b) > 4<<20 {
		return nil
	}
	src := string(b)
	dir := path.Dir(f)
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if p != "" && p != f && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if isJSFile(f) || strings.HasPrefix(src, "#!/usr/bin/env node") {
		for _, re := range []*regexp.Regexp{reFrom, reBare, reDynamic} {
			for _, m := range re.FindAllStringSubmatch(src, -1) {
				if strings.HasPrefix(m[1], "./") || strings.HasPrefix(m[1], "../") {
					add(g.resolve(dir, m[1]))
				}
			}
		}
	}
	for _, m := range reURL.FindAllStringSubmatch(src, -1) {
		add(g.resolve(dir, m[1]))
	}
	for _, m := range reSlash.FindAllString(src, -1) {
		if g.exists(m) {
			add(m)
		}
	}
	for _, m := range reParts.FindAllStringSubmatch(src, -1) {
		if p := "plugin/" + m[1] + "/" + m[2]; g.exists(p) {
			add(p)
		}
	}
	sort.Strings(out)
	g.edges[f] = out
	return out
}

// reach is every file reachable from start, start included.
func (g *jsGraph) reach(start string) map[string]bool {
	seen := map[string]bool{start: true}
	queue := []string{start}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		for _, n := range g.out(f) {
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return seen
}

// jsAdapter returns the tests reached, the changed files it saw reached (or being tests), and unreached: the changed
// files in scope that no test reaches statically (a dynamic path may reach them, so the caller cannot vouch for them).
func jsAdapter(in In, files []string) (tests []Test, claimed map[string]bool, unreached []string) {
	var all []string
	_ = fs.WalkDir(in.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return fs.SkipDir
		}
		if !d.IsDir() && isJSTest(p) {
			all = append(all, p)
		}
		return nil
	})
	if len(all) == 0 {
		return nil, nil, nil
	}
	g := &jsGraph{fsys: in.FS, changed: map[string]bool{}, edges: map[string][]string{}}
	for _, f := range files {
		g.changed[f] = true
	}
	claimed = map[string]bool{}
	for _, t := range all {
		var hit []string
		for f := range g.reach(t) {
			if g.changed[f] {
				hit = append(hit, f)
			}
		}
		if len(hit) == 0 {
			continue
		}
		sort.Strings(hit)
		why := "reaches " + hit[0]
		if hit[0] == t {
			why = "test changed"
		}
		tests = append(tests, Test{Pkg: path.Dir(t), Name: path.Base(t), Why: why})
		for _, f := range hit {
			claimed[f] = true
		}
	}
	for _, f := range files {
		if !claimed[f] && jsScope(f) {
			unreached = append(unreached, f)
		}
	}
	return tests, claimed, unreached
}
