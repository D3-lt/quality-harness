package standalone

import (
	"cmp"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var numericRelease = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// Compare components as natural numbers, without imposing a machine-word
// size limit. Non-release directories can supply history but cannot win.
func compareVersion(a, b string) int {
	aOK, bOK := numericRelease.MatchString(a), numericRelease.MatchString(b)
	if !aOK {
		if !bOK {
			return 0
		}
		return -1
	}
	if !bOK {
		return 1
	}
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range aa {
		x, y := strings.TrimLeft(aa[i], "0"), strings.TrimLeft(bb[i], "0")
		if n := cmp.Compare(len(x), len(y)); n != 0 {
			return n
		}
		if n := strings.Compare(x, y); n != 0 {
			return n
		}
	}
	return 0
}

func (in install) versions() []string {
	entries, _ := os.ReadDir(in.cache())
	var names []string
	for _, d := range entries {
		if d.IsDir() && numericRelease.MatchString(d.Name()) {
			names = append(names, d.Name())
		}
	}
	slices.SortStableFunc(names, compareVersion)
	return names
}

// HasCommands checks whether the directory offers this platform's native launcher.
func HasCommands(root string) bool {
	// Historical releases also ship bin/. They cannot service a native
	// forwarder. The multicall launcher is part of every native bundle.
	return root != "" && isFile(filepath.Join(root, "bin", "qh")) && (runtime.GOOS != "windows" || isFile(filepath.Join(root, "bin", "qh.cmd")))
}

func (in install) newest() string {
	names := in.versions()
	for i := len(names) - 1; i >= 0; i-- {
		root := filepath.Join(in.cache(), names[i])
		if HasCommands(root) {
			return root
		}
	}
	return ""
}

type installedPlugin struct {
	Root    string `json:"installPath"`
	Version string `json:"version"`
}

func (in install) registered() string {
	var registry struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	data := readText(in.claude("plugins", "installed_plugins.json"))
	if json.Unmarshal([]byte(data), &registry) != nil {
		return ""
	}
	raw := registry.Plugins["quality-harness@quality-harness"]
	var entries []installedPlugin
	if json.Unmarshal(raw, &entries) != nil {
		var one installedPlugin
		if json.Unmarshal(raw, &one) != nil {
			return ""
		}
		entries = []installedPlugin{one}
	}
	var winner installedPlugin
	for _, entry := range entries {
		if filepath.IsAbs(entry.Root) && HasCommands(entry.Root) && (winner.Root == "" || compareVersion(entry.Version, winner.Version) > 0) {
			winner = entry
		}
	}
	return winner.Root
}

func (in install) resolve(pins bool) string {
	if pins {
		for _, key := range []string{"QH_PLUGIN_ROOT", "CLAUDE_PLUGIN_ROOT"} {
			if root := os.Getenv(key); HasCommands(root) {
				return root
			}
		}
	}
	// The installed selection outranks a higher version left in the cache.
	if root := in.registered(); root != "" {
		return root
	}
	return in.newest()
}

func normalizeEntry(s string, windows bool) string {
	if windows {
		s = strings.ToLower(strings.ReplaceAll(strings.Trim(s, "\""), `\`, "/"))
	}
	return strings.TrimRight(path.Clean(s), "/")
}

func pathWinner(home, value string, windows bool) (winner string, binOnPath bool) {
	separator := ":"
	if windows {
		separator = ";"
	}
	cache := normalizeEntry((install{home: home}).cache(), windows) + "/"
	bin := normalizeEntry(filepath.Join(home, ".claude", "bin"), windows)
	winner = "neither"
	for part := range strings.SplitSeq(value, separator) {
		if part == "" {
			continue
		}
		entry := normalizeEntry(part, windows)
		if entry == bin {
			binOnPath = true
			if winner == "neither" {
				winner = "standalone"
			}
		} else if strings.HasPrefix(entry, cache) && winner == "neither" {
			winner = "plugin"
		}
	}
	return winner, binOnPath
}
