package gates

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"adrlint/corpus"
	"adrlint/testlookup"
	"adrlint/textx"

	"github.com/D3-lt/quality-harness/core/hooks"
)

func detectStack(root string) string {
	has := func(path string) bool { return exists(join(root, path)) }
	switch {
	case has("composer.json"):
		if has("vendor/bin/pest") {
			return "pest"
		}
		return "phpunit"
	case has("pyproject.toml") || has("pytest.ini") || has("setup.cfg"):
		return "pytest"
	case has("Cargo.toml"):
		return "cargo"
	case has("go.mod"):
		return "go"
	case has("Package.swift"):
		return "swift"
	case has("package.json"):
		return "vitest"
	case isDir(join(root, "molecule")):
		return "molecule"
	}
	return ""
}

// For a monorepo, an installed runner or module marker by the test file
// takes precedence over the repository's default stack.
func pathStack(root, path string) (stack, dir string) {
	if path == "" {
		return "", ""
	}
	here := filepath.Dir(join(root, slash(path)))
	for contained(here, root) {
		has := func(name string) bool { return exists(join(here, name)) }
		switch {
		case has("go.mod"):
			return "go", here
		case has("Package.swift"):
			return "swift", here
		case has("vendor/bin/phpunit"):
			return "phpunit", here
		case has("vendor/bin/pest"):
			return "pest", here
		case has("package.json") && has("node_modules"):
			return "vitest", here
		}
		if here == root || here == filepath.Dir(here) {
			break
		}
		here = filepath.Dir(here)
	}
	return "", ""
}

func goPackage(path string) string {
	if path == "" {
		return "./..."
	}
	dir := filepath.ToSlash(filepath.Dir(slash(path)))
	if dir == "." || dir == "" {
		return "."
	}
	return "./" + dir
}

var (
	swiftType    = regexp.MustCompile(`\b(?:class|struct|actor|enum|extension)` + sp + "+(`?" + wordChar + "+`?(?:" + sp + `*\.` + sp + "*`?" + wordChar + "+`?)*)[^{;]*\\{")
	cargoLine    = regexp.MustCompile("(?m)^test (" + nonSpace + `+) \.\.\. (.+?)` + sp + "*$")
	vitestLine   = regexp.MustCompile("(?m)^" + sp + "*Tests" + sp + `+([^\n]*)`)
	phpunitEmpty = regexp.MustCompile("(?m)^No tests executed!")
)

func swiftIdentity(root, path, name string) (string, *regexp.Regexp) {
	parts := strings.Split(slash(pyPath(slash(path))), "/")
	if len(parts) < 3 || parts[0] != "Tests" {
		return "", nil
	}
	target := parts[1]
	text, err := readText(join(root, slash(path)))
	if err != nil {
		return "", nil
	}
	masked := testlookup.NewMemo().MaskLockNoncode(text, testlookup.MaskOpts{Swift: true})
	q := regexp.QuoteMeta(name)
	signature := regexp.MustCompile(`\bfunc` + sp + "+`?" + q + "`?" + sp + "*[<(]")
	matches := signature.FindAllStringIndex(masked, 2)
	if len(matches) != 1 {
		return "", nil
	}
	at := matches[0][0]
	enclosing := ""
	for _, m := range swiftType.FindAllStringSubmatchIndex(masked, -1) {
		open := m[1] - 1
		if open < at && at < testlookup.MatchingBrace(masked, open) {
			candidate := strings.Join(strings.FieldsFunc(masked[m[2]:m[3]], textx.IsSpace), "")
			if enclosing != "" || strings.ContainsAny(candidate, ".`") {
				return "", nil
			}
			enclosing = candidate
		}
	}
	ran := "Test " + q + `\([^)]*\) passed`
	if enclosing == "" {
		return target + "." + name, regexp.MustCompile(ran)
	}
	xctest := `Test Case '-\[` + regexp.QuoteMeta(target) + `\.` + regexp.QuoteMeta(enclosing) + " " + q + `\]' passed`
	return target + "." + enclosing + "/" + name, regexp.MustCompile(xctest + "|" + ran)
}

type testCommand struct {
	stack, dir, name, needle string
	argv                     []string
	evidence                 *regexp.Regexp
	collect                  bool
}

// Only --collect and --implemented request the project's own toolchain.
// All normal source checks, including JS and Python, are in-process Go.
func runner(test, root, stack string, collect bool) (testCommand, string) {
	path, name := splitBinding(test)
	dir := root
	if !collect {
		if local, cwd := pathStack(root, path); local != "" {
			stack, dir = local, cwd
			if rel, err := filepath.Rel(cwd, join(root, slash(path))); err == nil {
				path = rel
			}
		}
	}
	c := testCommand{stack: stack, dir: dir, name: name, needle: name, collect: collect}
	switch stack {
	case "pytest":
		c.argv = []string{"pytest", "-q", test}
		if collect {
			c.argv = []string{"pytest", "--collect-only", "-q", test}
		}
	case "pest", "phpunit":
		c.argv = []string{filepath.Join("vendor", "bin", stack), "--filter", name}
		if collect {
			c.argv = append(c.argv, "--list-tests")
		}
	case "vitest":
		action := "run"
		if collect {
			action = "list"
		}
		c.argv = []string{"npx", "vitest", action, path, "-t", name}
	case "cargo":
		c.argv = []string{"cargo", "test", name}
		if collect {
			c.argv = append(c.argv, "--", "--list")
		}
	case "molecule":
		action := "test"
		if collect {
			action = "list"
		}
		c.argv = []string{"molecule", action, "-s", name}
	case "go":
		q := regexp.QuoteMeta(name)
		filter := "^" + q + "$"
		if collect {
			c.argv = []string{"go", "test", "-list", filter, goPackage(path)}
		} else {
			c.argv = []string{"go", "test", "-run", filter, "-count=1", "-v", goPackage(path)}
			c.evidence = regexp.MustCompile("(?m)^" + sp + "*--- PASS: " + q + "(?:" + sp + "|$)")
		}
	case "swift":
		c.needle, c.evidence = swiftIdentity(dir, path, name)
		if c.needle == "" {
			return c, "cannot attribute a Swift run to " + test + ": bind a file under Tests/<Target>/ whose function sits where this gate can place it — a bare name would credit a same-named test in any suite or target"
		}
		c.argv = []string{"swift", "test", "--filter", c.needle}
		if collect {
			c.argv = []string{"swift", "test", "list"}
		}
	default:
		return c, "no runner detected for this repository, and " + test + " has no command override. Give the binding one — a `Cmd` cell on a fact's row, or a trailing cmd:`<command>` on a scenario heading — or bind it to a test under a directory whose project markers name a runner spec-verify knows."
	}
	return c, ""
}

func (c testCommand) execute(timeout time.Duration) hooks.ProcessResult {
	result := hooks.RunBounded(hooks.Process{Name: c.argv[0], Args: c.argv[1:], Dir: c.dir, Timeout: timeout})
	result.Stdout = universalLines(corpus.DecodeReplace([]byte(result.Stdout)))
	result.Stderr = universalLines(corpus.DecodeReplace([]byte(result.Stderr)))
	if errors.Is(result.Err, exec.ErrNotFound) || os.IsNotExist(result.Err) {
		result.Err = fmt.Errorf("[Errno 2] No such file or directory: '%s'", c.argv[0])
	} else if result.TimedOut {
		result.Err = fmt.Errorf("command timed out after %d seconds", int(timeout.Seconds()))
	} else if result.Err == nil && !result.Ended {
		result.Err = errors.New("could not confirm that the runner and its children stopped")
	} else if result.Err == nil && result.Left && (c.collect || result.Code == 0) {
		// An incomplete list cannot establish presence or absence. An
		// observed test failure still outranks an incomplete run (ADR-005).
		result.Err = errors.New("the runner left a child process running")
	}
	return result
}

func lastOutput(out string) string {
	n := textx.Len(out)
	return textx.Slice(out, max(0, n-300), n)
}

func collectTest(test, root, stack string) (testVerdict, string) {
	c, problem := runner(test, root, stack, true)
	if problem != "" {
		return unrun, problem
	}
	r := c.execute(5 * time.Minute)
	if r.Err != nil {
		return unrun, fmt.Sprintf("the %s collector could not be run (%s). Install it, drop --collect to inspect the source instead, or give the binding a override; nothing here says whether the test exists.", stack, r.Err)
	}
	if r.Code != 0 && strip(r.Stdout) == "" && strip(r.Stderr) == "" {
		return unrun, fmt.Sprintf("the %s collector exited %d with no output", stack, r.Code)
	}
	if r.Code == 0 && (strings.Contains(r.Stdout, c.needle) || stack == "pytest") {
		return observed, ""
	}
	return absent, lastOutput(r.Stdout + r.Stderr)
}

func cargoRan(out, name string) bool {
	matches, passed := 0, false
	for _, m := range cargoLine.FindAllStringSubmatch(out, -1) {
		if m[1] == name || strings.HasSuffix(m[1], "::"+name) {
			matches++
			passed = m[2] == "ok"
		}
	}
	return matches == 1 && passed
}

func selectedNothing(stack, out string) bool {
	switch stack {
	case "phpunit":
		return phpunitEmpty.MatchString(out)
	case "vitest":
		for _, m := range vitestLine.FindAllStringSubmatch(out, -1) {
			if strings.Contains(m[1], "skipped") && !strings.Contains(m[1], "passed") {
				return true
			}
		}
	}
	return false
}

func runOverride(item binding, root string) (testVerdict, string) {
	shell, arg := "/bin/sh", "-c"
	if runtime.GOOS == "windows" {
		shell, arg = hooks.BashExecutable(), "-lc"
	}
	if shell == "" {
		return unrun, "no POSIX shell was found, so the Cmd override was not run. Install Git for Windows or set CLAUDE_CODE_GIT_BASH_PATH; cmd.exe cannot run `VAR=value cmd` or a quoted `bash -c`"
	}
	if hooks.OverrideRunsNothing(item.cmd) {
		return unrun, "the Cmd override `" + item.cmd + "` runs no test: it exits 0 whatever the code does, so it cannot show the bound test passing. Give the binding a command that runs that test"
	}
	c := testCommand{dir: root, argv: []string{shell, arg, item.cmd}}
	result := c.execute(30 * time.Minute)
	if result.Err != nil {
		return unrun, "the Cmd override could not be run: " + result.Err.Error()
	}
	out := result.Stdout + result.Stderr
	if result.Code != 0 {
		return failed, lastOutput(out)
	}
	_, name := splitBinding(item.test)
	if name == "" || !strings.Contains(out, name) {
		return unrun, "the Cmd override `" + item.cmd + "` exited 0 without printing `" + name + "`, so nothing shows the bound test ran. Make the command print the runner's report line for that test (a verbose flag usually does)"
	}
	return observed, ""
}

func testRuns(item binding, root, stack string) (testVerdict, string) {
	if item.cmd != "" {
		return runOverride(item, root)
	}
	c, problem := runner(item.test, root, stack, false)
	if problem != "" {
		return unrun, problem
	}
	result := c.execute(30 * time.Minute)
	if result.Err != nil {
		return unrun, "the " + c.stack + " command could not be run: " + result.Err.Error()
	}
	out := result.Stdout + result.Stderr
	if result.Code != 0 {
		return failed, lastOutput(out)
	}
	if c.evidence != nil && !c.evidence.MatchString(out) || c.stack == "cargo" && !cargoRan(out, c.name) {
		return unrun, "the " + c.stack + " runner exited 0 without reporting that " + c.name + " ran — a filter that selects nothing exits 0 there, so this is not a pass"
	}
	if selectedNothing(c.stack, out) {
		return unrun, "the " + c.stack + " runner exited 0 reporting that no test ran — a filter that selects nothing exits 0 there, so this is not a pass"
	}
	return observed, ""
}
