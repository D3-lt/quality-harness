package verify

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func pidState(pid int) liveness {
	if pid <= 0 || int(uint32(pid)) != pid {
		return unknown
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	switch {
	case errors.Is(err, windows.ERROR_INVALID_PARAMETER):
		return dead
	case err != nil:
		return unknown
	}
	defer windows.CloseHandle(h)
	status, err := windows.WaitForSingleObject(h, 0)
	switch {
	case err != nil:
		return unknown
	case status == windows.WAIT_OBJECT_0:
		return dead
	case status == uint32(windows.WAIT_TIMEOUT):
		return living
	default:
		return unknown
	}
}

func linkLike(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&os.ModeSymlink != 0 || ok && st.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func singleLink(path string, _ os.FileInfo) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var info windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) == nil && info.NumberOfLinks == 1
}
