package next

import (
	"fmt"
	"strings"
)

// CI keeps the single query's report but distinguishes invocation errors,
// no work and incomplete reads. It never needs a second query or JSON mode.
func CI(in MainIn) (out MainOut) {
	if !compactRequest(in.Args) {
		const usage = "usage: qh ci adr-next PATH [--all] [--json]\n"
		paths := 0
		for _, arg := range in.Args {
			switch {
			case arg == "--all" || arg == "--json":
			case strings.HasPrefix(arg, "-"):
				return MainOut{Stderr: fmt.Sprintf("qh ci adr-next: unsupported option: %q\n", arg), Code: 2}
			case arg == "":
				return MainOut{Stderr: usage, Code: 2}
			default:
				paths++
			}
		}
		if paths != 1 {
			return MainOut{Stderr: usage, Code: 2}
		}
	}
	defer func() {
		if p := recover(); p != nil {
			out = MainOut{Stderr: fmt.Sprintf("[adr-next] could not run: internal error — %v\n", p), Code: 4}
		}
	}()
	out = query(in, in.Args, nil, true)
	// The argument and no-task cases were handled separately. Every other
	// direct exit 1 is a path the reader could not inspect.
	if out.Code == 1 {
		out.Code = 4
	}
	return out
}

// A ready task can hide another failed input. Keep the original report
// and say why CI could not trust the result.
func (r *run) unreadableInputs(own owner, b buckets) bool {
	failed := false
	if bad := own.unreadable; bad != nil {
		r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(bad.name), bad.why))
		failed = true
	}
	for _, task := range b.stopped {
		if task.Unreadable {
			r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(task.Path), deref(task.StoppedBy)))
			failed = true
		}
	}
	return failed
}
