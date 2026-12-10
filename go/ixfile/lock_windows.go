package ixfile

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// MapFile returns a snapshot, leaving the index free for atomic replacement.
func MapFile(path string) ([]byte, func(), error) {
	b, err := os.ReadFile(path)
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
