// Package impact answers one question for any language: which tests can a change reach, and why. Words:
// docs/port/impact.md. The Go adapter reads package dependencies (a goList port) and the call graph (go/parser);
// every other file falls back to the test files beside it. Outside calls (go list, git) sit behind Outside, with
// Real and Fake, so a test never needs a toolchain it does not plan to use.
package impact

import (
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
)

// Span is a range of lines of the new version of a file, both ends included.
type Span struct{ From, To int }

// Test is one test that a change can reach and the reason it was picked. Fallback marks a test file the fallback adapter
// found: no runner of the fast check runs it, whatever directory it sits in. Constrained marks a Go test in a file the
// default go test may leave out (a build constraint, a GOOS/GOARCH name): run by name it would pass as "no tests to run".
type Test struct {
	Pkg, Name, Why        string
	Fallback, Constrained bool
}

// In is the whole input. Files are repo-relative, slash separated. FS nil means the working tree at Repo.
type In struct {
	Repo, Base, Head string
	Files            []string
	Outside          Outside
	FS               fs.FS
}

// Out is the whole answer: Tests sorted by package and name, the Go packages reached (repo-relative dirs),
// and Fallback when some changed file was not handled by the Go adapter.
type Out struct {
	Tests     []Test
	Packages  []string
	Fallback  bool
	Node      []Test   // JS adapter: test files to run with node --test (Pkg = directory, Name = file)
	Unreached []string // changed code files no selected test reaches (prose excluded), sorted
}

// Run selects the tests of one change. It is a pure function of In and what Outside answers.
func Run(in In) (Out, error) {
	if in.Outside == nil {
		in.Outside = Real{}
	}
	if in.FS == nil {
		in.FS = os.DirFS(in.Repo)
	}
	hunks, err := in.Outside.Hunks(in.Repo, in.Base, in.Head)
	if err != nil {
		return Out{}, err
	}
	goOut, rest, err := goAdapter(in, hunks)
	if err != nil {
		return Out{}, err
	}
	out := goOut
	if jsTests, claimed, unreached := jsAdapter(in, rest); len(jsTests) > 0 || len(unreached) > 0 {
		out.Node = jsTests
		out.Unreached = append(out.Unreached, unreached...)
		named := map[string]bool{}
		for _, f := range unreached {
			named[f] = true
		}
		var left []string
		for _, f := range rest {
			if !claimed[f] && !named[f] {
				left = append(left, f)
			}
		}
		rest = left
	}
	if len(rest) > 0 {
		out.Fallback = true
		tests, unfound := fallbackAdapter(in.FS, rest)
		out.Tests = append(out.Tests, tests...)
		for _, f := range unfound {
			if !isProse(f) {
				out.Unreached = append(out.Unreached, f)
			}
		}
	}
	sort.Strings(out.Unreached)
	sort.SliceStable(out.Tests, func(i, j int) bool {
		a, b := out.Tests[i], out.Tests[j]
		if a.Pkg != b.Pkg {
			return a.Pkg < b.Pkg
		}
		return a.Name < b.Name
	})
	uniq := out.Tests[:0]
	for i, t := range out.Tests {
		if i == 0 || t.Pkg != out.Tests[i-1].Pkg || t.Name != out.Tests[i-1].Name {
			uniq = append(uniq, t)
		}
	}
	out.Tests = uniq
	return out, nil
}

// fallbackAdapter picks, for each changed file, the test files in its directory and in a test/tests/__tests__
// subdirectory; a changed test file picks itself. unfound are the files beside which it found no test.
func fallbackAdapter(fsys fs.FS, files []string) (tests []Test, unfound []string) {
	seen := map[string]bool{}
	found := false // a test beside the current file, even one an earlier file already picked
	add := func(dir, name, why string) {
		found = true
		if k := dir + "/" + name; !seen[k] {
			seen[k] = true
			tests = append(tests, Test{Pkg: dir, Name: name, Why: why, Fallback: true})
		}
	}
	for _, f := range files {
		found = false
		dir := path.Dir(f)
		why := "same directory as " + f
		if isTestFile(path.Base(f)) {
			add(dir, path.Base(f), "test changed")
		}
		for _, d := range []string{dir, path.Join(dir, "test"), path.Join(dir, "tests"), path.Join(dir, "__tests__")} {
			ents, err := fs.ReadDir(fsys, d)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if !e.IsDir() && isTestFile(e.Name()) {
					add(d, e.Name(), why)
				}
			}
		}
		if !found {
			unfound = append(unfound, f)
		}
	}
	return tests, unfound
}

// isProse is a file no test could reach: documentation text.
func isProse(f string) bool {
	switch strings.ToLower(path.Ext(f)) {
	case ".md", ".markdown", ".txt", ".rst", ".adoc":
		return true
	}
	return false
}

func isTestFile(name string) bool {
	switch ext := path.Ext(name); {
	case ext == ".bats":
		return true
	case strings.HasPrefix(name, "test_"):
		return true
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	return strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec")
}
