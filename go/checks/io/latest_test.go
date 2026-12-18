package checksio

import (
	"strings"
	"testing"
	"time"

	"adrlint/corpus"
)

// The recorded world (ca4206b4c) predates date checks in CheckVerification.
// Replay its day as well as its files, independently of the test host's clock.
func (replayEnv) Now(corpus.NowIn) corpus.NowOut {
	return corpus.NowOut{Time: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)}
}

func TestCheckVerificationLatestAcceptance(t *testing.T) {
	const command = "go test ./..."
	task := Task{ID: "T1", Text: "**Status:** done", AccAll: command, AccFirst: command}
	suffix := " · `" + command + "` · acceptance-sha256:" + acceptanceDigest(command) + " · ms:1250"
	green := "- 2025-11-02 · abcd · exit 0" + suffix
	// The last run was appended with an earlier date. The log orders runs, not clocks.
	failed := "- 2025-11-01 · abcd · exit 7" + suffix
	check := func(log ...string) []string {
		task.VLog = log
		return CheckVerification(VerificationIn{Tasks: []Task{task}}).Findings.Blocking
	}
	if got := check(failed); len(got) != 1 || !strings.Contains(got[0], "no exit-0 entry") {
		t.Fatalf("initial failure needs the missing pass diagnostic, got %v", got)
	}
	if got := check(green); len(got) != 0 {
		t.Fatalf("first pass blocked: %v", got)
	}
	if got := check(green, failed); len(got) != 1 || !strings.Contains(got[0], "exit 7") || !strings.Contains(got[0], "adr-verify") {
		t.Fatalf("done after a failed rerun needs the exit and remedy, got %v", got)
	}
	stale := strings.Replace(green, acceptanceDigest(command), acceptanceDigest("other"), 1)
	if got := check(stale); len(got) != 1 || !strings.Contains(got[0], "Acceptance changed") {
		t.Fatalf("genuine digest mismatch lost: %v", got)
	}
	for _, log := range [][]string{
		{"~~~", stale, "~~~"},
		{"<!--", green, "-->"},
		{strings.Replace(green, "11-02", "02-30", 1)},
	} {
		if got := check(log...); len(got) != 1 || strings.Contains(got[0], "Acceptance changed") {
			t.Fatalf("unusable row misclassified as a change: %v", got)
		}
	}
	if got := check(green, failed, green); len(got) != 0 {
		t.Fatalf("recovered pass blocked: %v", got)
	}
	for _, msg := range CheckVerification(VerificationIn{Tasks: []Task{task}}).Findings.Advice {
		if strings.Contains(msg, "every Verification Log entry passed") {
			t.Errorf("recovery erased the earlier failure: %s", msg)
		}
	}
}

func TestLatestAcceptanceEligibility(t *testing.T) {
	const command = "go test"
	const legacy = "- 2025-11-02 · no-git · exit 0 · `go test`"
	digest := acceptanceDigest(command)
	green := legacy + " · acceptance-sha256:" + digest + " · ms:1250"
	red := strings.Replace(green, "exit 0", "exit 1", 1)
	stale := strings.Replace(red, digest, acceptanceDigest("other"), 1)
	lock := " · test-lock-sha256:" + strings.Repeat("a", 64) + " · test-lock-kind:"
	env := corpus.NewFake(corpus.NewFakeIn{Now: time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC)})
	pass := LatestAcceptanceOut{Exit: "0", HadPass: true, HadDigestPass: true}
	fail := LatestAcceptanceOut{Exit: "1"}
	regressed := LatestAcceptanceOut{Exit: "1", HadPass: true, HadDigestPass: true}
	for _, tc := range []struct {
		name, command string
		log           []string
		want          LatestAcceptanceOut
	}{
		{"locked red", command, []string{red + " · steps:S3 · test-lock-sha256:" + strings.Repeat("a", 64)}, LatestAcceptanceOut{Exit: "1", RedStep: "S3"}},
		{"a locked regression stays a regression", command, []string{green, red + " · steps:S3 · test-lock-sha256:" + strings.Repeat("a", 64)}, regressed},
		{"later legacy failure cannot inherit step", command, []string{red + " · steps:S1 · test-lock-sha256:" + strings.Repeat("a", 64), strings.Replace(legacy, "exit 0", "exit 1", 1)}, fail},
		{"an unbound red cannot start a plan", command, []string{red + " · steps:S3"}, fail},
		{"stale lock", command, []string{stale + " · test-lock-sha256:" + strings.Repeat("a", 64), red + " · steps:S3"}, fail},
		{"later red can name the first step", command, []string{red + " · test-lock-sha256:" + strings.Repeat("a", 64), red + " · steps:S3"}, LatestAcceptanceOut{Exit: "1", RedStep: "S3"}},
		{"examples only", command, []string{"~~~", "    ~~~", green, "~~~", "    " + green, "> " + green, "<!--", green, "-->"}, LatestAcceptanceOut{}},
		{"fences and comments", command, []string{green, "```md", "<!--", red, "```", "<!--", "~~~", red, "-->", red}, regressed},
		{"indented openers", command, []string{green, "    ~~~", "\t<!--", red}, regressed},
		{"other evidence", command, []string{green, stale, red + lock + "replace", red + lock + "relock", "- 2025-11-02 · human-observed · " + red}, pass},
		{"no synthetic green", command, []string{red, green + lock + "relock", green + " · test-lock-kind:replace", "```", green, "```"}, fail},
		{"bad dates", command, []string{green, strings.Replace(red, "11-02", "02-30", 1), strings.Replace(red, "11-02", "11-04", 1)}, pass},
		{"clock skew", command, []string{green, strings.Replace(red, "11-02", "11-03", 1)}, regressed},
		{"trailing blanks", command, []string{green, red + " \t"}, regressed},
		{"legacy pass", command, []string{legacy, red}, LatestAcceptanceOut{Exit: "1", HadPass: true}},
		{"digest pass persists", command, []string{green, red, legacy}, pass},
		{"legacy failure", command, []string{green, strings.Replace(legacy, "exit 0", "exit 1", 1)}, regressed},
		{"legacy exact only", command, []string{legacy + " · ms:12", strings.Replace(legacy, "go test", "go test x", 1)}, LatestAcceptanceOut{}},
		{"legacy truncated", "go test …", []string{strings.Replace(legacy, "go test", "go test …", 1)}, LatestAcceptanceOut{}},
		{"legacy ellipsis", "…", []string{strings.Replace(legacy, "go test", " …", 1)}, LatestAcceptanceOut{}},
		{"multi-line", "go test\necho ok", []string{legacy}, LatestAcceptanceOut{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := LatestAcceptance(LatestAcceptanceIn{Log: tc.log, Command: tc.command, Digest: acceptanceDigest(tc.command), Env: env})
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLatestAcceptanceLazyFormat(t *testing.T) {
	digest := acceptanceDigest("go test")
	row := func(width int, exit string) string {
		return "- 2025-11-02 · " + strings.Repeat("b", width) + "* · exit " + exit + " · `go test` · acceptance-sha256:" + digest
	}
	for _, format := range []string{"sha1", "sha256", ""} {
		calls := 0
		in := LatestAcceptanceIn{Log: []string{row(40, "0")}, Digest: digest, ObjectFormat: func() string {
			calls++
			return format
		}}
		if got := LatestAcceptance(in); got.Exit != "0" || calls != 0 {
			t.Fatalf("short SHA: got %+v and %d format reads", got, calls)
		}
		// A confirmed digest pass determines all output fields. Earlier hashes
		// must not start Git, even when obsolete examples follow the pass.
		in.Log = []string{row(64, "1"), row(40, "0"), "~~~", row(64, "1"), "~~~"}
		if got := LatestAcceptance(in); got.Exit != "0" || !got.HadDigestPass || calls != 0 {
			t.Errorf("old rows triggered %d format reads, got %+v", calls, got)
		}
		calls = 0
		in.Log = append(in.Log, row(41, "1"), row(64, "2"))
		want := "2"
		if format == "sha1" {
			want = "0"
		}
		if got := LatestAcceptance(in); got.Exit != want || calls != 1 {
			t.Fatalf("format %q: got %+v and %d format reads", format, got, calls)
		}
	}
}

func TestVerificationRows(t *testing.T) {
	const human = "- 2025-11-02 · human-observed · looked"
	const machine = "- 2025-11-02 · no-git · exit 0 · `echo <!--`  "
	log := []string{"<!--", human, "-->", "    " + machine, "~~~", machine, "~~~", human, machine}
	var got []string
	for line := range VerificationRows(log) {
		got = append(got, line)
	}
	if len(got) != 2 || got[0] != human || got[1] != machine {
		t.Fatalf("wrong visible rows: %q", got)
	}
}

func TestFastPassingRunIsNotProofOfFabrication(t *testing.T) {
	// adr-verify actually ran this filtered Go package in 176 ms.
	const cmd = "go test -count=1 -run '^(TestActiveLoans|TestNonEmpty)$' ."
	entry := "- 2026-12-01 · abcd · exit 0 · `" + cmd + "` · acceptance-sha256:" + acceptanceDigest(cmd) + " · ms:176"
	x := Task{ID: "T1", Text: "**Status:** done", AccAll: cmd, AccFirst: cmd, VLog: []string{entry}}
	result := CheckVerification(VerificationIn{Tasks: []Task{x}}).Findings
	advice := strings.Join(result.Advice, "\n")
	if len(result.Blocking) != 0 || !strings.Contains(advice, "176ms") || strings.Contains(advice, "could not have been produced") {
		t.Errorf("a timing hint cannot disprove a verified run: %+v", result)
	}
}

func BenchmarkLatestAcceptance(b *testing.B) {
	const command = "go test ./..."
	digest := acceptanceDigest(command)
	line := "- 2025-11-02 · abcd · exit 0 · `" + command + "` · acceptance-sha256:" + digest + " · ms:1250"
	log := make([]string, 100)
	for i := range log {
		log[i] = line
	}
	for _, tc := range []struct {
		name string
		n    int
	}{{"single", 1}, {"history", 100}} {
		b.Run(tc.name, func(b *testing.B) {
			in := LatestAcceptanceIn{Log: log[:tc.n], Digest: digest, Command: command}
			b.ReportAllocs()
			for b.Loop() {
				if got := LatestAcceptance(in); got.Exit != "0" {
					b.Fatal(got)
				}
			}
		})
	}
}
