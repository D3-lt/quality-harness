// Package standalone manages the optional home-directory command launchers.
// SessionStart uses only the read-only notice, never either of the write modes.
package standalone

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type install struct {
	home, root string
	out, err   io.Writer
}

func pluginRoot() string {
	for _, name := range []string{"CLAUDE_PLUGIN_ROOT", "ADR_LINT_PLUGIN_ROOT"} {
		if root := os.Getenv(name); root != "" {
			return root
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(filepath.Dir(exe))
}

func (in install) claude(parts ...string) string {
	return filepath.Join(in.home, ".claude", filepath.Join(parts...))
}

func (in install) cache() string {
	return in.claude("plugins", "cache", "quality-harness", "quality-harness")
}

func (in install) shown(file string) string {
	rel, err := filepath.Rel(in.home, file)
	if err == nil && filepath.IsLocal(rel) {
		return filepath.Join("~", rel)
	}
	return file
}

func isFile(file string) bool {
	info, err := os.Stat(file)
	return err == nil && info.Mode().IsRegular()
}

func isDirectory(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func readText(file string) string {
	if !isFile(file) {
		return ""
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return string(data)
}

const syncUsage = "usage: sync-standalone [--link] [--apply]"

// Main dispatches the installation commands of the bundled qh executable.
func Main(name string, args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		switch name {
		case "sync-standalone":
			fmt.Println(syncUsage + "\nReport differences under ~/.claude. Add --apply to install pinned commands and refresh existing files, or --link --apply for version-independent gate forwarders. Previous copies are kept in ~/.claude/.quality-harness-backup.")
		case "qh-doctor":
			fmt.Println("Usage: qh-doctor\nInspect the installed plugin, standalone commands, release tag and claims ledger. Exit 1 for standalone copies and 2 for an incomplete inspection.")
		case "install-notices":
			fmt.Println("Usage: install-notices\nPrint a notice for a stale or retired standalone installation. Reads only.")
		case "standalone-resolve":
			fmt.Println("Usage: standalone-resolve [--installed] [--posix]\nPrint the selected plugin root. --installed ignores the resolver's own launch environment.")
		default:
			return 2
		}
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		fmt.Fprintf(os.Stderr, "%s: could not locate the home directory\n", name)
		return 2
	}
	in := install{home: home, root: pluginRoot(), out: os.Stdout, err: os.Stderr}
	switch name {
	case "standalone-resolve":
		root := in.resolve(!slices.Contains(args, "--installed"))
		if root == "" && slices.Contains(args, "--fallback") && HasCommands(in.root) {
			root = in.root
		}
		if root == "" || strings.ContainsAny(root, "\r\n") {
			return 4
		}
		if slices.Contains(args, "--posix") {
			root = filepath.ToSlash(root)
		}
		fmt.Fprintln(in.out, root)
		return 0
	case "sync-standalone":
		for _, arg := range args {
			if arg != "--link" && arg != "--apply" {
				fmt.Fprintf(in.err, "unknown option: %s\n%s\n", arg, syncUsage)
				return 2
			}
		}
		return in.sync(slices.Contains(args, "--link"), slices.Contains(args, "--apply"))
	case "install-notices":
		fmt.Fprint(in.out, in.notice())
		return 0
	case "qh-doctor":
		return in.doctor()
	}
	fmt.Fprintf(in.err, "unknown standalone command: %s\n", name)
	return 2
}
