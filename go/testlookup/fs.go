package testlookup

import (
	"errors"
	"os"
	"path/filepath"
)

// OSFS reads below Root. It is the only place in this package that touches the operating system.
type OSFS struct{ Root string }

func (f OSFS) Exists(path string) bool {
	_, err := os.Stat(filepath.Join(f.Root, filepath.FromSlash(path)))
	return err == nil
}

func (f OSFS) ReadFile(path string) (string, error) {
	b, err := os.ReadFile(filepath.Join(f.Root, filepath.FromSlash(path)))
	return string(b), err
}

// MapFS is the fake: slash paths to contents.
type MapFS map[string]string

func (f MapFS) Exists(path string) bool { _, ok := f[path]; return ok }

func (f MapFS) ReadFile(path string) (string, error) {
	s, ok := f[path]
	if !ok {
		return "", errors.New("not found: " + path)
	}
	return s, nil
}
