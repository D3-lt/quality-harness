package hooks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Use ordinary files so an unexpected amount of output cannot block on an
// undrained pipe. CLI tests sharing the process streams run sequentially.
func checkCapture(t *testing.T, input string, invoke func() int) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	file := func(name string) *os.File {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	in, out, errOut := file("stdin"), file("stdout"), file("stderr")
	if _, err := in.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr
	defer func() { os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr }()
	os.Stdin, os.Stdout, os.Stderr = in, out, errOut
	code := invoke()
	return code, checkGet(t, out.Name()), checkGet(t, errOut.Name())
}

func TestReviewCLIValidation(t *testing.T) {
	q := reviewRequest{host: "codex", effort: "high", model: "pinned"}
	for _, bad := range []string{"VERDICT: APPROVE", `{"status":"invalid","findings":[]}`, `{"status":"blocking","findings":[]}`,
		`{"status":"clean","findings":[{"severity":"blocking"}]}`, `{"status":"clean","findings":{}}`} {
		if got := q.parse(bad); !strict(got.Get("status"), "unavailable") || !strict(got.Get("bound"), "unproven") {
			t.Fatal(stringify(got))
		}
	}
	clean := q.parse(`{"status":"clean","findings":[],"model":"other"}`)
	if !strict(clean.Get("model"), "pinned") || !strict(clean.Get("reportedModel"), "other") || !strict(clean.Get("bound"), "disagrees") {
		t.Fatal(stringify(clean))
	}
	limited := q.parse(`{"status":"evidence-limited","findings":[]}`)
	if !strict(limited.Get("bound"), "pinned") || limited.Has("reportedModel") {
		t.Fatal(stringify(limited))
	}
	q.model = ""
	if got := q.parse(`{"status":"clean","model":"as-printed","findings":[]}`); !strict(got.Get("bound"), "unproven") || !strict(got.Get("model"), "as-printed") {
		t.Fatal(stringify(got))
	}
	if verdictStatus("VERDICT: APPROVE\nVERDICT: REQUEST CHANGES — see above") != "blocking" || verdictStatus("VERDICT: APPROVE\nVERDICT: not parsed") != "unparsed" {
		t.Fatal("did not use the last verdict")
	}
	t.Setenv("QUALITY_HARNESS_CODEX_MODEL", "bad model")
	code, out, _ := checkCapture(t, "", func() int { return RunHostReviewCLI([]string{"--host", "codex"}) })
	if code != 2 || !strings.Contains(out, "is not a model name") {
		t.Fatalf("invalid model: %d %q", code, out)
	}
}

func TestReviewCLIRecordsResolvedRangeAndPinnedModels(t *testing.T) {
	root := checkFixture(t, `{}`)
	checkGit(t, "commit", "-qm", "first")
	base := checkGit(t, "rev-parse", "HEAD")
	checkPut(t, "marker", "edited\n")
	checkGit(t, "commit", "-qam", "second")
	head := checkGit(t, "rev-parse", "HEAD")
	q := reviewRequest{host: "codex", repo: root, scope: "base " + base, model: "chosen", effort: "xhigh", requirements: "criterion", evidence: `{"exitCode":0}`}
	var scratch string
	launcher := reviewLauncher{resolve: func(s string) string { return s }, run: func(p Process) ProcessResult {
		if p.Timeout <= 0 {
			t.Fatal("no timeout")
		}
		if slices.Contains(p.Args, "--help") {
			return ProcessResult{Stdout: "--ignore-user-config"}
		}
		prompt := p.Args[len(p.Args)-1]
		if !strings.Contains(prompt, "criterion") || !strings.Contains(prompt, q.evidence) {
			t.Fatalf("missing context in %q", prompt)
		}
		switch p.Name {
		case "codex":
			if !slices.Contains(p.Args, "--ignore-user-config") || !slices.Contains(p.Args, `sandbox_mode="read-only"`) || !slices.Contains(p.Args, `model_reasoning_effort="xhigh"`) {
				t.Fatal(p.Args)
			}
			file := reviewArg(p.Args, "-o", "")
			scratch = filepath.Dir(file)
			checkPut(t, file, `{"status":"clean","findings":[],"model":"printed"}`)
			return ProcessResult{Stdout: "progress"}
		case "claude":
			if reviewArg(p.Args, "--tools", "") != "Read,Grep,Glob" || reviewArg(p.Args, "--permission-mode", "") != "dontAsk" || p.Dir != root {
				t.Fatal(p.Args)
			}
			scratch = reviewArg(p.Args, "--add-dir", "")
			diff := checkGet(t, filepath.Join(scratch, "scope.diff"))
			if !strings.Contains(diff, "+edited") {
				t.Fatal(diff)
			}
			result := "```json\n" + `{"status":"blocking","findings":[{"file":"marker","problem":"p","impact":"i","evidence":"e","minimal_fix":"f","severity":"blocking"}]}` + "\n```"
			return ProcessResult{Stdout: stringify(O("is_error", false, "result", result))}
		case "cursor":
			if !slices.Contains(p.Args, "--trust") || reviewArg(p.Args, "--mode", "") != "ask" || reviewArg(p.Args, "--sandbox", "") != "enabled" {
				t.Fatal(p.Args)
			}
			checkGit(t, "commit", "--allow-empty", "-qm", "concurrent")
			return ProcessResult{Code: 1, Stdout: "workspace\nneed trust\n"}
		}
		t.Fatal("unexpected host")
		return ProcessResult{}
	}}
	if got := launcher.review(q); !strict(got.Get("bound"), "disagrees") || exists(scratch) {
		t.Fatal(stringify(got))
	}
	q.host, q.model, q.effort = "claude", reviewClaudeModel, ""
	if got := launcher.review(q); !strict(got.Get("status"), "blocking") || exists(scratch) {
		t.Fatal(stringify(got))
	}
	q.host, q.model = "cursor", ""
	if got := launcher.review(q); !strict(got.Get("reason"), "agent exited 1: need trust") {
		t.Fatal(stringify(got))
	}
	rows := checkRows(t, root, "reviews")
	if len(rows) != 3 || !strict(rows[0].Get("reportedModel"), "printed") || !strict(rows[1].Get("findings"), float64(1)) || !strict(rows[2].Get("status"), "unavailable") {
		t.Fatalf("wrong review count or state: %d", len(rows))
	}
	for _, row := range rows {
		if !strict(row.Get("base"), base) || !strict(row.Get("head"), head) || !isFalse(row.Get("exact")) {
			t.Fatal(stringify(row))
		}
	}
	if got := bsReviewedHeads(cloneStateDirSpawn(root, true)); !slices.Equal(got, []string{head}) {
		t.Fatal(got)
	}
}

func TestReviewCLIPromptFile(t *testing.T) {
	root := checkFixture(t, `{}`)
	checkGit(t, "commit", "-qm", "first")
	checkGit(t, "tag", "v1.2.3")
	checkPut(t, "prompt", "read only")
	t.Setenv("QUALITY_HARNESS_CODEX_MODEL", "selected")
	launcher := reviewLauncher{resolve: func(s string) string { return s }, run: func(p Process) ProcessResult {
		if slices.Contains(p.Args, "--help") {
			return ProcessResult{}
		}
		if !slices.Contains(p.Args, "--skip-git-repo-check") || reviewArg(p.Args, "-m", "") != "selected" || p.Args[len(p.Args)-1] != "read only" {
			t.Fatal(p.Args)
		}
		return ProcessResult{Stdout: "answer\nVERDICT: APPROVE"}
	}}
	run := func(ref string) int {
		return launcher.cli([]string{"--host", "codex", "--repo", root, "--range", ref, "--prompt-file", "prompt", "--skip-git-repo-check"})
	}
	code, out, errOut := checkCapture(t, "", func() int { return run("v1.2.3..HEAD") })
	if code != 0 || out != "answer\nVERDICT: APPROVE\n" || errOut != "" {
		t.Fatalf("%d: %s %s", code, out, errOut)
	}
	code, _, errOut = checkCapture(t, "", func() int { return run("v1.2.3...HEAD") })
	if code != 2 || !strings.Contains(errOut, "--range must") {
		t.Fatal(errOut)
	}
	if rows := checkRows(t, root, "reviews"); len(rows) != 1 || !strict(rows[0].Get("status"), "clean") || rows[0].Get("findings") != nil {
		t.Fatal("incorrect review record")
	}
}
