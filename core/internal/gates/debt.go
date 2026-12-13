package gates

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"adrlint/checks/adr"
	checksio "adrlint/checks/io"
	"adrlint/textx"

	"github.com/D3-lt/quality-harness/core/hooks"
)

var (
	externalTag       = regexp.MustCompile("^external" + wordEnd)
	deferredTag       = regexp.MustCompile("^deferred" + wordEnd)
	malformedDeferral = regexp.MustCompile(`\(deferred` + wordEnd)
	noFollowUps       = regexp.MustCompile(`(?i)^\(?` + sp + `*none(?:[^)\pL\pN_][^)]*)?\)?\.?$`)
	blocked           = regexp.MustCompile(`(?m)^\*\*Blocked-on:\*\*` + sp + "*(.+?)" + sp + "*$")
	awaiting          = regexp.MustCompile(`(?m)^\*\*Awaiting-decision:\*\*` + sp + "*(.+?)" + sp + "*$")
	logged            = regexp.MustCompile("(?m)^- (" + digit + "{4}-" + digit + "{2}-" + digit + "{2}) · ")
)

func isMarkdown(path string) bool { return strings.HasSuffix(strings.ToLower(path), ".md") }

type debtItem struct {
	path, rel     string
	pointer, text string
	detail        string // destination, external owner, last log date or failure kind
}

type debtReport struct {
	deferred, followups, broken, unreceipted, unswept, external, undecided, waiting []debtItem
}

func (r *debtReport) document(tree debtTree, path, body string) (string, error) {
	rel, _ := filepath.Rel(tree.dir, path)
	item := func(pointer, text, detail string) debtItem {
		return debtItem{path: path, rel: rel, pointer: pointer, text: text, detail: detail}
	}
	record := func(pointer, text string) (string, error) {
		dest := tree.resolve(pointer, path)
		row := item(strip(pointer), text, "")
		r.deferred = append(r.deferred, row)
		if dest.problem != "" {
			row.detail = dest.problem
			r.broken = append(r.broken, row)
		}
		received, err := tree.receipted(dest, path)
		if err != nil {
			return dest.path, err
		}
		row.detail = dest.display
		if !received {
			r.unreceipted = append(r.unreceipted, row)
		}
		if dest.archived {
			r.unswept = append(r.unswept, row)
		}
		return "", nil
	}
	if filepath.Base(path) == "architecture.md" {
		for _, line := range splitlines(body) {
			span, ok := adr.DispositionSpan(line)
			if pointer, deferred := strings.CutPrefix(span.Inner, "deferred:"); ok && deferred {
				if p, err := record(pointer, clipped(strip(line), 70)); err != nil {
					return p, err
				}
			}
		}
		return "", nil
	}
	secs := sections(body)
	for _, line := range adr.ScopeBullets(secs["Out of Scope"]) {
		span, ok := adr.DispositionSpan(line)
		if ok && adr.ClosesTheLine(line, span.End) {
			text := strip(textx.Slice(line, 2, span.Start))
			if after, external := strings.CutPrefix(span.Inner, "external:"); external {
				where, pointer, _ := strings.Cut(after, ":")
				if strip(where) != "" && strip(pointer) != "" {
					r.external = append(r.external, item(strip(pointer), text, strip(where)))
					continue
				}
			}
			if pointer, deferred := strings.CutPrefix(span.Inner, "deferred:"); deferred {
				if p, err := record(pointer, text); err != nil {
					return p, err
				}
				continue
			}
		}
		excerpt := textx.Slice(line, 2, 72)
		switch {
		case externalTag.MatchString(span.Inner):
			r.broken = append(r.broken, item(strip(span.Inner), strip(excerpt), "external-no-owner"))
		case deferredTag.MatchString(span.Inner):
			r.broken = append(r.broken, item(span.Inner, excerpt, "trailing-prose"))
		case malformedDeferral.MatchString(line):
			r.broken = append(r.broken, item("", excerpt, "malformed"))
		}
	}
	for _, line := range secs["Follow-ups"] {
		if tail, ok := strings.CutPrefix(strip(line), "- [ ]"); ok && !noFollowUps.MatchString(strip(tail)) {
			r.followups = append(r.followups, item("", strip(tail), ""))
		}
	}
	if m := blocked.FindStringSubmatch(body); m != nil {
		seen := ""
		for _, heading := range []string{"Verification Log", "Mutation Log"} {
			for _, stamp := range logged.FindAllStringSubmatch(strings.Join(secs[heading], "\n"), -1) {
				seen = max(seen, stamp[1])
			}
		}
		r.waiting = append(r.waiting, item("", strip(m[1]), seen))
	}
	if m := awaiting.FindStringSubmatch(body); m != nil {
		r.undecided = append(r.undecided, item("", strip(m[1]), ""))
	}
	return "", nil
}

func (r *debtReport) summary() string {
	distinct := map[[2]string]bool{}
	for _, d := range r.deferred {
		distinct[[2]string{d.pointer, d.text}] = true
	}
	label := fmt.Sprintf("%d deferred", len(r.deferred))
	if len(distinct) != len(r.deferred) {
		label += fmt.Sprintf(" rows (%d distinct)", len(distinct))
	}
	label += fmt.Sprintf(" · %d open follow-ups", len(r.followups))
	if len(r.external) > 0 {
		label += fmt.Sprintf(" · %d external", len(r.external))
	}
	if len(r.undecided) > 0 {
		label += fmt.Sprintf(" · %d awaiting a decision", len(r.undecided))
	}
	return label + fmt.Sprintf(" · %d broken pointers · %d unreceipted · %d into an archive · %d waiting", len(r.broken), len(r.unreceipted), len(r.unswept), len(r.waiting))
}

func waitingText(d debtItem, today time.Time) string {
	date, err := time.Parse(time.DateOnly, d.detail)
	if err != nil || date.Year() < 1 {
		return "waiting → " + d.text + " -- how long is unknown: this task's Verification Log carries no dated entry, so nothing here has looked at it."
	}
	// Use dates, not elapsed local hours across a daylight saving transition.
	year, month, day := today.Date()
	age := (time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Unix() - date.Unix()) / 86400
	result := fmt.Sprintf("waiting %dd → %s", age, d.text)
	if age >= 30 {
		result += " -- still waiting; has the event perhaps already happened? Check it, then finish the task or say what changed."
	}
	return result
}

func (g gate) printDebt(r *debtReport) int {
	fmt.Fprintf(g.out, "[DEBT] %s · %s\n", r.summary(), g.identity())
	group := func(items []debtItem, line func(debtItem) string) {
		current := ""
		for _, d := range items {
			if current != d.rel {
				fmt.Fprintln(g.out, "  "+d.path+":")
				current = d.rel
			}
			fmt.Fprintln(g.out, "    "+line(d))
		}
	}
	today := time.Now()
	group(r.waiting, func(d debtItem) string { return waitingText(d, today) })
	group(r.deferred, func(d debtItem) string { return "deferred → " + d.pointer + ": " + d.text })
	group(r.followups, func(d debtItem) string { return "open follow-up: " + d.text })
	for _, d := range r.unreceipted {
		fmt.Fprintf(g.out, "  UNRECEIPTED %s → %s: %s\n", d.path, d.detail, d.text)
	}
	if len(r.unreceipted) > 0 {
		fmt.Fprintln(g.out, "  (the destination file exists and never names the source ADR — the punt was pointed somewhere, not filed there)")
	}
	for _, d := range r.unswept {
		fmt.Fprintf(g.out, "  UNSWEPT %s → %s: %s\n", d.path, d.detail, d.text)
	}
	if len(r.unswept) > 0 {
		fmt.Fprintln(g.out, "  (the destination is inside an archive, which every sweep deliberately skips — the item can never resurface, and writing it there would not help. Point it at a backlog the sweep covers; the archived ADR stays the decision record.)")
	}
	group(r.undecided, func(d debtItem) string { return "awaiting a decision → " + d.text })
	if len(r.undecided) > 0 {
		fmt.Fprintln(g.out, "    (nobody is notified when a choice continues not to be made; this is the notification)")
	}
	group(r.external, func(d debtItem) string { return "external → " + d.detail + ": " + d.pointer + " — " + d.text })
	if len(r.external) > 0 {
		fmt.Fprintln(g.out, "    (declared as owned by another repository: not resolved here, and not debt this corpus can pay. Printed every run so a wrong declaration stays visible.)")
	}
	for _, d := range r.broken {
		label := "BROKEN"
		if d.detail == "adr" {
			label = "UNRESOLVED"
		}
		fmt.Fprintf(g.out, "  %s [%s] %s: (%s) %s\n", label, d.detail, d.path, checksio.PyRepr(d.pointer), d.text)
		if d.detail == "adr" {
			fmt.Fprintln(g.out, "    (a typo, or a record owned by another repository. This gate reads one tree and cannot tell those apart — fix the id, or declare the target with `(external: <where>: <pointer>)`)")
		}
	}
	if len(r.broken) > 0 {
		return 1
	}
	return 0
}

func (g gate) debt(args []string) int {
	var dirs []string
	for _, arg := range args {
		dir := pyPath(arg)
		if !isDir(dir) {
			fmt.Fprintln(g.out, "not a directory:", shown(dir))
			return g.exit(1, ciCouldNotRun)
		}
		dirs = append(dirs, dir)
	}
	var report debtReport
	scanned := false
	for _, dir := range dirs {
		paths, unlisted := sortedPaths(dir)
		if len(unlisted) > 0 {
			for _, d := range unlisted {
				fmt.Fprintf(g.stderr, "[adr-debt] could not run: %s — this directory could not be listed, so the scan under %s is incomplete\n", shown(filepath.ToSlash(d)), shown(filepath.ToSlash(dir)))
			}
			return g.exit(2, ciCouldNotRun)
		}
		tree := debtTree{dir: dir, gitRoots: map[string]string{}, receipts: map[string]debtReceipt{}}
		var skipped []string
		for _, path := range paths {
			rel, _ := filepath.Rel(dir, path)
			if !hooks.UnderUninterestingDirectory(rel) {
				tree.paths = append(tree.paths, path)
			} else if isMarkdown(path) {
				skipped = append(skipped, shown(filepath.ToSlash(path)))
			}
		}
		if len(skipped) > 0 {
			names := strings.Join(skipped[:min(len(skipped), 3)], ", ")
			if len(skipped) > 3 {
				names += ", ..."
			}
			fmt.Fprintf(g.stderr, "[adr-debt] %d path(s) skipped under fixture or generated directories: %s\n", len(skipped), names)
		}
		for _, path := range tree.paths {
			if !isMarkdown(path) {
				continue
			}
			body, err := readRegular(path)
			if err != nil {
				return g.cannotRun(filepath.ToSlash(path), err)
			}
			if p, err := report.document(tree, path, body); err != nil {
				return g.cannotRun(filepath.ToSlash(p), err)
			}
			scanned = true
		}
	}
	if g.ci && !scanned {
		fmt.Fprintln(g.stderr, "[adr-debt] no eligible Markdown files to scan")
		return int(ciNoWork)
	}
	return g.printDebt(&report)
}
