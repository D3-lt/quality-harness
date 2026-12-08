package checks

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"adrlint/textx"
)

// ReadmeIn is check_readme's input: the README text and the task file stems.
type ReadmeIn struct {
	Text  string   `json:"text"`
	Stems []string `json:"stems"`
}

// CheckReadme is check_readme (adr-lint 6357). Python iterates a set for the
// "lists" finding; Go sorts it (00-index trap).
func CheckReadme(in ReadmeIn) Findings {
	var out Findings
	rows := gfmRows(pySplitlines(in.Text))
	set := map[string]bool{}
	for _, row := range rows {
		for _, t := range wordTIDs(row.line) {
			set[t] = true
		}
	}
	var listed []string
	for t := range set {
		listed = append(listed, t)
	}
	sort.Strings(listed)
	for _, tid := range listed {
		matched := false
		for _, s := range in.Stems {
			matched = matched || idMatches(tid, s)
		}
		if !matched {
			out.Blocking = append(out.Blocking, fmt.Sprintf("README.md: lists '%s' but no task file matches it (task files are the source of truth)", tid))
		}
	}
	lowerText := pyLower(in.Text)
	for _, stem := range in.Stems {
		matched := false
		for _, tid := range listed {
			matched = matched || idMatches(tid, stem)
		}
		if !matched && !strings.Contains(lowerText, pyLower(stem)) {
			out.Advice = append(out.Advice, fmt.Sprintf("README.md: task file '%s.md' not listed in the index", stem))
		}
	}
	if len(in.Stems) > 5 {
		wave := false
		for _, row := range rows {
			for _, c := range row.cells {
				wave = wave || pyLower(c) == "wave"
			}
		}
		if !wave {
			out.Advice = append(out.Advice, fmt.Sprintf("README.md: %d tasks (>5) requires a wave table", len(in.Stems)))
		}
	}
	return out
}

// --- task status vocabulary (adr-lint 2611) ---

var knownTaskStatus = map[string]bool{"done": true, "pending": true, "blocked": true, "partial": true}
var terminalTaskStatuses = []string{"withdrawn", "superseded", "abandoned", "cancelled", "canceled"}

func isTerminal(w string) bool {
	for _, t := range terminalTaskStatuses {
		if t == w {
			return true
		}
	}
	return false
}

var (
	statusWordRe = regexp.MustCompile("^[" + pySpaceClass + "*_`~]*([A-Za-z][A-Za-z-]*)")
	taskStatusRe = regexp.MustCompile(`(?m)^\*{0,2}Status:?\*{0,2}[ \t]*:?[ \t]*(.+)$`)
)

// statusWord is adr-lint status_word (2594): the status a cell claims, lower-cased.
func statusWord(cell string) string {
	m := statusWordRe.FindStringSubmatch(cell)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// terminalTaskStatus is adr-lint terminal_task_status (2512).
func terminalTaskStatus(text string) (string, bool) {
	m := taskStatusRe.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	value := pyLower(strings.Trim(pyStrip(m[1]), "`*"))
	words := pyFields(value)
	first := ""
	if len(words) > 0 {
		first = strings.Trim(strings.Trim(words[0], ".,;:"), "`*")
	}
	if isTerminal(value) || isTerminal(first) {
		return value, true
	}
	return "", false
}

// taskCellID is re.match(r"^\[?(T\d+)\b", cell, re.I): the id a cell leads with.
func taskCellID(cell string) (string, bool) {
	rs := []rune(cell)
	i := 0
	if i < len(rs) && rs[i] == '[' {
		i++
	}
	if i >= len(rs) || (rs[i] != 'T' && rs[i] != 't') {
		return "", false
	}
	j := i + 1
	for j < len(rs) && textx.IsDigit(rs[j]) {
		j++
	}
	if j == i+1 || (j < len(rs) && textx.IsWord(rs[j])) {
		return "", false
	}
	return pyUpper(string(rs[i:j])), true
}

// StatusVocabIn is check_task_status_vocabulary's input.
type StatusVocabIn struct {
	ReadmeText string `json:"readme_text"`
	Tasks      []Task `json:"tasks"`
}

// CheckTaskStatusVocabulary is check_task_status_vocabulary (adr-lint 2611).
func CheckTaskStatusVocabulary(in StatusVocabIn) Findings {
	var out Findings
	if in.ReadmeText == "" {
		return out
	}
	_, infos := orderedTasks(in.Tasks)
	for _, r := range gfmTableScan(pySplitlines(in.ReadmeText), "status", true) {
		if !r.hasFound || r.found < 0 {
			continue
		}
		cells := gfmTableCells(r.line)
		if r.found >= len(cells) {
			continue
		}
		found, ok := "", false
		for _, c := range cells {
			if id, m := taskCellID(c); m {
				found, ok = id, true
				break
			}
		}
		value := pyStrip(cells[r.found])
		if !ok || value == "" || onlyDashSpace(value) {
			continue
		}
		task, inInfos := infos[found]
		word := statusWord(value)
		if knownTaskStatus[word] || !inInfos {
			continue
		}
		seen := "`" + word + "`"
		if word != pyLower(pyStrip(value)) {
			seen = fmt.Sprintf("`%s` (from `%s`)", word, value)
		}
		if isTerminal(word) {
			declared, has := "", false
			if task.HasText {
				declared, has = terminalTaskStatus(task.Text)
			}
			if has && strings.Trim(pyFields(declared)[0], ".,;:") == word {
				continue
			}
			if has {
				out.Advice = append(out.Advice, fmt.Sprintf(
					"README.md: %s has status %s, and its TASK FILE says `%s`. They disagree, and the FILE wins — `adr-next` and `adr-lint` both route from it, and this index routes nothing. Change the row, not the file.",
					found, seen, declared))
				continue
			}
			out.Advice = append(out.Advice, fmt.Sprintf(
				"README.md: %s has status %s, which says the task will not be built. This index routes nothing — put `**Status:** %s` in the TASK FILE and `adr-next` will stop offering it, and `adr-lint` will stop advising on its sections and its fence. ⚠ THIS ROW did not run the `done`-row verification path; checks driven by the task's own Verification Log still ran if it has one, so this is not a statement that nothing was checked.",
				found, seen, word))
			continue
		}
		out.Advice = append(out.Advice, fmt.Sprintf(
			"README.md: %s has status %s, which this reader does not act on — so the checks that run for an evidenced task did NOT run for it, including whether its Verification Log backs what it claims and whether it carries a Mutation Log. That is 'not looked at', not 'nothing found'. Use `done`, `pending` or `blocked`, or say in the task file what the status means. ⚠ A STATUS IN THIS FILE ROUTES NOTHING. If this task's Acceptance is HUMAN-OBSERVED and it waits on an event outside this corpus, `**Blocked-on:** <the event>` in the TASK FILE is what stops `adr-next` offering it. If its Acceptance is a runnable fence, `Blocked-on` is REFUSED there — a task that can run its own acceptance is not waiting — and nothing routes it: leave it `pending` or `partial` and say why in the task.",
			found, seen))
	}
	return out
}

func onlyDashSpace(s string) bool {
	for _, r := range s {
		if r != '-' && r != '—' && r != ' ' {
			return false
		}
	}
	return true
}
