// Package propose finds documented contracts that no test mentions, without
// writing the tree, taking a mutation lock or invoking a test runner.
package propose

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const usage = "Usage: qh mutate-propose [root] [--tests <dir>] [--json] [--all]\n" +
	"Find unasserted contract strings. --tests selects the test directory (default tests).\n" +
	"Use --json for candidate catalogue entries, --all to include covered strings."

func Main(args []string) int {
	run(args, os.Stdout)
	return 0
}

func run(args []string, out io.Writer) {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Fprintln(out, usage)
		return
	}
	tests := "tests"
	valueIndex := -1
	if index := slices.Index(args, "--tests"); index >= 0 && index+1 < len(args) {
		valueIndex = index + 1
		tests = args[valueIndex]
	}
	root := "."
	for i, arg := range args {
		if !strings.HasPrefix(arg, "--") && i != valueIndex {
			root = arg
			break
		}
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	found, unread := proposals(root, tests)
	all := slices.Contains(args, "--all")
	asJSON := slices.Contains(args, "--json")
	shown := make([]candidate, 0, len(found))
	counts := map[string]int{}
	for _, c := range found {
		counts[c.coverage]++
		if all || c.coverage == "unasserted" {
			shown = append(shown, c)
		}
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string][]candidate{"mutations": shown})
		return
	}
	for _, c := range shown {
		fmt.Fprintf(out, "%-11s %s  [%s]\n            \"%s\"\n", strings.ToUpper(c.coverage), c.File, c.kind, c.From)
	}
	fmt.Fprintf(out, "\n%d contract string(s): %d asserted by a test, %d catalogued for the runner, %d neither.\n",
		len(found), counts["asserted"], counts["catalogued"], counts["unasserted"])
	if n := counts["unproven"]; n > 0 {
		fmt.Fprintf(out, "%d unproven: a catalogue file could not be read (%s), so whether they are catalogued is not known.\n", n, strings.Join(unread, ", "))
	}
	if counts["unasserted"] > 0 {
		fmt.Fprintln(out, "A contract nothing asserts is not a failing test — it is a green one that would "+
			"stay green with the promise deleted. Assert the ones that carry weight; the rest "+
			"are prose, and saying so is also an answer.")
	}
}
