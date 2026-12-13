package gates

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"adrlint/grammar/rows"
	"github.com/D3-lt/quality-harness/core/hooks"
)

type retirement struct {
	findings
	active, archive          *archiveTree
	linked, known, governing map[string]bool
	unique, replacements     map[string]string
	counts                   map[string]int
}

var (
	lifecycleMarker = regexp.MustCompile(`(?m)^\*\*Lifecycle:\*\* Frozen historical ADR records$`)
	activeCorpus    = regexp.MustCompile(`(?m)^\*\*Active corpus:\*\*` + sp + "*(.+?)" + sp + "*$")
	mdLink          = regexp.MustCompile(`\[[^]]+\]\(([^)]+)\)`)
	url             = regexp.MustCompile(`(?i)^[a-z]+://`)
	retiredDate     = regexp.MustCompile("^" + digit + "{4}-" + digit + "{2}-" + digit + "{2}$")
)

func (r *retirement) activeLinks(adopt bool) error {
	readme := join(r.active.root, "README.md")
	ok, err := present(readme)
	if err != nil {
		return err
	}
	if !ok {
		if adopt {
			r.fail("active corpus needs README.md as the governing decision catalog")
		} else {
			r.fail("active corpus needs README.md as its governing decision catalog")
		}
		return nil
	}
	body, err := archiveRead(readme)
	if err != nil {
		return err
	}
	for _, link := range mdLink.FindAllStringSubmatch(body, -1) {
		raw, _, _ := strings.Cut(link[1], "#")
		raw = strip(raw)
		if raw == "" || url.MatchString(raw) {
			continue
		}
		target := resolved(join(r.active.root, raw))
		ok, err := present(target)
		if err != nil {
			return err
		}
		if ok {
			r.linked[target] = true
		} else {
			r.fail("active catalog has a broken link: " + raw)
		}
	}
	return nil
}

func oneFile(paths []string) string {
	var names []string
	first := resolved(paths[0])
	for _, p := range paths {
		if resolved(p) != first {
			return ""
		}
		names = append(names, archiveShown(p))
	}
	return " (" + strings.Join(names, ", ") + " are one file on disk)"
}

func (r *retirement) index(adopt bool) {
	first, second := r.archive, r.active
	if adopt {
		first, second = r.active, r.archive
	}
	for _, tree := range []*archiveTree{first, second} {
		for _, path := range tree.unidentified {
			rel, err := filepath.Rel(filepath.Dir(first.root), path)
			if err != nil || !filepath.IsLocal(rel) {
				rel = archiveShown(path)
			}
			r.advise(filepath.ToSlash(rel) + ": is recognised as a record but carries no ADR number and no dated name, so it is not counted")
		}
		for id := range tree.records {
			r.known[id] = true
		}
	}
	for _, id := range keys(r.known) {
		paths := append(r.active.records[id], r.archive.records[id]...)
		if len(paths) != 1 {
			r.fail(fmt.Sprintf("%s exists %d times across active/archive roots%s", id, len(paths), oneFile(paths)))
		} else {
			r.unique[id] = paths[0]
		}
	}
}

func statusKind(status string) string { return rows.StatusKind(rows.WordIn{Value: status}).Kind }

func (r *retirement) backlog() (string, error) {
	path := join(r.active.root, "BACKLOG.md")
	ok, err := present(path)
	if err != nil {
		return "", err
	}
	if !ok {
		path = join(filepath.Dir(r.active.root), "BACKLOG.md")
	}
	return path, nil
}

func (r *retirement) migration() error {
	r.index(true)
	if err := r.activeLinks(true); err != nil {
		return err
	}
	for _, id := range r.archive.order {
		paths := r.archive.records[id]
		if len(paths) != 1 {
			continue
		}
		status := r.archive.status[paths[0]]
		switch statusKind(status) {
		case "":
			if status == "" {
				status = "missing"
			}
			r.fail(id + ": cannot classify legacy status '" + status + "'")
		case "governing":
			r.governing[id] = true
			if !r.linked[resolved(paths[0])] {
				r.fail("accepted archived " + id + " has no exact active-catalog link")
			}
		}
	}
	var err error
	r.counts, err = r.archive.obligations(r.known)
	if err != nil {
		return err
	}
	backlog, err := r.backlog()
	if err != nil {
		return err
	}
	ok, err := present(backlog)
	if err != nil {
		return err
	}
	var lines []string
	if ok {
		text, err := archiveRead(backlog)
		if err != nil {
			return err
		}
		lines = sections(text)["Follow-ups"]
	}
	for _, id := range keys(r.counts) {
		if n := receiptCount(lines, id); n < r.counts[id] {
			r.fail(fmt.Sprintf("%s: %d archived obligation(s), %d active BACKLOG receipt(s)", id, r.counts[id], n))
		}
	}
	return nil
}

func migrationRoot(path string) string {
	cwd, err := os.Getwd()
	if err == nil {
		if rel, err := filepath.Rel(resolved(cwd), path); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(path)
}

func (g gate) adoptionReport(r *retirement) int {
	label, code := "PASS", 0
	if len(r.failures) > 0 {
		label, code = "MIGRATION-REQUIRED", 1
	}
	total := 0
	for _, n := range r.counts {
		total += n
	}
	fmt.Fprintf(g.out, "[%s] %s + %s · %d active · %d archived · %d accepted archived · %d obligation(s) · %s\n", label, migrationRoot(r.active.root), migrationRoot(r.archive.root), len(r.active.records), len(r.archive.records), len(r.governing), total, g.identity())
	for _, issue := range r.failures[:min(100, len(r.failures))] {
		fmt.Fprintln(g.out, "  "+issue)
	}
	if len(r.failures) > 100 {
		fmt.Fprintf(g.out, "  ... %d more migration issue(s) omitted\n", len(r.failures)-100)
	}
	for _, note := range r.advice {
		fmt.Fprintln(g.out, "  advice: "+note)
	}
	return code
}

type catalogRow struct{ link, effect, retired, reason, obligations, digest string }

func linkedPath(cell string) string {
	if m := mdLink.FindStringSubmatch(cell); m != nil {
		path, _, _ := strings.Cut(m[1], "#")
		return path
	}
	return ""
}

func (r *retirement) catalogRows(text string) map[string]catalogRow {
	catalog := map[string]catalogRow{}
	for _, line := range sections(text)["Retired Records"] {
		if !strings.HasPrefix(strip(line), "|") {
			continue
		}
		cells := strings.Split(strings.Trim(strip(line), "|"), "|")
		for i := range cells {
			cells[i] = strip(cells[i])
		}
		if cells[0] == "ADR" || (cells[0] != "" && strings.Trim(cells[0], "-") == "") {
			continue
		}
		if len(cells) != 7 {
			r.advise("archive catalog row needs 7 cells: " + clipped(line, 100))
			continue
		}
		link := linkedPath(cells[0])
		id := firstNumber(cells[0], false)
		if id == "" && link != "" {
			name := slash(link)
			id = hooks.RecordID(name[strings.LastIndexByte(name, '/')+1:], "")
		}
		if id == "" {
			r.fail("archive catalog row has no ADR id or record stem: " + clipped(line, 100))
			continue
		}
		if _, exists := catalog[id]; exists {
			r.fail("archive catalog lists " + id + " more than once")
			continue
		}
		catalog[id] = catalogRow{link: link, effect: cells[2], retired: cells[3], reason: cells[4], obligations: cells[5], digest: strings.ToLower(cells[6])}
	}
	return catalog
}

func (r *retirement) checkReceipt(id, cell string) error {
	count := r.counts[id]
	if count == 0 {
		if !strings.EqualFold(cell, "none") {
			r.fail(id + ": no detected obligations, catalog must say 'none'")
		}
		return nil
	}
	if strings.HasPrefix(strings.ToLower(cell), "disposed:") && strip(cell[len("disposed:"):]) != "" {
		return nil
	}
	pointer := linkedPath(cell)
	if m := codeSpans.FindStringSubmatch(cell); m != nil {
		pointer = m[1]
	}
	backlog, err := r.backlog()
	if err != nil {
		return err
	}
	backlog = resolved(backlog)
	valid := pointer != "" && resolved(join(r.archive.root, pointer)) == backlog
	if valid {
		valid, err = present(backlog)
		if err != nil {
			return err
		}
	}
	if !valid {
		r.fail(fmt.Sprintf("%s: %d obligation(s) need an active backlog receipt or disposition", id, count))
		return nil
	}
	text, err := archiveRead(backlog)
	if err != nil {
		return err
	}
	if n := receiptCount(sections(text)["Follow-ups"], id); n < count {
		r.fail(fmt.Sprintf("%s: archive has %d obligation(s), active receipt has %d", id, count, n))
	}
	return nil
}

func (r *retirement) checkRow(id string, row catalogRow, source string) error {
	if row.link == "" || resolved(join(r.archive.root, row.link)) != resolved(source) {
		r.fail(id + ": catalog link does not resolve to " + filepath.Base(source))
	}
	effect := strings.ToLower(row.effect)
	switch {
	case effect == "governing":
		if statusKind(r.archive.status[source]) == "governing" {
			r.governing[id] = true
		} else {
			r.fail(id + ": archived governing decision is not Accepted")
		}
	case strings.HasPrefix(effect, "superseded by "):
		if target := hooks.FirstReference(row.effect[len("superseded by "):]); target != "" {
			r.replacements[id] = target
		} else {
			r.fail(id + ": bad Decision effect '" + row.effect + "'")
		}
	case effect != "withdrawn":
		r.fail(id + ": bad Decision effect '" + row.effect + "'")
	}
	if !retiredDate.MatchString(row.retired) {
		r.advise(id + ": Retired must be YYYY-MM-DD")
	}
	if row.reason == "" || strings.HasPrefix(row.reason, "<") {
		r.fail(id + ": retirement Reason is empty or a placeholder")
	}
	digest, err := r.archive.digest(id, source, r.known)
	if err != nil {
		return err
	}
	if row.digest != digest {
		r.fail(id + ": SHA-256 does not match the frozen decision unit")
	}
	return r.checkReceipt(id, row.obligations)
}

func (r *retirement) verify(text string) error {
	if err := r.activeLinks(false); err != nil {
		return err
	}
	r.index(false)
	catalog := r.catalogRows(text)
	for _, id := range keys(r.archive.records) {
		if _, ok := catalog[id]; !ok {
			r.fail("archive catalog is missing " + id)
		}
	}
	for _, id := range keys(catalog) {
		if len(r.archive.records[id]) == 0 {
			r.fail("archive catalog lists " + id + ", but no archived ADR file exists")
		}
	}
	var err error
	r.counts, err = r.archive.obligations(r.known)
	if err != nil {
		return err
	}
	for _, id := range keys(r.counts) {
		if _, ok := catalog[id]; !ok {
			r.fail(fmt.Sprintf("%s: %d archived obligation(s) belong to no record the archive catalog lists, so no receipt was checked", id, r.counts[id]))
		}
	}
	for _, id := range keys(catalog) {
		if paths := r.archive.records[id]; len(paths) == 1 {
			if err := r.checkRow(id, catalog[id], paths[0]); err != nil {
				return err
			}
		}
	}
	for id, paths := range r.active.records {
		if len(paths) == 1 && statusKind(r.active.status[paths[0]]) == "governing" {
			r.governing[id] = true
		}
	}
	for _, id := range keys(r.governing) {
		if p := r.unique[id]; p != "" && !r.linked[resolved(p)] {
			r.fail("active catalog does not link the exact governing record " + id)
		}
	}
	for _, id := range keys(r.replacements) {
		target := r.replacements[id]
		source := r.unique[target]
		switch {
		case source == "":
			r.fail(id + ": replacement " + target + " does not exist exactly once")
		case !r.governing[target]:
			r.fail(id + ": replacement " + target + " is not an accepted governing decision")
		case !r.linked[resolved(source)]:
			r.fail(id + ": replacement " + target + " is not discoverable in the active catalog")
		}
	}
	return nil
}

func (g gate) retire(args []string) int {
	adopt := len(args) == 3
	r := retirement{linked: map[string]bool{}, known: map[string]bool{}, governing: map[string]bool{}, unique: map[string]string{}, replacements: map[string]string{}}
	var active, archive, readme, text string
	unrun := func(err error) int {
		fmt.Fprintln(g.stderr, "[adr-retire-check] could not run:", err)
		return g.exit(2, ciCouldNotRun)
	}
	fail := func(message string) int {
		if g.ci {
			return unrun(errors.New(message))
		}
		fmt.Fprintf(g.out, "[FAIL] %s · %s\n", message, g.identity())
		return 1
	}
	if adopt {
		active, archive = resolved(args[1]), resolved(args[2])
		if !isDir(active) || !isDir(archive) {
			return fail("--adopt needs existing active and archive directories")
		}
	} else {
		readme = resolved(args[0])
		if isDir(readme) {
			return fail("adr-retire-check expected the archive's README FILE, and was given a directory: " + shown(args[0]) + " — pass " + shown(join(args[0], "README.md")))
		}
		ok, err := present(readme)
		if err != nil {
			return unrun(err)
		}
		if !ok {
			return fail("archive README not found: " + shown(readme))
		}
		text, err = readText(readme)
		if err != nil {
			return g.cannotRun(args[0], err)
		}
		if !lifecycleMarker.MatchString(text) {
			r.advise("archive README lacks the opt-in lifecycle marker")
		}
		archive = filepath.Dir(readme)
		if m := activeCorpus.FindStringSubmatch(text); m != nil {
			active = resolved(join(archive, strings.Trim(m[1], "` ")))
		}
	}
	switch {
	case active == "" || !isDir(active):
		r.fail("**Active corpus:** must resolve to an existing directory")
	case contained(active, archive) || contained(archive, active):
		if adopt {
			r.fail("active and archive roots overlap; recursive gates will still scan history")
		} else {
			r.fail("active and archive roots must be disjoint sibling trees")
		}
	case filepath.Dir(active) != filepath.Dir(archive):
		r.fail("active and archive roots must be sibling directories")
	}
	// The catalog is untrusted. Never walk its active path until the sibling
	// and disjointness checks pass. --adopt takes both roots from the caller.
	if !adopt && len(r.failures) > 0 {
		return g.report(shown(readme)+" · active corpus rejected before traversal", findings{failures: r.failures})
	}
	var err error
	if adopt {
		r.active, err = g.loadArchiveTree(active)
		if err == nil {
			r.archive, err = g.loadArchiveTree(archive)
		}
		if err == nil {
			err = r.migration()
		}
		if err != nil {
			return unrun(err)
		}
		return g.adoptionReport(&r)
	}
	r.archive, err = g.loadArchiveTree(archive)
	if err == nil {
		r.active, err = g.loadArchiveTree(active)
	}
	if err == nil {
		err = r.verify(text)
	}
	if err != nil {
		return unrun(err)
	}
	return g.report(fmt.Sprintf("%s · %d active · %d archived · %d governing", shown(readme), len(r.active.records), len(r.archive.records), len(r.governing)), r.findings)
}
