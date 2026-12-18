package step

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/D3-lt/quality-harness/core/hooks"
	"github.com/D3-lt/quality-harness/core/internal/verify"
)

func TestResumeAfterInterruption(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("QUALITY_HARNESS_STATE_DIR", t.TempDir())
	t.Setenv("QUALITY_HARNESS_FENCE_TIMEOUT", "15")
	testPackage(t, root, "pkg")
	// The first-red lock must be visible to Git, even before its first commit.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
	t.Setenv("GIT_WORK_TREE", root)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(root, ".git", "index"))
	if p := hooks.RunBounded(hooks.Process{Context: t.Context(), Name: "git", Args: []string{"init", "-q"}, Dir: root, Timeout: 30 * time.Second}); p.Err != nil || p.Code != 0 {
		t.Fatalf("git init: %v %s", p.Err, p.Stderr)
	}
	tasks := filepath.Join(root, "adr", "ADR-001-sample", "tasks")
	if err := os.MkdirAll(tasks, 0755); err != nil {
		t.Fatal(err)
	}
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, "adr", "ADR-001-sample.md"), "# ADR-001: Sample\n\n**Status:** Accepted\n")
	path := filepath.Join(tasks, "T1.md")
	// A second execution of the Acceptance would leave a trace.
	put(path, "# T1: Example\n\n**Proof map:** v1\n\n## Goal\nKeep order.\n\n## Ordered Steps\n"+
		"1. [S8] Confirm the failure.\n2. [S5] Keep the first item.\n3. [S2] Preserve duplicates.\n\n"+
		"## Acceptance\n\n```bash\necho ran >> calls\nexit 1\n```\n\n"+
		"## Tests\n| Test name | File | Verifies | Covers | Steps |\n| --- | --- | --- | --- | --- |\n"+
		"| `TestA` | `pkg/x_test.go` | first | — | S8, S5 |\n| `TestB` | `pkg/x_test.go` | duplicates | — | S8, S2 |\n\n"+
		"## Invariants\nReturn a copy.\n\n## Stop Condition\nMissing list.\n\n## Verification Log\n")
	args := []string{"adr", "--task", "ADR-001/T1"}
	eventsText := ""
	runs := 0
	execute := func(p hooks.Process) hooks.ProcessResult {
		if eventsText == "" || p.Name != "go" {
			t.Fatalf("unexpected execution: %s %v", p.Name, p.Args)
		}
		if p.Args[0] == "list" {
			return listed(p, "x_test.go")
		}
		runs++
		if strings.Join(p.Args, " ") != "test -json -count=1 -run ^(TestA|TestB)$ ." {
			t.Fatalf("arguments %q", p.Args)
		}
		events(p.Stdout, eventsText)
		code := 0
		if strings.HasSuffix(eventsText, " fail") {
			code = 1
		}
		return hooks.ProcessResult{Ended: true, Code: code}
	}
	ask := func(want int, action, id string, flags ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		got := run(append(args, flags...), &out, &errOut, execute)
		var h handoff
		if got != want || json.Unmarshal(out.Bytes(), &h) != nil || h.Action != action {
			t.Fatalf("%v: exit %d %q %q", flags, got, &out, &errOut)
		}
		if action != "inspect_evidence" && (h.Goal != "Keep order." || h.Invariants != "Return a copy." || h.Stop != "Missing list.") {
			t.Fatalf("lost intent: %q", &out)
		}
		if id == "" && h.Step != nil || id != "" && (h.Step == nil || h.Step.ID != id) {
			t.Fatalf("expected step %q: %q", id, &out)
		}
		return out.String()
	}
	ask(3, "record_red", "S8", "--resume")
	if code := verify.Main([]string{path, "--steps", "S8"}); code != 1 {
		t.Fatalf("expected a recorded failure, got %d", code)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ask(0, "implement", "S5")
	for _, tc := range []struct {
		stream     string
		code       int
		action, id string
	}{
		{"start run:A pass:A run:B fail:B fail", 1, "repair", "S2"},
		{"start run:A fail:A run:B pass:B fail", 1, "repair", "S5"},
		{"start run:A skip:A run:B pass:B pass", 4, "unrun", "S5"},
		{"start run:A pass:A run:B pass:B pass", 0, "verify_acceptance", ""},
	} {
		eventsText = tc.stream
		runs = 0
		if ask(tc.code, tc.action, tc.id, "--resume") != ask(tc.code, tc.action, tc.id, "--check", "S2") || runs != 2 {
			t.Fatalf("resume differs from checking the last step, got %d package runs", runs)
		}
	}
	// A previous red cannot authorize execution after its test disappears.
	eventsText = ""
	put(filepath.Join(root, "pkg", "x_test.go"), "package sample\n")
	ask(3, "inspect_evidence", "", "--resume")
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("step wrote evidence")
	}
	if raw, err := os.ReadFile("calls"); err != nil || strings.TrimSpace(string(raw)) != "ran" {
		t.Fatal("unexpected Acceptance run")
	}
}

func TestResumeIsExplicit(t *testing.T) {
	for _, flags := range [][]string{
		{"--check", "--resume"}, {"--resume", "--check", "S2"}, {"--check", "S2", "--resume"},
		{"--resume", "S2"}, {"--resume", "--resume"}, {"--resume=true"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"adr", "--task", "ADR-001/T1"}, flags...), &stdout, &stderr, nil)
		if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "--resume") {
			t.Errorf("%v: code %d, out %q, err %q", flags, code, &stdout, &stderr)
		}
	}
}
