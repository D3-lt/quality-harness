package lint

import (
	"fmt"
	"os"
	"strings"
)

// CI accepts only the single-record invocation. The index stores the direct
// command, so the same validated hit is usable in either mode.
func CI(args []string) (code int) {
	const usage = "usage: qh ci adr-lint ADR.md [TASKS_DIR] [--advice-survival]"
	paths := 0
	for _, arg := range args {
		switch {
		case arg == "--advice-survival":
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintln(os.Stderr, "qh ci adr-lint: unsupported option:", oneLine(arg))
			return 2
		case arg == "":
			fmt.Fprintln(os.Stderr, usage)
			return 2
		default:
			paths++
		}
	}
	if paths < 1 || paths > 2 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintln(os.Stderr, "[adr-lint] could not run: internal error —", p)
			code = 4
		}
	}()
	cmd := single(args, os.Stdout, os.Stderr)
	// The writer's survival update is assigned only after a record reaches
	// report.Render. Earlier exits (including missing input) can also be 1.
	if cmd.Survive == nil {
		return 4
	}
	if cmd.Survive.TaskReadError != "" {
		fmt.Fprintln(os.Stderr, cmd.Survive.TaskReadError)
		return 4
	}
	switch cmd.Code {
	case 0, 1, 3:
		return cmd.Code
	}
	return 4
}
