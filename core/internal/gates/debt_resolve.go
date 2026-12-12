package gates

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"adrlint/recordfs"
	"adrlint/textx"
)

var (
	leadingADR       = regexp.MustCompile("(?i)^(ADR-?" + sp + "?" + digit + `+)(?:$|[^\pL\pN_-])`)
	inlineADR        = regexp.MustCompile("(?i)" + wordStart + "(ADR-?(" + digit + "+))" + wordEnd)
	archiveLifecycle = regexp.MustCompile(`(?m)^\*\*Lifecycle:\*\* Frozen historical ADR records` + sp + "*$")
	archivedLink     = regexp.MustCompile(`(?m)^Archived:` + sp + `*\[[^\]\n]*\]\(([^)` + textx.SpaceClass + `]+)\)`)
)

func adrNumber(token string) string {
	digits := strings.TrimLeftFunc(token, func(r rune) bool { return !textx.IsDigit(r) })
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		digits = "0"
	}
	return `ADR[-_ ]?0*` + regexp.QuoteMeta(digits)
}

func numberPattern(token string) *regexp.Regexp {
	// An underscore, unlike a letter or another digit, can separate an id
	// from its slug. ADR-0070 must never receipt an item sent by ADR-007.
	return regexp.MustCompile(`(?i)(?:^|[^\pL\pN])` + adrNumber(token) + `(?:$|[^\pL\pN])`)
}

func sourceID(path, dir string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	base, err := filepath.Abs(dir)
	if err != nil || !contained(abs, base) {
		return ""
	}
	for {
		if id := inlineADR.FindStringSubmatch(filepath.Base(abs)); id != nil {
			return "ADR-" + id[2]
		}
		if abs == base || abs == filepath.Dir(abs) {
			return ""
		}
		abs = filepath.Dir(abs)
	}
}

func contained(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

// Keep the destination which actually resolved. Receipts and archive
// warnings must inspect that path even when prose surrounds the pointer.
type destination struct {
	path, root, display string
	problem             string
	archived            bool
}

type debtTree struct {
	dir      string
	paths    []string
	gitRoots map[string]string
}

func (tree debtTree) resolveADR(token string) destination {
	pat := numberPattern(token)
	exact := regexp.MustCompile("(?i)^" + adrNumber(token) + "$")
	for _, path := range tree.paths {
		name := filepath.Base(path)
		if (isMarkdown(path) && pat.MatchString(strings.TrimSuffix(name, filepath.Ext(name)))) || (exact.MatchString(name) && isDir(path)) {
			return destination{}
		}
	}
	// Only an explicitly marked sibling archive can explain an id that
	// disappeared from the active tree.
	here := resolved(tree.dir)
	parent := filepath.Dir(here)
	siblings, _ := os.ReadDir(parent)
	for _, sibling := range siblings {
		dir := join(parent, sibling.Name())
		if !isDir(dir) || resolved(dir) == here {
			continue
		}
		body, err := readText(join(dir, "README.md"))
		if err != nil || !archiveLifecycle.MatchString(body) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if isMarkdown(name) && pat.MatchString(name[:len(name)-3]) && isFile(join(dir, name)) {
				original := recordfs.PyParent(recordfs.PathIn{Path: tree.dir}).Path
				return destination{display: filepath.ToSlash(join(original, sibling.Name())) + " (" + token + ")", archived: true}
			}
		}
	}
	return destination{problem: "adr"}
}

func (tree debtTree) resolve(pointer, md string) destination {
	p := strings.Trim(strip(pointer), tick)
	if p == "" {
		return destination{problem: "empty"}
	}
	if strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "http://") {
		return destination{}
	}
	if m := leadingADR.FindStringSubmatch(p); m != nil {
		return tree.resolveADR(m[1])
	}
	var tokens []string
	for _, word := range strings.FieldsFunc(p, textx.IsSpace) {
		if strings.ContainsAny(word, "/\\") || strings.HasSuffix(word, ".md") {
			tokens = append(tokens, slash(strings.Trim(word, "`,.;:")))
		}
	}
	if len(tokens) == 0 {
		if m := inlineADR.FindStringSubmatch(p); m != nil {
			return tree.resolveADR(m[1])
		}
		return destination{}
	}
	parent := recordfs.PyParent(recordfs.PathIn{Path: md}).Path
	roots := []string{parent, tree.dir}
	root, ok := tree.gitRoots[parent]
	if !ok {
		root = gitRoot(parent)
		tree.gitRoots[parent] = root
	}
	base := tree.dir
	if root != "" {
		roots = append(roots, root)
		base = root
	}
	for _, tok := range tokens {
		for _, r := range roots {
			path := join(r, tok)
			if !exists(path) {
				continue
			}
			from, _ := filepath.Abs(base)
			to, _ := filepath.Abs(path)
			rel, err := filepath.Rel(from, to)
			if err != nil {
				rel = path
			}
			return destination{path: path, root: root, display: tok, archived: strings.Contains(strings.ToLower(rel), "archive")}
		}
	}
	return destination{problem: "path"}
}

func (dest destination) receipted(source, dir string) (bool, error) {
	if dest.path == "" || !isFile(dest.path) {
		return true, nil
	}
	id := sourceID(source, dir)
	if id == "" || sourceID(dest.path, dir) == id {
		return true, nil
	}
	body, err := readText(dest.path)
	if err != nil {
		return false, err
	}
	pat := numberPattern(id)
	if pat.MatchString(body) {
		return true, nil
	}
	root := dest.root
	if root == "" {
		root = filepath.Dir(dest.path)
	}
	root = resolved(root)
	// An archived section of the backlog still receipts a deferral. Follow
	// only direct Archived: links inside this repository.
	for _, link := range archivedLink.FindAllStringSubmatch(body, -1) {
		target := join(filepath.Dir(dest.path), link[1])
		if contained(resolved(target), root) {
			if part, err := readText(target); err == nil && pat.MatchString(part) {
				return true, nil
			}
		}
	}
	return false, nil
}
