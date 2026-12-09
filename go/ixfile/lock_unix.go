//go:build unix

package ixfile

import (
	"os"
	"syscall"
)

// MapFile maps the index read-only; release unmaps it. An empty file maps to no bytes.
func MapFile(path string) ([]byte, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if st.Size() == 0 {
		return nil, func() {}, nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, nil, err
	}
	return data, func() { _ = syscall.Munmap(data) }, nil
}

// TryLock takes the writer's lock without waiting: got=false when another process holds it.
func TryLock(path string) (unlock func(), got bool, err error) {
	return lock(path, syscall.LOCK_EX|syscall.LOCK_NB)
}

// Lock takes the writer's lock, waiting for it.
func Lock(path string) (unlock func(), err error) {
	unlock, _, err = lock(path, syscall.LOCK_EX)
	return unlock, err
}

func lock(path string, how int) (func(), bool, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, true, nil
}
