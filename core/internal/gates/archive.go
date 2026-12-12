package gates

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"adrlint/checks/adr"
	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/recordfs"
	"adrlint/textx"

	"github.com/D3-lt/quality-harness/core/hooks"
)

type archiveTree struct {
	root, repository           string
	paths, unidentified, order []string
	records                    map[string][]string
	owner, status              map[string]string
	// Flat archives are attributed once per invocation, not once per record.
	units map[string][]string
}

func keys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }

func archiveShown(path string) string {
	abs, err := filepath.Abs(path)
	if err == nil {
		if cwd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(cwd, abs); err == nil && filepath.IsLocal(rel) {
				return filepath.ToSlash(rel)
			}
		}
	}
	return shown(filepath.ToSlash(path))
}

func archiveError(path, problem string) error {
	return fmt.Errorf("%s — %s", archiveShown(path), problem)
}

func archiveRead(path string) (string, error) {
	body, err := readRegular(path)
	if err != nil {
		return "", archiveError(path, reason(err))
	}
	return body, nil
}

// A special file is neither a missing link nor something safe to open.
func present(path string) (bool, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, archiveError(path, reason(err))
	}
	if info.IsDir() {
		return false, nil
	}
	if !info.Mode().IsRegular() {
		return false, archiveError(path, "not a regular file")
	}
	return true, nil
}

func (t *archiveTree) recognised(path, text string) bool {
	return recordfs.RecognisedAsRecord(recordfs.RecognisedIn{Env: corpus.Real{}, Path: path, Text: text, Root: t.repository}).OK
}

func identityOf(path, text string) string {
	return hooks.RecordID(filepath.Base(path), adr.TitleLine(adr.TitleLineIn{Text: text}).Line)
}

func (g gate) loadArchiveTree(root string) (*archiveTree, error) {
	paths, unlisted := sortedPaths(root)
	if len(unlisted) > 0 {
		for _, d := range unlisted[1:] {
			fmt.Fprintf(g.stderr, "[adr-retire-check] could not list: %s\n", archiveShown(d))
		}
		return nil, archiveError(unlisted[0], "this directory could not be listed, so the walk under "+archiveShown(root)+" is incomplete")
	}
	tree := &archiveTree{root: root, paths: paths, records: map[string][]string{}, owner: map[string]string{}, status: map[string]string{},
		repository: recordfs.GitRoot(recordfs.GitRootIn{Env: corpus.Real{}, Dir: root}).Root}
	for _, path := range paths {
		rel, _ := filepath.Rel(root, path)
		if !hooks.CorpusEligible(rel) {
			continue
		}
		body, err := archiveRead(path)
		if err != nil {
			return nil, err
		}
		if strings.IndexByte(body, 0) >= 0 {
			return nil, archiveError(path, "it holds a NUL byte, so it is not text a record reader can read")
		}
		if !tree.recognised(path, body) {
			continue
		}
		id := identityOf(path, body)
		if id == "" {
			tree.unidentified = append(tree.unidentified, path)
			continue
		}
		if len(tree.records[id]) == 0 {
			tree.order = append(tree.order, id)
		}
		tree.records[id] = append(tree.records[id], path)
		tree.owner[path] = id
		tree.status[path] = rows.RecordStatus(rows.StatusIn{Text: body}).Value
	}
	return tree, nil
}

var (
	numberedToken = regexp.MustCompile(`(?i)ADR-?([0-9]+)`)
	dateShaped    = regexp.MustCompile("^" + digit + "{4}[-_.]" + digit + "{1,2}[-_.]")
	receipt       = regexp.MustCompile("^" + sp + `*- \[[ xX]\]`)
)

func firstNumber(text string, skipDates bool) string {
	for _, loc := range numberedToken.FindAllStringSubmatchIndex(text, -1) {
		prev, _ := utf8.DecodeLastRuneInString(text[:loc[0]])
		next, _ := utf8.DecodeRuneInString(text[loc[1]:])
		if textx.IsWord(prev) || textx.IsWord(next) || skipDates && dateShaped.MatchString(text[loc[2]:]) {
			continue
		}
		n := strings.TrimLeft(text[loc[2]:loc[3]], "0")
		return "ADR-" + strings.Repeat("0", max(0, 3-len(n))) + n
	}
	return ""
}

// Attribute a companion to a numbered record before considering a dated
// stem. A title date is not a number, while a path such as ADR-0001-12-factor
// still names record 1.
func (t *archiveTree) attributed(path, text string, known map[string]bool) string {
	lines := splitlines(text)
	if id := firstNumber(strings.Join(lines[:min(2, len(lines))], " "), true); id != "" {
		return id
	}
	rel, _ := filepath.Rel(t.root, path)
	parts := strings.Split(rel, string(filepath.Separator))
	inTasks := false
	for i := len(parts) - 1; i >= 0; i-- {
		if id := firstNumber(parts[i], false); id != "" {
			return id
		}
		if i < len(parts)-1 && strings.ToLower(parts[i]) == "tasks" {
			inTasks = true
		}
	}
	if !inTasks && strings.IndexByte(text, 0) < 0 && t.recognised(path, text) {
		if id := identityOf(path, text); id != "" {
			return id
		}
	}
	stem := filepath.Base(path)
	if isMarkdown(stem) {
		stem = stem[:len(stem)-3]
	}
	companion := ""
	for id := range known {
		if !strings.HasPrefix(id, "ADR-") && strings.HasPrefix(stem, id+".") && len(id) > len(companion) {
			companion = id
		}
	}
	if companion != "" {
		return companion
	}
	for i := len(parts) - 2; i >= 0; i-- {
		if id := hooks.RecordID(parts[i], ""); id != "" {
			return id
		}
	}
	if id := identityOf(path, text); !strings.HasPrefix(id, "ADR-") {
		return id
	}
	return ""
}

func (t *archiveTree) obligations(known map[string]bool) (map[string]int, error) {
	counts := map[string]int{}
	catalog := resolved(join(t.root, "README.md"))
	for _, path := range t.paths {
		if !isMarkdown(path) || resolved(path) == catalog {
			continue
		}
		text, err := archiveRead(path)
		if err != nil {
			return nil, err
		}
		// A record's own identity outranks a comment in its frontmatter.
		id := t.owner[path]
		if id == "" {
			id = t.attributed(path, text, known)
		}
		if id == "" {
			continue
		}
		secs := sections(text)
		for _, line := range secs["Out of Scope"] {
			if span, ok := adr.DispositionSpan(line); ok && strings.HasPrefix(span.Inner, "deferred:") && len(span.Inner) > len("deferred:") {
				counts[id]++
			}
		}
		for _, line := range secs["Follow-ups"] {
			if item, ok := strings.CutPrefix(strip(line), "- [ ]"); ok {
				switch strings.ToLower(strip(item)) {
				case "", "none", "none.", "_none._", "(empty at authoring)":
				default:
					counts[id]++
				}
			}
		}
	}
	return counts, nil
}

func receiptCount(lines []string, id string) int {
	n := 0
	for _, line := range lines {
		if receipt.MatchString(line) && slices.Contains(hooks.ReferencesIn(line), id) {
			n++
		}
	}
	return n
}

// A nested ADR owns its entire directory. Flat ADRs share a directory and
// each gets the set of files attributed to it, plus its own source.
func (t *archiveTree) unitFiles(id, source string, known map[string]bool) ([]string, error) {
	dir := filepath.Dir(source)
	flat := dir == t.root
	if !flat || t.units == nil {
		if flat {
			t.units = map[string][]string{}
		}
		var nested []string
		for _, path := range t.paths {
			if !flat && !contained(path, dir) {
				continue
			}
			regular, err := present(path)
			if err != nil {
				return nil, fmt.Errorf("%w, so the decision unit it may belong to cannot be sealed whole", err)
			}
			if !regular {
				continue
			}
			if !flat {
				nested = append(nested, path)
				continue
			}
			if filepath.Base(path) == "README.md" {
				continue
			}
			body, err := archiveRead(path)
			if err != nil {
				return nil, err
			}
			owner := t.attributed(path, body, known)
			if owner != "" {
				t.units[owner] = append(t.units[owner], path)
			}
		}
		if !flat {
			return nested, nil
		}
	}
	files := slices.Clone(t.units[id])
	if !slices.Contains(files, source) {
		files = append(files, source)
	}
	return files, nil
}

func (t *archiveTree) digest(id, source string, known map[string]bool) (string, error) {
	paths, err := t.unitFiles(id, source, known)
	if err != nil {
		return "", err
	}
	// Compare exact path components even on a case-insensitive filesystem.
	slices.SortFunc(paths, func(a, b string) int {
		component := func(s string) string { return strings.ReplaceAll(s, string(filepath.Separator), "\x00") }
		return strings.Compare(component(a), component(b))
	})
	hash := sha256.New()
	for _, path := range paths {
		rel, _ := filepath.Rel(t.root, path)
		raw, err := readBytes(path)
		if err != nil {
			return "", archiveError(path, reason(err))
		}
		if bytes.IndexByte(raw, 0) < 0 {
			raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			raw = bytes.ReplaceAll(raw, []byte("\r"), []byte("\n"))
		}
		hash.Write([]byte(filepath.ToSlash(rel)))
		hash.Write([]byte{0})
		hash.Write(raw)
		hash.Write([]byte{0})
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
