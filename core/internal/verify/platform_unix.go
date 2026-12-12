//go:build !windows

package verify

import (
	"errors"
	"os"
	"syscall"
)

func pidState(pid int) liveness {
	if pid == 0 || int(int32(pid)) != pid {
		return unknown
	}
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil || errors.Is(err, syscall.EPERM):
		return living
	case errors.Is(err, syscall.ESRCH):
		return dead
	default:
		return unknown
	}
}

func linkLike(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }
func singleLink(_ string, info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
