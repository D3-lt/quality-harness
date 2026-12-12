package hooks

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	adrgrammar "adrlint/grammar"
	"adrlint/textx"
)

var (
	trajectoryEntry  = regexp.MustCompile(`^-\s+\d{4}-\d{2}-\d{2}\s+·`)
	trajectoryExit   = regexp.MustCompile(`·\s*exit\s+(\d+)\s*·`)
	trajectoryMutant = regexp.MustCompile(`·\s*mutant\s+(killed|survived|inconclusive)\s*·`)
)

type trajectoryCounts struct {
	tasks, unreadable, unevidenced, evidenced, shown       int
	entries, unjudged, red, killed, survived, inconclusive int
	outcome, unreadableDirs                                []string
}

func (c *trajectoryCounts) readTask(file string) {
	c.tasks++
	text, err := readRegularText(file)
	if err != nil || jsTrim(text) == "" || strings.ContainsRune(text, 0) || len(adrgrammar.ConflictMarkers(adrgrammar.ConflictMarkersIn{Text: text}).Lines) > 0 {
		c.unreadable++
		return
	}
	seenVerification, seenMutation := false, false
	section := ""
	evidenced, shown := false, false
	for _, item := range textx.SplitLines(textx.SplitLinesIn{Text: text}).Lines {
		line := item.Text
		if strings.HasPrefix(line, "## ") {
			section = ""
		}
		switch jsTrim(line) {
		case "## Verification Log":
			if !seenVerification {
				section, seenVerification = "verification", true
			}
		case "## Mutation Log":
			if !seenMutation {
				section, seenMutation = "mutation", true
			}
		}
		if section == "" || !trajectoryEntry.MatchString(line) {
			continue
		}
		if section == "verification" {
			c.entries++
			evidenced = true
			if m := trajectoryExit.FindStringSubmatch(line); m == nil {
				c.unjudged++
			} else if strings.Trim(m[1], "0") != "" {
				c.red++
				shown = true
			}
		} else if m := trajectoryMutant.FindStringSubmatch(line); m != nil {
			evidenced = true
			switch m[1] {
			case "killed":
				c.killed++
				shown = true
			case "survived":
				c.survived++
			case "inconclusive":
				c.inconclusive++
			}
		}
	}
	if !evidenced {
		c.unevidenced++
		return
	}
	c.evidenced++
	if shown {
		c.shown++
	} else {
		c.outcome = append(c.outcome, file)
	}
}

func (c *trajectoryCounts) walk(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.unreadableDirs = append(c.unreadableDirs, dir)
		return
	}
	for _, entry := range entries {
		file := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			c.walk(file)
			continue
		}
		// Do not follow directory links into another corpus or a cycle. A link
		// in place of a task still needs a read or a could-not-read count.
		if entry.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(file); err == nil && info.IsDir() {
				c.unreadableDirs = append(c.unreadableDirs, file)
				continue
			}
		}
		if filepath.Base(dir) == "tasks" && strings.HasSuffix(entry.Name(), ".md") && !strings.EqualFold(entry.Name(), "README.md") {
			c.readTask(file)
		}
	}
}

func (c trajectoryCounts) totals() *Obj {
	var rate any
	if c.evidenced > 0 {
		rate = float64(c.shown) / float64(c.evidenced)
	}
	return O("tasks", c.tasks, "unreadable", c.unreadable, "unevidenced", c.unevidenced, "evidenced", c.evidenced,
		"shownAbleToFail", c.shown, "outcomeOnly", len(c.outcome), "entries", c.entries, "unjudgedEntries", c.unjudged,
		"redEntries", c.red, "killed", c.killed, "survived", c.survived, "inconclusive", c.inconclusive,
		"outcomeOnlyFiles", c.outcome, "rate", rate)
}

func (c trajectoryCounts) render(root string) string {
	var lines []string
	if c.tasks == 0 {
		lines = append(lines, "trajectory-metrics: no task files under "+root+". Nothing to measure, which is not a corpus that measures clean.")
	} else if c.evidenced == 0 {
		lines = append(lines, fmt.Sprintf("trajectory-metrics: %d task file(s) under %s, none carrying evidence. No trajectory to report — not a rate of zero.", c.tasks, root))
	} else {
		percent := math.Round(float64(c.shown) / float64(c.evidenced) * 100)
		lines = append(lines,
			fmt.Sprintf("trajectory-metrics: %d / %d evidenced task(s) show their check COULD have failed here (%.0f%%) — a red run, a killed mutant, or both.", c.shown, c.evidenced, percent),
			fmt.Sprintf("  %d red of %d acceptance entries · %d killed · %d survived · %d inconclusive", c.red, c.entries, c.killed, c.survived, c.inconclusive),
			fmt.Sprintf("  %d evidenced task(s) show OUTCOME ONLY: no entry recorded a non-zero exit and no mutant was killed, so nothing there shows the fence can fail.", len(c.outcome)))
		for _, file := range c.outcome[:min(10, len(c.outcome))] {
			lines = append(lines, "    "+file)
		}
		if len(c.outcome) > 10 {
			lines = append(lines, fmt.Sprintf("    …and %d more", len(c.outcome)-10))
		}
		if c.unevidenced > 0 {
			lines = append(lines, fmt.Sprintf("  %d task(s) carry no evidence at all — outside the ratio: a task that has claimed nothing has no trajectory to judge.", c.unevidenced))
		}
		if c.unreadable > 0 {
			lines = append(lines, fmt.Sprintf("  %d task(s) could not be read — in NEITHER half (ADR-005).", c.unreadable))
		}
		if c.unjudged > 0 {
			lines = append(lines, fmt.Sprintf("  ⚠ %d acceptance entr(ies) are entry-shaped but carry no exit code this could read. They are counted in the entry total and in NEITHER red nor green, so a task holding only those reads as outcome-only without anything having passed.", c.unjudged))
		}
	}
	if len(c.unreadableDirs) > 0 {
		lines = append(lines, fmt.Sprintf("  ⚠ PARTIAL: %d director(ies) under %s could not be read, so what is reported here is a subset of what is there — not the whole of it.", len(c.unreadableDirs), root))
	}
	if c.evidenced > 0 {
		lines = append(lines, "This reads and judges nothing. A task showing outcome only is a place to look, not a defect: the work may predate the rule, or the fence may be honestly hard to fail.")
	}
	return strings.Join(lines, "\n")
}

// RunTrajectoryMetricsCLI measures how many evidenced tasks demonstrated
// failure through a red acceptance command or a killed mutant.
func RunTrajectoryMetricsCLI(args []string) int {
	if reportUsage(args, "Usage: trajectory-metrics [<corpus-dir>] [--json]\nInspect verification and mutation logs under docs/adr or the supplied corpus directory. Always exits 0.") {
		return 0
	}
	root := reportRoot(args, "docs/adr")
	var totals trajectoryCounts
	totals.walk(root)
	slices.Sort(totals.outcome)
	if slices.Contains(args, "--json") {
		fmt.Println(reportJSON(totals.totals().Set("root", root).Set("unreadableDirs", totals.unreadableDirs)))
	} else {
		fmt.Println(totals.render(root))
	}
	return 0
}
