package gates

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"adrlint/corpus"
)

func gitRoot(directory string) string {
	result, err := corpus.Real{}.Git(corpus.GitIn{Dir: directory, Args: []string{"rev-parse", "--show-toplevel"}})
	if err == nil && result.Code == 0 {
		return pyPath(strip(result.Stdout))
	}
	return ""
}

func slash(path string) string { return strings.ReplaceAll(path, `\`, "/") }

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	// pathlib orders the components, so a directory and its descendants
	// precede the next sibling even if that sibling continues with a dot.
	return strings.ReplaceAll(path, string(filepath.Separator), "\x00")
}

// Visit each directory's entries before its children, never following a
// symlink or junction. Report incomplete listings to the calling gate, whose
// policy depends on whether the missing subtree could change a verdict.
func walk(root string, visit func(path string) bool) (unlisted []string) {
	stack := []string{root}
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(dir)
		if err != nil {
			unlisted = append(unlisted, dir)
			continue
		}
		if runtime.GOOS == "windows" {
			slices.SortFunc(entries, func(a, b os.DirEntry) int {
				return strings.Compare(pathKey(a.Name()), pathKey(b.Name()))
			})
		}
		var below []string
		for _, entry := range entries {
			path := join(dir, entry.Name())
			if !visit(path) {
				return unlisted
			}
			info, err := os.Lstat(path)
			if err != nil {
				if !os.IsNotExist(err) {
					unlisted = append(unlisted, path)
				}
				continue
			}
			if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
				below = append(below, path)
			}
		}
		slices.Reverse(below)
		stack = append(stack, below...)
	}
	return unlisted
}

func sortedPaths(root string) (paths, unlisted []string) {
	unlisted = walk(root, func(path string) bool { paths = append(paths, path); return true })
	slices.SortFunc(paths, func(a, b string) int { return strings.Compare(pathKey(a), pathKey(b)) })
	return paths, unlisted
}
