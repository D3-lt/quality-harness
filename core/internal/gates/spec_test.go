package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/D3-lt/quality-harness/core/hooks"
)

func specFixture(t *testing.T, root, bound, tag, command string) string {
	t.Helper()
	spec := filepath.Join(root, "spec.md")
	put(t, spec, "## Use Cases\n\n### UC-1: Read\n\n## Scenarios\n\n"+
		"### UC1-S1 [happy] Works [@retired] → `gone.rs::retired`\n\n"+
		"## Facts\n\nID | Assertion | Test | Tag | Cmd\n---|---|---|---|---\n"+
		"F-1 | works | `"+bound+"` | @"+tag+" | "+command+" |\n"+
		"\n## Grill Log (appendix)\n\n| 1 | Why | F-1 |\n")
	return spec
}

func TestSpecModes(t *testing.T) {
	dir := fixture(t)
	bound := "test_selftest_fixture.py::test_gates_run"
	spec := specFixture(t, dir, bound, "draft", "")
	invoke(t, 0, "spec-verify", "--draft", spec)
	out, _ := invoke(t, 1, "spec-verify", "--spec", spec)
	has(t, out, "STRUCT  F-1: still @draft")
	specFixture(t, dir, bound, "retired", "")
	out, _ = invoke(t, 0, "spec-verify", "--implemented", spec)
	has(t, out, "@retired, but its bound test still exists", "implemented mode ran no test")
	specFixture(t, dir, "gone.py::test_missing", "spec", "")
	out, _ = invoke(t, 2, "spec-verify", spec)
	has(t, out, "NOTEST  F-1: bound test not found — file not found: gone.py")
	specFixture(t, dir, "unreadable.js::test_missing", "spec", "")
	put(t, filepath.Join(dir, "unreadable.js"), "\xff")
	out, _ = invoke(t, 4, "spec-verify", spec)
	has(t, out, "[PARTIAL]", "UNRUN   F-1: could not check", "is not UTF-8 text")
	specFixture(t, dir, "unreadable.js::test_missing", "unknown", "")
	out, _ = invoke(t, 1, "spec-verify", spec)
	has(t, out, "bad tag '@unknown'", "Facts table has no F-n rows", "cites no known Fact ID")
	_, errOut := invoke(t, 2, "spec-verify", "--spec", "--implemented", spec)
	has(t, errOut, "not allowed with argument --spec")
}

func TestSpecDefinitionsWithoutToolchains(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	for _, tc := range []struct{ file, text, found, absent string }{
		{"test_defs.py", "class TestProbe:\n    async def test_method(self): pass\n", "TestProbe::test_method[case]", "test_method"},
		{"defs.mjs", "if (x) /it's/.test(v); test.skip('found', ()=>{}); obj.test('bad', ()=>{})", "found", "bad"},
		{"defs.tsx", "const x = `it('bad', ()=>{})`; it('found', ()=>{})", "found", "bad"},
		{"defs.go", "// func TestFake(t *testing.T) {}\nfunc TestReal(t *testing.T) {}", "TestReal", "TestFake"},
		{"defs.rs", "#[tokio::test]\nasync fn passes() {}\nfn helper(){}", "passes", "helper"},
		{"defs.php", "<?php\nclass Probe { #[Test] public function passes(){} }\n$helper->test('bad', fn()=>1);\n", "passes", "bad"},
		{"more.php", "<?php\n$x=<<<'TEXT'\ntest('bad',fn()=>1);\nTEXT;\nit('works', fn()=>1);", "works", "bad"},
		{"defs.rb", "=begin\ndef test_fake\nend\n=end\nit 'works' do\nend\n", "works", "test_fake"},
		{"defs.java", "class X { @Test public void works(){} void helper(){} }", "works", "helper"},
		{"defs.kt", "@ParameterizedTest fun works() {} fun helper() {}", "works", "helper"},
		{"defs.sh", "# test_fake() { false; }\nfunction test_real() { true; }", "test_real", "test_fake"},
		{"defs.swift", "import Testing\n@Test func passes() { #expect(true) }\nfunc helper() {}", "passes", "helper"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			put(t, filepath.Join(dir, tc.file), tc.text)
			if v, why := testExists(tc.file+"::"+tc.found, dir, "", false); v != observed {
				t.Errorf("%s was not found: %s", tc.found, why)
			}
			if v, why := testExists(tc.file+"::"+tc.absent, dir, "", false); v != absent {
				t.Errorf("credited %s: %v %s", tc.absent, v, why)
			}
		})
	}
	put(t, filepath.Join(dir, "stopped.js"), "const x='unterminated\ntest('later',()=>{})\n")
	if v, why := testExists("stopped.js::later", dir, "", false); v != unknown {
		t.Fatalf("incomplete lexer: %v %s", v, why)
	}
	if v, why := testExists("passes", dir, "cargo", false); v != observed {
		t.Errorf("name-only cargo: %s", why)
	}
	put(t, filepath.Join(dir, "molecule", "smoke", "molecule.yml"), "---\n")
	if v, why := testExists("smoke", dir, "molecule", false); v != observed {
		t.Errorf("molecule: %s", why)
	}
}

func TestSpecOverrideRequiresNamedEvidence(t *testing.T) {
	if runtime.GOOS == "windows" && hooks.BashExecutable() == "" {
		t.Skip("requires Git Bash")
	}
	dir := fixture(t)
	for _, tc := range []struct {
		cmd      string
		code     int
		fragment string
	}{
		{"true", 4, "runs no test"},
		{"exit 0; test -f nowhere", 4, "runs no test"},
		{"true \\|\\| test -f nowhere", 4, "runs no test"},
		{": # no test", 4, "runs no test"},
		{"true && :", 4, "runs no test"},
		{"printf unrelated", 4, "without printing"},
		{"sleep 30 >/dev/null 2>&1 & echo test_gates_run", 4, "left a child process running"},
		{"sleep 30 >/dev/null 2>&1 & echo test_gates_run failed; exit 1", 3, "test_gates_run failed"},
		{"true; test -f nowhere", 3, "RED     F-1"},
		{"printf 'test_gates_run failed'; exit 1", 3, "RED     F-1"},
		{"test -f spec.md && echo test_gates_run", 0, "[PASS]"},
	} {
		spec := specFixture(t, dir, "test_selftest_fixture.py::test_gates_run", "implemented", "`"+tc.cmd+"`")
		out, _ := invoke(t, tc.code, "spec-verify", "--implemented", "--repo", dir, spec)
		has(t, out, tc.fragment)
		if tc.code == 4 {
			has(t, out, "[PARTIAL]", "UNRUN   F-1:")
		} else if tc.code == 3 {
			has(t, out, "[FAIL]", "RED     F-1:")
		}
	}
}

func TestSpecNeverRunsWithoutExecutionMode(t *testing.T) {
	dir := fixture(t)
	path := specFixture(t, dir, "test_selftest_fixture.py::test_gates_run", "implemented", "`echo test_gates_run > side-effect`")
	invoke(t, 0, "spec-verify", "--spec", path)
	if exists(filepath.Join(dir, "side-effect")) {
		t.Fatal("normal source lookup executed an override")
	}
}

func TestSpecCollectorAndRunner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX stub executable")
	}
	dir := fixture(t)
	bindir := filepath.Join(dir, "stub")
	stub := func(cmd, body string) {
		t.Helper()
		path := filepath.Join(bindir, cmd)
		put(t, path, "#!/bin/sh\n"+body+"\n")
		if err := os.Chmod(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bindir)
	put(t, filepath.Join(dir, "test", "a_test.go"), "func TestBound(t *testing.T) { t.Error() }\n")
	spec := specFixture(t, dir, "test/a_test.go::TestBound", "implemented", "")
	out, _ := invoke(t, 4, "spec-verify", "--collect", spec)
	has(t, out, "go collector could not be run")
	stub("go", `[ "$*" = 'test -list ^TestBound$ ./test' ] || exit 1
echo TestBound`)
	invoke(t, 0, "spec-verify", "--collect", spec)
	// The same unfinished wrapper cannot establish a test list or a
	// green result. A test failure is still evidence when cleanup succeeds.
	const leftover = "PATH=/usr/bin:/bin sleep 30 >/dev/null 2>&1 & "
	for _, answer := range []string{"echo TestBound", "echo collection setup failed; exit 1"} {
		stub("go", leftover+answer)
		out, _ = invoke(t, 4, "spec-verify", "--spec", "--collect", spec)
		has(t, out, "[PARTIAL]", "UNRUN   F-1:", "left a child process running")
	}
	stub("go", leftover+"echo '--- PASS: TestBound (0.01s)'")
	out, _ = invoke(t, 4, "spec-verify", "--implemented", spec)
	has(t, out, "[PARTIAL]", "UNRUN   F-1:")
	stub("go", leftover+"echo TestBound failed; exit 1")
	out, _ = invoke(t, 3, "spec-verify", "--implemented", "--collect", spec)
	has(t, out, "[FAIL]", "RED     F-1:", "TestBound failed", "UNRUN   F-1:")
	stub("go", "echo '--- PASS: TestBoundExtra (0.01s)'")
	out, _ = invoke(t, 4, "spec-verify", "--implemented", spec)
	has(t, out, "without reporting that TestBound ran")
	stub("go", `[ "$*" = 'test -run ^TestBound$ -count=1 -v ./test' ] || exit 1
echo '--- PASS: TestBound (0.01s)'`)
	invoke(t, 0, "spec-verify", "--implemented", spec)

	put(t, filepath.Join(dir, "web", "package.json"), "{}")
	put(t, filepath.Join(dir, "web", "node_modules", ".keep"), "")
	put(t, filepath.Join(dir, "web", "a.js"), "test('adds',()=>{})")
	specFixture(t, dir, "web/a.js::adds", "implemented", "")
	for _, tc := range []struct {
		report string
		code   int
	}{{"Tests 3 skipped", 4}, {"Tests 1 passed | 2 skipped", 0}} {
		stub("npx", fmt.Sprintf("[ \"$*\" = 'vitest run a.js -t adds' ] || exit 1\necho '%s'", tc.report))
		invoke(t, tc.code, "spec-verify", "--implemented", spec)
	}
}

func TestRunnerEvidence(t *testing.T) {
	if !cargoRan("test nested::works ... ok\n", "works") || cargoRan("test works ... ignored, needs network\ntest nested::works ... ok\n", "works") {
		t.Fatal("a cargo pass must be attributable to exactly one test")
	}
	if !selectedNothing("phpunit", "No tests executed!\n") || selectedNothing("phpunit", "OK (1 test, 1 assertion)\n") {
		t.Fatal("PHPUnit no-selection report")
	}
	root := t.TempDir()
	put(t, filepath.Join(root, "Package.swift"), "")
	path := filepath.Join("Tests", "Widget", "Check.swift")
	put(t, filepath.Join(root, path), "final class Suite: XCTestCase { func testRead() {} }")
	c, why := runner(filepath.ToSlash(path)+"::testRead", root, "swift", false)
	if why != "" || c.needle != "Widget.Suite/testRead" || !c.evidence.MatchString("Test Case '-[Widget.Suite testRead]' passed") {
		t.Fatalf("%+v %s", c, why)
	}
	if _, why := runner("Other.swift::testRead", root, "swift", false); !strings.Contains(why, "cannot attribute") {
		t.Error(why)
	}
}
