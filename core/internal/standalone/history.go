package standalone

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A shipped script shadows a hook only when the user's own settings name it.
// Skills use the same subdirectory on both sides and only SKILL.md is copied.
type scope struct {
	home, source, leaf string
	wired              bool
}

var scopes = []scope{
	{"bin", "bin", "", false},
	{"hooks", "scripts", "", true},
	{"templates", "templates", "", false},
	{"skills", "skills", "SKILL.md", false},
	{"workflows", "workflows", "", false},
}

func (in install) settings() string {
	return readText(in.claude("settings.json")) + "\n" + readText(in.claude("settings.local.json"))
}

// SessionStart scans standalone directories that may contain unrelated
// binaries. Ownership markers and script titles live near the start.
func preamble(file string) string {
	if !isFile(file) {
		return ""
	}
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return ""
	}
	return string(data)
}

func digest(file string) string {
	if !isFile(file) {
		return ""
	}
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

type releaseFile struct {
	version, path, relative string
}

type history struct {
	names map[string][]releaseFile
	dirs  []string
}

// Build the basename index once. Only files sharing a name with something in
// the home installation need a digest or a textual comparison.
func (in install) history() history {
	h := history{names: map[string][]releaseFile{}}
	dirs := map[string]bool{}
	for _, s := range scopes {
		dirs[s.home] = true
	}
	for _, version := range in.versions() {
		base := filepath.Join(in.cache(), version)
		var walk func(string, int)
		walk = func(dir string, depth int) {
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				name := entry.Name()
				file := filepath.Join(dir, name)
				if entry.IsDir() {
					if strings.HasPrefix(name, ".") {
						continue
					}
					if depth == 0 {
						dirs[name] = true
					}
					if depth < 4 {
						walk(file, depth+1)
					}
				} else if entry.Type().IsRegular() {
					seen := h.names[name]
					if len(seen) > 0 && seen[len(seen)-1].version == version {
						continue
					}
					relative, _ := filepath.Rel(base, file)
					h.names[name] = append(seen, releaseFile{version, file, filepath.ToSlash(relative)})
				}
			}
		}
		walk(base, 0)
	}
	for dir := range dirs {
		h.dirs = append(h.dirs, dir)
	}
	slices.Sort(h.dirs)
	return h
}

func firstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) != "" {
			return strings.TrimSuffix(line, "\r")
		}
	}
	return ""
}

func sharedLines(left, right string) int {
	lines := map[string]bool{}
	for line := range strings.SplitSeq(left, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			lines[s] = true
		}
	}
	shared := 0
	for line := range strings.SplitSeq(right, "\n") {
		if s := strings.TrimSpace(line); lines[s] {
			shared++
			delete(lines, s)
		}
	}
	return shared
}

var (
	gateSubject = regexp.MustCompile(`^"""([\w-]+)\s+—`)
	skillName   = regexp.MustCompile(`(?m)^name:\s*(\S+)`)
	shimTarget  = regexp.MustCompile(`(?i)%~dp0([\w-]+)`)
)

func gateOpening(text string) string {
	lines := strings.SplitN(text, "\n", 5)
	for _, line := range lines[:min(4, len(lines))] {
		if strings.HasPrefix(line, `"""`) {
			return strings.TrimSuffix(line, "\r")
		}
	}
	return ""
}

func lineage(target, source, relative string) bool {
	if target == "" || source == "" {
		return false
	}
	switch {
	case strings.HasSuffix(relative, ".cmd"):
		match := shimTarget.FindStringSubmatch(target)
		return len(match) > 1 && strings.EqualFold(match[1], strings.TrimSuffix(filepath.Base(relative), ".cmd"))
	case strings.HasPrefix(relative, "bin/"):
		old, current := gateOpening(target), gateOpening(source)
		if old == "" {
			return false
		}
		a, b := gateSubject.FindStringSubmatch(old), gateSubject.FindStringSubmatch(current)
		if len(a) > 1 && len(b) > 1 {
			return a[1] == b[1]
		}
		// An old standalone copy can predate the change to native launchers.
		if len(a) > 1 && strings.Contains(source, "/scripts/qh-hook.sh") {
			return a[1] == filepath.Base(relative)
		}
		return old == current
	case strings.HasSuffix(relative, "/SKILL.md"):
		a, b := skillName.FindStringSubmatch(target), skillName.FindStringSubmatch(source)
		return len(a) > 1 && len(b) > 1 && a[1] == b[1]
	default:
		line := firstLine(target)
		// A shared interpreter alone says nothing about who installed a hook.
		return line != "" && !strings.HasPrefix(line, "#!") && line == firstLine(source)
	}
}

type proof struct {
	route, first, version string
	shared                int
}

func (p proof) citation() string {
	if p.version == "" {
		return "matched by " + p.route
	}
	if p.route == "digest" {
		span := p.version
		if p.first != "" && p.first != p.version {
			span = p.first + " through " + span
		}
		return "identical to the copy shipped in " + span
	}
	note := "matched by " + p.route + " against " + p.version
	if p.shared > 0 {
		note += fmt.Sprintf(", sharing %d line(s) with it", p.shared)
	}
	return note
}

func (h history) identify(file string) proof {
	matches := h.names[filepath.Base(file)]
	body := preamble(file)
	if marked(body, forwarderMark) {
		return proof{route: "forwarder"}
	}
	if marked(body, pinnedMark) {
		return proof{route: "pinned launcher"}
	}
	if len(matches) == 0 {
		return proof{}
	}
	hash := digest(file)
	if hash == "" {
		return proof{}
	}
	var best proof
	for _, m := range matches {
		if digest(m.path) == hash {
			if best.route != "digest" {
				best = proof{route: "digest", first: m.version}
			}
			best.version = m.version
		} else if best.route != "digest" {
			other := preamble(m.path)
			if lineage(body, other, m.relative) {
				if n := sharedLines(body, other); best.route == "" || n > best.shared {
					best = proof{route: "lineage", version: m.version, shared: n}
				}
			}
		}
	}
	return best
}

type orphan struct {
	relative string
	proof    proof
}

type orphans struct {
	retired []orphan
	unknown int
}

func (in install) orphans(h history) orphans {
	var found orphans
	sources := map[string]string{}
	for _, s := range scopes {
		sources[s.home] = s.source
	}
	for _, dir := range h.dirs {
		entries, _ := os.ReadDir(in.claude(dir))
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			if source := sources[dir]; source != "" && isFile(filepath.Join(in.root, source, e.Name())) {
				continue
			}
			p := h.identify(in.claude(dir, e.Name()))
			if p.route == "" {
				found.unknown++
				continue
			}
			found.retired = append(found.retired, orphan{filepath.Join("~", ".claude", dir, e.Name()), p})
		}
	}
	return found
}
