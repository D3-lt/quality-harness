package hooks

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func reportJSON(value *Obj) string {
	raw := stringify(value)
	var b bytes.Buffer
	if err := json.Indent(&b, []byte(raw), "", "  "); err != nil {
		return raw
	}
	return b.String()
}

func reportRoot(args []string, fallback string) string {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "--") {
			return arg
		}
	}
	return fallback
}

func reportUsage(args []string, usage string) bool {
	if !slices.Contains(args, "--help") && !slices.Contains(args, "-h") {
		return false
	}
	fmt.Println(usage)
	return true
}

type ledgerSkill struct {
	name            string
	calls, sessions int
}

type ledgerCounts struct {
	sessions      int
	skills        []*ledgerSkill
	skips, checks *Obj
	unproven      []string
}

// A missing ledger is empty. A torn ledger has no trustworthy aggregate,
// even when its final bytes happen to form a complete JSON object.
func readReportLedger(file string) Log {
	b, err := os.ReadFile(file)
	if err != nil {
		return Log{Complete: ledgerAbsent(file, err)}
	}
	lines := strings.Split(string(b), "\n")
	log := Log{Complete: jsTrim(lines[len(lines)-1]) == ""}
	for _, line := range lines[:len(lines)-1] {
		if jsTrim(line) == "" {
			continue
		}
		row, err := parseJSON(line)
		if err != nil {
			log.Complete = false
			continue
		}
		log.E = append(log.E, row)
	}
	return log
}

func ledgerReport(root string) ledgerCounts {
	var report ledgerCounts
	dir := stateDir(root)
	sessions := filepath.Join(dir, "sessions")
	files, err := os.ReadDir(sessions)
	if err != nil && !ledgerAbsent(sessions, err) {
		report.unproven = append(report.unproven, "sessions/")
	}
	skills := map[string]*ledgerSkill{}
	for _, file := range files {
		session, ok := strings.CutSuffix(file.Name(), ".jsonl")
		if !ok {
			continue
		}
		report.sessions++
		events := readEvents(root, session)
		if !events.Complete {
			report.unproven = append(report.unproven, "sessions/"+file.Name())
		}
		seen := map[string]bool{}
		for _, e := range events.E {
			name, isName := get(e, "skill").(string)
			if !isName || !strict(get(e, "event"), "skill.invoked") {
				continue
			}
			item := skills[name]
			if item == nil {
				item = &ledgerSkill{name: name}
				skills[name] = item
				report.skills = append(report.skills, item)
			}
			item.calls++
			if !seen[name] {
				seen[name] = true
				item.sessions++
			}
		}
	}
	slices.SortStableFunc(report.skills, func(a, b *ledgerSkill) int {
		if a.calls != b.calls {
			return cmp.Compare(b.calls, a.calls)
		}
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
	skips := readReportLedger(filepath.Join(dir, "skips.jsonl"))
	if !skips.Complete {
		report.unproven = append(report.unproven, "skips.jsonl")
	} else {
		saved := 0.0
		for _, row := range skips.E {
			if ms, ok := get(row, "savedMs").(float64); ok {
				saved += ms
			}
		}
		report.skips = O("count", len(skips.E), "savedMsEstimate", saved)
	}
	checks := readReportLedger(filepath.Join(dir, "checks.jsonl"))
	if !checks.Complete {
		report.unproven = append(report.unproven, "checks.jsonl")
	} else {
		verdicts, count, total := O(), 0, 0.0
		for _, row := range checks.E {
			// Carries and retractions change what is reusable without running a check.
			if !nullish(get(row, "retracts")) || !nullish(get(row, "reusedFrom")) {
				continue
			}
			count++
			verdict := "unknown"
			if v := get(row, "verdict"); !nullish(v) {
				verdict = jsString(v)
			}
			n, _ := verdicts.Get(verdict).(int)
			verdicts.Set(verdict, n+1)
			if ms := checkMillis(row); !math.IsNaN(ms) && ms >= 0 {
				total += ms
			}
		}
		report.checks = O("count", count, "byVerdict", verdicts, "totalMs", total)
	}
	return report
}

func (r ledgerCounts) look() string {
	if len(r.unproven) > 0 {
		return "PARTIAL"
	}
	return "ok"
}

func (r ledgerCounts) json() string {
	var skills []any
	for _, s := range r.skills {
		skills = append(skills, O("skill", s.name, "calls", s.calls, "sessions", s.sessions))
	}
	var skips, checks any
	if r.skips != nil {
		skips = r.skips
	}
	if r.checks != nil {
		checks = r.checks
	}
	return reportJSON(O("look", r.look(), "sessionsRead", r.sessions, "skills", skills, "skips", skips, "checks", checks, "unproven", r.unproven))
}

func (r ledgerCounts) render() string {
	lines := []string{fmt.Sprintf("quality-harness ledger report · look %s · %d session log(s) read", r.look(), r.sessions), "", "SKILLS INVOKED (this plugin's, from the session logs)"}
	if len(r.skills) == 0 {
		lines = append(lines, "  none recorded")
	}
	for _, s := range r.skills {
		padding := strings.Repeat(" ", max(0, 36-utf16Len(s.name)))
		lines = append(lines, fmt.Sprintf("  %s%s %d call(s) in %d session(s)", s.name, padding, s.calls, s.sessions))
	}
	lines = append(lines, "")
	if r.skips == nil {
		lines = append(lines, "same-tree skips  UNPROVEN — skips.jsonl could not be read whole")
	} else {
		lines = append(lines, fmt.Sprintf("same-tree skips  %d, saving about %.1f s (an estimate: each reused pass's own duration)", r.skips.Get("count"), r.skips.Get("savedMsEstimate").(float64)/1000))
	}
	if r.checks == nil {
		lines = append(lines, "checks run       UNPROVEN — checks.jsonl could not be read whole")
	} else {
		by := r.checks.Get("byVerdict").(*Obj)
		var counts []string
		for _, key := range by.Keys() {
			counts = append(counts, fmt.Sprintf("%s %d", key, by.Get(key)))
		}
		if len(counts) == 0 {
			counts = append(counts, "none")
		}
		lines = append(lines, fmt.Sprintf("checks run       %d (%s), %.1f s in all", r.checks.Get("count"), strings.Join(counts, ", "), r.checks.Get("totalMs").(float64)/1000))
	}
	if len(r.unproven) > 0 {
		lines = append(lines, "", "UNPROVEN — not read whole: "+strings.Join(r.unproven, ", ")+". What they hold is not counted, and is not none.")
	}
	return strings.Join(lines, "\n")
}

// RunLedgerReportCLI counts the checkout's skill calls, checks and skips.
func RunLedgerReportCLI(args []string) int {
	if reportUsage(args, "Usage: ledger-report [--json] [<checkout>]\nRead this checkout's quality-harness ledgers and report counts. Always exits 0.") {
		return 0
	}
	report := ledgerReport(resolvePath(reportRoot(args, ".")))
	if slices.Contains(args, "--json") {
		fmt.Println(report.json())
	} else {
		fmt.Println(report.render())
	}
	return 0
}
