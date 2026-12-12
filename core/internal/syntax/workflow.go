package syntax

import (
	"fmt"
	"os"
	"slices"
)

// RunWorkflowCLI retains the completion marker used by shell integrations.
// A read failure dominates a syntax finding if the caller supplied both files.
func RunWorkflowCLI(args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Println("usage: qh workflow-parse [--js|--module] <files...>\nCheck host workflow scripts, JavaScript or ES modules without executing them.")
		return 0
	}
	module, js := slices.Contains(args, "--module"), slices.Contains(args, "--js")
	code, files := 0, 0
	for _, file := range args {
		if file == "--module" || file == "--js" {
			continue
		}
		files++
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			fmt.Fprintln(os.Stderr, "UNRUN: could not read a regular file:", file)
			code = 4
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintln(os.Stderr, "UNRUN:", err)
			code = 4
			continue
		}
		grammar := ".workflow"
		if module {
			grammar = ".mjs"
		} else if js {
			grammar = ".js"
		}
		ok, err := CheckAs(file, data, grammar)
		if !ok {
			fmt.Fprintln(os.Stderr, "UNRUN:", file, err)
			code = 4
			continue
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = max(code, 1)
		}
	}
	if files == 0 {
		fmt.Fprintln(os.Stderr, "workflow-parse: name at least one file")
		return 2
	}
	fmt.Println("QH-PARSE-COMPLETE")
	return code
}
