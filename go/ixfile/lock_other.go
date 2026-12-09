//go:build !unix

package ixfile

import (
	"errors"
	"os"
)

var errNoLock = errors.New("adr index: no writer lock on this platform")

// MapFile reads the index whole: Windows mapping and locking are deferred (docs/port/adr-index.md).
func MapFile(path string) ([]byte, func(), error) {
	b, err := os.ReadFile(path)
	return b, func() {}, err
}

// TryLock never takes the lock here, so nothing is written: the index is read-only off unix until locking is done.
func TryLock(string) (func(), bool, error) { return nil, false, errNoLock }

// Lock never takes the lock here: a writer that needs it refuses.
func Lock(string) (func(), error) { return nil, errNoLock }
