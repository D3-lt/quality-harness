package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Both corpus queries take a single Git listing. A failed look and an empty
// corpus have different meanings, even if neither yields any records.
func corpusQueryArgs(name string, args []string) (root string, asJSON, ok bool) {
	found := false
	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--"):
			fmt.Fprintf(os.Stderr, "unknown option: %s\nusage: %s [--json] [<root>]\n", terminalText(arg), name)
			return "", false, false
		case !found:
			root, found = arg, true
		}
	}
	return resolvePath(root), asJSON, true
}

// Preserve tabs and line breaks that belong to the report. Paths and titles
// supplied by the corpus are escaped separately where they are displayed.
func terminalText(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r != '\n' && r != '\t' && isInvisible(r) {
			fmt.Fprintf(&b, `\u{%x}`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var corpusEscape = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x00-\x1f\x7f]*(?:\x07|\x1b\\)`)
var corpusBrackets = strings.NewReplacer("«", "‹", "»", "›", "<", "‹", ">", "›")

func quotedCorpusText(text string) string {
	clean := strings.Join(strings.FieldsFunc(corpusEscape.ReplaceAllString(text, ""), func(r rune) bool { return dcJSSpace(r) || isInvisible(r) }), " ")
	if utf16Len(clean) > 160 {
		clean = truncateUTF16([]rune(clean), 159) + "…"
	}
	return "«" + corpusBrackets.Replace(clean) + "»"
}

type corpusPath struct {
	File string `json:"file"`
}

type adrUnread struct {
	File   string  `json:"file"`
	Status *string `json:"status"`
	Reason *string `json:"reason"`
	Why    string  `json:"why"`
}

type adrHolding struct {
	ID          string   `json:"id"`
	File        string   `json:"file"`
	Title       string   `json:"title,omitempty"`
	UnreadTasks []string `json:"unreadTasks,omitempty"`
}

type adrReplaced struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type adrArea struct {
	Path          string        `json:"path"`
	GovernedBy    []adrHolding  `json:"governedBy"`
	Replaced      []adrReplaced `json:"replaced"`
	firstReplaced int
}

type adrContest struct {
	Path    string   `json:"path"`
	Records []string `json:"records"`
}
type adrReplacement struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Target string `json:"target,omitempty"`
	File   string `json:"file,omitempty"`
	Reason string `json:"reason,omitempty"`
}
type adrDuplicate struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
}

type adrState struct {
	Look         string           `json:"look"`
	Read         int              `json:"read"`
	Governing    int              `json:"governing"`
	Touched      int              `json:"touchedPaths"`
	Unread       []adrUnread      `json:"unread"`
	NotRead      []corpusPath     `json:"notRead"`
	Areas        []adrArea        `json:"areas"`
	Contested    []adrContest     `json:"contested"`
	Orphans      []adrHolding     `json:"governingNothing"`
	UnknownScope []adrHolding     `json:"governsUnproven"`
	Unmatched    []string         `json:"governsUnmatched"`
	Dangling     []adrReplacement `json:"danglingSupersession"`
	ByUnread     []adrReplacement `json:"supersededByUnreadable"`
	DuplicateIDs []adrDuplicate   `json:"duplicateIds"`
	widest       []*dcRecord
}

func adrLabel(record *dcRecord) string {
	if record.hasID {
		return record.id
	}
	if record.hasNumber {
		return fmt.Sprintf("ADR-%03d", record.number)
	}
	return strings.TrimSuffix(filepath.Base(record.file), ".md")
}

func adrWhy(entry dcUnreadable) string {
	switch {
	case entry.reason != "":
		return entry.reason
	case entry.unproven != "":
		return "whether it governs could not be established, so it is not counted as governing (UNPROVEN): " + entry.unproven
	case entry.status == "":
		return "it has no **Status:** value this reader can read, so it governs nothing"
	case dcRecordStatusKind(entry.status) == "pending":
		return "it is Proposed or Draft, so it governs nothing yet, which is correct"
	default:
		return "its status does not start with a word this reader knows (Accepted, Active, Proposed, Draft, Rejected, Superseded, Withdrawn or Deprecated), so it governs nothing"
	}
}

var adrUnreadNumber = regexp.MustCompile(`^(?:[aA][dD][rR][-_]?)?0*(\d{1,4})\b`)

// A replacement listed but unread is evidence of a failed look, not a missing
// superseder. Only a sibling with the same stem or ADR number qualifies.
func unreadSuperseder(record *dcRecord, unread []dcUnreadable) *dcUnreadable {
	target := record.standing.supersededBy
	n := adrUnreadNumber.FindStringSubmatch(target)
	for i, entry := range unread {
		if filepath.Dir(entry.file) != filepath.Dir(record.file) {
			continue
		}
		stem := filepath.Base(entry.file)
		if strings.HasSuffix(asciiLower(stem), ".md") {
			stem = stem[:len(stem)-3]
		}
		match := adrUnreadNumber.FindStringSubmatch(stem)
		if stem == target || n != nil && match != nil && match[1] == n[1] {
			return &unread[i]
		}
	}
	return nil
}

func readADRState(root string, c *dcCorpus) adrState {
	report := adrState{
		Look: c.look, Read: len(c.records), Unread: []adrUnread{}, NotRead: []corpusPath{},
		Areas: []adrArea{}, Contested: []adrContest{}, Orphans: []adrHolding{}, UnknownScope: []adrHolding{},
		Unmatched: []string{}, Dangling: []adrReplacement{}, ByUnread: []adrReplacement{}, DuplicateIDs: []adrDuplicate{},
	}
	relative := func(file string) string { return posixListed(relPath(root, file)) }
	byID := map[string]*dcRecord{}
	all := map[string][]string{}
	var ids []string
	addID := func(id, file string) {
		if len(all[id]) == 0 {
			ids = append(ids, id)
		}
		all[id] = append(all[id], relative(file))
	}
	for _, record := range c.records {
		if record.hasID {
			byID[record.id] = record
			addID(record.id, record.file)
		}
	}
	for _, entry := range c.unreadable {
		if entry.reason == "" && !entry.alias && entry.hasID {
			addID(entry.id, entry.file)
		}
		item := adrUnread{File: relative(entry.file), Why: adrWhy(entry)}
		if entry.status != "" {
			item.Status = &entry.status
		}
		if entry.reason != "" {
			item.Reason = &entry.reason
		}
		report.Unread = append(report.Unread, item)
	}
	for _, id := range ids {
		if len(all[id]) > 1 {
			report.DuplicateIDs = append(report.DuplicateIDs, adrDuplicate{id, all[id]})
		}
	}
	for _, file := range c.notRecognised {
		report.NotRead = append(report.NotRead, corpusPath{relative(file)})
	}
	replaced := map[string][]adrReplaced{}
	unmatched := map[string]bool{}
	for _, record := range c.records {
		for _, item := range record.unresolved(c.tracked) {
			if p, ok := strings.CutPrefix(item, "governs:"); ok && !unmatched[p] {
				report.Unmatched = append(report.Unmatched, p)
				unmatched[p] = true
			}
		}
		target := record.standing.supersededBy
		if target == "" {
			continue
		}
		if holder := byID[target]; holder != nil {
			replaced[holder.file] = append(replaced[holder.file], adrReplaced{adrLabel(record), record.title})
			continue
		}
		item := adrReplacement{ID: adrLabel(record), Status: record.standing.status}
		if unread := unreadSuperseder(record, c.unreadable); unread != nil {
			item.Target, item.File, item.Reason = target, relative(unread.file), unread.reason
			if item.Reason == "" {
				item.Reason = "its Status could not be read"
			}
			report.ByUnread = append(report.ByUnread, item)
		} else {
			report.Dangling = append(report.Dangling, item)
		}
	}
	// Task tables add touched paths, but only explicit declarations contest
	// authority. Preserve the encounter order for machine readers.
	touched := map[string]bool{}
	indices := map[string]int{}
	for _, record := range c.records {
		if record.standing.kind != "governing" {
			continue
		}
		report.Governing++
		for _, p := range record.governs {
			touched[p] = true
		}
		if len(record.governs) > 0 {
			report.widest = append(report.widest, record)
		}
		holder := adrHolding{ID: adrLabel(record), File: relative(record.file)}
		if len(record.unreadTasks) != 0 {
			unknown := holder
			for _, file := range record.unreadTasks {
				unknown.UnreadTasks = append(unknown.UnreadTasks, relative(file))
			}
			report.UnknownScope = append(report.UnknownScope, unknown)
		} else if len(record.governs) == 0 {
			report.Orphans = append(report.Orphans, holder)
		}
		holder.Title = record.title
		for _, area := range record.declares {
			index, ok := indices[area]
			if !ok {
				index = len(report.Areas)
				indices[area] = index
				report.Areas = append(report.Areas, adrArea{Path: area, Replaced: []adrReplaced{}, firstReplaced: len(replaced[record.file])})
			}
			entry := &report.Areas[index]
			entry.GovernedBy = append(entry.GovernedBy, holder)
			entry.Replaced = append(entry.Replaced, replaced[record.file]...)
		}
	}
	report.Touched = len(touched)
	for _, area := range report.Areas {
		if len(area.GovernedBy) < 2 {
			continue
		}
		contest := adrContest{Path: area.Path}
		for _, h := range area.GovernedBy {
			contest.Records = append(contest.Records, h.ID)
		}
		report.Contested = append(report.Contested, contest)
	}
	sort.SliceStable(report.widest, func(i, j int) bool { return len(report.widest[i].governs) > len(report.widest[j].governs) })
	return report
}

// RunADRStateCLI reports who governs each declared path and what could not be read.
func RunADRStateCLI(args []string) int {
	root, asJSON, ok := corpusQueryArgs("adr-state", args)
	if !ok {
		return 2
	}
	listing := trackedPaths(root)
	if listing == nil {
		if asJSON {
			fmt.Println(`{"look":"UNPROVEN","read":null}`)
		} else {
			fmt.Println("could-not-look: git could not list the tree (UNPROVEN).")
		}
		return 0
	}
	state := readADRState(root, dcQueryCorpus(root, listing))
	if asJSON {
		printJSON(state)
	} else {
		fmt.Print(state.text())
	}
	return 0
}
