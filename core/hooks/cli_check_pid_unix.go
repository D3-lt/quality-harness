//go:build !windows

package hooks

import "syscall"

func checkPID(pid int, group bool) string {
	if group {
		pid = -pid
	}
	switch syscall.Kill(pid, 0) {
	case nil, syscall.EPERM:
		return "alive"
	case syscall.ESRCH:
		return "dead"
	}
	return "unknown"
}
