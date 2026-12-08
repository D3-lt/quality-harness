package impact

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Pkg is one package of a module as go list reports it, with the imports of its tests included.
type Pkg struct {
	Path string   // import path
	Rel  string   // directory relative to the module root, "." for the root
	Deps []string // every import path it depends on, tests' own included
}

// Outside is the port to the world: go list and git diff. Real runs them, Fake answers from memory.
type Outside interface {
	// GoList lists the packages of the module whose root is the absolute directory dir.
	GoList(dir string) ([]Pkg, error)
	// Hunks gives the changed line spans of every changed file. A nil map means "unknown": every func counts as changed.
	Hunks(repo, base, head string) (map[string][]Span, error)
	// Changed lists the changed files, repo-relative and slash separated. An error means the base did not resolve.
	Changed(repo, base, head string) ([]string, error)
}

// Real shells out.
type Real struct{}

func (Real) GoList(dir string) ([]Pkg, error) {
	cmd := exec.Command("go", "list", "-test", "-f", "{{.ImportPath}}\t{{.Module.Path}}\t{{join .Deps \" \"}}", "./...")
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	byPath := map[string]*Pkg{}
	var order []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 {
			continue
		}
		// "p [p.test]" and "p_test [p.test]" are the test variants of p; "p.test" is the generated main.
		base := f[0]
		if i := strings.Index(base, " "); i >= 0 {
			base = base[:i]
		}
		base = strings.TrimSuffix(strings.TrimSuffix(base, ".test"), "_test")
		p := byPath[base]
		if p == nil {
			rel := strings.Trim(strings.TrimPrefix(base, f[1]), "/")
			if rel == "" {
				rel = "."
			}
			p = &Pkg{Path: base, Rel: rel}
			byPath[base] = p
			order = append(order, base)
		}
		p.Deps = append(p.Deps, strings.Fields(f[2])...)
	}
	var pkgs []Pkg
	for _, k := range order {
		pkgs = append(pkgs, *byPath[k])
	}
	return pkgs, nil
}

// Changed is the committed range base...head; with head HEAD the working tree is what gets tested, so the staged,
// unstaged and untracked files are added. Sorted, each once. Every path is relative to repo, which may be a subdirectory
// of the work tree: diffs pass --relative, as ls-files run there already is. --no-renames lists a moved file at both
// paths, so the package it left counts as changed too.
func (Real) Changed(repo, base, head string) ([]string, error) {
	lists := [][]string{{"diff", "--name-only", "--no-renames", "--relative", "-z", base + "..." + head}}
	if head == "HEAD" {
		lists = append(lists, []string{"diff", "--name-only", "--no-renames", "--relative", "-z", "--cached"}, []string{"diff", "--name-only", "--no-renames", "--relative", "-z"}, untracked)
	}
	seen := map[string]bool{}
	var files []string
	for _, args := range lists {
		names, err := gitNames(repo, args...)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if !seen[n] {
				seen[n] = true
				files = append(files, n)
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

var untracked = []string{"ls-files", "-z", "--others", "--exclude-standard"}

// gitNames runs git in repo and splits its NUL-separated answer.
func gitNames(repo string, args ...string) ([]string, error) {
	b, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Split(string(b), "\x00") {
		if n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

var hunkHeader = regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

// Hunks diffs base...head; with head HEAD it diffs their merge base against the working tree, and every untracked file
// counts as changed from its first line to its last. Paths and renames as in Changed.
func (Real) Hunks(repo, base, head string) (map[string][]Span, error) {
	if base == "" {
		return nil, nil
	}
	rng := base + "..." + head
	if head == "HEAD" {
		mb, err := exec.Command("git", "-C", repo, "merge-base", base, "HEAD").Output()
		if err != nil {
			return nil, err
		}
		rng = strings.TrimSpace(string(mb))
	}
	cmd := exec.Command("git", "-C", repo, "diff", "-U0", "--no-color", "--no-ext-diff", "--no-renames", "--relative", rng)
	b, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	hunks := map[string][]Span{}
	cur := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "+++ b/"):
			cur = strings.TrimPrefix(line, "+++ b/")
			hunks[cur] = hunks[cur][:0:0]
		case strings.HasPrefix(line, "--- a/"):
			cur = strings.TrimPrefix(line, "--- a/") // a deleted file has no +++ b/ line
			if _, ok := hunks[cur]; !ok {
				hunks[cur] = nil
			}
		}
		if m := hunkHeader.FindStringSubmatch(line); m != nil && cur != "" {
			from, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if n == 0 { // a pure deletion after line `from`: the lines each side of the gap
				hunks[cur] = append(hunks[cur], Span{max(from, 1), from + 1})
			} else {
				hunks[cur] = append(hunks[cur], Span{from, from + n - 1})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if head == "HEAD" {
		names, err := gitNames(repo, untracked...)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			src, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(n)))
			if err != nil {
				return nil, err
			}
			hunks[n] = []Span{{1, max(bytes.Count(src, []byte("\n"))+1, 1)}}
		}
	}
	return hunks, nil
}

// Fake answers from memory: Pkgs by module root directory as given to GoList, H as Hunks, Files as Changed.
type Fake struct {
	Pkgs  map[string][]Pkg
	H     map[string][]Span
	Files []string
}

func (f Fake) GoList(dir string) ([]Pkg, error)                        { return f.Pkgs[filepath.ToSlash(dir)], nil }
func (f Fake) Hunks(string, string, string) (map[string][]Span, error) { return f.H, nil }
func (f Fake) Changed(string, string, string) ([]string, error)        { return f.Files, nil }

// WithHunks answers Hunks from H and everything else from Outside.
type WithHunks struct {
	Outside
	H map[string][]Span
}

func (w WithHunks) Hunks(string, string, string) (map[string][]Span, error) { return w.H, nil }
