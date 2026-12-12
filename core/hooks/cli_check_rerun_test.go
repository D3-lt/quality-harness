package hooks

import (
	"os"
	"path/filepath"
	"strings"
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
				t.Fatalf("wrong invalidation for unobserved tree: %d rows", len(rows))
			}
			// A passing runner can append between the failed runner's
			// preflight and its completion. Replay that exact order without
			// racing subprocesses or relying on wall-clock timing.
			t.Run("pass during run", func(t *testing.T) {
				t.Setenv("QUALITY_HARNESS_STATE_DIR", t.TempDir())
				file := tc.ledger + ".jsonl"
				for _, entry := range []*Obj{rows[0], rows[2]} {
					if err := appendCommandRow(filepath.Join(stateDir(root), file), entry); err != nil {
						t.Fatal(err)
					}
				}
				now := observe(root)
				if !isTrue(now.Get("ok")) || !strict(now.Get("tree"), dig(rows[0], "after", "tree")) {
					t.Fatal("tree did not recover")
				}
				match := matchesCheck("test -s attempts", nil, now)
				if pass, err := latestRecordedPass(filepath.Join(stateDir(root), file), match); err != nil || pass != nil {
					t.Errorf("overlapping pass survived: %v %v", pass, err)
				}
				if tc.ledger == "checks" {
					if got := importCheckRecords(root, "overlap"); !got.complete || got.imported != 2 {
						t.Fatal(got)
					}
					log := readEvents(root, "overlap")
					if latest := latestCheckFor(log, now.Get("tree"), nil); !strict(get(latest, "event"), "check.unproven") {
						t.Errorf("unchecked tree certified: %s", stringify(latest))
					}
					// A session from before the upgrade contains the observations
					// and record IDs already. Re-import must not duplicate events.
					session := randomUUID()
					defer os.Remove(statuslineCache(session))
					for i, row := range []*Obj{rows[0], rows[2]} {
						appendEvent(root, session, O("event", checkEventName(row), "record", row.Get("id"), "seq", float64(i+1), "before", row.Get("before"), "after", row.Get("after"), "command", row.Get("command"), "exit", row.Get("exit")))
					}
					appendEvent(root, session, O("event", "turn.ended", "observation", now))
					if got := importCheckRecords(root, session); !got.complete || got.imported != 0 {
						t.Fatal(got)
					}
					old := readEvents(root, session)
					if len(old.E) != 3 || !strict(get(old.E[1], "event"), "check.failed") {
						t.Fatal("old result was lost or changed")
					}
					if latest := latestCheckFor(old, now.Get("tree"), nil); !strict(get(latest, "event"), "check.unproven") {
						t.Errorf("old result ignored: %s", stringify(latest))
					}
					if v := statusReading(root, session); v == nil || strict(v.Get("kind"), "checked") {
						t.Errorf("old session showed a stale pass: %s", stringify(v))
					}
					counts := ledgerReport(root).checks
					if counts.Get("count") != 2 || dig(counts, "byVerdict", "failed") != 1 {
						t.Error(stringify(counts))
					}
				}
			})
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

// A broken link is different from a fresh repository. If its target returns,
// no failed run may have left that target holding a reusable pass.
func TestCheckCLIDanglingLedger(t *testing.T) {
	for _, name := range []string{"ledger", "directory"} {
		t.Run(name, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -f marker && printf x >> attempts"}`)
			checkRun(t, 0)
			path := stateDir(root)
			if name == "ledger" {
				path = filepath.Join(path, "checks.jsonl")
			}
			parent := filepath.Join(t.TempDir(), "store")
			if err := os.Mkdir(parent, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(parent, "saved")
			if err := os.Rename(path, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			if err := os.Rename(parent, parent+".offline"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Rename(parent+".offline", parent); err != nil {
					t.Error(err)
				}
			})
			if ledgerReport(root).checks != nil || ledgerRecordCount(root, "checks.jsonl") != nil {
				t.Error("counted an inaccessible ledger as empty")
			}
			if result, ok := lastRecord(filepath.Join(stateDir(root), "checks.jsonl"), "none", func(any) bool { return true }); ok || !strings.HasPrefix(result, "UNPROVEN:") {
				t.Error(result)
			}
			checkRun(t, 2, "--again")
			if checkGet(t, "attempts") != "x" {
				t.Fatal("ran with temporarily inaccessible evidence")
			}
		})
	}
}

// An ignored write can be logged even while the fast ledger is offline.
// Its missing count must not hide a second identical write during the check.
func TestCheckCLICommitAfterOutage(t *testing.T) {
	for _, kind := range []string{"directory", "broken-link"} {
		t.Run(kind, func(t *testing.T) {
			root := checkFixture(t, `{"check":"test -s marker","fastCheck":"test -s marker && if test -n \"$QH_REPLAY\"; then cat attempts >> \"$QH_REPLAY\"; fi"}`)
			t.Setenv("QH_REPLAY", "")
			checkRun(t, 0, "--fast")
			file := filepath.Join(stateDir(root), "fast-checks.jsonl")
			if err := os.Rename(file, file+".saved"); err != nil {
				t.Fatal(err)
			}
			if kind == "broken-link" {
				if err := os.Symlink(file+".missing", file); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			} else if err := os.Mkdir(file, 0700); err != nil {
				t.Fatal(err)
			}
			checkPut(t, "attempts", "ignored")
			event := recordFileWritten(O("cwd", root, "session_id", "recovery", "tool_input", O("file_path", filepath.Join(root, "attempts"))))
			if !isFalse(event.Get("observable")) || event.Get("fastSeen") != nil {
				t.Fatalf("expected an unknown fast count: %s", stringify(event))
			}
			checkRun(t, 2, "--commit", "-m", "offline")
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(file+".saved", file); err != nil {
				t.Fatal(err)
			}
			pass := func() *ledgerPassResult {
				return ledgerPass(root, "fast-checks.jsonl", "fastSeen", matchesCheck(fastCheckCommand(root), nil, observe(root)), root)
			}
			if pass() != nil {
				t.Fatal("restoring the ledger revived a pass before the write")
			}
			log := sessionLogFile(root, "recovery")
			first := checkGet(t, log)
			checkPut(t, "attempts", first)
			t.Setenv("QH_REPLAY", filepath.ToSlash(log))
			checkRun(t, 1, "--commit", "-m", "write during check")
			if checkGet(t, log) != first+first {
				t.Fatal("check did not append the same backdated write")
			}
			t.Setenv("QH_REPLAY", "")
			checkRun(t, 0, "--commit", "-m", "recovered")
			if got := checkGit(t, "log", "-1", "--format=%s"); got != "recovered" || pass() != nil {
				t.Fatal("the recovery proof must be local to that checked commit")
			}
		})
	}
}
