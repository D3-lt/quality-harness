package drift

import (
	"flag"
	"fmt"
	"io"

	"adrlint/drift/dynamic"
)

// dynamic: qh-drift dynamic FILE... compares go test -json runs of one commit on several hosts (package go/drift/dynamic).
func init() {
	dynamicRun = func(args []string, stdout, stderr io.Writer) int {
		fs := flag.NewFlagSet("dynamic", flag.ContinueOnError)
		fs.SetOutput(stderr)
		bound := fs.Float64("bound", 0, "allowed time difference between hosts")
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if fs.NArg() < 2 {
			fmt.Fprintln(stderr, "qh-drift dynamic: give the go test -json output of at least two runs (one per host)")
			return 2
		}
		out, err := dynamic.Run(dynamic.In{Files: fs.Args(), Bound: *bound})
		if err != nil {
			fmt.Fprintln(stderr, "qh-drift: could not run:", err)
			return 2
		}
		for _, l := range out.Lines {
			fmt.Fprintln(stdout, l)
		}
		if out.Drifting > 0 {
			return 1
		}
		return 0
	}
}
