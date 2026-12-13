package hooks

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreProfileGuards(t *testing.T) {
	root := checkFixture(t, "{}")
	t.Setenv("QUALITY_HARNESS_SLOW_HOOK_MS", "120000")
	for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(key, t.TempDir())
	}
	if err := os.MkdirAll(filepath.Join("docs", "adr"), 0755); err != nil {
		t.Fatal(err)
	}
	const record = "docs/adr/ADR-001-keep.md"
	checkPut(t, record, "# ADR-001: keep this marker\n**Status:** Accepted\n**Governs:** `marker`\n")
	checkGit(t, "add", record)
	invoke := func(run func(io.Reader, io.Writer, io.Writer) int, tool, agent string, args *Obj) (string, string) {
		t.Helper()
		payload := stringify(O("hook_event_name", "PreToolUse", "cwd", root, "session_id", "core-test", "agent_type", agent, "tool_name", tool, "tool_input", args))
		var out, errOut bytes.Buffer
		if code := run(strings.NewReader(payload), &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		return out.String(), errOut.String()
	}
	normal := O("file_path", filepath.Join(root, "marker"))
	if out, diag := invoke(RunGuards, "Edit", "", normal); out != "" || diag != "" {
		t.Fatalf("ordinary edit: %q %q", out, diag)
	}
	if entries, err := os.ReadDir(os.Getenv("QUALITY_HARNESS_STATE_DIR")); err != nil || len(entries) > 0 {
		t.Fatalf("unexpected session state: %v %v", entries, err)
	}
	if out, diag := invoke(Run, "Edit", "", normal); !strings.Contains(out, "ADR-001") {
		t.Fatalf("control: full profile did not inject decision: %q %q", out, diag)
	}

	const reviewer = "quality-harness:qh-correctness-reviewer"
	const deny = `"permissionDecision":"deny"`
	for _, tc := range []struct {
		tool, agent string
		args        *Obj
		reason      string
	}{
		{"Write", reviewer, normal, "reviewer guard"},
		{"PowerShell", reviewer, O("command", "git push"), "reviewer guard"},
		{"Write", "", O("file_path", filepath.Join(stateDir(root), "checks.jsonl")), "ledger guard"},
	} {
		out, diag := invoke(RunGuards, tc.tool, tc.agent, tc.args)
		if !strings.Contains(out, deny) || !strings.Contains(out, tc.reason) || !strings.Contains(diag, tc.reason) || strings.Contains(out, "reported when you finish") {
			t.Errorf("%s: %q %q", tc.tool, out, diag)
		}
	}
	checkPut(t, ".quality-harness.json", `{"ledgers":"warn"}`)
	if out, diag := invoke(RunGuards, "Write", "", O("file_path", filepath.Join(stateDir(root), "checks.jsonl"))); !strings.Contains(out, "additionalContext") || !strings.Contains(out, "ledger guard") || strings.Contains(out, deny) || diag != "" {
		t.Fatalf("warning: %q %q", out, diag)
	}
}
