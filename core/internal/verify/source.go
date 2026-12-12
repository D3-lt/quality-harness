package verify

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/D3-lt/quality-harness/core/hooks"
	"github.com/D3-lt/quality-harness/core/internal/syntax"
)

func (v *run) syntaxCheck(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		_, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution|parser.AllErrors)
		return err
	case ".py", ".json", ".yaml", ".yml":
		raw, err := readFile(path)
		if err != nil {
			return err
		}
		checked, err := syntax.Check(path, raw)
		if !checked && err != nil {
			fmt.Fprintf(v.errOut, "[adr-verify] UNPROVEN: could not complete the syntax check for %s: %v\n", path, err)
			return nil
		}
		return err
	case ".sh", ".bash", ".php":
		name, arg := hooks.BashExecutable(), "-n"
		if ext == ".php" {
			name, arg = "php", "-l"
		}
		result := hooks.RunBounded(hooks.Process{Context: v.ctx, Name: name, Args: []string{arg, path}, Timeout: 30 * time.Second})
		if errors.Is(result.Err, exec.ErrNotFound) || result.TimedOut {
			return nil
		}
		if result.Err != nil {
			return result.Err
		}
		if result.Code != 0 {
			lines := splitlines(strings.TrimSpace(result.Stdout + result.Stderr))
			return fmt.Errorf("%s: %s", name, strings.Join(lines[:min(3, len(lines))], "\n"))
		}
	}
	return nil
}

// An Acceptance command may itself be a Python project. The interpreter
// can read stale bytecode after a same-size, same-second mutation even if
// bytecode writes are disabled. Remove only caches for transaction members.
func (tx *transaction) dropBytecode() error {
	prefix := os.Getenv("PYTHONPYCACHEPREFIX")
	for _, m := range tx.Members {
		ext := filepath.Ext(m.Path)
		if !strings.EqualFold(ext, ".py") {
			continue
		}
		dirs := []string{filepath.Join(filepath.Dir(m.Path), "__pycache__")}
		if prefix != "" {
			rel := strings.TrimPrefix(filepath.Dir(m.Path), filepath.VolumeName(m.Path))
			dirs = append(dirs, filepath.Join(from(tx.Dir, prefix), strings.TrimLeft(rel, "/\\")))
		}
		stem := strings.ToLower(strings.TrimSuffix(filepath.Base(m.Path), ext)) + "."
		for _, dir := range dirs {
			if st, err := os.Lstat(dir); err == nil && linkLike(st) {
				return fmt.Errorf("cache directory %s is a link; refusing to remove files through it", dir)
			}
			entries, err := os.ReadDir(dir)
			if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
			if err != nil {
				return fmt.Errorf("%s could not be listed (%s), so a cache of %s in it could be loaded by either fence", dir, osReason(err), filepath.Base(m.Path))
			}
			for _, entry := range entries {
				name := strings.ToLower(entry.Name())
				if !strings.HasPrefix(name, stem) || !strings.HasSuffix(name, ".pyc") {
					continue
				}
				path := filepath.Join(dir, entry.Name())
				if entry.IsDir() {
					return fmt.Errorf("%s could not be deleted (is a directory)", path)
				}
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					return fmt.Errorf("%s could not be deleted (%s), so either fence could load it for %s", path, osReason(err), filepath.Base(m.Path))
				}
			}
		}
	}
	return nil
}
