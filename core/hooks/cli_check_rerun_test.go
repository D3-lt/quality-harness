package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// A forced run must never silently fall back to the previous pass if the
// interruption or failure cannot be appended to the ledger.
func TestCheckCLIReadOnlyRerun(t *testing.T) {
	for _, tc := range []struct {
		name, ledger string
		args         []string
	}{
		{"again", "checks", []string{"--again"}},
		{"environment", "checks", nil},
		{"fast", "fast-checks", []string{"--fast"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts","fastCheck":"test -f marker && printf x >> attempts"}`)
			checkRun(t, 0, tc.args...)
			if tc.name == "environment" {
				t.Setenv("QUALITY_HARNESS_CHECK_AGAIN", "1")
			}
			ledger := filepath.Join(stateDir(root), tc.ledger+".jsonl")
			if err := os.Chmod(ledger, 0400); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(ledger, 0600) })
			if f, err := os.OpenFile(ledger, os.O_WRONLY|os.O_APPEND, 0); err == nil {
				f.Close()
				t.Skip("this account can still write a read-only file")
			}
			checkRun(t, 2, tc.args...)
			if checkGet(t, "attempts") != "x" || len(checkRows(t, root, tc.ledger)) != 1 {
				t.Fatal("started a rerun without first superseding the pass")
			}
			if err := os.Chmod(ledger, 0); err != nil {
				t.Fatal(err)
			}
			checkRun(t, 2, tc.args...)
			if checkGet(t, "attempts") != "x" {
				t.Fatal("started a rerun with inaccessible evidence")
			}
		})
	}
}

// The check depends on an ignored file. Temporarily losing Git observation
// must not allow its old pass to return after the scratch directory recovers.
func TestCheckCLIRerunWithoutObservation(t *testing.T) {
	for _, tc := range []struct {
		name, ledger string
		args         []string
	}{
		{"forced", "checks", []string{"--again"}},
		{"fast", "fast-checks", []string{"--fast"}},
		{"ordinary", "checks", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -s attempts","fastCheck":"test -s attempts"}`)
			checkPut(t, "attempts", "ready")
			checkRun(t, 0, tc.args...)
			if err := os.Remove("attempts"); err != nil {
				t.Fatal(err)
			}
			t.Run("missing scratch", func(t *testing.T) {
				missing := filepath.Join(root, "does-not-exist")
				for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
					t.Setenv(k, missing)
				}
				if isTrue(observe(root).Get("ok")) {
					t.Fatal("missing scratch still allowed an observation")
				}
				checkRun(t, 1, tc.args...)
			})
			rows := checkRows(t, root, tc.ledger)
			if len(rows) != 3 || !strict(rows[1].Get("retracts"), rows[0].Get("id")) || checkEventName(rows[1]) != "check.unproven" || checkEventName(rows[2]) != "check.failed" {
				t.Errorf("wrong invalidation for unobserved tree: %d rows", len(rows))
			}
			if tc.ledger == "checks" {
				if got := importCheckRecords(root, "rerun"); !got.complete {
					t.Fatal("could not import check ledger")
				}
				log := readEvents(root, "rerun")
				latest := latestCheckFor(log, dig(rows[0], "after", "tree"), nil)
				if !strict(get(latest, "event"), "check.unproven") {
					t.Errorf("session still reports a superseded pass: %s", stringify(latest))
				}
				checkRun(t, 1)
			} else if ledgerPass(root, "fast-checks.jsonl", "fastSeen", matchesCheck("test -s attempts", nil, observe(root)), root) != nil {
				t.Fatal("fast pass survived an unobservable rerun")
			}
		})
	}
}

func TestCheckCLILedgerReportCountsOnlyRuns(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker","prose":["*.md"]}`)
	checkPut(t, "README.md", "before")
	checkGit(t, "add", "README.md")
	checkRun(t, 0)
	checkRun(t, 0, "--again")
	checkPut(t, "README.md", "test")
	checkRun(t, 0)
	if n := len(checkRows(t, root, "checks")); n != 4 {
		t.Fatalf("expected two checks, a retraction and a prose carry, got %d rows", n)
	}
	checks := ledgerReport(root).checks
	if checks.Get("count") != 2 || stringify(checks.Get("byVerdict")) != `{"passed":2}` {
		t.Fatal(stringify(checks))
	}
}
