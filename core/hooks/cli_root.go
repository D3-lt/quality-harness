package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/D3-lt/quality-harness/core/internal/standalone"
)

func pluginCache() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "plugins", "cache", "quality-harness", "quality-harness")
}

func newerVersion(a, b string) bool {
	x, y := versionName.FindStringSubmatch(a), versionName.FindStringSubmatch(b)
	if x == nil || y == nil {
		return x != nil
	}
	for i := 1; i < len(x); i++ {
		l, _ := strconv.ParseUint(x[i], 10, 64)
		r, _ := strconv.ParseUint(y[i], 10, 64)
		if l != r {
			return l > r
		}
	}
	return false
}

func newestPlugin(cache string, installed func(string) bool) string {
	entries, _ := os.ReadDir(cache)
	newest := ""
	for _, e := range entries {
		if newerVersion(e.Name(), newest) && installed(filepath.Join(cache, e.Name())) {
			newest = e.Name()
		}
	}
	return newest
}

// RunRootCLI prefers the session's actual copy, even while a newer one is installed.
func RunRootCLI(args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Println("usage: qh-root\nPrint the current session's quality-harness directory or the newest installed copy.")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "qh-root: unknown option: %s\nusage: qh-root\n", args[0])
		return 2
	}
	for _, key := range []string{"QH_PLUGIN_ROOT", "CLAUDE_PLUGIN_ROOT"} {
		if p := os.Getenv(key); p != "" && standalone.HasCommands(p) {
			fmt.Println(filepath.Clean(p))
			return 0
		}
	}
	cache := pluginCache()
	if v := newestPlugin(cache, standalone.HasCommands); v != "" {
		fmt.Println(filepath.Join(cache, v))
		return 0
	}
	fmt.Fprintf(os.Stderr, "qh-root: no installed quality-harness found under %s\nqh-root: install or update the plugin, then try again.\n", cache)
	return 1
}
