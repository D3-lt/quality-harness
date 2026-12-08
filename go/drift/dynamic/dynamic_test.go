package dynamic

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// ev builds a real-shaped go test -json stream: run, output frame, then the verdict.
func ev(pkg, test, action string, elapsed float64) string {
	return fmt.Sprintf(`{"Time":"2026-12-08T01:03:59.2Z","Action":"run","Package":%q,"Test":%q}`+"\n"+
		`{"Time":"2026-12-08T01:03:59.3Z","Action":"output","Package":%q,"Test":%q,"Output":"--- x\n"}`+"\n"+
		`{"Time":"2026-12-08T01:03:59.5Z","Action":%q,"Package":%q,"Test":%q,"Elapsed":%g}`+"\n",
		pkg, test, pkg, test, action, pkg, test, elapsed)
}

func run(t *testing.T, bound float64, files map[string]string, order ...string) Out {
	t.Helper()
	out, err := Run(In{Files: order, Bound: bound, Read: func(n string) ([]byte, error) { return []byte(files[n]), nil }})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFailsInSomeRuns(t *testing.T) {
	f := map[string]string{
		"a": ev("p", "TestX", "pass", 0.1),
		"b": ev("p", "TestX", "fail", 0.1),
		"c": ev("p", "TestX", "pass", 0.1),
	}
	out := run(t, 0, f, "a", "b", "c")
	if out.Drifting != 1 || len(out.Lines) != 1 || out.Lines[0] != "p TestX: fails on 1 of 3 runs (b)" {
		t.Fatalf("%+v", out)
	}
}

func TestAlwaysFailsOrPassesIsSteady(t *testing.T) {
	f := map[string]string{
		"a": ev("p", "TestF", "fail", 0.1) + ev("p", "TestP", "pass", 0.1),
		"b": ev("p", "TestF", "fail", 0.1) + ev("p", "TestP", "pass", 0.2),
	}
	out := run(t, 0, f, "a", "b")
	if out.Drifting != 0 || len(out.Lines) != 0 {
		t.Fatalf("%+v", out)
	}
}

func TestElapsedRatio(t *testing.T) {
	f := map[string]string{
		"a": ev("p", "TestS", "pass", 0.21),
		"b": ev("p", "TestS", "pass", 4.80),
		"c": ev("p", "TestS", "pass", 0.30),
	}
	out := run(t, 0, f, "a", "b", "c")
	if len(out.Lines) != 1 || out.Lines[0] != "p TestS: 0.21 s .. 4.80 s across 3 runs (x22.9)" {
		t.Fatalf("%+v", out)
	}
}

func TestRatioAtBoundIsSteady(t *testing.T) {
	f := map[string]string{"a": ev("p", "TestS", "pass", 1.0), "b": ev("p", "TestS", "pass", 3.0)}
	if out := run(t, 3.0, f, "a", "b"); out.Drifting != 0 {
		t.Fatalf("ratio exactly at bound must be steady: %+v", out)
	}
	if out := run(t, 2.9, f, "a", "b"); out.Drifting != 1 {
		t.Fatalf("ratio above bound must drift: %+v", out)
	}
}

func TestFloorHalfSecond(t *testing.T) {
	f := map[string]string{"a": ev("p", "TestS", "pass", 0.01), "b": ev("p", "TestS", "pass", 0.49)}
	if out := run(t, 0, f, "a", "b"); out.Drifting != 0 {
		t.Fatalf("max below 0.5 s: %+v", out)
	}
	f["b"] = ev("p", "TestS", "pass", 0.5)
	if out := run(t, 0, f, "a", "b"); out.Drifting != 1 {
		t.Fatalf("max at 0.5 s: %+v", out)
	}
}

func TestMissingTestReportedOnce(t *testing.T) {
	f := map[string]string{
		"a": ev("p", "TestM", "pass", 0.1),
		"b": "",
		"c": ev("p", "TestM", "pass", 0.1),
	}
	out := run(t, 0, f, "a", "b", "c")
	if out.Drifting != 1 || len(out.Lines) != 1 || out.Lines[0] != "p TestM: absent from 1 of 3 runs (b)" {
		t.Fatalf("%+v", out)
	}
}

func TestSortedAndBuildChatterIgnored(t *testing.T) {
	a := "FAIL\tbuild noise\n" + ev("z", "TestA", "pass", 0.1) + ev("a", "TestB", "pass", 0.1)
	b := ev("z", "TestA", "fail", 0.1) + ev("a", "TestB", "fail", 0.1)
	out := run(t, 0, map[string]string{"a": a, "b": b}, "a", "b")
	if len(out.Lines) != 2 || !strings.HasPrefix(out.Lines[0], "a TestB") || !strings.HasPrefix(out.Lines[1], "z TestA") {
		t.Fatalf("%+v", out)
	}
}

func TestDefaultReadAndError(t *testing.T) {
	p := t.TempDir() + "/r.json"
	if err := os.WriteFile(p, []byte(ev("p", "T", "pass", 0.1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := Run(In{Files: []string{p, p}}); err != nil || out.Drifting != 0 {
		t.Fatal(out, err)
	}
	if _, err := Run(In{Files: []string{p + ".none"}}); err == nil {
		t.Fatal("missing file must error")
	}
}
