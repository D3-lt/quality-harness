package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStatusCLIReadings(t *testing.T) {
	now := dateParse("2026-02-03T10:00:10.000Z")
	origin := O("event", "session.started", "at", "2026-02-03T10:00:00.000Z", "observation", O("ok", true, "tree", "tree"))
	pass := O("event", "check.passed", "after", O("tree", "tree"), "origin", "inferred", "startedAt", "2026-02-03T09:00:00.000Z")
	file := O("event", "file.written", "at", "2026-02-03T10:00:01.000Z", "observable", true)
	tests := []struct {
		log  Log
		want string
	}{
		{Log{E: []any{origin}, Complete: true}, "QH · nothing edited"},
		{Log{E: []any{origin, pass}, Complete: true}, "QH ✓ checked (inferred check)"},
		{Log{E: []any{origin, pass, file}, Complete: true}, "QH ✗ 1 unverified"},
		{Log{E: []any{origin, pass}, Complete: false}, "QH ? could not look"},
	}
	for _, tc := range tests {
		reading := observedStatus(tc.log, 0, "make check")
		if got := renderStatus(reading, now); got != tc.want+" · last observed 10s ago" {
			t.Errorf("%q, want %q", got, tc.want)
		}
		if got := renderStatus(reading, now+17*60000); got != "QH ? last observed 17m ago" {
			t.Errorf("stale: %q", got)
		}
	}
}

func TestStatusCLISessionAndBranch(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker"}`)
	checkGit(t, "commit", "-qm", "first")
	session := randomUUID()
	defer os.Remove(statuslineCache(session))
	input := O("workspace", O("current_dir", root), "session_id", session)
	now := time.Now()
	render := func() string { return statusSegment(input, float64(now.UnixMilli())) }
	if got := render(); !strings.HasPrefix(got, "QH ? unknown") {
		t.Fatal(got)
	}
	event := O("event", "session.started", "at", isoTime(now.Add(-time.Minute)), "observation", O("ok", true, "tree", "tree"))
	if err := appendCommandRow(sessionLogFile(root, session), event); err != nil {
		t.Fatal(err)
	}
	home := findGitDir(root)
	file := filepath.Join(home, bsSnapshotFile)
	ci := O("looked", true, "status", "completed", "conclusion", "failure", "failed", []string{"job", "workflow — jobs not read"})
	state := O("looked", true, "ci", ci, "ahead", 2, "behind", 1, "unreviewed", 3)
	cache := O("at", now.UnixMilli(), "state", state, "key", bsSnapshotKey(home))
	checkPut(t, file, stringify(cache))
	held, problem := takeLease(leaseDir(), "qh-check: run", root, "running")
	if problem != "" {
		t.Fatal(problem)
	}
	defer releaseLease(held)
	stale := filepath.Join(leaseDir(), "unknown.json")
	checkPut(t, stale, "{")
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	got := render()
	want := "QH · nothing edited · last observed 1m ago · CI ✗ 1 job(s) +1 unread · ↑2 ↓1 · !rev 3 · ⧗ check "
	if !strings.HasPrefix(got, want) || !exists(stale) {
		t.Fatalf("status %q, want %q, stale lease still present %v", got, want, exists(stale))
	}
	checkPut(t, file, stringify(cache.Set("key", "moved")))
	if strings.Contains(render(), "↑2") {
		t.Fatal("stale snapshot used for ahead count")
	}
	if got := statusSegment(input, float64(now.Add(20*time.Minute).UnixMilli())); !strings.Contains(got, "CI ? (20m old)") {
		t.Fatal(got)
	}
	code, out, errOut := checkCapture(t, "{", func() int { return RunStatuslineCLI(nil) })
	if code != 0 || out != "" || errOut != "" {
		t.Fatalf("bad input made noise: %d %q %q", code, out, errOut)
	}
}

func reportResult(t *testing.T, run func([]string) int, args ...string) *Obj {
	t.Helper()
	code, out, errOut := checkCapture(t, "", func() int { return run(append(args, "--json")) })
	decoded, err := parseJSON(out)
	if code != 0 || err != nil || errOut != "" {
		t.Fatalf("report exit %d: %s %s", code, out, errOut)
	}
	return decoded.(*Obj)
}

func TestStatusCLILedgerReport(t *testing.T) {
	root := checkFixture(t, `{}`)
	dir := stateDir(root)
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	skill := stringify(O("event", "skill.invoked", "skill", "quality-harness:review")) + "\n"
	checkPut(t, sessionLogFile(root, "one"), skill+skill)
	checkPut(t, sessionLogFile(root, "two"), skill)
	checkPut(t, filepath.Join(dir, "skips.jsonl"), "{\"savedMs\":3500}\n")
	passed := O("verdict", "passed", "before", O("at", "2026-01-01T10:00:00.000Z"), "after", O("at", "2026-01-01T10:00:30.000Z"))
	checkPut(t, filepath.Join(dir, "checks.jsonl"), stringify(passed)+"\n")
	answer := reportResult(t, RunLedgerReportCLI)
	if !strict(answer.Get("look"), "ok") || !strict(dig(answer, "checks", "totalMs"), float64(30000)) || !strict(dig(answer, "skips", "savedMsEstimate"), float64(3500)) {
		t.Fatal(stringify(answer))
	}
	if got := stringify(answer.Get("skills")); got != `[{"skill":"quality-harness:review","calls":3,"sessions":2}]` {
		t.Fatal(got)
	}
	checkPut(t, filepath.Join(dir, "checks.jsonl"), stringify(passed))
	checkPut(t, sessionLogFile(root, "two"), "{\n")
	partial := reportResult(t, RunLedgerReportCLI, root)
	if !strict(partial.Get("look"), "PARTIAL") || partial.Get("checks") != nil || stringify(partial.Get("unproven")) != `["sessions/two.jsonl","checks.jsonl"]` {
		t.Fatal(stringify(partial))
	}
	if got := ledgerReport(root).render(); !strings.Contains(got, "UNPROVEN") || !strings.Contains(got, "3.5 s") {
		t.Fatal(got)
	}
}

func TestStatusCLIClaimsRate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_PLUGIN_DATA", home)
	if got := reportResult(t, RunClaimsRateCLI); !isTrue(got.Get("looked")) || got.Get("rate") != nil {
		t.Fatal(stringify(got))
	}
	if got := reportResult(t, RunClaimsRateCLI, "--ledger", home); !isFalse(got.Get("looked")) {
		t.Fatal(stringify(got))
	}
	text := `{"claim":"asserted","evidence":"unverified"}
{"claim":"none","evidence":"verified"}
{"claim":"none","evidence":"no-check"}
{"claim":"future","evidence":"verified"}
{
`
	checkPut(t, filepath.Join(home, "claims.jsonl"), text)
	got := reportResult(t, RunClaimsRateCLI)
	if !strict(got.Get("rate"), 0.5) || !strict(got.Get("excluded"), float64(3)) || stringify(got.Get("unreadableLines")) != "[5]" || stringify(got.Get("unrecognisedLines")) != "[4]" {
		t.Fatal(stringify(got))
	}
	if said := tallyClaims(text).render("test"); !strings.Contains(said, "1 / 2") || !strings.Contains(said, "RETIRED") {
		t.Fatal(said)
	}
}

func TestStatusCLITrajectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "tasks")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	entry := "- 2026-03-01 · check · exit 0 · ok\n"
	green := "## Verification Log\n" + entry
	red := strings.Replace(green, "exit 0", "exit 1", 1)
	checkPut(t, filepath.Join(dir, "README.md"), red)
	checkPut(t, filepath.Join(root, "note.md"), red)
	checkPut(t, filepath.Join(dir, "green.md"), green+"```\n<<<<<<< HEAD\n=======\n>>>>>>> other\n```\n")
	checkPut(t, filepath.Join(dir, "red.md"), strings.ReplaceAll(red, "\n", "\r"))
	checkPut(t, filepath.Join(dir, "conflict.md"), green+"<<<<<<< HEAD\n```\n=======\n>>>>>>> other\n```\n")
	checkPut(t, filepath.Join(dir, "mutation.md"), "## Mutation Log\r\n- 2026-03-01 · mutant killed · ok\r\n- 2026-03-01 · mutant survived · survived\r\n")
	checkPut(t, filepath.Join(dir, "none.md"), "no evidence")
	checkPut(t, filepath.Join(dir, "unjudged.md"), "## Verification Log\n- 2026-03-01 · unreadable exit\n")
	got := reportResult(t, RunTrajectoryMetricsCLI, root)
	expected := map[string]float64{"rate": 0.5, "tasks": 6, "unreadable": 1, "unevidenced": 1, "evidenced": 4, "redEntries": 1, "killed": 1, "survived": 1, "outcomeOnly": 2, "unjudgedEntries": 1}
	for key, want := range expected {
		if !strict(got.Get(key), want) {
			t.Fatalf("%s wanted %v in %s", key, want, stringify(got))
		}
	}
	missing := reportResult(t, RunTrajectoryMetricsCLI, filepath.Join(root, "absent"))
	if missing.Get("rate") != nil || len(missing.Get("unreadableDirs").([]any)) != 1 {
		t.Fatal(stringify(missing))
	}
}

func TestStatusCLICorpusReport(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("CLAUDE_PLUGIN_ROOT", home)
	if err := os.Mkdir(".claude-plugin", 0700); err != nil {
		t.Fatal(err)
	}
	checkPut(t, filepath.Join(".claude-plugin", "plugin.json"), `{"version":"1.0.0"}`)
	corpus := filepath.Join(home, "a corpus")
	dir := filepath.Join(corpus, "ADR-1", "tasks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	checkPut(t, filepath.Join(corpus, "ADR-1.md"), "record")
	checkPut(t, filepath.Join(dir, "T1.md"), "## Verification Log\n- 2026-03-01 · check · exit 0 · ok\n")
	answer := reportResult(t, RunCorpusReportCLI, corpus)
	if !strict(answer.Get("version"), "1.0.0") || !strict(answer.Get("records"), float64(1)) || stringify(dig(answer, "totals", "outcomeOnlyFiles")) != `["ADR-1/tasks/T1.md"]` || strings.Contains(stringify(answer), home) {
		t.Fatal(stringify(answer))
	}
	said := collectCorpus(corpus).render()
	if !strings.Contains(said, "adr-verify --sweep 'a corpus'") || !strings.Contains(said, "UNRUN") {
		t.Fatal(said)
	}
	outside := filepath.Join(t.TempDir(), "private")
	missing := reportResult(t, RunCorpusReportCLI, outside)
	if !strict(missing.Get("root"), outsideCorpus) || !isTrue(missing.Get("rootUnreadable")) || missing.Get("totals") != nil || missing.Get("records") != nil || strings.Contains(stringify(missing), "private") {
		t.Fatal(stringify(missing))
	}
}
