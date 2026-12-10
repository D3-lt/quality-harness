package ixfile

import (
	"errors"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// MapFile returns a snapshot, leaving the index free for atomic replacement.
func MapFile(path string) ([]byte, func(), error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	b, err := io.ReadAll(f)
	return b, func() {}, err
}

// TryLock returns got=false when another process holds the writer lock.
func TryLock(path string) (func(), bool, error) {
	return lock(path, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY)
}

// Lock waits for the writer lock shared by every worktree.
func Lock(path string) (func(), error) {
	release, _, err := lock(path, windows.LOCKFILE_EXCLUSIVE_LOCK)
	return release, err
}

func lock(path string, flags uint32) (func(), bool, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	h := windows.Handle(f.Fd())
	var offset windows.Overlapped
	if err := windows.LockFileEx(h, flags, 0, 1, 0, &offset); err != nil {
		f.Close()
		if flags&windows.LOCKFILE_FAIL_IMMEDIATELY != 0 && errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		_ = windows.UnlockFileEx(h, 0, 1, 0, &offset)
		f.Close()
	}, true, nil
}
