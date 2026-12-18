package step

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/checks/io"
	"github.com/D3-lt/quality-harness/core/hooks"
)

func testPackage(t *testing.T, root, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	src := "package sample\nimport \"testing\"\nfunc TestA(t *testing.T){}\nfunc TestB(t *testing.T){}\n"
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGoResultsRequireCompletedNamedTests(t *testing.T) {
	root := t.TempDir()
	testPackage(t, root, "pkg")
	ref := checksio.TestRef{Name: "TestA", Rel: "pkg/x_test.go"}
	for _, tc := range []struct {
		name, events string
		code         int
		want         string
	}{
		{"pass", "start run:A pass:A pass", 0, "pass"},
		{"fail", "start run:A fail:A fail", 1, "fail"},
		{"skipped", "start run:A skip:A pass", 0, "unknown"},
		{"skipped child", "start run:A run:A/part skip:A/part pass:A pass", 0, "unknown"},
		{"child pass", "start run:A run:A/part pass:A/part pass:A pass", 0, "pass"},
		{"child open", "start run:A run:A/part pass:A pass", 0, "unknown"},
		{"child failure hidden", "start run:A run:A/part fail:A/part pass:A pass", 0, "unknown"},
		{"child without start", "start run:A pass:A/part pass:A pass", 0, "unknown"},
		{"child duplicate", "start run:A run:A/part pass:A/part pass:A/part pass:A pass", 0, "unknown"},
		{"nothing selected", "start pass", 0, "unknown"},
		{"wrong test", "start run:B pass:B pass", 0, "unknown"},
		{"no run", "start pass:A pass", 0, "unknown"},
		{"no package end", "start run:A pass:A", 0, "unknown"},
		{"build failed", "start fail", 1, "unknown"},
		{"process failed after pass", "start run:A pass:A pass", 2, "unknown"},
		{"package failed after pass", "start run:A pass:A fail", 1, "unknown"},
		{"failed then passed", "start run:A fail:A pass:A pass", 0, "unknown"},
		{"bad JSON", "start run:A pass:A invalid pass", 0, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkGo(root, []checksio.TestRef{ref}, func(p hooks.Process) hooks.ProcessResult {
				if p.Args[0] == "list" {
					return listed(p, "x_test.go")
				}
				if p.Name != "go" || strings.Join(p.Args, " ") != "test -json -count=1 -run ^(TestA)$ ." || filepath.Base(p.Dir) != "pkg" || p.Timeout <= 0 {
					t.Fatalf("unbounded or wrong command %+v", p)
				}
				events(p.Stdout, tc.events)
				return hooks.ProcessResult{Ended: true, Code: tc.code}
			})
			verdict := "unknown"
			if pass, ok := got.Observed[ref]; ok && got.Problem == "" {
				verdict = "fail"
				if pass {
					verdict = "pass"
				}
			}
			if verdict != tc.want {
				t.Errorf("want %s, got %+v", tc.want, got)
			}
		})
	}
}

func events(w io.Writer, stream string) {
	for _, e := range strings.Fields(stream) {
		action, name, has := strings.Cut(e, ":")
		if action == "invalid" {
			fmt.Fprintln(w, "not JSON")
			continue
		}
		if has {
			name = "Test" + name
		}
		fmt.Fprintf(w, "{\"Package\":\"sample\",\"Action\":%q,\"Test\":%q}\n", action, name)
	}
}

func TestGoCheckGroupsAndContains(t *testing.T) {
	root := t.TempDir()
	testPackage(t, root, "a")
	testPackage(t, root, "b")
	a := checksio.TestRef{Name: "TestA", Rel: "a/x_test.go"}
	b := checksio.TestRef{Name: "TestB", Rel: "a\\x_test.go"}
	c := checksio.TestRef{Name: "TestA", Rel: "b/x_test.go"}
	n := 0
	run := func(p hooks.Process) hooks.ProcessResult {
		if p.Args[0] == "list" {
			return listed(p, "x_test.go")
		}
		n++
		if filepath.Base(p.Dir) == "a" {
			events(p.Stdout, "start run:A pass:A run:B pass:B pass")
		} else {
			events(p.Stdout, "start run:A fail:A fail")
			return hooks.ProcessResult{Code: 1, Ended: true}
		}
		return hooks.ProcessResult{Code: 0, Ended: true}
	}
	got := checkGo(root, []checksio.TestRef{a, b, c}, run)
	if n != 2 || got.Problem != "" || len(got.Observed) != 3 || !got.Observed[a] || !got.Observed[b] || got.Observed[c] {
		t.Fatalf("calls=%d got=%+v", n, got)
	}
	n = 0
	for _, bad := range []checksio.TestRef{
		{Name: "TestA|TestB", Rel: a.Rel}, {Name: "TestA", Rel: "../x_test.go"}, {Name: "TestA", Rel: "..\\x_test.go"}, {Name: "TestA", Rel: filepath.Join(root, "a", "x_test.go")}, {Name: "TestA", Rel: "b/x.go"}, {Name: "TestA", Rel: "missing/x_test.go"}, {Name: "TestMissing", Rel: a.Rel},
	} {
		if invalid := checkGo(root, []checksio.TestRef{a, bad}, run); invalid.Problem == "" || n != 0 {
			t.Fatalf("unsafe or unsupported reference %+v, calls=%d, %+v", bad, n, invalid)
		}
	}
	outside := t.TempDir()
	testPackage(t, outside, "unsafe")
	if os.Symlink(filepath.Join(outside, "unsafe"), filepath.Join(root, "escape")) == nil {
		if bad := checkGo(root, []checksio.TestRef{{Name: "TestA", Rel: "escape/x_test.go"}}, run); bad.Problem == "" || n != 0 {
			t.Fatalf("outside tree: %+v", bad)
		}
	}
}

func listed(p hooks.Process, file string) hooks.ProcessResult {
	fmt.Fprintf(p.Stdout, `{"Dir":%q,"TestGoFiles":[%q]}`, p.Dir, file)
	return hooks.ProcessResult{Ended: true}
}

func TestGoCheckUsesActiveGoPackageFiles(t *testing.T) {
	root := t.TempDir()
	testPackage(t, root, "pkg")
	ref := checksio.TestRef{Name: "TestA", Rel: "pkg/x_test.go"}
	for _, fixture := range []string{"other_test.go", "malformed", "wrong-dir", "bad-exit"} {
		called := false
		got := checkGo(root, []checksio.TestRef{ref}, func(p hooks.Process) hooks.ProcessResult {
			if p.Args[0] != "list" {
				called = true
				events(p.Stdout, "start run:A pass:A pass")
				return hooks.ProcessResult{Ended: true}
			}
			switch fixture {
			case "malformed":
				fmt.Fprint(p.Stdout, "{")
				return hooks.ProcessResult{Ended: true}
			case "wrong-dir":
				p.Dir = root
				return listed(p, "x_test.go")
			case "bad-exit":
				res := listed(p, "x_test.go")
				res.Code = 2
				return res
			default:
				return listed(p, fixture)
			}
		})
		if called || got.Problem == "" || len(got.Observed) > 0 {
			t.Errorf("%s credited an unverified source: ran=%v %+v", fixture, called, got)
		}
	}
}

func TestGoCheckInterleavedPackages(t *testing.T) {
	root := t.TempDir()
	testPackage(t, root, "a")
	testPackage(t, root, "b")
	a := checksio.TestRef{Name: "TestA", Rel: "a/x_test.go"}
	b := checksio.TestRef{Name: "TestA", Rel: "b/x_test.go"}
	c := checksio.TestRef{Name: "TestB", Rel: "a/x_test.go"}
	got := checkGo(root, []checksio.TestRef{a, b, c}, func(p hooks.Process) hooks.ProcessResult {
		if p.Args[0] == "list" {
			return listed(p, "x_test.go")
		}
		if filepath.Base(p.Dir) == "a" {
			events(p.Stdout, "start run:A pass:A run:B fail:B fail")
			return hooks.ProcessResult{Ended: true, Code: 1}
		}
		events(p.Stdout, "start run:A pass:A pass")
		return hooks.ProcessResult{Ended: true}
	})
	if got.Problem != "" || !got.Observed[a] || !got.Observed[b] || got.Observed[c] || len(got.Observed) != 3 {
		t.Fatalf("incomplete results: %+v", got)
	}
}

func TestGoCheckStopsAtNestedCheckout(t *testing.T) {
	root := t.TempDir()
	testPackage(t, root, "pkg")
	if err := os.Mkdir(filepath.Join(root, "pkg", ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	got := checkGo(root, []checksio.TestRef{{Name: "TestA", Rel: "pkg/x_test.go"}}, func(p hooks.Process) hooks.ProcessResult {
		t.Fatalf("crossed checkouts: %v", p.Args)
		return hooks.ProcessResult{}
	})
	if got.Problem == "" {
		t.Fatal("missing explanation")
	}
}

func TestForeignDrivePrefixIsNotARepositoryPath(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("requires a host where a drive prefix can be a literal directory name")
	}
	root := t.TempDir()
	testPackage(t, root, "C:")
	testPackage(t, root, "ordinary")
	root = checkout(root)
	if _, _, err := declared(root, "ordinary/x_test.go"); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"C:/x_test.go", "C:\\x_test.go"} {
		if _, _, err := declared(root, rel); err == nil {
			t.Errorf("accepted a foreign drive path %q", rel)
		}
	}
}
