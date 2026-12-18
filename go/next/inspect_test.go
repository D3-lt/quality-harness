package next

import (
	"path/filepath"
	"testing"
)

func TestInspectTaskKeepsOnlySelectedReadySource(t *testing.T) {
	root := scanRoot(t)
	dir := scanTask(t, root, "ADR-001-test")
	path := filepath.Join(dir, "T1-active.md")
	compactFile(t, path, runnable)
	compactFile(t, filepath.Join(dir, "T2-absent.md"), "# T2: Blocked\n\n**Depends-on:** T1\n\n## Acceptance\n\n```bash\ntrue\n```\n")
	foreign := filepath.Join(scanTask(t, root, "ADR-002-far"), "T1-active.md")
	env := &scanReadCounter{calls: map[string]int{}}
	inspect := func(ref string) InspectOut { return InspectTask(InspectIn{Env: env, Dir: root, Ref: ref}) }
	got := inspect("ADR-001/T1")
	if got.State != "ready" || got.Action != "review_command" || got.Text != runnable || filepath.FromSlash(got.Path) != path || filepath.FromSlash(got.Root) != root || env.calls[foreign] != 0 || env.calls[path] != 1 {
		t.Fatalf("target %+v, reads %v", got, env.calls)
	}
	if b := inspect("ADR-001/T2"); b.State != "blocked" || b.Reason != "Waiting for T1" || b.Text != "" || b.Action != "" {
		t.Errorf("blocked %+v", b)
	}
	compactFile(t, path, "# T1: Test\n\n## Acceptance\nAcceptance is human-observed: inspect\n")
	if b := inspect("ADR-001/T1"); b.Action != "needs_person" || b.Text != "" {
		t.Errorf("human %+v", b)
	}
	compactFile(t, filepath.Join(dir, "T1-duplicate.md"), runnable)
	for _, ref := range []string{"ADR-001/T1", "ADR-001/T9", "ADR-002/../T1", "--version", ""} {
		if b := inspect(ref); b.Problem == "" || b.Text != "" {
			t.Errorf("invalid %q %+v", ref, b)
		}
	}
}
