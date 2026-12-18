package step

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"adrlint/checks/io"
	"adrlint/checks/task"
	"github.com/D3-lt/quality-harness/core/hooks"
)

type runner func(hooks.Process) hooks.ProcessResult

type testGroup struct {
	dir    string
	names  []string
	byName map[string]checksio.TestRef
}

// Bind names to direct declarations in the named files before running any
// package. A matching name in another file must not rescue a missing test.
func declared(root, rel string) (string, map[string]bool, error) {
	local, err := filepath.Localize(strings.ReplaceAll(rel, "\\", "/"))
	// Localize accepts drive-prefixed names as ordinary paths on Unix.
	if err != nil || (len(local) > 1 && local[1] == ':') || !strings.HasSuffix(local, "_test.go") {
		return "", nil, fmt.Errorf("expected a repository-relative Go test file")
	}
	path := filepath.Join(root, local)
	real, err := filepath.EvalSymlinks(path)
	if err != nil || real != path {
		return "", nil, fmt.Errorf("missing file or symbolic link")
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("expected a regular file")
	}
	dir := filepath.Dir(real)
	file, err := parser.ParseFile(token.NewFileSet(), real, nil, parser.SkipObjectResolution)
	if err != nil {
		return "", nil, fmt.Errorf("cannot parse Go test file")
	}
	names := make(map[string]bool)
	for _, decl := range file.Decls {
		if f, ok := decl.(*ast.FuncDecl); ok && f.Recv == nil && strings.HasPrefix(f.Name.Name, "Test") {
			names[f.Name.Name] = true
		}
	}
	return dir, names, nil
}

func groupsFor(root string, refs []checksio.TestRef) ([]*testGroup, error) {
	if root == "" {
		return nil, fmt.Errorf("cannot locate the task's Git root")
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve the task's Git root")
	}
	var groups []*testGroup
	byDir := make(map[string]*testGroup)
	type source struct {
		dir   string
		names map[string]bool
	}
	files := make(map[string]source)
	for _, ref := range refs {
		rel := strings.ReplaceAll(ref.Rel, "\\", "/")
		src, ok := files[rel]
		if !ok {
			src.dir, src.names, err = declared(base, rel)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", ref.Rel, err)
			}
			files[rel] = src
		}
		if !src.names[ref.Name] {
			return nil, fmt.Errorf("cannot find a direct Go test named %s in %s", ref.Name, ref.Rel)
		}
		group := byDir[src.dir]
		if group == nil {
			if checkout(src.dir) != base {
				return nil, fmt.Errorf("%s is in a different checkout", ref.Rel)
			}
			group = &testGroup{dir: src.dir, byName: make(map[string]checksio.TestRef)}
			byDir[src.dir] = group
			groups = append(groups, group)
		}
		if _, ok := group.byName[ref.Name]; ok {
			return nil, fmt.Errorf("ambiguous test %s in a single package", ref.Name)
		}
		group.byName[ref.Name] = ref
		group.names = append(group.names, ref.Name)
	}
	return groups, nil
}

// Discard excess test chatter but never grade a truncated stream.
type capture struct {
	buf      bytes.Buffer
	overflow bool
}

func (c *capture) Write(p []byte) (int, error) {
	if c.overflow || len(p) > 4<<20-c.buf.Len() {
		c.overflow = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

func checkGo(root string, refs []checksio.TestRef, run runner) task.StepResults {
	groups, err := groupsFor(root, refs)
	if err != nil {
		return task.StepResults{Problem: err.Error()}
	}
	out := task.StepResults{Observed: map[checksio.TestRef]bool{}}
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	env := append(os.Environ(), "GOFLAGS=")
	invoke := func(dir string, args ...string) (*bytes.Buffer, int) {
		var data capture
		p := run(hooks.Process{Context: ctx, Name: "go", Args: args, Dir: dir, Env: env, Timeout: 2 * time.Minute, Stdout: &data, Stderr: io.Discard})
		if p.WaitPending || p.TimedOut || p.Err != nil || !p.Ended || p.Left || p.Signal != "" || data.overflow {
			return nil, -1
		}
		return &data.buf, p.Code
	}
	prefix := 0
	for _, group := range groups {
		// The Go executable can have different release tags and configuration
		// from the toolchain that built qh. Bind each name to an active source.
		list, status := invoke(group.dir, "list", "-json=Dir,TestGoFiles,XTestGoFiles", ".")
		if list == nil || status != 0 || !group.active(list.Bytes()) {
			return task.StepResults{Problem: "Cannot confirm the named test files in the active Go package. Check go list and the build tags."}
		}
		// Names came from Go identifiers. No shell, flags or Acceptance command
		// are read from the task. Group by package to build each at most once.
		data, code := invoke(group.dir, "test", "-json", "-count=1", "-run", "^("+strings.Join(group.names, "|")+")$", ".")
		if data == nil {
			return task.StepResults{Problem: "Go test output was incomplete or exceeded the time or size limit"}
		}
		if !group.observe(data, code, out.Observed) {
			return task.StepResults{Problem: "No complete Go test result. Check the package build and test output."}
		}
		// Only stop on a failure once all references before it are known.
		// One package may contain the first and last tests of the prefix.
		for prefix < len(refs) {
			pass, observed := out.Observed[refs[prefix]]
			if !observed {
				break
			}
			if !pass {
				return out
			}
			prefix++
		}
	}
	return out
}

func (g *testGroup) active(data []byte) bool {
	var pkg struct {
		Dir                       string
		TestGoFiles, XTestGoFiles []string
	}
	if json.Unmarshal(data, &pkg) != nil || pkg.Dir == "" {
		return false
	}
	dir, err := filepath.EvalSymlinks(pkg.Dir)
	if err != nil || dir != g.dir {
		return false
	}
	for _, ref := range g.byName {
		file := filepath.Base(strings.ReplaceAll(ref.Rel, "\\", "/"))
		if !slices.Contains(pkg.TestGoFiles, file) && !slices.Contains(pkg.XTestGoFiles, file) {
			return false
		}
	}
	return true
}

func (g *testGroup) observe(src io.Reader, exit int, out map[checksio.TestRef]bool) bool {
	dec := json.NewDecoder(src)
	started, skipped := map[string]bool{}, map[string]bool{}
	open := map[string]int{}
	childFailed := map[string]bool{}
	pkg, end := "", ""
	failed := false
	for {
		var e struct{ Action, Package, Test string }
		err := dec.Decode(&e)
		if err == io.EOF {
			break
		}
		if err != nil || end != "" || e.Package == "" {
			return false
		}
		if pkg == "" {
			if e.Action != "start" || e.Test != "" {
				return false
			}
			pkg = e.Package
			continue
		}
		if pkg != e.Package {
			return false
		}
		if e.Action == "output" || e.Action == "pause" || e.Action == "cont" {
			continue
		}
		if e.Test == "" {
			end = e.Action
			continue
		}
		name, _, child := strings.Cut(e.Test, "/")
		ref, ok := g.byName[name]
		if !ok {
			return false
		}
		if _, done := out[ref]; done {
			return false
		}
		if child && !started[name] {
			return false
		}
		if e.Action == "run" {
			if started[e.Test] {
				return false
			}
			started[e.Test] = true
			if child {
				open[name]++
			}
			continue
		}
		if !started[e.Test] {
			return false
		}
		delete(started, e.Test)
		if child {
			open[name]--
			switch e.Action {
			case "skip":
				skipped[name] = true
			case "fail":
				childFailed[name] = true
			case "pass":
			default:
				return false
			}
			continue
		}
		if open[name] != 0 || childFailed[name] && e.Action != "fail" {
			return false
		}
		switch e.Action {
		case "pass":
			if !skipped[name] {
				out[ref] = true
			}
		case "fail":
			out[ref] = false
			failed = true
		case "skip":
			skipped[name] = true
		default:
			return false
		}
	}
	return len(started) == 0 && ((exit == 0 && end == "pass" && !failed) || (exit == 1 && end == "fail" && failed))
}
