package hooks

import (
	"os"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shkOwnTree starts the command suspended on Windows.
func fenceBarrier(*exec.Cmd, func(int) error) (func(bool) error, error) {
	return func(bool) error { return nil }, nil
}

func forwardFenceSignal(*exec.Cmd, os.Signal) bool { return false }

// A SIGKILL-equivalent interruption must end a detached worktree's fence,
// too. Set the job limit before assigning or resuming the child.
func fenceAdopt(cmd *exec.Cmd) (*winTree, error) {
	ops := winKernel()
	assign := ops.assign
	ops.assign = func(job uintptr, pid int) error {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(windows.Handle(job), windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			return err
		}
		return assign(job, pid)
	}
	return winAdopt(ops, cmd.Process.Pid)
}

// A blocked output sink can keep Wait pending long after the job empties.
func fenceJobEmpty(tree *winTree) bool {
	if tree == nil || !tree.held {
		return false
	}
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
	var info struct {
		UserTime, KernelTime, PeriodUserTime, PeriodKernelTime int64
		PageFaults, Total, Active, Terminated                  uint32
	}
	err := windows.QueryInformationJobObject(windows.Handle(tree.job), windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	return err == nil && info.Active == 0
}

func fenceSettle(cmd *exec.Cmd, tree *winTree) (left, ended bool) {
	if tree == nil || !tree.held {
		return false, false
	}
	if fenceJobEmpty(tree) {
		return false, true
	}
	shkEndTree(cmd, tree)
	deadline := time.Now().Add(time.Second)
	for !fenceJobEmpty(tree) {
		if time.Now().After(deadline) {
			return true, false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true, true
}
