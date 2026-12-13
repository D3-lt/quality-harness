package hooks

import (
	"path/filepath"
	"slices"
	"strings"
)

type contextIndex struct {
	contextSnapshot
	Paths      []contextIndexRow `json:"paths"`
	Unresolved []contextFinding  `json:"unresolved"`
}

type contextIndexRow struct {
	Path      string   `json:"path"`
	Governing []string `json:"governing"`
	Graveyard []string `json:"graveyard"`
	Unproven  []string `json:"unproven"`
}

// Invert the effective declarations from the same observation as a path
// query. Literal declarations only need one map lookup per path component.
// Match each distinct glob once per listed path, sharing its UTF-16 spelling.
func indexRecords(root string, c *dcCorpus, snapshot contextSnapshot) contextIndex {
	out := contextIndex{contextSnapshot: snapshot, Paths: []contextIndexRow{}, Unresolved: []contextFinding{}}
	type owner struct{ file, kind string }
	byPath := map[string][]owner{}
	globs := map[string][]dcGlobToken{}
	key := func(decl string) string { return strings.TrimSuffix(dcMatchPath(decl), "/") }
	register := func(file, kind string, decls []string) {
		record := owner{posixListed(relPath(root, file)), kind}
		for _, decl := range decls {
			p := key(decl)
			if p == "" {
				continue
			}
			if _, seen := byPath[p]; !seen && strings.ContainsAny(p, "*?") {
				globs[p] = dcGlobTokens(p)
			}
			byPath[p] = append(byPath[p], record)
		}
	}
	unread := map[string]bool{}
	for _, r := range c.records {
		register(r.file, r.standing.kind, r.governs)
		for _, task := range r.unreadTasks {
			if !unread[task] {
				unread[task] = true
				out.unknown(contextFinding{File: posixListed(relPath(root, task)), Kind: "task", Reason: "could not read Affected Files"})
			}
		}
	}
	for _, u := range c.unreadable {
		if u.unproven != "" {
			register(u.file, "unproven", u.governs)
		}
	}
	paths := make([]string, 0, len(c.tracked.files))
	for _, f := range c.tracked.files {
		if p := dcMatchPath(f); p != "" && !strings.HasPrefix(p, "..") && !filepath.IsAbs(p) && !driveRelative.MatchString(p) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	matched := map[string]bool{}
	for _, file := range slices.Compact(paths) {
		row := contextIndexRow{Path: file, Governing: []string{}, Graveyard: []string{}, Unproven: []string{}}
		add := func(p string) {
			if len(byPath[p]) == 0 {
				return
			}
			matched[p] = true
			for _, record := range byPath[p] {
				switch record.kind {
				case "governing":
					row.Governing = append(row.Governing, record.file)
				case "graveyard":
					row.Graveyard = append(row.Graveyard, record.file)
				case "unproven":
					row.Unproven = append(row.Unproven, record.file)
				}
			}
		}
		// A '*' or '?' in a Git filename does not make that filename a declaration.
		for p := file; p != ""; {
			if _, glob := globs[p]; !glob {
				add(p)
			}
			if i := strings.LastIndexByte(p, '/'); i >= 0 {
				p = p[:i]
			} else {
				break
			}
		}
		if len(globs) > 0 {
			units := dcUTF16(file)
			for p, glob := range globs {
				if dcGlobMatch(glob, units) {
					add(p)
				}
			}
		}
		if len(row.Governing)+len(row.Graveyard)+len(row.Unproven) == 0 {
			continue
		}
		for _, group := range []*[]string{&row.Governing, &row.Graveyard, &row.Unproven} {
			slices.Sort(*group)
			*group = slices.Compact(*group)
		}
		out.Paths = append(out.Paths, row)
	}
	for _, r := range c.records {
		unresolved := func(reason string) {
			out.Unresolved = append(out.Unresolved, contextFinding{File: posixListed(relPath(root, r.file)), Kind: "governs", Reason: reason})
		}
		for _, typed := range r.declaredUnresolved {
			unresolved(typed)
		}
		for _, decl := range r.declares {
			if !matched[key(decl)] {
				unresolved("governs:" + decl)
			}
		}
	}
	return out
}
