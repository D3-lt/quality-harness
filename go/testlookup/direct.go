package testlookup

import (
	"regexp"
	"sort"
	"strings"
)

// FS is the one way this package reads files: OSFS is the real one, MapFS the fake.
type FS interface {
	Exists(path string) bool
	ReadFile(path string) (string, error)
}

type DirectIn struct {
	FS FS
	// Tracked is git's file list; nil is "could not list" (Python's None).
	Tracked []string
	Names   []string
}

type DirectOut struct {
	// Found maps each name to the tracked files that define it as a direct top-level func.
	Found map[string][]string
	// OK is false when the input was missing or a file could not be read (Python's None).
	OK bool
}

// GoDirectTestDefinitions is _go_direct_test_definitions.
func (m *Memo) GoDirectTestDefinitions(in DirectIn) DirectOut {
	if in.FS == nil || in.Tracked == nil {
		return DirectOut{}
	}
	found := map[string][]string{}
	res := map[string]*regexp.Regexp{}
	for _, name := range in.Names {
		found[name] = []string{}
		res[name] = m.Regexp(`(?m)^[ \t]*func[ \t]+` + regexp.QuoteMeta(name) + `[ \t]*\(`)
	}
	tracked := append([]string{}, in.Tracked...)
	sort.Strings(tracked)
	for _, candidate := range tracked {
		normal := strings.ReplaceAll(candidate, "\\", "/")
		parts := posixParts(normal)
		if strings.HasPrefix(normal, "/") || len(parts) == 0 || !strings.HasSuffix(parts[len(parts)-1], "_test.go") {
			continue
		}
		bad := false
		for _, p := range parts {
			bad = bad || p == ".."
		}
		if bad {
			continue
		}
		path := strings.Join(parts, "/")
		if !in.FS.Exists(path) {
			continue
		}
		raw, err := in.FS.ReadFile(path)
		if err != nil {
			return DirectOut{}
		}
		source := ScanCodeOnly(ScanIn{Text: raw}).Text
		for name, re := range res {
			if re.MatchString(source) {
				found[name] = append(found[name], normal)
			}
		}
	}
	return DirectOut{Found: found, OK: true}
}
