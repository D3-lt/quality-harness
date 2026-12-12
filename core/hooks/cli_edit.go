package hooks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/D3-lt/quality-harness/core/internal/syntax"
)

// RunPostEditCLI checks only unambiguous single-file dialects. An edited .js
// may be a Workflow, JSX, CommonJS or an ES module. Its project picks the goal.
func RunPostEditCLI(args []string) int {
	if len(args) < 2 {
		return 0
	}
	tool, file := args[0], args[1]
	switch tool {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
	case "Landing":
		if info, err := os.Lstat(file); err != nil || info.Mode()&os.ModeSymlink != 0 {
			return 0
		}
	default:
		return 0
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	ext := filepath.Ext(file)
	if tool != "Landing" && (ext == ".py" || ext == ".php") {
		marker := filepath.Join(os.TempDir(), "claude-quality-"+sha256Hex(resolvePath(file))+".last")
		if stamp, err := os.Stat(marker); err == nil && time.Since(stamp.ModTime()) < 5*time.Second {
			return 0
		}
		// Touch without truncating or writing into an existing link.
		if f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL, 0600); err == nil {
			f.Close()
		} else if info, err := os.Lstat(marker); err == nil && info.Mode().IsRegular() {
			now := time.Now()
			_ = os.Chtimes(marker, now, now)
		}
	}
	switch ext {
	case ".mjs", ".cjs", ".py", ".json", ".jsonc":
		b, err := os.ReadFile(file)
		if err != nil {
			fmt.Printf("Syntax check UNRUN for %s: %v\n", file, err)
			return 0
		}
		grammar := ext
		if ext == ".json" {
			grammar = ".jsonc"
		}
		ok, problem := syntax.CheckAs(file, b, grammar)
		if !ok {
			fmt.Printf("Syntax check UNRUN for %s: %v\n", file, problem)
		} else if problem != nil {
			if ext == ".mjs" {
				fmt.Printf("%s: does not parse as an ES module\n", file)
			}
			fmt.Println(problem)
		}
	case ".sh", ".bash", ".php":
		program := BashExecutable()
		argv := []string{"-n", "--", file}
		if ext == ".php" {
			program, err = exec.LookPath("php")
			if err != nil {
				if tool == "Landing" {
					fmt.Printf("Syntax check UNRUN for %s: php is unavailable\n", file)
				}
				return 0
			}
			argv = []string{"-d", "display_errors=1", "-d", "log_errors=0", "-l", resolvePath(file)}
		}
		// Inherit the hook's process group or Windows job. A second group
		// would let a checker outlive the batch that is responsible for it.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, program, argv...)
		cmd.WaitDelay = time.Second
		hideWindow(cmd)
		data, err := cmd.CombinedOutput()
		var failed *exec.ExitError
		if err != nil && (ctx.Err() != nil || !errors.As(err, &failed) || failed.ExitCode() < 0 || strings.TrimSpace(string(data)) == "") {
			fmt.Printf("Syntax check UNRUN for %s: checker failed without a verdict\n", file)
		} else if err != nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			fmt.Println(strings.Join(lines[max(0, len(lines)-30):], "\n"))
		}
	}
	return 0
}
