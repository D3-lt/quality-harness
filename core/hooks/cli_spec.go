package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// SpecSkip only skips an observed match. A malformed ignore list still
// gates the file and reports why the declaration could not be used.
func SpecSkip(file string) (bool, string) {
	where := git(10*time.Second, nil, "-C", filepath.Dir(file), "rev-parse", "--show-toplevel", "--show-prefix")
	if where.err != nil || where.status != 0 {
		return false, ""
	}
	root, prefix, _ := strings.Cut(strings.TrimSuffix(where.stdout, "\n"), "\n")
	rel := prefix + filepath.Base(file)
	attr := git(10*time.Second, nil, "-C", root, "check-attr", "linguist-generated", "--", rel)
	if text := strings.TrimSpace(attr.stdout); attr.err == nil && attr.status == 0 && (strings.HasSuffix(text, ": linguist-generated: set") || strings.HasSuffix(text, ": linguist-generated: true")) {
		return true, ""
	}
	specs, problem := declaredPathspecs(root, "ignore")
	if problem != "" {
		return false, "the `ignore` declaration in .quality-harness.json was ignored: " + problem
	}
	if len(specs) == 0 {
		return false, ""
	}
	args := []string{"-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}
	for _, spec := range specs {
		args = append(args, ":(top)"+spec)
	}
	files := git(10*time.Second, nil, args...)
	if files.err != nil || files.status != 0 {
		return false, "git could not list the paths `ignore` names, so none was skipped"
	}
	return slices.Contains(strings.Split(files.stdout, "\x00"), rel), ""
}

// RunSpecSkipCLI prints the reason only for a refused declaration.
func RunSpecSkipCLI(args []string) int {
	if len(args) != 1 {
		return 1
	}
	skip, reason := SpecSkip(args[0])
	if reason != "" {
		fmt.Fprintln(os.Stdout, "UNPROVEN:", reason)
		return 2
	}
	if skip {
		return 0
	}
	return 1
}
