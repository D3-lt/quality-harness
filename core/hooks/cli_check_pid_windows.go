package hooks

import "syscall"

func checkPID(pid int, group bool) string {
	if group {
		return "unknown"
	}
	process, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	switch err {
	case syscall.Errno(87):
		return "dead" // ERROR_INVALID_PARAMETER
	case syscall.ERROR_ACCESS_DENIED:
		return "alive"
	case nil:
	default:
		return "unknown"
	}
	defer syscall.CloseHandle(process)
	status, err := syscall.WaitForSingleObject(process, 0)
	if err == nil {
		if status == syscall.WAIT_OBJECT_0 {
			return "dead"
		}
		if status == syscall.WAIT_TIMEOUT {
			return "alive"
		}
	}
	return "unknown"
}
