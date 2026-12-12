package impact

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"adrlint/impact"
)

// wantPackages fails unless the script holds a go test line for every package dir and for no other.
func wantPackages(t *testing.T, script string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if !strings.Contains(script, "'./"+d+"')") {
			t.Errorf("no go test line for package %s in\n%s", d, script)
		}
	}
	if got := strings.Count(script, "go test"); got != len(dirs) {
		t.Errorf("%d go test lines, want %d:\n%s", got, len(dirs), script)
	}
}

// The changed files are what Outside.Changed says, never a git call of emit's own: a fake list of two packages
// gives the tests of both (b imports a, so it comes along).
func TestEmitTakesChangedFilesFromOutside(t *testing.T) {
	repo, err := filepath.Abs("../../impact/testdata/repo")
	if err != nil {
		t.Fatal(err)
	}
	fake := impact.Fake{
		Pkgs: map[string][]impact.Pkg{filepath.ToSlash(repo): {
			{Path: "fixture/a", Rel: "a"},
			{Path: "fixture/b", Rel: "b", Deps: []string{"fixture/a"}},
			{Path: "fixture/c", Rel: "c"},
		}},
		H:     map[string][]impact.Span{"a/a.go": {{From: 3, To: 3}}, "c/c.go": {{From: 1, To: 1}}},
		Files: []string{"a/a.go", "c/c.go"},
	}
	out := emit(emitIn{Repo: repo, Base: "base", Head: "HEAD", Outside: fake})
	if out.Code != 0 {
		t.Fatalf("code %d err %q", out.Code, out.Err)
	}
	wantPackages(t, out.Script, "a", "b", "c")
}

// The fast check certifies the working tree, so the change set is the committed range plus what is staged, unstaged
// and untracked: a committed change in a, a staged one in d, an unstaged one in b and an untracked test in c each
// bring their package's tests.
func TestEmitCoversCommittedAndLocalChanges(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := func(pkg, ret string) string {
		return "package " + pkg + "\n\nfunc " + strings.ToUpper(pkg) + "() int { return " + ret + " }\n"
	}
	test := func(pkg string) string {
		up := strings.ToUpper(pkg)
		return "package " + pkg + "\n\nimport \"testing\"\n\nfunc Test" + up + "(t *testing.T) { _ = " + up + "() }\n"
	}
	write("go.mod", "module fx\n\ngo 1.27\n")
	for _, p := range []string{"a", "b", "c", "d", "e"} {
		write(p+"/"+p+".go", src(p, "1"))
		if p != "c" {
			write(p+"/"+p+"_test.go", test(p))
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "t@example.com")
	git("config", "user.name", "t")
	git("config", "commit.gpgsign", "false")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "topic")
	write("a/a.go", src("a", "2"))
	git("commit", "-q", "-am", "a")
	write("d/d.go", src("d", "2"))
	git("add", "d/d.go")
	write("b/b.go", src("b", "2"))
	write("c/c_test.go", test("c"))

	out := emit(emitIn{Repo: dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 {
		t.Fatalf("code %d err %q", out.Code, out.Err)
	}
	wantPackages(t, out.Script, "a", "b", "c", "d")
}

// noTestRepo is a repository with a Go module under go/ (package d has no test, package e has one) and a shell
// directory sh/ outside any module whose only test the fallback adapter finds; no JS tests, so the JS adapter is off.
func noTestRepo(t *testing.T) (string, impact.Fake) {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"go/go.mod":      "module fx\n\ngo 1.27\n",
		"go/d/d.go":      "package d\n\nfunc D() int { return 1 }\n",
		"go/e/e.go":      "package e\n\nfunc E() int { return 1 }\n",
		"go/e/e_test.go": "package e\n\nimport \"testing\"\n\nfunc TestE(t *testing.T) { _ = E() }\n",
		"sh/run.sh":      "echo run\n",
		"sh/run_test.sh": "echo test\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, impact.Fake{
		Pkgs: map[string][]impact.Pkg{filepath.ToSlash(filepath.Join(dir, "go")): {
			{Path: "fx/d", Rel: "d"},
			{Path: "fx/e", Rel: "e"},
		}},
		H: map[string][]impact.Span{"go/d/d.go": {{From: 3, To: 3}}, "go/e/e.go": {{From: 3, To: 3}}, "sh/run.sh": {{From: 1, To: 1}}},
	}
}

// A change that runs no test is never a pass: a change in a test-less Go package exits 3 naming its file on stderr and
// no script, so the caller keeps its full check; beside a file whose only tests are fallback ones (which the fast check
// cannot run) it exits 3 too, naming them, and so does the test-less package beside a package with a test (no selected
// test reaches go/d/d.go). The twin: the package with a test alone exits 0 with its go test line.
func TestEmitNoTestRunExitsThree(t *testing.T) {
	dir, fake := noTestRepo(t)
	for files, want := range map[string]string{"go/d/d.go": "go/d/d.go", "go/d/d.go sh/run.sh": "sh/run_test.sh", "go/d/d.go go/e/e.go": "go/d/d.go"} {
		fake.Files = strings.Fields(files)
		out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
		if out.Code != 3 || out.Script != "" || !strings.Contains(out.Err, want) {
			t.Errorf("%v: code %d err %q script %q, want 3, %q, no script", files, out.Code, out.Err, out.Script, want)
		}
	}
	fake.Files = []string{"go/e/e.go"}
	out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
	if out.Code != 0 || out.Err != "" {
		t.Errorf("%v: code %d err %q, want 0", fake.Files, out.Code, out.Err)
	}
	wantPackages(t, out.Script, "e")
}

// A fast check that skips a test it found is no pass: a change reaching a runnable test (a Go test, or a changed JS test)
// and also a test only the fallback adapter finds (a Python test beside a changed module, even one in the directory of a
// reached Go package, whose file name would only match nothing in the go test -run regex) prints no partial script; it
// exits 3, empty stdout, and names the deferred test on stderr, so the caller runs its full check. Fallback tests alone
// are named the same way. The twin: the runnable tests alone exit 0 with their lines.
func TestEmitFallbackTestDefersToFullCheck(t *testing.T) {
	dir, fake := noTestRepo(t)
	for rel, body := range map[string]string{
		"tests/amount.test.mjs": "import test from 'node:test'\ntest('amount', () => {})\n",
		"calc/amount.py":        "def amount():\n    return 1\n",
		"calc/test_amount.py":   "from amount import amount\n",
		"go/e/tool.py":          "def tool():\n    return 1\n",
		"go/e/test_tool.py":     "from tool import tool\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fake.H["tests/amount.test.mjs"] = []impact.Span{{From: 2, To: 2}}
	fake.H["calc/amount.py"] = []impact.Span{{From: 2, To: 2}}
	fake.H["go/e/tool.py"] = []impact.Span{{From: 2, To: 2}}
	for files, want := range map[string]string{
		"go/e/e.go calc/amount.py":             "calc/test_amount.py",
		"tests/amount.test.mjs calc/amount.py": "calc/test_amount.py",
		"go/e/e.go go/e/tool.py":               "go/e/test_tool.py",
		"calc/amount.py":                       "calc/test_amount.py",
	} {
		fake.Files = strings.Fields(files)
		out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
		if out.Code != 3 || out.Script != "" || !strings.Contains(out.Err, want) || !strings.Contains(out.Err, "keep the full check") {
			t.Errorf("%v: code %d err %q script %q, want 3, %s named, no script", files, out.Code, out.Err, out.Script, want)
		}
	}
	for files, want := range map[string]string{"go/e/e.go": "go test", "tests/amount.test.mjs": "node --test './tests/amount.test.mjs'"} {
		fake.Files = []string{files}
		out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
		if out.Code != 0 || out.Err != "" || !strings.Contains(out.Script, want) {
			t.Errorf("%v: code %d err %q script %q, want 0 and %q", files, out.Code, out.Err, out.Script, want)
		}
	}
}

// A changed file that no selected test reaches is coverage the fast check does not have, so it exits 3 naming the file,
// never a guessed whole-suite glob: a JS source no test imports (a shell glob tests/*.test.mjs would also miss
// tests/sub/c.test.mjs), and a Python module with no test beside it next to a reached JS test. The twins: the reached
// JS test alone, or beside a prose file no test could reach, exits 0 with its node line.
func TestEmitUnreachedFileDefersToFullCheck(t *testing.T) {
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"src/a.mjs":            "export const a = 1\n",
		"tests/b.test.mjs":     "import test from 'node:test'\ntest('b', () => {})\n",
		"tests/sub/c.test.mjs": "import test from 'node:test'\ntest('c', () => { throw new Error('c') })\n",
		"lib/mod.py":           "def mod():\n    return 1\n",
		"docs/readme.md":       "# readme\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fake := impact.Fake{H: map[string][]impact.Span{"src/a.mjs": {{From: 1, To: 1}}, "tests/b.test.mjs": {{From: 2, To: 2}}, "lib/mod.py": {{From: 2, To: 2}}, "docs/readme.md": {{From: 1, To: 1}}}}
	for files, want := range map[string]string{"src/a.mjs": "src/a.mjs", "tests/b.test.mjs lib/mod.py": "lib/mod.py"} {
		fake.Files = strings.Fields(files)
		out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
		if out.Code != 3 || out.Script != "" || !strings.Contains(out.Err, want) || !strings.Contains(out.Err, "keep the full check") {
			t.Errorf("%v: code %d err %q script %q, want 3, %s named, no script", files, out.Code, out.Err, out.Script, want)
		}
	}
	for _, files := range []string{"tests/b.test.mjs", "tests/b.test.mjs docs/readme.md"} {
		fake.Files = strings.Fields(files)
		out := emit(emitIn{Repo: dir, Base: "base", Head: "HEAD", Outside: fake})
		if out.Code != 0 || out.Err != "" || !strings.Contains(out.Script, "node --test './tests/b.test.mjs')") {
			t.Errorf("%v: code %d err %q script %q, want 0 and the node line of tests/b.test.mjs", files, out.Code, out.Err, out.Script)
		}
	}
}

// fixture writes files under dir and runs git there; init makes a repository with one commit on main of what was
// written so far, then checks out topic.
type fixture struct {
	t   *testing.T
	dir string
}

func (f fixture) git(args ...string) {
	f.t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", f.dir}, args...)...).CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (f fixture) write(rel, body string) {
	f.t.Helper()
	p := filepath.Join(f.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) init() {
	f.t.Helper()
	f.git("init", "-q", "-b", "main")
	f.git("config", "user.email", "t@example.com")
	f.git("config", "user.name", "t")
	f.git("config", "commit.gpgsign", "false")
	f.git("add", ".")
	f.git("commit", "-q", "-m", "base")
	f.git("checkout", "-q", "-b", "topic")
}

func goPkg(pkg string) string {
	up := strings.ToUpper(pkg)
	return "package " + pkg + "\n\nfunc " + up + "() int { return 1 }\n"
}

func goTest(pkg string) string {
	up := strings.ToUpper(pkg)
	return "package " + pkg + "\n\nimport \"testing\"\n\nfunc Test" + up + "(t *testing.T) { _ = " + up + "() }\n"
}

// A staged move of a file from package d to package x changes both packages: git's rename detection would list
// only the new path, so d's tests would be skipped. Both d and x get their go test line.
func TestEmitRenameBringsBothPackages(t *testing.T) {
	f := fixture{t, t.TempDir()}
	f.write("go.mod", "module fx\n\ngo 1.27\n")
	extra := "\n// Extra is a helper with enough lines that git pairs the move as a rename.\nfunc Extra() []string {\n\treturn []string{\"one\", \"two\", \"three\", \"four\", \"five\", \"six\", \"seven\", \"eight\"}\n}\n"
	for _, p := range []string{"d", "x"} {
		f.write(p+"/"+p+".go", goPkg(p))
		f.write(p+"/"+p+"_test.go", goTest(p))
	}
	f.write("d/extra.go", "package d\n"+extra)
	f.init()
	f.git("mv", "d/extra.go", "x/extra.go")
	f.write("x/extra.go", "package x\n"+extra)
	f.git("add", "x/extra.go")
	if out, err := exec.Command("git", "-C", f.dir, "diff", "--cached", "--name-status").Output(); err != nil || !strings.HasPrefix(string(out), "R") {
		t.Fatalf("the fixture is no rename to git: %q %v", out, err)
	}

	out := emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 {
		t.Fatalf("code %d err %q", out.Code, out.Err)
	}
	wantPackages(t, out.Script, "d", "x")
}

// --repo may name a subdirectory of the git repository (a Go module under go/): every changed path, committed or
// untracked, is relative to it, as the module root and the files it reads are, so a committed change in a and an
// untracked test in c each bring their package.
func TestEmitRepoAtSubdirectory(t *testing.T) {
	f := fixture{t, t.TempDir()}
	f.write("go/go.mod", "module fx\n\ngo 1.27\n")
	for _, p := range []string{"a", "b", "c"} {
		f.write("go/"+p+"/"+p+".go", goPkg(p))
		if p != "c" {
			f.write("go/"+p+"/"+p+"_test.go", goTest(p))
		}
	}
	f.init()
	f.write("go/a/a.go", strings.Replace(goPkg("a"), "1", "2", 1))
	f.git("commit", "-q", "-am", "a")
	f.write("go/c/c_test.go", goTest("c"))

	out := emit(emitIn{Repo: filepath.Join(f.dir, "go"), Base: "main", Head: "HEAD"})
	if out.Code != 0 {
		t.Fatalf("code %d err %q", out.Code, out.Err)
	}
	wantPackages(t, out.Script, "a", "c")
}

// fooRepo is a module with package foo (Add, Sub), an internal test of Sub only, and the extra test files given; init
// commits it on main and checks out topic.
func fooRepo(t *testing.T, extra map[string]string) fixture {
	t.Helper()
	f := fixture{t, t.TempDir()}
	f.write("go.mod", "module fx\n\ngo 1.27\n")
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Sub(a, b int) int { return a - b }\n")
	f.write("foo/int_test.go", "package foo\n\nimport \"testing\"\n\nfunc TestSubOnly(t *testing.T) { _ = Sub(1, 1) }\n")
	for rel, body := range extra {
		f.write(rel, body)
	}
	f.init()
	return f
}

// An external test package (package foo_test) is a test of foo: its test calling the changed foo.Add is selected like
// an internal one. The twin: a change to Sub selects TestSubOnly and not TestExt.
func TestEmitExternalTestPackageIsSelected(t *testing.T) {
	f := fooRepo(t, map[string]string{
		"foo/ext_test.go":  "package foo_test\n\nimport (\n\t\"testing\"\n\n\t\"fx/foo\"\n)\n\nfunc TestExt(t *testing.T) { _ = foo.Add(1, 1) }\n",
		"foo/t.go":         "package foo\n\ntype T struct{}\n\nfunc (T) M() int { return 1 }\n",
		"foo/m_test.go":    "package foo\n\nimport \"testing\"\n\nfunc TestMInt(t *testing.T) { _ = T{}.M() }\n",
		"foo/extm_test.go": "package foo_test\n\nimport (\n\t\"testing\"\n\n\t\"fx/foo\"\n)\n\nfunc TestExtM(t *testing.T) { _ = foo.T{}.M() }\n",
	})
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b + 1 }\n\nfunc Sub(a, b int) int { return a - b }\n")
	out := emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 || !strings.Contains(out.Script, "-run '^(TestExt)$' './foo'") {
		t.Errorf("Add changed: code %d err %q script %q, want 0 and TestExt run", out.Code, out.Err, out.Script)
	}
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Sub(a, b int) int { return a - b }\n")
	f.write("foo/t.go", "package foo\n\ntype T struct{}\n\nfunc (T) M() int { return 2 }\n")
	out = emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 || !strings.Contains(out.Script, "-run '^(TestExtM|TestMInt)$' './foo'") {
		t.Errorf("method M changed: code %d err %q script %q, want 0 and TestExtM with TestMInt", out.Code, out.Err, out.Script)
	}
	f.write("foo/t.go", "package foo\n\ntype T struct{}\n\nfunc (T) M() int { return 1 }\n")
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Sub(a, b int) int { return a - b - 0 }\n")
	out = emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 || !strings.Contains(out.Script, "-run '^(TestSubOnly)$' './foo'") {
		t.Errorf("Sub changed: code %d err %q script %q, want 0 and only TestSubOnly", out.Code, out.Err, out.Script)
	}
}

// A selected test in a file the default go test may leave out (a //go:build or // +build line, or a GOOS suffix in its
// name) would be "[no tests to run]" and pass unrun, so the fast check cannot run it: exit 3 naming it. The twin: a
// change reaching only the unconstrained test exits 0.
func TestEmitConstrainedTestDefersToFullCheck(t *testing.T) {
	other := "plan9"
	if runtime.GOOS == other {
		other = "windows"
	}
	files := map[string]string{
		"foo/integ_test.go":            "//go:build integration\n\npackage foo\n\nimport \"testing\"\n\nfunc TestAddInteg(t *testing.T) { _ = Add(1, 1) }\n",
		"foo/old_test.go":              "// +build slow\n\npackage foo\n\nimport \"testing\"\n\nfunc TestAddSlow(t *testing.T) { _ = Add(1, 1) }\n",
		"foo/os_" + other + "_test.go": "package foo\n\nimport \"testing\"\n\nfunc TestAddOS(t *testing.T) { _ = Add(1, 1) }\n",
	}
	f := fooRepo(t, files)
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b + 1 }\n\nfunc Sub(a, b int) int { return a - b }\n")
	out := emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 3 || out.Script != "" || !strings.Contains(out.Err, "keep the full check") {
		t.Errorf("Add changed: code %d err %q script %q, want 3 and no script", out.Code, out.Err, out.Script)
	}
	for _, name := range []string{"foo/TestAddInteg", "foo/TestAddSlow", "foo/TestAddOS"} {
		if !strings.Contains(out.Err, name) {
			t.Errorf("Add changed: %s not named in %q", name, out.Err)
		}
	}
	f.write("foo/foo.go", "package foo\n\nfunc Add(a, b int) int { return a + b }\n\nfunc Sub(a, b int) int { return a - b - 0 }\n")
	out = emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 || !strings.Contains(out.Script, "-run '^(TestSubOnly)$' './foo'") {
		t.Errorf("Sub changed: code %d err %q script %q, want 0 and only TestSubOnly", out.Code, out.Err, out.Script)
	}
}

func TestEmittedScriptRunsTestWithSpacesAndApostrophes(t *testing.T) {
	f := fixture{t, filepath.Join(t.TempDir(), "author's repo")}
	testFile := "tests/price list's copy.test.mjs"
	f.write(testFile, "console.log('selected file ran')\n")
	f.init()
	f.write(testFile, "console.log('changed file ran')\n")
	out := emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 0 {
		t.Fatalf("emit: %s", out.Err)
	}
	output, err := exec.Command("sh", "-ec", out.Script).CombinedOutput()
	if err != nil || !strings.Contains(string(output), "changed file ran") {
		t.Fatalf("selected test did not run: %v\n%s", err, output)
	}
}

func TestDeletedGoTestDefersMixedChange(t *testing.T) {
	f := fixture{t, t.TempDir()}
	f.write("go/go.mod", "module fixture\n\ngo 1.27\n")
	f.write("go/calc/calc.go", "package calc\nimport \"fmt\"\nfunc CALC() string { return fmt.Sprint(1) }\n")
	f.write("go/calc/calc_test.go", goTest("calc"))
	f.init()
	f.write("tests/valid.test.mjs", "console.log('ran')\n")
	f.git("rm", "go/calc/calc_test.go")
	out := emit(emitIn{Repo: f.dir, Base: "main", Head: "HEAD"})
	if out.Code != 3 || out.Script != "" || !strings.Contains(out.Err, "calc/calc_test.go") {
		t.Fatalf("deleted test absent from verdict: %+v", out)
	}
}
