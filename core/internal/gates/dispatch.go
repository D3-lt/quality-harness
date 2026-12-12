package gates

import (
	"io"

	"adrlint/cli/lint"
)

// Check collects the output in emission order, as the hook's combined
// diagnostic stream did before the gates shared one process.
func Check(name string, args []string, w io.Writer) int {
	if name == "adr-lint" {
		return lint.Single(args, w, w)
	}
	return run(name, args, w, w)
}
