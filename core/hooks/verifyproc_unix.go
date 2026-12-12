//go:build !windows

package hooks

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// If the parent disappears before the owner file is updated, the child
// reads EOF and exits. exec keeps the group recorded in the owner file.
func fenceBarrier(cmd *exec.Cmd, onStart func(int) error) (func(bool) error, error) {
	if onStart == nil {
		return func(bool) error { return nil }, nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = r
	cmd.Args = append([]string{"/bin/sh", "-c", `read go || exit 125; exec "$@"`, "qh-fence"}, cmd.Args...)
	cmd.Path = "/bin/sh"
	return func(start bool) error {
		_ = r.Close()
		if start {
			_, err = w.WriteString("go\n")
		}
		_ = w.Close()
		return err
	}, nil
}

func fenceAdopt(cmd *exec.Cmd) (*winTree, error) { return shkAdopt(cmd) }

func forwardFenceSignal(cmd *exec.Cmd, signal os.Signal) bool {
	sig := syscall.SIGTERM
	if signal == os.Interrupt {
		sig = syscall.SIGINT
	}
	return syscall.Kill(-cmd.Process.Pid, sig) == nil
}

// A POSIX fence has no independent job handle to query while Wait runs.
func fenceJobEmpty(*winTree) bool { return false }

func fenceSettle(cmd *exec.Cmd, tree *winTree) (left, ended bool) {
	gone := func() bool { return errors.Is(syscall.Kill(-cmd.Process.Pid, 0), syscall.ESRCH) }
	if gone() {
		return false, true
	}
	shkEndTree(cmd, tree)
	deadline := time.Now().Add(time.Second)
	for !gone() {
		if time.Now().After(deadline) {
			return true, false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true, true
}
