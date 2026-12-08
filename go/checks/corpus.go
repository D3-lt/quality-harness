package checks

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// ContractIn is check_contract_table's input: the record's name, text and the task stems.
type ContractIn struct {
	Name  string   `json:"name"`
	Text  string   `json:"text"`
	Stems []string `json:"stems"`
}

// CheckContractTable is check_contract_table (adr-lint 2450).
func CheckContractTable(in ContractIn) Findings {
	var out Findings
	for _, row := range gfmDataRows(sectionLines(in.Text, "Inter-task Contracts")) {
		if strings.Contains(row.line, "<") {
			continue
		}
		cells := row.cells
		if len(cells) < 3 || pyLower(cells[0]) == "" || pyLower(cells[0]) == "none" {
			continue
		}
		if len(wordTIDs(cells[1])) == 0 {
			out.Blocking = append(out.Blocking, fmt.Sprintf("%s: Inter-task Contracts row '%s' names no producing T-id — orphaned contract, no task owns it", in.Name, clipped(cells[0], 40)))
		}
		for _, rc := range []struct{ role, cell string }{{"producing", cells[1]}, {"consuming", cells[2]}} {
			for _, tid := range wordTIDs(rc.cell) {
				matched := false
				for _, s := range in.Stems {
					matched = matched || idMatches(tid, s)
				}
				if !matched {
					out.Blocking = append(out.Blocking, fmt.Sprintf("%s: Inter-task Contracts row '%s' names %s task %s but no task file matches it", in.Name, clipped(cells[0], 40), rc.role, tid))
				}
			}
		}
	}
	return out
}

// FileCollisionsIn is check_file_collisions' input.
type FileCollisionsIn struct {
	Tasks []Task `json:"tasks"`
}

// CheckFileCollisions is check_file_collisions (adr-lint 2438). A task's `adds` is
// a Python set, so a path listed twice by one task counts once.
func CheckFileCollisions(in FileCollisionsIn) Findings {
	var out Findings
	order, infos := orderedTasks(in.Tasks)
	owners := map[string][]string{}
	for _, tid := range order {
		seen := map[string]bool{}
		for _, p := range infos[tid].Adds {
			if !seen[p] {
				seen[p] = true
				owners[p] = append(owners[p], tid)
			}
		}
	}
	var paths []string
	for p := range owners {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if tids := owners[p]; len(tids) > 1 {
			sort.Strings(tids)
			out.Blocking = append(out.Blocking, fmt.Sprintf("tasks: `%s` is added by %s — one task must own creation (change: add); the others edit", p, strings.Join(tids, ", ")))
		}
	}
	return out
}

// RecordNumber is one corpus record: its file name and number as Python prints it.
type RecordNumber struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

// DuplicateNumberIn is check_duplicate_number's input. Records is nil when the
// corpus could not be listed (Python: record_files returns None).
type DuplicateNumberIn struct {
	Name    string         `json:"name"`
	Records []RecordNumber `json:"records"`
	Listed  bool           `json:"listed"`
}

// CheckDuplicateNumber is check_duplicate_number (adr-lint 2322); advice only.
func CheckDuplicateNumber(in DuplicateNumberIn) Findings {
	var out Findings
	if !in.Listed {
		return out
	}
	mine, found := "", false
	for _, r := range in.Records {
		if r.Name == in.Name {
			mine, found = r.Number, true
			break
		}
	}
	if !found {
		return out
	}
	var others []string
	for _, r := range in.Records {
		if r.Number == mine && r.Name != in.Name {
			others = append(others, r.Name)
		}
	}
	sort.Strings(others)
	if len(others) > 0 {
		out.Advice = append(out.Advice, fmt.Sprintf("%s: another record in this corpus carries number %s: %s — a dependency or citation naming it cannot say which record it means; renumber one of them", in.Name, mine, strings.Join(others, ", ")))
	}
	return out
}

// --- look-alike names (adr-lint 2347) ---

var asciiIDName = regexp.MustCompile(`^(?:(?:[aA][dD][rR][-_]?)?[0-9]{1,4}|[tT][0-9]+)[-._]`)

// lookalike is _LOOKALIKE: five letters that render as A or T.
func lookalike(r rune) rune {
	switch r {
	case 0x0410, 0x0391:
		return 'A'
	case 0x0430:
		return 'a'
	case 0x0422, 0x03A4:
		return 'T'
	}
	return r
}

// LookalikeIn is check_lookalike_names' input.
type LookalikeIn struct {
	Names []string `json:"names"`
}

// CheckLookalikeNames is check_lookalike_names (adr-lint 2347); advice only.
func CheckLookalikeNames(in LookalikeIn) Findings {
	var out Findings
	for _, name := range in.Names {
		folded := strings.Map(lookalike, nfkcFold(name))
		if folded == name || asciiIDName.MatchString(name) || !asciiIDName.MatchString(folded) {
			continue
		}
		var odd []string
		seen := map[rune]bool{}
		for _, c := range name {
			if c > 0x7f && !seen[c] {
				seen[c] = true
				odd = append(odd, fmt.Sprintf("U+%04X", c))
			}
		}
		out.Advice = append(out.Advice, fmt.Sprintf("%s: its name reads as %s but holds look-alike characters (%s) — a reader comparing it to an id as ASCII sees no match; rename it to %s", name, folded, strings.Join(odd, ", "), folded))
	}
	return out
}
