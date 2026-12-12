package hooks

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Routing and ownership both ignore examples. Test references, in contrast,
// can appear inside a fenced example under a real Tests heading.
var (
	factsPre       = regexp.MustCompile(`(?i)^[ \t]*<pre(?:[ \t>]|$)`)
	factsPreEnd    = regexp.MustCompile(`(?i)</pre[ \t]*>`)
	factsFront     = regexp.MustCompile(`^(date|category|severity):[ \t]`)
	factsNumber    = regexp.MustCompile(`(?m)^# ADR-[0-9]`)
	factsTask      = regexp.MustCompile(`(?m)^# (Task )?ADR-[A-Za-z0-9._-]*[- ]T[0-9]+`)
	factsTaskTitle = regexp.MustCompile(`(?m)^# Task ADR-[A-Za-z0-9._-]+`)
	factsTaskID    = regexp.MustCompile(`^# (?:Task )?(ADR-[^: \r\n]+)`)
	factsRecordID  = regexp.MustCompile(`^# (ADR-[^: \r\n]+)`)
	factsArch      = regexp.MustCompile(`(?m)^\*\*(Tier|Gate command|Last full audit):\*\*|^## (Module Map|Dependency Contracts|Concept Ownership \(DRY\)|Composition Root|Test Doubles|Trust & Data Boundaries|Superseded)$`)
)

func factsStructure(text string) string {
	var visible strings.Builder
	fence := ""
	comment, pre := false, false
	for _, line := range dcSplitLines(strings.TrimPrefix(text, "\ufeff")) {
		if fence == "" {
			if comment || strings.HasPrefix(strings.TrimLeft(line, " \t"), "<!--") && !pre {
				comment = !strings.Contains(line, "-->")
				continue
			}
			if pre || factsPre.MatchString(line) {
				pre = !factsPreEnd.MatchString(line)
				continue
			}
		}
		var skip bool
		skip, fence = dcFenceStep(line, fence)
		if !skip {
			visible.WriteString(line)
			visible.WriteByte('\n')
		}
	}
	return visible.String()
}

func factsHeadings(text string, headings ...string) bool {
	for _, h := range headings {
		if !strings.HasPrefix(text, h) && !strings.Contains(text, "\n"+h) {
			return false
		}
	}
	return true
}
func factsRecord(text string) bool {
	return factsHeadings(text, "## Existing Primitives Audit", "## Decision", "## Alternatives Considered", "## Consequences")
}
func factsPostmortem(raw, shown string) bool {
	if !factsHeadings(shown, "## Symptom", "## Root Cause", "## Investigation", "## Lesson") {
		return false
	}
	lines := dcSplitLines(strings.TrimPrefix(raw, "\ufeff"))
	if lines[0] != "---" {
		return false
	}
	for _, line := range lines[1:] {
		if line == "---" {
			break
		}
		if factsFront.MatchString(line) {
			return true
		}
	}
	return false
}
func taskIndex(file string) bool {
	file = strings.ReplaceAll(file, `\`, "/")
	return strings.EqualFold(filepath.Base(file), "readme.md") && strings.EqualFold(filepath.Base(filepath.Dir(file)), "tasks")
}

func factsRoute(file, raw string) string {
	file = strings.ReplaceAll(file, `\`, "/")
	slash := "/" + file
	base := filepath.Base(file)
	shown := factsStructure(raw)
	if strings.Contains(slash, "/docs/postmortems/") || factsPostmortem(raw, shown) {
		return "postmortem"
	}
	task := factsTask.MatchString(shown)
	if !taskIndex(file) && (strings.HasPrefix(base, "ADR-") && strings.HasSuffix(base, ".md") || factsRecord(shown) || factsNumber.MatchString(shown) && !task) {
		return "record"
	}
	if strings.EqualFold(filepath.Base(filepath.Dir(file)), "tasks") && strings.EqualFold(filepath.Ext(base), ".md") || factsTaskTitle.MatchString(shown) || task {
		return "task"
	}
	if strings.Contains(slash, "/docs/specs/") || factsHeadings(strings.TrimPrefix(raw, "\ufeff"), "## Facts", "## Grill Log") {
		return "spec"
	}
	markers := len(factsArch.FindAllStringIndex(shown, 3))
	if strings.EqualFold(base, "architecture.md") || markers >= 3 || markers > 0 && factsHeadings(shown, "# Architecture:") {
		return "architecture"
	}
	return ""
}

func factsRef(text string, title *regexp.Regexp) string {
	if m := title.FindStringSubmatch(strings.TrimPrefix(text, "\ufeff")); m != nil {
		return m[1]
	}
	return ""
}
func factsRead(file string) (string, bool) {
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	b, err := os.ReadFile(file)
	return string(b), err == nil
}

func factsOwners(dir, ref string) []string {
	repo, _ := factsRepo(filepath.Join(dir, "task.md"))
	within := func(d string) bool {
		if repo == "" {
			return true
		}
		rel, err := filepath.Rel(repo, canonical(d))
		return err == nil && filepath.IsLocal(rel)
	}
	match := func(candidate string) bool {
		raw, ok := factsRead(candidate)
		if !ok {
			return false
		}
		id := factsRef(raw, factsRecordID)
		return (ref == "" || id == "" || id == ref || strings.HasPrefix(ref, id+"-")) && factsRecord(factsStructure(raw))
	}
	collect := func(d string) []string {
		var matches []string
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".md") || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			candidate := filepath.Join(d, e.Name())
			if match(candidate) {
				matches = append(matches, candidate)
			}
		}
		return matches
	}
	parent := filepath.Dir(dir)
	if !within(parent) {
		return nil
	}
	if records := collect(parent); len(records) > 0 {
		return records
	}
	widen := filepath.Dir(parent)
	if !within(widen) || parent == widen {
		return nil
	}
	sibling := filepath.Join(widen, filepath.Base(parent)+".md")
	if match(sibling) {
		return []string{sibling}
	}
	return collect(widen)
}

// Walk up to a surviving parent first so a removed directory can still be
// identified by its recorded name, without resolving a deleted leaf as a link.
func factsRepo(file string) (string, string) {
	dir := nearestExistingDirectory(filepath.Dir(file))
	if dir == "" {
		return "", ""
	}
	parent := canonical(dir)
	where := git(5*time.Second, nil, "-C", parent, "rev-parse", "--show-toplevel")
	if where.status != 0 || where.err != nil {
		return "", ""
	}
	root := canonical(strings.TrimRight(where.stdout, "\r\n"))
	rel, err := filepath.Rel(root, filepath.Join(parent, relPath(dir, file)))
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", ""
	}
	return root, filepath.ToSlash(rel)
}

func formerMarkdown(file string) (plain bool, taskRef string) {
	root, rel := factsRepo(file)
	if root == "" {
		return
	}
	for _, base := range historyBases() {
		row := git(5*time.Second, nil, "-C", root, "--literal-pathspecs", "ls-tree", "-z", base, "--", rel)
		if row.err != nil || row.status != 0 || row.stdout == "" {
			continue
		}
		m := historyRow.FindStringSubmatch(strings.TrimSuffix(row.stdout, "\x00"))
		if m == nil || (m[1] != "100644" && m[1] != "100755") || m[2] != "blob" || m[4] != rel {
			return
		}
		blob := git(5*time.Second, nil, "-C", root, "cat-file", "blob", m[3])
		if blob.err != nil || blob.status != 0 {
			return
		}
		switch factsRoute(file, blob.stdout) {
		case "":
			return true, ""
		case "task":
			dir := filepath.Dir(file)
			if !taskIndex(file) && strings.EqualFold(filepath.Base(dir), "tasks") && isDir(dir) {
				return false, factsRef(blob.stdout, factsTaskID)
			}
		}
		return
	}
	return
}

func factsCatalog(file string) string {
	for dir := canonical(filepath.Dir(file)); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		name := filepath.Join(dir, "README.md")
		if data, ok := factsRead(name); ok && isArchiveCatalog(data) {
			return name
		}
	}
	return ""
}
func isArchiveCatalog(text string) bool {
	return strings.Contains("\n"+strings.ReplaceAll(text, "\r\n", "\n")+"\n", "\n**Lifecycle:** Frozen historical ADR records\n")
}
