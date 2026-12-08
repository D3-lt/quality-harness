package main

import (
	"os"
	"path/filepath"
)

// exeDir is the directory of the running binary, where a copied gate finds its neighbours.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}
