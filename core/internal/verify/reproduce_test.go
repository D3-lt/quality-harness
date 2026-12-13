package verify

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func reproductionGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := treeGit(".", args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func reproduce(t *testing.T, task string, code int, outcome string) map[string]any {
	t.Helper()
	output := invoke(t, code, "--reproduce", task)
	var report map[string]any
	if err := json.Unmarshal([]byte(output), &report); err != nil || report["outcome"] != outcome {
		t.Fatalf("want a single %q JSON report, got %s (%v)", outcome, output, err)
	}
	if code != 0 && report["reason"] == nil {
		t.Fatalf("no reason: %s", output)
	}
	return report
}

func TestReproduceCommittedClaim(t *testing.T) {
	// The task prints a fake result. Only the verifier can supply the actual report.
	cmd := `echo '{"outcome":"failed"}'
test -s target`
	path := fixture(t, cmd)
	put(t, "target", "ok")
	repo(t)
	invoke(t, 0, path)
	reproductionGit(t, "commit", "-qam", "record a pass")
	clone := t.TempDir()
	reproductionGit(t, "clone", "--quiet", "--no-local", ".", clone)
	t.Chdir(clone)
	state := t.TempDir()
	t.Setenv("QUALITY_HARNESS_STATE_DIR", state)
	original := read(t, path)
	head := strings.TrimSpace(reproductionGit(t, "rev-parse", "HEAD"))
	task := filepath.ToSlash(path)
	blob := reproductionGit(t, "cat-file", "blob", head+":"+task)
	log, _ := section(blob, verificationLog)
	report := reproduce(t, path, 0, "reproduced")
	for key, want := range map[string]any{
		"head": head, "task": task, "task_sha256": hash(blob), "acceptance_sha256": hash(cmd), "row_sha256": hash(log[0]), "exit": float64(0),
	} {
		if report[key] != want {
			t.Errorf("%s=%v, want %v", key, report[key], want)
		}
	}
	// Hidden source changes can fool an otherwise clean git status.
	reproductionGit(t, "update-index", "--skip-worktree", "target")
	put(t, "target", "")
	if r := reproduce(t, path, 4, "unproven"); r["exit"] != nil {
		t.Fatal(r)
	}
	reproductionGit(t, "update-index", "--no-skip-worktree", "target")
	// Keep the same committed claim but break what its fence exercises.
	reproductionGit(t, "commit", "-qam", "regression")
	failed := reproduce(t, path, 1, "failed")
	if failed["head"] == head || failed["exit"] != float64(1) || failed["row_sha256"] != report["row_sha256"] {
		t.Fatal(failed)
	}
	if entries, err := os.ReadDir(state); err != nil || len(entries) > 0 || read(t, path) != original {
		t.Fatalf("changed task or receipts: %v, %v", entries, err)
	}
}

func TestReproduceRefusesUncommittedOrStaleInput(t *testing.T) {
	path := fixture(t, `if [ "$REPLAY_PROBE" = yes ]; then echo unexpected > ran; fi`)
	t.Setenv("REPLAY_PROBE", "no")
	repo(t)
	invoke(t, 0, path)
	t.Setenv("REPLAY_PROBE", "yes")
	reproduce(t, path, 4, "unproven")
	reproductionGit(t, "commit", "-qam", "claim")
	for _, bad := range []string{"../outside.md", filepath.Join(resolved("."), path), ":(glob)**/*.md", "nothing.md"} {
		reproduce(t, bad, 4, "unproven")
	}
	invoke(t, 2, "--reproduce", path, "--human", "fake")
	invoke(t, 2, "--reproduce", path, path)
	t.Run("other checkout", func(t *testing.T) {
		t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
		reproduce(t, path, 4, "unproven")
	})
	t.Run("recursion", func(t *testing.T) { t.Setenv(sweepEnv, resolved(".")); reproduce(t, path, 4, "unproven") })
	original := read(t, path)
	// A clean status alone does not establish that the task is HEAD's file.
	reproductionGit(t, "update-index", "--assume-unchanged", path)
	put(t, path, original+"\nlocal edit\n")
	reproduce(t, path, 4, "unproven")
	reproductionGit(t, "update-index", "--no-assume-unchanged", path)
	put(t, path, strings.Replace(original, "then echo", "then  echo", 1))
	reproductionGit(t, "commit", "-qam", "change the fence")
	reproduce(t, path, 4, "unproven")
	if _, err := os.Stat("ran"); !os.IsNotExist(err) {
		t.Fatal("unproved input executed")
	}
}

func TestReproduceRequiresCompleteRun(t *testing.T) {
	cmd := `case "$REPLAY_PROBE" in
 empty) echo 'no tests ran' ;;
 dirty) echo changed > result ;;
 timeout) sleep 20 ;;
 left) sleep 20 >/dev/null 2>&1 & ;;
esac`
	path := fixture(t, cmd)
	t.Setenv("REPLAY_PROBE", "")
	repo(t)
	invoke(t, 0, path)
	reproductionGit(t, "commit", "-qam", "claim")
	t.Setenv("REPLAY_PROBE", "empty")
	if r := reproduce(t, path, 1, "failed"); r["exit"] != float64(0) {
		t.Fatal(r)
	}
	t.Setenv("QUALITY_HARNESS_FENCE_TIMEOUT", "1")
	t.Setenv("REPLAY_PROBE", "timeout")
	if r := reproduce(t, path, 4, "unproven"); !strings.Contains(fmt.Sprint(r["reason"]), "timed out") {
		t.Fatal(r)
	}
	if runtime.GOOS != "windows" {
		t.Setenv("REPLAY_PROBE", "left")
		t.Setenv("QUALITY_HARNESS_FENCE_TIMEOUT", "2")
		reproduce(t, path, 4, "unproven")
	}
	t.Setenv("REPLAY_PROBE", "dirty")
	if r := reproduce(t, path, 4, "unproven"); !strings.Contains(fmt.Sprint(r["reason"]), "checkout") {
		t.Fatal(r)
	}
	if read(t, "result") == "" {
		t.Fatal("missing artifact")
	}
}

func TestReproduceRequiresAnActualRun(t *testing.T) {
	path := fixture(t, `test "$REPLAY_PROBE" = yes`)
	t.Setenv("REPLAY_PROBE", "no")
	repo(t)
	invoke(t, 1, path)
	invoke(t, 0, path, "--relock")
	reproductionGit(t, "add", ".")
	reproductionGit(t, "commit", "-qm", "a failure followed by a lock snapshot")
	t.Setenv("REPLAY_PROBE", "yes")
	if r := reproduce(t, path, 4, "unproven"); r["exit"] != nil || r["row_sha256"] != nil {
		t.Fatal(r)
	}

	invoke(t, 0, path)
	reproductionGit(t, "commit", "-qam", "a real pass")
	reproduce(t, path, 0, "reproduced")
	t.Run("working directory", func(t *testing.T) {
		t.Chdir(filepath.Dir(path))
		reproduce(t, filepath.Base(path), 4, "unproven")
	})
	if err := os.Symlink(path, "alias.md"); err == nil {
		reproductionGit(t, "add", "alias.md")
		reproductionGit(t, "commit", "-qm", "alias")
		reproduce(t, "alias.md", 4, "unproven")
	}
}

func TestReproduceRefusesInvalidClaims(t *testing.T) {
	path := fixture(t, "echo hello")
	repo(t)
	invoke(t, 0, path)
	original := read(t, path)
	log, _ := section(original, verificationLog)
	line := log[0]
	// Corrupt the tool-written row, keeping the real digest and exit status.
	base, _, _ := strings.Cut(line, " · test-lock-")
	for _, tc := range []struct{ name, row string }{
		{"impossible date", "- 2026-02-30" + line[12:]},
		{"future date", "- 9999-12-31" + line[12:]},
		{"missing lock hash", base + " · test-lock-kind:relock"},
		{"missing replacement hash", base + " · test-lock-kind:replace"},
		{"reserved command", strings.Replace(base, "echo hello", "adr-verify --relock", 1)},
		{"reserved replacement", strings.Replace(base, "echo hello", "adr-verify --relock --replace-hashes", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, path, strings.Replace(original, line, tc.row, 1))
			reproductionGit(t, "commit", "-qam", tc.name)
			if r := reproduce(t, path, 4, "unproven"); r["exit"] != nil || r["row_sha256"] != nil {
				t.Fatal(r)
			}
		})
	}
}

func TestReproduceOnlyVisibleClaims(t *testing.T) {
	const probe = `if [ "$REPLAY_PROBE" = yes ]; then echo unexpected > .git/ran; fi`
	path := fixture(t, probe)
	t.Setenv("REPLAY_PROBE", "no")
	const cmd = `printf '%s\n' '<!--literal-->'
    test -n '<!--'`
	visible := filepath.Join(filepath.Dir(path), "T2-visible.md")
	put(t, visible, taskText(cmd))
	repo(t)
	invoke(t, 0, path)
	invoke(t, 0, visible)
	original := read(t, path)
	log, _ := section(original, verificationLog)
	shell := "```bash\n" + probe + "\n```"
	hide := func(s string) string { return "<!--\n" + s + "\n-->" }
	cases := []struct{ name, from, to string }{
		{"Acceptance heading", "## Acceptance", hide("## Acceptance")},
		{"shell fence", shell, hide(shell)},
		{"Verification Log heading", "## Verification Log", hide("## Verification Log")},
		{"claim", log[0], hide(log[0])},
		{"indented fence", shell, "    ```bash\n" + probe + "\n    ```"},
		{"indented closer", log[0], "```text\n    ```\n" + log[0] + "\n\t```text\n```"},
	}
	hiddenPath := func(i int) string { return filepath.Join(filepath.Dir(path), fmt.Sprintf("T%d-hidden.md", i+3)) }
	for i, tc := range cases {
		put(t, hiddenPath(i), strings.Replace(original, tc.from, tc.to, 1))
	}
	// Hidden examples before a real fence must not shadow it. Comment
	// markers inside the real fence and its logged command are literal.
	task := read(t, visible)
	visibleLog, _ := section(task, verificationLog)
	example := "<!--\n## Acceptance\n" + shell + "\n## Verification Log\n    -->\n"
	goal := "## Goal\n\nThe output starts with `<!--`.\n\n    <!--\n\n"
	put(t, visible, strings.Replace(task, "## Acceptance\n", goal+"## Acceptance\n"+example, 1))
	reproductionGit(t, "add", ".")
	reproductionGit(t, "commit", "-qm", "commented claims and a visible claim")
	clone := t.TempDir()
	reproductionGit(t, "clone", "--quiet", "--no-local", ".", clone)
	t.Chdir(clone)
	t.Setenv("REPLAY_PROBE", "yes")
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(func() {
				probePath := filepath.Join(".git", "ran")
				if _, err := os.Stat(probePath); !os.IsNotExist(err) {
					t.Error("ran a command without visible evidence")
					os.Remove(probePath)
				}
			})
			if r := reproduce(t, hiddenPath(i), 4, "unproven"); r["exit"] != nil || r["row_sha256"] != nil {
				t.Fatal(r)
			}
		})
	}
	if r := reproduce(t, visible, 0, "reproduced"); r["acceptance_sha256"] != hash(cmd) || r["row_sha256"] != hash(visibleLog[0]) {
		t.Fatal(r)
	}

	// A marker in shell input is part of the command, even when it
	// resembles the closing fence. Keep every byte of the body.
	const heredoc = "cat <<'END'\n    ```\n    <!--\nEND"
	lines, _ := section(reproductionView(taskText(heredoc)), "Acceptance")
	if got := command(lines); got != heredoc {
		t.Errorf("Acceptance body changed: %q", got)
	}
}

func TestReproduceSeparatesOutputStreams(t *testing.T) {
	path := fixture(t, `printf progress
if [ "$REPLAY_PROBE" = empty ]; then echo 'no tests ran' >&2; fi`)
	repo(t)
	t.Setenv("REPLAY_PROBE", "")
	invoke(t, 0, path)
	reproductionGit(t, "commit", "-qam", "claim")
	t.Setenv("REPLAY_PROBE", "empty")
	if r := reproduce(t, path, 1, "failed"); r["exit"] != float64(0) {
		t.Fatal(r)
	}
}

func TestReproduceNodeAllSkipped(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node is needed for this runner fixture")
	}
	path := fixture(t, "node --test --test-reporter=spec choice.test.mjs")
	put(t, "choice.test.mjs", `import test from 'node:test'
test('case\n1 passed\ncontinued', {skip: process.env.QH_SKIP_CHOICE === '1'}, () => {})
`)
	repo(t)
	t.Setenv("QH_SKIP_CHOICE", "0")
	invoke(t, 0, path)
	reproductionGit(t, "commit", "-qam", "claim")
	t.Setenv("QH_SKIP_CHOICE", "1")
	if r := reproduce(t, path, 1, "failed"); r["exit"] != float64(0) || !strings.Contains(fmt.Sprint(r["reason"]), "scored no tests") {
		t.Fatal(r)
	}
	require(t, invoke(t, 1, path), "scored NO tests")
}

func TestNodeEmptyScore(t *testing.T) {
	// Node 24, --test-isolation=none --test-name-pattern with no matches.
	for _, prefix := range []string{"# ", "ℹ "} {
		zero := prefix + "tests 0\n" + prefix + "suites 0\n" + prefix + "pass 0\n" + prefix + "fail 0\n"
		if !scoredNothing(zero) {
			t.Errorf("accepted an empty test selection: %q", zero)
		}
		skipped := prefix + strings.Join([]string{"tests 2", "suites 0", "pass 0", "fail 0", "cancelled 0", "skipped 1", "todo 1"}, "\n"+prefix)
		if !scoredNothing(skipped) || scoredNothing(prefix+"pass 0\n"+prefix+"fail 0") {
			t.Errorf("incorrect classification of skipped or incomplete summary: %q", skipped)
		}
		for _, label := range []string{
			"﹣ case\n1 passed\ncontinued (0.25ms) # SKIP",
			"# Subtest: 1 passed\nok 1 - 1 passed # SKIP",
			"﹣ Tests: 19 (0.25ms) # SKIP",
			"not ok 2 - 2 failed # TODO\n  error: '7 passed'",
			"⚠ 2 failed (0.05ms) # TODO\n  Error: 7 passed",
		} {
			if !scoredNothing(label+"\n"+skipped) || !scoredNothing(skipped+"\n"+label) {
				t.Errorf("test descriptions or diagnostics counted as scores: %q", label)
			}
		}
		for _, report := range []string{"ok  \tcommand-line-arguments\t0.185s", "1 passed in 0.00s", "Tests:       1 skipped, 1 passed, 2 total", " Test Files  1 passed (1)\n      Tests  1 passed (1)"} {
			if scoredNothing(report+"\n"+skipped) || scoredNothing(skipped+"\n"+report) {
				t.Errorf("ignored the other suite: %s", report)
			}
		}
		for _, score := range []string{"pass 1", "fail 1"} {
			// A diagnostic can look like a single counter. It takes the
			// surrounding summary to distinguish a real second run.
			if !scoredNothing(prefix+score+"\n"+skipped) || !scoredNothing(zero+prefix+score+"\n") {
				t.Errorf("a diagnostic became a test result: %q", score)
			}
			positive := strings.Replace(skipped, strings.TrimSuffix(score, "1")+"0", score, 1)
			positive = strings.Replace(positive, "todo 1", "todo 0", 1)
			if scoredNothing(skipped+"\n"+positive) || scoredNothing(positive+"\n"+skipped) {
				t.Errorf("lost another package's actual score: %q", score)
			}
		}
	}
}
