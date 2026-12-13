package gates

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"adrlint/recordfs"
	"adrlint/textx"
)

const (
	debtPrefix = `ADR[-_ ]?`
	debtLeft   = `(?:^|[^\pL\pN])`
	debtRight  = `(?:$|[^\pL\pN])`
)

var (
	// Consume only the left boundary. In ADR-7_ADR-8 the underscore
	// terminates one number and begins the next match.
	receiptNumber    = regexp.MustCompile("(?i)" + debtLeft + debtPrefix + "(" + digit + "+)")
	receiptEnd       = regexp.MustCompile("(?i)^" + debtRight)
	leadingADR       = regexp.MustCompile("(?i)^(ADR-?" + sp + "?" + digit + `+)(?:$|[^\pL\pN_-])`)
	inlineADR        = regexp.MustCompile("(?i)" + wordStart + "(ADR-?(" + digit + "+))" + wordEnd)
	archiveLifecycle = regexp.MustCompile(`(?m)^\*\*Lifecycle:\*\* Frozen historical ADR records` + sp + "*$")
	archivedLink     = regexp.MustCompile(`(?m)^Archived:` + sp + `*\[[^\]\n]*\]\(([^)` + textx.SpaceClass + `]+)\)`)
)

func debtNumber(token string) string {
	digits := strings.TrimLeftFunc(token, func(r rune) bool { return !textx.IsDigit(r) })
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		digits = "0"
	}
	return digits
}

func adrNumber(token string) string {
	return debtPrefix + "0*" + regexp.QuoteMeta(debtNumber(token))
}

func numberPattern(token string) *regexp.Regexp {
	// An underscore, unlike a letter or another digit, can separate an id
	// from its slug. ADR-0070 must never receipt an item sent by ADR-007.
	return regexp.MustCompile("(?i)" + debtLeft + adrNumber(token) + debtRight)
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
	receipts map[string]debtReceipt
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

// A backlog can be named by hundreds of deferrals. Keep only the numbers
// and direct archive links in each file for this scan. Relative links and
// their containment depend on the caller, not just on the file's contents.
type debtReceipt struct {
	numbers map[string]bool
	links   []string
}

func indexDebtReceipt(body string) debtReceipt {
	result := debtReceipt{numbers: map[string]bool{}}
	for _, loc := range receiptNumber.FindAllStringSubmatchIndex(body, -1) {
		if receiptEnd.MatchString(body[loc[1]:]) {
			id := debtNumber(body[loc[2]:loc[3]])
			if !result.numbers[id] {
				result.numbers[strings.Clone(id)] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, link := range archivedLink.FindAllStringSubmatch(body, -1) {
		if !seen[link[1]] {
			seen[link[1]] = true
			result.links = append(result.links, strings.Clone(link[1]))
		}
	}
	return result
}

func (tree debtTree) receipt(path string) (debtReceipt, error) {
	if cached, ok := tree.receipts[path]; ok {
		return cached, nil
	}
	body, err := readText(path)
	if err != nil {
		return debtReceipt{}, err
	}
	entry := indexDebtReceipt(body)
	tree.receipts[path] = entry
	return entry, nil
}

// Resolve symlinks before collapsing "..". Cleaning first can approve a
// different file than the one the operating system would actually open.
func debtRealPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = join(wd, path)
	}
	return filepath.EvalSymlinks(path)
}

func (tree debtTree) receipted(dest destination, source string) (bool, error) {
	if dest.path == "" || !isFile(dest.path) {
		return true, nil
	}
	id := sourceID(source, tree.dir)
	if id == "" || sourceID(dest.path, tree.dir) == id {
		return true, nil
	}
	page, err := tree.receipt(dest.path)
	if err != nil {
		return false, err
	}
	key := debtNumber(id)
	if page.numbers[key] {
		return true, nil
	}
	if len(page.links) == 0 {
		return false, nil
	}
	parent := recordfs.PyParent(recordfs.PathIn{Path: dest.path}).Path
	root := dest.root
	if root == "" {
		root = parent
	}
	root, err = debtRealPath(root)
	if err != nil {
		return false, nil
	}
	// Only direct links inside this repository count. A missing or unreadable
	// archive contributes nothing, unlike a failed read of the destination.
	for _, link := range page.links {
		target, err := debtRealPath(join(parent, link))
		if err != nil || !contained(target, root) {
			continue
		}
		if part, err := tree.receipt(target); err == nil && part.numbers[key] {
			return true, nil
		}
	}
	return false, nil
}
