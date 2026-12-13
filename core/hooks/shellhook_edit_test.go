package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Standalone checker scripts let both gates run without rebuilding qh.
func editGatePair(t *testing.T, facts, syntax string) string {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("CLAUDE_PLUGIN_ROOT", root)
	t.Setenv("QUALITY_HARNESS_SHELL_TIMEOUT_MS", "10000")
	if err := os.Mkdir("scripts", 0755); err != nil {
		t.Fatal(err)
	}
	checkPut(t, filepath.Join("scripts", shkFactsGate), facts)
	checkPut(t, filepath.Join("scripts", "post-edit-check.sh"), syntax)
	return root
}

const editPairInput = `{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":"file.go"}}`

func TestEditHooksBOM(t *testing.T) {
	// Both checkers must see usable input, even when the host prefixes its payload.
	const checker = `case "$(cat)" in
   '{'*) echo "${0##*/}" ;;
   *) exit 44 ;;
 esac`
	editGatePair(t, checker, checker)
	var out, diag strings.Builder
	code := runEditHooks(strings.NewReader("\ufeff"+editPairInput), &out, &diag)
	parsed, err := parseJSON(out.String())
	if code != 0 || err != nil || !strict(dig(parsed, "hookSpecificOutput", "additionalContext"), shkFactsGate+"\npost-edit-check.sh") || diag.Len() != 0 {
		t.Fatalf("edit with BOM: exit %d: %s %s", code, out.String(), diag.String())
	}
}

func TestEditHooksInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal sent to the bridge alone")
	}
	const child = "QH_TEST_EDIT_BRIDGE"
	if os.Getenv(child) == "1" {
		RunBridge("shell-hook", []string{"--edit", shkFactsGate, "post-edit-check.sh"})
		return
	}
	// The bridge is a separate process. Only it receives TERM, with both
	// checkers running and each in its own process group.
	root := editGatePair(t, `echo $$ > facts.pid
 exec sleep 15`, `echo $$ > syntax.pid
 until test -s facts.pid; do sleep 0.02; done
 kill -TERM "$PPID"
 exec sleep 15`)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	result := RunBounded(Process{Name: exe, Args: []string{"-test.run=^TestEditHooksInterrupted$"}, Dir: root, Env: environ(map[string]string{child: "1"}), Stdin: strings.NewReader(editPairInput), Timeout: 6 * time.Second})
	for _, name := range []string{"facts.pid", "syntax.pid"} {
		data, err := os.ReadFile(name)
		pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
		if err != nil || parseErr != nil || pid <= 1 {
			t.Errorf("%s missing or invalid: %q, %v", name, data, err)
			continue
		}
		if checkPID(pid, false) != "dead" {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
			t.Errorf("%s outlived the interrupted edit bridge", name)
		}
	}
	if result.Err != nil || result.TimedOut || result.Code != 0 || strings.Count(result.Stderr, "interrupted during") != 2 {
		t.Fatalf("interrupted bridge: %+v", result)
	}
}
