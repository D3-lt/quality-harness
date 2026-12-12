package hooks

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const outsideCorpus = "<outside the corpus>"

func corpusPublicPath(target, base string) string {
	if target == "" {
		return outsideCorpus
	}
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return outsideCorpus
	}
	shown := strings.ReplaceAll(relative, `\`, "/")
	if filepath.IsAbs(relative) || strings.HasPrefix(shown, "/") || driveRelative.MatchString(shown) || shown == ".." || strings.HasPrefix(shown, "../") {
		return outsideCorpus
	}
	return shown
}

type corpusReport struct {
	root, version                string
	records                      int
	recordsKnown, rootUnreadable bool
	dirs                         []string
	totals                       trajectoryCounts
}

var (
	corpusRecordName = regexp.MustCompile(`(?i)^ADR-.*\.md$`)
	corpusArgument   = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

func collectCorpus(root string) corpusReport {
	var r corpusReport
	r.root = corpusPublicPath(resolvePath(root), resolvePath("."))
	if manifest, err := checkReadObject(filepath.Join(pluginRoot(), ".claude-plugin", "plugin.json")); err == nil {
		r.version = strOr(manifest.Get("version"))
	}
	entries, err := os.ReadDir(root)
	if err == nil {
		r.recordsKnown = true
		for _, e := range entries {
			if e.Type().IsRegular() && corpusRecordName.MatchString(e.Name()) {
				r.records++
			}
		}
	}
	r.totals.walk(root)
	for _, dir := range r.totals.unreadableDirs {
		if dir == root {
			r.rootUnreadable = true
		} else {
			r.dirs = append(r.dirs, corpusPublicPath(dir, root))
		}
	}
	slices.Sort(r.totals.outcome)
	for i, file := range r.totals.outcome {
		r.totals.outcome[i] = corpusPublicPath(file, root)
	}
	return r
}

func (r corpusReport) json() string {
	var records, totals any
	if r.recordsKnown {
		records = r.records
	}
	if !r.rootUnreadable {
		totals = r.totals.totals()
	}
	return reportJSON(O("version", reviewOptional(r.version), "records", records, "rootUnreadable", r.rootUnreadable,
		"unreadableDirs", r.dirs, "totals", totals, "root", r.root))
}

func (r corpusReport) render() string {
	title := "quality-harness corpus report"
	if r.version != "" {
		title += " · plugin " + r.version
	}
	records := "records unreadable"
	if r.recordsKnown {
		records = fmt.Sprintf("%d record(s)", r.records)
	}
	t := r.totals
	tasks := "task files UNRUN"
	if !r.rootUnreadable {
		tasks = fmt.Sprintf("%d task file(s)", t.tasks)
	}
	lines := []string{title, "corpus: " + r.root + " · " + records + " · " + tasks, "", "DOES THIS CORPUS PROVE ITS CHECKS CAN FAIL?"}
	if r.rootUnreadable {
		lines = append(lines, "  UNRUN — the corpus directory could not be listed, so nothing was counted.",
			"  This is not a corpus with no tasks; it is one nobody could look inside (ADR-005).")
	} else {
		percent := "n/a"
		if t.evidenced > 0 {
			percent = fmt.Sprintf("%.0f%%", math.Round(float64(t.shown)/float64(t.evidenced)*100))
		}
		lines = append(lines,
			fmt.Sprintf("  evidenced tasks        %d of %d  (a task claiming nothing is outside the ratio)", t.evidenced, t.tasks),
			fmt.Sprintf("  ... shown able to fail %d (%s)  — a red acceptance entry, a killed mutant, or both", t.shown, percent),
			fmt.Sprintf("  ... outcome only       %d  — nothing shows the check could have failed here", len(t.outcome)),
			fmt.Sprintf("  entries %d · red %d · killed %d · survived %d · inconclusive %d", t.entries, t.red, t.killed, t.survived, t.inconclusive))
		if t.unjudged > 0 {
			lines = append(lines, fmt.Sprintf("  ⚠ %d entr(ies) are entry-shaped and carry no exit code this could", t.unjudged),
				"    read. They are in NEITHER red nor green, so a task holding only those reads",
				"    as outcome-only without anything having passed.")
		}
		if t.unreadable > 0 {
			lines = append(lines, fmt.Sprintf("  ⚠ %d task file(s) could not be read — in neither half of the ratio.", t.unreadable))
		}
	}
	if len(r.dirs) > 0 {
		lines = append(lines, fmt.Sprintf("  ⚠ %d directory(ies) could not be listed, or are links this reader does not follow: %s — PARTIAL, not clean.",
			len(r.dirs), strings.Join(r.dirs[:min(3, len(r.dirs))], ", ")))
	}
	arg := r.root
	if !corpusArgument.MatchString(arg) {
		arg = shellQuote(arg)
	}
	lines = append(lines, "", "RECORDED CLAIMS RE-CHECKED LATER — UNRUN.",
		"  Nothing here re-ran anything. Re-checking a claim EXECUTES that task's own",
		"  acceptance command, and this tool will not do that to your checkout. To take",
		"  that measurement yourself:", "", "      adr-verify --sweep "+arg, "",
		"  It reports four disjoint buckets — held, false, superseded, unrunnable — and",
		"  a zero in the false half means something only if the run happened.", "",
		"If you are willing to share these numbers, they are worth more than this project",
		"can produce alone: the mechanism has been exercised on almost one corpus, and",
		"\"the only tool that does X\" is a claim about a set of one until somebody else",
		"reports their buckets.")
	return strings.Join(lines, "\n")
}

// RunCorpusReportCLI reports the trajectory in shareable form, without
// exposing absolute paths or executing any task's acceptance command.
func RunCorpusReportCLI(args []string) int {
	if reportUsage(args, "Usage: corpus-report [<corpus-dir>] [--json]\nReport the corpus's evidence and relative paths. This command never runs a fence.") {
		return 0
	}
	r := collectCorpus(reportRoot(args, "docs/adr"))
	if slices.Contains(args, "--json") {
		fmt.Println(r.json())
	} else {
		fmt.Println(r.render())
	}
	return 0
}
