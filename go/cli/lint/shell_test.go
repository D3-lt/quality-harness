package lint

import (
	"adrlint/checks/task"
	"os"
	"os/exec"
	"sync"
	"testing"
)

func TestSyntaxStartsBashOncePerDistinctFenceInThisRun(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	start := bashCalls.Load()
	for range 2 {
		var shell realShell
		var wg sync.WaitGroup
		for fence, want := range map[string]string{"echo hello\n": "ok", "if broken\n": "error"} {
			for range 12 {
				wg.Go(func() {
					if got := shell.Syntax(task.SyntaxIn{Fence: fence}); got.Status != want {
						t.Errorf("%q => %v, want %s", fence, got, want)
					}
				})
			}
		}
		wg.Wait()
	}
	if calls := bashCalls.Load() - start; calls != 4 {
		t.Fatalf("started bash %d times, want four (two texts on two runs)", calls)
	}
}

func TestSyntaxDoesNotRememberAnUnavailableShell(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash unavailable")
	}
	var shell realShell
	in := task.SyntaxIn{Fence: "echo hello\n"}
	old := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	if got := shell.Syntax(in); got.Status != "unrun" {
		t.Fatalf("missing shell: %+v", got)
	}
	t.Setenv("PATH", old)
	if got := shell.Syntax(in); got.Status != "ok" {
		t.Fatalf("after restoring bash: %+v", got)
	}
}
