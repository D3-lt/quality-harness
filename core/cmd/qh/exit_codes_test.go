package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/D3-lt/quality-harness/core/internal/plugin"
)

// Exercise the installed dispatch path, including the gates implemented in
// separate packages. The table belongs only on help, never in a JSON reply.
func gateOutput(t *testing.T, want int, name string, args ...string) string {
	t.Helper()
	t.Setenv("ADR_LINT_PLUGIN_ROOT", "")
	file, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = previous }()
	code := command(name, args)
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if code != want {
		t.Fatalf("%s %q exited %d, want %d\n%s", name, args, code, want, out)
	}
	return string(out)
}

func TestGateExitHelp(t *testing.T) {
	const heading = "\nExit codes"
	_, table, ok := strings.Cut(gateOutput(t, 0, "--help"), heading)
	if !ok {
		t.Fatal("qh --help omits the gate exit codes")
	}
	for _, name := range plugin.Gates {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(table, name) {
				t.Errorf("no row for %s", name)
			}
			for _, flag := range []string{"--help", "-h"} {
				help := gateOutput(t, 0, name, flag)
				before, got, found := strings.Cut(help, heading)
				if !found || got != table || !strings.Contains(before, name) {
					t.Fatalf("%s %s lacks its own usage and the common exit table\n%s", name, flag, help)
				}
				if strings.Contains(help, "record.py") {
					t.Errorf("%s %s still requires the removed reader", name, flag)
				}
			}
		})
	}
	for _, example := range []string{"3 UNPROVEN", "3 nothing ready", "4 could not run", "2 missing test", "case "} {
		if !strings.Contains(table, example) {
			t.Errorf("missing exit guidance %q", example)
		}
	}
}

func TestGateExitCases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.md")
	for _, tc := range []struct {
		name string
		code int
	}{
		{"adr-lint", 1}, {"adr-next", 1}, {"adr-verify", 2}, {"adr-judge", 2}, {"postmortem-verify", 2}, {"spec-verify", 4},
	} {
		if output := gateOutput(t, tc.code, tc.name, path); strings.Contains(output, "\nExit codes") {
			t.Errorf("%s appended help to its result", tc.name)
		}
	}
	gateOutput(t, 2, "spec-verify", "--wrong")
}

// Exercise the actual dispatch path. A missing input must never be confused
// with either a finding or an invocation error, even if a direct gate uses 1.
func TestGateCI(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"adr-lint", "adr-next", "adr-debt", "adr-judge", "adr-retire-check", "arch-lint", "spec-verify", "postmortem-verify"} {
		t.Run(name, func(t *testing.T) {
			gateOutput(t, 4, "ci", name, "missing.md")
			gateOutput(t, 2, "ci", name, "--bad-option")
		})
	}
	for _, args := range [][]string{
		nil, {"unknown"}, {"qh-check", "--commit"}, {"qh-check", "--baseline"},
		{"adr-lint", "--batch", "list"}, {"adr-judge", "--rubric"}, {"adr-verify", "task.md"},
		{"adr-verify", "--reproduce", "--help"}, {"adr-verify", "--reproduce", ""}, {"qh-mcp"}, {"qh-root", "extra"},
	} {
		gateOutput(t, 2, "ci", args...)
	}
	out := gateOutput(t, 4, "ci", "adr-verify", "--reproduce", "missing.md")
	if !strings.Contains(out, `"outcome":"unproven"`) {
		t.Fatalf("expected the verifier's JSON, got %q", out)
	}
	help := gateOutput(t, 0, "ci", "--help")
	for _, term := range []string{"qh ci", "0 pass", "1 finding", "2 usage", "3 unproven", "4 could not run", "--reproduce"} {
		if !strings.Contains(help, term) {
			t.Errorf("missing CI help for %s", term)
		}
	}
	if !strings.Contains(gateOutput(t, 0, "adr-lint", "--help"), help) {
		t.Error("gate help does not include the CI contract")
	}
}
