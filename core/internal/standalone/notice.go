package standalone

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ShadowNotice is the read-only installation check used at SessionStart.
// The plugin root is supplied by the active native launcher, independent of
// the repository in which this session happens to have started.
func ShadowNotice(root, cwd string) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) || root == "" {
		return ""
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(cwd, root)
	}
	return (install{home: home, root: root}).notice()
}

func samplePaths(items []string) string {
	s := strings.Join(items[:min(4, len(items))], ", ")
	if len(items) > 4 {
		s += fmt.Sprintf(", +%d more", len(items)-4)
	}
	return s
}

func (in install) pathNotice() string {
	value, known := os.LookupEnv("PATH")
	if !known {
		return "This session could not read PATH, so compare which copy answers a bare name with `type adr-lint`."
	}
	winner, _ := pathWinner(in.home, value, runtime.GOOS == "windows")
	bin := in.shown(in.claude("bin"))
	switch winner {
	case "standalone":
		return "That copy WINS whenever a gate is invoked by bare name: `" + bin + "` sits ahead of the plugin cache on this PATH."
	case "plugin":
		return "A bare gate name on this PATH reaches the PLUGIN. The plugin cache sits ahead of `" + bin + "`. The stale copy still answers where it is named by path."
	default:
		return "Neither `" + bin + "` nor the plugin cache is on this PATH, so the stale copy answers only where it is named by path."
	}
}

func (in install) notice() string {
	var stale []string
	categories := map[string]bool{}
	for _, e := range in.plan(false) {
		if e.state == "missing" || !isFile(e.target) {
			continue
		}
		stale = append(stale, in.shown(e.target))
		part, _, _ := strings.Cut(filepath.ToSlash(e.relative), "/")
		categories[part] = true
	}
	var parts []string
	if len(stale) > 0 {
		parts = append(parts, "A SEPARATE copy of this toolkit under your home directory differs from the active plugin — "+samplePaths(stale)+".")
		if categories["bin"] {
			parts = append(parts, in.pathNotice())
		}
		if categories["hooks"] {
			parts = append(parts, "The stale hook is wired in your own settings, so it runs alongside the plugin's — PATH does not come into it.")
		}
		if categories["templates"] {
			parts = append(parts, "A stale template may omit headers the current gates require.")
		}
		if categories["skills"] {
			parts = append(parts, "A stale SKILL.md may describe commands the current gates no longer accept.")
		}
		command := shellWord(filepath.ToSlash(filepath.Join(in.root, "bin", "qh"))) + " sync-standalone"
		parts = append(parts, "Run `"+command+"` to inspect these files. It writes only with --apply. Use --link --apply to refresh the gate forwarders.")
	}
	left := in.orphans(in.history())
	if len(left.retired) > 0 {
		var paths []string
		for _, item := range left.retired {
			paths = append(paths, item.relative+" ("+item.proof.citation()+")")
		}
		parts = append(parts, fmt.Sprintf("A past installer left %d file(s) here that this plugin NO LONGER SHIPS: %s. The plugin will not remove them.", len(paths), samplePaths(paths)))
		if left.unknown > 0 {
			parts = append(parts, fmt.Sprintf("%d further file(s) in those directories could not be identified as ours either way.", left.unknown))
		}
	}
	return strings.Join(parts, " ")
}
