package hooks

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Count reader launches independently of how long the machine takes to run a task.
func TestCorpusProbeBatchReadiness(t *testing.T) {
	t.Setenv("QUALITY_HARNESS_BATCH_MS", "30000")
	p := corpusProbe{ctx: t.Context(), root: t.TempDir(), timeout: time.Second, scrub: func(s string) string { return s }}
	dirs := make([]string, 300)
	for i := range dirs {
		dirs[i] = filepath.Join(p.root, fmt.Sprintf("ADR-%03d sample", i), "tasks")
	}
	batch, individual := 0, 0
	retry := false
	run := func(timeout time.Duration, input io.Reader, args ...string) (ProcessResult, string, int64) {
		if timeout != p.timeout {
			t.Fatalf("timeout %s", timeout)
		}
		if input == nil {
			individual++
			if !reflect.DeepEqual(args, []string{"adr-next", dirs[2], "--json"}) {
				t.Fatalf("unexpected individual query %v", args)
			}
			return ProcessResult{}, "cannot inspect directory", 1
		}
		batch++
		var asked []string
		if !reflect.DeepEqual(args, []string{"adr-next", "--batch"}) || json.NewDecoder(input).Decode(&asked) != nil || !reflect.DeepEqual(asked, dirs) {
			t.Fatalf("unexpected batch %v, %d dirs", args, len(asked))
		}
		var out strings.Builder
		frames := json.NewEncoder(&out)
		for i, dir := range asked {
			status, answer := 3, `{"ready":[],"stopped":[],"undecided":false}`
			if i == 0 {
				status, answer = 0, `{"ready":[{"path":"T1-a.md","id":"T1","unproven":"missing"}],"stopped":[{"path":"T2-b.md","unreadable":true},{"duplicate":["T3.md","T3-b.md"]}],"undecided":true}`
			}
			if err := frames.Encode(probeMap{"i": i, "dir": dir, "warned": retry && i == 2, "status": status, "stdout": answer, "stderr": ""}); err != nil {
				t.Fatal(err)
			}
		}
		return ProcessResult{Code: 0, Stdout: out.String(), Ended: true}, "", 42
	}
	good := p.taskAnswers(dirs, run)
	if len(good) != len(dirs) || batch != 1 || individual != 0 || len(p.couldNotRun) != 0 || len(p.timings) != 1 || probeObject(p.timings[0])["target"] != "(batch)" {
		t.Fatalf("%d results, %d batches, %d singles, timings %v", len(good), batch, individual, p.timings)
	}
	first := probeObject(good[0])
	if first["undecided"] != true || probeObject(probeArray(first["ready"])[0])["unproven"] != "missing" || !reflect.DeepEqual(first["unreadable"], []any{"T2-b.md"}) || !reflect.DeepEqual(first["duplicates"], []any{[]any{"T3.md", "T3-b.md"}}) {
		t.Fatalf("readiness details lost: %v", first)
	}
	retry = true
	partial := p.taskAnswers(dirs, run)
	if batch != 2 || individual != 1 || len(p.couldNotRun) != 1 || probeObject(p.couldNotRun[0])["reader"] != "adr-next ADR-002 sample/tasks" || probeObject(partial[2])["ready"] != nil || !reflect.DeepEqual(good[3:], partial[3:]) {
		t.Fatalf("retry %d/%d errors %v", batch, individual, p.couldNotRun)
	}
}

func TestCorpusProbeUnobservedWork(t *testing.T) {
	p := corpusProbe{}
	for _, work := range []probeMap{nil, p.workSummary(probeMap{"look": "UNPROVEN", "tasksWithoutEvidence": []any{}}), p.workSummary(probeMap{"look": "ok"})} {
		differences := probeDisagreements([]any{}, work)
		report := probeMap{"look": "ok", "workNext": work, "disagreements": differences}
		text := probeSummary(report)
		att := probeAttest(report, "test", nil)
		if differences != nil || att.Disagreements != nil || strings.Contains(text, "ready 0") || !strings.Contains(text, "disagreements between readers: unknown") {
			t.Fatalf("unobserved work-next: %v, %v, %s", differences, att.Disagreements, text)
		}
		report["disagreements"] = []any{}
		if probeAttest(report, "test", nil).Disagreements != nil {
			t.Fatal("unobserved legacy count presented as zero")
		}
	}
	if got := probeDisagreements([]any{}, probeMap{"ready": []any{}}); got == nil || len(got) != 0 {
		t.Fatalf("lost measured zero: %v", got)
	}
	before := probeParse(`{"look":"ok","workNext":{"ready":[]},"disagreements":[{"task":"T.md"}]}`)
	after := probeParse(`{"look":"ok","workNext":null,"disagreements":null}`)
	if diff := strings.Join(probeDiff(before, after, func(s string) string { return s }), "\n"); strings.Contains(diff, "- T.md") {
		t.Fatalf("compared a missing observation: %s", diff)
	}
}

func TestCorpusProbeAttestBundleIdentity(t *testing.T) {
	report := probeParse(`{"probe":{"go":"go1","sha256":"digest","readers":{"sha256":"digest","git":null,"dirty":null},"native":{"look":"ok","sha256":"digest","at":"head"}},"sessionStart":{"exit":0},"look":"ok"}`)
	readers := probeObject(probeObject(report["probe"])["readers"])
	if a := probeAttest(report, "test", nil); a.At != nil || a.Look != "UNPROVEN" {
		t.Fatalf("unverified checkout: %+v", a)
	}
	readers["bundled"] = true
	if a := probeAttest(report, "test", nil); a.At != "head" || a.Look != "ok" {
		t.Fatalf("verified bundle: %+v", a)
	}
	readers["gitReason"] = "git could not be run (ENOENT)"
	if a := probeAttest(report, "test", nil); a.At != nil || a.Look != "UNPROVEN" || !strings.Contains(a.AtReason, "ENOENT") {
		t.Fatalf("failed git probe: %+v", a)
	}
}
