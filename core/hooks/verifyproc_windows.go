package hooks

import (
	"os"
	"os/exec"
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
	return winAdoptMode(ops, cmd.Process.Pid, true)
}

// A blocked output sink can keep Wait pending long after the job empties.
func fenceJobEmpty(tree *winTree) bool { return fenceJobCounts(tree).empty() }

func fenceJobCounts(tree *winTree) winJobCounts {
	if tree == nil || !tree.held {
		return winJobCounts{}
	}
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
	var info struct {
		UserTime, KernelTime, PeriodUserTime, PeriodKernelTime int64
		PageFaults, Total, Active, Terminated                  uint32
	}
	err := windows.QueryInformationJobObject(windows.Handle(tree.job), windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	return winJobCounts{total: info.Total, active: info.Active, ok: err == nil}
}

// ActiveProcesses can still include a terminated process referenced by
// another handle. A single active process might also be a real surviving
// child, so inspect the job itself and poll each process without waiting.
func fenceJobDraining(tree *winTree) bool {
	// JOBOBJECT_BASIC_PROCESS_ID_LIST. An incomplete list cannot establish
	// that the remaining entries are all terminated.
	var list struct {
		Assigned, Listed uint32
		PIDs             [64]uintptr
	}
	err := windows.QueryInformationJobObject(windows.Handle(tree.job), windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil)
	if err != nil || list.Listed != list.Assigned || list.Listed > uint32(len(list.PIDs)) {
		return false
	}
	for _, pid := range list.PIDs[:list.Listed] {
		process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err == windows.ERROR_INVALID_PARAMETER && pid != 0 {
			// The PID vanished after the snapshot. A fresh zero count is
			// still required before the caller can certify the result.
			continue
		}
		if err != nil {
			return false
		}
		state, err := windows.WaitForSingleObject(process, 0)
		exited := winFenceMemberExited(state, err, func(code *uint32) error {
			return windows.GetExitCodeProcess(process, code)
		})
		windows.CloseHandle(process)
		if !exited {
			return false
		}
	}
	return true
}

func fenceSettle(cmd *exec.Cmd, tree *winTree) (left, ended bool) {
	if tree == nil || !tree.held {
		return false, false
	}
	return settleWindowsFence(
		func() winJobCounts { return fenceJobCounts(tree) },
		func() bool { return fenceJobDraining(tree) },
		func() { shkEndTree(cmd, tree) },
	)
}
