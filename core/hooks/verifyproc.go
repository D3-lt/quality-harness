package hooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// Process describes a bounded gate or tool invocation. Nil output streams
// are captured, nil Env inherits the parent, and nil Stdin reads EOF.
type Process struct {
	Context        context.Context
	Name           string
	Args           []string
	Dir            string
	Env            []string
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Combined       bool // send stderr to stdout instead
	Timeout        time.Duration
	Grace          time.Duration // optional time to stop cooperatively on POSIX
	Interrupt      <-chan os.Signal
	// OnStart, if set, records the fence's ownership of a scratch worktree
	// before the fence can run (ADR-076). It requires nil Stdin.
	OnStart func(pid int) error
}

// ProcessResult separates a completed nonzero exit from inability to run.
// Left reports descendants observed after the command ended, Ended whether
// cleanup of its group/job was confirmed before the caller can remove files.
type ProcessResult struct {
	PID                   int
	Code                  int
	Signal                string
	Stdout, Stderr        string
	TimedOut, Left, Ended bool
	// WaitPending leaves ownership of the streams with Wait. The caller
	// must not inspect or reuse its buffers when a copier may still run,
	// even if the Windows job independently proves that all processes ended.
	WaitPending bool
	Interrupt   os.Signal
	Err         error
}

// BashExecutable returns Git Bash on Windows, skipping WSL launchers.
func BashExecutable() string {
	name, ok := shkResolveBash(shkPlatform(), os.LookupEnv, func(p string) bool { info, err := os.Stat(p); return err == nil && info.Mode().IsRegular() })
	if !ok {
		return ""
	}
	found, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return found
}

func pendingSignal(stop <-chan os.Signal) os.Signal {
	select {
	case sig := <-stop:
		return sig
	default:
		return nil
	}
}

// RunBounded uses the same process groups and Windows jobs as shell hooks.
// The deadline covers the output pipes even if the group leader exits first.
func RunBounded(in Process) ProcessResult {
	result := ProcessResult{Code: -1, Ended: true}
	if in.Timeout <= 0 || (in.OnStart != nil && in.Stdin != nil) {
		result.Err = errors.New("a positive deadline and an available ownership channel are required")
		return result
	}
	parent := in.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, in.Timeout)
	defer cancel()
	pending := func() error {
		if result.Interrupt = pendingSignal(in.Interrupt); result.Interrupt != nil {
			return context.Canceled
		}
		return ctx.Err()
	}
	if err := pending(); err != nil {
		result.Err = err
		result.TimedOut = errors.Is(err, context.DeadlineExceeded)
		return result
	}
	cmd := exec.Command(in.Name, in.Args...)
	cmd.Env, cmd.Dir, cmd.Stdin = in.Env, in.Dir, in.Stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = in.Stdout, in.Stderr
	if cmd.Stdout == nil {
		cmd.Stdout = &stdout
	}
	if in.Combined {
		cmd.Stderr = cmd.Stdout
	} else if cmd.Stderr == nil {
		cmd.Stderr = &stderr
	}
	if cmd.Stdout != os.Stdout && cmd.Stderr != os.Stderr {
		hideWindow(cmd)
	}
	// A detached descendant may be holding a pipe even after its group ends.
	cmd.WaitDelay = time.Second
	shkOwnTree(cmd)
	release, err := fenceBarrier(cmd, in.OnStart)
	if err != nil {
		result.Err = err
		return result
	}
	trace := startProcessTrace(cmd, "", "attempt")
	if err = pending(); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = release(false)
		result.TimedOut = errors.Is(err, context.DeadlineExceeded)
		trace.ended(cmd, err, result.TimedOut)
		result.Err = err
		return result
	}
	trace.started(cmd)
	result.PID = cmd.Process.Pid
	var tree *winTree
	if in.OnStart != nil {
		err = in.OnStart(cmd.Process.Pid)
		// The owner write may block. Do not release an already-cancelled
		// command through the barrier, even if its owner was published.
		if err == nil {
			err = pending()
		}
	}
	if err == nil {
		tree, err = fenceAdopt(cmd)
	}
	defer shkReleaseTree(tree)
	if gateErr := release(err == nil); err == nil {
		err = gateErr
	}
	if err != nil {
		_ = cmd.Process.Kill()
		reaped := winReap(cmd, winReapGrace)
		result.TimedOut = errors.Is(err, context.DeadlineExceeded)
		trace.ended(reaped, err, result.TimedOut)
		result.WaitPending = reaped.ProcessState == nil
		result.Ended = !result.WaitPending || fenceJobEmpty(tree)
		result.Err = fmt.Errorf("could not start owned command: %w", err)
		return result
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case result.Interrupt = <-in.Interrupt:
		result.Err = context.Canceled
	case <-ctx.Done():
		result.Err = ctx.Err()
	}
	if result.Err != nil {
		err, result.WaitPending = stopFence(cmd, tree, result.Interrupt, in.Grace, done)
		if result.WaitPending {
			// Wait may still set ProcessState or be copying either stream.
			// A Windows job can prove cleanup without reading either.
			result.Ended = fenceJobEmpty(tree)
			result.TimedOut = errors.Is(result.Err, context.DeadlineExceeded)
			if result.TimedOut {
				trace.ended(&exec.Cmd{}, result.Err, true)
			} else {
				trace.released(nil)
			}
			return result
		}
	}
	result.settle(pending, func() (bool, bool) { return fenceSettle(cmd, tree) })
	result.Stdout, result.Stderr = stdout.String(), stderr.String()
	result.TimedOut = errors.Is(result.Err, context.DeadlineExceeded)
	trace.ended(cmd, err, result.TimedOut)
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		result.Code = exit.ExitCode()
		result.Signal = shkSignalName(exit.ProcessState)
	case errors.Is(err, exec.ErrWaitDelay):
		// A pipe remained open after the leader exited. Its holder may
		// have left the owned group, in which case cleanup is unproven.
		if !result.Left {
			result.Ended = false
		}
		result.Left = true
		if result.Err == nil {
			result.Code = 0
		}
	case err != nil:
		if result.Err == nil {
			result.Err = err
		}
	case result.Err == nil:
		result.Code = 0
	}
	return result
}

var errTreeUnconfirmed = errors.New("process tree cleanup could not be confirmed")

func (r *ProcessResult) settle(pending func() error, settleTree func() (bool, bool)) {
	r.Left, r.Ended = settleTree()
	if r.Err == nil {
		// Both Wait and cancellation can be ready. Settlement itself can
		// also take time, so sample the interrupt and deadline after it.
		r.Err = pending()
	}
	if r.Err == nil && !r.Left && !r.Ended {
		// A job that was never assigned cannot certify even a Git probe.
		r.Err = errTreeUnconfirmed
	}
}

type winJobCounts struct {
	total, active uint32
	ok            bool
}

func (c winJobCounts) empty() bool { return c.ok && c.active == 0 }

// Windows can publish a process's exit status before its handle is signaled.
// In particular, a hidden console host can be in this state after Git exits.
// Only let the job drain on an observed exit. A live or unreadable member
// still requires immediate cleanup, and the final job count must reach zero.
func winFenceMemberExited(state uint32, err error, exitCode func(*uint32) error) bool {
	const (
		waitObject0 = 0
		waitTimeout = 258
		stillActive = 259
	)
	if err != nil {
		return false
	}
	if state == waitObject0 {
		return true
	}
	var code uint32
	return state == waitTimeout && exitCode(&code) == nil && code != stillActive
}

// Wait can finish before Windows removes a terminated process from the job
// counters. Only give accounting time to settle when the complete membership
// check found no live process. Never turn forced cleanup into a passing run.
func settleWindowsFence(counts func() winJobCounts, draining func() bool, stop func()) (left, ended bool) {
	first := counts()
	waitEmpty := func(verify bool) bool {
		deadline := time.Now().Add(winReapGrace)
		for {
			current := counts()
			// The PID snapshot can miss a successor started by an exiting
			// member. The lifetime total includes even a successor that
			// finished before this poll.
			if verify && (!current.ok || current.total != first.total) {
				return false
			}
			if current.empty() {
				return true
			}
			if !time.Now().Before(deadline) {
				return false
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if first.empty() || first.ok && draining() && waitEmpty(true) {
		return false, true
	}
	stop()
	return true, waitEmpty(false)
}

func stopFence(cmd *exec.Cmd, tree *winTree, signal os.Signal, grace time.Duration, done <-chan error) (err error, waitPending bool) {
	if grace > 0 && forwardFenceSignal(cmd, signal) {
		select {
		case err := <-done:
			return err, false
		case <-time.After(grace):
		}
	}
	shkEndTree(cmd, tree)
	// If terminating the group failed, still stop the immediate child.
	_ = cmd.Process.Kill()
	// WaitDelay closes pipes but cannot interrupt a Write already in
	// progress. Leave the existing waiter to reap when that call returns.
	select {
	case err := <-done:
		return err, false
	case <-time.After(winReapGrace):
		return nil, true
	}
}

// StartDetached starts a separately bounded worker that owns its own log
// and lease. The launch is traced as released, never as completed.
func StartDetached(cmd *exec.Cmd) (int, error) {
	detach(cmd)
	trace := startProcessTrace(cmd, "", "attempt")
	if err := cmd.Start(); err != nil {
		trace.ended(cmd, err, false)
		return 0, err
	}
	trace.started(cmd)
	pid := cmd.Process.Pid
	err := cmd.Process.Release()
	trace.released(err)
	return pid, err
}
