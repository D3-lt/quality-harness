package adrgraph

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"adrlint/corpus"
	"adrlint/testlookup"
)

// ---- fixture builders: a corpus as text, read through corpus.Fake ----

const top = "/r"

func record(id, status, governs string) string {
	return "# " + id + ": a decision\n\n**Status:** " + status + "\n**Governs:** " + governs + "\n\n## Context\n\nWhy.\n"
}

type tk struct {
	status   string // a Status header in the task file; "" leaves it to the README
	deps     string
	tests    [][2]string // name, file
	fence    string      // the Acceptance command; "" is none
	vlog     []string
	affected [][2]string // file cell, why cell
	prose    string
}

func task(id string, k tk) string {
	var b strings.Builder
	b.WriteString("# Task " + id + ": a task\n\n")
	if k.status != "" {
		b.WriteString("**Status:** " + k.status + "\n")
	}
	deps := k.deps
	if deps == "" {
		deps = "none"
	}
	b.WriteString("**Depends-on:** " + deps + "\n**Covers:** none — no spec\n\n## Goal\n\n" + k.prose + "x\n\n")
	b.WriteString("## Affected Files\n\n| File | Change | Why |\n|------|--------|-----|\n")
	for _, a := range k.affected {
		b.WriteString("| " + a[0] + " | edit | " + a[1] + " |\n")
	}
	b.WriteString("\n## Acceptance\n\n")
	if k.fence != "" {
		b.WriteString("```bash\n" + k.fence + "\n```\n")
	} else {
		b.WriteString("human-observed\n")
	}
	b.WriteString("\n## Tests\n\n| Test name | File | Verifies | Covers | Steps |\n|-----------|------|----------|--------|-------|\n")
	for _, t := range k.tests {
		b.WriteString("| `" + t[0] + "` | `" + t[1] + "` | it | — | S1 |\n")
	}
	b.WriteString("\n## Verification Log\n")
	for _, v := range k.vlog {
		b.WriteString(v + "\n")
	}
	return b.String()
}

// readme writes the ID table: each row is id, status.
func readme(rows ...[2]string) string {
	var b strings.Builder
	b.WriteString("# tasks\n\n## Task Index\n\n| ID | Title | Status | Covers | Acceptance |\n|----|-------|--------|--------|------------|\n")
	for _, r := range rows {
		b.WriteString("| " + r[0] + " | t | " + r[1] + " | — | x |\n")
	}
	return b.String()
}

type fixture struct {
	files   map[string]string // repository-relative
	tracked []string
	noGit   bool
}

func (f fixture) load(t *testing.T) (*Graph, []Finding, Reader) {
	t.Helper()
	abs := map[string]string{}
	for p, s := range f.files {
		abs[top+"/"+p] = s
	}
	env := corpus.NewFake(corpus.NewFakeIn{Files: abs})
	lo, err := Load(LoadIn{Env: env, Top: top, Dir: "docs/adr", Tracked: f.tracked, TrackedOK: !f.noGit})
	if err != nil {
		t.Fatal(err)
	}
	read := func(rel string) (string, error) {
		s, ok := f.files[rel]
		if !ok {
			return "", &fs.PathError{Op: "open", Path: rel, Err: fs.ErrNotExist}
		}
		return s, nil
	}
	return lo.Graph, lo.Unproven, read
}

func run(t *testing.T, f fixture, q func(QueryIn) QueryOut) []Finding {
	t.Helper()
	g, _, read := f.load(t)
	return q(QueryIn{Graph: g, Read: read, Memo: testlookup.NewMemo()}).Findings
}

// proven keeps the findings that are contradictions, not could-not-look.
func proven(fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		if !f.Unproven {
			out = append(out, f)
		}
	}
	return out
}

func wantOne(t *testing.T, fs []Finding, a, b, words string) {
	t.Helper()
	p := proven(fs)
	if len(p) != 1 || p[0].A != a || p[0].B != b || !strings.Contains(p[0].Msg, words) {
		t.Fatalf("want one finding %s / %s %q, got %v", a, b, words, fs)
	}
	if p[0].At.Line == 0 || p[0].At.File == "" {
		t.Fatalf("a finding names its file:line, got %v", p[0])
	}
}

func wantNone(t *testing.T, fs []Finding) {
	t.Helper()
	if p := proven(fs); len(p) != 0 {
		t.Fatalf("want no contradiction, got %v", p)
	}
}

const (
	r1  = "docs/adr/ADR-001-one.md"
	r2  = "docs/adr/ADR-002-two.md"
	t1d = "docs/adr/ADR-001-one/tasks/"
	t2d = "docs/adr/ADR-002-two/tasks/"
)

// ---- (1) status ----

func statusFixture(depStatus, crossStatus string) fixture {
	return fixture{files: map[string]string{
		r1:                record("ADR-001", "Accepted", "None"),
		t1d + "README.md": readme([2]string{"T1", depStatus}, [2]string{"T2", "done"}, [2]string{"T3", crossStatus}),
		t1d + "T1-a.md":   task("ADR-001-T1", tk{}),
		t1d + "T2-b.md":   task("ADR-001-T2", tk{deps: "T1"}),
		t1d + "T3-c.md":   task("ADR-001-T3", tk{}),
		r2:                record("ADR-002", "Accepted", "None"),
		t2d + "README.md": readme([2]string{"T1", "pending"}),
		t2d + "T1-a.md":   task("ADR-002-T1", tk{deps: "ADR-001/T3"}),
	}}
}

func TestStatusDoneOnNotDone(t *testing.T) {
	wantOne(t, run(t, statusFixture("pending", "done"), Status), "ADR-001/T2", "ADR-001/T1", "status is pending")
	wantNone(t, run(t, statusFixture("done", "done"), Status))
}

func TestStatusActiveOnWithdrawn(t *testing.T) {
	wantOne(t, run(t, statusFixture("done", "withdrawn"), Status), "ADR-002/T1", "ADR-001/T3", "status is withdrawn")
	f := statusFixture("done", "done")
	f.files[r1] = record("ADR-001", "Withdrawn", "None")
	wantOne(t, run(t, f, Status), "ADR-002/T1", "ADR-001/T3", "withdrawn record")
}

func TestATaskWithNoStatusIsUnproven(t *testing.T) {
	f := statusFixture("done", "done")
	f.files[t1d+"README.md"] = readme([2]string{"T2", "done"}, [2]string{"T3", "done"})
	g, un, read := f.load(t)
	if len(un) != 1 || !un[0].Unproven || un[0].A != "ADR-001/T1" {
		t.Fatalf("a task with no status is could-not-look, got %v", un)
	}
	got := Status(QueryIn{Graph: g, Read: read})
	if len(proven(got.Findings)) != 0 || len(got.Findings) != 1 {
		t.Fatalf("a done task on a task of unknown status is unproven, never a contradiction: %v", got.Findings)
	}
}

// ---- (2) tests ----

const jsTests = "import test from 'node:test';\n" +
	"test('plain', () => {});\n" +
	"test('retired', { skip: 'ADR-130: policy retired' }, () => {});\n" +
	"test('only without go', { skip: noGo }, () => {});\n" +
	"test.skip('head skipped', () => {});\n"

const goTests = "package x\n\nimport \"testing\"\n\nfunc TestRuns(t *testing.T) {\n\tif false {\n\t\tt.Skip(\"never\")\n\t}\n}\n\nfunc TestSkipped(t *testing.T) {\n\tt.Skip(\"retired\")\n}\n"

func testsFixture(names ...[2]string) fixture {
	return fixture{files: map[string]string{
		r1:                 record("ADR-001", "Accepted", "None"),
		t1d + "README.md":  readme([2]string{"T1", "done"}, [2]string{"T2", "pending"}),
		t1d + "T1-a.md":    task("ADR-001-T1", tk{tests: names}),
		t1d + "T2-b.md":    task("ADR-001-T2", tk{tests: [][2]string{{"retired", "tests/a.test.mjs"}}}),
		"tests/a.test.mjs": jsTests,
		"go/x_test.go":     goTests,
	}}
}

func TestTestsSkippedOrMissing(t *testing.T) {
	cases := []struct {
		name, file, words string
	}{
		{"retired", "tests/a.test.mjs", "skipped test (skip: 'ADR-130"},
		{"head skipped", "tests/a.test.mjs", "skipped test (.skip("},
		{"gone", "tests/a.test.mjs", "not there"},
		{"plain", "tests/nofile.test.mjs", "not there"},
		{"TestSkipped", "go/x_test.go", "t.Skip is its first statement"},
		{"TestGone", "go/x_test.go", "not there"},
	}
	for _, c := range cases {
		t.Run(c.name+" "+c.file, func(t *testing.T) {
			wantOne(t, run(t, testsFixture([2]string{c.name, c.file}), Tests), "ADR-001/T1", "", c.words)
		})
	}
	// Clean: a plain test, a conditional skip, a Go test whose skip is conditional, and a pending task's skipped test.
	wantNone(t, run(t, testsFixture([2]string{"plain", "tests/a.test.mjs"}, [2]string{"only without go", "tests/a.test.mjs"}, [2]string{"TestRuns", "go/x_test.go"}), Tests))
}

func TestTestsProseRowIsUnprovenNotMissing(t *testing.T) {
	fs := run(t, testsFixture([2]string{"a sentence about a test", "go/x_test.go"}), Tests)
	if len(fs) != 1 || !fs[0].Unproven {
		t.Fatalf("a prose row in a Go file is could-not-look: %v", fs)
	}
}

func lockRow(digest string) string {
	payload := "check@2\tc0ffee\nbody\ttests/a.test.mjs\tplain\t" + digest + "\n"
	return "- 2026-12-08 · abc1234 · exit 1 · `x` · acceptance-sha256:00 · test-lock-sha256:ff · test-lock-b64:" + base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func locksFixture(d1, d2 string) fixture {
	return fixture{files: map[string]string{
		r1:                 record("ADR-001", "Accepted", "None"),
		t1d + "README.md":  readme([2]string{"T1", "pending"}, [2]string{"T2", "pending"}),
		t1d + "T1-a.md":    task("ADR-001-T1", tk{vlog: []string{lockRow(d1)}}),
		t1d + "T2-b.md":    task("ADR-001-T2", tk{vlog: []string{lockRow("0000"), lockRow(d2)}}),
		"tests/a.test.mjs": jsTests,
	}}
}

func TestTestsTwoLocksDisagree(t *testing.T) {
	wantOne(t, run(t, locksFixture("aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"), Tests), "ADR-001/T2", "ADR-001/T1", "two locks of \"plain\"")
	wantNone(t, run(t, locksFixture("aaaaaaaaaaaaaaaa", "aaaaaaaaaaaaaaaa"), Tests))
}

// ---- (3) ownership ----

func ownFixture(gov1, gov2, status2 string) fixture {
	return fixture{files: map[string]string{
		r1: record("ADR-001", "Accepted", gov1),
		r2: record("ADR-002", status2, gov2),
	}, tracked: []string{"src/a.go", "src/b.go", "docs/x.md"}}
}

func TestOwnershipGovernsOverlap(t *testing.T) {
	wantOne(t, run(t, ownFixture("`src/`", "src/a.go", "Accepted"), Ownership), "ADR-001", "ADR-002", "1 tracked file(s) in common, first src/a.go")
	wantOne(t, run(t, ownFixture("src/*.go", "src/b.go, docs/x.md", "Accepted"), Ownership), "ADR-001", "ADR-002", "first src/b.go")
	wantNone(t, run(t, ownFixture("src/a.go", "src/b.go", "Accepted"), Ownership))
	wantNone(t, run(t, ownFixture("src/", "src/a.go", "Withdrawn"), Ownership))
}

func TestOwnershipWithoutGitIsUnproven(t *testing.T) {
	f := ownFixture("src/", "src/a.go", "Accepted")
	f.noGit = true
	fs := run(t, f, Ownership)
	if len(fs) != 1 || !fs[0].Unproven {
		t.Fatalf("no git listing is could-not-look, never 'no overlap': %v", fs)
	}
}

func pointerFixture(p1, p2, why1, why2, status2 string) fixture {
	return fixture{files: map[string]string{
		r1:                record("ADR-001", "Accepted", "None"),
		t1d + "README.md": readme([2]string{"T1", "pending"}),
		t1d + "T1-a.md":   task("ADR-001-T1", tk{prose: "See `" + p1 + "`. ", affected: [][2]string{{"`src/a.go`", why1}}}),
		r2:                record("ADR-002", "Accepted", "None"),
		t2d + "README.md": readme([2]string{"T1", status2}),
		t2d + "T1-a.md":   task("ADR-002-T1", tk{prose: "See `" + p2 + "`. ", affected: [][2]string{{"`src/a.go`", why2}}}),
	}}
}

func TestOwnershipActiveTasksOverlap(t *testing.T) {
	wantOne(t, run(t, pointerFixture("src/a.go:10-20", "src/a.go:15", "x", "y", "pending"), Ownership), "ADR-001/T1", "ADR-002/T1", "overlapping lines of src/a.go")
	wantOne(t, run(t, pointerFixture("src/a.go:20-30", "src/a.go:10-20", "x", "y", "pending"), Ownership), "ADR-001/T1", "ADR-002/T1", "lines of src/a.go: 20-30 and 10-20")
	wantOne(t, run(t, pointerFixture("src/a.go:1", "src/a.go:50", "`Start` changes", "`Start()` too", "partial"), Ownership), "ADR-002/T1", "ADR-001/T1", "same symbol src/a.go#Start")
	wantNone(t, run(t, pointerFixture("src/a.go:10-20", "src/a.go:21-30", "`Start`", "`Stop`", "pending"), Ownership))
	wantNone(t, run(t, pointerFixture("src/a.go:10-20", "src/a.go:15", "`Start`", "`Start`", "done"), Ownership))
}

// ---- (4) graph ----

func graphFixture(back string) fixture {
	return fixture{files: map[string]string{
		r1:                record("ADR-001", "Accepted", "None"),
		t1d + "README.md": readme([2]string{"[T1](T1-a.md)", "pending"}),
		t1d + "T1-a.md":   task("ADR-001-T1", tk{deps: "ADR-002/T1"}),
		r2:                record("ADR-002", "Accepted", "None"),
		t2d + "README.md": readme([2]string{"T1", "pending"}),
		t2d + "T1-a.md":   task("ADR-002-T1", tk{deps: back}),
	}}
}

func TestGraphCycleAcrossRecords(t *testing.T) {
	wantOne(t, run(t, graphFixture("ADR-001/T1"), GraphQ), "ADR-001", "ADR-002", "cycle across records: ADR-001 -> ADR-002")
	wantNone(t, run(t, graphFixture("none"), GraphQ))
}

func TestGraphReadmeAndDanglingDependency(t *testing.T) {
	f := graphFixture("none")
	f.files[t2d+"README.md"] = readme([2]string{"T1", "pending"}, [2]string{"T2", "pending"})
	wantOne(t, run(t, f, GraphQ), "ADR-002/T2", "ADR-002", "no task file")
	f = graphFixture("none")
	f.files[t2d+"T2-b.md"] = task("ADR-002-T2", tk{status: "pending"})
	wantOne(t, run(t, f, GraphQ), "ADR-002/T2", "ADR-002", "no row in")
	f = graphFixture("ADR-003/T1")
	wantOne(t, run(t, f, GraphQ), "ADR-002/T1", "ADR-003/T1", "no task in the corpus")
}

// ---- (5) evidence ----

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func evidenceFixture(logged string) fixture {
	row := "- 2026-12-08 · abc1234 · exit 0 · `echo ok` · acceptance-sha256:" + logged + " · ms:3"
	old := "- 2026-12-01 · abc1234 · exit 0 · `echo old` · acceptance-sha256:" + sum("echo old") + " · ms:3"
	return fixture{files: map[string]string{
		r1:                record("ADR-001", "Accepted", "None"),
		t1d + "README.md": readme([2]string{"T1", "done"}),
		t1d + "T1-a.md":   task("ADR-001-T1", tk{fence: "\necho ok\n", vlog: []string{old, row}}),
	}}
}

func TestEvidenceDigestMoved(t *testing.T) {
	wantOne(t, run(t, evidenceFixture(sum("echo before")), Evidence), "ADR-001/T1", "", "is not its fence's digest now")
	wantNone(t, run(t, evidenceFixture(sum("echo ok")), Evidence))
}

func TestEvidenceNoFenceIsUnproven(t *testing.T) {
	f := evidenceFixture(sum("echo ok"))
	f.files[t1d+"T1-a.md"] = task("ADR-001-T1", tk{})
	fs := run(t, f, Evidence)
	if len(fs) != 1 || !fs[0].Unproven {
		t.Fatalf("a human-observed Acceptance is could-not-look here: %v", fs)
	}
}

// ---- candidates ----

func TestCandidatesShareANode(t *testing.T) {
	f := pointerFixture("src/a.go:1", "src/b.go:1", "`Start`", "`Start`", "pending")
	f.files[t1d+"T1-a.md"] = task("ADR-001-T1", tk{tests: [][2]string{{"plain", "tests/a.test.mjs"}}, affected: [][2]string{{"`src/a.go`", "`Start`"}}})
	f.files[t2d+"T1-a.md"] = task("ADR-002-T1", tk{tests: [][2]string{{"plain", "tests/a.test.mjs"}}})
	g, _, _ := f.load(t)
	out := Candidates(CandidatesIn{Graph: g}).Pairs
	if len(out) != 1 || out[0].A != "ADR-001/T1" || out[0].B != "ADR-002/T1" || out[0].Shared[0].Kind != "test" || out[0].Shared[0].Nodes[0] != "tests/a.test.mjs::plain" {
		t.Fatalf("one pair sharing the test, got %+v", out)
	}
	f.files[t2d+"T1-a.md"] = task("ADR-002-T1", tk{tests: [][2]string{{"other", "tests/a.test.mjs"}}})
	g, _, _ = f.load(t)
	if out := Candidates(CandidatesIn{Graph: g}).Pairs; len(out) != 0 {
		t.Fatalf("nothing shared, no pair: %+v", out)
	}
}
