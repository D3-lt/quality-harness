package hooks

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRunBounded(t *testing.T) {
	bash := BashExecutable()
	if bash == "" {
		t.Fatal("Bash unavailable")
	}
	work := t.TempDir()
	probe := Process{Name: bash, Dir: work, Timeout: 15 * time.Second, Args: []string{"-c", "read answer; printf '%s' \"$answer\"; printf 'note' >&2; exit 9"}, Stdin: strings.NewReader("a b\n")}
	result := RunBounded(probe)
	if result.Err != nil || result.Code != 9 || result.Stdout != "a b" || result.Stderr != "note" || result.TimedOut || result.Left || !result.Ended {
		t.Fatalf("unobserved exit: %+v", result)
	}
	var stream bytes.Buffer
	probe.Stdout, probe.Combined, probe.Stdin = &stream, true, strings.NewReader("answer\n")
	result = RunBounded(probe)
	if result.Err != nil || result.Code != 9 || stream.String() != "answernote" || result.Stdout != "" || result.Stderr != "" {
		t.Fatalf("forwarded %q, result %+v", stream.String(), result)
	}
	refused := errors.New("owner write failed")
	probe = Process{Name: bash, Args: []string{"-c", "touch ran"}, Dir: work, Timeout: 15 * time.Second, OnStart: func(pid int) error { return refused }}
	result = RunBounded(probe)
	if _, err := os.Stat(filepath.Join(work, "ran")); !os.IsNotExist(err) || !errors.Is(result.Err, refused) || result.Code == 0 {
		t.Fatalf("unowned fence ran: stat=%v, result=%+v", err, result)
	}
	probe.OnStart = func(pid int) error { return os.WriteFile(filepath.Join(work, "ready"), []byte("ok"), 0600) }
	probe.Args = []string{"-c", "cat ready"}
	result = RunBounded(probe)
	if result.Err != nil || result.Stdout != "ok" || result.Code != 0 || result.Left || !result.Ended {
		t.Fatalf("fence not released: %+v", result)
	}
	t.Run("captured Git commands leave an empty job", func(t *testing.T) {
		dir := t.TempDir()
		// Git hooks can export an absolute GIT_DIR. Neither command may use it.
		parent := filepath.Join(t.TempDir(), "parent.git")
		t.Setenv("GIT_DIR", parent)
		env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		for _, args := range [][]string{{"init", "-q", "."}, {"rev-parse", "--git-dir"}} {
			r := RunBounded(Process{Name: "git", Args: args, Dir: dir, Env: env, Timeout: 15 * time.Second})
			if r.Err != nil || r.Code != 0 || r.Left || !r.Ended {
				t.Fatalf("git %v: %+v", args, r)
			}
			if args[0] == "rev-parse" && strings.TrimSpace(r.Stdout) != ".git" {
				t.Fatalf("git used %q instead of the fixture's .git", r.Stdout)
			}
		}
		if _, err := os.Lstat(parent); !os.IsNotExist(err) {
			t.Fatalf("git touched the inherited directory: %v", err)
		}
	})
	probe = Process{Name: filepath.Join(work, "missing"), Timeout: time.Second}
	if result = RunBounded(probe); result.Err == nil || result.Code != -1 {
		t.Fatalf("spawn failure: %+v", result)
	}
	probe.Name = bash
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	probe.Context = ctx
	if result = RunBounded(probe); !errors.Is(result.Err, context.Canceled) || result.TimedOut {
		t.Fatalf("pre-cancelled invocation: %+v", result)
	}
	probe = Process{Name: bash, Args: []string{"-c", "sleep 30 & wait"}, Timeout: 400 * time.Millisecond}
	if result = RunBounded(probe); !result.TimedOut || !errors.Is(result.Err, context.DeadlineExceeded) {
		t.Fatalf("missed timeout: %+v", result)
	}
	probe.Args = []string{"-c", "sleep 30 >/dev/null 2>&1 & echo done"}
	probe.Timeout = 15 * time.Second
	if result = RunBounded(probe); result.Code != 0 || !result.Left || !result.Ended {
		t.Fatalf("leftover background work: %+v", result)
	}
	if runtime.GOOS != "windows" {
		interrupt := make(interruptWhenReady, 1)
		probe.Grace, probe.Interrupt, probe.Stdout = 2*time.Second, interrupt, interrupt
		probe.Args = []string{"-c", "trap 'echo interrupted >&2; exit 130' INT; sleep 20 & echo ready; wait"}
		result = RunBounded(probe)
		if result.PID == 0 || !errors.Is(result.Err, context.Canceled) || result.Interrupt != os.Interrupt || !strings.Contains(result.Stderr, "interrupted") {
			t.Fatalf("signal not forwarded: %+v", result)
		}
	}
}

type interruptWhenReady chan os.Signal

func (ch interruptWhenReady) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("ready")) {
		ch <- os.Interrupt
	}
	return len(p), nil
}

func TestRunBoundedPendingInterrupt(t *testing.T) {
	work := t.TempDir()
	interrupt := make(chan os.Signal, 1)
	probe := Process{Name: BashExecutable(), Args: []string{"-c", "echo ran > ran"}, Dir: work, Timeout: 15 * time.Second, Interrupt: interrupt}
	assertCancelled := func(r ProcessResult) {
		t.Helper()
		if r.Code == 0 || !errors.Is(r.Err, context.Canceled) || r.Interrupt != os.Interrupt || !r.Ended {
			t.Fatalf("cancelled command: %+v", r)
		}
		if _, err := os.Stat(filepath.Join(work, "ran")); !os.IsNotExist(err) {
			t.Fatalf("cancelled command ran or marker unreadable: %v", err)
		}
	}
	interrupt <- os.Interrupt
	r := RunBounded(probe)
	assertCancelled(r)
	if r.PID != 0 {
		t.Fatal("started despite a pending interrupt")
	}
	probe.OnStart = func(pid int) error { interrupt <- os.Interrupt; return nil }
	r = RunBounded(probe)
	assertCancelled(r)
	if r.PID == 0 {
		t.Fatal("did not reach ownership barrier")
	}
}

func TestRunBoundedInterruptedZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal trap")
	}
	for _, action := range []string{"exit 0", "sleep 30 & exit 0"} {
		interrupt := make(interruptWhenReady, 1)
		result := RunBounded(Process{Name: BashExecutable(), Args: []string{"-c", "trap 'echo trapped >&2; " + action + "' INT; sleep 20 >/dev/null 2>&1 & echo ready; wait"}, Timeout: 15 * time.Second, Grace: 3 * time.Second, Interrupt: interrupt, Stdout: interrupt})
		if result.Code == 0 || !errors.Is(result.Err, context.Canceled) || result.Interrupt != os.Interrupt || !strings.Contains(result.Stderr, "trapped") || !result.Ended {
			t.Fatalf("exit zero on interrupt %q: %+v", action, result)
		}
	}
}

// A pipe closed by os/exec's WaitDelay cannot release a Write already
// blocked in the caller's output sink.
type stalledCheckWriter struct {
	started chan struct{}
	release chan struct{}
}

func (w stalledCheckWriter) Write(p []byte) (int, error) {
	select {
	case w.started <- struct{}{}:
	default:
	}
	<-w.release
	return len(p), nil
}

func TestRunBoundedStalledOutput(t *testing.T) {
	if fenceJobEmpty(nil) || fenceJobEmpty(&winTree{}) {
		t.Fatal("missing job counted as a confirmed empty job")
	}
	sink := stalledCheckWriter{make(chan struct{}, 1), make(chan struct{})}
	done := make(chan ProcessResult, 1)
	probe := Process{Name: BashExecutable(), Args: []string{"-c", "printf diagnostic >&2; printf ready"}, Stdout: sink, Timeout: 1500 * time.Millisecond}
	go func() { defer close(done); done <- RunBounded(probe) }()
	t.Cleanup(func() {
		close(sink.release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("command still blocked after releasing the output sink")
		}
	})
	select {
	case <-sink.started:
	case got := <-done:
		t.Fatalf("did not reach the output sink: %+v", got)
	case <-time.After(5 * time.Second):
		t.Fatal("output sink was never called")
	}
	select {
	case got := <-done:
		if got.PID <= 0 || got.Code != -1 || got.Ended != (runtime.GOOS == "windows") || !got.WaitPending || !got.TimedOut || !errors.Is(got.Err, context.DeadlineExceeded) || got.Stderr != "" {
			t.Fatalf("wrong cleanup or output while Wait is pending: %+v", got)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("command timeout waited indefinitely for the output sink")
	}
}

func TestWindowsFenceSettlement(t *testing.T) {
	t.Run("member exit before job accounting", func(t *testing.T) {
		failure := errors.New("query failed")
		for _, tc := range []struct {
			name             string
			state, code      uint32
			waitErr, codeErr error
			want             bool
		}{
			{"signaled even with exit code 259", 0, 259, nil, nil, true},
			{"Windows console still counted after Git exited", 258, 0, nil, nil, true},
			{"terminated with error", 258, 7, nil, nil, true},
			{"live background process", 258, 259, nil, nil, false},
			{"unknown exit", 258, 0, nil, failure, false},
			{"unknown wait", 0, 0, failure, nil, false},
			{"unexpected state", 128, 0, nil, nil, false},
		} {
			got := winFenceMemberExited(tc.state, tc.waitErr, func(code *uint32) error {
				*code = tc.code
				return tc.codeErr
			})
			if got != tc.want {
				t.Errorf("%s: exited=%v, want %v", tc.name, got, tc.want)
			}
		}
	})
	for _, tc := range []struct {
		name                                    string
		draining, wantStop, wantLeft, wantEnded bool
		emptyAfter                              time.Duration
	}{
		{"empty on return", false, false, false, true, 0},
		{"waited processes still counted", true, false, false, true, 20 * time.Millisecond},
		{"live child", false, true, true, true, 20 * time.Millisecond},
		{"no proof of cleanup", false, true, true, false, -1},
		{"accounting never settles", true, true, true, false, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				stops := 0
				empty := func() bool {
					return tc.emptyAfter >= 0 && time.Since(start) >= tc.emptyAfter
				}
				counts := func() winJobCounts {
					if empty() {
						return winJobCounts{total: 2, ok: true}
					}
					return winJobCounts{total: 2, active: 1, ok: true}
				}
				left, ended := settleWindowsFence(counts, func() bool {
					if empty() {
						t.Fatal("inspected an empty job")
					}
					return tc.draining
				}, func() {
					stops++
					if !tc.draining && time.Since(start) != 0 {
						t.Fatal("delayed termination of a live child")
					}
				})
				if left != tc.wantLeft || ended != tc.wantEnded || (stops == 1) != tc.wantStop || stops > 1 {
					t.Fatalf("left=%v ended=%v stops=%d", left, ended, stops)
				}
				if time.Since(start) > 2*time.Second+50*time.Millisecond {
					t.Fatal("unbounded job cleanup")
				}
			})
		})
	}
	t.Run("successor exits during accounting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			enumerated, stopped := false, false
			left, ended := settleWindowsFence(func() winJobCounts {
				if !enumerated || time.Since(start) == 0 {
					return winJobCounts{total: 2, active: 1, ok: true}
				}
				// A successor started after the PID snapshot and exited before the next poll.
				return winJobCounts{total: 3, active: 0, ok: true}
			}, func() bool { enumerated = true; return true }, func() { stopped = true })
			if !left || !ended || !stopped {
				t.Fatalf("successor accepted: left=%v ended=%v stopped=%v", left, ended, stopped)
			}
		})
	})
	t.Run("lost accounting", func(t *testing.T) {
		stopped := false
		left, ended := settleWindowsFence(func() winJobCounts {
			if stopped {
				return winJobCounts{total: 2, ok: true}
			}
			return winJobCounts{}
		}, func() bool { t.Fatal("inspected job after a failed query"); return true }, func() { stopped = true })
		if !left || !ended || !stopped {
			t.Fatalf("missing evidence accepted: left=%v ended=%v stopped=%v", left, ended, stopped)
		}
	})
	t.Run("cancel while draining", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := ProcessResult{PID: 7, Code: -1}
			r.settle(ctx.Err, func() (bool, bool) {
				start := time.Now()
				time.AfterFunc(5*time.Millisecond, cancel)
				return settleWindowsFence(func() winJobCounts {
					if time.Since(start) < 10*time.Millisecond {
						return winJobCounts{total: 1, active: 1, ok: true}
					}
					return winJobCounts{total: 1, ok: true}
				}, func() bool { return true }, func() { t.Fatal("stopped empty job") })
			})
			if !errors.Is(r.Err, context.Canceled) || !r.Ended || r.Left {
				t.Fatalf("cancel during cleanup: %+v", r)
			}
		})
	})
	t.Run("job not adopted", func(t *testing.T) {
		r := ProcessResult{PID: 7, Code: -1}
		r.settle(t.Context().Err, func() (bool, bool) { return false, false })
		_, _, verdict := classifyCheck(r, "", "true")
		if r.Err == nil || r.Ended || r.Left || verdict != "unproven" {
			t.Fatalf("unconfirmed cleanup: %+v verdict=%s", r, verdict)
		}
	})
}
