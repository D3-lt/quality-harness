package verify

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	directive  = regexp.MustCompile(`(?m)//\s*(?:go:|\+build\b|nolint\b|eslint-|prettier-|ts-(?:ignore|expect-error)\b)|#\s*(?:type:\s*ignore\b|noqa\b|pylint:|mypy:|ruff:|fmt:\s*(?:off|on)\b)|/\*\s*(?:istanbul|c8|v8)\s+ignore\b|^#!`)
	planHeader = regexp.MustCompile(`^@@ (\S+) (\d+(?:-\d+)?|/.+/) ([a-z-]+)(.*)$`)
)

func commentOnly(rel, old, newText string) error {
	if directive.MatchString(old) || directive.MatchString(newText) {
		return nil
	}
	var marker string
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".yml", ".yaml", ".toml", ".sh", ".bash", ".py", ".rb", ".conf", ".env":
		marker = "#"
	case ".ini":
		marker = ";"
	case ".go", ".php", ".js", ".ts", ".tsx", ".jsx", ".rs", ".java", ".c", ".h", ".swift":
		marker = "//"
	default:
		return nil
	}
	strip := func(raw string) string {
		var keep []string
		for _, line := range splitlines(raw) {
			if s := strings.TrimSpace(line); s != "" && !strings.HasPrefix(s, marker) {
				keep = append(keep, line)
			}
		}
		return strings.Join(keep, "\n")
	}
	if strip(old) == strip(newText) {
		return fmt.Errorf("COMMENT-ONLY MUTANT: in %s this edit changes only comments or blank lines, so it changes nothing the program does. A test cannot be expected to notice it, and a 'survived' verdict here would be about the mutant, not the test.", rel)
	}
	return nil
}

type edit struct {
	rel, path         string
	original, mutated []byte
	text              string
}

func loadTarget(dir, rel string) (edit, error) {
	target, err := inspect(dir, filepath.FromSlash(portable(rel)))
	if err != nil {
		return edit{}, fmt.Errorf("--mutant target %q %w; a restore transaction cannot own it", rel, err)
	}
	data, err := readFile(target)
	if err != nil {
		return edit{}, fmt.Errorf("--mutant file not found: %s (%w)", target, err)
	}
	if !utf8.Valid(data) {
		return edit{}, fmt.Errorf("--mutant target %q is not UTF-8; refusing to alter its bytes", rel)
	}
	return edit{rel: rel, path: target, original: data, text: strings.ReplaceAll(string(data), "\r\n", "\n")}, nil
}
func (e *edit) setText(text string) {
	if bytes.Contains(e.original, []byte("\r\n")) {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	e.mutated = []byte(text)
}
func singleEdit(dir, rel, old, replacement string) (edit, error) {
	e, err := loadTarget(dir, rel)
	if err != nil {
		return edit{}, err
	}
	count := strings.Count(e.text, old)
	if count == 0 {
		return edit{}, fmt.Errorf("MUTANT DID NOT APPLY: --from text is not present in %s. Nothing was run — a mutation that does not land proves nothing, and reporting it as applied is how a decoration test survives.", rel)
	}
	if count != 1 {
		return edit{}, fmt.Errorf("MUTANT NOT UNIQUE: --from text appears %d times in %s. Extend it until it selects exactly the one site you mean.", count, rel)
	}
	if old == replacement {
		return edit{}, fmt.Errorf("MUTANT DID NOTHING: --to is the same text as --from, so %s would be written unchanged. Nothing was run — a verdict about a mutation that never happened is not evidence (ADR-107 T2).", rel)
	}
	if err := commentOnly(rel, old, replacement); err != nil {
		return edit{}, err
	}
	e.setText(strings.Replace(e.text, old, replacement, 1))
	return e, nil
}

type hunk struct {
	path, addr, op string
	line           int
	body           []string
	start, end     int // zero-based, half-open indices into the original file
}

func (h hunk) description() string { return h.path + " " + h.addr + " " + h.op }
func (h hunk) location() string {
	return fmt.Sprintf("%s (plan line %d, %s %s)", h.path, h.line, h.addr, h.op)
}
func linesOf(text string) []string {
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
func parsePlan(text string) ([]hunk, error) {
	var hunks []hunk
	for i, line := range linesOf(strings.ReplaceAll(text, "\r\n", "\n")) {
		n := i + 1
		if !strings.HasPrefix(line, "@@") {
			if len(hunks) == 0 {
				return nil, fmt.Errorf("--mutant-plan line %d: text before the first `@@` hunk header", n)
			}
			prior := &hunks[len(hunks)-1]
			prior.body = append(prior.body, line)
			continue
		}
		parts := planHeader.FindStringSubmatch(line)
		if parts == nil {
			return nil, fmt.Errorf("--mutant-plan line %d: %q is not a hunk header `@@ <path> <N|N-M|/regex/> <op>`. A body line that starts with @@ is not supported; write the line so it does not start with @@.", n, line)
		}
		switch parts[3] {
		case "replace", "delete", "insert-after", "insert-before":
		default:
			return nil, fmt.Errorf("--mutant-plan line %d: op %q is not supported; replace, delete, insert-after, insert-before are. create, unlink and rename are not.", n, parts[3])
		}
		if rest := strings.TrimSpace(parts[4]); rest != "" {
			return nil, fmt.Errorf("--mutant-plan line %d: %q is not supported; the sha=, lines=, anchor=, body= and raw= guards are not read here.", n, rest)
		}
		hunks = append(hunks, hunk{path: parts[1], addr: parts[2], op: parts[3], line: n})
	}
	if len(hunks) == 0 {
		return nil, fmt.Errorf("--mutant-plan holds no hunk")
	}
	for _, h := range hunks {
		switch {
		case h.op == "delete" && len(h.body) > 0:
			return nil, fmt.Errorf("--mutant-plan line %d: delete takes no body", h.line)
		case h.op != "delete" && len(h.body) == 0:
			return nil, fmt.Errorf("--mutant-plan line %d: %s needs a body; use delete to remove lines", h.line, h.op)
		case strings.HasPrefix(h.op, "insert") && !strings.HasPrefix(h.addr, "/") && strings.Contains(h.addr, "-"):
			return nil, fmt.Errorf("--mutant-plan line %d: %s takes one line or one pattern, not a range", h.line, h.op)
		case looksAbsolute(h.path) || slices.Contains(strings.Split(portable(h.path), "/"), ".."):
			return nil, fmt.Errorf("--mutant-plan line %d: %q must be a path inside --cwd, relative to it", h.line, h.path)
		}
	}
	return hunks, nil
}

func (h *hunk) resolve(lines []string) error {
	first, last := 0, 0
	if strings.HasPrefix(h.addr, "/") {
		pattern, err := regexp.Compile(h.addr[1 : len(h.addr)-1])
		if err != nil {
			return fmt.Errorf("%s is not a regular expression (%w)", h.addr, err)
		}
		var found []string
		count := 0
		for i, line := range lines {
			if pattern.MatchString(line) {
				first, last = i+1, i+1
				count++
				if len(found) < 8 {
					found = append(found, strconv.Itoa(first))
				}
			}
		}
		if count != 1 {
			where := ""
			if count > 0 {
				where = " (lines " + strings.Join(found, ", ") + ")"
			}
			return fmt.Errorf("pattern %s matched %d lines%s; it must match exactly one", h.addr, count, where)
		}
	} else {
		a, b, _ := strings.Cut(h.addr, "-")
		first, _ = strconv.Atoi(a)
		last = first
		if b != "" {
			last, _ = strconv.Atoi(b)
		}
		if first < 1 || last < first || last > len(lines) {
			return fmt.Errorf("line %s is outside %s, which has %d lines", h.addr, h.path, len(lines))
		}
	}
	h.start, h.end = first-1, last
	switch h.op {
	case "insert-after":
		h.start = last
	case "insert-before":
		h.end = first - 1
	}
	return nil
}
func (h hunk) overlaps(other hunk) bool {
	if h.start == h.end && other.start == other.end {
		return h.start == other.start
	}
	return h.start < other.end && other.start < h.end
}

type planned struct {
	edit
	old, updated []string
	hunks        []hunk
}

// Resolve every address against the same source, then splice in descending
// order so an insertion cannot shift a later address. With a base revision,
// resolve against git's original bytes and retain today's text for inversion.
func stage(dir, text, base string) ([]planned, []string, error) {
	hunks, err := parsePlan(text)
	if err != nil {
		return nil, nil, err
	}
	groups := map[string][]hunk{}
	var paths, verdicts, problems []string
	for _, h := range hunks {
		if groups[h.path] == nil {
			paths = append(paths, h.path)
		}
		groups[h.path] = append(groups[h.path], h)
		verdicts = append(verdicts, "ok "+h.description())
	}
	var files []planned
	for _, path := range paths {
		var old string
		if base != "" {
			shown, ok := git(dir, "show", "--end-of-options", base+":./"+portable(path))
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: git holds no %s at %s, so its original lines are unknown", path, path, base))
				continue
			}
			old = strings.ReplaceAll(shown, "\r\n", "\n")
		}
		e, err := loadTarget(dir, path)
		if err != nil {
			return nil, nil, err
		}
		for _, file := range files {
			if sameFile(e.path, file.path) {
				return nil, nil, fmt.Errorf("--mutant-plan names %q under two spellings; name each file once", path)
			}
		}
		if base == "" {
			old = e.text
		}
		p := planned{edit: e, old: linesOf(old)}
		for _, h := range groups[path] {
			if err := h.resolve(p.old); err != nil {
				message := h.location() + ": " + err.Error()
				if base != "" {
					message += " at " + base
				}
				problems = append(problems, message)
				continue
			}
			for _, prior := range p.hunks {
				if h.overlaps(prior) {
					problems = append(problems, fmt.Sprintf("%s: the hunks at plan lines %d and %d overlap", path, prior.line, h.line))
				}
			}
			p.hunks = append(p.hunks, h)
		}
		slices.SortFunc(p.hunks, func(a, b hunk) int {
			if a.start != b.start {
				return cmp.Compare(a.start, b.start)
			}
			return cmp.Compare(a.end, b.end)
		})
		files = append(files, p)
	}
	if len(problems) > 0 {
		prefix := "--mutant-plan refused, nothing was written"
		if base != "" {
			prefix = "the plan is refused, nothing was run"
		}
		return nil, nil, fmt.Errorf("%s:\n  - %s", prefix, strings.Join(problems, "\n  - "))
	}
	for i := range files {
		p := &files[i]
		p.updated = slices.Clone(p.old)
		for _, h := range slices.Backward(p.hunks) {
			p.updated = slices.Replace(p.updated, h.start, h.end, h.body...)
		}
	}
	return files, verdicts, nil
}

func planEdits(dir, text string) ([]edit, []string, error) {
	files, verdicts, err := stage(dir, text, "")
	if err != nil {
		return nil, nil, err
	}
	var edits []edit
	changed := false
	for _, p := range files {
		result := strings.Join(p.updated, "\n")
		if len(p.updated) > 0 && (p.text == "" || strings.HasSuffix(p.text, "\n")) {
			result += "\n"
		}
		p.setText(result)
		if !bytes.Equal(p.mutated, p.original) {
			changed = true
			var removed, added []string
			for _, h := range slices.Backward(p.hunks) {
				removed = append(removed, p.old[h.start:h.end]...)
				added = append(added, h.body...)
			}
			if err := commentOnly(p.rel, strings.Join(removed, "\n"), strings.Join(added, "\n")); err != nil {
				return nil, nil, err
			}
		}
		edits = append(edits, p.edit)
	}
	if !changed {
		return nil, nil, fmt.Errorf("MUTANT DID NOTHING: the plan's hunks together leave every file byte for byte as it was. Nothing was run — a verdict about a mutation that never happened is not evidence (ADR-107 T2).")
	}
	return edits, verdicts, nil
}
