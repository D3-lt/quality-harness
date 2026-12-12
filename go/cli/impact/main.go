// Package impact implements qh-impact, which prints the shell commands for tests a change can reach.
// Exit 3: not applicable (base unresolved, no changed file in a Go module, the change reaches no test that would run,
// or it reaches a test the fast check cannot run: one only the fallback adapter found); no script is printed and the
// caller keeps its own check, never a pass that ran nothing or skipped a test it found.
package impact

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"adrlint/impact"
)

// Main computes the fast check for the specified revision pair.
func Main(args []string) int {
	flags := flag.NewFlagSet("qh-impact", flag.ContinueOnError)
	repo := flags.String("repo", ".", "repository root")
	base := flags.String("base", "origin/main", "base ref")
	head := flags.String("head", "HEAD", "head ref")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	out := emit(emitIn{Repo: *repo, Base: *base, Head: *head})
	if out.Err != "" {
		fmt.Fprintln(os.Stderr, out.Err)
	}
	if out.Script != "" {
		fmt.Println(out.Script)
	}
	return out.Code
}

// emitIn is the whole input of emit. Outside nil means impact.Real.
type emitIn struct {
	Repo, Base, Head string
	Outside          impact.Outside
}

// emitOut is the script to print, the exit code and a message for stderr.
type emitOut struct {
	Script string
	Code   int
	Err    string
}

// emit builds the shell for the tests the change can reach; the changed files come from Outside.Changed.
func emit(in emitIn) emitOut {
	if in.Outside == nil {
		in.Outside = impact.Real{}
	}
	files, err := in.Outside.Changed(in.Repo, in.Base, in.Head)
	if err != nil {
		return emitOut{Code: 3, Err: fmt.Sprint("qh-impact: base not resolved: ", err)}
	}
	out, err := impact.Run(impact.In{Repo: in.Repo, Base: in.Base, Head: in.Head, Files: files, Outside: in.Outside})
	if err != nil {
		return emitOut{Code: 2, Err: fmt.Sprint("qh-impact: ", err)}
	}
	// A test found by how it was found, not by its directory: a fallback test beside a reached Go package would
	// otherwise go into that package's -run regex, match nothing, and pass unrun; so would a constrained Go test.
	var fb []string
	byPkg := map[string][]string{}
	for _, t := range out.Tests {
		if t.Fallback || t.Constrained {
			fb = append(fb, t.Pkg+"/"+t.Name)
		} else {
			byPkg[t.Pkg] = append(byPkg[t.Pkg], t.Name)
		}
	}
	// A test found and not run, or a changed file no selected test reaches, would make a script of the rest a false
	// pass: name them and defer to the full check.
	var gaps []string
	if len(fb) > 0 {
		sort.Strings(fb)
		gaps = append(gaps, fmt.Sprintf("%d test(s) found that the fast check cannot run: %s", len(fb), strings.Join(fb, ", ")))
	}
	if len(out.Unreached) > 0 {
		gaps = append(gaps, fmt.Sprintf("%d changed file(s) no selected test reaches: %s", len(out.Unreached), strings.Join(out.Unreached, ", ")))
	}
	if len(gaps) > 0 {
		return emitOut{Code: 3, Err: "qh-impact: " + strings.Join(gaps, "; ") + "; keep the full check"}
	}
	if len(out.Packages) == 0 && len(out.Node) == 0 {
		return emitOut{Code: 3}
	}
	var lines []string
	for _, p := range out.Packages {
		tests := byPkg[p]
		if len(tests) == 0 {
			continue
		}
		mod := modRoot(in.Repo, p)
		rel, _ := filepath.Rel(mod, p)
		lines = append(lines, fmt.Sprintf("(cd %s && go test -count=1 -run '^(%s)$' %s)", shellQuote(filepath.ToSlash(filepath.Join(in.Repo, mod))), strings.Join(tests, "|"), shellQuote("./"+filepath.ToSlash(rel))))
	}
	if len(out.Node) > 0 {
		var args []string
		for _, t := range out.Node {
			args = append(args, shellQuote("./"+t.Pkg+"/"+t.Name))
		}
		lines = append(lines, fmt.Sprintf("(cd %s && node --test %s)", shellQuote(filepath.ToSlash(in.Repo)), strings.Join(args, " ")))
	}
	if len(lines) == 0 { // only test-less packages: nothing would run, so this is no pass
		return emitOut{Code: 3, Err: "qh-impact: the change reaches no test; keep the full check"}
	}
	return emitOut{Script: strings.Join(lines, "\n")}
}

// The emitted command is read by a POSIX shell, including Git Bash on Windows.
func shellQuote(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

// modRoot is the nearest directory at or above dir (repo-relative) that holds a go.mod.
func modRoot(repo, dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(repo, d, "go.mod")); err == nil || d == "." {
			return d
		}
	}
}
