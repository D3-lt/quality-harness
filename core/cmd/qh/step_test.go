package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStepDispatch(t *testing.T) {
	if !strings.Contains(gateOutput(t, 0, "--help"), "step |") || !strings.Contains(gateOutput(t, 0, "step", "--help"), "--check") {
		t.Fatal("step command is missing from help")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "ADR-001-sample", "tasks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(root, "ADR-001-sample.md"): "# ADR-001: Sample\n\n**Status:** Accepted\n",
		filepath.Join(dir, "T1.md"):              "# T1: Decide\n\n**Awaiting-decision:** Which format?\n\n## Acceptance\n\n```bash\nfalse\n```\n",
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := gateOutput(t, 3, "step", root, "--task", "ADR-001/T1", "--check", "S2")
	var h struct{ Ref, Action, Reason string }
	if json.Unmarshal([]byte(out), &h) != nil || h.Ref != "ADR-001/T1" || h.Action != "stopped" || !strings.Contains(h.Reason, "Which format?") {
		t.Errorf("lost decision %q", out)
	}
}
